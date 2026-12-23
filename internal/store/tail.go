package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sync"
	"sync/atomic"
)

var (
	// ErrAborted chega aos leitores quando o corpo não terminou: a origem cortou.
	ErrAborted = errors.New("escrita abandonada no meio")
	// ErrNoReaders avisa que não sobrou ninguém para receber o que Relay entregaria.
	ErrNoReaders = errors.New("ninguém mais está lendo")
)

// Writer grava um corpo e deixa outros lerem enquanto ele cresce.
type Writer struct {
	store     *Store
	meta      Meta
	file      *os.File
	name      string
	expected  int64
	discarded atomic.Bool

	// Protegido por store.mutex: o que está separado para o corpo e o .meta. headerSize é a estimativa do .meta.
	reserved   int64
	headerSize int64

	mutex   sync.Mutex
	changed *sync.Cond
	stored  int64  // bytes no arquivo
	size    int64  // bytes recebidos: os do arquivo e os que passaram só pela memória
	visible int64  // até onde os leitores podem ir
	relayed []byte // último pedaço entregue pela memória, que termina em visible
	behind  int    // leitores que ainda não terminaram relayed
	readers int
	ended   bool
	err     error
}

type reader struct {
	writer *Writer
	offset int64
	closed bool
}

// Begin usa m.Size como o tamanho anunciado pela origem; zero quando ela não anunciou. Com tamanho, o espaço é
// separado já aqui.
func (s *Store) Begin(m Meta) (*Writer, error) {
	m.ID = rand.Text()
	encoded, err := json.Marshal(m)

	if err != nil {
		return nil, fmt.Errorf("codificar metadados: %w", err)
	}

	// Folga para o tamanho final ter mais dígitos que o anunciado.
	headerSize := int64(len(encoded)) + 20
	reserved := headerSize + m.Size

	s.mutex.Lock()
	err = s.reserve(reserved)
	s.mutex.Unlock()

	if err != nil {
		return nil, err
	}

	name := "tmp/" + temporaryPrefix + m.ID
	file, err := s.root.OpenFile(name+".body", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)

	if err != nil {
		s.mutex.Lock()
		s.inflight -= reserved
		s.mutex.Unlock()

		return nil, fmt.Errorf("criar arquivo temporário: %w", err)
	}

	w := &Writer{store: s, meta: m, file: file, name: name, expected: m.Size, reserved: reserved, headerSize: headerSize}
	w.changed = sync.NewCond(&w.mutex)

	return w, nil
}

// grow separa o que faltar para o escrito chegar a size bytes. Chame com a trava do store.
func (w *Writer) grow(size int64) error {
	missing := size - w.reserved

	if missing <= 0 {
		return nil
	}

	if err := w.store.reserve(missing); err != nil {
		return err
	}

	w.reserved = size

	return nil
}

// Write devolve quantos bytes ficaram no arquivo. Os bytes em escrita contam no limite, para o diretório não passar
// de max_size. Em erro, o resto do corpo segue por Relay.
func (w *Writer) Write(p []byte) (int, error) {
	s := w.store

	s.mutex.Lock()
	// Só Write muda stored, então a leitura dispensa w.mutex.
	err := w.grow(w.headerSize + w.stored + int64(len(p)))
	s.mutex.Unlock()

	if err != nil {
		return 0, err
	}

	written, err := w.file.Write(p)

	w.mutex.Lock()
	defer w.mutex.Unlock()

	w.stored += int64(written)
	w.size = w.stored

	// O último pedaço só aparece em Commit: quem recebeu o corpo inteiro já encontra o objeto.
	if w.expected == 0 || w.size < w.expected {
		w.visible = w.size
		w.changed.Broadcast()
	}

	return written, err
}

// Relay entrega um pedaço pela memória a quem já está lendo e espera todos o receberem. O objeto deixa de ser gravado.
// ponytail: o leitor mais lento dita o ritmo dos outros, e quem lê precisa ter prazo próprio, como o de engine.stream.
// Se isso incomodar, exigir uma velocidade mínima e fechar os atrasados.
func (w *Writer) Relay(p []byte) error {
	w.Discard()

	w.mutex.Lock()
	defer w.mutex.Unlock()

	w.relayed = p
	w.size += int64(len(p))
	w.visible = w.size
	w.behind = w.readers
	w.changed.Broadcast()

	for w.behind > 0 {
		w.changed.Wait()
	}

	w.relayed = nil

	if w.readers == 0 {
		return ErrNoReaders
	}

	return nil
}

// Discard impede a publicação, mesmo com um Commit já em curso. Quem está lendo recebe o corpo até o fim.
func (w *Writer) Discard() {
	w.discarded.Store(true)
}

// Commit encerra o corpo e o publica, a menos que tenha sido descartado. Em erro, os leitores ainda recebem tudo.
func (w *Writer) Commit() error {
	err := w.publish()
	w.finish(nil)

	return err
}

