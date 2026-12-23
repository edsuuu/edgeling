package engine_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/edsuuu/borda/internal/config"
)

func TestCoalesceThousand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const (
			clients = 1000
			pieces  = 40
			pause   = 25 * time.Millisecond
		)

		chunk := bytes.Repeat([]byte("borda!!!"), 100<<10/8)
		want := sha256.Sum256(bytes.Repeat(chunk, pieces))
		e := newEdge(t, config.Site{}, 8<<20, func(req *http.Request) (*http.Response, error) {
			time.Sleep(pause)

			return stream(slow(req.Context(), chunk, pieces, pause, nil), "Cache-Control", "max-age=60", "Vary", "Accept-Language"), nil
		})

		started := time.Now()
		results := make(chan *client, clients)

		for i := range clients {
			go func() {
				// Metade chega com a busca em curso, uma parte já com o corpo pela metade.
				if i%2 == 1 {
					time.Sleep(time.Duration(i) * time.Millisecond)
				}

				arrived := time.Now()
				got := e.get("Accept-Language", "pt")
				got.first = started.Add(got.first.Sub(arrived))
				results <- got
			}()
		}

		slowest := time.Duration(0)
		total := time.Duration(0)

		for range clients {
			got := <-results
			total = max(total, time.Since(started))
			slowest = max(slowest, got.first.Sub(started))

			if got.aborted || !bytes.Equal(got.sum.Sum(nil), want[:]) {
				t.Errorf("aborted = %v, size = %d", got.aborted, got.size)
			}
		}

		if slowest >= total/2 {
			t.Errorf("slowest first byte = %s of %s", slowest, total)
		}

		t.Logf("%d clients, slowest first byte %s of %s", clients, slowest, total)
		e.expectFetches(t, 1)
	})
}

func TestCoalesceUncacheableNotShared(t *testing.T) {
	policies := map[string][]string{
		"private":    {"Cache-Control", "private, max-age=60"},
		"set-cookie": {"Cache-Control", "max-age=60", "Set-Cookie", "sessao=1"},
		"no-cache":   {"Cache-Control", "no-cache", "ETag", `"1"`},
		"vary star":  {"Cache-Control", "max-age=60", "Vary", "*"},
	}

	for name, headers := range policies {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				count := make(chan int, 1)
				count <- 0
				e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
					number := <-count + 1
					count <- number

					time.Sleep(time.Second)

					return reply(http.StatusOK, fmt.Sprint("sessao ", number), headers...)
				})

				seen := map[string]bool{}

				// A primeira leva espera a resposta que não serve e depois busca a sua; a segunda nem espera.
				for _, limit := range []time.Duration{2 * time.Second, time.Second} {
					started := time.Now()
					results := make(chan *client, 10)

					for range 10 {
						go func() { results <- e.get() }()
					}

					for range 10 {
						got := <-results

						if seen[string(got.body)] {
							t.Errorf("%q was delivered twice", got.body)
						}

						seen[string(got.body)] = true
					}

					if elapsed := time.Since(started); elapsed != limit {
						t.Errorf("elapsed = %s, want %s", elapsed, limit)
					}
				}

				e.expectFetches(t, 20)
			})
		})
	}
}

// Objeto que exige validação a cada uso: cada cliente valida o seu, e a leva seguinte não espera em fila.
func TestCoalesceAlwaysRevalidated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)

			if req.Header.Get("If-None-Match") != "" {
				return reply(http.StatusNotModified, "")
			}

			return reply(http.StatusOK, "corpo", "Cache-Control", "max-age=0", "ETag", `"1"`)
		})

		e.get()
		started := time.Now()
		results := make(chan *client, 10)

		for range 10 {
			go func() { results <- e.get() }()
		}

		for range 10 {
			if got := <-results; string(got.body) != "corpo" || got.header.Get("Cache-Status") != "borda; fwd=stale; fwd-status=304" {
				t.Errorf("body = %q, Cache-Status = %q", got.body, got.header.Get("Cache-Status"))
			}
		}

		if elapsed := time.Since(started); elapsed != time.Second {
			t.Errorf("elapsed = %s, want 1s", elapsed)
		}

		e.expectFetches(t, 11)
	})
}

// Um cliente com Authorization entra na fila de uma resposta sem public: recebe a sua, não a do outro.
func TestCoalesceAuthorizationNotShared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)

			return reply(http.StatusOK, "de "+req.Header.Get("Authorization"), "Cache-Control", "max-age=60")
		})
		results := make(chan *client, 1)

		go func() { results <- e.get() }()

		time.Sleep(500 * time.Millisecond)

		if got := e.get("Authorization", "Bearer x"); string(got.body) != "de Bearer x" {
			t.Errorf("body = %q", got.body)
		}

		if got := <-results; string(got.body) != "de " {
			t.Errorf("leader got %q", got.body)
		}

		e.expectFetches(t, 2)
	})
}

func TestCoalesceLeaderDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)

			if req.Context().Err() != nil {
				return nil, req.Context().Err()
			}

			return stream(slow(req.Context(), []byte("pedaco "), 3, time.Second, nil), "Cache-Control", "max-age=60"), nil
		})

		ctx, disconnect := context.WithCancel(context.Background())
		leader := make(chan *client, 1)
		follower := make(chan *client, 1)

		go func() { leader <- e.do(request(http.MethodGet, "/").WithContext(ctx)) }()

		synctest.Wait()

		go func() { follower <- e.get() }()

		synctest.Wait()
		disconnect()

		if got := <-follower; got.aborted || string(got.body) != "pedaco pedaco pedaco " || got.header.Get("Cache-Status") != "borda; fwd=miss; collapsed" {
			t.Errorf("aborted = %v, body = %q, Cache-Status = %q", got.aborted, got.body, got.header.Get("Cache-Status"))
		}

		<-leader

		if got := e.get(); !strings.HasPrefix(got.header.Get("Cache-Status"), "borda; hit") {
			t.Errorf("Cache-Status = %q", got.header.Get("Cache-Status"))
		}

		e.expectFetches(t, 1)
	})
}

