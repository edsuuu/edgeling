package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/edsuuu/borda/internal/admin"
	"github.com/edsuuu/borda/internal/config"
	"github.com/edsuuu/borda/internal/engine"
	"github.com/edsuuu/borda/internal/guard"
	"github.com/edsuuu/borda/internal/metrics"
	"github.com/edsuuu/borda/internal/origin"
	"github.com/edsuuu/borda/internal/purge"
	"github.com/edsuuu/borda/internal/serve"
	"github.com/edsuuu/borda/internal/store"
)

func run(args []string) error {
	// Antes de tudo: ler um cache grande leva segundos, e um SIGHUP sem tratamento mataria o processo.
	// O canal guarda o sinal até serve.Run recarregar.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	defer signal.Stop(hangup)

	path, cfg, err := load("run", args)

	if err != nil {
		return err
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	public, administration, reload, err := wire(path, cfg)

	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve.Run(ctx, hangup, cfg, public, administration, nil, reload)
}

// load lê o -c do subcomando e o arquivo que ele aponta.
func load(command string, args []string) (string, *config.Config, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	path := flags.String("c", "borda.toml", "arquivo de configuração")

	if err := flags.Parse(args); err != nil {
		return "", nil, err
	}

	cfg, err := config.Load(*path)

	return *path, cfg, err
}

// newTransports monta um transporte por site, achado por qualquer nome dele.
func newTransports(sites []config.Site) (map[string]http.RoundTripper, error) {
	transports := map[string]http.RoundTripper{}

	for _, site := range sites {
		transport, err := origin.NewTransport(site)

		if err != nil {
			return nil, fmt.Errorf("site %s: %w", site.Hosts[0], err)
		}

		for _, host := range site.Hosts {
			transports[host] = transport
		}
	}

	return transports, nil
}

// wire liga as peças e devolve a recarga, que troca sites e origens sem tocar em porta, cache ou modo de TLS.
func wire(path string, cfg *config.Config) (public, administration http.Handler, reload serve.ReloadFunc, err error) {
	objects, err := store.Open(cfg.Cache.Dir, int64(cfg.Cache.MaxSize))

	if err != nil {
		return nil, nil, nil, err
	}

	marks, err := purge.Open(cfg.Cache.Dir)

	if err != nil {
		return nil, nil, nil, err
	}

	token, err := adminToken(cfg.Server.AdminTokenFile)

	if err != nil {
		return nil, nil, nil, err
	}

	transports, err := newTransports(cfg.Sites)

	if err != nil {
		return nil, nil, nil, err
	}

	warnOrigins(cfg.Sites)

	var live atomic.Pointer[map[string]http.RoundTripper]
	live.Store(&transports)

	admission := guard.New(cfg.Sites)
	registry := metrics.New()
	handler := engine.New(objects, admission, marks, registry, func(site *config.Site, req *http.Request) (*http.Response, error) {
		transport, found := (*live.Load())[site.Hosts[0]]

		if !found {
			return nil, errors.New("site removido na recarga")
		}

		return transport.RoundTrip(req)
	})
	handler.MaxObjectSize = int64(cfg.Cache.MaxObjectSize)

	reload = func() (*config.Config, func(), error) {
		next, err := config.Load(path)

		if err != nil {
			return nil, nil, err
		}

		if next.Server != cfg.Server || next.Cache != cfg.Cache || next.TLS != cfg.TLS {
			return nil, nil, errors.New("[server], [cache] e [tls] não mudam na recarga; reinicie o serviço")
		}

		transports, err := newTransports(next.Sites)

		if err != nil {
			return nil, nil, err
		}

		warnOrigins(next.Sites)

		return next, func() {
			previous := live.Swap(&transports)
			admission.Swap(next.Sites)

			for _, transport := range *previous {
				if idle, ok := transport.(interface{ CloseIdleConnections() }); ok {
					idle.CloseIdleConnections()
				}
			}
		}, nil
	}

	return handler, admin.New(registry, admission, marks, token), reload, nil
}

func warnOrigins(sites []config.Site) {
	for _, warning := range originWarnings(sites) {
		slog.Warn(warning)
	}
}
