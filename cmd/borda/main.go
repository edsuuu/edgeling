// Comando borda: cache HTTP na frente da sua origem.
package main

import (
	"errors"
	"fmt"
	"os"
)

var version = "dev"

const usage = `uso:
  borda run -c borda.toml     sobe o serviço
  borda check -c borda.toml   valida a configuração
  borda purge -c borda.toml --url U | --tag T | --prefix P | --all
                              invalida o cache do serviço que está no ar
  borda cluster init [-dir D]
                              cria a autoridade que assina os nós do cluster
  borda cluster cert [-dir D] --host H
                              emite o certificado do nó H (IP ou nome, sem porta)
  borda version               mostra a versão`

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "borda:", err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}

	switch args[0] {
	case "run":
		return run(args[1:])
	case "check":
		return check(args[1:])
	case "purge":
		return purgeCommand(args[1:])
	case "cluster":
		return clusterCommand(args[1:])
	case "version":
		fmt.Println("borda", version)

		return nil
	}

	return fmt.Errorf("comando desconhecido %q\n%s", args[0], usage)
}
