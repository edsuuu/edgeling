package config

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Server  Server  `toml:"server"`
	Cache   Cache   `toml:"cache"`
	TLS     TLS     `toml:"tls"`
	Sites   []Site  `toml:"site"`
	Cluster Cluster `toml:"cluster"`
}

type Server struct {
	HTTP           string `toml:"http"`
	HTTPS          string `toml:"https"`
	Admin          string `toml:"admin"`
	AdminTokenFile string `toml:"admin_token_file"`
}

type Cache struct {
	Dir           string   `toml:"dir"`
	MaxSize       ByteSize `toml:"max_size"`
	MaxObjectSize ByteSize `toml:"max_object_size"`
}

type TLS struct {
	Mode      string `toml:"mode"`
	ACMEEmail string `toml:"acme_email"`
}

type Site struct {
	Hosts                    []string `toml:"hosts"`
	Origin                   string   `toml:"origin"`
	OriginHost               string   `toml:"origin_host"`
	OriginCAFile             string   `toml:"origin_ca_file"`
	CertFile                 string   `toml:"cert_file"`
	KeyFile                  string   `toml:"key_file"`
	AllowPrivateOrigin       bool     `toml:"allow_private_origin"`
	IgnoreClientCacheControl bool     `toml:"ignore_client_cache_control"`
	RedirectHTTP             bool     `toml:"redirect_http"`
	ForwardHeaders           []string `toml:"forward_headers"`
	DropHeaders              []string `toml:"drop_headers"`
}

type Cluster struct {
	Self     string   `toml:"self"`
	Peers    []string `toml:"peers"`
	Routing  string   `toml:"routing"`
	CAFile   string   `toml:"ca_file"`
	CertFile string   `toml:"cert_file"`
	KeyFile  string   `toml:"key_file"`
}

// ByteSize aceita "500", "50MB" ou "20GB". As unidades são decimais (1MB = 1.000.000 bytes).
type ByteSize int64

func (b *ByteSize) UnmarshalText(text []byte) error {
	value := strings.ToUpper(strings.TrimSpace(string(text)))
	multiplier := int64(1)

	for suffix, factor := range map[string]int64{"KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12} {
		if strings.HasSuffix(value, suffix) {
			value = strings.TrimSpace(strings.TrimSuffix(value, suffix))
			multiplier = factor
		}
	}

	number, err := strconv.ParseInt(value, 10, 64)

	if err != nil || number <= 0 || number > (1<<62)/multiplier {
		return fmt.Errorf("tamanho inválido %q: use um número positivo, com KB, MB, GB ou TB", text)
	}

	*b = ByteSize(number * multiplier)

	return nil
}

