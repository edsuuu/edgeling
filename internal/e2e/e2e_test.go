package e2e_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/edsuuu/edgeling/internal/admin"
	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/engine"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/origin"
	"github.com/edsuuu/edgeling/internal/purge"
	"github.com/edsuuu/edgeling/internal/store"
)

type edge struct {
	url      string
	client   *http.Client
	engine   *engine.Engine
	guard    *guard.Guard
	marks    *purge.Marks
	admin    http.Handler // a API do listener de admin, com purgeToken
	registry *metrics.Registry
	fetches  *atomic.Int64
}

// client não negocia gzip por conta própria nem segue redirect: o teste vê o que o edgeling mandou.
var client = &http.Client{
	Transport:     &http.Transport{DisableCompression: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// start monta o edgeling na frente de uma origem falsa. fetch nil usa o transporte real.
func start(t *testing.T, handler http.HandlerFunc, fetch engine.FetchFunc) edge {
	t.Helper()

	return startSite(t, config.Site{}, handler, fetch)
}

// startSite aceita as opções do site; host e origem são preenchidos aqui.
func startSite(t *testing.T, site config.Site, handler http.HandlerFunc, fetch engine.FetchFunc) edge {
	t.Helper()

	fetches := &atomic.Int64{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		handler(w, r)
	}))
	t.Cleanup(upstream.Close)

	site.Hosts = []string{"site.test"}
	site.Origin = upstream.URL
	sites := []config.Site{site}

	if fetch == nil {
		transport, err := origin.NewTransport(sites[0])

		if err != nil {
			t.Fatal(err)
		}

		fetch = func(_ *config.Site, req *http.Request) (*http.Response, error) {
			return transport.RoundTrip(req)
		}
	}

	dir := t.TempDir()
	objects, err := store.Open(dir, 1<<20)

	if err != nil {
		t.Fatal(err)
	}

	marks, err := purge.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	registry := metrics.New()
	admission := guard.New(sites)
	front := engine.New(objects, admission, marks, registry, fetch)
	server := httptest.NewServer(front)
	t.Cleanup(server.Close)

	return edge{
		url: server.URL, client: client, engine: front, guard: admission, marks: marks, registry: registry, fetches: fetches,
		admin: admin.New(registry, admission, marks, purgeToken, "local", nil),
	}
}

// overHTTP2 atende a mesmo edgeling em TLS com HTTP/2, como todo navegador a encontra.
func (e edge) overHTTP2(t *testing.T) edge {
	t.Helper()

	server := httptest.NewUnstartedServer(e.engine)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)

	e.url = server.URL
	e.client = server.Client()

	return e
}

// get pede com Host site.test; headers vem em pares nome, valor.
func (e edge) get(t *testing.T, path string, headers ...string) (*http.Response, string) {
	t.Helper()

	return e.send(t, http.MethodGet, path, headers...)
}

func (e edge) send(t *testing.T, method, path string, headers ...string) (*http.Response, string) {
	t.Helper()

	req, err := http.NewRequest(method, e.url+path, nil)

	if err != nil {
		t.Fatal(err)
	}

	req.Host = "site.test"

	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]

			continue
		}

		req.Header.Set(headers[i], headers[i+1])
	}

	resp, err := e.client.Do(req)

	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)

	if err != nil {
		t.Fatal(err)
	}

	return resp, string(body)
}

func (e edge) exposition(t *testing.T) string {
	t.Helper()

	var output strings.Builder

	if _, err := e.registry.WriteTo(&output); err != nil {
		t.Fatal(err)
	}

	return output.String()
}

func (e edge) expectMetric(t *testing.T, line string) {
	t.Helper()

	if output := e.exposition(t); !strings.Contains(output, line+"\n") {
		t.Errorf("missing %q in:\n%s", line, output)
	}
}

func cacheable(body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")

		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}

		io.WriteString(w, body)
	}
}

func TestE2EMissThenHit(t *testing.T) {
	e := start(t, cacheable("ola", "Surrogate-Key", "interna"), nil)

	first, body := e.get(t, "/a?b=1")

	if first.Header.Get("Cache-Status") != "edgeling; fwd=miss; stored" || body != "ola" {
		t.Errorf("first: %q %q", first.Header.Get("Cache-Status"), body)
	}

	second, body := e.get(t, "/a?b=1")

	if !strings.HasPrefix(second.Header.Get("Cache-Status"), "edgeling; hit; ttl=") || body != "ola" {
		t.Errorf("second: %q %q", second.Header.Get("Cache-Status"), body)
	}

	if second.Header.Get("Age") == "" || second.Header.Get("Surrogate-Key") != "" || first.Header.Get("Surrogate-Key") != "" {
		t.Errorf("headers: %v", second.Header)
	}

	if e.fetches.Load() != 1 {
		t.Errorf("origin requests = %d, want 1", e.fetches.Load())
	}
}

func TestE2EUnknownHost421(t *testing.T) {
	e := start(t, cacheable("ola"), nil)

	resp, _ := e.get(t, "/", "Host", "outro.test")

	if resp.StatusCode != http.StatusMisdirectedRequest || e.fetches.Load() != 0 {
		t.Errorf("status = %d, fetches = %d", resp.StatusCode, e.fetches.Load())
	}

	e.expectMetric(t, `edgeling_guard_rejected_total{reason="unknown_host"} 1`)
}

