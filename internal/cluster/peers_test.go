package cluster

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	os.Exit(m.Run())
}

// grid são três nós na frente de uma origem. Ninguém consulta ninguém sozinho: o teste chama talk.
type grid struct {
	t       *testing.T
	origin  *httptest.Server
	body    atomic.Value // o que a origem responde
	fetches atomic.Int64 // GETs que chegaram nela
	certs   string
	routing string
	nodes   []*node
}

type node struct {
	*Cluster
	name     string
	dir      string
	engine   *engine.Engine
	marks    *purge.Marks
	admin    http.Handler
	registry *metrics.Registry
	alive    bool
}

// newGrid sobe os nós sem que um saiba do outro. handler nil usa a origem padrão: GET cacheável por 10 minutos e
// escrita que responde 200.
func newGrid(t *testing.T, routing string, handler http.HandlerFunc) *grid {
	t.Helper()

	g := &grid{t: t, certs: t.TempDir(), routing: routing}
	g.body.Store("v1")
	g.origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			g.fetches.Add(1)
			w.Header().Set("Cache-Control", "max-age=600")
		}

		if handler != nil {
			handler(w, r)

			return
		}

		io.WriteString(w, g.body.Load().(string))
	}))
	t.Cleanup(g.origin.Close)

	if _, _, err := InitCA(g.certs); err != nil {
		t.Fatal(err)
	}

	if _, _, err := IssueCert(g.certs, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}

	var listeners []net.Listener

	for range 3 {
		listener, err := net.Listen("tcp", "127.0.0.1:0")

		if err != nil {
			t.Fatal(err)
		}

		listeners = append(listeners, listener)
		g.nodes = append(g.nodes, &node{name: listener.Addr().String(), dir: t.TempDir()})
	}

	for i, n := range g.nodes {
		g.start(n, listeners[i])
	}

	return g
}

// ready é um grid em que todos já se conhecem.
func ready(t *testing.T, routing string, handler http.HandlerFunc) *grid {
	t.Helper()

	g := newGrid(t, routing, handler)
	g.settle()

	return g
}

func (g *grid) config(n *node) config.Cluster {
	cfg := config.Cluster{
		Self: n.name, Routing: g.routing, CAFile: filepath.Join(g.certs, caCertName),
		CertFile: filepath.Join(g.certs, "127.0.0.1.pem"), KeyFile: filepath.Join(g.certs, "127.0.0.1.key"),
	}

	for _, other := range g.nodes {
		if other != n {
			cfg.Peers = append(cfg.Peers, other.name)
		}
	}

	return cfg
}

// start liga o nó com o que houver no diretório dele. listener nil abre a mesma porta de antes.
func (g *grid) start(n *node, listener net.Listener) {
	g.t.Helper()

	check := func(err error) {
		g.t.Helper()

		if err != nil {
			g.t.Fatal(err)
		}
	}

	sites := []config.Site{{Hosts: []string{"site.test"}, Origin: g.origin.URL}}
	transport, err := origin.NewTransport(sites[0])
	check(err)

	objects, err := store.Open(n.dir, 1<<20)
	check(err)

	n.marks, err = purge.Open(n.dir)
	check(err)

	n.registry = metrics.New()
	admission := guard.New(sites)
	n.engine = engine.New(objects, admission, n.marks, n.registry, func(_ *config.Site, req *http.Request) (*http.Response, error) {
		return transport.RoundTrip(req)
	})

	n.Cluster, err = New(g.config(n), n.dir, n.marks, n.engine, n.registry)
	check(err)

	n.admin = admin.New(n.registry, admission, n.marks, "segredo", n.name, n.Broadcast)

	if listener == nil {
		listener, err = net.Listen("tcp", n.name)
		check(err)
	}

	server := n.Server()
	server.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	n.alive = true

	go server.ServeTLS(listener, "", "")

	g.t.Cleanup(func() { server.Close() })
}

func (g *grid) stop(n *node) {
	n.alive = false
	n.Server().Close()
	n.transport.CloseIdleConnections()
	n.control.CloseIdleConnections()
}

// talk faz cada nó de pé consultar todos os outros uma vez, como Run faz a cada segundo.
func (g *grid) talk() {
	for _, n := range g.nodes {
		if n.alive {
			n.each(func(p *peer) { n.sync(context.Background(), p) })
		}
	}
}

