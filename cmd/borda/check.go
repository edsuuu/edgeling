package main

import (
	"fmt"

	"github.com/edsuuu/borda/internal/serve"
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

	if err := serve.Check(cfg); err != nil {
		return err
	}

	fmt.Println("configuração válida:", path)

	return nil
}
