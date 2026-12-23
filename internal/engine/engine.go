// Package engine orquestra uma requisição: consulta o cache, busca na origem e entrega.
package engine

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/edsuuu/borda/internal/config"
	"github.com/edsuuu/borda/internal/guard"
	"github.com/edsuuu/borda/internal/metrics"
	"github.com/edsuuu/borda/internal/origin"
	"github.com/edsuuu/borda/internal/store"
)

type FetchFunc func(site *config.Site, req *http.Request) (*http.Response, error)

type Engine struct {
	// MaxObjectSize é o maior corpo que vai para o cache; zero não limita.
	MaxObjectSize int64

	store *store.Store
	guard *guard.Guard
	fetch FetchFunc

	requests       *metrics.Counter
	duration       *metrics.Histogram
	responseBytes  *metrics.Counter
	originRequests *metrics.Counter
	originDuration *metrics.Histogram
	rejected       *metrics.Counter
	blocked        *metrics.Counter
	storeErrors    *metrics.Counter
	storeObjects   *metrics.Gauge
	storeBytes     *metrics.Gauge
}

var seconds = []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 10}

func New(st *store.Store, g *guard.Guard, m *metrics.Registry, fetch FetchFunc) *Engine {
	e := &Engine{
		store:          st,
		guard:          g,
		fetch:          fetch,
		requests:       m.Counter("borda_requests_total", "Requisições atendidas, por resultado do cache.", "site", "cache"),
		duration:       m.Histogram("borda_request_duration_seconds", "Tempo para atender a requisição.", seconds),
		responseBytes:  m.Counter("borda_response_bytes_total", "Bytes de corpo entregues ao cliente.", "site"),
		originRequests: m.Counter("borda_origin_requests_total", "Respostas recebidas da origem.", "site", "code"),
		originDuration: m.Histogram("borda_origin_duration_seconds", "Tempo até os cabeçalhos da origem.", seconds),
		rejected:       m.Counter("borda_guard_rejected_total", "Requisições recusadas na entrada.", "reason"),
		blocked:        m.Counter("borda_origin_blocked_total", "Conexões com a origem recusadas por endereço.", "site"),
		storeErrors:    m.Counter("borda_store_errors_total", "Falhas ao gravar no cache."),
		storeObjects:   m.Gauge("borda_store_objects", "Objetos no cache."),
		storeBytes:     m.Gauge("borda_store_bytes", "Bytes de corpo no cache."),
	}

	e.measureStore()

	return e
}

func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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

	if admission.Verdict == guard.Bypass || len(admission.Unknown) > 0 {
		result = e.bypass(response, r, admission)

		return
	}

	result = e.cached(response, r, admission)
}

// ponytail: bypass pelo mesmo caminho da falta, sem Upgrade. A T3 passa a usar httputil.ReverseProxy.
func (e *Engine) bypass(w http.ResponseWriter, r *http.Request, admission guard.Admission) string {
	var names []string

	for name := range r.Header {
		if !slices.Contains(admission.Site.DropHeaders, name) {
			names = append(names, name)
		}
	}

	status := "borda; fwd=bypass"

	if len(admission.Unknown) > 0 {
		status += `; detail="header:` + admission.Unknown[0] + `"`
	}

	out, err := origin.NewRequest(r.Context(), r, admission.Site, names)

	if err != nil {
		return e.fail(w, admission.Site, err, status)
	}

	resp, err := e.roundTrip(admission.Site, out)

	if err != nil {
		return e.fail(w, admission.Site, err, status)
	}

	defer resp.Body.Close()

	e.deliver(w, resp, status, nil)

	return "bypass"
}

func (e *Engine) cached(w http.ResponseWriter, r *http.Request, admission guard.Admission) string {
	site := admission.Site
	known, _ := e.store.VaryNames(admission.Key)
	keyed := keyedNames(site, known)
	out, err := origin.NewRequest(r.Context(), r, site, keyed)

	if err != nil {
		return e.fail(w, site, err, "borda; fwd=miss")
	}

	// ponytail: com Authorization o cache não é lido nem escrito. A T2 aplica o §3.5 da RFC 9111.
	shared := r.Header.Get("Authorization") == ""
	forward := "miss"

	if shared {
		meta, body, found := e.store.Get(variantKey(admission.Key, keyed, out.Header))

		if found {
			defer body.Close()

			age := originAge(meta.Header) + time.Since(meta.RequestTime)

			if ttl := lifetime(meta.Header) - age; ttl > 0 {
				serveStored(w, r, meta, body, age, ttl)

				return "hit"
			}

			forward = "stale"
		}
	}

	requested := time.Now()
	resp, err := e.roundTrip(site, out)

	if err != nil {
		return e.fail(w, site, err, "borda; fwd="+forward)
	}

	defer resp.Body.Close()

	var writer *store.Writer

	if shared && r.Method == http.MethodGet {
		writer = e.begin(admission, r, out, resp, requested)
	}

	status := "borda; fwd=" + forward

	if writer != nil {
		status += "; stored"
	}

	e.deliver(w, resp, status, writer)

	return "miss"
}

