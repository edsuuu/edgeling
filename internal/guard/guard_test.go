package guard

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
)

func newGuard() *Guard {
	return New([]config.Site{{
		Hosts:          []string{"exemplo.com"},
		Origin:         "http://127.0.0.1:3000",
		ForwardHeaders: []string{"X-Requested-With"},
		DropHeaders:    []string{"X-Amzn-Trace-Id"},
	}})
}

func request(method, target string) *http.Request {
	r := httptest.NewRequest(method, "/", nil)
	r.RequestURI = target
	r.Host = "exemplo.com"

	if parsed, err := url.ParseRequestURI(target); err == nil {
		r.URL = parsed
	}

	return r
}

func TestGuardHostNormalization(t *testing.T) {
	tests := []struct {
		host  string
		admit bool
	}{
		{"exemplo.com", true},
		{"EXEMPLO.com:443", true},
		{"EXEMPLO.com:443.", true},
		{"exemplo.com.", true},
		{"exemplo.com.evil.test", false},
		{"evil.test:exemplo.com", false},
		{"exemplo.com@evil.test", false},
		{"", false},
	}

	for _, test := range tests {
		t.Run(test.host, func(t *testing.T) {
			r := request(http.MethodGet, "/a")
			r.Host = test.host
			admission := newGuard().Admit(r)

			if test.admit && (admission.Verdict != Cache || admission.Key != "http://exemplo.com/a") {
				t.Errorf("not admitted: %+v", admission)
			}

			if !test.admit && (admission.Verdict != Reject || admission.Status != http.StatusMisdirectedRequest) {
				t.Errorf("not refused: %+v", admission)
			}
		})
	}
}

func TestGuardTargets(t *testing.T) {
	tests := []struct {
		name   string
		method string
		target string
		status int
	}{
		{"absolute to another host", http.MethodGet, "http://evil.test/", http.StatusBadRequest},
		{"absolute to the same host", http.MethodGet, "http://exemplo.com/", http.StatusBadRequest},
		{"CONNECT", http.MethodConnect, "exemplo.com:443", http.StatusMethodNotAllowed},
		{"TRACE", http.MethodTrace, "/", http.StatusMethodNotAllowed},
		{"asterisk", http.MethodGet, "*", http.StatusBadRequest},
		{"backslash in path", http.MethodGet, `/a\b`, http.StatusBadRequest},
		{"control byte in path", http.MethodGet, "/a\x01b", http.StatusBadRequest},
		{"DEL in path", http.MethodGet, "/a\x7fb", http.StatusBadRequest},
		{"space in query", http.MethodGet, "/a?x HTTP/1.1", http.StatusBadRequest},
		{"backslash in query is legal in browsers", http.MethodGet, `/a?b=c\d`, 0},
		{"encoded control byte goes as it came", http.MethodGet, "/a%01b", 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			admission := newGuard().Admit(request(test.method, test.target))

			if admission.Status != test.status || (admission.Verdict == Reject) != (test.status != 0) {
				t.Errorf("admission = %+v, want status %d", admission, test.status)
			}
		})
	}
}

func TestGuardRemovesClusterHeaders(t *testing.T) {
	r := request(http.MethodGet, "/")
	r.Header.Set("Edgeling-Client-IP", "10.0.0.1")
	r.Header.Set("Edgeling-Proto", "https")

	admission := newGuard().Admit(r)

	if len(r.Header) != 0 || admission.Key != "http://exemplo.com/" || len(admission.Unknown) != 0 {
		t.Errorf("header = %v, admission = %+v", r.Header, admission)
	}
}

func TestGuardFatGetBypass(t *testing.T) {
	for _, length := range []int64{5, -1} {
		r := request(http.MethodGet, "/")
		r.ContentLength = length

		if admission := newGuard().Admit(r); admission.Verdict != Bypass || admission.Reason != "body" {
			t.Errorf("length %d: %+v", length, admission)
		}
	}
}

func TestHeaderClasses(t *testing.T) {
	classes := map[config.HeaderClass][]string{
		config.HeaderBase: {
			"Accept", "accept-language", "ACCEPT-ENCODING", "User-Agent", "Referer", "cookie", "Authorization",
			"Sec-Fetch-Site", "sec-fetch-mode",
		},
		config.HeaderKeyed:        {"Origin", "origin", "X-Requested-With", "x-requested-with"},
		config.HeaderCacheControl: {"Cache-Control", "Pragma", "If-None-Match", "if-range", "Range"},
		config.HeaderDroppable: {
			"Sec-CH-UA", "sec-ch-ua-mobile", "Sec-GPC", "DNT", "dnt", "Priority", "Upgrade-Insecure-Requests",
			"X-Amzn-Trace-Id", "x-amzn-trace-id",
		},
		config.HeaderNeverForwarded: {
			"X-Forwarded-Host", "x-forwarded-for", "X-Forwarded-Qualquer", "Forwarded",
			"X-Original-URL", "X-Rewrite-URL", "x-rewrite-url",
			"X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override",
			"Connection", "Keep-Alive", "TE", "Trailer", "Transfer-Encoding", "Upgrade", "Proxy-Authorization",
			"Via", "Edgeling-Proto", "edgeling-client-ip",
			"X_Forwarded_Host", "x_original_url", "X-Forwarded_For", "User_Agent", "Accept_Language",
		},
		config.HeaderUnknown: {"X-Api-Key", "X-Inertia", "RSC", "X-Real-IP", "X_Api_Key", "Section", "Iffy"},
	}

	site := newGuard().Admit(request(http.MethodGet, "/")).Site

	for want, names := range classes {
		for _, name := range names {
			if got := classOf(site, name); got != want {
				t.Errorf("%s: class %d, want %d", name, got, want)
			}

			r := request(http.MethodGet, "/")
			r.Header.Set(name, "v")
			unknown := newGuard().Admit(r).Unknown

			if (want == config.HeaderUnknown) != slices.Equal(unknown, []string{strings.ToLower(name)}) {
				t.Errorf("%s: unknown = %v", name, unknown)
			}
		}
	}
}

// O purge monta a URL digitada com Target: tem de dar os mesmos bytes que Admit usa na chave.
func TestTargetMatchesAdmit(t *testing.T) {
	guard := New([]config.Site{{Hosts: []string{"site.test"}}})

	for _, target := range []string{"/", "//a", "/a%2fb", "/a;x=1", "/a/..%2fb", "/a?b=1&a=2", "/a?", "/a%2fb|c", "/café", `/a?q=\`} {
		req := httptest.NewRequest(http.MethodGet, "http://site.test/", nil)
		req.RequestURI = target
		req.URL, _ = url.ParseRequestURI(target)

		got, ok := Target(target)

		if key := guard.Admit(req).Key; !ok || key != "http://site.test"+got {
			t.Errorf("%q: key = %q, target = %q %v", target, key, got, ok)
		}
	}

	for _, target := range []string{"a", "/a b", `/a\b`, "/%zz"} {
		if _, ok := Target(target); ok {
			t.Errorf("%q accepted", target)
		}
	}
}
