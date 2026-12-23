package admin

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/purge"
)

func api(t *testing.T) (http.Handler, *purge.Marks, string) {
	t.Helper()

	dir := t.TempDir()
	marks, err := purge.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	sites := []config.Site{{Hosts: []string{"site.test", "::1"}}}

	return New(metrics.New(), guard.New(sites), marks, "segredo", "local", nil), marks, dir
}

func post(handler http.Handler, body string) (int, string) {
	req := httptest.NewRequest(http.MethodPost, "/purge", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer segredo")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	return recorder.Code, recorder.Body.String()
}

// Diário que recusa escrita: a marca vale em memória e quem chamou recebe 500, nunca 200.
func TestJournalWriteFailure(t *testing.T) {
	handler, marks, dir := api(t)
	cached := marks.Stamp()
	path := filepath.Join(dir, "purge.log")
	os.Remove(path)

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	status, response := post(handler, `{"url": "http://site.test/a"}`)

	if status != http.StatusInternalServerError || !strings.Contains(response, "não foi gravado") {
		t.Errorf("status = %d, response = %q", status, response)
	}

	if marks.Valid("http://site.test/a", nil, cached) {
		t.Error("the mark does not hold in memory")
	}
}

func TestPurgeRequests(t *testing.T) {
	tests := []struct {
		body   string
		status int
		value  string
	}{
		{`{"url": "https://SITE.test.:443"}`, 200, "site.test/"},
		{`{"url": "http://site.test?b=2&a=1"}`, 200, "site.test/?b=2&a=1"},
		{`{"url": "http://[::1]:8080/a#topo"}`, 200, "::1/a"},
		{`{"prefix": "https://site.test/docs/"}`, 200, "site.test/docs/"},
		{`{"tag": "home"}`, 200, "home"},
		{`{"all": true}`, 200, ""},
		{``, 400, ""},
		{`{}`, 400, ""},
		{`{"all": false}`, 400, ""},
		{`{"tag": "a", "all": true}`, 400, ""},
		{`{"tags": "a"}`, 400, ""},
		{`{"url": "site.test/a"}`, 400, ""},
		{`{"url": "ftp://site.test/a"}`, 400, ""},
		{`{"url": "http://site.test/a b"}`, 400, ""},
		{`{"url": "http://user@site.test/"}`, 404, ""},
		{`{"tag": "` + strings.Repeat("x", maxBody) + `"}`, 400, ""},
	}

	for _, test := range tests {
		t.Run(test.body[:min(len(test.body), 60)], func(t *testing.T) {
			handler, marks, _ := api(t)
			status, response := post(handler, test.body)

			if status != test.status {
				t.Fatalf("status = %d, response = %q", status, response)
			}

			records, _, _ := marks.Since(marks.Epoch(), 0)

			if test.status != 200 {
				if len(records) != 0 {
					t.Errorf("records = %v", records)
				}

				return
			}

			if len(records) != 1 || records[0].Value != test.value || response != "{\"applied\":[\"local\"]}\n" {
				t.Errorf("records = %v, response = %q", records, response)
			}
		})
	}

	handler, _, _ := api(t)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/purge", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status = %d", recorder.Code)
	}
}