// Abort descarta a escrita e avisa os leitores de que o corpo ficou pela metade. Depois de Commit não faz nada.
func (w *Writer) Abort() {
	w.finish(ErrAborted)
}

func (w *Writer) publish() error {
	w.mutex.Lock()
	ended := w.ended
	w.mutex.Unlock()

	if ended {
		return errors.New("escrita já encerrada")
	}

	w.meta.Size = w.stored
	encoded, err := json.Marshal(w.meta)

	if err != nil {
		return fmt.Errorf("codificar metadados: %w", err)
	}

	s := w.store
	headerSize := int64(len(encoded))

	s.mutex.Lock()
	err = w.grow(headerSize + w.stored)
	s.mutex.Unlock()

	if err != nil {
		return err
	}

	if err := s.root.WriteFile(w.name+".meta", encoded, 0o600); err != nil {
		return fmt.Errorf("gravar metadados: %w", err)
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	// Conferido com a trava do store: quem descarta marca antes de apagar, então um dos dois sempre vê o outro.
	if w.discarded.Load() {
		return nil
	}

	// Uma busca que começou depois já publicou: o que ela trouxe é mais novo.
	if current, ok := s.objects[w.meta.Variant]; ok && current.meta.Stamp > w.meta.Stamp {
		return nil
	}

	target := objectName(w.meta.Variant)

	if err := s.root.MkdirAll(path.Dir(target), 0o700); err != nil {
		return fmt.Errorf("criar diretório do objeto: %w", err)
	}

	// O .meta antigo sai antes: queda no meio deixa o objeto ausente, nunca misturado.
	s.forget(w.meta.Variant)

	for _, extension := range []string{".body", ".meta"} {
		if err := s.root.Rename(w.name+extension, target+extension); err != nil {
			s.root.Remove(target + ".body")

			return fmt.Errorf("publicar objeto: %w", err)
		}
	}

	// A reserva vira uso de uma vez, para os mesmos bytes não contarem duas.
	s.inflight -= w.reserved
	w.reserved = 0
	s.index(w.meta, headerSize)

	return nil
}

func (w *Writer) finish(err error) {
	w.mutex.Lock()

	if w.ended {
		w.mutex.Unlock()

		return
	}

	w.ended = true
	w.err = err
	w.visible = w.size
	w.changed.Broadcast()
	w.closeUnused()
	w.mutex.Unlock()

	w.store.root.Remove(w.name + ".body")
	w.store.root.Remove(w.name + ".meta")

	w.store.mutex.Lock()
	defer w.store.mutex.Unlock()

	w.store.inflight -= w.reserved
}

// closeUnused fecha o arquivo quando a escrita acabou e ninguém mais lê.
func (w *Writer) closeUnused() {
	if w.ended && w.readers == 0 {
		w.file.Close()
	}
}

// NewReader lê desde o começo e espera pelo que ainda não chegou. EOF só depois de Commit; depois de Abort, ErrAborted.
// ok=false: a escrita já acabou ou passou para a memória, e quem chegou agora precisa olhar o cache de novo.
func (w *Writer) NewReader() (body io.ReadCloser, ok bool) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	if w.ended || w.size > w.stored {
		return nil, false
	}

	w.readers++

	return &reader{writer: w}, true
}

func (r *reader) Read(p []byte) (int, error) {
	w := r.writer

	w.mutex.Lock()
	defer w.mutex.Unlock()

	for r.offset == w.visible && !w.ended {
		w.changed.Wait()
	}

	if r.offset == w.visible {
		if w.err != nil {
			return 0, w.err
		}

		return 0, io.EOF
	}

	if r.offset < w.stored {
		available := min(int64(len(p)), min(w.stored, w.visible)-r.offset)

		// Leitura de disco fora da trava: o arquivo não fecha enquanto este leitor existir.
		w.mutex.Unlock()
		read, err := w.file.ReadAt(p[:available], r.offset)
		w.mutex.Lock()

		r.advance(read)

		if read > 0 {
			return read, nil
		}

		return 0, fmt.Errorf("ler corpo em gravação: %w", err)
	}

	read := copy(p, w.relayed[int64(len(w.relayed))-(w.visible-r.offset):])
	r.advance(read)

	return read, nil
}

func (r *reader) advance(read int) {
	r.offset += int64(read)

	if read > 0 && r.offset == r.writer.visible {
		r.caughtUp()
	}
}

// caughtUp libera Relay quando o último atrasado termina.
func (r *reader) caughtUp() {
	w := r.writer

	if w.behind == 0 {
		return
	}

	w.behind--

	if w.behind == 0 {
		w.changed.Broadcast()
	}
}

func (r *reader) Close() error {
	w := r.writer

	w.mutex.Lock()
	defer w.mutex.Unlock()

	if r.closed {
		return nil
	}

	r.closed = true
	w.readers--

	if r.offset < w.visible {
		r.caughtUp()
	}

	w.closeUnused()

	return nil
}
