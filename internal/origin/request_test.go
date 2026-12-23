package origin_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/origin"
)

func TestRequestBuild(t *testing.T) {
	in := httptest.NewRequest(http.MethodGet, "/a?b=1", nil)
	in.Host = "EXEMPLO.com:8080"
	in.RemoteAddr = "203.0.113.9:5555"

	for name, value := range map[string]string{
		"X-Forwarded-Host":       "evil.test",
		"X-Forwarded-For":        "127.0.0.1",
		"X-Forwarded-Proto":      "https",
		"X-Original-URL":         "/admin",
		"X-Rewrite-URL":          "/admin",
		"X-HTTP-Method-Override": "DELETE",
		"X_Forwarded_Host":       "evil.test",
		"Forwarded":              "host=evil.test",
		"Via":                    "1.1 evil",
		"Edgeling-Proto":         "https",
		"If-None-Match":          `"x"`,
		"Range":                  "bytes=0-1",
		"Cache-Control":          "no-cache",
		"Sec-CH-UA":              "x",
		"DNT":                    "1",
		"X-Api-Key":              "chave",
		"X-Listado":              "listado",
		"Connection":             "X-Listado",
		"Accept":                 "text/html",
		"Accept-Language":        "pt",
		"Accept-Encoding":        "gzip, deflate, br",
		"User-Agent":             "navegador",
		"Referer":                "https://exemplo.com/",
		"Cookie":                 "sessao=1",
		"Authorization":          "Bearer x",
		"Sec-Fetch-Site":         "cross-site",
		"Origin":                 "https://app.test",
		"X-Requested-With":       "fetch",
	} {
		in.Header.Set(name, value)
	}

	site := &config.Site{Hosts: []string{"exemplo.com"}, Origin: "http://127.0.0.1:3000"}
	extra := []string{"Origin", "X-Requested-With", "X-Forwarded-Host", "X-Original-URL", "X-Listado", "X-Ausente"}
	out, err := origin.NewRequest(t.Context(), in, site, extra)

	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"Accept":            "text/html",
		"Accept-Language":   "pt",
		"Accept-Encoding":   "br, gzip",
		"User-Agent":        "navegador",
		"Referer":           "https://exemplo.com/",
		"Cookie":            "sessao=1",
		"Authorization":     "Bearer x",
		"Sec-Fetch-Site":    "cross-site",
		"Origin":            "https://app.test",
		"X-Requested-With":  "fetch",
		"X-Forwarded-For":   "203.0.113.9",
		"X-Forwarded-Proto": "http",
		"X-Forwarded-Host":  "exemplo.com",
		"Via":               "1.1 edgeling",
	}

	for name, value := range want {
		if got := strings.Join(out.Header.Values(name), "|"); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}

	for name := range out.Header {
		if _, found := want[name]; !found {
			t.Errorf("%s reached the origin: %q", name, out.Header.Values(name))
		}
	}

	if out.Host != "exemplo.com" || out.URL.String() != "http://127.0.0.1:3000/a?b=1" {
		t.Errorf("host = %q, url = %s", out.Host, out.URL)
	}
}

func TestNormalizeAcceptEncoding(t *testing.T) {
	tests := map[string]string{
		"gzip, deflate, br":       "br, gzip",
		"br;q=0.1, GZIP;q=1.0":    "br, gzip",
		"gzip":                    "gzip",
		"br;q=0, gzip":            "gzip",
		"br; q=0.000, gzip":       "gzip",
		"br;Q=0, gzip":            "gzip",
		"br":                      "br",
		"br, gzip;q=0":            "br",
		"":                        "identity",
		"deflate":                 "identity",
		"zstd, *":                 "identity",
		"*;q=0":                   "identity",
		"gzip;q=NaN":              "identity",
		"gzip;q=muito":            "identity",
		"gzip;q=0;q=1":            "identity",
		"identity;q=0, gzip;q=-1": "identity",
	}

	for value, want := range tests {
		if got := origin.NormalizeAcceptEncoding(value); got != want {
			t.Errorf("%q = %q, want %q", value, got, want)
		}
	}
}

