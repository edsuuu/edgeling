package engine_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/engine"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/purge"
	"github.com/edsuuu/edgeling/internal/store"
)

type edge struct {
	*engine.Engine
	dir     string
	objects *store.Store
	marks   *purge.Marks
	fetches atomic.Int64
}

// newEdge monta o motor com uma origem que é só uma função: sem rede, o relógio de synctest anda sozinho.
func newEdge(t *testing.T, site config.Site, maxBytes int64, answer func(*http.Request) (*http.Response, error)) *edge {
	t.Helper()

	site.Hosts = []string{"site.test"}
	site.Origin = "http://origem.test"
	e := &edge{dir: t.TempDir()}
	objects, err := store.Open(e.dir, maxBytes)

	if err != nil {
		t.Fatal(err)
	}

	e.objects = objects
	e.marks, err = purge.Open(e.dir)

	if err != nil {
		t.Fatal(err)
	}

	e.Engine = engine.New(objects, guard.New([]config.Site{site}), e.marks, metrics.New(), func(_ *config.Site, req *http.Request) (*http.Response, error) {
		e.fetches.Add(1)

		return answer(req)
	})

	return e
}

// client guarda só o resumo do corpo: mil cópias de 4 MB não caberiam na memória.
type client struct {
	header  http.Header
	status  int
	sum     hash.Hash
	size    int
	body    []byte
	first   time.Time
	aborted bool
}

func (c *client) Header() http.Header { return c.header }

func (c *client) WriteHeader(status int) { c.status = status }

func (c *client) Write(p []byte) (int, error) {
	if c.size == 0 && len(p) > 0 {
		c.first = time.Now()
	}

	c.sum.Write(p)
	c.size += len(p)
	c.body = append(c.body, p[:min(len(p), 100-min(100, len(c.body)))]...)

	return len(p), nil
}

func (e *edge) do(req *http.Request) (c *client) {
	c = &client{header: http.Header{}, sum: sha256.New()}

	defer func() {
		if failure := recover(); failure != nil {
			if failure != http.ErrAbortHandler {
				panic(failure)
			}

			c.aborted = true
		}
	}()

	e.ServeHTTP(c, req)

	return c
}

// request aceita caminho ou URL inteira; headers vem em pares nome, valor.
func request(method, target string, headers ...string) *http.Request {
	if strings.HasPrefix(target, "/") {
		target = "http://site.test" + target
	}

	req := httptest.NewRequest(method, target, nil)

	// Num servidor de verdade, RequestURI traz só o caminho.
	req.RequestURI = req.URL.RequestURI()

	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	return req
}

func (e *edge) get(headers ...string) *client {
	return e.do(request(http.MethodGet, "/", headers...))
}

func (e *edge) expectFetches(t *testing.T, want int64) {
	t.Helper()

	if got := e.fetches.Load(); got != want {
		t.Errorf("fetches = %d, want %d", got, want)
	}
}

func (e *edge) expectEmpty(t *testing.T) {
	t.Helper()

	temporary, err := os.ReadDir(filepath.Join(e.dir, "tmp"))

	if err != nil {
		t.Fatal(err)
	}

	if objects, bytes := e.objects.Stats(); objects != 0 || bytes != 0 || len(temporary) != 0 {
		t.Errorf("objects = %d, bytes = %d, temporaries = %d", objects, bytes, len(temporary))
	}
}

func reply(status int, body string, headers ...string) (*http.Response, error) {
	resp := stream(io.NopCloser(strings.NewReader(body)), headers...)
	resp.StatusCode = status
	resp.ContentLength = int64(len(body))

	return resp, nil
}

func stream(body io.ReadCloser, headers ...string) *http.Response {
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: body, ContentLength: -1}

	for i := 0; i < len(headers); i += 2 {
		resp.Header.Set(headers[i], headers[i+1])
	}

	return resp
}

// slow é um corpo que chega um pedaço por pause e termina com end. Como o de verdade, morre com o contexto.
func slow(ctx context.Context, chunk []byte, count int, pause time.Duration, end error) io.ReadCloser {
	reader, writer := io.Pipe()
	stop := context.AfterFunc(ctx, func() { reader.CloseWithError(ctx.Err()) })

	go func() {
		defer stop()

		for range count {
			time.Sleep(pause)

			if _, err := writer.Write(chunk); err != nil {
				return
			}
		}

		if end == errNever {
			<-ctx.Done()
			// O stop do defer pode cancelar o AfterFunc antes de ele rodar: quem lê só é solto se fechar aqui.
			writer.CloseWithError(ctx.Err())

			return
		}

		writer.CloseWithError(end)
	}()

	return reader
}