func Load(path string) (*Config, error) {
	cfg := &Config{
		Server:  Server{HTTP: ":80", HTTPS: ":443", Admin: "127.0.0.1:9180"},
		Cache:   Cache{MaxSize: 1e9, MaxObjectSize: 100e6},
		TLS:     TLS{Mode: "off"},
		Cluster: Cluster{Routing: "hash"},
	}

	metadata, err := toml.DecodeFile(path, cfg)

	if err != nil {
		return nil, fmt.Errorf("ler %s: %w", path, err)
	}

	if unknown := metadata.Undecoded(); len(unknown) > 0 {
		return nil, fmt.Errorf("%s: chave desconhecida %q", path, unknown[0].String())
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return cfg, nil
}

// NormalizeHost devolve o host em minúsculas, sem porta e sem ponto final.
func NormalizeHost(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}

	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")

	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func (c *Config) validate() error {
	if c.Cache.Dir == "" {
		return errors.New("cache.dir é obrigatório")
	}

	if c.TLS.Mode != "off" && c.TLS.Mode != "files" && c.TLS.Mode != "acme" {
		return fmt.Errorf("tls.mode %q: use files, acme ou off", c.TLS.Mode)
	}

	if len(c.Sites) == 0 {
		return errors.New("é preciso pelo menos um [[site]]")
	}

	if err := c.Cluster.validate(); err != nil {
		return err
	}

	seen := map[string]bool{}

	for i := range c.Sites {
		site := &c.Sites[i]

		if len(site.Hosts) == 0 {
			return fmt.Errorf("site %d: hosts é obrigatório", i+1)
		}

		for j, host := range site.Hosts {
			host = NormalizeHost(host)

			if host == "" || strings.ContainsAny(host, "/* \t") {
				return fmt.Errorf("site %d: hosts tem nome inválido %q", i+1, site.Hosts[j])
			}

			if seen[host] {
				return fmt.Errorf("site %d: hosts repete %q", i+1, host)
			}

			seen[host] = true
			site.Hosts[j] = host
		}

		if err := site.validateOrigin(); err != nil {
			return fmt.Errorf("site %s: %w", site.Hosts[0], err)
		}

		if err := validateHeaderList("forward_headers", site.ForwardHeaders); err != nil {
			return fmt.Errorf("site %s: %w", site.Hosts[0], err)
		}

		if err := validateHeaderList("drop_headers", site.DropHeaders); err != nil {
			return fmt.Errorf("site %s: %w", site.Hosts[0], err)
		}
	}

	return nil
}

// validate aceita a seção vazia (nó único). O nome de cada nó é o endereço dele, igual em todos os arquivos: é ele que
// decide o dono de cada chave.
func (c *Cluster) validate() error {
	if len(c.Peers) == 0 {
		if c.Self != "" || c.CAFile != "" || c.CertFile != "" || c.KeyFile != "" {
			return errors.New("cluster.peers é obrigatório; sem outros nós, remova a seção [cluster]")
		}

		return nil
	}

	if c.Routing != "hash" && c.Routing != "none" {
		return fmt.Errorf("cluster.routing %q: use hash ou none", c.Routing)
	}

	if c.CAFile == "" || c.CertFile == "" || c.KeyFile == "" {
		return errors.New(`[cluster] exige ca_file, cert_file e key_file; crie-os com "edgeling cluster init" e "edgeling cluster cert"`)
	}

	seen := map[string]bool{}

	for i, address := range append([]string{c.Self}, c.Peers...) {
		field := "peers"

		if i == 0 {
			field = "self"
		}

		host, port, err := net.SplitHostPort(address)

		if ip := net.ParseIP(host); err != nil || host == "" || port == "" || port == "0" || ip != nil && ip.IsUnspecified() {
			return fmt.Errorf("cluster.%s %q: use o endereço que os outros nós alcançam, como 10.0.0.1:9181", field, address)
		}

		if seen[address] {
			return fmt.Errorf("cluster.%s repete %q", field, address)
		}

		seen[address] = true
	}

	return nil
}

func (s *Site) validateOrigin() error {
	origin, err := url.Parse(s.Origin)

	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" {
		return fmt.Errorf("origin %q: use http://host:porta ou https://host:porta", s.Origin)
	}

	if (origin.Path != "" && origin.Path != "/") || origin.RawQuery != "" || origin.User != nil || origin.Fragment != "" {
		return fmt.Errorf("origin %q: só esquema, host e porta, sem caminho, query ou usuário", s.Origin)
	}

	s.Origin = origin.Scheme + "://" + origin.Host

	return nil
}

func validateHeaderList(field string, names []string) error {
	for i, name := range names {
		name = http.CanonicalHeaderKey(name)
		class := ClassOfHeader(name)

		if name == "" || strings.ContainsAny(name, " :\t\r\n") {
			return fmt.Errorf("%s: nome de cabeçalho inválido %q", field, names[i])
		}

		if class == HeaderBase || class == HeaderNeverForwarded || (field == "drop_headers" && class == HeaderKeyed) {
			return fmt.Errorf("%s: %q já tem tratamento fixo e não pode ser listado", field, name)
		}

		names[i] = name
	}

	return nil
}
