package main

import (
	"errors"
	"flag"
	"fmt"

	"github.com/edsuuu/edgeling/internal/cluster"
)

// clusterCommand cria os certificados que os nós usam para falar entre si.
func clusterCommand(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}

	flags := flag.NewFlagSet("cluster "+args[0], flag.ContinueOnError)
	dir := flags.String("dir", ".", "pasta da autoridade e dos certificados")

	switch args[0] {
	case "init":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}

		certFile, keyFile, err := cluster.InitCA(*dir)

		if err != nil {
			return err
		}

		fmt.Printf("%s: copie para todos os nós (cluster.ca_file)\n", certFile)
		fmt.Printf("%s: guarde fora dos servidores; quem a tem cria nós\n", keyFile)

		return nil
	case "cert":
		host := flags.String("host", "", "IP ou nome do nó, como em cluster.self, sem a porta")

		if err := flags.Parse(args[1:]); err != nil {
			return err
		}

		certFile, keyFile, err := cluster.IssueCert(*dir, *host)

		if err != nil {
			return err
		}

		fmt.Printf("%s e %s: copie só para %s (cluster.cert_file e key_file)\n", certFile, keyFile, *host)

		return nil
	}

	return fmt.Errorf("comando desconhecido %q\n%s", "cluster "+args[0], usage)
}
