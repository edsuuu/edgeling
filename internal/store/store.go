// Package store guarda objetos em disco: <dir>/objects/ab/<sha256 da variante>.meta e .body.
// O objeto existe quando o .meta existe. Não há fsync: cache é descartável.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

type Meta struct {
	Primary      string
	Variant      string
	Status       int
	Header       http.Header
	VaryNames    []string
	Tags         []string
	RequestTime  time.Time
	ResponseTime time.Time
	Stamp        uint64
	Size         int64
}

var ErrFull = errors.New("cache cheio")

const temporaryPrefix = "borda-"

// ponytail: sem expulsão. Cheio, para de gravar até a T5 trazer o LRU.
type Store struct {
	mutex    sync.Mutex
	root     *os.Root
	maxBytes int64
	bytes    int64
	inflight int64
	objects  map[string]Meta
	vary     map[string][]string
}

type Writer struct {
	store    *Store
	meta     Meta
	file     *os.File
	name     string
	reserved int64
	done     bool
}

func Open(dir string, maxBytes int64) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("criar diretório do cache: %w", err)
	}

	root, err := os.OpenRoot(dir)

	if err != nil {
		return nil, fmt.Errorf("abrir diretório do cache: %w", err)
	}

	s := &Store{root: root, maxBytes: maxBytes, objects: map[string]Meta{}, vary: map[string][]string{}}

	for _, sub := range []string{"objects", "tmp"} {
		if err := root.MkdirAll(sub, 0o700); err != nil {
			return nil, fmt.Errorf("criar %s no cache: %w", sub, err)
		}
	}

	if err := s.load(); err != nil {
		return nil, fmt.Errorf("ler o cache: %w", err)
	}

	return s, nil
}

func (s *Store) VaryNames(primary string) ([]string, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	names, ok := s.vary[primary]

	return names, ok
}

// Get devolve o corpo já aberto; quem chama fecha. Regravar a variante não muda um arquivo aberto.
func (s *Store) Get(variant string) (Meta, *os.File, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	meta, ok := s.objects[variant]

	if !ok {
		return Meta{}, nil, false
	}

	file, err := s.root.Open(objectName(variant) + ".body")

	if err == nil {
		info, statErr := file.Stat()

		if statErr == nil && info.Size() == meta.Size {
			return meta, file, true
		}

		file.Close()
	}

	s.forget(variant)

	return Meta{}, nil, false
}

func (s *Store) Begin(m Meta) (*Writer, error) {
	name := "tmp/" + temporaryPrefix + rand.Text()
	file, err := s.root.OpenFile(name+".body", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)

	if err != nil {
		return nil, fmt.Errorf("criar arquivo temporário: %w", err)
	}

	m.Size = 0

	return &Writer{store: s, meta: m, file: file, name: name}, nil
}

func (s *Store) Stats() (objects int, bytes int64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return len(s.objects), s.bytes
}

// Os bytes em escrita contam no limite, para o diretório não passar de max_size.
func (w *Writer) Write(p []byte) (int, error) {
	s := w.store
	size := int64(len(p))

	s.mutex.Lock()

	if s.bytes+s.inflight+size > s.maxBytes {
		s.mutex.Unlock()

		return 0, ErrFull
	}

	s.inflight += size
	w.reserved += size
	s.mutex.Unlock()

	written, err := w.file.Write(p)
	w.meta.Size += int64(written)

	return written, err
}

func (w *Writer) Commit() error {
	if w.done {
		return errors.New("escrita já encerrada")
	}

	defer w.Abort()

	if err := w.file.Close(); err != nil {
		return fmt.Errorf("fechar corpo: %w", err)
	}

	encoded, err := json.Marshal(w.meta)

	if err != nil {
		return fmt.Errorf("codificar metadados: %w", err)
	}

	s := w.store

	if err := s.root.WriteFile(w.name+".meta", encoded, 0o600); err != nil {
		return fmt.Errorf("gravar metadados: %w", err)
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	target := objectName(w.meta.Variant)

	if err := s.root.MkdirAll(path.Dir(target), 0o700); err != nil {
		return fmt.Errorf("criar diretório do objeto: %w", err)
	}

	// O .meta antigo sai antes: queda no meio deixa o objeto ausente, nunca misturado.
	s.forget(w.meta.Variant)

	for _, extension := range []string{".body", ".meta"} {
		if err := s.root.Rename(w.name+extension, target+extension); err != nil {
			return fmt.Errorf("publicar objeto: %w", err)
		}
	}

	s.index(w.meta)

	return nil
}

// Abort descarta a escrita. Depois de Commit não faz nada.
func (w *Writer) Abort() {
	if w.done {
		return
	}

	w.done = true
	w.file.Close()
	w.store.root.Remove(w.name + ".body")
	w.store.root.Remove(w.name + ".meta")

	w.store.mutex.Lock()
	defer w.store.mutex.Unlock()

	w.store.inflight -= w.reserved
}

func (s *Store) index(m Meta) {
	s.objects[m.Variant] = m
	s.vary[m.Primary] = m.VaryNames
	s.bytes += m.Size
}

func (s *Store) forget(variant string) {
	meta, ok := s.objects[variant]

	if !ok {
		return
	}

	s.root.Remove(objectName(variant) + ".meta")
	s.root.Remove(objectName(variant) + ".body")
	delete(s.objects, variant)
	s.bytes -= meta.Size
}

// ponytail: apaga só os temporários que são dele e reconstrói o índice. A T5 acrescenta a limpeza de .body órfão.
func (s *Store) load() error {
	temporary, err := fs.ReadDir(s.root.FS(), "tmp")

	if err != nil {
		return err
	}

	for _, entry := range temporary {
		if strings.HasPrefix(entry.Name(), temporaryPrefix) {
			s.root.Remove("tmp/" + entry.Name())
		}
	}

	found, err := fs.Glob(s.root.FS(), "objects/*/*.meta")

	if err != nil {
		return err
	}

	for _, name := range found {
		encoded, err := s.root.ReadFile(name)

		if err != nil {
			return err
		}

		var meta Meta

		if json.Unmarshal(encoded, &meta) != nil || objectName(meta.Variant)+".meta" != name {
			s.root.Remove(name)

			continue
		}

		info, err := s.root.Stat(objectName(meta.Variant) + ".body")

		if err != nil || info.Size() != meta.Size {
			s.root.Remove(name)

			continue
		}

		s.index(meta)
	}

	return nil
}

func objectName(variant string) string {
	sum := sha256.Sum256([]byte(variant))
	encoded := hex.EncodeToString(sum[:])

	return "objects/" + encoded[:2] + "/" + encoded
}
