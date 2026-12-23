package e2e_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/edsuuu/borda/internal/config"
	"github.com/edsuuu/borda/internal/origin"
)

const evil = "evil.test"

// reflect devolve no corpo tudo o que a origem recebeu e marca a resposta como compartilhável.
func reflect(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	w.Header().Set("Cache-Control", "max-age=60")
	io.WriteString(w, r.Method+" "+r.Host+r.RequestURI+"\n"+string(body)+"\n")
	r.Header.Write(w)
}

func TestAdversarialUnkeyedHeaderNotCached(t *testing.T) {
	attacks := []string{
		"X-Forwarded-Host", "X-Forwarded-Scheme", "X-Forwarded-Prefix", "Forwarded",
		"X-Original-URL", "X-Rewrite-URL", "X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override",
		"X_Forwarded_Host", "Borda-Proto", "Borda-Client-IP", "Sec-CH-UA", "DNT",
	}

	for _, name := range attacks {
		t.Run(name, func(t *testing.T) {
			e := start(t, reflect, nil)

			attacker, body := e.get(t, "/", name, evil)

			if strings.Contains(body, evil) || attacker.Header.Get("Cache-Status") != "borda; fwd=miss; stored" {
				t.Errorf("attacker: %q got\n%s", attacker.Header.Get("Cache-Status"), body)
			}

			victim, body := e.get(t, "/")

			if strings.Contains(body, evil) || !strings.HasPrefix(victim.Header.Get("Cache-Status"), "borda; hit") {
				t.Errorf("victim: %q got\n%s", victim.Header.Get("Cache-Status"), body)
			}
		})
	}
}

func TestAdversarialUnknownHeaderNotShared(t *testing.T) {
	attacks := map[string][]string{
		"unknown":                {"X-Evil", evil},
		"unknown and hop-by-hop": {"X-Evil", evil, "X-Outro", "1", "Connection", "X-Outro"},
		"giant":                  {"X-Evil", evil + strings.Repeat("a", 8<<10)},
		"origin":                 {"Origin", "https://" + evil},
	}

	for name, headers := range attacks {
		t.Run(name, func(t *testing.T) {
			e := start(t, reflect, nil)

			if _, body := e.get(t, "/", headers...); !strings.Contains(body, evil) {
				t.Errorf("header did not reach the origin:\n%s", body)
			}

			if _, body := e.get(t, "/"); strings.Contains(body, evil) {
				t.Errorf("victim got\n%s", body)
			}
		})
	}
}

// Cabeçalho citado em Connection não chega à origem, então a resposta é a mesma de quem não o mandou.
func TestAdversarialHopByHopHeaderNotForwarded(t *testing.T) {
	e := start(t, reflect, nil)

	if _, body := e.get(t, "/", "X-Evil", evil, "Connection", "X-Evil"); strings.Contains(body, evil) {
		t.Errorf("origin received\n%s", body)
	}
}

func TestAdversarialFatGetNotShared(t *testing.T) {
	e := start(t, reflect, nil)

	req, err := http.NewRequest(http.MethodGet, e.url+"/", strings.NewReader(evil))

	if err != nil {
		t.Fatal(err)
	}

	req.Host = "site.test"
	resp, err := http.DefaultClient.Do(req)

	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if got := resp.Header.Get("Cache-Status"); got != "borda; fwd=bypass" {
		t.Errorf("Cache-Status = %q", got)
	}

	if _, body := e.get(t, "/"); strings.Contains(body, evil) || e.fetches.Load() != 2 {
		t.Errorf("fetches = %d, victim got\n%s", e.fetches.Load(), body)
	}
}

func TestAdversarialUnknownHostNotStored(t *testing.T) {
	e := start(t, reflect, nil)

	if resp, _ := e.get(t, "/", "Host", evil); resp.StatusCode != http.StatusMisdirectedRequest || e.fetches.Load() != 0 {
		t.Errorf("status = %d, fetches = %d", resp.StatusCode, e.fetches.Load())
	}

	e.expectMetric(t, "borda_store_objects 0")
}

// A porta do Host não entra na chave, então também não pode chegar à origem.
func TestAdversarialHostPortNotReflected(t *testing.T) {
	e := start(t, reflect, nil)

	for _, host := range []string{"SITE.test.:1337", "site.test"} {
		if _, body := e.get(t, "/", "Host", host); !strings.HasPrefix(body, "GET site.test/\n") || strings.Contains(body, "1337") {
			t.Errorf("host %q got\n%s", host, body)
		}
	}
}

func TestAdversarialOriginRedirectNotFollowed(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the redirect was followed")
	}))
	t.Cleanup(internal.Close)

	e := start(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/segredo", http.StatusFound)
	}, nil)

	req, err := http.NewRequest(http.MethodGet, e.url+"/", nil)

	if err != nil {
		t.Fatal(err)
	}

	req.Host = "site.test"
	resp, err := http.DefaultTransport.RoundTrip(req)

	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != internal.URL+"/segredo" {
		t.Errorf("status = %d, Location = %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

// A origem é um nome na configuração e o endereço real é de loopback: quem recusa é o transporte de verdade.
func TestAdversarialPrivateOrigin502(t *testing.T) {
	transport, err := origin.NewTransport(config.Site{Hosts: []string{"site.test"}, Origin: "http://origem.test"})

	if err != nil {
		t.Fatal(err)
	}

	e := start(t, reflect, func(_ *config.Site, req *http.Request) (*http.Response, error) {
		return transport.RoundTrip(req)
	})

	if resp, _ := e.get(t, "/"); resp.StatusCode != http.StatusBadGateway || e.fetches.Load() != 0 {
		t.Errorf("status = %d, fetches = %d", resp.StatusCode, e.fetches.Load())
	}

	e.expectMetric(t, `borda_origin_blocked_total{site="site.test"} 1`)
}
