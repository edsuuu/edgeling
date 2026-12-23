package cluster

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func storeStats(t *testing.T, n *node) (objects, bytes int) {
	t.Helper()

	var text strings.Builder

	n.registry.WriteTo(&text)

	for _, line := range strings.Split(text.String(), "\n") {
		fmt.Sscanf(line, "edgeling_store_objects %d", &objects)
		fmt.Sscanf(line, "edgeling_store_bytes %d", &bytes)
	}

	return objects, bytes
}

// everywhere guarda o caminho no cache dos três.
func (g *grid) everywhere(path string) {
	g.t.Helper()

	for _, n := range g.nodes {
		n.local(path)

		if status := n.local(path); !isHit(status) {
			g.t.Fatalf("%s: %q", n.name, status)
		}
	}
}

func (g *grid) expectLocal(path string, hit bool, nodes ...*node) {
	g.t.Helper()

	for _, n := range nodes {
		if status := n.local(path); isHit(status) != hit {
			g.t.Errorf("node %d, %s: %q, want hit = %v", slices.Index(g.nodes, n), path, status, hit)
		}
	}
}

func TestPurgeBroadcast(t *testing.T) {
	g := ready(t, "hash", nil)
	g.everywhere("/a")
	g.everywhere("/b")
	status, answer := g.purge(g.nodes[0], `{"url": "http://site.test/a"}`)

	if status != http.StatusOK || !slices.Equal(answer.Applied, g.names(g.nodes...)) || answer.Pending != nil {
		t.Errorf("status = %d, answer = %+v", status, answer)
	}

	g.expectLocal("/a", false, g.nodes...)
	g.expectLocal("/b", true, g.nodes...)

	// O mesmo purge volta pelo diário dos três e não derruba o que veio depois.
	g.talk()
	g.expectLocal("/a", true, g.nodes...)
}

func TestPurgePendingWhenPeerDown(t *testing.T) {
	g := ready(t, "hash", nil)
	g.stop(g.nodes[2])

	for range 2 {
		status, answer := g.purge(g.nodes[0], `{"tag": "x"}`)

		if status != http.StatusAccepted || !slices.Equal(answer.Applied, g.names(g.nodes[:2]...)) || !slices.Equal(answer.Pending, g.names(g.nodes[2])) {
			t.Errorf("status = %d, answer = %+v", status, answer)
		}

		g.talk()
		g.talk()
	}
}

func TestRejoinCatchesUp(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/a")
	g.everywhere("/b")
	away := g.nodes[2]
	g.stop(away)
	g.purge(g.nodes[0], `{"url": "http://site.test/a"}`)
	g.start(away, nil)
	g.settle()
	g.expectLocal("/a", false, away)
	g.expectLocal("/b", true, away)
}

// O purge entrou por B enquanto A e C estavam fora; A sabe dele por B, e C por qualquer um dos dois.
func TestPurgeTravelsThroughAnotherNode(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/a")
	g.stop(g.nodes[0])
	g.stop(g.nodes[2])
	g.purge(g.nodes[1], `{"url": "http://site.test/a"}`)
	g.start(g.nodes[0], nil)
	g.settle()
	g.stop(g.nodes[1])
	g.start(g.nodes[2], nil)
	g.settle()
	g.expectLocal("/a", false, g.nodes[2])
}

func TestRejoinGapPurgesAll(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/a")
	recreated, away := g.nodes[0], g.nodes[2]
	g.stop(away)
	g.stop(recreated)

	if err := os.Remove(filepath.Join(recreated.dir, "purge.log")); err != nil {
		t.Fatal(err)
	}

	g.start(recreated, nil)
	g.start(away, nil)

	// Só o que voltou pergunta: o esvaziamento é dele e não chega aos outros.
	for range 2 {
		away.each(func(p *peer) { away.sync(t.Context(), p) })
	}

	if objects, _ := storeStats(t, away); objects != 0 {
		t.Errorf("objects = %d, want an empty cache", objects)
	}

	for _, n := range g.nodes[:2] {
		if objects, _ := storeStats(t, n); objects != 1 {
			t.Errorf("%s: objects = %d, want 1", n.name, objects)
		}

		if records, _, _ := n.marks.Since(n.marks.Epoch(), 0); len(records) != 0 {
			t.Errorf("%s: records = %v", n.name, records)
		}
	}
}

