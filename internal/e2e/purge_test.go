package e2e_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edsuuu/edgeling/internal/admin"
)

const purgeToken = "token-de-teste"

// purge chama a API do listener de admin; authorization vazio não manda o cabeçalho.
func (e edge) purge(t *testing.T, authorization, body string) (int, string) {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/purge", strings.NewReader(body))

	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	recorder := httptest.NewRecorder()
	e.admin.ServeHTTP(recorder, req)

	return recorder.Code, recorder.Body.String()
}

func (e edge) mustPurge(t *testing.T, body string) {
	t.Helper()

	if status, response := e.purge(t, "Bearer "+purgeToken, body); status != http.StatusOK {
		t.Fatalf("purge %s: %d %s", body, status, response)
	}
}

// expectCache confere se cada caminho sai do cache ou volta à origem.
func (e edge) expectCache(t *testing.T, hit bool, paths ...string) {
	t.Helper()

	for _, path := range paths {
		resp, _ := e.get(t, path)

		if got := resp.Header.Get("Cache-Status"); strings.HasPrefix(got, "edgeling; hit") != hit {
			t.Errorf("%s: Cache-Status = %q, want hit = %v", path, got, hit)
		}
	}
}

func TestPurgeURLBothSchemes(t *testing.T) {
	e := start(t, cacheable("ola"), nil)
	secure := e.overHTTP2(t)

	for _, side := range []edge{e, secure} {
		side.get(t, "/a")
		side.get(t, "/a?v=2")
		side.expectCache(t, true, "/a", "/a?v=2")
	}

	if e.fetches.Load() != 4 {
		t.Fatalf("fetches = %d, want 4: each scheme has its object", e.fetches.Load())
	}

	e.mustPurge(t, `{"url": "https://Site.Test:443/a"}`)

	for _, side := range []edge{e, secure} {
		side.expectCache(t, false, "/a")
		side.expectCache(t, true, "/a?v=2")
	}

	e.expectMetric(t, `edgeling_purges_total{kind="url"} 1`)
}

// A URL do purge é montada como a chave: quem escreve o acento cru alcança o que o navegador pediu codificado.
func TestPurgeEncodedURL(t *testing.T) {
	e := start(t, cacheable("ola"), nil)
	e.get(t, "/caf%C3%A9/a%2fb")
	e.mustPurge(t, `{"url": "HTTP://site.test/café/a%2fb#topo"}`)
	e.expectCache(t, false, "/caf%C3%A9/a%2fb")
}

func TestPurgeByTagAndPrefix(t *testing.T) {
	tags := map[string][2]string{
		"/p1": {"Surrogate-Key", "produto home"},
		"/p2": {"Cache-Tag", "home, promo"},
	}
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		headers := tags[r.URL.Path]
		cacheable("ola", headers[0], headers[1])(w, r)
	}, nil)
	paths := []string{"/p1", "/p2", "/docs/a", "/docs/b", "/documento"}

	for _, path := range paths {
		e.get(t, path)
	}

	e.mustPurge(t, `{"tag": "home"}`)
	e.expectCache(t, false, "/p1", "/p2")
	e.expectCache(t, true, "/docs/a", "/docs/b", "/documento")

	e.mustPurge(t, `{"prefix": "https://site.test/docs/"}`)
	e.expectCache(t, false, "/docs/a", "/docs/b")
	e.expectCache(t, true, "/p1", "/p2", "/documento")

	e.mustPurge(t, `{"all": true}`)
	e.expectCache(t, false, paths...)
}

func TestPurgeAuth(t *testing.T) {
	e := start(t, cacheable("ola"), nil)
	e.get(t, "/a")

	for _, authorization := range []string{"", "Bearer errado", "Bearer ", purgeToken, "Basic " + purgeToken} {
		if status, _ := e.purge(t, authorization, `{"all": true}`); status != http.StatusUnauthorized {
			t.Errorf("%q: status = %d", authorization, status)
		}
	}

	// Sem token configurado, ninguém purga.
	req := httptest.NewRequest(http.MethodPost, "/purge", strings.NewReader(`{"all": true}`))
	req.Header.Set("Authorization", "Bearer ")
	recorder := httptest.NewRecorder()
	admin.New(e.registry, e.guard, e.marks, "", "local", nil).ServeHTTP(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("no token configured: status = %d", recorder.Code)
	}

	// No listener público não há rota de purge: host de fora é recusado, e o do site é um POST para a origem.
	if resp, _ := e.send(t, http.MethodPost, "/purge", "Host", "127.0.0.1", "Authorization", "Bearer "+purgeToken); resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("public, admin host: status = %d", resp.StatusCode)
	}

	e.send(t, http.MethodPost, "/purge", "Authorization", "Bearer "+purgeToken)
	e.expectCache(t, true, "/a")
}

