package engine

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ponytail: política mínima, só 200 com s-maxage ou max-age. A T2 troca este arquivo por internal/rfc9111.

// lifetime devolve zero quando a resposta não pode ser guardada num cache compartilhado.
func lifetime(header http.Header) time.Duration {
	if len(header.Values("Set-Cookie")) > 0 {
		return 0
	}

	directives := map[string]string{}

	for _, value := range header.Values("Cache-Control") {
		for _, item := range strings.Split(value, ",") {
			name, argument, _ := strings.Cut(item, "=")
			directives[strings.ToLower(strings.TrimSpace(name))] = strings.Trim(strings.TrimSpace(argument), `"`)
		}
	}

	for _, forbidden := range []string{"no-store", "no-cache", "private"} {
		if _, found := directives[forbidden]; found {
			return 0
		}
	}

	argument, found := directives["s-maxage"]

	if !found {
		argument = directives["max-age"]
	}

	seconds, err := strconv.ParseUint(argument, 10, 31)

	if err != nil {
		return 0
	}

	return time.Duration(seconds) * time.Second
}

func originAge(header http.Header) time.Duration {
	seconds, err := strconv.ParseUint(header.Get("Age"), 10, 31)

	if err != nil {
		return 0
	}

	return time.Duration(seconds) * time.Second
}

// varyNames inclui Accept-Encoding quando há Content-Encoding, mesmo que a origem tenha esquecido o Vary.
func varyNames(header http.Header) (names []string, star bool) {
	for _, value := range header.Values("Vary") {
		for _, name := range strings.Split(value, ",") {
			name = strings.TrimSpace(name)

			if name == "*" {
				return nil, true
			}

			if name != "" {
				names = append(names, http.CanonicalHeaderKey(name))
			}
		}
	}

	if header.Get("Content-Encoding") != "" {
		names = append(names, "Accept-Encoding")
	}

	slices.Sort(names)

	return slices.Compact(names), false
}

// variantKey usa os cabeçalhos enviados à origem: o que ela não recebeu não entra na chave.
func variantKey(primary string, names []string, sent http.Header) string {
	var key strings.Builder

	key.WriteString(primary)

	for _, name := range names {
		key.WriteString("\n" + name + ":" + strings.Join(sent.Values(name), ","))
	}

	return key.String()
}