// Atraso grande não é aplicado um a um: cada purge custa um fsync.
func TestRejoinFarBehindPurgesAll(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/a")
	busy, away := g.nodes[0], g.nodes[2]
	g.stop(away)
	g.stop(busy)

	file, err := os.OpenFile(filepath.Join(busy.dir, "purge.log"), os.O_WRONLY|os.O_APPEND, 0)

	if err != nil {
		t.Fatal(err)
	}

	for i := range maxCatchUp + 1 {
		fmt.Fprintf(file, `{"stamp":%d,"epoch":1,"seq":%d,"kind":"tag","value":"t"}`+"\n", i+1, i+1)
	}

	file.Close()
	g.start(busy, nil)
	g.start(away, nil)
	g.settle()
	g.expectLocal("/a", false, away)

	if records, _, _ := away.marks.Since(away.marks.Epoch(), 0); len(records) != 0 {
		t.Errorf("%d records applied one by one", len(records))
	}
}

func TestUnsafeMethodInvalidatesOwner(t *testing.T) {
	for _, routing := range []string{"hash", "none"} {
		t.Run(routing, func(t *testing.T) {
			g := ready(t, routing, nil)
			path := g.owned(g.nodes[1], "http")

			for _, n := range g.nodes {
				n.get(path)
			}

			g.expect(path, "v1", true, g.nodes...)
			before := g.fetches.Load()
			g.body.Store("v2")

			if response := g.nodes[0].send("http", http.MethodPost, path); response.Code != http.StatusOK {
				t.Fatalf("POST: %d", response.Code)
			}

			for i, n := range g.nodes {
				if response := n.get(path); response.Body.String() != "v2" {
					t.Errorf("node %d: %q after the write", i, response.Body)
				}
			}

			want := before + 1

			if routing == "none" {
				want = before + 3
			}

			g.expectFetches(want)
			g.expect(path, "v2", true, g.nodes...)
		})
	}
}

func TestUnsafeMethodInvalidatesRemoteFlight(t *testing.T) {
	arrived, release := make(chan struct{}), make(chan struct{})

	var g *grid

	g = ready(t, "hash", func(w http.ResponseWriter, r *http.Request) {
		if body := g.body.Load().(string); r.Method == http.MethodGet && body == "v1" {
			io.WriteString(w, body[:1])
			w.(http.Flusher).Flush()
			arrived <- struct{}{}
			<-release
			io.WriteString(w, body[1:])

			return
		}

		io.WriteString(w, "v2")
	})
	path := g.owned(g.nodes[1], "http")
	slow := make(chan string)

	go func() { slow <- g.nodes[2].get(path).Body.String() }()

	<-arrived
	g.body.Store("v2")
	g.nodes[0].send("http", http.MethodPost, path)

	// Quem chega depois da escrita não entra na busca que começou antes dela.
	g.expect(path, "v2", false, g.nodes[0])
	close(release)

	if body := <-slow; body != "v1" {
		t.Errorf("who was already waiting got %q", body)
	}

	g.expect(path, "v2", true, g.nodes...)
}

func TestRejoinAfterMissedInvalidation(t *testing.T) {
	for _, written := range []bool{true, false} {
		t.Run(fmt.Sprintf("written=%v", written), func(t *testing.T) {
			g := ready(t, "none", nil)
			g.everywhere("/artigo")
			away := g.nodes[2]
			g.stop(away)

			if written {
				g.body.Store("v2")
				g.nodes[0].send("http", http.MethodPost, "/artigo")
			}

			g.start(away, nil)

			if body := away.get("/artigo").Body.String(); body != g.body.Load() {
				t.Errorf("before the sync: %q", body)
			}

			g.settle()

			// A leitura de antes da sincronia já trouxe o corpo novo; o que importa é o resto do cache.
			g.expectLocal("/artigo", !written, away)

			if body := away.get("/artigo").Body.String(); body != g.body.Load() {
				t.Errorf("after the sync: %q", body)
			}

			// Quem já esvaziou não esvazia de novo, nem depois de outro reinício.
			g.stop(away)
			g.start(away, nil)
			g.settle()
			g.expectLocal("/artigo", true, away)
		})
	}
}

