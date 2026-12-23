package cluster

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
)

const (
	caCertName = "cluster-ca.pem"
	caKeyName  = "cluster-ca.key"

	// ponytail: dez anos e troca à mão. Se a validade curta fizer falta, emitir com prazo e reler no SIGHUP.
	validYears = 10
)

// InitCA cria em dir a autoridade que assina os certificados dos nós. Só quem tem um certificado dela fala com o
// cluster, então a chave não vai para os servidores.
func InitCA(dir string) (certFile, keyFile string, err error) {
	template := certificate("edgeling cluster")
	template.IsCA = true
	template.BasicConstraintsValid = true
	template.MaxPathLenZero = true
	template.KeyUsage = x509.KeyUsageCertSign

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	if err != nil {
		return "", "", err
	}

	return save(dir, caCertName, caKeyName, template, template, key, key)
}

// IssueCert emite o certificado de um nó com a autoridade que está em dir. O mesmo certificado atende e pede.
func IssueCert(dir, host string) (certFile, keyFile string, err error) {
	template := certificate(host)
	template.KeyUsage = x509.KeyUsageDigitalSignature
	template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}

	if ip := net.ParseIP(host); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else if host == "" || strings.ContainsAny(host, ":/\\* \t") {
		return "", "", fmt.Errorf("nó inválido %q: use só o IP ou o nome, sem porta", host)
	} else {
		template.DNSNames = []string{host}
	}

	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, caCertName), filepath.Join(dir, caKeyName))

	if err != nil {
		return "", "", fmt.Errorf(`ler a autoridade do cluster (crie com "edgeling cluster init"): %w`, err)
	}

	template.NotAfter = pair.Leaf.NotAfter
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	if err != nil {
		return "", "", err
	}

	return save(dir, host+".pem", host+".key", template, pair.Leaf, key, pair.PrivateKey)
}

func certificate(name string) *x509.Certificate {
	return &x509.Certificate{
		Subject: pkix.Name{CommonName: name},
		// O relógio do outro nó pode estar atrasado.
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter:  time.Now().AddDate(validYears, 0, 0),
	}
}

func save(dir, certName, keyName string, template, parent *x509.Certificate, key *ecdsa.PrivateKey, signer any) (certFile, keyFile string, err error) {
	template.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))

	if err != nil {
		return "", "", err
	}

	signed, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), signer)

	if err != nil {
		return "", "", err
	}

	private, err := x509.MarshalPKCS8PrivateKey(key)

	if err != nil {
		return "", "", err
	}

	certFile, keyFile = filepath.Join(dir, certName), filepath.Join(dir, keyName)

	if err := writeNew(keyFile, 0o600, "PRIVATE KEY", private); err != nil {
		return "", "", err
	}

	return certFile, keyFile, writeNew(certFile, 0o644, "CERTIFICATE", signed)
}

// writeNew nunca troca um arquivo que existe: uma autoridade refeita por engano derrubaria o cluster inteiro.
func writeNew(path string, mode os.FileMode, kind string, der []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)

	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, file.Close()) }()

	return pem.Encode(file, &pem.Block{Type: kind, Bytes: der})
}

// Check confere os certificados do nó sem abrir porta.
func Check(cfg config.Cluster) error {
	if len(cfg.Peers) == 0 {
		return nil
	}

	_, _, err := loadTLS(cfg)

	return err
}

// loadTLS exige, dos dois lados, certificado da autoridade do cluster. O nosso é validado aqui, para o erro aparecer
// na subida e não no primeiro contato.
func loadTLS(cfg config.Cluster) (server, client *tls.Config, err error) {
	authority, err := os.ReadFile(cfg.CAFile)

	if err != nil {
		return nil, nil, fmt.Errorf("cluster.ca_file: %w", err)
	}

	pool := x509.NewCertPool()

	if !pool.AppendCertsFromPEM(authority) {
		return nil, nil, fmt.Errorf("cluster.ca_file: %s não tem certificado PEM", cfg.CAFile)
	}

	pair, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)

	if err != nil {
		return nil, nil, fmt.Errorf("cluster.cert_file e key_file: %w", err)
	}

	host, _, err := net.SplitHostPort(cfg.Self)

	if err != nil {
		return nil, nil, fmt.Errorf("cluster.self: %w", err)
	}

	for _, usage := range []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth} {
		options := x509.VerifyOptions{Roots: pool, DNSName: host, KeyUsages: []x509.ExtKeyUsage{usage}}

		if _, err := pair.Leaf.Verify(options); err != nil {
			return nil, nil, fmt.Errorf("cluster.cert_file não serve para %s: %w", host, err)
		}
	}

	certificates := []tls.Certificate{pair}

	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: certificates, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert},
		&tls.Config{MinVersion: tls.VersionTLS13, Certificates: certificates, RootCAs: pool}, nil
}
