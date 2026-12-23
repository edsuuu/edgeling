package serve

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/edsuuu/edgeling/internal/config"
)

var serial atomic.Int64

// selfSigned grava um certificado autoassinado para os nomes e o acrescenta ao pool.
func selfSigned(t *testing.T, pool *x509.CertPool, names ...string) (certFile, keyFile string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(serial.Add(1)),
		Subject:               pkix.Name{CommonName: names[0]},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, name)
		}
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)

	if err != nil {
		t.Fatal(err)
	}

	certificate, err := x509.ParseCertificate(der)

	if err != nil {
		t.Fatal(err)
	}

	pool.AddCert(certificate)

	private, err := x509.MarshalPKCS8PrivateKey(key)

	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	writePEM(t, certFile, "CERTIFICATE", der)
	writePEM(t, keyFile, "PRIVATE KEY", private)

	return certFile, keyFile
}

func writePEM(t *testing.T, path, kind string, der []byte) {
	t.Helper()

	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fileSite(t *testing.T, pool *x509.CertPool, hosts ...string) config.Site {
	t.Helper()

	certFile, keyFile := selfSigned(t, pool, hosts...)

	return config.Site{Hosts: hosts, Origin: "http://127.0.0.1:9", CertFile: certFile, KeyFile: keyFile}
}

func tlsConfig(mode string, sites ...config.Site) *config.Config {
	return &config.Config{
		Server: config.Server{HTTP: "127.0.0.1:0", HTTPS: "127.0.0.1:0", Admin: "127.0.0.1:0"},
		TLS:    config.TLS{Mode: mode},
		Sites:  sites,
	}
}

var hello = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ola") })

// serveTest sobe os listeners e, no fim do teste, desliga e espera.
func serveTest(t *testing.T, cfg *config.Config, public http.Handler, reload ReloadFunc) (*running, context.CancelFunc, <-chan error) {
	t.Helper()

	server, err := start(cfg, public, http.NotFoundHandler(), nil)

	if err != nil {
		t.Fatal(err)
	}

	hangup := make(chan os.Signal, 1)

	if reload != nil {
		signal.Notify(hangup, syscall.SIGHUP)
		t.Cleanup(func() { signal.Stop(hangup) })
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	finished := make(chan struct{})

	go func() {
		done <- server.wait(ctx, hangup, reload)
		close(finished)
	}()

	t.Cleanup(func() {
		cancel()
		<-finished
	})

	return server, cancel, done
}

// client fala HTTPS com o endereço dado, apresentando name no SNI.
func client(t *testing.T, address, name string, pool *x509.CertPool) *http.Client {
	t.Helper()

	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
		TLSClientConfig:   &tls.Config{ServerName: name, RootCAs: pool},
		ForceAttemptHTTP2: true,
	}
	t.Cleanup(transport.CloseIdleConnections)

	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}

func get(t *testing.T, c *http.Client, url string) (*http.Response, string) {
	t.Helper()

	resp, err := c.Get(url)

	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)

	if err != nil {
		t.Fatal(err)
	}

	return resp, string(body)
}

func TestTLSBySNI(t *testing.T) {
	pool := x509.NewCertPool()
	server, _, _ := serveTest(t, tlsConfig("files", fileSite(t, pool, "a.test"), fileSite(t, pool, "b.test")), hello, nil)
	address := server.addresses["https"]

	for _, name := range []string{"a.test", "b.test"} {
		resp, _ := get(t, client(t, address, name, pool), "https://"+name+"/")

		if got := resp.TLS.PeerCertificates[0].Subject.CommonName; got != name {
			t.Errorf("SNI %s received certificate of %s", name, got)
		}
	}

	for _, name := range []string{"c.test", ""} {
		conn, err := tls.Dial("tcp", address, &tls.Config{ServerName: name, InsecureSkipVerify: true})

		if err == nil {
			conn.Close()
			t.Errorf("SNI %q: handshake should fail", name)
		}
	}
}

func TestHTTP2Negotiated(t *testing.T) {
	pool := x509.NewCertPool()
	server, _, _ := serveTest(t, tlsConfig("files", fileSite(t, pool, "a.test")), hello, nil)
	resp, body := get(t, client(t, server.addresses["https"], "a.test", pool), "https://a.test/")

	if resp.ProtoMajor != 2 || body != "ola" {
		t.Errorf("proto = %s, body = %q", resp.Proto, body)
	}

	if resp.TLS.Version < tls.VersionTLS12 {
		t.Errorf("TLS version = %x", resp.TLS.Version)
	}

	_, err := tls.Dial("tcp", server.addresses["https"], &tls.Config{ServerName: "a.test", RootCAs: pool, MaxVersion: tls.VersionTLS11})

	if err == nil {
		t.Error("TLS 1.1 accepted")
	}
}