func TestPurgeUnknownHost404(t *testing.T) {
	e := start(t, cacheable("ola"), nil)
	e.get(t, "/a")

	for _, body := range []string{
		`{"url": "http://169.254.169.254/"}`,
		`{"url": "http://sitte.test/a"}`,
		`{"url": "http://site.test.evil.test/a"}`,
		`{"prefix": "https://outro.test/"}`,
	} {
		if status, _ := e.purge(t, "Bearer "+purgeToken, body); status != http.StatusNotFound {
			t.Errorf("%s: status = %d", body, status)
		}
	}

	if records, _, _ := e.marks.Since(e.marks.Epoch(), 0); len(records) != 0 {
		t.Errorf("marks created: %v", records)
	}

	e.expectCache(t, true, "/a")

	if e.fetches.Load() != 1 {
		t.Errorf("fetches = %d, want 1", e.fetches.Load())
	}
}

// gate é uma origem em que as duas primeiras respostas esperam o teste liberar. v1, v2… dizem de qual busca veio.
type gate struct {
	count   atomic.Int64
	arrived chan struct{}
	release [2]chan struct{}
	free    [2]func()
}

func newGate() *gate {
	g := &gate{arrived: make(chan struct{}, 8)}

	for i := range g.release {
		g.release[i] = make(chan struct{})
		g.free[i] = sync.OnceFunc(func() { close(g.release[i]) })
	}

	return g
}

// handler manda os cabeçalhos antes de esperar quando early: o voo já conhece as tags.
func (g *gate) handler(early bool, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		call := g.count.Add(1)
		w.Header().Set("Cache-Control", "max-age=60")

		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}

		if early {
			w.(http.Flusher).Flush()
		}

		if call <= 2 {
			g.arrived <- struct{}{}
			<-g.release[call-1]
		}

		fmt.Fprintf(w, "v%d", call)
	}
}

func (g *gate) wait(t *testing.T) {
	t.Helper()

	select {
	case <-g.arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the origin was not asked")
	}
}

func (e edge) background(path string) <-chan string {
	result := make(chan string, 1)

	go func() {
		req, _ := http.NewRequest(http.MethodGet, e.url+path, nil)
		req.Host = "site.test"
		resp, err := e.client.Do(req)

		if err != nil {
			result <- err.Error()

			return
		}

		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		result <- string(body)
	}()

	return result
}

func TestPurgeDuringFlight(t *testing.T) {
	tests := []struct {
		name, purge string
		early       bool
	}{
		{"url", `{"url": "http://site.test/a"}`, false},
		{"all", `{"all": true}`, false},
		{"tag", `{"tag": "home"}`, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := newGate()
			e := start(t, g.handler(test.early, "Surrogate-Key", "home"), nil)
			t.Cleanup(func() { g.free[0](); g.free[1]() })

			before := e.background("/a")
			g.wait(t)
			e.mustPurge(t, test.purge)

			// Quem chega depois do purge não entra na busca anterior: a origem é chamada com ela ainda parada.
			after := e.background("/a")
			g.wait(t)
			g.free[1]()

			if body := <-after; body != "v2" {
				t.Errorf("after the purge: %q", body)
			}

			g.free[0]()

			if body := <-before; body != "v1" {
				t.Errorf("already waiting: %q", body)
			}

			// A busca antiga terminou por último e não pode tomar o lugar da nova.
			if _, body := e.get(t, "/a"); body != "v2" || e.fetches.Load() != 2 {
				t.Errorf("then: %q, fetches = %d", body, e.fetches.Load())
			}
		})
	}
}
