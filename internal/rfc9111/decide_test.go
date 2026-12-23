package rfc9111

import (
	"net/http"
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	const swr = "max-age=60, stale-while-revalidate=300"

	tests := []struct {
		name     string
		response string
		age      time.Duration
		client   string
		want     Action
	}{
		{"4.2 fresh", "max-age=60", 59 * time.Second, "", Serve},
		{"4.2 expires at the exact second", "max-age=60", 60 * time.Second, "", Revalidate},
		{"4.2 expired", "max-age=60", 61 * time.Second, "", Revalidate},
		{"5.2.2.4 no-cache", "max-age=60, no-cache", 0, "", Revalidate},
		{"4.2.1 invalid after a 304", "max-age=60, max-age=90", 0, "", Revalidate},

		{"5.2.1.4 client no-cache", "max-age=60", 0, "no-cache", Revalidate},
		{"5.2.1.1 client max-age=0", "max-age=60", 0, "max-age=0", Revalidate},
		{"5.2.1.1 client max-age above the age", "max-age=60", 10 * time.Second, "max-age=10", Serve},
		{"5.2.1.1 client max-age below the age", "max-age=60", 11 * time.Second, "max-age=10", Revalidate},
		{"5.2.1.3 client min-fresh satisfied", "max-age=60", 30 * time.Second, "min-fresh=30", Serve},
		{"5.2.1.3 client min-fresh not satisfied", "max-age=60", 31 * time.Second, "min-fresh=30", Revalidate},
		{"5.2.1.2 client max-stale inside", "max-age=60", 70 * time.Second, "max-stale=10", Serve},
		{"5.2.1.2 client max-stale outside", "max-age=60", 71 * time.Second, "max-stale=10", Revalidate},
		{"5.2.1.2 client max-stale without limit", "max-age=60", 24 * time.Hour, "max-stale", Serve},
		{"5.2.1.1 client max-age still binds with max-stale", "max-age=60", 70 * time.Second, "max-age=30, max-stale", Revalidate},
		{"5.2.1.7 only-if-cached fresh", "max-age=60", 0, "only-if-cached", Serve},
		{"5.2.1.7 only-if-cached expired", "max-age=60", 61 * time.Second, "only-if-cached", GatewayTimeout},
		{"5.2.1 malformed client directive", "max-age=60", 0, "max-age=x", Revalidate},

		{"4.2.4 must-revalidate forbids max-stale", "max-age=60, must-revalidate", 61 * time.Second, "max-stale", Revalidate},
		{"4.2.4 proxy-revalidate forbids max-stale", "max-age=60, proxy-revalidate", 61 * time.Second, "max-stale", Revalidate},
		{"4.2.4 s-maxage forbids max-stale", "s-maxage=60", 61 * time.Second, "max-stale", Revalidate},
		{"4.2.4 no-cache forbids max-stale", "max-age=60, no-cache", 61 * time.Second, "max-stale", Revalidate},

		{"5861-3 inside the window", swr, 359 * time.Second, "", ServeStaleRevalidate},
		{"5861-3 outside the window", swr, 360 * time.Second, "", Revalidate},
		{"5861-3 fresh", swr, 0, "", Serve},
		{"5861-3 only-if-cached", swr, 61 * time.Second, "only-if-cached", ServeStaleRevalidate},
		{"5861-3 client max-age does not want stale", swr, 61 * time.Second, "max-age=600", Revalidate},
		{"5861-3 client min-fresh does not want stale", swr, 61 * time.Second, "min-fresh=1", Revalidate},
		{"5861-3 client max-stale is the limit", swr, 100 * time.Second, "max-stale=10", Revalidate},
		{"5861-3 with s-maxage", "s-maxage=60, stale-while-revalidate=300", 61 * time.Second, "", Revalidate},
		{"5861-3 with must-revalidate", swr + ", must-revalidate", 61 * time.Second, "", Revalidate},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stored := Stored{
				Status:       200,
				Header:       fields("Cache-Control", test.response, "ETag", `"a"`),
				RequestTime:  noon,
				ResponseTime: noon,
			}
			verdict := Decide(fields("Cache-Control", test.client), true, stored, noon.Add(test.age))

			if verdict.Action != test.want {
				t.Errorf("Action = %v, want %v", verdict.Action, test.want)
			}
		})
	}
}

