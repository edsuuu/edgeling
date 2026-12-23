package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
)

// output devolve o que f escreveu na saída padrão.
func output(t *testing.T, f func() error) (string, error) {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "stdout")

	if err != nil {
		t.Fatal(err)
	}

	stdout := os.Stdout
	os.Stdout = file

	defer func() { os.Stdout = stdout }()

	failure := f()
	written, err := os.ReadFile(file.Name())

	if err != nil {
		t.Fatal(err)
	}

	return string(written), failure
}

func TestCheckWarnsLocalhostOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "edgeling.toml")
	write(t, path, "127.0.0.1:0", "a.test", "http://localhost:3000")

	printed, err := output(t, func() error { return dispatch([]string{"check", "-c", path}) })

	if err != nil || !strings.Contains(printed, "aviso: ") || !strings.Contains(printed, "allow_private_origin") {
		t.Errorf("err = %v, output = %q", err, printed)
	}

	write(t, path, "127.0.0.1:0", "a.test", "http://127.0.0.1:3000")

	if printed, err := output(t, func() error { return dispatch([]string{"check", "-c", path}) }); err != nil || strings.Contains(printed, "aviso") {
		t.Errorf("IP literal: err = %v, output = %q", err, printed)
	}
}

// writeWithToken monta um edgeling.toml com purge ligado. admin é o endereço que o comando purge vai chamar.
func writeWithToken(t *testing.T, path, admin, token, origin string) {
	t.Helper()

	dir := filepath.Dir(path)
	secret := filepath.Join(dir, "admin.token")

	if err := os.WriteFile(secret, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}

	text := "[server]\nhttp = \"127.0.0.1:0\"\nadmin = \"" + admin + "\"\nadmin_token_file = \"" + secret + "\"\n[cache]\ndir = \"" +
		filepath.Join(dir, "cache") + "\"\n[[site]]\nhosts = [\"a.test\"]\norigin = \"" + origin + "\"\n"

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeCommand(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=600")
		io.WriteString(w, "ola")
	}))
	t.Cleanup(origin.Close)

	administration := httptest.NewUnstartedServer(nil)
	path := filepath.Join(t.TempDir(), "edgeling.toml")
	writeWithToken(t, path, administration.Listener.Addr().String(), "segredo-de-teste\n", origin.URL)

	cfg, err := config.Load(path)

	if err != nil {
		t.Fatal(err)
	}

	live, err := wire(path, cfg)

	if err != nil {
		t.Fatal(err)
	}

	administration.Config.Handler = live.admin
	administration.Start()
	t.Cleanup(administration.Close)

	ask := func(front http.Handler) string {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = "a.test"
		recorder := httptest.NewRecorder()
		front.ServeHTTP(recorder, request)

		return recorder.Header().Get("Cache-Status")
	}

	ask(live.public)

	if got := ask(live.public); !strings.HasPrefix(got, "edgeling; hit") {
		t.Fatalf("before: %q", got)
	}

	printed, err := output(t, func() error { return dispatch([]string{"purge", "-c", path, "--url", "http://a.test/"}) })

	if err != nil || !strings.Contains(printed, `"applied"`) {
		t.Fatalf("purge: %v %q", err, printed)
	}

	// O 200 quer dizer gravado: outra subida no mesmo diretório não volta atrás.
	restarted, err := wire(path, cfg)

	if err != nil {
		t.Fatal(err)
	}

	if got := ask(restarted.public); got != "edgeling; fwd=miss; stored" {
		t.Errorf("after restart: %q", got)
	}

	for name, test := range map[string]struct {
		args []string
		want string
	}{
		"unknown host": {[]string{"--url", "http://outro.test/"}, "404"},
		"nothing":      {nil, "400"},
		"two":          {[]string{"--all", "--tag", "x"}, "400"},
		"loose word":   {[]string{"http://a.test/"}, "--url"},
	} {
		err := dispatch(append([]string{"purge", "-c", path}, test.args...))

		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestAdminTokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "edgeling.toml")
	writeWithToken(t, path, "127.0.0.1:0", " \n", "http://127.0.0.1:9")

	if err := dispatch([]string{"check", "-c", path}); err == nil || !strings.Contains(err.Error(), "admin_token_file") {
		t.Errorf("empty token: %v", err)
	}

	os.Remove(filepath.Join(filepath.Dir(path), "admin.token"))

	if err := dispatch([]string{"check", "-c", path}); err == nil {
		t.Error("missing token file accepted")
	}

	write(t, path, "127.0.0.1:0", "a.test", "http://127.0.0.1:9")

	if err := dispatch([]string{"purge", "-c", path, "--all"}); err == nil || !strings.Contains(err.Error(), "admin_token_file") {
		t.Errorf("no token configured: %v", err)
	}
}
