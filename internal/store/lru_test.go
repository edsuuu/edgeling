package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// onDisk soma os arquivos de objects/ e tmp/. Com a trava do store nada é reservado, publicado nem expulso no
// meio da conta.
func onDisk(t *testing.T, s *Store, dir string) (total int64) {
	t.Helper()

	s.mutex.Lock()
	defer s.mutex.Unlock()

	for _, sub := range []string{"objects", "tmp"} {
		err := filepath.WalkDir(filepath.Join(dir, sub), func(_ string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}

			info, err := entry.Info()

			// Uma escrita encerrada apaga os temporários dela fora da trava.
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			if err == nil {
				total += info.Size()
			}

			return err
		})

		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Error(err)
		}
	}

	return total
}

func has(s *Store, variant string) bool {
	_, file, ok := s.Get(variant)

	if ok {
		file.Close()
	}

	return ok
}

func TestLRUEvictsOldest(t *testing.T) {
	const limit = 50_000_000

	dir := t.TempDir()
	s, err := Open(dir, limit)

	if err != nil {
		t.Fatal(err)
	}

	evicted := 0
	s.OnEvict = func() { evicted++ }
	body := strings.Repeat("x", 1_000_000)

	for i := range 200 {
		if err := put(t, s, fmt.Sprint(i), body); err != nil {
			t.Fatalf("object %d: %v", i, err)
		}

		// O primeiro é usado o tempo todo e não pode sair.
		if !has(s, "0") {
			t.Fatalf("the object in use was evicted at %d", i)
		}

		if used := onDisk(t, s, dir); used > limit {
			t.Fatalf("disk = %d at %d", used, i)
		}
	}

	for i := 190; i < 200; i++ {
		if !has(s, fmt.Sprint(i)) {
			t.Errorf("recent object %d is gone", i)
		}
	}

	objects, _ := s.Stats()

	if has(s, "1") || evicted != 200-objects || objects < 45 {
		t.Errorf("objects = %d, evicted = %d", objects, evicted)
	}
}

func TestImpossibleObjectEvictsNothing(t *testing.T) {
	s, _ := Open(t.TempDir(), 10_000)
	put(t, s, "a", "fica")

	if _, err := s.Begin(Meta{Primary: "p", Variant: "grande", Size: 20_000}); !errors.Is(err, ErrFull) {
		t.Errorf("err = %v, want ErrFull", err)
	}

	if !has(s, "a") {
		t.Error("the cache was emptied for an object that never fits")
	}
}

// 50 escritas de 10 MB sem tamanho anunciado, num cache de 50 MB: o que não cabe segue pela memória.
func TestConcurrentWritesRespectMaxSize(t *testing.T) {
	const (
		limit   = 50_000_000
		writers = 50
		chunk   = 250_000
		chunks  = 40
	)

	dir := t.TempDir()
	s, err := Open(dir, limit)

	if err != nil {
		t.Fatal(err)
	}

	var group, started sync.WaitGroup
	var peak, complete, relayed atomic.Int64

	started.Add(writers)

	for i := range writers {
		group.Go(func() {
			writer, err := s.Begin(Meta{Primary: fmt.Sprint(i), Variant: fmt.Sprint(i), Status: 200})

			if err != nil {
				started.Done()
				t.Error(err)

				return
			}

			body, _ := writer.NewReader()
			done := make(chan struct{})

			go func() {
				defer close(done)
				defer body.Close()

				received, err := io.ReadAll(body)

				if err == nil && len(received) == chunk*chunks && bytes.Count(received, []byte{byte(i)}) == len(received) {
					complete.Add(1)
				}
			}()

			started.Done()
			started.Wait()

			piece := bytes.Repeat([]byte{byte(i)}, chunk)
			recording := true

			for range chunks {
				written := 0

				if recording {
					written, err = writer.Write(piece)
					recording = err == nil
				}

				if !recording {
					relayed.Add(1)

					if err := writer.Relay(piece[written:]); err != nil {
						t.Error(err)
					}
				}

				used := onDisk(t, s, dir)

				for current := peak.Load(); used > current && !peak.CompareAndSwap(current, used); current = peak.Load() {
				}
			}

			if err := writer.Commit(); err != nil {
				t.Error(err)
			}

			<-done
		})
	}

	group.Wait()

	if peak.Load() > limit || relayed.Load() == 0 {
		t.Errorf("peak = %d, relayed = %d", peak.Load(), relayed.Load())
	}

	if complete.Load() != writers {
		t.Errorf("%d of %d clients got the whole body", complete.Load(), writers)
	}

	if used := onDisk(t, s, dir); used > limit || temporaries(t, dir) != 0 {
		t.Errorf("disk = %d, temporaries = %d", used, temporaries(t, dir))
	}
}

// A busca que começou antes e terminou depois não pode tomar o lugar da mais nova.
func TestOlderFetchDoesNotReplaceNewer(t *testing.T) {
	s, _ := Open(t.TempDir(), 1<<20)
	older := begin(t, s, Meta{Primary: "p", Variant: "v", Stamp: 1})
	newer := begin(t, s, Meta{Primary: "p", Variant: "v", Stamp: 2})

	newer.Write([]byte("novo"))
	older.Write([]byte("antigo"))

	for _, writer := range []*Writer{newer, older} {
		if err := writer.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	meta, file, ok := s.Get("v")

	if !ok {
		t.Fatal("no object")
	}

	defer file.Close()

	if body, _ := io.ReadAll(file); string(body) != "novo" || meta.Stamp != 2 || s.MaxStamp() != 2 {
		t.Errorf("body = %q, stamp = %d, max = %d", body, meta.Stamp, s.MaxStamp())
	}
}
