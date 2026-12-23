package serve

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/edsuuu/borda/internal/config"
)

// acmeClient é o Let's Encrypt quando nil; os testes apontam para outro diretório.
var acmeClient *acme.Client

type host struct {
	certificate *tls.Certificate // nil com ACME
	redirect    bool
}

// secure guarda o que a recarga troca: os nomes atendidos, os certificados e quem redireciona.
type secure struct {
	hosts atomic.Pointer[map[string]host]
	acme  *autocert.Manager
}

// Check valida o que a subida e a recarga exigem, lendo os certificados.
func Check(cfg *config.Config) error {
	_, err := loadHosts(cfg)

	return err
}

func loadHosts(cfg *config.Config) (map[string]host, error) {
	if cfg.TLS.Mode == "acme" && len(cfg.Cluster.Peers) > 0 {
		return nil, errors.New("tls.mode acme só funciona em nó único; com [cluster], use files")
	}

	if len(cfg.Cluster.Peers) > 0 {
		return nil, errors.New("[cluster] ainda não funciona nesta versão; remova a seção")
	}

	hosts := map[string]host{}

	for _, site := range cfg.Sites {
		certificate, err := siteCertificate(cfg.TLS.Mode, site)

		if err != nil {
			return nil, fmt.Errorf("site %s: %w", site.Hosts[0], err)
		}

		for _, name := range site.Hosts {
			hosts[name] = host{certificate: certificate, redirect: site.RedirectHTTP}
		}
	}

	return hosts, nil
}

func siteCertificate(mode string, site config.Site) (*tls.Certificate, error) {
	switch mode {
	case "off":
		if site.RedirectHTTP {
			return nil, errors.New(`redirect_http precisa de tls.mode "files" ou "acme"`)
		}
	case "acme":
		if site.CertFile != "" || site.KeyFile != "" {
			return nil, errors.New(`cert_file e key_file só valem com tls.mode "files"`)
		}

		for _, name := range site.Hosts {
			if !strings.Contains(name, ".") || net.ParseIP(name) != nil {
				return nil, fmt.Errorf("o ACME não emite certificado para %q; use um domínio público", name)
			}
		}
	case "files":
		if site.CertFile == "" || site.KeyFile == "" {
			return nil, errors.New(`tls.mode "files" exige cert_file e key_file`)
		}

		certificate, err := tls.LoadX509KeyPair(site.CertFile, site.KeyFile)

		if err != nil {
			return nil, fmt.Errorf("ler cert_file e key_file: %w", err)
		}

		for _, name := range site.Hosts {
			if err := certificate.Leaf.VerifyHostname(name); err != nil {
				return nil, fmt.Errorf("cert_file não vale para %s: %w", name, err)
			}
		}

		return &certificate, nil
	}

	return nil, nil
}

func newSecure(cfg *config.Config) (*secure, error) {
	hosts, err := loadHosts(cfg)

	if err != nil {
		return nil, err
	}

	s := &secure{}
	s.hosts.Store(&hosts)

	if cfg.TLS.Mode == "acme" {
		s.acme = &autocert.Manager{
			Prompt: autocert.AcceptTOS,
			// ponytail: certificados e conta ACME moram dentro do cache; apagar o cache os pede de novo.
			Cache:      autocert.DirCache(filepath.Join(cfg.Cache.Dir, "acme")),
			Email:      cfg.TLS.ACMEEmail,
			Client:     acmeClient,
			HostPolicy: s.allow,
		}
	}

	return s, nil
}

func (s *secure) lookup(name string) (host, bool) {
	found, ok := (*s.hosts.Load())[config.NormalizeHost(name)]

	return found, ok
}

// allow é o HostPolicy do autocert: só emite para o que está na configuração em vigor.
func (s *secure) allow(_ context.Context, name string) error {
	if _, ok := s.lookup(name); !ok {
		return fmt.Errorf("%q fora da configuração", name)
	}

	return nil
}

func (s *secure) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"h2", "http/1.1", acme.ALPNProto},
		GetCertificate: s.certificate,
	}
}

func (s *secure) certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	found, ok := s.lookup(hello.ServerName)

	if !ok {
		return nil, fmt.Errorf("SNI %q fora da configuração", hello.ServerName)
	}

	if s.acme != nil {
		return s.acme.GetCertificate(hello)
	}

	return found.certificate, nil
}

// redirect manda para o HTTPS os sites com redirect_http; o resto segue para next.
func (s *secure) redirect(httpsPort string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		found, ok := s.lookup(r.Host)

		// Sem "/" no começo (CONNECT, forma absoluta) quem recusa é a admissão.
		if !ok || !found.redirect || !strings.HasPrefix(r.RequestURI, "/") {
			next.ServeHTTP(w, r)

			return
		}

		// O nome já passou pelo lookup, então o destino é sempre um host configurado.
		http.Redirect(w, r, httpsURL(config.NormalizeHost(r.Host), httpsPort, r.RequestURI), http.StatusPermanentRedirect)
	})
}

func httpsURL(name, port, target string) string {
	authority := net.JoinHostPort(name, port)

	if port == "443" {
		authority = strings.TrimSuffix(authority, ":443")
	}

	return "https://" + authority + target
}
