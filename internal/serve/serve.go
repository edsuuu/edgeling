// Package serve abre os listeners, termina o TLS, recarrega no SIGHUP e desliga com calma.
package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
)

// ReloadFunc relê a configuração sem aplicá-la. Run só chama apply depois de validar TLS e certificados,
// então a troca acontece inteira ou não acontece.
type ReloadFunc func() (cfg *config.Config, apply func(), err error)

type running struct {
	secure    *secure
	plain     http.Handler
	servers   []*http.Server
	addresses map[string]string
	failed    chan error
}

// Run atende até o contexto encerrar e recarrega a cada sinal em hangup. Quem chama registra o SIGHUP antes
// de qualquer preparo demorado, para o sinal que chega na subida virar recarga em vez de matar o processo.
// peers é o servidor do cluster, pronto menos a porta; nil com um nó só.
func Run(ctx context.Context, hangup <-chan os.Signal, cfg *config.Config, public, admin http.Handler, peers *http.Server, reload ReloadFunc) error {
	server, err := start(cfg, public, admin, peers)

	if err != nil {
		return err
	}

	return server.wait(ctx, hangup, reload)
}

func start(cfg *config.Config, public, admin http.Handler, peers *http.Server) (*running, error) {
	secure, err := newSecure(cfg)

	if err != nil {
		return nil, err
	}

	server := &running{
		secure:    secure,
		plain:     public,
		addresses: map[string]string{},
		failed:    make(chan error, 4),
	}

	if peers != nil {
		if _, err := server.open("cluster", peers.Addr, peers); err != nil {
			return nil, err
		}
	}

	if cfg.TLS.Mode != "off" {
		address, err := server.listen("https", cfg.Server.HTTPS, public, secure)

		if err != nil {
			server.close()

			return nil, err
		}

		_, port, _ := net.SplitHostPort(address)
		server.plain = secure.redirect(port, public)
	}

	for _, item := range []struct {
		name, address string
		handler       http.Handler
	}{
		{"http", cfg.Server.HTTP, server.plain},
		{"admin", cfg.Server.Admin, admin},
	} {
		if _, err := server.listen(item.name, item.address, item.handler, nil); err != nil {
			server.close()

			return nil, err
		}
	}

	return server, nil
}

// listen abre a porta e atende em segundo plano; com secure, em TLS e HTTP/2.
func (r *running) listen(name, address string, handler http.Handler, secure *secure) (string, error) {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	if secure != nil {
		server.TLSConfig = secure.tlsConfig()
	}

	return r.open(name, address, server)
}

// open atende em TLS quando server tem TLSConfig.
func (r *running) open(name, address string, server *http.Server) (string, error) {
	listener, err := net.Listen("tcp", address)

	if err != nil {
		return "", fmt.Errorf("listener %s: %w", name, err)
	}

	server.Handler = closeAfterChunked(server.Handler)
	r.servers = append(r.servers, server)
	r.addresses[name] = listener.Addr().String()
	slog.Info("ouvindo", "listener", name, "address", r.addresses[name])

	go func() {
		if server.TLSConfig != nil {
			r.failed <- server.ServeTLS(listener, "", "")

			return
		}

		r.failed <- server.Serve(listener)
	}()

	return r.addresses[name], nil
}

// closeAfterChunked fecha a conexão depois de responder a um pedido chunked de HTTP/1. Com Content-Length junto isso é
// obrigatório (RFC 9112, §6.1), porque o resto da conexão pode ser um pedido plantado. O net/http aceita os dois e apaga
// o Content-Length sem avisar, então vale para todo chunked.
func closeAfterChunked(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TransferEncoding) > 0 {
			w.Header().Set("Connection", "close")
			w = closing{w}
		}

		next.ServeHTTP(w, r)
	})
}

// closing repõe o Connection: close na resposta final, porque quem repassa um 1xx limpa os cabeçalhos em seguida.
type closing struct {
	http.ResponseWriter
}

func (c closing) WriteHeader(status int) {
	if status >= http.StatusOK {
		c.Header().Set("Connection", "close")
	}

	c.ResponseWriter.WriteHeader(status)
}

func (c closing) Unwrap() http.ResponseWriter {
	return c.ResponseWriter
}

func (r *running) wait(ctx context.Context, hangup <-chan os.Signal, reload ReloadFunc) error {
	defer r.close()

	for {
		select {
		case err := <-r.failed:
			return err
		case <-hangup:
			r.reload(reload)
		case <-ctx.Done():
			return r.shutdown()
		}
	}
}

// reload mantém o que está no ar se qualquer parte da configuração nova for inválida.
func (r *running) reload(reload ReloadFunc) {
	cfg, apply, err := reload()
	var hosts map[string]host

	if err == nil {
		hosts, err = loadHosts(cfg)
	}

	if err != nil {
		slog.Error("configuração não recarregada; a anterior continua valendo", "error", err)

		return
	}

	r.secure.hosts.Store(&hosts)
	apply()
	slog.Info("configuração recarregada")
}

// shutdown fecha as portas de uma vez e espera até 30 s as respostas em curso.
func (r *running) shutdown() error {
	deadline, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var group sync.WaitGroup

	failures := make([]error, len(r.servers))

	for i, server := range r.servers {
		group.Go(func() { failures[i] = server.Shutdown(deadline) })
	}

	group.Wait()

	return errors.Join(failures...)
}

func (r *running) close() {
	for _, server := range r.servers {
		server.Close()
	}
}
