// Package engine orquestra uma requisição: consulta o cache, busca na origem e entrega.
package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/origin"
	"github.com/edsuuu/edgeling/internal/purge"
	"github.com/edsuuu/edgeling/internal/rfc9111"
	"github.com/edsuuu/edgeling/internal/store"
)

type FetchFunc func(site *config.Site, req *http.Request) (*http.Response, error)

type Engine struct {
	// MaxObjectSize é o maior corpo que vai para o cache; zero não limita.
	MaxObjectSize int64

	store   *store.Store
	guard   *guard.Guard
	marks   *purge.Marks
	origin  FetchFunc
	flights *flights
	notify  func(primaries []string)

	// Vazios com um nó só. ready falso: outro nó pode ter invalidado algo que este ainda não sabe.
	route   func(key string) (peer string, local bool)
	forward func(w http.ResponseWriter, r *http.Request, peer string) error
	ready   func() bool

	requests       *metrics.Counter
	duration       *metrics.Histogram
	responseBytes  *metrics.Counter
	originRequests *metrics.Counter
	originDuration *metrics.Histogram
	rejected       *metrics.Counter
	blocked        *metrics.Counter
	storeErrors    *metrics.Counter
	evictions      *metrics.Counter
	storeObjects   *metrics.Gauge
	storeBytes     *metrics.Gauge
}

var seconds = []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 10}

// New assume st para si: liga a métrica de expulsão nele e adianta o relógio de marks até o que já está guardado.
func New(st *store.Store, g *guard.Guard, marks *purge.Marks, m *metrics.Registry, fetch FetchFunc) *Engine {
	e := &Engine{
		store:          st,
		guard:          g,
		marks:          marks,
		origin:         fetch,
		flights:        newFlights(marks.Valid),
		requests:       m.Counter("edgeling_requests_total", "Requisições atendidas, por resultado do cache.", "site", "cache"),
		duration:       m.Histogram("edgeling_request_duration_seconds", "Tempo para atender a requisição.", seconds),
		responseBytes:  m.Counter("edgeling_response_bytes_total", "Bytes de corpo entregues ao cliente.", "site"),
		originRequests: m.Counter("edgeling_origin_requests_total", "Respostas recebidas da origem.", "site", "code"),
		originDuration: m.Histogram("edgeling_origin_duration_seconds", "Tempo até os cabeçalhos da origem.", seconds),
		rejected:       m.Counter("edgeling_guard_rejected_total", "Requisições recusadas na entrada.", "reason"),
		blocked:        m.Counter("edgeling_origin_blocked_total", "Conexões com a origem recusadas por endereço.", "site"),
		storeErrors:    m.Counter("edgeling_store_errors_total", "Falhas ao gravar no cache."),
		evictions:      m.Counter("edgeling_store_evictions_total", "Objetos expulsos para abrir espaço."),
		storeObjects:   m.Gauge("edgeling_store_objects", "Objetos no cache."),
		storeBytes:     m.Gauge("edgeling_store_bytes", "Bytes de corpo no cache."),
	}

	marks.Observe(st.MaxStamp())
	st.OnEvict = func() { e.evictions.Inc() }
	e.measureStore()

	return e
}

func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.serve(w, r, e.route != nil)
}

// ServeLocal atende sem passar a requisição adiante: é a entrada do que outro nó encaminhou.
func (e *Engine) ServeLocal(w http.ResponseWriter, r *http.Request) {
	e.serve(w, r, false)
}

func (e *Engine) serve(w http.ResponseWriter, r *http.Request, routed bool) {
	started := time.Now()
	admission := e.guard.Admit(r)

	if admission.Verdict == guard.Reject {
		e.rejected.Inc(admission.Reason)
		slog.Warn("recusada", "method", r.Method, "host", r.Host, "status", admission.Status, "reason", admission.Reason)
		http.Error(w, http.StatusText(admission.Status), admission.Status)

		return
	}

	site := admission.Site.Hosts[0]
	response := &recorder{ResponseWriter: w}
	result := "error"

	// Em defer porque a origem cortada no meio sai por panic(http.ErrAbortHandler).
	defer func() {
		e.requests.Inc(site, result)
		e.responseBytes.Add(float64(response.bytes), site)
		e.duration.Observe(time.Since(started).Seconds())

		bypass := admission.Reason

		if len(admission.Unknown) > 0 {
			bypass = "header:" + admission.Unknown[0]
		}

		slog.Info("requisição",
			"method", r.Method,
			"host", site,
			"path", r.URL.Path,
			"status", response.status,
			"cache", result,
			"bypass", bypass,
			"duration_ms", time.Since(started).Milliseconds(),
		)
	}()

	if admission.Verdict == guard.Bypass {
		result = e.bypass(response, r, admission)

		return
	}

	if routed {
		if peer, local := e.route(admission.Key); !local {
			err := e.forward(response, r, peer)

			switch {
			case err == nil:
				result = "forwarded"

				return
			case r.Context().Err() != nil:
				return
			}

			slog.Warn("encaminhamento falhou, atendendo aqui", "peer", peer, "error", err)
		}
	}

	result = e.cached(response, r, admission)
}

