// Comando edgeling: cache HTTP na frente da sua origem.
package main

import (
	"errors"
	"fmt"
	"os"
)

var version = "dev"

const usage = `uso:
  edgeling run -c edgeling.toml     sobe o serviço
  edgeling check -c edgeling.toml   valida a configuração
  edgeling purge -c edgeling.toml --url U | --tag T | --prefix P | --all
                                    invalida o cache do serviço que está no ar
  edgeling cluster init [-dir D]
                                    cria a autoridade que assina os nós do cluster
  edgeling cluster cert [-dir D] --host H
                                    emite o certificado do nó H (IP ou nome, sem porta)
  edgeling version                  mostra a versão`

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "edgeling:", err)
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
		fmt.Println("edgeling", version)

		return nil
	}

	return fmt.Errorf("comando desconhecido %q\n%s", args[0], usage)
}
