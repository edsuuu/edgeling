// Package guard decide o que entra: acha o site pelo Host, monta a chave e classifica os cabeçalhos.
package guard

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/edsuuu/edgeling/internal/config"
)

type Verdict int

const (
	Cache Verdict = iota
	Bypass
	Reject
)

// Admission traz em Reason o motivo da recusa ou do bypass. Status só vale em Reject.
type Admission struct {
	Site    *config.Site
	Verdict Verdict
	Status  int
	Reason  string
	Key     string
	Unknown []string
}

type Guard struct {
	sites atomic.Pointer[map[string]*config.Site]
}

func New(sites []config.Site) *Guard {
	g := &Guard{}
	g.Swap(sites)

	return g
}

func (g *Guard) Swap(sites []config.Site) {
	byHost := map[string]*config.Site{}

	for _, site := range sites {
		for _, host := range site.Hosts {
			byHost[NormalizeHost(host)] = &site
		}
	}

	g.sites.Store(&byHost)
}

func NormalizeHost(host string) string {
	return config.NormalizeHost(host)
}

// Known diz se o host é de algum site da configuração.
func (g *Guard) Known(host string) bool {
	_, found := (*g.sites.Load())[NormalizeHost(host)]

	return found
}

// Target devolve o caminho e a query como entram na chave: os mesmos bytes que Admit monta. O purge usa isto para
// uma URL digitada alcançar o objeto. ok=false: alvo que Admit recusaria.
func Target(requestURI string) (target string, ok bool) {
	parsed, err := url.ParseRequestURI(requestURI)

	if err != nil || !validTarget(requestURI) {
		return "", false
	}

	parsed.RawPath = escapeUnsafe(requestURI)

	return parsed.RequestURI(), true
}

// Admit apaga de r os cabeçalhos Edgeling-*: só valem entre nós. Quem atende o listener do cluster os lê antes.
func (g *Guard) Admit(r *http.Request) Admission {
	for name := range r.Header {
		if strings.HasPrefix(name, "Edgeling-") {
			r.Header.Del(name)
		}
	}

	if r.Method == http.MethodConnect || r.Method == http.MethodTrace {
		return Admission{Verdict: Reject, Status: http.StatusMethodNotAllowed, Reason: "method"}
	}

	if !validTarget(r.RequestURI) {
		return Admission{Verdict: Reject, Status: http.StatusBadRequest, Reason: "target"}
	}

	host := NormalizeHost(r.Host)
	site := (*g.sites.Load())[host]

	if site == nil {
		return Admission{Verdict: Reject, Status: http.StatusMisdirectedRequest, Reason: "unknown_host"}
	}

	scheme := "http"

	if r.TLS != nil {
		scheme = "https"
	}

	r.URL.RawPath = escapeUnsafe(r.RequestURI)

	// RequestURI é o mesmo que o transporte escreve para a origem: chave e alvo nunca divergem.
	admission := Admission{Site: site, Verdict: Cache, Key: scheme + "://" + host + r.URL.RequestURI()}

	if reason := bypassReason(r, site); reason != "" {
		admission.Verdict = Bypass
		admission.Reason = reason

		return admission
	}

	admission.Unknown = unknownHeaders(r.Header, site)

	return admission
}

// validTarget olha os bytes que chegaram: o parser do Go já teria trocado "\" por %5C.
// Na query "\" passa, porque navegador a envia crua. HTTP/2 deixa espaço passar, e ele partiria a linha enviada à origem.
func validTarget(target string) bool {
	path, _, _ := strings.Cut(target, "?")
	unsafe := strings.ContainsFunc(target, func(char rune) bool { return char <= ' ' || char == 0x7f })

	return strings.HasPrefix(path, "/") && !strings.Contains(path, `\`) && !unsafe
}

// escapeUnsafe codifica só os bytes que não podem ir crus. O Go, ao achar um deles, recodifica o caminho inteiro,
// e "/a%2fb|c" viraria outro recurso: "/a/b%7Cc".
func escapeUnsafe(target string) string {
	path, _, _ := strings.Cut(target, "?")

	var escaped strings.Builder

	for i := range len(path) {
		if path[i] >= 0x80 || strings.IndexByte("\"#<>^`{|}", path[i]) >= 0 {
			fmt.Fprintf(&escaped, "%%%02X", path[i])
		} else {
			escaped.WriteByte(path[i])
		}
	}

	return escaped.String()
}

func bypassReason(r *http.Request, site *config.Site) string {
	noStore := strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Cache-Control"), ",")), "no-store")

	switch {
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		return "method"
	case r.ContentLength != 0:
		return "body"
	case r.Header.Get("Upgrade") != "":
		return "upgrade"
	case noStore && !site.IgnoreClientCacheControl:
		return "no-store"
	}

	return ""
}

// classOf aplica as listas do site por cima da tabela fixa.
func classOf(site *config.Site, name string) config.HeaderClass {
	name = http.CanonicalHeaderKey(name)

	switch {
	case slices.Contains(site.DropHeaders, name):
		return config.HeaderDroppable
	case slices.Contains(site.ForwardHeaders, name):
		return config.HeaderKeyed
	}

	return config.ClassOfHeader(name)
}

func unknownHeaders(header http.Header, site *config.Site) []string {
	var unknown []string

	for name := range header {
		if classOf(site, name) == config.HeaderUnknown && !config.ListedInConnection(header, name) {
			unknown = append(unknown, strings.ToLower(name))
		}
	}

	slices.Sort(unknown)

	return unknown
}
