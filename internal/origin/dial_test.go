package origin

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
)

func TestBlocked(t *testing.T) {
	refused := []string{
		"127.0.0.1", "127.9.9.9", "::1",
		"10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1", "fc00::1", "fd12::1",
		"169.254.169.254", "fe80::1", "fe80::1%en0",
		"100.64.0.1", "100.127.255.255",
		"0.0.0.0", "0.1.2.3", "::",
		"224.0.0.1", "ff02::1",
		"192.0.0.1", "198.18.0.1", "198.19.255.255", "240.0.0.1", "255.255.255.255",
		"64:ff9b::7f00:1", "64:ff9b:1::a00:1",
		"::ffff:10.0.0.1", "::ffff:127.0.0.1", "::ffff:169.254.169.254",
	}
	allowed := []string{
		"8.8.8.8", "2606:4700::1", "::ffff:8.8.8.8",
		"100.63.255.255", "100.128.0.1", "172.15.0.1", "172.32.0.1", "192.0.1.1", "198.17.0.1", "198.20.0.1",
	}

	for _, text := range refused {
		if !blocked(netip.MustParseAddr(text)) {
			t.Errorf("%s passed", text)
		}
	}

	for _, text := range allowed {
		if blocked(netip.MustParseAddr(text)) {
			t.Errorf("%s blocked", text)
		}
	}
}

func TestDialControlRefusesUnreadableAddress(t *testing.T) {
	if err := dialControl(false)("tcp", "origem.test:80", nil); !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("error = %v, want ErrBlockedAddress", err)
	}
}

// Node, Apache e uvicorn fecham a conexão parada aos 5 s. A escrita que a reaproveitasse nessa hora viraria 502.
func TestIdleConnectionDroppedBeforeOrigin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := httptest.NewTestServer(t, http.NotFoundHandler())
		roundTripper, err := NewTransport(config.Site{})

		if err != nil {
			t.Fatal(err)
		}

		transport := roundTripper.(*http.Transport)
		dial := server.Client().Transport.(*http.Transport).DialContext
		dials := 0
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			dials++

			return dial(ctx, network, address)
		}

		for _, step := range []struct {
			idle  time.Duration
			dials int
		}{{0, 1}, {time.Second, 1}, {4900 * time.Millisecond, 2}} {
			time.Sleep(step.idle)

			req, _ := http.NewRequest(http.MethodPut, server.URL, strings.NewReader("corpo"))
			resp, err := transport.RoundTrip(req)

			if err != nil {
				t.Fatal(err)
			}

			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()

			if dials != step.dials {
				t.Errorf("after %s idle: %d connections, want %d", step.idle, dials, step.dials)
			}
		}

		transport.CloseIdleConnections()
	})
}

func TestDialGuardAfterDNS(t *testing.T) {
	resolveEverythingToLoopback(t)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ola")
	}))
	t.Cleanup(upstream.Close)

	_, port, err := net.SplitHostPort(upstream.Listener.Addr().String())

	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		site    config.Site
		blocked bool
	}{
		{"name", config.Site{Origin: "http://origem.test:" + port}, true},
		{"name with allow_private_origin", config.Site{Origin: "http://origem.test:" + port, AllowPrivateOrigin: true}, false},
		{"address literal", config.Site{Origin: "http://127.0.0.1:" + port}, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			transport, err := NewTransport(test.site)

			if err != nil {
				t.Fatal(err)
			}

			req, err := http.NewRequest(http.MethodGet, test.site.Origin, nil)

			if err != nil {
				t.Fatal(err)
			}

			resp, err := transport.RoundTrip(req)

			if err == nil {
				resp.Body.Close()
			}

			if test.blocked && !errors.Is(err, ErrBlockedAddress) {
				t.Errorf("error = %v, want ErrBlockedAddress", err)
			}

			if !test.blocked && err != nil {
				t.Errorf("error = %v, want none", err)
			}
		})
	}
}

func TestResolveWarning(t *testing.T) {
	hosts := []string{"site.test"}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		addresses := map[string][]netip.Addr{
			"localhost":     {netip.MustParseAddr("::1"), netip.MustParseAddr("127.0.0.1")},
			"publico.test":  {netip.MustParseAddr("8.8.8.8")},
			"dividido.test": {netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("10.0.0.7")},
		}

		if addresses[host] == nil {
			return nil, errors.New("no such host")
		}

		return addresses[host], nil
	}

	tests := []struct {
		name string
		site config.Site
		want []string
	}{
		{"localhost", config.Site{Hosts: hosts, Origin: "http://localhost:3000"}, []string{"localhost", "::1", "allow_private_origin"}},
		{"one private address", config.Site{Hosts: hosts, Origin: "http://dividido.test"}, []string{"10.0.0.7", "allow_private_origin"}},
		{"unresolved name", config.Site{Hosts: hosts, Origin: "http://sumiu.test"}, []string{"sumiu.test", "no such host"}},
		{"address literal", config.Site{Origin: "http://127.0.0.1:3000"}, nil},
		{"address literal in IPv6", config.Site{Origin: "http://[::1]:3000"}, nil},
		{"public name", config.Site{Origin: "https://publico.test"}, nil},
		{"allowed", config.Site{Origin: "http://localhost:3000", AllowPrivateOrigin: true}, nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			warning := ResolveWarning(t.Context(), test.site, lookup)

			if len(test.want) == 0 && warning != "" {
				t.Errorf("unexpected warning %q", warning)
			}

			for _, part := range test.want {
				if !strings.Contains(warning, part) {
					t.Errorf("warning %q does not mention %q", warning, part)
				}
			}
		})
	}
}

// Um DNS de mentira que responde 127.0.0.1 a tudo, no lugar do resolvedor padrão do processo.
func resolveEverythingToLoopback(t *testing.T) {
	t.Helper()

	original := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = original })

	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()

			go answerLoopback(server)

			return client, nil
		},
	}
}

// DNS sobre TCP (RFC 1035 §4.2.2): dois bytes de tamanho e a mensagem.
func answerLoopback(conn net.Conn) {
	defer conn.Close()

	size := make([]byte, 2)

	if _, err := io.ReadFull(conn, size); err != nil {
		return
	}

	query := make([]byte, binary.BigEndian.Uint16(size))

	if _, err := io.ReadFull(conn, query); err != nil {
		return
	}

	end := 12

	for query[end] != 0 {
		end += int(query[end]) + 1
	}

	question := query[12 : end+5]
	isA := binary.BigEndian.Uint16(query[end+1:]) == 1

	answer := append([]byte{query[0], query[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, question...)

	if isA {
		answer[7] = 1
		answer = append(answer, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 127, 0, 0, 1)
	}

	conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(answer))), answer...))
}
