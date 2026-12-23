package rfc9111

import (
	"net/http"
	"testing"
	"time"
)

// fields monta um cabeçalho a partir de pares nome, valor. Nome repetido vira outra linha.
func fields(pairs ...string) http.Header {
	header := http.Header{}

	for i := 0; i < len(pairs); i += 2 {
		header.Add(pairs[i], pairs[i+1])
	}

	return header
}

func TestParseCacheControl(t *testing.T) {
	tests := []struct {
		name   string
		header http.Header
		want   Directives
	}{
		{"5.2 no header", fields(), Directives{}},
		{"5.2 unknown extension is ignored", fields("Cache-Control", "community=\"UCI\""), Directives{}},
		{"5.2 names are case-insensitive", fields("Cache-Control", "No-Store, PRIVATE"), Directives{NoStore: true, Private: true}},
		{"5.2 several lines are one list", fields("Cache-Control", "public", "Cache-Control", "max-age=5"),
			Directives{Public: true, MaxAge: 5 * time.Second, HasMaxAge: true}},
		{"5.2 quoted and token forms are equal", fields("Cache-Control", `max-age="5"`), Directives{MaxAge: 5 * time.Second, HasMaxAge: true}},
		{"5.2 every flag", fields("Cache-Control", "no-cache, public, must-revalidate, proxy-revalidate, must-understand, only-if-cached"),
			Directives{NoCache: true, Public: true, MustRevalidate: true, ProxyRevalidate: true, MustUnderstand: true, OnlyIfCached: true}},
		{"5.2 every duration", fields("Cache-Control", "s-maxage=1, min-fresh=2, max-stale=3, stale-while-revalidate=4, stale-if-error=5"),
			Directives{
				SMaxAge: time.Second, HasSMaxAge: true,
				MinFresh: 2 * time.Second,
				MaxStale: 3 * time.Second, HasMaxStale: true,
				StaleWhileRevalidate: 4 * time.Second,
				StaleIfError:         5 * time.Second,
			}},
		{"5.2.1.2 max-stale without argument", fields("Cache-Control", "max-stale"), Directives{HasMaxStale: true, MaxStaleAny: true}},
		{"5.2.2.4 qualified no-cache counts as unqualified", fields("Cache-Control", `no-cache="Set-Cookie, X-A", max-age=5`),
			Directives{NoCache: true, MaxAge: 5 * time.Second, HasMaxAge: true}},
		{"5.2.2.7 qualified private counts as unqualified", fields("Cache-Control", `private="X-A"`), Directives{Private: true}},
		{"5.2 directive inside a quoted string is text", fields("Cache-Control", `ext="a\", max-age=5, b"`), Directives{}},
		{"5.2 unterminated quote is invalid", fields("Cache-Control", `max-age=5, ext="a, no-store`),
			Directives{MaxAge: 5 * time.Second, HasMaxAge: true, Invalid: true}},
		{"4.2.1 duplicated duration is invalid", fields("Cache-Control", "max-age=5, max-age=9"),
			Directives{MaxAge: 5 * time.Second, HasMaxAge: true, Invalid: true}},
		{"1.2.2 negative", fields("Cache-Control", "max-age=-1"), Directives{Invalid: true}},
		{"1.2.2 decimal", fields("Cache-Control", "max-age=1.5"), Directives{Invalid: true}},
		{"1.2.2 text", fields("Cache-Control", "max-age=abc"), Directives{Invalid: true}},
		{"1.2.2 missing argument", fields("Cache-Control", "max-age"), Directives{Invalid: true}},
		{"1.2.2 space after equals", fields("Cache-Control", "max-age= 5"), Directives{Invalid: true}},
		{"1.2.2 above 2^31", fields("Cache-Control", "max-age=9999999999"), Directives{MaxAge: maxDelta, HasMaxAge: true}},
		{"1.2.2 above 64 bits", fields("Cache-Control", "max-age=99999999999999999999999"), Directives{MaxAge: maxDelta, HasMaxAge: true}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ParseCacheControl(test.header); got != test.want {
				t.Errorf("got  %+v\nwant %+v", got, test.want)
			}
		})
	}
}

func TestParseResponse(t *testing.T) {
	fallback := Directives{NoStore: true}
	long := Directives{MaxAge: 100 * time.Second, HasMaxAge: true, Targeted: true}

	tests := []struct {
		name  string
		value string
		want  Directives
	}{
		{"2.2 targeted field replaces Cache-Control", "max-age=100", long},
		{"2.2 no-store", "no-store", Directives{NoStore: true, Targeted: true}},
		{"2.2 empty field is ignored", " ", fallback},
		{"2.1 extensions of every type", `max-age=100, a, b=?1, c="x, \"no-store\"", d=1.5, e=tok/en;p=1; q, f=:YQ==:`, long},
		{"2.1 syntax error", "max-age=100, &&&", fallback},
		{"2.1 space before equals", "max-age =100", fallback},
		{"2.1 space after equals", "max-age= 100", fallback},
		{"2.1 upper case is not a dictionary key", "Max-Age=100", fallback},
		{"2.1 trailing comma", "max-age=100,", fallback},
		{"2.1 wrong type", `max-age="100"`, fallback},
		{"2.1 missing value", "max-age", fallback},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := ParseResponse(fields("Cdn-Cache-Control", test.value, "Cache-Control", "no-store"))

			if got != test.want {
				t.Errorf("got  %+v\nwant %+v", got, test.want)
			}
		})
	}
}
