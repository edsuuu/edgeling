package cluster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edsuuu/edgeling/internal/config"
)

func TestCertificates(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()

	for _, authority := range []string{dir, other} {
		if _, _, err := InitCA(authority); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := InitCA(dir); err == nil {
		t.Error("init replaced an authority in use")
	}

	for _, host := range []string{"", "10.0.0.1:9181", "../fora", "*.test"} {
		if _, _, err := IssueCert(dir, host); err == nil {
			t.Errorf("host %q accepted", host)
		}
	}

	certFile, keyFile, err := IssueCert(dir, "node1.test")

	if err != nil {
		t.Fatal(err)
	}

	if info, err := os.Stat(keyFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", info, err)
	}

	cfg := config.Cluster{
		Self: "node1.test:9181", Peers: []string{"node2.test:9181"},
		CAFile: filepath.Join(dir, caCertName), CertFile: certFile, KeyFile: keyFile,
	}

	if err := Check(cfg); err != nil {
		t.Error(err)
	}

	renamed, foreign := cfg, cfg
	renamed.Self = "node3.test:9181"
	foreign.CAFile = filepath.Join(other, caCertName)

	for name, broken := range map[string]config.Cluster{"another host": renamed, "another authority": foreign} {
		if err := Check(broken); err == nil || !strings.Contains(err.Error(), "cluster.cert_file") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
