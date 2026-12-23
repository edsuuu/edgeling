package e2e_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
)

func TestCachedNon200KeepsStatus(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusNotFound, http.StatusNoContent} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			e := start(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Cache-Control", "max-age=60")
				w.Header().Set("Location", "/novo")
				w.WriteHeader(status)

				if status != http.StatusNoContent {
					io.WriteString(w, "corpo")
				}
			}, nil)

			_, original := e.get(t, "/")

			for _, method := range []string{http.MethodGet, http.MethodHead} {
				resp, body := e.send(t, method, "/")

				if resp.StatusCode != status || resp.Header.Get("Location") != "/novo" || !strings.HasPrefix(resp.Header.Get("Cache-Status"), "edgeling; hit") {
					t.Errorf("%s: status = %d, headers = %v", method, resp.StatusCode, resp.Header)
				}

				want := original

				if method == http.MethodHead {
					want = ""
				}

				if body != want {
					t.Errorf("%s: body = %q, want %q", method, body, want)
				}
			}

			if e.fetches.Load() != 1 {
				t.Errorf("fetches = %d, want 1", e.fetches.Load())
			}
		})
	}
}

// Em HTTP/2 até uma escrita vazia depois do 204 é erro, e o cliente veria a conexão cair.
func TestNoContentOverHTTP2(t *testing.T) {
	const fromOrigin, fromCache = "edgeling; fwd=miss", "edgeling; hit"

	tests := []struct {
		name     string
		policy   string
		method   string
		statuses []string
	}{
		{"get without freshness", "", http.MethodGet, []string{fromOrigin, fromOrigin}},
		{"head without freshness", "", http.MethodHead, []string{fromOrigin, fromOrigin}},
		{"get with max-age", "max-age=60", http.MethodGet, []string{fromOrigin, fromCache}},
		{"head with max-age", "max-age=60", http.MethodHead, []string{fromOrigin, fromOrigin}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := start(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Cache-Control", test.policy)
				w.WriteHeader(http.StatusNoContent)
			}, nil).overHTTP2(t)

			for _, want := range test.statuses {
				resp, _ := e.send(t, test.method, "/")

				if resp.ProtoMajor != 2 || resp.StatusCode != http.StatusNoContent || !strings.HasPrefix(resp.Header.Get("Cache-Status"), want) {
					t.Errorf("%s %d, Cache-Status = %q, want %q", resp.Proto, resp.StatusCode, resp.Header.Get("Cache-Status"), want)
				}
			}
		})
	}
}

func TestRangeAndConditionalFromCache(t *testing.T) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz"

	e := start(t, cacheable(alphabet, "ETag", `"1"`, "Last-Modified", "Wed, 01 Jan 2020 00:00:00 GMT"), nil)
	e.get(t, "/")

	tests := []struct {
		name    string
		headers []string
		status  int
		body    string
	}{
		{"range", []string{"Range", "bytes=10-19"}, http.StatusPartialContent, alphabet[10:20]},
		{"if-range of another version", []string{"Range", "bytes=10-19", "If-Range", `"2"`}, http.StatusOK, alphabet},
		{"if-none-match", []string{"If-None-Match", `"1"`}, http.StatusNotModified, ""},
		{"if-none-match of another version", []string{"If-None-Match", `"2"`}, http.StatusOK, alphabet},
		{"if-modified-since", []string{"If-Modified-Since", "Wed, 01 Jan 2020 00:00:00 GMT"}, http.StatusNotModified, ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if resp, body := e.get(t, "/", test.headers...); resp.StatusCode != test.status || body != test.body {
				t.Errorf("status = %d, body = %q", resp.StatusCode, body)
			}
		})
	}

	if e.fetches.Load() != 1 {
		t.Errorf("fetches = %d, want 1", e.fetches.Load())
	}
}

// Sem objeto, o Range vai à origem, e nem o 206 nem um erro que o Range causou vira objeto.
func TestRangeWithoutObjectPassesThrough(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")

		switch r.Header.Get("Range") {
		case "":
			io.WriteString(w, "inteiro")
		case "bytes=0-1":
			w.Header().Set("Content-Range", "bytes 0-1/7")
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, "in")
		default:
			http.Error(w, "range ruim", http.StatusBadRequest)
		}
	}, nil)

	if resp, body := e.get(t, "/", "Range", "bytes=0-1"); resp.StatusCode != http.StatusPartialContent || body != "in" {
		t.Errorf("range: %d %q", resp.StatusCode, body)
	}

	if resp, _ := e.get(t, "/", "Range", "ruim"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad range: %d", resp.StatusCode)
	}

	if resp, body := e.get(t, "/"); resp.StatusCode != http.StatusOK || body != "inteiro" {
		t.Errorf("victim: %d %q", resp.StatusCode, body)
	}
}