// A lembrança do que ficou devendo sobrevive ao reinício de quem atendeu a escrita.
func TestMissedInvalidationSurvivesRestart(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/artigo")
	writer, away := g.nodes[0], g.nodes[2]
	g.stop(away)
	writer.send("http", http.MethodPost, "/artigo")
	g.stop(writer)
	g.start(writer, nil)
	g.start(away, nil)
	g.settle()
	g.expectLocal("/artigo", false, away)
}

// Quem atendeu a escrita caiu antes de o ausente voltar: o ausente sabe da perda pelo nó que ficou de pé.
func TestMissedInvalidationTravelsThroughAnotherNode(t *testing.T) {
	for name, write := range map[string]func(g *grid, path string){
		"noticed": func(g *grid, path string) {
			g.stop(g.nodes[2])
			g.settle()
			g.nodes[0].send("http", http.MethodPost, path)
		},
		"unnoticed": func(g *grid, path string) {
			g.stop(g.nodes[2])
			g.nodes[0].send("http", http.MethodPost, path)
		},
		"witness was also away": func(g *grid, path string) {
			g.stop(g.nodes[1])
			g.stop(g.nodes[2])
			g.nodes[0].send("http", http.MethodPost, path)
			g.start(g.nodes[1], nil)
			g.settle()
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := ready(t, "hash", nil)
			writer, witness, away := g.nodes[0], g.nodes[1], g.nodes[2]
			path := g.owned(away, "http")
			g.expect(path, "v1", false, away)
			g.body.Store("v2")
			write(g, path)
			g.stop(writer)

			// O que o nó de pé sabe também tem de sobreviver ao reinício dele.
			g.stop(witness)
			g.start(witness, nil)
			g.start(away, nil)
			g.settle()
			g.expectLocal(path, false, away)

			for _, n := range []*node{witness, away} {
				if body := n.get(path).Body.String(); body != "v2" {
					t.Errorf("%q after the write", body)
				}
			}

			// Com a perda confirmada, o nó de pé não a cobra de novo.
			g.settle()
			g.expectLocal(path, true, away)
		})
	}
}

// Nó que perdeu o aviso sem perceber que estava fora: a próxima consulta o corrige.
func TestMissedInvalidationWhileRunning(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/artigo")
	writer, deaf := g.nodes[0], g.nodes[2]
	writer.down(writer.find(deaf.name), errPeerDown)
	writer.send("http", http.MethodPost, "/artigo")
	g.expectLocal("/artigo", true, deaf)
	g.talk()
	g.expectLocal("/artigo", false, deaf)
}

// Quem está de pé acerta direto com o nó a que falta avisar; se o recado passasse adiante, esvaziaria o cache duas vezes.
func TestBehindNotAdoptedWhileReachable(t *testing.T) {
	g := ready(t, "none", nil)
	writer, witness, late := g.nodes[0], g.nodes[1], g.nodes[2]
	writer.owe(writer.find(late.name), true)
	witness.sync(t.Context(), witness.find(writer.name))

	if !witness.find(late.name).link.Delivered {
		t.Error("the witness will empty a cache that the writer already empties")
	}
}

func TestDamagedStateEmptiesTheOthers(t *testing.T) {
	g := ready(t, "none", nil)
	g.everywhere("/a")
	damaged := g.nodes[0]
	g.stop(damaged)

	if err := os.Truncate(filepath.Join(damaged.dir, stateName), 0); err != nil {
		t.Fatal(err)
	}

	g.start(damaged, nil)
	g.settle()
	g.expectLocal("/a", false, g.nodes[1:]...)
	g.expectLocal("/a", true, damaged)
}

func TestUnknownNodeRefused(t *testing.T) {
	g := ready(t, "hash", nil)
	stranger := g.nodes[0]
	stranger.self = "10.9.9.9:9181"

	var answer report

	if err := stranger.poll(t.Context(), stranger.peers[0], 0, &answer); err == nil || !strings.Contains(err.Error(), "cluster.peers") {
		t.Errorf("err = %v", err)
	}
}
