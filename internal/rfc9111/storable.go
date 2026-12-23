package rfc9111

import "net/http"

// Storable diz se a resposta pode entrar no cache compartilhado; reason traz o motivo da recusa.
// Resposta sem frescor explícito é recusada: não há heurística sobre Last-Modified.
func Storable(req *http.Request, status int, resp http.Header) (ok bool, reason string) {
	if req.Method != http.MethodGet {
		return false, "method"
	}

	directives := ParseCacheControl(resp)

	if !storableStatus(status, directives) {
		return false, "status"
	}

	if directives.NoStore || ParseCacheControl(req.Header).NoStore {
		return false, "no-store"
	}

	if directives.Private {
		return false, "private"
	}

	if len(resp.Values("Set-Cookie")) > 0 {
		return false, "set-cookie"
	}

	if _, star := VaryNames(resp); star {
		return false, "vary"
	}

	if !sharedWith(req.Header, directives) {
		return false, "authorization"
	}

	if _, explicit := FreshnessLifetime(status, resp); !explicit {
		return false, "no-freshness"
	}

	return true, ""
}

// storableStatus recusa o que só faz sentido para a requisição que o recebeu: 206 e 416 dependem
// do Range, 304 da condicional. must-understand exige um status conhecido (§5.2.2.3).
func storableStatus(status int, directives Directives) bool {
	switch status {
	case http.StatusPartialContent, http.StatusNotModified, http.StatusRequestedRangeNotSatisfiable:
		return false
	}

	unknown := http.StatusText(status) == ""

	return status >= 200 && !(directives.MustUnderstand && unknown)
}

// sharedWith aplica o §3.5: com Authorization, só o que a origem declarou compartilhável.
func sharedWith(req http.Header, directives Directives) bool {
	authorized := len(req.Values("Authorization")) > 0

	return !authorized || directives.Public || directives.HasSMaxAge || directives.MustRevalidate
}
