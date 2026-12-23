package rfc9111

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// InvalidationTargets devolve as chaves primárias, em http e https, que uma escrita aceita derruba (§4.4):
// a da própria URL e as de Location e Content-Location do mesmo host. Outro host fica de fora, senão
// uma origem apagaria o cache da outra.
func InvalidationTargets(method, primary string, status int, resp http.Header) []string {
	safe := []string{http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace}

	if slices.Contains(safe, method) || status < 200 || status >= 400 {
		return nil
	}

	_, address, _ := strings.Cut(primary, "://")
	host, _, _ := strings.Cut(address, "/")
	target := strings.TrimPrefix(address, host)
	paths := []string{target}

	base, err := url.ParseRequestURI(target)

	if err == nil {
		for _, value := range slices.Concat(resp.Values("Location"), resp.Values("Content-Location")) {
			if path, ok := sameHostPath(base, host, value); ok && !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}

	var targets []string

	for _, path := range paths {
		targets = append(targets, "http://"+host+path, "https://"+host+path)
	}

	return targets
}

// ponytail: Location com byte cru proibido e %2F no mesmo caminho é recodificado pelo Go e não bate com a
// chave do guard; se aparecer na prática, codificar antes só os bytes proibidos, como faz guard.escapeUnsafe.
func sameHostPath(base *url.URL, host, value string) (string, bool) {
	reference, err := url.Parse(value)

	if err != nil {
		return "", false
	}

	relative := reference.Scheme == "" && reference.Host == ""
	web := reference.Scheme == "" || reference.Scheme == "http" || reference.Scheme == "https"
	sameHost := strings.EqualFold(strings.TrimSuffix(reference.Hostname(), "."), host)

	if !relative && !(web && sameHost) {
		return "", false
	}

	return base.ResolveReference(reference).RequestURI(), true
}
