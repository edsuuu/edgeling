// Package admin é a API do listener de administração.
package admin

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/purge"
)

// Broadcast leva o purge aos outros nós: quem confirmou e quem ficou devendo.
type Broadcast func(purge.Record) (applied, pending []string)

// New monta as rotas. node é o nome deste nó; broadcast é nil quando ele está sozinho. token vazio deixa o purge
// recusando todos.
func New(registry *metrics.Registry, g *guard.Guard, marks *purge.Marks, token, node string, broadcast Broadcast) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("POST /purge", &purger{
		guard:     g,
		marks:     marks,
		token:     token,
		node:      node,
		broadcast: broadcast,
		purges:    registry.Counter("edgeling_purges_total", "Purges pedidos a este nó, por tipo.", "kind"),
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

		if _, err := registry.WriteTo(w); err != nil {
			slog.Warn("métricas não entregues", "error", err)
		}
	})

	return mux
}
