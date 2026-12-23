package e2e_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
)

// varying responde com o valor do cabeçalho e o declara no Vary.
func varying(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cacheable("valor="+r.Header.Get(name), "Vary", name)(w, r)
	}
}

func TestVaryFirstRequestForwardsHeader(t *testing.T) {
	tests := []struct {
		name   string
		header string
		value  string
		// first é o número de buscas da primeira requisição: o descartável só vai à origem depois que ela o cita.
		first int64
	}{
		{"unknown", "X-Foo", "a", 1},
		{"droppable", "Sec-CH-UA-Mobile", "?1", 2},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := start(t, varying(test.header), nil)

			if resp, body := e.get(t, "/", test.header, test.value); body != "valor="+test.value || !strings.Contains(resp.Header.Get("Cache-Status"), "stored") {
				t.Errorf("first: %q %q", resp.Header.Get("Cache-Status"), body)
			}

			if e.fetches.Load() != test.first {
				t.Errorf("fetches = %d, want %d", e.fetches.Load(), test.first)
			}

			if resp, body := e.get(t, "/", test.header, test.value); body != "valor="+test.value || !strings.HasPrefix(resp.Header.Get("Cache-Status"), "edgeling; hit") {
				t.Errorf("second: %q %q", resp.Header.Get("Cache-Status"), body)
			}

			if _, body := e.get(t, "/"); body != "valor=" {
				t.Errorf("without the header got %q", body)
			}

			if _, body := e.get(t, "/", test.header, "outro"); body != "valor=outro" {
				t.Errorf("another value got %q", body)
			}

			if e.fetches.Load() != test.first+2 {
				t.Errorf("fetches = %d, want %d", e.fetches.Load(), test.first+2)
			}
		})
	}
}

// Um desconhecido citado no Vary não abre caminho para outro que a origem não citou.
func TestVaryCoversEveryUnknownHeader(t *testing.T) {
	e := start(t, varying("X-Foo"), nil)

	for range 2 {
		resp, _ := e.get(t, "/", "X-Foo", "a", "X-Evil", "1")

		if got := resp.Header.Get("Cache-Status"); !strings.HasPrefix(got, "edgeling; fwd=bypass") || strings.Contains(got, "stored") {
			t.Errorf("Cache-Status = %q", got)
		}
	}

	e.expectMetric(t, "edgeling_store_objects 0")
}

// O Vary que muda a cada resposta não pode prender o edgeling refazendo a busca.
func TestVaryRefetchesOnlyOnce(t *testing.T) {
	var count atomic.Int64

	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		cacheable("ola", "Vary", []string{"DNT", "Sec-CH-UA"}[count.Add(1)%2])(w, r)
	}, nil)

	resp, body := e.get(t, "/", "DNT", "1", "Sec-CH-UA", "x")

	if e.fetches.Load() != 2 || body != "ola" || strings.Contains(resp.Header.Get("Cache-Status"), "stored") {
		t.Errorf("fetches = %d, body = %q, Cache-Status = %q", e.fetches.Load(), body, resp.Header.Get("Cache-Status"))
	}
}

func TestApiKeyPassesThrough(t *testing.T) {
	var count atomic.Int64
	var both sync.WaitGroup
	both.Add(2)

	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") == "" {
			http.Error(w, "sem chave", http.StatusUnauthorized)

			return
		}

		if r.URL.Path == "/api/juntos" {
			// Só responde com as duas aqui dentro: se uma esperasse pela outra, o teste travaria.
			both.Done()
			both.Wait()
		}

		w.Header().Set("Cache-Control", "private, max-age=60")
		fmt.Fprintf(w, "%s %d", r.Header.Get("X-Api-Key"), count.Add(1))
	}, nil)

	resp, body := e.get(t, "/api/pedidos", "X-Api-Key", "abc")

	if resp.StatusCode != http.StatusOK || body != "abc 1" || resp.Header.Get("Cache-Status") != `edgeling; fwd=bypass; detail="header:x-api-key"` {
		t.Errorf("status = %d, body = %q, Cache-Status = %q", resp.StatusCode, body, resp.Header.Get("Cache-Status"))
	}

	bodies := make(chan string, 2)

	for range 2 {
		go func() {
			_, body := e.get(t, "/api/juntos", "X-Api-Key", "abc")
			bodies <- body
		}()
	}

	if first, second := <-bodies, <-bodies; first == second {
		t.Errorf("two clients got the same response %q", first)
	}

	if resp, _ := e.get(t, "/api/pedidos"); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the key: status = %d", resp.StatusCode)
	}

	e.expectMetric(t, "edgeling_store_objects 0")
}

func TestGzipOnlyOrigin(t *testing.T) {
	var compressed bytes.Buffer

	writer := gzip.NewWriter(&compressed)
	io.WriteString(writer, "ola")
	writer.Close()

	for _, vary := range []string{"Accept-Encoding", ""} {
		t.Run("vary="+vary, func(t *testing.T) {
			e := start(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "max-age=60")

				if vary != "" {
					w.Header().Set("Vary", vary)
				}

				if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
					io.WriteString(w, "ola")

					return
				}

				w.Header().Set("Content-Encoding", "gzip")
				w.Write(compressed.Bytes())
			}, nil)

			for range 2 {
				if resp, body := e.get(t, "/", "Accept-Encoding", "gzip, br"); resp.Header.Get("Content-Encoding") != "gzip" || body != compressed.String() {
					t.Errorf("gzip client got %q %q", resp.Header.Get("Content-Encoding"), body)
				}

				if resp, body := e.get(t, "/"); resp.Header.Get("Content-Encoding") != "" || body != "ola" {
					t.Errorf("plain client got %q %q", resp.Header.Get("Content-Encoding"), body)
				}
			}

			if e.fetches.Load() != 2 {
				t.Errorf("fetches = %d, want 2", e.fetches.Load())
			}
		})
	}
}

