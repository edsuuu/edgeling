package rfc9111

import (
	"net/http"
	"slices"
	"strings"
)

// notUpdated são os campos que um 304 não muda no objeto (§3.1 e §3.2). Set-Cookie entra por ser
// de quem fez a requisição, não do objeto compartilhado.
var notUpdated = []string{
	"Connection", "Keep-Alive", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
	"Proxy-Authenticate", "Proxy-Authentication-Info", "Proxy-Authorization",
	"Content-Encoding", "Content-Length", "Content-Range",
	"Set-Cookie",
}

// Conditional devolve os cabeçalhos da revalidação; vazio quando o objeto não tem validador.
func Conditional(s Stored) http.Header {
	conditional := http.Header{}

	if tag := s.Header.Get("ETag"); tag != "" {
		conditional.Set("If-None-Match", tag)
	}

	if modified := s.Header.Get("Last-Modified"); modified != "" {
		conditional.Set("If-Modified-Since", modified)
	}

	return conditional
}

// Freshen devolve os cabeçalhos do objeto depois de um 304, sem alterar os recebidos.
// ok=false: o ETag do 304 é de outra representação (§4.3.4) e a busca tem de ser refeita sem condicional.
// O resultado precisa passar de novo por Storable, porque o 304 pode trazer no-store ou private.
func Freshen(stored, notModified http.Header) (header http.Header, ok bool) {
	storedTag := strings.TrimPrefix(stored.Get("ETag"), "W/")
	receivedTag := strings.TrimPrefix(notModified.Get("ETag"), "W/")

	if storedTag != "" && receivedTag != "" && storedTag != receivedTag {
		return nil, false
	}

	skipped := slices.Clone(notUpdated)

	for _, name := range listMembers(notModified, "Connection") {
		skipped = append(skipped, http.CanonicalHeaderKey(name))
	}

	header = stored.Clone()

	// A idade recomeça no 304: Age e Date antigos deixariam o objeto velho para sempre.
	header.Del("Age")
	header.Del("Date")

	for name, values := range notModified {
		if !slices.Contains(skipped, name) {
			header[name] = slices.Clone(values)
		}
	}

	return header, true
}
