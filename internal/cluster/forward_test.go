package cluster

import (
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Os três nós pedem a mesma URL e a origem é procurada uma vez.
func TestForwardOneFetch(t *testing.T) {
	g := ready(t, "hash", nil)
	owner := g.nodes[1]
	path := g.owned(owner, "http")
	g.nodes[0].get(path)
	g.expect(path, "v1", true, g.nodes...)
	g.expectFetches(1)

	if status := g.nodes[0].local(path); isHit(status) {
		t.Error("the entry node kept a copy")
	}

	g.nodes[0].expectMetric(t, `edgeling_peer_up{peer="`+owner.name+`"} 1`)
	g.nodes[0].expectMetric(t, `edgeling_peer_forward_total{peer="`+owner.name+`",result="ok"} 2`)
}

// O que entra pelo listener do cluster é atendido ali, mesmo que o dono seja outro.
func TestForwardOnce(t *testing.T) {
	g := ready(t, "hash", nil)
	path := g.owned(g.nodes[2], "http")
	req, err := http.NewRequest(http.MethodGet, "https://"+g.nodes[1].name+path, nil)

	if err != nil {
		t.Fatal(err)
	}

	req.Host = "site.test"
	req.Header.Set(headerClientIP, "192.0.2.7")
	req.Header.Set(headerProto, "http")
	resp, err := g.nodes[0].transport.RoundTrip(req)

	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusOK || !isHit(g.nodes[1].local(path)) || isHit(g.nodes[2].local(path)) {
		t.Errorf("status = %d; the node that received it should have the object, and only it", resp.StatusCode)
	}

	req.Header.Set(headerClientIP, "")

	if resp, err = g.nodes[0].transport.RoundTrip(req); err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("hop without client IP: status = %d", resp.StatusCode)
	}
}

func TestForwardFallback(t *testing.T) {
	g := ready(t, "hash", nil)
	entry, owner := g.nodes[0], g.nodes[1]
	path := g.owned(owner, "http")
	entry.get(path)
	g.stop(owner)

	g.expect(path, "v1", false, entry)
	entry.expectMetric(t, `edgeling_peer_up{peer="`+owner.name+`"} 0`)
	entry.expectMetric(t, `edgeling_peer_forward_total{peer="`+owner.name+`",result="error"} 1`)

	if peer, _ := entry.Route("http://site.test" + path); peer == owner.name {
		t.Error("the dead node still owns the key")
	}
}

// Nó que trava sem fechar a conexão: quando a sonda o dá por fora, quem esperava é atendido aqui.
func TestForwardReleasedWhenPeerHangs(t *testing.T) {
	arrived, release := make(chan struct{}, 2), make(chan struct{})
	first := make(chan struct{}, 1)
	first <- struct{}{}
	g := ready(t, "hash", func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-first:
			arrived <- struct{}{}
			<-release
		default:
		}

		io.WriteString(w, "ola")
	})
	entry, owner := g.nodes[0], g.nodes[1]
	path := g.owned(owner, "http")
	done := make(chan string)

	go func() { done <- entry.get(path).Body.String() }()

	<-arrived
	entry.down(entry.find(owner.name), errPeerDown)

	select {
	case body := <-done:
		if body != "ola" {
			t.Errorf("body = %q", body)
		}
	case <-time.After(10 * time.Second):
		t.Error("still waiting for a dead node")
	}

	// A busca abandonada ainda grava no dono: entrar nela espera o fim, antes de o diretório ser apagado.
	close(release)
	owner.local(path)
}

