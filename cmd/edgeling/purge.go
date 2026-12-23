package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
)

// purgeCommand pede o purge ao serviço que está no ar, pelo listener de admin. Quem valida o pedido é a API.
func purgeCommand(args []string) error {
	flags := flag.NewFlagSet("purge", flag.ContinueOnError)
	path := flags.String("c", "edgeling.toml", "arquivo de configuração")
	address := flags.String("url", "", "invalida uma URL, em http e https")
	tag := flags.String("tag", "", "invalida os objetos com a tag")
	prefix := flags.String("prefix", "", "invalida as URLs que começam assim")
	all := flags.Bool("all", false, "invalida tudo")

	if err := flags.Parse(args); err != nil {
		return err
	}

	if flags.NArg() > 0 {
		return fmt.Errorf("argumento solto %q: use --url, --tag, --prefix ou --all", flags.Arg(0))
	}

	request := map[string]any{}

	for field, value := range map[string]string{"url": *address, "tag": *tag, "prefix": *prefix} {
		if value != "" {
			request[field] = value
		}
	}

	if *all {
		request["all"] = true
	}

	cfg, err := config.Load(*path)

	if err != nil {
		return err
	}

	token, err := adminToken(cfg.Server.AdminTokenFile)

	if err != nil {
		return err
	}

	if token == "" {
		return errors.New("configure server.admin_token_file para usar o purge")
	}

	return send(cfg.Server.Admin, token, request)
}

func send(admin, token string, request map[string]any) error {
	host, port, err := net.SplitHostPort(admin)

	if err != nil {
		return fmt.Errorf("server.admin %q: %w", admin, err)
	}

	// Quem escuta em todas as interfaces é alcançado pelo loopback.
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}

	body, err := json.Marshal(request)

	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, "http://"+net.JoinHostPort(host, port)+"/purge", bytes.NewReader(body))

	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+token)

	// Transporte sem Proxy: o token não passa por HTTP_PROXY.
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{}}
	response, err := client.Do(req)

	if err != nil {
		return fmt.Errorf("falar com o serviço: %w", err)
	}

	defer response.Body.Close()

	answer, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))

	if err != nil {
		return fmt.Errorf("ler a resposta do purge: %w", err)
	}

	if response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("o purge respondeu %d: %s", response.StatusCode, strings.TrimSpace(string(answer)))
	}

	fmt.Fprintln(os.Stdout, strings.TrimSpace(string(answer)))

	return nil
}

// adminToken lê o token do arquivo; sem arquivo configurado não há token e o purge fica desligado.
func adminToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	content, err := os.ReadFile(path)

	if err != nil {
		return "", fmt.Errorf("server.admin_token_file: %w", err)
	}

	token := strings.TrimSpace(string(content))

	if token == "" {
		return "", fmt.Errorf("server.admin_token_file: %s está vazio", path)
	}

	return token, nil
}
