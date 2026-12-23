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
	"reflect"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/edsuuu/edgeling/internal/admin"
	"github.com/edsuuu/edgeling/internal/cluster"
	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/engine"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/origin"
	"github.com/edsuuu/edgeling/internal/purge"
	"github.com/edsuuu/edgeling/internal/serve"
	"github.com/edsuuu/edgeling/internal/store"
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

	live, err := wire(path, cfg)

	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if live.cluster == nil {
		return serve.Run(ctx, hangup, cfg, live.public, live.admin, nil, live.reload)
	}

	var polling sync.WaitGroup

	polling.Go(func() { live.cluster.Run(ctx) })
	defer polling.Wait()
	defer stop()

	return serve.Run(ctx, hangup, cfg, live.public, live.admin, live.cluster.Server(), live.reload)
}

// load lê o -c do subcomando e o arquivo que ele aponta.
func load(command string, args []string) (string, *config.Config, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	path := flags.String("c", "edgeling.toml", "arquivo de configuração")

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

// service são as peças ligadas. reload troca sites e origens sem tocar em porta, cache, cluster ou modo de TLS.
type service struct {
	public  http.Handler
	admin   http.Handler
	cluster *cluster.Cluster // nil com um nó só
	reload  serve.ReloadFunc
}

func wire(path string, cfg *config.Config) (*service, error) {
	objects, err := store.Open(cfg.Cache.Dir, int64(cfg.Cache.MaxSize))

	if err != nil {
		return nil, err
	}

	marks, err := purge.Open(cfg.Cache.Dir)

	if err != nil {
		return nil, err
	}

	token, err := adminToken(cfg.Server.AdminTokenFile)

	if err != nil {
		return nil, err
	}

	transports, err := newTransports(cfg.Sites)

	if err != nil {
		return nil, err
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

	reload := func() (*config.Config, func(), error) {
		next, err := config.Load(path)

		if err != nil {
			return nil, nil, err
		}

		if next.Server != cfg.Server || next.Cache != cfg.Cache || next.TLS != cfg.TLS || !reflect.DeepEqual(next.Cluster, cfg.Cluster) {
			return nil, nil, errors.New("[server], [cache], [tls] e [cluster] não mudam na recarga; reinicie o serviço")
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

	if len(cfg.Cluster.Peers) == 0 {
		return &service{public: handler, admin: admin.New(registry, admission, marks, token, "local", nil), reload: reload}, nil
	}

	nodes, err := cluster.New(cfg.Cluster, cfg.Cache.Dir, marks, handler, registry)

	if err != nil {
		return nil, err
	}

	administration := admin.New(registry, admission, marks, token, cfg.Cluster.Self, nodes.Broadcast)

	return &service{public: handler, admin: administration, cluster: nodes, reload: reload}, nil
}

func warnOrigins(sites []config.Site) {
	for _, warning := range originWarnings(sites) {
		slog.Warn(warning)
	}
}
