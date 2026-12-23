//go:build acme

// Emite um certificado de verdade contra um Pebble no próprio processo. Usa 127.0.0.1:4150 (API do Pebble),
// 4151 (DNS que responde 127.0.0.1) e 4152 (o edgeling), por isso fica atrás da tag.
package serve

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"testing"

	"github.com/letsencrypt/pebble/v2/ca"
	"github.com/letsencrypt/pebble/v2/db"
	"github.com/letsencrypt/pebble/v2/va"
	"github.com/letsencrypt/pebble/v2/wfe"
	"github.com/miekg/dns"
	"golang.org/x/crypto/acme"

	"github.com/edsuuu/edgeling/internal/config"
)

const (
	pebbleAddress   = "127.0.0.1:4150"
	dnsAddress      = "127.0.0.1:4151"
	edgelingAddress = "127.0.0.1:4152"
)

func listen(t *testing.T, address string) net.Listener {
	t.Helper()

	listener, err := net.Listen("tcp", address)

	if err != nil {
		t.Fatalf("porta %s ocupada; encerre quem a usa antes deste teste: %v", address, err)
	}

	t.Cleanup(func() { listener.Close() })

	return listener
}

// startDNS responde 127.0.0.1 a qualquer consulta A, para o Pebble achar edgeling.test. O validador dele pergunta por TCP.
func startDNS(t *testing.T) {
	t.Helper()

	listener := listen(t, dnsAddress)
	server := &dns.Server{Listener: listener, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, query *dns.Msg) {
		answer := new(dns.Msg).SetReply(query)

		if query.Question[0].Qtype == dns.TypeA {
			header := dns.RR_Header{Name: query.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET}
			answer.Answer = []dns.RR{&dns.A{Hdr: header, A: net.IPv4(127, 0, 0, 1)}}
		}

		w.WriteMsg(answer)
	})}

	go server.ActivateAndServe()
	t.Cleanup(func() { server.Shutdown() })
}

// startPebble devolve o pool que confia na API dele e a raiz dos certificados que ele emite.
func startPebble(t *testing.T) (api, issued *x509.CertPool) {
	t.Helper()
	t.Setenv("PEBBLE_VA_NOSLEEP", "1")
	t.Setenv("PEBBLE_WFE_NONCEREJECT", "0")

	logger := log.New(io.Discard, "", 0)
	store := db.NewMemoryStore()
	authority := ca.New(logger, store, "", "ecdsa", 0, 1, map[string]ca.Profile{"default": {}})
	_, port, _ := net.SplitHostPort(edgelingAddress)
	tlsPort, err := net.LookupPort("tcp", port)

	if err != nil {
		t.Fatal(err)
	}

	validator := va.New(logger, 0, tlsPort, false, dnsAddress, store)
	front := wfe.New(logger, store, validator, authority, []string{"pebble.letsencrypt.org"}, false, false, 0, 0)

	api, issued = x509.NewCertPool(), x509.NewCertPool()
	certFile, keyFile := selfSigned(t, api, "127.0.0.1")
	listener := listen(t, pebbleAddress)
	server := &http.Server{Handler: front.Handler(), ErrorLog: logger}

	go server.ServeTLS(listener, certFile, keyFile)
	t.Cleanup(func() { server.Close() })

	issued.AddCert(authority.GetRootCert(0).Cert)

	return api, issued
}

func TestACMEIssuesWithPebble(t *testing.T) {
	listen(t, edgelingAddress).Close()
	startDNS(t)
	api, issued := startPebble(t)

	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: api}}
	t.Cleanup(transport.CloseIdleConnections)
	useACME(t, &acme.Client{DirectoryURL: "https://" + pebbleAddress + "/dir", HTTPClient: &http.Client{Transport: transport}})

	cfg := tlsConfig("acme", config.Site{Hosts: []string{"edgeling.test"}, Origin: "http://127.0.0.1:9"})
	cfg.Server.HTTPS = edgelingAddress
	cfg.Cache.Dir = t.TempDir()
	serveTest(t, cfg, hello, nil)

	resp, body := get(t, client(t, edgelingAddress, "edgeling.test", issued), "https://edgeling.test/")

	if body != "ola" || resp.ProtoMajor != 2 {
		t.Errorf("proto = %s, body = %q", resp.Proto, body)
	}

	leaf := resp.TLS.PeerCertificates[0]

	if err := leaf.VerifyHostname("edgeling.test"); err != nil {
		t.Error(err)
	}
}