// SetRouter liga o cluster. route diz quem é o dono da chave, forward leva a requisição até ele e só devolve erro
// antes do primeiro byte, e ready diz se o cache já pode ser lido. Chame antes de atender.
func (e *Engine) SetRouter(route func(key string) (peer string, local bool), forward func(w http.ResponseWriter, r *http.Request, peer string) error, ready func() bool) {
	e.route, e.forward, e.ready = route, forward, ready
}

// OnInvalidate registra quem mais precisa saber das URLs derrubadas por uma escrita. Chame antes de atender.
func (e *Engine) OnInvalidate(notify func(primaries []string)) {
	e.notify = notify
}

// Invalidate apaga as variantes das URLs e condena as buscas em curso delas, que já não podem virar objeto.
// As buscas vêm primeiro: a que publicar antes de ser condenada é apagada em seguida.
func (e *Engine) Invalidate(primaries ...string) {
	e.flights.doom(func(primary string) bool { return slices.Contains(primaries, primary) })

	for _, primary := range primaries {
		e.store.DeletePrimary(primary)
	}

	e.measureStore()
}

// InvalidateAll esvazia o cache local.
func (e *Engine) InvalidateAll() {
	e.flights.doom(func(string) bool { return true })
	e.store.Clear()
	e.measureStore()
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// bypass leva a requisição à origem e a resposta ao cliente sem tocar no cache, a não ser para invalidar.
func (e *Engine) bypass(w *recorder, r *http.Request, admission guard.Admission) string {
	const cacheStatus = "edgeling; fwd=bypass"

	site := admission.Site
	result := "bypass"
	out, err := bypassRequest(r, site)

	if err != nil {
		return e.fail(w, site, err, cacheStatus)
	}

	proxy := httputil.ReverseProxy{
		FlushInterval: -1,
		ErrorLog:      slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
		Transport: roundTripper(func(req *http.Request) (*http.Response, error) {
			return e.roundTrip(site, req)
		}),
		Rewrite: func(proxied *httputil.ProxyRequest) {
			// Só websocket: com h2c o cliente falaria direto com a origem, por fora da admissão.
			if strings.EqualFold(proxied.Out.Header.Get("Upgrade"), "websocket") {
				out.Header.Set("Connection", "Upgrade")
				out.Header.Set("Upgrade", "websocket")
			}

			proxied.Out.URL = out.URL
			proxied.Out.Host = out.Host
			proxied.Out.Header = out.Header
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusSwitchingProtocols {
				// Daqui em diante a conexão é do túnel e WriteHeader não é mais chamado.
				w.status = resp.StatusCode
			}

			targets := rfc9111.InvalidationTargets(r.Method, admission.Key, resp.StatusCode, resp.Header)

			if len(targets) > 0 {
				e.Invalidate(targets...)

				if e.notify != nil {
					e.notify(targets)
				}
			}

			resp.Header.Del("Surrogate-Key")
			resp.Header.Del("Cache-Tag")
			resp.Header.Add("Cache-Status", cacheStatus)

			return nil
		},
		ErrorHandler: func(_ http.ResponseWriter, _ *http.Request, err error) {
			result = e.fail(w, site, err, cacheStatus)
		},
	}

	// Sem isto o Go adivinharia um Content-Type que a origem não mandou.
	w.Header()["Content-Type"] = nil
	proxy.ServeHTTP(w, r)

	return result
}

// bypassRequest manda tudo o que o cliente enviou, menos drop_headers e a classe que nunca segue.
func bypassRequest(r *http.Request, site *config.Site) (*http.Request, error) {
	var names []string

	for name := range r.Header {
		if !slices.Contains(site.DropHeaders, name) {
			names = append(names, name)
		}
	}

	out, err := origin.NewRequest(r.Context(), r, site, names)

	if err != nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return out, err
	}

	// Numa escrita a troca de método não envenena nada, e há APIs que dependem dela.
	for _, name := range []string{"X-Http-Method-Override", "X-Http-Method", "X-Method-Override"} {
		if values, found := r.Header[name]; found {
			out.Header[name] = values
		}
	}

	return out, nil
}

// forwardInterim repassa ao cliente as respostas 1xx da origem, menos em HTTP/1.0, que não as conhece
// (RFC 9110, §15.2). Depois de stop, w não é mais tocado.
func forwardInterim(ctx context.Context, w http.ResponseWriter, r *http.Request) (traced context.Context, stop func()) {
	if w == nil || !r.ProtoAtLeast(1, 1) {
		return ctx, func() {}
	}

	var mutex sync.Mutex

	stopped := false
	trace := &httptrace.ClientTrace{
		Got1xxResponse: func(code int, header textproto.MIMEHeader) error {
			mutex.Lock()
			defer mutex.Unlock()

			if stopped {
				return nil
			}

			maps.Copy(w.Header(), http.Header(header))
			w.WriteHeader(code)
			clear(w.Header())

			return nil
		},
	}

	return httptrace.WithClientTrace(ctx, trace), func() {
		mutex.Lock()
		defer mutex.Unlock()

		stopped = true
	}
}

