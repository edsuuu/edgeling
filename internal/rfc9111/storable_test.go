package rfc9111

import (
	"net/http"
	"testing"
)

func TestStorable(t *testing.T) {
	const date = "Tue, 22 Dec 2026 12:00:00 GMT"

	fresh := fields("Cache-Control", "max-age=60")
	authorized := fields("Authorization", "Bearer x")

	tests := []struct {
		name    string
		method  string
		request http.Header
		status  int
		header  http.Header
		reason  string
	}{
		{"3 max-age", "GET", nil, 200, fresh, ""},
		{"3 s-maxage", "GET", nil, 200, fields("Cache-Control", "s-maxage=60"), ""},
		{"3 Expires", "GET", nil, 200, fields("Date", date, "Expires", "Tue, 22 Dec 2026 12:01:00 GMT"), ""},
		{"3 max-age=0 is explicit and can be revalidated", "GET", nil, 200, fields("Cache-Control", "max-age=0", "ETag", `"a"`), ""},
		{"3 redirect", "GET", nil, 301, fresh, ""},
		{"3 not found", "GET", nil, 404, fresh, ""},

		{"4.2.2 only Last-Modified", "GET", nil, 200, fields("Date", date, "Last-Modified", "Mon, 21 Dec 2026 12:00:00 GMT"), "no-freshness"},
		{"4.2.2 only ETag", "GET", nil, 200, fields("ETag", `"a"`), "no-freshness"},
		{"4.2.2 only public", "GET", nil, 200, fields("Cache-Control", "public"), "no-freshness"},
		{"4.2.2 nothing", "GET", nil, 200, fields(), "no-freshness"},
		{"4.2.1 invalid max-age", "GET", nil, 200, fields("Cache-Control", "max-age=x"), "no-freshness"},
		{"5.2 unterminated quote may hide no-store", "GET", nil, 200, fields("Cache-Control", `max-age=60, a="b, no-store`), "no-freshness"},

		{"3 POST", "POST", nil, 200, fresh, "method"},
		{"3 HEAD", "HEAD", nil, 200, fresh, "method"},
		{"3 interim response", "GET", nil, 103, fresh, "status"},
		{"3.3 partial content", "GET", nil, 206, fresh, "status"},
		{"3 not modified", "GET", nil, 304, fresh, "status"},
		{"3 range not satisfiable", "GET", nil, 416, fresh, "status"},
		{"5.2.2.3 must-understand with unknown status", "GET", nil, 599, fields("Cache-Control", "max-age=60, must-understand"), "status"},
		{"5.2.2.3 must-understand with known status", "GET", nil, 200, fields("Cache-Control", "max-age=60, must-understand"), ""},

		{"5.2.1.5 no-store in the request", "GET", fields("Cache-Control", "no-store"), 200, fresh, "no-store"},
		{"5.2.2.5 no-store in the response", "GET", nil, 200, fields("Cache-Control", "max-age=60, no-store"), "no-store"},
		{"5.2.2.7 private", "GET", nil, 200, fields("Cache-Control", "max-age=60, private"), "private"},
		{"4.1 Vary star", "GET", nil, 200, fields("Cache-Control", "max-age=60", "Vary", "Accept, *"), "vary"},
		{"7.3 Set-Cookie", "GET", nil, 200, fields("Cache-Control", "public, max-age=60", "Set-Cookie", "a=b"), "set-cookie"},

		{"3.5 Authorization with max-age", "GET", authorized, 200, fresh, "authorization"},
		{"3.5 Authorization with Expires", "GET", authorized, 200, fields("Date", date, "Expires", "Tue, 22 Dec 2026 12:01:00 GMT"), "authorization"},
		{"3.5 Authorization with proxy-revalidate", "GET", authorized, 200, fields("Cache-Control", "max-age=60, proxy-revalidate"), "authorization"},
		{"3.5 Authorization with public", "GET", authorized, 200, fields("Cache-Control", "max-age=60, public"), ""},
		{"3.5 Authorization with s-maxage", "GET", authorized, 200, fields("Cache-Control", "s-maxage=60"), ""},
		{"3.5 Authorization with must-revalidate", "GET", authorized, 200, fields("Cache-Control", "max-age=60, must-revalidate"), ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := &http.Request{Method: test.method, Header: test.request}
			ok, reason := Storable(request, test.status, test.header)

			if ok != (test.reason == "") || reason != test.reason {
				t.Errorf("Storable = %v %q, want reason %q", ok, reason, test.reason)
			}
		})
	}
}