// settle dá as voltas que bastam para todos ficarem prontos e se encaminharem requisições.
func (g *grid) settle() {
	g.t.Helper()

	for range 2 + enough {
		g.talk()
	}

	for _, n := range g.nodes {
		if n.alive && !n.Ready() {
			g.t.Fatalf("%s is not ready", n.name)
		}
	}
}

// owned devolve um caminho cujo dono é n, visto por quem conhece todos.
func (g *grid) owned(n *node, scheme string) string {
	names := []string{g.nodes[0].name, g.nodes[1].name, g.nodes[2].name}

	for i := range 1000 {
		path := "/artigo/" + string(rune('a'+i%26)) + strings.Repeat("x", i/26)

		if Owner(scheme+"://site.test"+path, names) == n.name {
			return path
		}
	}

	g.t.Fatal("no key for the node")

	return ""
}

func (n *node) send(scheme, method, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Host = "site.test"

	if scheme == "https" {
		req.TLS = &tls.ConnectionState{}
	}

	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	recorder := httptest.NewRecorder()
	n.engine.ServeHTTP(recorder, req)

	return recorder
}

func (n *node) get(path string, headers ...string) *httptest.ResponseRecorder {
	return n.send("http", http.MethodGet, path, headers...)
}

// local pergunta ao cache deste nó, sem encaminhar.
func (n *node) local(path string) string {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "site.test"
	recorder := httptest.NewRecorder()
	n.engine.ServeLocal(recorder, req)

	return recorder.Header().Get("Cache-Status")
}

type answered struct {
	Applied []string
	Pending []string
}

func (g *grid) purge(n *node, body string) (status int, answer answered) {
	g.t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/purge", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer segredo")
	recorder := httptest.NewRecorder()
	n.admin.ServeHTTP(recorder, req)

	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		g.t.Fatal(err)
	}

	slices.Sort(answer.Applied)
	slices.Sort(answer.Pending)

	return recorder.Code, answer
}

func (g *grid) names(nodes ...*node) (names []string) {
	for _, n := range nodes {
		names = append(names, n.name)
	}

	slices.Sort(names)

	return names
}

// expect confere corpo e origem da resposta em cada nó.
func (g *grid) expect(path, body string, hit bool, nodes ...*node) {
	g.t.Helper()

	for i, n := range nodes {
		response := n.get(path)
		status := response.Header().Get("Cache-Status")

		if response.Code != http.StatusOK || response.Body.String() != body || strings.HasPrefix(status, "edgeling; hit") != hit {
			g.t.Errorf("node %d, %s: %d %q %q; want %q, hit = %v", i, path, response.Code, response.Body, status, body, hit)
		}
	}
}

func (g *grid) expectFetches(want int64) {
	g.t.Helper()

	if got := g.fetches.Load(); got != want {
		g.t.Errorf("fetches = %d, want %d", got, want)
	}
}

func (n *node) expectMetric(t *testing.T, line string) {
	t.Helper()

	var text strings.Builder

	n.registry.WriteTo(&text)

	if !strings.Contains(text.String(), line+"\n") {
		t.Errorf("metric %q not found", line)
	}
}

func isHit(status string) bool {
	return strings.HasPrefix(status, "edgeling; hit")
}

// Antes de ouvir os outros, um nó pode ter perdido uma invalidação: atende, mas não lê o cache.
func TestNotReadyDoesNotReadCache(t *testing.T) {
	g := newGrid(t, "none", nil)
	n := g.nodes[0]

	for range 2 {
		if status := n.local("/a"); isHit(status) {
			t.Fatalf("cache read before the first sync: %q", status)
		}
	}

	g.settle()

	if status := n.local("/a"); !isHit(status) {
		t.Errorf("first contact emptied the cache: %q", status)
	}
}

// Sem alcançar ninguém, o nó acaba servindo o próprio cache.
func TestReadyAlone(t *testing.T) {
	g := newGrid(t, "hash", nil)
	n := g.nodes[0]
	g.stop(g.nodes[1])
	g.stop(g.nodes[2])
	g.talk()

	if n.Ready() {
		t.Fatal("ready after a single failure")
	}

	g.talk()

	if !n.Ready() {
		t.Fatal("never ready alone")
	}

	n.get("/a")
	g.expect("/a", "v1", true, n)
}
