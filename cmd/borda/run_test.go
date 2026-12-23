package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edsuuu/borda/internal/config"
)

func upstream(t *testing.T, body string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)

	return server
}

func write(t *testing.T, path, admin, host, origin string) {
	t.Helper()

	text := "[server]\nadmin = \"" + admin + "\"\n[cache]\ndir = \"" + filepath.Join(filepath.Dir(path), "cache") +
		"\"\n[[site]]\nhosts = [\"" + host + "\"]\norigin = \"" + origin + "\"\n"

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReloadSwapsSitesAndOrigins(t *testing.T) {
	old, next := upstream(t, "antiga"), upstream(t, "nova")
	path := filepath.Join(t.TempDir(), "borda.toml")
	write(t, path, "127.0.0.1:0", "a.test", old.URL)

	cfg, err := config.Load(path)

	if err != nil {
		t.Fatal(err)
	}

	public, _, reload, err := wire(path, cfg)

	if err != nil {
		t.Fatal(err)
	}

	ask := func(host string) string {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = host
		recorder := httptest.NewRecorder()
		public.ServeHTTP(recorder, request)

		return recorder.Body.String()
	}

	write(t, path, "127.0.0.1:0", "b.test", next.URL)
	_, apply, err := reload()

	if err != nil {
		t.Fatal(err)
	}

	if got := ask("a.test"); got != "antiga" {
		t.Errorf("before apply: %q", got)
	}

	apply()

	if got := ask("b.test"); got != "nova" {
		t.Errorf("after apply: %q", got)
	}

	if got := ask("a.test"); got == "antiga" {
		t.Error("removed site still answers")
	}

	write(t, path, "127.0.0.1:1", "b.test", next.URL)

	if _, _, err := reload(); err == nil || !strings.Contains(err.Error(), "reinicie") {
		t.Errorf("listener change accepted: %v", err)
	}
}

func TestCheckCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "borda.toml")
	write(t, path, "127.0.0.1:0", "a.test", "http://127.0.0.1:9")

	if err := dispatch([]string{"check", "-c", path}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "cache")); !os.IsNotExist(err) {
		t.Error("check created the cache directory")
	}

	if err := os.WriteFile(path, []byte("[cache\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := dispatch([]string{"check", "-c", path}); err == nil {
		t.Error("broken file accepted")
	}
}
