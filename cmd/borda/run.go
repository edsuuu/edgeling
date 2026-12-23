package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/edsuuu/borda/internal/admin"
	"github.com/edsuuu/borda/internal/config"
	"github.com/edsuuu/borda/internal/engine"
	"github.com/edsuuu/borda/internal/guard"
	"github.com/edsuuu/borda/internal/metrics"
	"github.com/edsuuu/borda/internal/origin"
	"github.com/edsuuu/borda/internal/serve"
	"github.com/edsuuu/borda/internal/store"
)

func run(args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	path := flags.String("c", "borda.toml", "arquivo de configuração")

	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*path)

	if err != nil {
		return err
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	objects, err := store.Open(cfg.Cache.Dir, int64(cfg.Cache.MaxSize))

	if err != nil {
		return err
	}

	transports := map[string]http.RoundTripper{}

	for _, site := range cfg.Sites {
		transport, err := origin.NewTransport(site)

		if err != nil {
			return err
		}

		transports[site.Hosts[0]] = transport
	}

	registry := metrics.New()
	handler := engine.New(objects, guard.New(cfg.Sites), registry, func(site *config.Site, req *http.Request) (*http.Response, error) {
		return transports[site.Hosts[0]].RoundTrip(req)
	})
	handler.MaxObjectSize = int64(cfg.Cache.MaxObjectSize)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve.Run(ctx, cfg, handler, admin.New(registry), nil, nil)
}