// Sem gravação, a busca é só de quem pediu e termina com ele.
func TestDisconnectCancelsUnsharedFetch(t *testing.T) {
	for _, headers := range [][]string{nil, {"X-Api-Key", "abc"}} {
		synctest.Test(t, func(t *testing.T) {
			canceled := false
			e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
				context.AfterFunc(req.Context(), func() { canceled = true })

				return stream(slow(req.Context(), []byte("x"), 1000, time.Second, nil), "Cache-Control", "private"), nil
			})

			ctx, disconnect := context.WithTimeout(context.Background(), 5*time.Second)
			defer disconnect()

			started := time.Now()
			got := e.do(request(http.MethodGet, "/", headers...).WithContext(ctx))
			synctest.Wait()

			if !got.aborted || !canceled || time.Since(started) != 5*time.Second {
				t.Errorf("aborted = %v, canceled = %v after %s", got.aborted, canceled, time.Since(started))
			}

			// A origem de mentira só percebe o corte no próximo pedaço.
			time.Sleep(2 * time.Second)
		})
	}
}

func TestCoalesceVaryMismatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)

			return reply(http.StatusOK, "em "+req.Header.Get("Accept-Language"), "Cache-Control", "max-age=60", "Vary", "Accept-Language")
		})
		results := make(chan string, 10)

		for i := range 10 {
			language := []string{"pt", "en"}[i%2]

			go func() {
				got := e.get("Accept-Language", language)

				if string(got.body) != "em "+language {
					t.Errorf("%s got %q", language, got.body)
				}

				results <- language
			}()
		}

		for range 10 {
			<-results
		}

		e.expectFetches(t, 2)
	})
}

func TestCoalesceOriginFailureShared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
			time.Sleep(time.Second)

			return nil, errCut
		})
		results := make(chan *client, 10)

		for range 10 {
			go func() { results <- e.get() }()
		}

		for range 10 {
			if got := <-results; got.status != http.StatusBadGateway {
				t.Errorf("status = %d", got.status)
			}
		}

		e.expectFetches(t, 1)
	})
}

func TestClientNoCacheCoalesced(t *testing.T) {
	for _, ignore := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			e := newEdge(t, config.Site{IgnoreClientCacheControl: ignore}, 1<<20, func(req *http.Request) (*http.Response, error) {
				time.Sleep(time.Second)

				if req.Header.Get("If-None-Match") != "" {
					return reply(http.StatusNotModified, "", "Cache-Control", "max-age=60")
				}

				return reply(http.StatusOK, "corpo", "Cache-Control", "max-age=60", "ETag", `"1"`)
			})

			e.get()

			results := make(chan *client, 100)

			for range 100 {
				go func() { results <- e.get("Cache-Control", "no-cache") }()
			}

			for range 100 {
				if got := <-results; string(got.body) != "corpo" {
					t.Errorf("body = %q", got.body)
				}
			}

			want := int64(2)

			if ignore {
				want = 1
			}

			e.expectFetches(t, want)
		})
	}
}

// A escrita alcança a busca em curso, avulsa ou dividida: quem já esperava recebe, ninguém mais entra, nada fica.
func TestUnsafeMethodInvalidatesFlight(t *testing.T) {
	for name, headers := range map[string][]string{"shared": nil, "direct": {"X-Foo", "a"}, "revalidation": {"Cache-Control", "no-cache"}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var written atomic.Bool

				e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
					if req.Method == http.MethodPost {
						written.Store(true)

						return reply(http.StatusOK, "")
					}

					body := "antigo"

					if written.Load() {
						body = "novo"
					}

					policy := []string{"Cache-Control", "max-age=60", "Vary", "X-Foo", "ETag", `"` + body + `"`}

					time.Sleep(time.Second)

					if req.Header.Get("If-None-Match") == `"`+body+`"` {
						return reply(http.StatusNotModified, "", policy...)
					}

					return stream(slow(req.Context(), []byte(body), 1, 10*time.Second, nil), policy...), nil
				})

				if name == "revalidation" {
					e.get()
				}

				before := make(chan *client, 1)

				go func() { before <- e.get(headers...) }()

				// Na revalidação a escrita chega antes do 304; nas outras, no meio do corpo.
				time.Sleep(500 * time.Millisecond)

				if name != "revalidation" {
					time.Sleep(5 * time.Second)
				}

				e.do(request(http.MethodPost, "/"))

				if got := e.get(headers...); string(got.body) != "novo" {
					t.Errorf("after the write got %q", got.body)
				}

				if got := <-before; string(got.body) != "antigo" {
					t.Errorf("before the write got %q", got.body)
				}

				if name == "revalidation" {
					headers = nil
				}

				if got := e.get(headers...); string(got.body) != "novo" || !strings.HasPrefix(got.header.Get("Cache-Status"), "borda; hit") {
					t.Errorf("the cache kept %q, Cache-Status = %q", got.body, got.header.Get("Cache-Status"))
				}
			})
		})
	}
}
