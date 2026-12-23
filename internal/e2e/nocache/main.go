// Command nocache é um proxy sem cache: o controle negativo de scripts/cache-tests.sh, que tem de reprová-lo.
package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("uso: nocache <endereço> <origem>")
	}

	target, err := url.Parse(os.Args[2])

	if err != nil {
		log.Fatal(err)
	}

	log.Fatal(http.ListenAndServe(os.Args[1], httputil.NewSingleHostReverseProxy(target)))
}
