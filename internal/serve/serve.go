// Package serve abre os listeners e desliga com calma.
package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/edsuuu/borda/internal/config"
)

// Run atende até o contexto encerrar. TLS e recarga são da T6, o listener do cluster é da T7.
func Run(ctx context.Context, cfg *config.Config, public, admin, _ http.Handler, _ func() (*config.Config, error)) error {
	if cfg.TLS.Mode != "off" {
		return fmt.Errorf(`tls.mode %q ainda não funciona nesta versão; use "off"`, cfg.TLS.Mode)
	}

	if len(cfg.Cluster.Peers) > 0 {
		return errors.New("[cluster] ainda não funciona nesta versão; remova a seção")
	}

	listeners := []struct {
		name    string
		address string
		handler http.Handler
	}{
		{"público", cfg.Server.HTTP, public},
		{"admin", cfg.Server.Admin, admin},
	}

	var servers []*http.Server
	failed := make(chan error, len(listeners))

	defer func() {
		for _, server := range servers {
			server.Close()
		}
	}()

	for _, item := range listeners {
		listener, err := net.Listen("tcp", item.address)

		if err != nil {
			return fmt.Errorf("listener %s: %w", item.name, err)
		}

		server := &http.Server{
			Handler:           item.handler,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    16 << 10,
		}
		servers = append(servers, server)
		slog.Info("ouvindo", "listener", item.name, "address", listener.Addr().String())

		go func() { failed <- server.Serve(listener) }()
	}

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	deadline, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var shutdownErrors []error

	for _, server := range servers {
		shutdownErrors = append(shutdownErrors, server.Shutdown(deadline))
	}

	return errors.Join(shutdownErrors...)
}
