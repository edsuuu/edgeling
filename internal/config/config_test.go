package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const base = `
[cache]
dir = "/tmp/x"
max_size = "50MB"
`

func load(t *testing.T, text string) (*Config, error) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "edgeling.toml")

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return Load(path)
}

func TestConfigLoads(t *testing.T) {
	cfg, err := load(t, base+`
[[site]]
hosts = ["EXEMPLO.com.", "www.exemplo.com"]
origin = "http://127.0.0.1:3000"
`)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Cache.MaxSize != 50_000_000 {
		t.Errorf("max_size = %d, want 50000000", cfg.Cache.MaxSize)
	}

	if cfg.Cache.MaxObjectSize <= 0 || cfg.Server.HTTP == "" || cfg.Server.Admin != "127.0.0.1:9180" {
		t.Errorf("defaults not applied: %+v", cfg)
	}

	if cfg.Sites[0].Hosts[0] != "exemplo.com" {
		t.Errorf("host = %q, want normalized", cfg.Sites[0].Hosts[0])
	}
}

func TestConfigRejects(t *testing.T) {
	site := "[[site]]\nhosts = [\"a.test\"]\norigin = \"http://127.0.0.1:3000\"\n"

	cluster := func(self, peers, rest string) string {
		return base + site + "[cluster]\nself = \"" + self + "\"\npeers = [" + peers + "]\n" + rest
	}
	files := "ca_file = \"ca\"\ncert_file = \"c\"\nkey_file = \"k\"\n"

	if _, err := load(t, cluster("10.0.0.1:9181", `"10.0.0.2:9181"`, files)); err != nil {
		t.Errorf("valid cluster: %v", err)
	}

	tests := []struct {
		name string
		text string
		want string
	}{
		{"no site", base, "site"},
		{"site without hosts", base + "[[site]]\norigin = \"http://127.0.0.1:3000\"\n", "hosts"},
		{"origin without scheme", base + "[[site]]\nhosts = [\"a.test\"]\norigin = \"127.0.0.1:3000\"\n", "origin"},
		{"origin with path", base + "[[site]]\nhosts = [\"a.test\"]\norigin = \"http://127.0.0.1:3000/app\"\n", "origin"},
		{"host in two sites", base + site + "[[site]]\nhosts = [\"A.TEST:80\"]\norigin = \"http://127.0.0.1:3001\"\n", "hosts"},
		{"base header forwarded", base + site + "forward_headers = [\"cookie\"]\n", "forward_headers"},
		{"never header forwarded", base + site + "forward_headers = [\"X-Forwarded-Host\"]\n", "forward_headers"},
		{"base header dropped", base + site + "drop_headers = [\"Authorization\"]\n", "drop_headers"},
		{"never header dropped", base + site + "drop_headers = [\"Connection\"]\n", "drop_headers"},
		{"unknown key", base + site + "allow_private_orgin = true\n", "allow_private_orgin"},
		{"bad size", "[cache]\ndir = \"/tmp/x\"\nmax_size = \"muito\"\n" + site, "max_size"},
		{"no cache dir", site, "dir"},
		{"cluster without peers", cluster("10.0.0.1:9181", "", files), "peers"},
		{"cluster without files", cluster("10.0.0.1:9181", `"10.0.0.2:9181"`, ""), "ca_file"},
		{"cluster self on every interface", cluster("0.0.0.0:9181", `"10.0.0.2:9181"`, files), "self"},
		{"cluster peer without port", cluster("10.0.0.1:9181", `"10.0.0.2"`, files), "peers"},
		{"cluster self among peers", cluster("10.0.0.1:9181", `"10.0.0.1:9181"`, files), "repete"},
		{"bad routing", cluster("10.0.0.1:9181", `"10.0.0.2:9181"`, files+"routing = \"sim\"\n"), "routing"},
		{"bad tls mode", base + "[tls]\nmode = \"sim\"\n" + site, "mode"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := load(t, test.text)

			if err == nil {
				t.Fatal("accepted invalid config")
			}

			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %q does not name %q", err, test.want)
			}
		})
	}
}

func TestExampleConfigLoads(t *testing.T) {
	if _, err := Load("../../edgeling.example.toml"); err != nil {
		t.Fatal(err)
	}
}