func TestRedirectHTTP(t *testing.T) {
	pool := x509.NewCertPool()
	redirected := fileSite(t, pool, "a.test")
	redirected.RedirectHTTP = true
	server, _, _ := serveTest(t, tlsConfig("files", redirected, fileSite(t, pool, "b.test")), hello, nil)
	_, port, _ := net.SplitHostPort(server.addresses["https"])

	ask := func(method, host, target string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, target, nil)
		request.Host = host
		recorder := httptest.NewRecorder()
		server.plain.ServeHTTP(recorder, request)

		return recorder
	}

	response := ask(http.MethodPost, "A.TEST:80", "/x%2fy?b=1&a=2")

	if response.Code != http.StatusPermanentRedirect || response.Header().Get("Location") != "https://a.test:"+port+"/x%2fy?b=1&a=2" {
		t.Errorf("status %d, Location %q", response.Code, response.Header().Get("Location"))
	}

	for _, host := range []string{"b.test", "evil.test"} {
		if response := ask(http.MethodGet, host, "/"); response.Code != http.StatusOK {
			t.Errorf("%s: status %d, want the public handler", host, response.Code)
		}
	}
}

func TestRedirectLocation(t *testing.T) {
	tests := []struct{ host, port, want string }{
		{"a.test", "443", "https://a.test/p"},
		{"a.test", "8443", "https://a.test:8443/p"},
		{"::1", "443", "https://[::1]/p"},
		{"::1", "8443", "https://[::1]:8443/p"},
	}

	for _, test := range tests {
		if got := httpsURL(test.host, test.port, "/p"); got != test.want {
			t.Errorf("httpsURL(%q, %q) = %q, want %q", test.host, test.port, got, test.want)
		}
	}
}

// hangup manda SIGHUP ao próprio processo do teste e espera a recarga ser chamada.
func hangup(t *testing.T, called <-chan struct{}) {
	t.Helper()

	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}

	select {
	case <-called:
	case <-time.After(10 * time.Second):
		t.Fatal("reload not called after SIGHUP")
	}
}

func TestReloadSwapsCertificate(t *testing.T) {
	pool := x509.NewCertPool()
	before, after := fileSite(t, pool, "a.test"), fileSite(t, pool, "a.test")
	applied := make(chan struct{}, 1)
	reload := func() (*config.Config, func(), error) {
		return tlsConfig("files", after), func() { applied <- struct{}{} }, nil
	}

	server, _, _ := serveTest(t, tlsConfig("files", before), hello, reload)
	address := server.addresses["https"]
	open := client(t, address, "a.test", pool)
	first, _ := get(t, open, "https://a.test/")

	hangup(t, applied)

	second, _ := get(t, open, "https://a.test/")
	fresh, _ := get(t, client(t, address, "a.test", pool), "https://a.test/")

	old := first.TLS.PeerCertificates[0].SerialNumber

	if second.TLS.PeerCertificates[0].SerialNumber.Cmp(old) != 0 {
		t.Error("open connection was dropped")
	}

	if fresh.TLS.PeerCertificates[0].SerialNumber.Cmp(old) == 0 {
		t.Error("new connection still sees the old certificate")
	}
}

// logs entrega cada linha de erro, para o teste saber que a recarga terminou.
type logs chan string

func (l logs) Write(line []byte) (int, error) {
	if strings.Contains(string(line), "recarregada") {
		l <- string(line)
	}

	return len(line), nil
}

