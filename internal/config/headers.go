package config

import (
	"net/http"
	"strings"
)

type HeaderClass int

const (
	HeaderUnknown HeaderClass = iota
	HeaderBase
	HeaderKeyed
	HeaderCacheControl
	HeaderDroppable
	HeaderNeverForwarded
)

// ClassOfHeader implementa a tabela "Cabeçalhos da requisição" de docs/arquitetura.md.
// Mora aqui, e não em guard, porque a validação de forward_headers e drop_headers precisa dela.
//
// CGI e WSGI leem X_Forwarded_Host como X-Forwarded-Host. Nome com "_" que imita um da tabela nunca segue:
// seguiria sem estar na chave nem no Vary.
func ClassOfHeader(name string) HeaderClass {
	name = http.CanonicalHeaderKey(name)

	if hyphenated := strings.ReplaceAll(name, "_", "-"); hyphenated != name && ClassOfHeader(hyphenated) != HeaderUnknown {
		return HeaderNeverForwarded
	}

	switch name {
	case "Accept", "Accept-Language", "Accept-Encoding", "User-Agent", "Referer", "Cookie", "Authorization":
		return HeaderBase
	case "Origin":
		return HeaderKeyed
	case "Cache-Control", "Pragma", "Range":
		return HeaderCacheControl
	case "Dnt", "Priority", "Upgrade-Insecure-Requests":
		return HeaderDroppable
	case "Forwarded", "X-Original-Url", "X-Rewrite-Url",
		"X-Http-Method-Override", "X-Http-Method", "X-Method-Override",
		"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Proxy-Connection",
		"Te", "Trailer", "Transfer-Encoding", "Upgrade",
		"Host", "Via", "Content-Length", "Expect":
		return HeaderNeverForwarded
	}

	switch {
	case strings.HasPrefix(name, "Sec-Fetch-"):
		return HeaderBase
	case strings.HasPrefix(name, "Sec-"):
		return HeaderDroppable
	case strings.HasPrefix(name, "If-"):
		return HeaderCacheControl
	case strings.HasPrefix(name, "X-Forwarded-"), strings.HasPrefix(name, "Edgeling-"):
		return HeaderNeverForwarded
	}

	return HeaderUnknown
}

// ListedInConnection diz se o cabeçalho foi declarado hop-by-hop em Connection.
func ListedInConnection(header http.Header, name string) bool {
	for _, value := range header.Values("Connection") {
		for _, listed := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(listed), name) {
				return true
			}
		}
	}

	return false
}
