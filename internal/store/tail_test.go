package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func begin(t *testing.T, s *Store, m Meta) *Writer {
	t.Helper()

	writer, err := s.Begin(m)

	if err != nil {
		t.Fatal(err)
	}

	return writer
}

func open(t *testing.T, w *Writer) io.ReadCloser {
	t.Helper()

	body, ok := w.NewReader()

	if !ok {
		t.Fatal("the writer refused a reader")
	}

	return body
}

func temporaries(t *testing.T, dir string) int {
	t.Helper()

	found, err := os.ReadDir(filepath.Join(dir, "tmp"))

	if err != nil {
		t.Fatal(err)
	}

	return len(found)
}

// Quem chega no meio lê do começo, acompanha o resto e só vê EOF depois do Commit.
func TestReaderFollowsWriter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := Open(t.TempDir(), 1000)
		writer := begin(t, s, Meta{Primary: "p", Variant: "v"})
		first := make([]byte, 100)

		early := open(t, writer)
		writer.Write([]byte("um "))
		late := open(t, writer)

		if read, err := late.Read(first); string(first[:read]) != "um " || err != nil {
			t.Fatalf("late reader got %q %v", first[:read], err)
		}

		go func() {
			time.Sleep(time.Second)
			writer.Write([]byte("dois"))
			time.Sleep(time.Second)
			writer.Commit()
		}()

		started := time.Now()
		rest, err := io.ReadAll(late)

		if string(rest) != "dois" || err != nil || time.Since(started) != 2*time.Second {
			t.Errorf("late reader got %q %v after %s", rest, err, time.Since(started))
		}

		// O arquivo já foi renomeado: o leitor aberto antes continua valendo.
		if all, err := io.ReadAll(early); string(all) != "um dois" || err != nil {
			t.Errorf("early reader got %q %v", all, err)
		}

		if _, ok := writer.NewReader(); ok {
			t.Error("accepted a reader after Commit")
		}

		early.Close()
		late.Close()
		late.Close()

		if _, err := writer.file.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("file left open: %v", err)
		}
	})
}

func TestReaderSeesAbort(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1000)
	writer := begin(t, s, Meta{Primary: "p", Variant: "v"})
	body := open(t, writer)

	writer.Write([]byte("metade"))
	writer.Abort()

	if got, err := io.ReadAll(body); string(got) != "metade" || !errors.Is(err, ErrAborted) {
		t.Errorf("got %q %v", got, err)
	}

	body.Close()

	if _, _, ok := s.Get("v"); ok || temporaries(t, dir) != 0 {
		t.Errorf("ok = %v, temporaries = %d", ok, temporaries(t, dir))
	}
}

// Com o tamanho anunciado, o último pedaço só chega ao leitor quando o objeto já está publicado.
func TestReaderFinishesAfterPublish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := Open(t.TempDir(), 1000)
		writer := begin(t, s, Meta{Primary: "p", Variant: "v", Size: 7})
		body := open(t, writer)
		done := false

		go func() {
			io.ReadFull(body, make([]byte, 7))

			_, file, ok := s.Get("v")

			if !ok {
				t.Error("the whole body arrived before the object")

				return
			}

			file.Close()
			body.Close()
			done = true
		}()

		writer.Write([]byte("um "))
		writer.Write([]byte("dois"))
		synctest.Wait()

		if done {
			t.Error("the last chunk was visible before Commit")
		}

		writer.Commit()
		synctest.Wait()

		if !done {
			t.Error("the reader never finished")
		}
	})
}

// Sem espaço no disco, o corpo segue pela memória no ritmo do leitor mais lento, e ninguém perde um byte.
func TestRelayDeliversToEveryReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		s, _ := Open(dir, 1000)
		writer := begin(t, s, Meta{Primary: "p", Variant: "v"})
		s.maxBytes = writer.reserved + 6
		bodies := []io.ReadCloser{open(t, writer), open(t, writer), open(t, writer)}
		received := make([][]byte, len(bodies))

		var clients sync.WaitGroup

		for i, body := range bodies {
			clients.Go(func() {
				defer body.Close()

				buffer := make([]byte, 4)

				for {
					read, err := body.Read(buffer)
					received[i] = append(received[i], buffer[:read]...)

					// O último desiste no meio e não pode prender os outros.
					if err != nil || i == 2 && len(received[i]) > 8 {
						return
					}

					time.Sleep(time.Duration(i) * time.Second)
				}
			})
		}

		want := []byte("inicio")

		if _, err := writer.Write(want); err != nil {
			t.Fatal(err)
		}

		for range 5 {
			if _, err := writer.Write([]byte("pedaco")); !errors.Is(err, ErrFull) {
				t.Fatalf("err = %v, want ErrFull", err)
			}

			if err := writer.Relay([]byte("pedaco")); err != nil {
				t.Fatal(err)
			}

			want = append(want, "pedaco"...)
		}

		if _, ok := writer.NewReader(); ok {
			t.Error("accepted a reader that would miss the relayed part")
		}

		if err := writer.Commit(); err != nil {
			t.Fatal(err)
		}

		clients.Wait()

		for i, got := range received[:2] {
			if !bytes.Equal(got, want) {
				t.Errorf("reader %d got %q, want %q", i, got, want)
			}
		}

		if objects, bytes := s.Stats(); objects != 0 || bytes != 0 || temporaries(t, dir) != 0 {
			t.Errorf("stats = %d %d, temporaries = %d", objects, bytes, temporaries(t, dir))
		}
	})
}

func TestRelayWithoutReaders(t *testing.T) {
	s, _ := Open(t.TempDir(), 1000)
	writer := begin(t, s, Meta{Primary: "p", Variant: "v"})
	open(t, writer).Close()

	if err := writer.Relay([]byte("x")); !errors.Is(err, ErrNoReaders) {
		t.Errorf("err = %v, want ErrNoReaders", err)
	}

	writer.Abort()
}

func TestDiscardedWriterDoesNotPublish(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, 1000)
	writer := begin(t, s, Meta{Primary: "p", Variant: "v"})
	body := open(t, writer)

	writer.Write([]byte("antigo"))
	writer.Discard()

	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}

	if got, err := io.ReadAll(body); string(got) != "antigo" || err != nil {
		t.Errorf("got %q %v", got, err)
	}

	body.Close()

	if _, _, ok := s.Get("v"); ok || temporaries(t, dir) != 0 {
		t.Errorf("ok = %v, temporaries = %d", ok, temporaries(t, dir))
	}
}
