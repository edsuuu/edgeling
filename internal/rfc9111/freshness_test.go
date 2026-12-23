package rfc9111

import (
	"net/http"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func httpDate(offset time.Duration) string {
	return noon.Add(offset).Format(http.TimeFormat)
}

func TestFreshnessLifetime(t *testing.T) {
	date, expires := httpDate(0), httpDate(30*time.Second)

	tests := []struct {
		name   string
		status int
		header http.Header
		want   time.Duration
		ok     bool
	}{
		{"4.2.1 s-maxage beats max-age and Expires", 200,
			fields("Cache-Control", "max-age=20, s-maxage=10", "Date", date, "Expires", expires), 10 * time.Second, true},
		{"4.2.1 max-age beats Expires", 200, fields("Cache-Control", "max-age=20", "Date", date, "Expires", expires), 20 * time.Second, true},
		{"4.2.1 Expires minus Date", 200, fields("Date", date, "Expires", expires), 30 * time.Second, true},
		{"4.2.1 max-age=0 is explicit", 200, fields("Cache-Control", "max-age=0"), 0, true},
		{"4.2.1 duplicated directive", 200, fields("Cache-Control", "max-age=20, max-age=20"), 0, false},
		{"4.2.1 invalid s-maxage does not fall back to max-age", 200, fields("Cache-Control", "s-maxage=x, max-age=20"), 0, false},
		{"4.2.1 invalid max-age does not fall back to Expires", 200, fields("Cache-Control", "max-age=x", "Date", date, "Expires", expires), 0, false},
		{"5.3 Expires in the past", 200, fields("Date", date, "Expires", httpDate(-time.Hour)), 0, true},
		{"5.3 Expires: 0", 200, fields("Date", date, "Expires", "0"), 0, false},
		{"5.3 duplicated Expires", 200, fields("Date", date, "Expires", expires, "Expires", expires), 0, false},
		{"5.3 Expires without Date", 200, fields("Expires", expires), 0, false},
		{"5.3 Expires with invalid Date", 200, fields("Date", "ontem", "Expires", expires), 0, false},
		{"5.3 obsolete date format", 200, fields("Date", date, "Expires", "Tuesday, 22-Dec-26 12:00:30 GMT"), 30 * time.Second, true},
		{"5.3 one-digit hour", 200, fields("Date", date, "Expires", "Tue, 22 Dec 2026 2:00:30 GMT"), 0, false},
		{"5.3 repeated spaces", 200, fields("Date", date, "Expires", "Tue, 22 Dec 2026  12:00:30 GMT"), 0, false},
		{"5.3 case does not matter", 200, fields("Date", date, "Expires", "TUE, 22 dec 2026 12:00:30 gmt"), 30 * time.Second, true},
		{"5.3 asctime", 200, fields("Date", "Sun Nov  1 12:00:00 2026", "Expires", "Sun Nov  1 12:00:30 2026"), 30 * time.Second, true},
		{"RFC 9213 targeted field beats s-maxage", 200,
			fields("Cdn-Cache-Control", "max-age=5", "Cache-Control", "s-maxage=10"), 5 * time.Second, true},
		{"RFC 9213 targeted field hides Expires", 200,
			fields("Cdn-Cache-Control", "public", "Date", date, "Expires", expires), 0, false},
		{"1.2.2 max-age above 2^31", 200, fields("Cache-Control", "max-age=9999999999"), maxDelta, true},
		{"1.2.2 Expires far away", 200, fields("Date", date, "Expires", "Fri, 31 Dec 9999 23:59:59 GMT"), maxDelta, true},
		{"4.2.2 only Last-Modified is not heuristic", 200, fields("Date", date, "Last-Modified", httpDate(-24*time.Hour)), 0, false},
		{"error is capped at 60s", 404, fields("Cache-Control", "s-maxage=3600"), 60 * time.Second, true},
		{"error below the cap", 503, fields("Cache-Control", "max-age=5"), 5 * time.Second, true},
		{"redirect is not capped", 301, fields("Cache-Control", "max-age=3600"), time.Hour, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := FreshnessLifetime(test.status, test.header)

			if got != test.want || ok != test.ok {
				t.Errorf("FreshnessLifetime = %v %v, want %v %v", got, ok, test.want, test.ok)
			}
		})
	}
}

func TestCurrentAge(t *testing.T) {
	tests := []struct {
		name     string
		header   http.Header
		delay    time.Duration
		resident time.Duration
		want     time.Duration
	}{
		{"4.2.3 apparent_age", fields("Date", httpDate(-10*time.Second)), 0, 0, 10 * time.Second},
		{"4.2.3 corrected_age_value adds response_delay", fields("Date", httpDate(0), "Age", "5"), 3 * time.Second, 0, 8 * time.Second},
		{"4.2.3 corrected_initial_age is the larger one", fields("Date", httpDate(-10*time.Second), "Age", "5"), 3 * time.Second, 0, 10 * time.Second},
		{"4.2.3 current_age adds resident_time", fields("Date", httpDate(-10*time.Second)), 0, 7 * time.Second, 17 * time.Second},
		{"4.2.3 Date in the future", fields("Date", httpDate(time.Hour)), 0, 0, 0},
		{"4.2.3 no Date", fields(), 2 * time.Second, 4 * time.Second, 6 * time.Second},
		{"4.2.3 clock went back while stored", fields("Date", httpDate(0)), 0, -time.Hour, 0},
		{"4.2.3 clock went back during the fetch", fields("Date", httpDate(0), "Age", "5"), -time.Hour, 0, 5 * time.Second},
		{"5.1 list uses the first value", fields("Age", "5, 90"), 0, 0, 5 * time.Second},
		{"5.1 invalid Age is ignored", fields("Age", "-5"), 0, 0, 0},
		{"1.2.2 ancient Date does not overflow", fields("Date", "Mon, 01 Jan 0001 00:00:00 GMT"), 0, time.Hour, maxDelta},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stored := Stored{Status: 200, Header: test.header, RequestTime: noon.Add(-test.delay), ResponseTime: noon}

			if got := CurrentAge(stored, noon.Add(test.resident)); got != test.want {
				t.Errorf("CurrentAge = %v, want %v", got, test.want)
			}
		})
	}
}