func TestE2EUnknownHeaderBypass(t *testing.T) {
	var key atomic.Value

	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		key.Store(r.Header.Get("X-Api-Key"))
		cacheable("segredo")(w, r)
	}, nil)

	for range 2 {
		resp, _ := e.get(t, "/api", "X-Api-Key", "abc")

		if got := resp.Header.Get("Cache-Status"); got != `edgeling; fwd=bypass; detail="header:x-api-key"` {
			t.Errorf("Cache-Status = %q", got)
		}
	}

	if key.Load() != "abc" || e.fetches.Load() != 2 {
		t.Errorf("key = %v, fetches = %d", key.Load(), e.fetches.Load())
	}

	// Nada do que a chave buscou fica no cache.
	e.get(t, "/api")

	if e.fetches.Load() != 3 {
		t.Errorf("fetches = %d, want 3", e.fetches.Load())
	}
}

func TestE2EBlockedOrigin502(t *testing.T) {
	e := start(t, cacheable("ola"), func(*config.Site, *http.Request) (*http.Response, error) {
		return nil, origin.ErrBlockedAddress
	})

	resp, _ := e.get(t, "/")

	if resp.StatusCode != http.StatusBadGateway || resp.Header.Get("Cache-Status") != "edgeling; fwd=miss" {
		t.Errorf("status = %d, Cache-Status = %q", resp.StatusCode, resp.Header.Get("Cache-Status"))
	}

	e.expectMetric(t, `edgeling_origin_blocked_total{site="site.test"} 1`)
}

func TestMetricsMatchTraffic(t *testing.T) {
	e := start(t, cacheable("ola"), nil)

	for range 10 {
		e.get(t, "/")
	}

	e.expectMetric(t, `edgeling_requests_total{site="site.test",cache="miss"} 1`)
	e.expectMetric(t, `edgeling_requests_total{site="site.test",cache="hit"} 9`)
	e.expectMetric(t, `edgeling_origin_requests_total{site="site.test",code="200"} 1`)
	e.expectMetric(t, `edgeling_store_objects 1`)
}

func TestE2ENeverShared(t *testing.T) {
	bearer := []string{"Authorization", "Bearer x"}
	noStore := []string{"Cache-Control", "no-store"}

	tests := []struct {
		name   string
		origin []string
		first  []string
		second []string
	}{
		{"private", []string{"Cache-Control", "private, max-age=60"}, nil, nil},
		{"no-store", []string{"Cache-Control", "no-store, max-age=60"}, nil, nil},
		{"no explicit freshness", []string{"Cache-Control", "public"}, nil, nil},
		{"already stale", []string{"Age", "120"}, nil, nil},
		{"set-cookie", []string{"Set-Cookie", "sessao=1"}, nil, nil},
		{"vary star", []string{"Vary", "*"}, nil, nil},
		{"authorization is not stored", nil, bearer, nil},
		{"request no-store", nil, noStore, nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := start(t, cacheable("ola", test.origin...), nil)

			e.get(t, "/", test.first...)
			e.get(t, "/", test.second...)

			if e.fetches.Load() != 2 {
				t.Errorf("fetches = %d, want 2", e.fetches.Load())
			}
		})
	}

	t.Run("authorization does not read the cache", func(t *testing.T) {
		e := start(t, cacheable("ola"), nil)

		e.get(t, "/")
		e.get(t, "/", bearer...)

		if e.fetches.Load() != 2 {
			t.Errorf("fetches = %d, want 2", e.fetches.Load())
		}
	})
}

func TestE2EVariants(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		cacheable(r.Header.Get("Accept-Language")+"|"+r.Header.Get("Origin"), "Vary", "Accept-Language")(w, r)
	}, nil)

	requests := [][]string{
		{"Accept-Language", "pt"},
		{"Accept-Language", "en"},
		{"Accept-Language", "pt", "Origin", "https://outro.test"},
	}

	for range 2 {
		for _, headers := range requests {
			origin := ""

			if len(headers) == 4 {
				origin = headers[3]
			}

			if _, body := e.get(t, "/", headers...); body != headers[1]+"|"+origin {
				t.Errorf("%v got %q", headers, body)
			}
		}
	}

	if e.fetches.Load() != 3 {
		t.Errorf("fetches = %d, want 3", e.fetches.Load())
	}
}

func TestE2ETruncatedBodyNotStored(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		io.WriteString(w, "metade")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}, nil)

	for range 2 {
		req, _ := http.NewRequest(http.MethodGet, e.url, nil)
		req.Host = "site.test"
		resp, err := client.Do(req)

		if err != nil {
			continue
		}

		if _, err := io.ReadAll(resp.Body); err == nil {
			t.Error("truncated body looked complete")
		}

		resp.Body.Close()
	}

	if e.fetches.Load() != 2 {
		t.Errorf("fetches = %d, want 2", e.fetches.Load())
	}
}

func TestE2EPostBypass(t *testing.T) {
	var seen atomic.Value

	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen.Store(r.Method + "|" + r.Header.Get("Content-Type") + "|" + string(body) + "|" + r.Header.Get("X-Forwarded-Host") + "|" + r.Header.Get("X-Original-Url"))
		cacheable("feito")(w, r)
	}, nil)

	for range 2 {
		req, _ := http.NewRequest(http.MethodPost, e.url+"/pedidos", strings.NewReader("a=1"))
		req.Host = "site.test"
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("X-Forwarded-Host", "evil.test")
		req.Header.Set("X-Original-Url", "/admin")

		resp, err := client.Do(req)

		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if got := resp.Header.Get("Cache-Status"); got != "edgeling; fwd=bypass" {
			t.Errorf("Cache-Status = %q", got)
		}
	}

	if seen.Load() != "POST|text/plain|a=1|site.test|" || e.fetches.Load() != 2 {
		t.Errorf("origin saw %v, fetches = %d", seen.Load(), e.fetches.Load())
	}
}