// begin devolve nil quando a resposta não pode ser guardada.
func (e *Engine) begin(admission guard.Admission, in, out *http.Request, resp *http.Response, requested time.Time) *store.Writer {
	stripHopByHop(resp.Header)

	vary, star := varyNames(resp.Header)
	tooBig := e.MaxObjectSize > 0 && resp.ContentLength > e.MaxObjectSize

	if resp.StatusCode != http.StatusOK || star || tooBig || lifetime(resp.Header) <= originAge(resp.Header) {
		return nil
	}

	for _, name := range vary {
		// A origem varia por um cabeçalho que o cliente mandou e ela não recebeu: não guarda.
		// ponytail: ainda entrega a resposta; a T3 refaz a busca com o cabeçalho.
		if len(in.Header.Values(name)) > 0 && len(out.Header.Values(name)) == 0 {
			return nil
		}
	}

	writer, err := e.store.Begin(store.Meta{
		Primary:      admission.Key,
		Variant:      variantKey(admission.Key, keyedNames(admission.Site, vary), out.Header),
		Status:       resp.StatusCode,
		Header:       resp.Header.Clone(),
		VaryNames:    vary,
		RequestTime:  requested,
		ResponseTime: time.Now(),
		Stamp:        uint64(requested.UnixNano()),
	})

	if err != nil {
		e.storeFailed(err)

		return nil
	}

	return writer
}

// deliver repassa a resposta da origem e, com writer, grava o corpo enquanto transmite.
func (e *Engine) deliver(w http.ResponseWriter, resp *http.Response, cacheStatus string, writer *store.Writer) {
	defer func() {
		if writer != nil {
			writer.Abort()
		}
	}()

	stripHopByHop(resp.Header)
	writeHeader(w.Header(), resp.Header, cacheStatus)
	w.WriteHeader(resp.StatusCode)

	controller := http.NewResponseController(w)
	buffer := make([]byte, 32<<10)
	var stored int64

	for {
		read, readErr := resp.Body.Read(buffer)

		if writer != nil && read > 0 {
			stored += int64(read)
			_, err := writer.Write(buffer[:read])

			switch {
			case err != nil:
				e.storeFailed(err)
				writer.Abort()
				writer = nil
			case e.MaxObjectSize > 0 && stored > e.MaxObjectSize:
				writer.Abort()
				writer = nil
			case stored == resp.ContentLength:
				// Grava antes do último pedaço: quem já recebeu tudo encontra o objeto.
				e.commit(writer)
				writer = nil
			}
		}

		if _, err := w.Write(buffer[:read]); err != nil {
			panic(http.ErrAbortHandler)
		}

		if resp.ContentLength < 0 {
			controller.Flush()
		}

		if errors.Is(readErr, io.EOF) {
			break
		}

		if readErr != nil {
			// Abortar a conexão mostra o corte ao cliente; encerrar normalmente o esconderia.
			slog.Error("origem cortou a resposta", "error", readErr)
			panic(http.ErrAbortHandler)
		}
	}

	if writer != nil {
		e.commit(writer)
		writer = nil
	}
}

func (e *Engine) roundTrip(site *config.Site, req *http.Request) (*http.Response, error) {
	started := time.Now()
	resp, err := e.fetch(site, req)

	if err != nil {
		return nil, err
	}

	e.originDuration.Observe(time.Since(started).Seconds())
	e.originRequests.Inc(site.Hosts[0], strconv.Itoa(resp.StatusCode))

	return resp, nil
}

func (e *Engine) fail(w http.ResponseWriter, site *config.Site, err error, cacheStatus string) string {
	status := http.StatusBadGateway

	var network net.Error

	switch {
	case errors.Is(err, origin.ErrBlockedAddress):
		e.blocked.Inc(site.Hosts[0])
	case errors.As(err, &network) && network.Timeout():
		status = http.StatusGatewayTimeout
	}

	slog.Error("falha na origem", "host", site.Hosts[0], "status", status, "error", err)
	w.Header().Set("Cache-Status", cacheStatus)
	http.Error(w, http.StatusText(status), status)

	return "error"
}

func (e *Engine) commit(writer *store.Writer) {
	if err := writer.Commit(); err != nil {
		e.storeFailed(err)

		return
	}

	e.measureStore()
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

// keyedNames são os cabeçalhos que entram na chave: Vary conhecido, Origin e forward_headers.
func keyedNames(site *config.Site, vary []string) []string {
	names := append([]string{"Origin"}, vary...)
	names = append(names, site.ForwardHeaders...)

	slices.Sort(names)

	return slices.Compact(names)
}

// serveStored só recebe status 200: http.ServeContent resolve HEAD, Range e condicionais.
func serveStored(w http.ResponseWriter, r *http.Request, meta store.Meta, body io.ReadSeeker, age, ttl time.Duration) {
	header := meta.Header.Clone()
	header.Del("Content-Length")

	writeHeader(w.Header(), header, "borda; hit; ttl="+strconv.Itoa(int(ttl.Seconds())))
	w.Header().Set("Age", strconv.Itoa(int(age.Seconds())))

	modified, err := http.ParseTime(header.Get("Last-Modified"))

	if err != nil {
		modified = time.Time{}
	}

	http.ServeContent(w, r, "", modified, body)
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