var (
	errCut   = errors.New("a origem caiu")
	errNever = errors.New("a origem parou de responder")
)

func TestEngineOriginAbortNotStored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			return stream(slow(req.Context(), []byte("metade"), 2, time.Second, errCut), "Cache-Control", "max-age=60"), nil
		})

		results := make(chan *client, 2)

		for range 2 {
			go func() { results <- e.get() }()
		}

		for range 2 {
			if got := <-results; !got.aborted || string(got.body) != "metademetade" {
				t.Errorf("aborted = %v, body = %q", got.aborted, got.body)
			}
		}

		e.expectFetches(t, 1)

		// O cliente é solto antes de o temporário sair do disco.
		synctest.Wait()
		e.expectEmpty(t)
	})
}

// Uma origem muda no meio do corpo não pode prender para sempre quem chega depois.
func TestEngineStalledOriginGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			return stream(slow(req.Context(), []byte("x"), 1, time.Second, errNever), "Cache-Control", "max-age=60"), nil
		})
		started := time.Now()

		if got := e.get(); !got.aborted || time.Since(started) > 2*time.Minute {
			t.Errorf("aborted = %v after %s", got.aborted, time.Since(started))
		}

		// O cliente é solto antes de o temporário sair do disco.
		synctest.Wait()
		e.expectEmpty(t)
	})
}

func TestEngineOversizeStreamNotStored(t *testing.T) {
	tests := []struct {
		name     string
		maxBytes int64
		limit    int64
	}{
		{"max_object_size", 1 << 20, 2500},
		{"full disk", 2500, 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				chunk := bytes.Repeat([]byte("0123456789"), 100)
				want := sha256.Sum256(bytes.Repeat(chunk, 10))
				e := newEdge(t, config.Site{}, test.maxBytes, func(req *http.Request) (*http.Response, error) {
					return stream(slow(req.Context(), chunk, 10, time.Second, nil), "Cache-Control", "max-age=60"), nil
				})
				e.MaxObjectSize = test.limit
				results := make(chan *client, 3)

				for range 3 {
					go func() { results <- e.get() }()
				}

				for range 3 {
					if got := <-results; got.aborted || !bytes.Equal(got.sum.Sum(nil), want[:]) {
						t.Errorf("aborted = %v, size = %d", got.aborted, got.size)
					}
				}

				synctest.Wait()
				e.expectFetches(t, 1)
				e.expectEmpty(t)
			})
		})
	}
}

// Com o tamanho anunciado, nada é gravado nem dividido.
func TestEngineAnnouncedOversizeNotStored(t *testing.T) {
	e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
		return reply(http.StatusOK, "grande demais", "Cache-Control", "max-age=60")
	})
	e.MaxObjectSize = 5

	for range 2 {
		if got := e.get(); string(got.body) != "grande demais" || got.header.Get("Cache-Status") != "edgeling; fwd=miss" {
			t.Errorf("body = %q, Cache-Status = %q", got.body, got.header.Get("Cache-Status"))
		}
	}

	e.expectFetches(t, 2)
	e.expectEmpty(t)
}

func TestRevalidate304Freshens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("If-None-Match") == `"1"` {
				return reply(http.StatusNotModified, "", "ETag", `"1"`, "Cache-Control", "max-age=60", "X-Versao", "nova")
			}

			return reply(http.StatusOK, "corpo", "ETag", `"1"`, "Cache-Control", "max-age=60", "X-Versao", "velha")
		})

		e.get()
		time.Sleep(90 * time.Second)

		if got := e.get(); got.status != http.StatusOK || string(got.body) != "corpo" ||
			got.header.Get("Age") != "0" || got.header.Get("X-Versao") != "nova" ||
			got.header.Get("Cache-Status") != "edgeling; fwd=stale; fwd-status=304" {
			t.Errorf("status = %d, body = %q, headers = %v", got.status, got.body, got.header)
		}

		time.Sleep(30 * time.Second)

		if got := e.get(); got.header.Get("Age") != "30" || got.header.Get("Cache-Status") != "edgeling; hit; ttl=30" {
			t.Errorf("headers = %v", got.header)
		}

		e.expectFetches(t, 2)

		if objects, bytes := e.objects.Stats(); objects != 1 || bytes != 5 {
			t.Errorf("stats = %d %d", objects, bytes)
		}
	})
}

func TestRevalidationOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		answer  func(*http.Request) (*http.Response, error)
		body    string
		fetches int64 // só da revalidação
		objects int
	}{
		{"304 that forbids storing", func(*http.Request) (*http.Response, error) {
			return reply(http.StatusNotModified, "", "Cache-Control", "no-store")
		}, "corpo", 1, 0},
		{"304 of another representation", func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("If-None-Match") != "" {
				return reply(http.StatusNotModified, "", "ETag", `"2"`)
			}

			return reply(http.StatusOK, "outro", "ETag", `"2"`, "Cache-Control", "max-age=60")
		}, "outro", 2, 1},
		{"new version", func(*http.Request) (*http.Response, error) {
			return reply(http.StatusOK, "outro", "Cache-Control", "max-age=60")
		}, "outro", 1, 1},
		{"now private", func(*http.Request) (*http.Response, error) {
			return reply(http.StatusOK, "seu", "Cache-Control", "private")
		}, "seu", 1, 0},
		{"origin error keeps the object", func(*http.Request) (*http.Response, error) {
			return reply(http.StatusServiceUnavailable, "fora")
		}, "fora", 1, 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := true
				e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
					if first {
						first = false

						return reply(http.StatusOK, "corpo", "ETag", `"1"`, "Cache-Control", "max-age=60")
					}

					return test.answer(req)
				})

				e.get()
				time.Sleep(90 * time.Second)

				if got := e.get(); string(got.body) != test.body {
					t.Errorf("body = %q, want %q", got.body, test.body)
				}

				synctest.Wait()
				e.expectFetches(t, 1+test.fetches)

				if objects, _ := e.objects.Stats(); objects != test.objects {
					t.Errorf("objects = %d, want %d", objects, test.objects)
				}
			})
		})
	}
}

// O que a origem responde a um pedido com credencial, cookie ou Range é de quem pediu: o objeto de todos fica.
func TestPersonalResponseKeepsObject(t *testing.T) {
	const shared = "max-age=3600"

	private := func() (*http.Response, error) {
		return reply(http.StatusOK, "seu", "Cache-Control", "private")
	}
	unauthorized := func() (*http.Response, error) {
		return reply(http.StatusUnauthorized, "credencial inválida")
	}
	partial := func() (*http.Response, error) {
		return reply(http.StatusPartialContent, "co", "Content-Range", "bytes 0-1/5")
	}
	session := func() (*http.Response, error) {
		return reply(http.StatusOK, "corpo", "Cache-Control", shared, "Set-Cookie", "sessao=1")
	}
	notModified := func() (*http.Response, error) {
		return reply(http.StatusNotModified, "", "Cache-Control", "private")
	}

	tests := []struct {
		name    string
		policy  string
		tag     string
		answer  func() (*http.Response, error)
		status  int
		headers []string
	}{
		{"401 to a credential", shared, `"1"`, unauthorized, http.StatusUnauthorized, []string{"Authorization", "Bearer lixo"}},
		{"private to a credential", shared, `"1"`, private, http.StatusOK, []string{"Authorization", "Bearer x"}},
		{"401 on a public object", "public, " + shared, `"1"`, unauthorized, http.StatusUnauthorized, []string{"Authorization", "Bearer lixo", "Cache-Control", "no-cache"}},
		{"304 to a credential", "public, " + shared, `"1"`, notModified, http.StatusOK, []string{"Authorization", "Bearer x", "Cache-Control", "no-cache"}},
		{"range with no-cache", shared, "", partial, http.StatusPartialContent, []string{"Range", "bytes=0-1", "Cache-Control", "no-cache"}},
		{"cookie with no-cache", shared, `"1"`, session, http.StatusOK, []string{"Cookie", "sessao=0", "Cache-Control", "no-cache"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			first := true
			e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
				if first {
					first = false

					return reply(http.StatusOK, "corpo", "Cache-Control", test.policy, "ETag", test.tag)
				}

				return test.answer()
			})

			e.get()

			if got := e.get(test.headers...); got.status != test.status {
				t.Errorf("status = %d, want %d", got.status, test.status)
			}

			if got := e.get(); string(got.body) != "corpo" || !strings.HasPrefix(got.header.Get("Cache-Status"), "edgeling; hit") {
				t.Errorf("body = %q, Cache-Status = %q", got.body, got.header.Get("Cache-Status"))
			}

			e.expectFetches(t, 2)
		})
	}
}

