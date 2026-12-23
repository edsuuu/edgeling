// Comando load mede o critério 15: é a origem de um objeto de 10 KB e o gerador de carga que o pede pelo edgeling.
// Sai com erro abaixo de -rps ou acima de -p99, ou se alguma resposta não for um acerto inteiro.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const size = 10 << 10

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "FALHOU:", err)
		os.Exit(1)
	}
}

func run() error {
	origin := flag.String("origin", "127.0.0.1:4150", "onde esta origem escuta")
	target := flag.String("target", "http://127.0.0.1:4151/objeto", "URL pedida ao edgeling")
	host := flag.String("host", "bench.test", "Host da requisição")
	clients := flag.Int("clients", 50, "conexões simultâneas")
	duration := flag.Duration("duration", 10*time.Second, "tempo de carga")
	minimum := flag.Float64("rps", 5000, "requisições por segundo mínimas")
	limit := flag.Duration("p99", 50*time.Millisecond, "p99 máximo")
	flag.Parse()

	var fetches atomic.Int64

	body := bytes.Repeat([]byte("x"), size)
	listener, err := net.Listen("tcp", *origin)

	if err != nil {
		return err
	}

	defer listener.Close()

	go http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(body)
	}))

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: *clients, DisableCompression: true}}
	ask := func() (cacheStatus string, err error) {
		req, err := http.NewRequest(http.MethodGet, *target, nil)

		if err != nil {
			return "", err
		}

		req.Host = *host
		resp, err := client.Do(req)

		if err != nil {
			return "", err
		}

		defer resp.Body.Close()

		read, err := io.Copy(io.Discard, resp.Body)

		if err == nil && (resp.StatusCode != http.StatusOK || read != size) {
			err = fmt.Errorf("status %d com %d bytes", resp.StatusCode, read)
		}

		return resp.Header.Get("Cache-Status"), err
	}

	if _, err := ask(); err != nil {
		return fmt.Errorf("primeira requisição: %w", err)
	}

	var group sync.WaitGroup
	var failures atomic.Int64

	latencies := make([][]time.Duration, *clients)
	started := time.Now()

	for i := range *clients {
		group.Go(func() {
			for time.Since(started) < *duration {
				sent := time.Now()
				cacheStatus, err := ask()

				if err != nil || !strings.HasPrefix(cacheStatus, "edgeling; hit") {
					failures.Add(1)

					continue
				}

				latencies[i] = append(latencies[i], time.Since(sent))
			}
		})
	}

	group.Wait()

	elapsed := time.Since(started)
	all := slices.Concat(latencies...)
	slices.Sort(all)

	if len(all) == 0 {
		return errors.New("nenhum acerto")
	}

	rate := float64(len(all)) / elapsed.Seconds()
	p99 := all[len(all)*99/100]

	fmt.Printf("objeto=%d bytes conexões=%d tempo=%s\n", size, *clients, elapsed.Round(time.Millisecond))
	fmt.Printf("acertos=%d falhas=%d buscas na origem=%d\n", len(all), failures.Load(), fetches.Load())
	fmt.Printf("req/s=%.0f p50=%s p99=%s máximo=%s\n", rate, all[len(all)/2], p99, all[len(all)-1])

	switch {
	case failures.Load() > 0:
		return fmt.Errorf("%d respostas não foram um acerto inteiro", failures.Load())
	case fetches.Load() != 1:
		return fmt.Errorf("a origem recebeu %d requisições, queria 1", fetches.Load())
	case rate < *minimum:
		return fmt.Errorf("req/s=%.0f, abaixo de %.0f", rate, *minimum)
	case p99 >= *limit:
		return fmt.Errorf("p99=%s, acima de %s", p99, *limit)
	}

	fmt.Println("bench: OK")

	return nil
}