func (e *Engine) roundTrip(site *config.Site, req *http.Request) (*http.Response, error) {
	started := time.Now()
	resp, err := e.origin(site, req)

	if errors.Is(err, origin.ErrBlockedAddress) {
		e.blocked.Inc(site.Hosts[0])
	}

	if err != nil {
		return nil, err
	}

	e.originDuration.Observe(time.Since(started).Seconds())
	e.originRequests.Inc(site.Hosts[0], strconv.Itoa(resp.StatusCode))

	return resp, nil
}

func (e *Engine) fail(w http.ResponseWriter, site *config.Site, err error, cacheStatus string) string {
	var network net.Error

	if errors.As(err, &network) && network.Timeout() {
		return e.refuse(w, site, err, cacheStatus, http.StatusGatewayTimeout)
	}

	return e.refuse(w, site, err, cacheStatus, http.StatusBadGateway)
}

func (e *Engine) refuse(w http.ResponseWriter, site *config.Site, err error, cacheStatus string, status int) string {
	slog.Error("falha na origem", "host", site.Hosts[0], "status", status, "error", err)
	w.Header().Set("Cache-Status", cacheStatus)
	http.Error(w, http.StatusText(status), status)

	return "error"
}

func (e *Engine) storeFailed(err error) {
	e.storeErrors.Inc()
	slog.Warn("resposta não armazenada", "error", err)
}

func (e *Engine) measureStore() {
	objects, bytes := e.store.Stats()
	e.storeObjects.Set(float64(objects))
	e.storeBytes.Set(float64(bytes))
}

func serveStored(x *exchange, meta store.Meta, body io.ReadSeeker, cacheStatus string) {
	header := x.w.Header()
	writeHeader(header, meta.Header, cacheStatus)
	setAge(header, meta)
	header.Del("Content-Length")

	// http.ServeContent resolve Range e condicionais, mas só sabe responder 200, 206, 304, 412 e 416.
	if meta.Status == http.StatusOK {
		modified, err := http.ParseTime(meta.Header.Get("Last-Modified"))

		if err != nil {
			modified = time.Time{}
		}

		http.ServeContent(x.w, x.r, "", modified, body)

		return
	}

	if meta.Status != http.StatusNoContent {
		header.Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	}

	x.w.WriteHeader(meta.Status)

	if x.r.Method == http.MethodHead {
		return
	}

	if _, err := io.Copy(x.w, body); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func setAge(header http.Header, meta store.Meta) {
	age := rfc9111.CurrentAge(storedOf(meta), time.Now())
	header.Set("Age", strconv.Itoa(int(age.Seconds())))
}

// stream entrega o corpo à medida que ele chega. Outros podem depender do ritmo deste cliente (ver store.Writer.Relay),
// então o que passar de bodyTimeout sem receber um pedaço é cortado.
func stream(w http.ResponseWriter, status int, header http.Header, cacheStatus string, body io.Reader) {
	writeHeader(w.Header(), header, cacheStatus)
	w.WriteHeader(status)

	controller := http.NewResponseController(w)
	buffer := make([]byte, 32<<10)
	length := header.Get("Content-Length")
	sent := int64(0)

	for {
		read, readErr := body.Read(buffer)
		sent += int64(read)

		// Em HTTP/2, 204 e 304 recusam até uma escrita vazia.
		if read > 0 {
			controller.SetWriteDeadline(time.Now().Add(bodyTimeout))

			if _, err := w.Write(buffer[:read]); err != nil {
				panic(http.ErrAbortHandler)
			}

			// O fim do corpo sai junto com o fim da requisição: quem recebeu tudo já encontra as métricas somadas.
			if strconv.FormatInt(sent, 10) != length {
				controller.Flush()
			}

			// Em HTTP/2 o prazo vencido derruba a resposta mesmo sem escrita pendente, e a origem pode estar em pausa.
			controller.SetWriteDeadline(time.Time{})
		}

		if errors.Is(readErr, io.EOF) {
			return
		}

		if readErr != nil {
			// Abortar a conexão mostra o corte ao cliente; encerrar normalmente o esconderia.
			slog.Error("resposta cortada", "error", readErr)
			panic(http.ErrAbortHandler)
		}
	}
}

func writeHeader(target, source http.Header, cacheStatus string) {
	for name, values := range source {
		if name != "Surrogate-Key" && name != "Cache-Tag" {
			target[name] = append(target[name], values...)
		}
	}

	// Sem isto o Go adivinharia um Content-Type que a origem não mandou.
	if _, found := target["Content-Type"]; !found {
		target["Content-Type"] = nil
	}

	target.Add("Cache-Status", cacheStatus)
}

func stripHopByHop(header http.Header) {
	for _, value := range header.Values("Connection") {
		for _, name := range strings.Split(value, ",") {
			header.Del(strings.TrimSpace(name))
		}
	}

	for _, name := range []string{"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		header.Del(name)
	}
}
