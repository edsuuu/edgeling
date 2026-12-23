package rfc9111

import (
	"net/http"
	"strings"
	"time"
)

const maxErrorLifetime = 60 * time.Second

// Stored é a parte do objeto guardado que a política usa.
type Stored struct {
	Status                    int
	Header                    http.Header
	RequestTime, ResponseTime time.Time
}

// FreshnessLifetime devolve ok=false quando a origem não deu prazo ou deu um prazo inválido.
// Prazo inválido não cai para o seguinte da lista (§4.2.1).
func FreshnessLifetime(status int, resp http.Header) (d time.Duration, ok bool) {
	directives := ParseCacheControl(resp)

	switch {
	case directives.Invalid:
		return 0, false
	case directives.HasSMaxAge:
		d = directives.SMaxAge
	case directives.HasMaxAge:
		d = directives.MaxAge
	default:
		expires, hasExpires := singleDate(resp, "Expires")
		date, hasDate := singleDate(resp, "Date")

		if !hasExpires || !hasDate {
			return 0, false
		}

		d = clamp(expires.Sub(date))
	}

	if status >= 400 {
		d = min(d, maxErrorLifetime)
	}

	return d, true
}

// CurrentAge segue o §4.2.3. Cada parcela é limitada para que um Date absurdo não estoure a soma
// e vire idade negativa.
func CurrentAge(s Stored, now time.Time) time.Duration {
	var apparentAge time.Duration

	if date, ok := singleDate(s.Header, "Date"); ok {
		apparentAge = clamp(s.ResponseTime.Sub(date))
	}

	first, _, _ := strings.Cut(s.Header.Get("Age"), ",")
	ageValue, _ := parseSeconds(strings.TrimSpace(first))
	correctedAge := ageValue + clamp(s.ResponseTime.Sub(s.RequestTime))
	residentTime := clamp(now.Sub(s.ResponseTime))

	return clamp(max(apparentAge, correctedAge) + residentTime)
}

func singleDate(header http.Header, name string) (time.Time, bool) {
	values := header.Values(name)

	if len(values) != 1 {
		return time.Time{}, false
	}

	date, err := http.ParseTime(values[0])

	return date, err == nil
}

func clamp(d time.Duration) time.Duration {
	return min(max(d, 0), maxDelta)
}
