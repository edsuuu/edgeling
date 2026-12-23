package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// serveChild sobe o edgeling em um processo à parte e devolve o endereço público.
func serveChild(t *testing.T, path string) (*exec.Cmd, string) {
	t.Helper()

	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "EDGELING_TEST_RUN="+path)
	stdout, err := child.StdoutPipe()

	if err != nil {
		t.Fatal(err)
	}

	if err := child.Start(); err != nil {
		t.Fatal(err)
	}

	watchdog := time.AfterFunc(30*time.Second, func() { child.Process.Kill() })
	t.Cleanup(func() {
		watchdog.Stop()
		child.Process.Kill()
		child.Wait()
	})

	lines := bufio.NewScanner(stdout)
	address := ""

	for lines.Scan() {
		var line struct{ Msg, Listener, Address string }

		if json.Unmarshal(lines.Bytes(), &line) != nil || line.Msg != "ouvindo" {
			continue
		}

		if line.Listener == "http" {
			address = line.Address
		}

		if line.Listener == "admin" {
			// Sem ler o resto, o log encheria o pipe e pararia o processo.
			go io.Copy(io.Discard, stdout)

			return child, address
		}
	}

	t.Fatal("o edgeling não subiu")

	return nil, ""
}

// kill -9 no meio de uma escrita: o reinício é limpo e o pedaço gravado nunca é servido.
func TestKillDuringWrite(t *testing.T) {
	var calls atomic.Int64

	half := strings.Repeat("a", 64<<10)
	release := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=600")

		if calls.Add(1) == 1 {
			io.WriteString(w, half)
			w.(http.Flusher).Flush()
			<-release
		}

		io.WriteString(w, "inteiro")
	}))
	t.Cleanup(origin.Close)
	t.Cleanup(func() { close(release) })

	dir := t.TempDir()
	path := filepath.Join(dir, "edgeling.toml")
	writeWithToken(t, path, "127.0.0.1:0", "segredo-de-teste", origin.URL)

	ask := func(address string) *http.Response {
		request, err := http.NewRequest(http.MethodGet, "http://"+address+"/", nil)

		if err != nil {
			t.Fatal(err)
		}

		request.Host = "a.test"
		response, err := http.DefaultClient.Do(request)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { response.Body.Close() })

		return response
	}

	child, address := serveChild(t, path)

	if _, err := io.ReadFull(ask(address).Body, make([]byte, len(half))); err != nil {
		t.Fatal(err)
	}

	temporaries := filepath.Join(dir, "cache", "tmp")

	if left, _ := os.ReadDir(temporaries); len(left) == 0 {
		t.Fatal("nothing was being written")
	}

	child.Process.Kill()
	child.Wait()

	_, address = serveChild(t, path)

	if left, err := os.ReadDir(temporaries); err != nil || len(left) != 0 {
		t.Errorf("tmp after restart = %v, %v", left, err)
	}

	response := ask(address)
	body, err := io.ReadAll(response.Body)

	if err != nil || string(body) != "inteiro" || response.Header.Get("Cache-Status") != "edgeling; fwd=miss; stored" {
		t.Errorf("body = %d bytes, Cache-Status = %q, err = %v", len(body), response.Header.Get("Cache-Status"), err)
	}
}
