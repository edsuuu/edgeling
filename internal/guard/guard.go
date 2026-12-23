// Package guard decide o que entra: acha o site pelo Host, monta a chave e classifica os cabeçalhos.
package guard

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/edsuuu/borda/internal/config"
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

	for _, site := range slices.Clone(sites) {
		for _, host := range site.Hosts {
			byHost[NormalizeHost(host)] = &site
		}
	}

	g.sites.Store(&byHost)
}

func NormalizeHost(host string) string {
	return config.NormalizeHost(host)
}

func (g *Guard) Admit(r *http.Request) Admission {
	if r.Method == http.MethodConnect || r.Method == http.MethodTrace {
		return Admission{Verdict: Reject, Status: http.StatusMethodNotAllowed, Reason: "method"}
	}

	if r.URL.IsAbs() {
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

	// RequestURI é o mesmo que o transporte escreve para a origem: chave e alvo nunca divergem.
	admission := Admission{Site: site, Verdict: Cache, Key: scheme + "://" + host + r.URL.RequestURI()}

	if reason := bypassReason(r); reason != "" {
		admission.Verdict = Bypass
		admission.Reason = reason

		return admission
	}

	admission.Unknown = unknownHeaders(r.Header, site)

	return admission
}

func bypassReason(r *http.Request) string {
	switch {
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		return "method"
	case r.ContentLength != 0:
		return "body"
	case r.Header.Get("Upgrade") != "":
		return "upgrade"
	case strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Cache-Control"), ",")), "no-store"):
		return "no-store"
	}

	return ""
}

func unknownHeaders(header http.Header, site *config.Site) []string {
	var unknown []string

	for name := range header {
		listed := slices.Contains(site.DropHeaders, name) || slices.Contains(site.ForwardHeaders, name)

		if listed || config.ListedInConnection(header, name) || config.ClassOfHeader(name) != config.HeaderUnknown {
			continue
		}

		unknown = append(unknown, strings.ToLower(name))
	}

	slices.Sort(unknown)

	return unknown
}
