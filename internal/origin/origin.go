// Package origin fala com o servidor de origem.
package origin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
)

// ErrBlockedAddress é o erro de uma conexão recusada por apontar para a rede interna.
var ErrBlockedAddress = errors.New("origin address blocked")

// idleTimeout fecha a conexão parada antes da origem: Node, Apache e uvicorn fecham aos 5 s, e a escrita que saísse
// nesse instante viraria 502, porque repeti-la sozinho poderia executá-la duas vezes.
// ponytail: site com pouco tráfego reconecta mais vezes, e origem que feche antes de 4 s ainda pode dar 502. Se isso
// pesar, o tempo vira opção do site.
const idleTimeout = 4 * time.Second

func NewTransport(site config.Site) (http.RoundTripper, error) {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   dialControl(allowsPrivate(site)),
	}

	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		DisableCompression:    true,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       idleTimeout,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}

	if site.OriginCAFile == "" {
		return transport, nil
	}

	pem, err := os.ReadFile(site.OriginCAFile)

	if err != nil {
		return nil, fmt.Errorf("ler origin_ca_file: %w", err)
	}

	pool := x509.NewCertPool()

	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("origin_ca_file %s não tem certificado PEM", site.OriginCAFile)
	}

	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}

	return transport, nil
}

// NewRequest monta a requisição do zero: só a classe base e os nomes em extra vêm do cliente.
func NewRequest(ctx context.Context, in *http.Request, site *config.Site, extra []string) (*http.Request, error) {
	base, err := url.Parse(site.Origin)

	if err != nil {
		return nil, fmt.Errorf("origem %q: %w", site.Origin, err)
	}

	out, err := http.NewRequestWithContext(ctx, in.Method, site.Origin, nil)

	if err != nil {
		return nil, fmt.Errorf("montar requisição para a origem: %w", err)
	}

	target := *in.URL
	target.Scheme = base.Scheme
	target.Host = base.Host
	out.URL = &target

	host := config.NormalizeHost(in.Host)
	out.Host = host

	if site.OriginHost != "" {
		out.Host = site.OriginHost
	}

	names := extra

	for name := range in.Header {
		if config.ClassOfHeader(name) == config.HeaderBase {
			names = append(names[:len(names):len(names)], name)
		}
	}

	for _, name := range names {
		name = http.CanonicalHeaderKey(name)
		values := in.Header.Values(name)

		if len(values) == 0 || config.ClassOfHeader(name) == config.HeaderNeverForwarded || config.ListedInConnection(in.Header, name) {
			continue
		}

		out.Header[name] = append([]string(nil), values...)
	}

	out.Header.Set("Accept-Encoding", NormalizeAcceptEncoding(strings.Join(in.Header.Values("Accept-Encoding"), ",")))

	// Vazio impede o Go de se apresentar no lugar de um cliente sem User-Agent.
	if out.Header.Get("User-Agent") == "" {
		out.Header.Set("User-Agent", "")
	}

	proto := "http"

	if in.TLS != nil {
		proto = "https"
	}

	if client, _, err := net.SplitHostPort(in.RemoteAddr); err == nil {
		out.Header.Set("X-Forwarded-For", client)
	}

	out.Header.Set("X-Forwarded-Proto", proto)
	out.Header.Set("X-Forwarded-Host", host)
	out.Header.Set("Via", "1.1 edgeling")

	if in.ContentLength != 0 {
		out.Body = in.Body
		out.ContentLength = in.ContentLength
	}

	return out, nil
}

// NormalizeAcceptEncoding reduz o pedido do cliente a um de quatro valores; q=0 é recusa.
func NormalizeAcceptEncoding(value string) string {
	accepted := map[string]bool{}

	for _, item := range strings.Split(value, ",") {
		coding, parameters, _ := strings.Cut(item, ";")
		quality := 1.0

		if key, number, found := strings.Cut(parameters, "="); found && strings.EqualFold(strings.TrimSpace(key), "q") {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)

			if err != nil {
				parsed = 0
			}

			quality = parsed
		}

		accepted[strings.ToLower(strings.TrimSpace(coding))] = quality > 0
	}

	switch {
	case accepted["br"] && accepted["gzip"]:
		return "br, gzip"
	case accepted["br"]:
		return "br"
	case accepted["gzip"]:
		return "gzip"
	}

	return "identity"
}
