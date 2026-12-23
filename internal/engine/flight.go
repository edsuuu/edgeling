package engine

import (
	"errors"
	"io"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/edsuuu/edgeling/internal/store"
)

const (
	aloneFor = 10 * time.Second
	maxAlone = 10_000
)

var errInterrupted = errors.New("busca interrompida")

// flight é uma busca na origem que pode virar objeto.
type flight struct {
	primary string
	variant string

	// ready fecha quando landing está definido.
	ready   chan struct{}
	landing landing

	// Protegidos por flights.mutex. stamp é zero enquanto a busca não começou; tags, até os cabeçalhos chegarem.
	writer *store.Writer
	doomed bool
	stamp  uint64
	tags   []string
}

// landing é o que a busca trouxe. resp e body são só de quem buscou; o resto serve também a quem esperou.
type landing struct {
	err   error
	retry bool // nada foi buscado: quem esperava olha o cache de novo

	resp *http.Response // resposta que não será gravada
	body io.ReadCloser  // leitura do que está sendo gravado

	writer    *store.Writer
	meta      store.Meta
	refreshed bool // 304: vale o corpo que já estava guardado
	reusable  bool // pode responder a quem esperou, sem outra validação

	credentialed bool // quem buscou mandou Authorization
}

// flights guarda as buscas em curso. Só shared é dividido entre clientes; active alcança também as avulsas,
// para uma escrita na origem impedir que qualquer uma delas grave o conteúdo antigo.
type flights struct {
	mutex  sync.Mutex
	active map[*flight]struct{}
	shared map[string]*flight
	alone  map[string]time.Time

	// valid é a regra de purge: diz se o que começou em stamp ainda pode ser usado.
	valid func(primary string, tags []string, stamp uint64) bool
}

func newFlights(valid func(primary string, tags []string, stamp uint64) bool) *flights {
	return &flights{active: map[*flight]struct{}{}, shared: map[string]*flight{}, alone: map[string]time.Time{}, valid: valid}
}

// join entra na busca da variante ou abre uma. f nil: há marca em aloneKey, e cada um busca a sua resposta.
func (fs *flights) join(primary, variant, aloneKey string) (f *flight, leader bool) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	if until, found := fs.alone[aloneKey]; found {
		if time.Now().Before(until) {
			return nil, false
		}

		delete(fs.alone, aloneKey)
	}

	// Quem chega depois de um purge não entra numa busca anterior a ele.
	if f, found := fs.shared[variant]; found && (f.stamp == 0 || fs.valid(primary, f.tags, f.stamp)) {
		return f, false
	}

	f = fs.add(primary, variant)
	fs.shared[variant] = f

	return f, true
}

// open registra uma busca avulsa.
func (fs *flights) open(primary string) *flight {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	return fs.add(primary, "")
}

func (fs *flights) add(primary, variant string) *flight {
	f := &flight{primary: primary, variant: variant, ready: make(chan struct{})}
	fs.active[f] = struct{}{}

	return f
}

// started anota o carimbo da busca, antes de ela ir à origem.
func (fs *flights) started(f *flight, stamp uint64) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	f.stamp = stamp
}

// attach liga a gravação ao voo e o muda para a chave que o Vary revelou, para quem chega agora achá-lo.
func (fs *flights) attach(f *flight, writer *store.Writer, variant string, tags []string) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	f.writer = writer
	f.tags = tags

	if f.doomed {
		writer.Discard()

		return
	}

	if fs.shared[f.variant] != f {
		return
	}

	delete(fs.shared, f.variant)

	if _, taken := fs.shared[variant]; !taken {
		f.variant = variant
		fs.shared[variant] = f
	}
}

// land publica o resultado para quem espera. Só continua dividido o voo que ainda está gravando algo reutilizável.
func (fs *flights) land(f *flight, landed landing) {
	fs.mutex.Lock()

	if !landed.reusable || landed.writer == nil {
		fs.unshare(f)
	}

	if landed.writer == nil {
		delete(fs.active, f)
	}

	fs.mutex.Unlock()

	f.landing = landed
	close(f.ready)
}

// leave tira o voo da fila sem encerrar a gravação.
func (fs *flights) leave(f *flight) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	fs.unshare(f)
}

func (fs *flights) end(f *flight) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	fs.unshare(f)
	delete(fs.active, f)
}

func (fs *flights) unshare(f *flight) {
	if fs.shared[f.variant] == f {
		delete(fs.shared, f.variant)
	}
}

// markAlone evita que a próxima leva espere por uma resposta que não poderá usar (hit-for-miss).
// ponytail: cheio de marcas vivas, esquece todas; o custo é uma fila a mais por URL.
func (fs *flights) markAlone(aloneKey string) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	now := time.Now()

	if len(fs.alone) >= maxAlone {
		maps.DeleteFunc(fs.alone, func(_ string, until time.Time) bool { return now.After(until) })
	}

	if len(fs.alone) >= maxAlone {
		clear(fs.alone)
	}

	fs.alone[aloneKey] = now.Add(aloneFor)
}

// doom condena as buscas escolhidas: quem já está nelas recebe a resposta, nada é gravado e ninguém mais entra.
func (fs *flights) doom(chosen func(primary string) bool) {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()

	for f := range fs.active {
		if !chosen(f.primary) {
			continue
		}

		f.doomed = true
		fs.unshare(f)

		if f.writer != nil {
			f.writer.Discard()
		}
	}
}
