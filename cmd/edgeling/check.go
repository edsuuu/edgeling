package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/edsuuu/edgeling/internal/cluster"
	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/origin"
	"github.com/edsuuu/edgeling/internal/serve"
)

// check faz a mesma validação da subida, sem abrir porta nem criar o cache.
func check(args []string) error {
	path, cfg, err := load("check", args)

	if err != nil {
		return err
	}

	if _, err := newTransports(cfg.Sites); err != nil {
		return err
	}

	if _, err := adminToken(cfg.Server.AdminTokenFile); err != nil {
		return err
	}

	if err := serve.Check(cfg); err != nil {
		return err
	}

	if err := cluster.Check(cfg.Cluster); err != nil {
		return err
	}

	for _, warning := range originWarnings(cfg.Sites) {
		fmt.Println("aviso:", warning)
	}

	fmt.Println("configuração válida:", path)

	return nil
}

// originWarnings resolve cada origem uma vez, para o operador saber antes do primeiro 502.
func originWarnings(sites []config.Site) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	lookup := func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}

	var warnings []string

	for _, site := range sites {
		if warning := origin.ResolveWarning(ctx, site, lookup); warning != "" {
			warnings = append(warnings, warning)
		}
	}

	return warnings
}