func TestLastModifiedOnlyNotCached(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Last-Modified", "Wed, 01 Jan 2020 00:00:00 GMT")
		io.WriteString(w, "ola")
	}, nil)

	for range 2 {
		if resp, _ := e.get(t, "/"); resp.Header.Get("Cache-Status") != "edgeling; fwd=miss" {
			t.Errorf("Cache-Status = %q", resp.Header.Get("Cache-Status"))
		}
	}

	if e.fetches.Load() != 2 {
		t.Errorf("fetches = %d, want 2", e.fetches.Load())
	}
}

func TestExpiresWithoutDate(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, _ *http.Request) {
		// nil impede o Go de acrescentar o Date.
		w.Header()["Date"] = nil
		w.Header().Set("Expires", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		io.WriteString(w, "ola")
	}, nil)

	e.get(t, "/")

	if resp, _ := e.get(t, "/"); e.fetches.Load() != 1 || resp.Header.Get("Date") == "" {
		t.Errorf("fetches = %d, Date = %q", e.fetches.Load(), resp.Header.Get("Date"))
	}
}

func TestNoContentTypeNotSniffed(t *testing.T) {
	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil

		if r.URL.Path == "/api" {
			io.WriteString(w, "<html>")

			return
		}

		cacheable("<html>")(w, r)
	}, nil)

	requests := [][]string{{"/"}, {"/"}, {"/api"}, {"/api", "Cache-Control", "no-store"}}

	for _, request := range requests {
		if resp, _ := e.get(t, request[0], request[1:]...); len(resp.Header.Values("Content-Type")) != 0 {
			t.Errorf("%v: Content-Type = %q", request, resp.Header.Get("Content-Type"))
		}
	}
}

func TestSessionNeverShared(t *testing.T) {
	bearer := []string{"Authorization", "Bearer x"}

	tests := []struct {
		name    string
		origin  []string
		first   []string
		second  []string
		fetches int64
	}{
		{"set-cookie", []string{"Set-Cookie", "sessao=1"}, nil, nil, 2},
		{"authorization is not stored", nil, bearer, nil, 2},
		{"authorization is not served", nil, nil, bearer, 2},
		{"authorization with public", []string{"Cache-Control", "public, max-age=60"}, bearer, nil, 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := start(t, cacheable("ola", test.origin...), nil)

			e.get(t, "/", test.first...)
			e.get(t, "/", test.second...)

			if e.fetches.Load() != test.fetches {
				t.Errorf("fetches = %d, want %d", e.fetches.Load(), test.fetches)
			}
		})
	}
}

func TestIgnoreClientCacheControl(t *testing.T) {
	for _, ignore := range []bool{false, true} {
		e := startSite(t, config.Site{IgnoreClientCacheControl: ignore}, cacheable("ola"), nil)

		for _, directive := range []string{"max-age=60", "no-cache", "no-store", "max-age=0"} {
			e.get(t, "/", "Cache-Control", directive)
		}

		want := int64(4)

		if ignore {
			want = 1
		}

		if e.fetches.Load() != want {
			t.Errorf("ignore = %v: fetches = %d, want %d", ignore, e.fetches.Load(), want)
		}
	}
}

func TestOnlyIfCached(t *testing.T) {
	e := start(t, cacheable("ola"), nil)

	for range 2 {
		if resp, _ := e.get(t, "/", "Cache-Control", "only-if-cached"); resp.StatusCode != http.StatusGatewayTimeout {
			t.Errorf("status = %d", resp.StatusCode)
		}
	}

	if resp, _ := e.get(t, "/", "Cache-Control", "only-if-cached", "X-Api-Key", "abc"); resp.StatusCode != http.StatusGatewayTimeout || e.fetches.Load() != 0 {
		t.Errorf("status = %d, fetches = %d", resp.StatusCode, e.fetches.Load())
	}

	e.get(t, "/")

	if resp, body := e.get(t, "/", "Cache-Control", "only-if-cached"); resp.StatusCode != http.StatusOK || body != "ola" {
		t.Errorf("status = %d, body = %q", resp.StatusCode, body)
	}
}