// Vencido, o objeto ainda cobre uma falha da origem, e um 401 ou um 206 não pode tirar isso dos outros.
func TestPersonalResponseKeepsStaleObject(t *testing.T) {
	for _, headers := range [][]string{{"Authorization", "Bearer lixo"}, {"Range", "bytes=0-1"}} {
		t.Run(headers[0], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := true
				e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
					switch {
					case first:
						first = false

						return reply(http.StatusOK, "corpo", "Cache-Control", "max-age=60, stale-if-error=300")
					case req.Header.Get("Authorization") != "":
						return reply(http.StatusUnauthorized, "credencial inválida")
					case req.Header.Get("Range") != "":
						return reply(http.StatusPartialContent, "co", "Content-Range", "bytes 0-1/5")
					}

					return nil, errCut
				})

				e.get()
				time.Sleep(90 * time.Second)
				e.get(headers...)

				if got := e.get(); got.status != http.StatusOK || string(got.body) != "corpo" {
					t.Errorf("status = %d, body = %q", got.status, got.body)
				}

				e.expectFetches(t, 3)
			})
		})
	}
}

// Quem manda credencial recebe a sua resposta e não muda a dos outros: a revalidação em segundo plano continua, e a
// leva que chega durante ou depois do 401 ainda vira uma busca só.
func TestCredentialKeepsCoalescing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)

			if req.Header.Get("Authorization") != "" {
				return reply(http.StatusUnauthorized, "credencial inválida")
			}

			return reply(http.StatusOK, "corpo", "Cache-Control", "max-age=60, stale-while-revalidate=60")
		})

		// Quando a leva chega, a busca com credencial está no meio (URL fria) ou já terminou (objeto vencido).
		for _, arrival := range []time.Duration{500 * time.Millisecond, 2 * time.Second} {
			before := e.fetches.Load()
			results := make(chan *client, 10)

			go e.get("Authorization", "Bearer lixo")

			time.Sleep(arrival)

			for range 10 {
				go func() { results <- e.get() }()
			}

			for range 10 {
				if got := <-results; string(got.body) != "corpo" {
					t.Errorf("body = %q", got.body)
				}
			}

			e.expectFetches(t, before+2)
			time.Sleep(200 * time.Second)
		}

		e.get()
		time.Sleep(90 * time.Second)
		e.get("Authorization", "Bearer lixo")
		e.get()
		time.Sleep(2 * time.Second)

		// 2 s desde o início da busca em segundo plano, que a origem levou 1 s para responder.
		if got := e.get(); got.header.Get("Cache-Status") != "edgeling; hit; ttl=58" {
			t.Errorf("not refreshed: Cache-Status = %q", got.header.Get("Cache-Status"))
		}
	})
}

func TestStaleWhileRevalidate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("If-None-Match") != "" {
				time.Sleep(5 * time.Second)

				return reply(http.StatusOK, "novo", "Cache-Control", "max-age=60")
			}

			return reply(http.StatusOK, "velho", "ETag", `"1"`, "Cache-Control", "max-age=60, stale-while-revalidate=300")
		})

		e.get()
		time.Sleep(90 * time.Second)

		started := time.Now()
		results := make(chan *client, 50)

		for i := range 50 {
			go func() {
				// Quem pede Range ou HEAD também dispara a revalidação, sempre com um GET inteiro.
				method := http.MethodGet

				if i%2 == 1 {
					method = http.MethodHead
				}

				results <- e.do(request(method, "/", "Range", "bytes=0-1"))
			}()
		}

		for range 50 {
			if got := <-results; got.status != http.StatusPartialContent || got.header.Get("Cache-Status") != "edgeling; hit; ttl=-30" {
				t.Errorf("status = %d, Cache-Status = %q", got.status, got.header.Get("Cache-Status"))
			}
		}

		if elapsed := time.Since(started); elapsed != 0 {
			t.Errorf("clients waited %s", elapsed)
		}

		time.Sleep(6 * time.Second)

		// Os 5 s que a origem demorou contam como idade (§4.2.3).
		if got := e.get(); string(got.body) != "novo" || got.header.Get("Cache-Status") != "edgeling; hit; ttl=54" {
			t.Errorf("body = %q, Cache-Status = %q", got.body, got.header.Get("Cache-Status"))
		}

		e.expectFetches(t, 2)
	})
}

