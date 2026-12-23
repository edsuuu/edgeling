// Package rfc9111 é a política de um cache HTTP compartilhado (RFC 9111, 5861 e 9213) em funções puras.
//
// Não lê relógio, rede nem disco. Quem chama acrescenta Date à resposta que chegou sem ele
// (RFC 9110, §6.6.1): sem Date, Expires não dá prazo.
package rfc9111

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxDelta é o teto do §1.2.2 para qualquer contagem em segundos.
const maxDelta = (1 << 31) * time.Second

// Directives reúne as diretivas de requisição e de resposta. Invalid marca duração malformada,
// duração repetida ou aspas sem fechamento, que podem esconder um no-store.
type Directives struct {
	NoStore, NoCache, Private, Public, MustRevalidate, ProxyRevalidate, MustUnderstand, OnlyIfCached bool

	MaxAge, SMaxAge, MaxStale, MinFresh, StaleWhileRevalidate, StaleIfError time.Duration

	HasMaxAge, HasSMaxAge, HasMaxStale, MaxStaleAny, Invalid bool

	// Targeted: vieram do CDN-Cache-Control, e Expires também não conta.
	Targeted bool
}

const (
	dictionaryKey    = `[a-z*][a-z0-9_.*-]*`
	dictionaryValue  = `(?:=(?:-?\d{1,15}(?:\.\d{1,3})?|"(?:[ !#-\[\]-~]|\\["\\])*"|[A-Za-z*][\w!#$%&'*+.^|~:/\x60-]*|:[\w+/=]*:|\?[01]))?`
	dictionaryMember = dictionaryKey + dictionaryValue + `(?:; *` + dictionaryKey + dictionaryValue + `)*`
)

// dictionary é a sintaxe de Dictionary dos Structured Fields (RFC 8941, §3.2).
// ponytail: lista interna, que nenhuma diretiva de cache usa, conta como erro e o campo é ignorado.
var dictionary = regexp.MustCompile(`^ *` + dictionaryMember + `(?:[ \t]*,[ \t]*` + dictionaryMember + `)* *$`)

// ParseCacheControl trata no-cache="campo" e private="campo" como a forma sem argumento, a mais restrita.
func ParseCacheControl(h http.Header) Directives {
	return parseDirectives(h.Values("Cache-Control"), true)
}

// ParseResponse usa o CDN-Cache-Control no lugar do Cache-Control quando ele é válido (RFC 9213, §2.2).
func ParseResponse(h http.Header) Directives {
	value := strings.Join(h.Values("Cdn-Cache-Control"), ",")

	if dictionary.MatchString(value) {
		directives := parseDirectives([]string{value}, false)
		directives.Targeted = true

		if !directives.Invalid {
			return directives
		}
	}

	return ParseCacheControl(h)
}

// parseDirectives aceita max-age="5" só com quoted; nos Structured Fields isso é outro tipo.
func parseDirectives(lines []string, quoted bool) Directives {
	var directives Directives

	flags := map[string]*bool{
		"no-store":         &directives.NoStore,
		"no-cache":         &directives.NoCache,
		"private":          &directives.Private,
		"public":           &directives.Public,
		"must-revalidate":  &directives.MustRevalidate,
		"proxy-revalidate": &directives.ProxyRevalidate,
		"must-understand":  &directives.MustUnderstand,
		"only-if-cached":   &directives.OnlyIfCached,
	}
	durations := map[string]*time.Duration{
		"max-age":                &directives.MaxAge,
		"s-maxage":               &directives.SMaxAge,
		"max-stale":              &directives.MaxStale,
		"min-fresh":              &directives.MinFresh,
		"stale-while-revalidate": &directives.StaleWhileRevalidate,
		"stale-if-error":         &directives.StaleIfError,
	}
	seen := map[string]bool{}

	for _, line := range lines {
		items, closed := splitQuoted(line)

		if !closed {
			directives.Invalid = true
		}

		for _, item := range items {
			name, argument, hasArgument := strings.Cut(strings.TrimSpace(item), "=")
			name = strings.ToLower(strings.TrimSpace(name))

			if flag, found := flags[name]; found {
				*flag = true

				continue
			}

			duration, found := durations[name]

			if !found {
				continue
			}

			if name == "max-stale" && !hasArgument {
				directives.MaxStaleAny = true
				directives.HasMaxStale = true

				continue
			}

			if quoted {
				argument = strings.Trim(argument, `"`)
			}

			value, ok := parseSeconds(argument)

			if !ok || seen[name] {
				directives.Invalid = true

				continue
			}

			seen[name] = true
			*duration = value
		}
	}

	directives.HasMaxAge = seen["max-age"]
	directives.HasSMaxAge = seen["s-maxage"]
	directives.HasMaxStale = directives.HasMaxStale || seen["max-stale"]

	return directives
}

// splitQuoted separa por vírgula sem cortar dentro de aspas. closed=false: faltou fechar aspas.
func splitQuoted(line string) (items []string, closed bool) {
	start := 0
	quoted := false
	escaped := false

	for i := range len(line) {
		switch {
		case escaped:
			escaped = false
		case quoted && line[i] == '\\':
			escaped = true
		case line[i] == '"':
			quoted = !quoted
		case line[i] == ',' && !quoted:
			items = append(items, line[start:i])
			start = i + 1
		}
	}

	return append(items, line[start:]), !quoted
}

// parseSeconds só aceita dígitos. Acima do teto, inclusive do que cabe em 64 bits, devolve o teto.
func parseSeconds(text string) (time.Duration, bool) {
	seconds, err := strconv.ParseUint(text, 10, 64)

	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}

	return time.Duration(min(seconds, 1<<31)) * time.Second, true
}