func TestTransportNoAutoGzip(t *testing.T) {
	var compressed bytes.Buffer

	writer := gzip.NewWriter(&compressed)
	io.WriteString(writer, "corpo")
	writer.Close()

	received := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- strings.Join(r.Header.Values("Accept-Encoding"), "|")

		w.Header().Set("Content-Encoding", "gzip")
		w.Write(compressed.Bytes())
	}))
	t.Cleanup(upstream.Close)

	site := config.Site{Hosts: []string{"exemplo.com"}, Origin: upstream.URL}
	transport, err := origin.NewTransport(site)

	if err != nil {
		t.Fatal(err)
	}

	// "ausente" é uma requisição que não passou por NewRequest: o transporte também não pode pedir gzip sozinho.
	for _, accept := range []string{"identity", "gzip", "ausente"} {
		in := httptest.NewRequest(http.MethodGet, "/", nil)
		in.Header.Set("Accept-Encoding", accept)
		out, err := origin.NewRequest(t.Context(), in, &site, nil)

		if err != nil {
			t.Fatal(err)
		}

		want := accept

		if accept == "ausente" {
			out.Header.Del("Accept-Encoding")
			want = ""
		}

		resp, err := transport.RoundTrip(out)

		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()

		if err != nil {
			t.Fatal(err)
		}

		if got := <-received; got != want {
			t.Errorf("origin received Accept-Encoding %q, want %q", got, want)
		}

		if !bytes.Equal(body, compressed.Bytes()) || resp.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("accept %q: transport changed the body or its headers: %q %v", accept, body, resp.Header)
		}
	}
}

// Os alvos vão por socket cru porque o cliente HTTP do Go poderia reescrevê-los.
func TestKeyEqualsOriginTarget(t *testing.T) {
	received := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		received <- r.RequestURI
	}))
	t.Cleanup(upstream.Close)

	sites := []config.Site{{Hosts: []string{"exemplo.com"}, Origin: upstream.URL}}
	transport, err := origin.NewTransport(sites[0])

	if err != nil {
		t.Fatal(err)
	}

	keys := make(chan string, 1)
	admitter := guard.New(sites)
	edge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		admission := admitter.Admit(r)
		keys <- admission.Key

		out, err := origin.NewRequest(r.Context(), r, admission.Site, nil)

		if err != nil {
			t.Error(err)

			return
		}

		resp, err := transport.RoundTrip(out)

		if err != nil {
			t.Error(err)

			return
		}

		resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
	}))
	t.Cleanup(edge.Close)

	tests := []struct {
		sent string
		want string
	}{
		{"//a", "//a"},
		{"//evil.test/a", "//evil.test/a"},
		{"/a%2fb", "/a%2fb"},
		{"/a%2Fb", "/a%2Fb"},
		{"/a;x=1", "/a;x=1"},
		{"/a/..%2fb", "/a/..%2fb"},
		{"/a/../b/./c", "/a/../b/./c"},
		{"/a?b=1&a=2", "/a?b=1&a=2"},
		{"/a?", "/a?"},
		{"/a?b=%zz;c", "/a?b=%zz;c"},
		{"/%61", "/%61"},
		{"/a%00b", "/a%00b"},
		{"/ação?q=ã", "/a%C3%A7%C3%A3o?q=ã"},
		{"/a%2fb\"c", "/a%2fb%22c"},
		{"/a%2f#<>^`{|}[]'é", "/a%2f%23%3C%3E%5E%60%7B%7C%7D[]'%C3%A9"},
	}

	for _, test := range tests {
		t.Run(test.sent, func(t *testing.T) {
			conn, err := net.Dial("tcp", edge.Listener.Addr().String())

			if err != nil {
				t.Fatal(err)
			}

			defer conn.Close()

			fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: exemplo.com\r\nConnection: close\r\n\r\n", test.sent)

			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)

			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("response = %v, error = %v", resp, err)
			}

			target := <-received

			if key := <-keys; key != "http://exemplo.com"+target {
				t.Errorf("key %q, origin received %q", key, target)
			}

			if target != test.want {
				t.Errorf("origin received %q, want %q", target, test.want)
			}
		})
	}
}

func TestOriginIsNeverChosenByTheTarget(t *testing.T) {
	in := httptest.NewRequest(http.MethodGet, "/", nil)
	in.URL = &url.URL{Scheme: "http", Host: "169.254.169.254", Path: "/latest"}

	out, err := origin.NewRequest(t.Context(), in, &config.Site{Origin: "http://127.0.0.1:3000"}, nil)

	if err != nil {
		t.Fatal(err)
	}

	if out.URL.Host != "127.0.0.1:3000" {
		t.Errorf("host = %q", out.URL.Host)
	}
}
