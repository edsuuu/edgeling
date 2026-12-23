package cluster

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
)

// Cabeçalhos do salto entre nós. O guard apaga os que vierem de um cliente; aqui eles só chegam por mTLS.
const (
	headerClientIP = "Edgeling-Client-Ip"
	headerProto    = "Edgeling-Proto"
)

var (
	errPeerDown     = errors.New("o nó caiu antes de responder")
	errUnknownThere = errors.New("o nó não conhece o site; as configurações diferem")
)

// Forward leva a requisição ao nó dono e entrega a resposta dele. O erro só sai antes do primeiro byte, e quem chama
// ainda pode atender.
func (c *Cluster) Forward(w http.ResponseWriter, r *http.Request, name string) error {
	p := c.find(name)

	if p == nil {
		return errPeerDown
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Uma queda de energia não fecha a conexão: sem isto, quem espera os cabeçalhos ficaria preso até o TCP desistir.
	detach := context.AfterFunc(c.outage(p), cancel)
	defer detach()

	var failure error

	proxy := httputil.ReverseProxy{
		FlushInterval: -1,
		ErrorLog:      slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
		Transport:     c.transport,
		Rewrite: func(proxied *httputil.ProxyRequest) {
			// A URL original: o ReverseProxy limpa a query, e a chave mudaria no salto.
			target := *proxied.In.URL
			target.Scheme, target.Host = "https", p.name
			proxied.Out.URL = &target
			proxied.Out.Host = proxied.In.Host

			client, _, _ := net.SplitHostPort(r.RemoteAddr)
			proto := "http"

			if r.TLS != nil {
				proto = "https"
			}

			proxied.Out.Header.Set(headerClientIP, client)
			proxied.Out.Header.Set(headerProto, proto)
		},
		ModifyResponse: func(resp *http.Response) error {
			if !detach() {
				return errPeerDown
			}

			// Durante uma recarga, um nó já conhece o site novo e o outro ainda não.
			if resp.StatusCode == http.StatusMisdirectedRequest {
				return errUnknownThere
			}

			return nil
		},
		ErrorHandler: func(_ http.ResponseWriter, _ *http.Request, err error) { failure = err },
	}

	// Sem isto o Go adivinharia um Content-Type que a origem não mandou.
	w.Header()["Content-Type"] = nil
	proxy.ServeHTTP(w, r.WithContext(ctx))

	if failure == nil {
		c.forwards.Inc(p.name, "ok")

		return nil
	}

	if r.Context().Err() != nil {
		return failure
	}

	c.forwards.Inc(p.name, "error")

	var network *net.OpError

	// Só quem não aceita conexão está fora. Uma resposta cortada pode ser culpa da origem dele.
	if errors.As(failure, &network) && network.Op == "dial" {
		c.down(p, failure)
	}

	return failure
}

// receive atende o que outro nó encaminhou, com o IP e o esquema do cliente no lugar dos do salto.
func (c *Cluster) receive(w http.ResponseWriter, r *http.Request) {
	address, err := netip.ParseAddr(r.Header.Get(headerClientIP))
	proto := r.Header.Get(headerProto)

	if err != nil || proto != "http" && proto != "https" {
		http.Error(w, "salto inválido", http.StatusBadRequest)

		return
	}

	r.RemoteAddr = netip.AddrPortFrom(address, 0).String()

	if proto == "http" {
		r.TLS = nil
	}

	c.engine.ServeLocal(w, r)
}