func TestStaleIfError(t *testing.T) {
	failures := map[string]func() (*http.Response, error){
		"connection": func() (*http.Response, error) { return nil, errCut },
		"503":        func() (*http.Response, error) { return reply(http.StatusServiceUnavailable, "fora") },
	}

	for name, failure := range failures {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := true
				e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
					if first {
						first = false

						return reply(http.StatusOK, "velho", "Cache-Control", "max-age=60, stale-if-error=300")
					}

					time.Sleep(time.Second)

					return failure()
				})

				e.get()
				time.Sleep(90 * time.Second)

				results := make(chan *client, 20)

				for range 20 {
					go func() { results <- e.get() }()
				}

				for range 20 {
					if got := <-results; string(got.body) != "velho" || !strings.Contains(got.header.Get("Cache-Status"), "stale-if-error") {
						t.Errorf("body = %q, Cache-Status = %q", got.body, got.header.Get("Cache-Status"))
					}
				}

				// A falha também é dividida: a origem que está caindo não recebe uma busca por cliente.
				e.expectFetches(t, 2)

				time.Sleep(300 * time.Second)

				if got := e.get(); got.status < 500 {
					t.Errorf("after the window: status = %d", got.status)
				}
			})
		})
	}
}

func TestMustRevalidateNeverStale(t *testing.T) {
	for _, directive := range []string{"max-age=60, must-revalidate, stale-if-error=300", "s-maxage=60, stale-if-error=300"} {
		t.Run(directive, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := true
				e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
					if first {
						first = false

						return reply(http.StatusOK, "velho", "Cache-Control", directive)
					}

					return nil, errCut
				})

				e.get()
				time.Sleep(90 * time.Second)

				if got := e.get(); got.status != http.StatusGatewayTimeout || got.header.Get("Cache-Status") != "edgeling; fwd=stale" {
					t.Errorf("status = %d, Cache-Status = %q", got.status, got.header.Get("Cache-Status"))
				}
			})
		})
	}
}

func TestUnsafeMethodInvalidates(t *testing.T) {
	e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			status := http.StatusOK

			if req.URL.Path == "/falha" {
				status = http.StatusInternalServerError
			}

			return reply(status, "", "Location", "/lista", "Content-Location", "http://outro.test/")
		}

		return reply(http.StatusOK, "corpo", "Cache-Control", "max-age=60")
	})

	urls := []string{"http://site.test/item", "https://site.test/item", "http://site.test/lista", "http://site.test/falha"}

	for _, url := range urls {
		e.do(request(http.MethodGet, url))
	}

	var notified []string

	e.OnInvalidate(func(primaries []string) { notified = append(notified, primaries...) })
	e.do(request(http.MethodPost, "http://site.test/item"))
	e.do(request(http.MethodPost, "http://site.test/falha"))

	want := []string{"http://site.test/item", "https://site.test/item", "http://site.test/lista", "https://site.test/lista"}

	if !slices.Equal(notified, want) {
		t.Errorf("notified = %v", notified)
	}

	for i, url := range urls {
		got := e.do(request(http.MethodGet, url))

		if hit := strings.HasPrefix(got.header.Get("Cache-Status"), "edgeling; hit"); hit != (i == 3) {
			t.Errorf("%s: Cache-Status = %q", url, got.header.Get("Cache-Status"))
		}
	}
}

func TestInvalidateAll(t *testing.T) {
	e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
		return reply(http.StatusOK, "corpo", "Cache-Control", "max-age=60")
	})

	e.do(request(http.MethodGet, "/a"))
	e.do(request(http.MethodGet, "/b"))
	e.InvalidateAll()
	e.expectEmpty(t)
	e.do(request(http.MethodGet, "/a"))
	e.expectFetches(t, 3)
}

// O teto de variantes vale pela porta da frente: um cliente que inventa valores não enche o disco com uma URL.
func TestVariantCap(t *testing.T) {
	e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
		return reply(http.StatusOK, req.Header.Get("Accept-Language"), "Cache-Control", "max-age=60", "Vary", "Accept-Language")
	})

	for i := range 65 {
		e.get("Accept-Language", strings.Repeat("a", i+1))
	}

	if objects, _ := e.objects.Stats(); objects != 64 {
		t.Errorf("objects = %d, want 64", objects)
	}

	e.get("Accept-Language", "aa")
	e.expectFetches(t, 65)
	e.get("Accept-Language", "a")
	e.expectFetches(t, 66)
}
