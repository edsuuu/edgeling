package store_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/engine"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/purge"
	"github.com/edsuuu/edgeling/internal/store"
)

// Sem permissão no diretório do cache, a resposta sai mesmo assim.
func TestStoreWriteErrorServesPassThrough(t *testing.T) {
	dir := t.TempDir()
	objects, err := store.Open(dir, 1<<20)

	if err != nil {
		t.Fatal(err)
	}

	marks, err := purge.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	temporary := filepath.Join(dir, "tmp")

	if err := os.Chmod(temporary, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { os.Chmod(temporary, 0o700) })

	site := config.Site{Hosts: []string{"site.test"}, Origin: "http://origem.test"}
	registry := metrics.New()
	front := engine.New(objects, guard.New([]config.Site{site}), marks, registry, func(*config.Site, *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Cache-Control": {"max-age=60"}},
			Body:       io.NopCloser(strings.NewReader("conteudo")),
		}, nil
	})

	for range 2 {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = "site.test"
		recorder := httptest.NewRecorder()
		front.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusOK || recorder.Body.String() != "conteudo" || recorder.Header().Get("Cache-Status") != "edgeling; fwd=miss" {
			t.Errorf("status = %d, body = %q, Cache-Status = %q", recorder.Code, recorder.Body, recorder.Header().Get("Cache-Status"))
		}
	}

	var output strings.Builder

	registry.WriteTo(&output)

	if !strings.Contains(output.String(), "edgeling_store_errors_total 2\n") {
		t.Errorf("metrics:\n%s", output.String())
	}
}