func TestReloadInvalidKeepsOld(t *testing.T) {
	pool := x509.NewCertPool()
	site := fileSite(t, pool, "a.test")
	path := filepath.Join(t.TempDir(), "edgeling.toml")

	if err := os.WriteFile(path, []byte("[cache\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	broken := site
	broken.CertFile = path

	lines := make(logs, 1)
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lines, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	var attempt atomic.Int32
	var applied atomic.Bool

	// A primeira recarga lê um TOML quebrado; a segunda, um TOML bom com certificado quebrado.
	reload := func() (*config.Config, func(), error) {
		if attempt.Add(1) == 1 {
			_, err := config.Load(path)

			return nil, nil, err
		}

		return tlsConfig("files", broken), func() { applied.Store(true) }, nil
	}

	server, _, _ := serveTest(t, tlsConfig("files", site), hello, reload)

	for range 2 {
		if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}

		select {
		case line := <-lines:
			if !strings.Contains(line, "level=ERROR") {
				t.Errorf("reload failure not logged as error: %s", line)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("reload failure not logged")
		}

		_, body := get(t, client(t, server.addresses["https"], "a.test", pool), "https://a.test/")

		if body != "ola" {
			t.Errorf("body = %q", body)
		}
	}

	if applied.Load() {
		t.Error("apply ran although the certificate is invalid")
	}
}

func TestGracefulShutdown(t *testing.T) {
	pool := x509.NewCertPool()
	arrived, release := make(chan struct{}), make(chan struct{})
	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(arrived)
		<-release
		io.WriteString(w, "inteira")
	})

	server, stop, done := serveTest(t, tlsConfig("files", fileSite(t, pool, "a.test")), slow, nil)
	address := server.addresses["https"]
	closed := make(chan struct{}, len(server.servers))

	for _, item := range server.servers {
		item.RegisterOnShutdown(func() { closed <- struct{}{} })
	}

	c := client(t, address, "a.test", pool)
	answer := make(chan string, 1)

	go func() {
		resp, err := c.Get("https://a.test/")

		if err != nil {
			answer <- err.Error()

			return
		}

		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		answer <- string(body)
	}()

	<-arrived
	stop()

	for range server.servers {
		<-closed
	}

	if conn, err := net.Dial("tcp", address); err == nil {
		conn.Close()
		t.Error("new connection accepted during shutdown")
	}

	close(release)

	if got := <-answer; got != "inteira" {
		t.Errorf("in-flight response = %q", got)
	}

	if err := <-done; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

// Depois de um pedido chunked a conexão fecha: com Content-Length junto, o que sobra nela pode ser um pedido plantado
// (RFC 9112, §6.1), e o net/http não conta que os dois vieram.
func TestChunkedRequestClosesConnection(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"implicit status": hello,
		"early hints": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			clear(w.Header())
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, "ola")
		},
	}

	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int64

			server, _, _ := serveTest(t, tlsConfig("off"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				handler(w, r)
			}), nil)

			for request, want := range map[string]int64{
				"Content-Length: 5\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n": 1,
				"Content-Length: 5\r\n\r\n12345":                                   2,
			} {
				calls.Store(0)
				conn, err := net.Dial("tcp", server.addresses["http"])

				if err != nil {
					t.Fatal(err)
				}

				defer conn.Close()

				conn.SetDeadline(time.Now().Add(10 * time.Second))
				fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: a.test\r\n%sGET /plantado HTTP/1.1\r\nHost: a.test\r\nConnection: close\r\n\r\n", request)

				answer, err := io.ReadAll(conn)

				if finals := strings.Count(string(answer), "HTTP/1.1 200"); err != nil || calls.Load() != want || int64(finals) != want {
					t.Errorf("calls = %d, answers = %d, want %d, err = %v:\n%s", calls.Load(), finals, want, err, answer)
				}
			}
		})
	}
}

func TestACMEHostPolicy(t *testing.T) {
	var calls atomic.Int32

	directory := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "fora do ar", http.StatusBadRequest)
	}))
	defer directory.Close()

	useACME(t, &acme.Client{DirectoryURL: directory.URL})

	cfg := tlsConfig("acme", config.Site{Hosts: []string{"edgeling.test"}, Origin: "http://127.0.0.1:9"})
	cfg.Cache.Dir = t.TempDir()
	server, _, _ := serveTest(t, cfg, hello, nil)

	handshake := func(name string) {
		conn, err := tls.Dial("tcp", server.addresses["https"], &tls.Config{ServerName: name, InsecureSkipVerify: true})

		if err == nil {
			conn.Close()
			t.Errorf("SNI %s: handshake should fail", name)
		}
	}

	handshake("evil.test")

	if calls.Load() != 0 {
		t.Fatal("unknown SNI reached the ACME directory")
	}

	// Controle: o nome configurado chega ao diretório, então o zero acima vale.
	handshake("edgeling.test")

	if calls.Load() == 0 {
		t.Error("configured name never reached the ACME directory")
	}
}

func useACME(t *testing.T, client *acme.Client) {
	t.Helper()

	acmeClient = client
	t.Cleanup(func() { acmeClient = nil })
}

func TestCheckRejects(t *testing.T) {
	pool := x509.NewCertPool()
	good := fileSite(t, pool, "a.test")

	without := good
	without.CertFile = ""

	uncovered := good
	uncovered.Hosts = []string{"a.test", "outro.test"}

	redirect := good
	redirect.RedirectHTTP = true

	plain := config.Site{Hosts: []string{"a.test"}, Origin: "http://127.0.0.1:9"}
	local := plain
	local.Hosts = []string{"localhost"}

	cluster := tlsConfig("acme", plain)
	cluster.Cluster.Peers = []string{"10.0.0.2:9181"}

	tests := []struct {
		name string
		cfg  *config.Config
		want string
	}{
		{"files without certificate", tlsConfig("files", without), "cert_file"},
		{"certificate does not cover host", tlsConfig("files", uncovered), "outro.test"},
		{"redirect without TLS", tlsConfig("off", redirect), "redirect_http"},
		{"acme with certificate files", tlsConfig("acme", good), "cert_file"},
		{"acme name without dot", tlsConfig("acme", local), "localhost"},
		{"acme in cluster", cluster, "nó único"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := Check(test.cfg)

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %v does not name %q", err, test.want)
			}
		})
	}

	for _, cfg := range []*config.Config{tlsConfig("off", plain), tlsConfig("files", good), tlsConfig("acme", plain)} {
		if err := Check(cfg); err != nil {
			t.Errorf("mode %s: %v", cfg.TLS.Mode, err)
		}
	}
}
