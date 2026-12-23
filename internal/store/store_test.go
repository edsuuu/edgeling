package store

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func files(t *testing.T, dir string) []string {
	t.Helper()

	found, err := filepath.Glob(filepath.Join(dir, "objects", "*", "*"))

	if err != nil {
		t.Fatal(err)
	}

	return found
}

func put(t *testing.T, s *Store, variant, body string) error {
	t.Helper()

	writer, err := s.Begin(Meta{Primary: "p", Variant: variant, Status: 200, Header: http.Header{"Etag": {`"1"`}}})

	if err != nil {
		return err
	}

	defer writer.Abort()

	if _, err := writer.Write([]byte(body)); err != nil {
		return err
	}

	return writer.Commit()
}

func TestStoreBeginCommitGet(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, 1000)

	if err != nil {
		t.Fatal(err)
	}

	writer, err := s.Begin(Meta{Primary: "p", Variant: "v", VaryNames: []string{"Accept-Language"}, Status: 200})

	if err != nil {
		t.Fatal(err)
	}

	writer.Write([]byte("conteudo"))

	if _, _, ok := s.Get("v"); ok || len(files(t, dir)) != 0 {
		t.Fatal("object visible before Commit")
	}

	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}

	writer.Abort()

	meta, file, ok := s.Get("v")

	if !ok || len(files(t, dir)) != 2 {
		t.Fatalf("ok = %v, files = %v", ok, files(t, dir))
	}

	body, _ := io.ReadAll(file)
	file.Close()

	if string(body) != "conteudo" || meta.Size != 8 {
		t.Errorf("body = %q, size = %d", body, meta.Size)
	}

	if names, ok := s.VaryNames("p"); !ok || names[0] != "Accept-Language" {
		t.Errorf("vary = %v", names)
	}

	aborted, _ := s.Begin(Meta{Primary: "p", Variant: "other"})
	aborted.Write([]byte("lixo"))
	aborted.Abort()

	temporary, _ := os.ReadDir(filepath.Join(dir, "tmp"))

	if len(files(t, dir)) != 2 || len(temporary) != 0 {
		t.Errorf("Abort left files: %v %v", files(t, dir), temporary)
	}

	if objects, bytes := s.Stats(); objects != 1 || bytes != 8 {
		t.Errorf("stats = %d %d", objects, bytes)
	}
}

func TestStoreNeverPassesMaxSize(t *testing.T) {
	s, err := Open(t.TempDir(), 10)

	if err != nil {
		t.Fatal(err)
	}

	if err := put(t, s, "a", "123456"); err != nil {
		t.Fatal(err)
	}

	if err := put(t, s, "b", "123456"); err == nil {
		t.Error("stored past the limit")
	}

	// Regravar o mesmo objeto depois de um Abort não pode contar o espaço duas vezes.
	if err := put(t, s, "a", "1234"); err != nil {
		t.Fatal(err)
	}

	if objects, bytes := s.Stats(); objects != 1 || bytes != 4 {
		t.Errorf("stats = %d %d", objects, bytes)
	}
}

func TestStoreReopen(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1000)
	put(t, s, "a", "inteiro")
	put(t, s, "b", "cortado")

	_, file, _ := s.Get("b")
	os.Truncate(file.Name(), 2)
	file.Close()

	foreign := filepath.Join(dir, "tmp", "nao-e-meu")
	os.WriteFile(foreign, nil, 0o600)
	os.WriteFile(filepath.Join(dir, "tmp", "borda-resto.body"), []byte("x"), 0o600)

	reopened, err := Open(dir, 1000)

	if err != nil {
		t.Fatal(err)
	}

	if objects, bytes := reopened.Stats(); objects != 1 || bytes != 7 {
		t.Errorf("stats = %d %d", objects, bytes)
	}

	if _, _, ok := reopened.Get("b"); ok {
		t.Error("served truncated object")
	}

	left, _ := os.ReadDir(filepath.Join(dir, "tmp"))

	if len(left) != 1 || left[0].Name() != "nao-e-meu" {
		t.Errorf("tmp = %v, want only the file that is not ours", left)
	}
}

func TestVariantCap(t *testing.T) {
	s, _ := Open(t.TempDir(), 1000)

	for i := range maxVariants + 1 {
		if err := put(t, s, fmt.Sprint(i), "x"); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, ok := s.Get("0"); ok {
		t.Error("the oldest variant survived")
	}

	if objects, bytes := s.Stats(); objects != maxVariants || bytes != maxVariants {
		t.Errorf("stats = %d %d", objects, bytes)
	}
}

func TestUpdateMeta(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1000)
	put(t, s, "v", "corpo")

	meta, file, _ := s.Get("v")
	file.Close()

	fresh := meta
	fresh.Header = http.Header{"Etag": {`"2"`}}
	fresh.VaryNames = []string{"x-foo"}

	if err := s.UpdateMeta("v", fresh); err != nil {
		t.Fatal(err)
	}

	reopened, _ := Open(dir, 1000)

	for _, opened := range []*Store{s, reopened} {
		got, file, ok := opened.Get("v")

		if !ok {
			t.Fatal("the object is gone")
		}

		body, _ := io.ReadAll(file)
		file.Close()

		if got.Header.Get("Etag") != `"2"` || string(body) != "corpo" {
			t.Errorf("header = %v, body = %q", got.Header, body)
		}

		if names, _ := opened.VaryNames("p"); !slices.Equal(names, []string{"x-foo"}) {
			t.Errorf("vary = %v", names)
		}
	}

	// O 304 de uma versão que já saiu não pode reescrever a que entrou no lugar.
	put(t, s, "v", "outro corpo")

	if err := s.UpdateMeta("v", fresh); !errors.Is(err, ErrReplaced) {
		t.Errorf("err = %v, want ErrReplaced", err)
	}

	if left := temporaries(t, dir); left != 0 {
		t.Errorf("temporaries = %d", left)
	}
}

func TestDeletePrimaryAndClear(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1000)
	put(t, s, "a", "1")
	put(t, s, "b", "2")

	writer, _ := s.Begin(Meta{Primary: "outra", Variant: "c"})
	writer.Commit()

	s.DeletePrimary("p")
	s.DeletePrimary("inexistente")

	if objects, bytes := s.Stats(); objects != 1 || bytes != 0 || len(files(t, dir)) != 2 {
		t.Errorf("stats = %d %d, files = %v", objects, bytes, files(t, dir))
	}

	if _, ok := s.VaryNames("p"); ok {
		t.Error("the URL without objects is still indexed")
	}

	s.Clear()

	if objects, _ := s.Stats(); objects != 0 || len(files(t, dir)) != 0 {
		t.Errorf("objects = %d, files = %v", objects, files(t, dir))
	}
}

// Um cliente que inventa URLs não pode fazer a memória crescer com o Vary de respostas que nunca viram objeto.
func TestLearnVaryIsBounded(t *testing.T) {
	s, _ := Open(t.TempDir(), 1000)
	put(t, s, "v", "x")
	s.LearnVary("p", []string{"x-foo", "accept"})
	s.LearnVary("p", []string{"x-foo"})

	for i := range 3 * maxUnused {
		s.LearnVary(fmt.Sprint(i), []string{"dnt"})
	}

	if len(s.urls) > maxUnused+1 {
		t.Errorf("urls = %d", len(s.urls))
	}

	if names, _ := s.VaryNames("p"); !slices.Equal(names, []string{"accept", "x-foo"}) {
		t.Errorf("vary = %v", names)
	}
}