func TestDecideIgnoresClient(t *testing.T) {
	fresh := Stored{Status: 200, Header: fields("Cache-Control", "max-age=60"), RequestTime: noon, ResponseTime: noon}

	for _, client := range []string{"no-cache", "max-age=0", "min-fresh=100", "max-age=x"} {
		if got := Decide(fields("Cache-Control", client), false, fresh, noon.Add(time.Second)).Action; got != Serve {
			t.Errorf("%s: Action = %v, want Serve", client, got)
		}
	}

	for _, client := range []string{"max-stale", "only-if-cached"} {
		if got := Decide(fields("Cache-Control", client), false, fresh, noon.Add(time.Hour)).Action; got != Miss {
			t.Errorf("%s: Action = %v, want Miss", client, got)
		}
	}
}

func TestDecideWithoutValidator(t *testing.T) {
	stored := Stored{Status: 200, Header: fields("Cache-Control", "max-age=60"), RequestTime: noon, ResponseTime: noon}

	if got := Decide(nil, true, stored, noon.Add(time.Hour)).Action; got != Miss {
		t.Errorf("Action = %v, want Miss", got)
	}

	stored.Header.Set("Last-Modified", httpDate(-time.Hour))

	if got := Decide(nil, true, stored, noon.Add(time.Hour)).Action; got != Revalidate {
		t.Errorf("Action = %v, want Revalidate", got)
	}
}

func TestDecideAuthorization(t *testing.T) {
	tests := []struct {
		response string
		client   string
		want     Action
	}{
		{"max-age=60, stale-if-error=60", "", Miss},
		{"max-age=60, stale-if-error=60", "only-if-cached", GatewayTimeout},
		{"max-age=60, public", "", Serve},
		{"s-maxage=60", "", Serve},
		{"max-age=60, must-revalidate", "", Serve},
	}

	for _, test := range tests {
		stored := Stored{Status: 200, Header: fields("Cache-Control", test.response), RequestTime: noon, ResponseTime: noon}
		verdict := Decide(fields("Authorization", "Bearer x", "Cache-Control", test.client), true, stored, noon)

		if verdict.Action != test.want {
			t.Errorf("%s: Action = %v, want %v", test.response, verdict.Action, test.want)
		}

		if !verdict.StaleIfErrorUntil.IsZero() {
			t.Errorf("%s: StaleIfErrorUntil = %v, want zero", test.response, verdict.StaleIfErrorUntil)
		}
	}
}

func TestDecideTTLAndStaleIfError(t *testing.T) {
	tests := []struct {
		name     string
		response http.Header
		until    time.Time
	}{
		{"5861-4 window starts at expiration", fields("Cache-Control", "max-age=60, stale-if-error=300"), noon.Add(360 * time.Second)},
		{"5861-4 no directive", fields("Cache-Control", "max-age=60"), time.Time{}},
		{"5861-4 with s-maxage", fields("Cache-Control", "s-maxage=60, stale-if-error=300"), time.Time{}},
		{"5861-4 with must-revalidate", fields("Cache-Control", "max-age=60, stale-if-error=300, must-revalidate"), time.Time{}},
		{"5861-4 with proxy-revalidate", fields("Cache-Control", "max-age=60, stale-if-error=300, proxy-revalidate"), time.Time{}},
		{"5861-4 with no-cache", fields("Cache-Control", "max-age=60, stale-if-error=300, no-cache"), time.Time{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stored := Stored{Status: 200, Header: test.response, RequestTime: noon, ResponseTime: noon}

			for _, age := range []time.Duration{10 * time.Second, 100 * time.Second} {
				verdict := Decide(nil, true, stored, noon.Add(age))

				if verdict.TTL != 60*time.Second-age {
					t.Errorf("TTL = %v at age %v", verdict.TTL, age)
				}

				if !verdict.StaleIfErrorUntil.Equal(test.until) {
					t.Errorf("StaleIfErrorUntil = %v at age %v, want %v", verdict.StaleIfErrorUntil, age, test.until)
				}
			}
		})
	}
}
