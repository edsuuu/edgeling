package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestMain deixa o binário de teste se passar pelo edgeling, para sinais atingirem um processo à parte.
func TestMain(m *testing.M) {
	if path := os.Getenv("EDGELING_TEST_RUN"); path != "" {
		os.Args = []string{"edgeling", "run", "-c", path}
		main()

		return
	}

	os.Exit(m.Run())
}

// feed escreve no FIFO assim que o outro processo o abre para ler.
func feed(t *testing.T, path, text string, before func()) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for {
		pipe, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)

		if err == nil {
			defer pipe.Close()

			before()

			if _, err := io.WriteString(pipe, text); err != nil {
				t.Fatalf("o processo parou de ler: %v", err)
			}

			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("o processo não abriu o arquivo: %v", err)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// Um SIGHUP que chega antes de as portas abrirem não pode matar o processo nem se perder.
func TestHangupDuringStartupReloads(t *testing.T) {
	old, next := upstream(t, "antiga"), upstream(t, "nova")
	dir := t.TempDir()
	path := filepath.Join(dir, "edgeling.toml")

	// Com um FIFO no lugar do arquivo, a subida fica parada lendo a configuração até o teste escrever.
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}

	text := func(origin string) string {
		return "[server]\nhttp = \"127.0.0.1:0\"\nadmin = \"127.0.0.1:0\"\n[cache]\ndir = \"" + filepath.Join(dir, "cache") +
			"\"\n[[site]]\nhosts = [\"a.test\"]\norigin = \"" + origin + "\"\n"
	}

	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "EDGELING_TEST_RUN="+path)
	output, err := child.StdoutPipe()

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

	lines := bufio.NewScanner(output)
	address := ""
	wait := func(message string) {
		t.Helper()

		for lines.Scan() {
			var line struct{ Msg, Listener, Address string }

			if json.Unmarshal(lines.Bytes(), &line) != nil {
				continue
			}

			if line.Listener == "http" {
				address = line.Address
			}

			if line.Msg == message && (message != "ouvindo" || line.Listener == "admin") {
				return
			}
		}

		t.Fatalf("o processo terminou antes de %q: %v", message, child.Wait())
	}

	feed(t, path, text(old.URL), func() {
		if err := child.Process.Signal(syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
	})
	wait("ouvindo")
	feed(t, path, text(next.URL), func() {})
	wait("configuração recarregada")

	request, err := http.NewRequest(http.MethodGet, "http://"+address+"/", nil)

	if err != nil {
		t.Fatal(err)
	}

	request.Host = "a.test"
	response, err := http.DefaultClient.Do(request)

	if err != nil {
		t.Fatal(err)
	}

	defer response.Body.Close()

	if body, _ := io.ReadAll(response.Body); string(body) != "nova" {
		t.Errorf("depois da recarga: %q", body)
	}
}
