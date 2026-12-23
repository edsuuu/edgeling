package engine_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/purge"
)

func (e *edge) purge(t *testing.T, kind, value string) {
	t.Helper()

	if _, err := e.marks.Apply(purge.Record{Seq: e.marks.Stamp(), Kind: kind, Value: value}); err != nil {
		t.Fatal(err)
	}
}

// O seguidor chega depois de um purge por tag, antes de a busca em curso mostrar as tags: ele entra nela e só
// descobre quando os cabeçalhos chegam.
func TestPurgeFollowerOfOlderFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int

		var e *edge

		e = newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
			calls++
			call := calls
			time.Sleep(time.Second)

			return reply(http.StatusOK, fmt.Sprintf("v%d", call), "Cache-Control", "max-age=60", "Surrogate-Key", "home")
		})
		results := make(chan string, 2)
		ask := func() { results <- string(e.get().body) }

		go ask()
		synctest.Wait()
		time.Sleep(time.Millisecond)
		e.purge(t, purge.KindTag, "home")
		go ask()

		first, second := <-results, <-results

		if first+second != "v1v2" && first+second != "v2v1" {
			t.Errorf("bodies = %q %q", first, second)
		}

		synctest.Wait()

		if got := e.get(); string(got.body) != "v2" {
			t.Errorf("then: %q", got.body)
		}

		e.expectFetches(t, 2)
	})
}

// Um 304 de uma revalidação que começou antes do purge não pode dar carimbo novo ao corpo antigo.
func TestPurgeDuringRevalidation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var conditionals []string

		e := newEdge(t, config.Site{}, 1<<20, func(req *http.Request) (*http.Response, error) {
			etag := req.Header.Get("If-None-Match")
			conditionals = append(conditionals, etag)
			time.Sleep(time.Second)

			if etag != "" {
				return reply(http.StatusNotModified, "", "Cache-Control", "max-age=60", "ETag", `"1"`)
			}

			return reply(http.StatusOK, fmt.Sprintf("v%d", len(conditionals)), "Cache-Control", "max-age=60", "ETag", `"1"`)
		})

		e.get()
		time.Sleep(2 * time.Minute)

		done := make(chan struct{})

		go func() {
			e.get()
			close(done)
		}()

		synctest.Wait()
		e.purge(t, purge.KindURL, "http://site.test/")
		<-done

		got := e.get()

		if status := got.header.Get("Cache-Status"); string(got.body) != "v3" || !strings.HasPrefix(status, "edgeling; fwd=miss") {
			t.Errorf("body = %q, Cache-Status = %q", got.body, status)
		}

		if want := []string{"", `"1"`, ""}; fmt.Sprint(conditionals) != fmt.Sprint(want) {
			t.Errorf("conditionals = %q, want %q", conditionals, want)
		}
	})
}

// Objeto purgado não é antigo: não cobre falha da origem.
func TestPurgedObjectDoesNotCoverFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		down := false
		e := newEdge(t, config.Site{}, 1<<20, func(*http.Request) (*http.Response, error) {
			if down {
				return reply(http.StatusServiceUnavailable, "fora")
			}

			resp, err := reply(http.StatusOK, "segredo", "Cache-Control", "max-age=1, stale-if-error=600, stale-while-revalidate=600")
			resp.Body = io.NopCloser(strings.NewReader("segredo"))

			return resp, err
		})

		e.get()
		time.Sleep(time.Minute)
		down = true
		e.purge(t, purge.KindAll, "")

		if got := e.get(); got.status != http.StatusServiceUnavailable || string(got.body) != "fora" {
			t.Errorf("status = %d, body = %q", got.status, got.body)
		}
	})
}