func TestOriginHeaderKeyed(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		cacheable("ola", "Access-Control-Allow-Origin", r.Header.Get("Origin"))(w, r)
	}, nil)

	for _, origin := range []string{"https://evil.test", "https://app.test", "https://app.test"} {
		resp, _ := e.get(t, "/", "Origin", origin)

		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("%s got %q", origin, got)
		}
	}

	if e.fetches.Load() != 2 {
		t.Errorf("fetches = %d, want 2", e.fetches.Load())
	}
}

func TestSiteHeaderLists(t *testing.T) {
	site := config.Site{ForwardHeaders: []string{"X-Requested-With"}, DropHeaders: []string{"X-Amzn-Trace-Id"}}
	e := startSite(t, site, func(w http.ResponseWriter, r *http.Request) {
		cacheable(r.Header.Get("X-Requested-With")+"|"+r.Header.Get("X-Amzn-Trace-Id"))(w, r)
	}, nil)

	for i, trace := range []string{"1", "2"} {
		resp, body := e.get(t, "/", "X-Requested-With", "fetch", "X-Amzn-Trace-Id", trace)

		if hit := strings.HasPrefix(resp.Header.Get("Cache-Status"), "edgeling; hit"); body != "fetch|" || hit != (i == 1) {
			t.Errorf("request %d: %q %q", i+1, resp.Header.Get("Cache-Status"), body)
		}
	}

	if _, body := e.get(t, "/"); body != "|" {
		t.Errorf("without the forwarded header got %q", body)
	}
}

// Num POST a troca de método é assunto da API; a troca de URL continua proibida.
func TestMethodOverrideOnlyOnWrites(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Header.Get("X-HTTP-Method-Override")+"|"+r.Header.Get("X-Original-URL"))
	}, nil)

	for method, want := range map[string]string{http.MethodPost: "PUT|", http.MethodGet: "|"} {
		_, body := e.send(t, method, "/", "X-HTTP-Method-Override", "PUT", "X-Original-URL", "/admin", "Cache-Control", "no-store")

		if body != want {
			t.Errorf("%s: origin saw %q, want %q", method, body, want)
		}
	}
}

func TestInterimResponseReachesClient(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</a.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		cacheable("ola")(w, r)
	}, nil)

	for i, want := range []int{1, 0} {
		hints := 0
		req, _ := http.NewRequest(http.MethodGet, e.url, nil)
		req.Host = "site.test"
		resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			Got1xxResponse: func(code int, header textproto.MIMEHeader) error {
				if code == http.StatusEarlyHints && header.Get("Link") != "" {
					hints++
				}

				return nil
			},
		})))

		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if hints != want || resp.Header.Get("Link") != "" {
			t.Errorf("request %d: hints = %d, Link = %q", i+1, hints, resp.Header.Get("Link"))
		}
	}
}

func TestInterimResponseSkipsHTTP10(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		cacheable("ola")(w, r)
	}, nil)
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.url, "http://"))

	if err != nil {
		t.Fatal(err)
	}

	defer conn.Close()

	io.WriteString(conn, "GET / HTTP/1.0\r\nHost: site.test\r\n\r\n")

	if line, _ := bufio.NewReader(conn).ReadString('\n'); line != "HTTP/1.0 200 OK\r\n" {
		t.Errorf("first line = %q", line)
	}
}

func TestUpgrade(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "" {
			io.WriteString(w, "sem upgrade")

			return
		}

		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Upgrade", r.Header.Get("Upgrade"))
		w.WriteHeader(http.StatusSwitchingProtocols)
		conn, buffered, err := http.NewResponseController(w).Hijack()

		if err != nil {
			t.Error(err)

			return
		}

		defer conn.Close()

		line, _ := buffered.ReadString('\n')
		io.WriteString(conn, "eco "+line)
	}, nil)

	// h2c abriria um túnel até a origem, por fora da admissão e da tabela de cabeçalhos.
	for protocol, want := range map[string]int{"websocket": http.StatusSwitchingProtocols, "h2c": http.StatusOK} {
		t.Run(protocol, func(t *testing.T) {
			conn, err := net.Dial("tcp", strings.TrimPrefix(e.url, "http://"))

			if err != nil {
				t.Fatal(err)
			}

			defer conn.Close()

			fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: site.test\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", protocol)

			reader := bufio.NewReader(conn)
			resp, err := http.ReadResponse(reader, nil)

			if err != nil {
				t.Fatal(err)
			}

			if resp.StatusCode != want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, want)
			}

			if want != http.StatusSwitchingProtocols {
				return
			}

			io.WriteString(conn, "ola\n")

			if line, _ := reader.ReadString('\n'); line != "eco ola\n" {
				t.Errorf("tunnel returned %q", line)
			}
		})
	}
}