// O salto não muda a chave nem o que a origem recebe do cliente.
func TestForwardKeepsRequest(t *testing.T) {
	type seen struct{ target, client, agent, key, leaked string }

	got := make(chan seen, 1)
	g := ready(t, "hash", func(w http.ResponseWriter, r *http.Request) {
		got <- seen{r.RequestURI, r.Header.Get("X-Forwarded-For"), r.Header.Get("User-Agent"), r.Header.Get("X-Api-Key"), r.Header.Get("X-Listed")}
		w.Header()["Content-Type"] = nil
		w.Header().Set("Surrogate-Key", "interna")
		io.WriteString(w, "ola")
	})

	// "a;b" some e "%2f" vira "/" em quem reescreve a URL.
	target := "/a%2fb//c?x=1;y=2&z"

	for {
		if _, local := g.nodes[0].Route("http://site.test" + target); !local {
			break
		}

		target += "z"
	}

	response := g.nodes[0].get(target, "User-Agent", "navegador", "X-Api-Key", "k", "Connection", "X-Listed", "X-Listed", "sim", headerClientIP, "203.0.113.9")

	if received, want := <-got, (seen{target, "192.0.2.1", "navegador", "k", ""}); received != want {
		t.Errorf("origin received %+v, want %+v", received, want)
	}

	header := response.Header()

	if _, invented := header["Content-Type"]; invented && header["Content-Type"] != nil || header.Get("Surrogate-Key") != "" {
		t.Errorf("header = %v", header)
	}
}

func TestForwardKeepsScheme(t *testing.T) {
	protos := make(chan string, 10)
	g := ready(t, "hash", func(w http.ResponseWriter, r *http.Request) {
		protos <- r.Header.Get("X-Forwarded-Proto")
		io.WriteString(w, r.Header.Get("X-Forwarded-Proto"))
	})
	entry, owner := g.nodes[0], g.nodes[1]
	path := ""

	// Um caminho que seja de B nos dois esquemas.
	for i := 0; ; i++ {
		path = "/p" + strings.Repeat("x", i)
		plain, _ := entry.Route("http://site.test" + path)
		secure, _ := entry.Route("https://site.test" + path)

		if plain == owner.name && secure == owner.name {
			break
		}
	}

	for _, scheme := range []string{"http", "https"} {
		if body := entry.send(scheme, http.MethodGet, path).Body.String(); body != scheme {
			t.Errorf("%s: body = %q", scheme, body)
		}

		if proto := <-protos; proto != scheme {
			t.Errorf("%s: X-Forwarded-Proto = %q", scheme, proto)
		}
	}

	// O cabeçalho vindo de um cliente não troca o esquema: cada pedido acerta o objeto do próprio.
	for scheme, lie := range map[string]string{"http": "https", "https": "http"} {
		response := entry.send(scheme, http.MethodGet, path, headerProto, lie, headerClientIP, "203.0.113.9")

		if response.Body.String() != scheme || !isHit(response.Header().Get("Cache-Status")) {
			t.Errorf("%s with %s: %q %q", scheme, lie, response.Body, response.Header())
		}
	}

	g.expectFetches(2)

	if objects, _ := storeStats(t, owner); objects != 2 {
		t.Errorf("objects in the owner = %d, want 2", objects)
	}
}

func TestClusterRejectsWithoutClientCert(t *testing.T) {
	g := newGrid(t, "hash", nil)
	foreign := t.TempDir()

	if _, _, err := InitCA(foreign); err != nil {
		t.Fatal(err)
	}

	certFile, keyFile, err := IssueCert(foreign, "127.0.0.1")

	if err != nil {
		t.Fatal(err)
	}

	outsider, err := tls.LoadX509KeyPair(certFile, keyFile)

	if err != nil {
		t.Fatal(err)
	}

	for name, certificates := range map[string][]tls.Certificate{"none": nil, "another authority": {outsider}} {
		client := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, Certificates: certificates}}}
		resp, err := client.Post("https://"+g.nodes[0].name+"/cluster/purge", "application/json", strings.NewReader(`{"kind":"all"}`))

		if err == nil {
			resp.Body.Close()
			t.Errorf("%s: status = %d, want a refused handshake", name, resp.StatusCode)
		}
	}

	if records, _, _ := g.nodes[0].marks.Since(g.nodes[0].marks.Epoch(), 0); len(records) != 0 {
		t.Error("a purge got in")
	}
}

func TestRoutingNone(t *testing.T) {
	g := ready(t, "none", nil)
	path := g.owned(g.nodes[1], "http")

	for _, n := range g.nodes {
		n.get(path)
	}

	g.expectFetches(3)
	g.expect(path, "v1", true, g.nodes...)

	if status, answer := g.purge(g.nodes[0], `{"url": "http://site.test`+path+`"}`); status != http.StatusOK || len(answer.Applied) != 3 {
		t.Errorf("status = %d, answer = %+v", status, answer)
	}

	g.expect(path, "v1", false, g.nodes...)
}
