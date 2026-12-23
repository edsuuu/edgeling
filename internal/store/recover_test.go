package store

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// O que um kill -9 deixa para trás some na abertura, e nada truncado é servido.
func TestRecoverAfterCrash(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1<<20)
	put(t, s, "inteiro", "conteudo")
	put(t, s, "cortado", "conteudo")
	put(t, s, "estragado", "conteudo")

	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o700)

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		return path
	}

	orphan := write(objectName("orfao")+".body", "sem meta")
	truncated := write(objectName("cortado")+".body", "cont")
	broken := write(objectName("estragado")+".meta", "{")
	temporary := write("tmp/edgeling-XYZ.body", "pela metade")
	foreign := write("objects/ab/anotacao.body", "não é meu")

	reopened, err := Open(dir, 1<<20)

	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		orphan, truncated, strings.TrimSuffix(truncated, ".body") + ".meta",
		broken, strings.TrimSuffix(broken, ".meta") + ".body", temporary,
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s survived", filepath.Base(path))
		}
	}

	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("removed a file that is not ours: %v", err)
	}

	if objects, bytes := reopened.Stats(); objects != 1 || bytes != 8 {
		t.Errorf("stats = %d %d", objects, bytes)
	}

	_, file, ok := reopened.Get("inteiro")

	if !ok {
		t.Fatal("the whole object is gone")
	}

	defer file.Close()

	if body, _ := io.ReadAll(file); string(body) != "conteudo" {
		t.Errorf("body = %q", body)
	}
}

// Com max_size menor no arquivo de configuração, a abertura já deixa o diretório dentro do limite.
func TestReopenWithSmallerLimit(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1<<20)

	for i, variant := range []string{"velho", "meio", "novo"} {
		writer := begin(t, s, Meta{Primary: "p", Variant: variant, ResponseTime: time.Unix(int64(i), 0)})
		writer.Write([]byte(strings.Repeat("x", 1000)))

		if err := writer.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	reopened, err := Open(dir, 2000)

	if err != nil {
		t.Fatal(err)
	}

	if used := onDisk(t, reopened, dir); used > 2000 || !has(reopened, "novo") || has(reopened, "velho") {
		t.Errorf("disk = %d, novo = %v, velho = %v", used, has(reopened, "novo"), has(reopened, "velho"))
	}
}
