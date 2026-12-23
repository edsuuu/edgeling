// Package admin é a API do listener de administração.
package admin

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/edsuuu/borda/internal/metrics"
)

func New(registry *metrics.Registry) http.Handler {
	mux := http.NewServeMux()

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
