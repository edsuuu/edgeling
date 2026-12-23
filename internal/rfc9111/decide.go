package rfc9111

import (
	"net/http"
	"time"
)

type Action int

const (
	// Serve entrega o objeto. TTL negativo: antigo, aceito pelo max-stale do cliente.
	Serve Action = iota
	// Revalidate busca com Conditional.
	Revalidate
	// ServeStaleRevalidate entrega o antigo e revalida em segundo plano.
	ServeStaleRevalidate
	// Miss busca sem condicional: o objeto não tem validador ou não serve a esta requisição.
	Miss
	// GatewayTimeout responde 504 ao only-if-cached.
	GatewayTimeout
)

// Verdict traz em StaleIfErrorUntil até quando o objeto cobre uma falha da origem; zero é nunca.
type Verdict struct {
	Action            Action
	StaleIfErrorUntil time.Time
	TTL               time.Duration
}

// Decide supõe que s é a variante certa e que nenhum purge a invalidou. Com honorClient=false,
// o Cache-Control da requisição é ignorado.
func Decide(req http.Header, honorClient bool, s Stored, now time.Time) Verdict {
	var client Directives

	if honorClient {
		client = ParseCacheControl(req)
	}

	response := ParseCacheControl(s.Header)
	lifetime, explicit := FreshnessLifetime(s.Status, s.Header)
	age := CurrentAge(s, now)
	verdict := Verdict{Action: fetchAction(client, s.Header), TTL: lifetime - age}

	if !sharedWith(req, response) {
		if verdict.Action == Revalidate {
			verdict.Action = Miss
		}

		return verdict
	}

	// §4.2.4: s-maxage traz junto o proxy-revalidate (§5.2.2.10).
	mustValidate := response.NoCache || response.MustRevalidate || response.ProxyRevalidate || response.HasSMaxAge
	staleAllowed := explicit && !mustValidate

	if staleAllowed && response.StaleIfError > 0 {
		verdict.StaleIfErrorUntil = now.Add(verdict.TTL + response.StaleIfError)
	}

	if response.NoCache || !acceptedByClient(client, age, verdict.TTL) {
		return verdict
	}

	if verdict.TTL > 0 {
		verdict.Action = Serve

		return verdict
	}

	staleness := -verdict.TTL

	switch {
	case !staleAllowed:
	case client.HasMaxStale:
		if client.MaxStaleAny || staleness <= client.MaxStale {
			verdict.Action = Serve
		}
	case !client.HasMaxAge && staleness < response.StaleWhileRevalidate:
		verdict.Action = ServeStaleRevalidate
	}

	return verdict
}

func fetchAction(client Directives, stored http.Header) Action {
	if client.OnlyIfCached {
		return GatewayTimeout
	}

	if len(Conditional(Stored{Header: stored})) == 0 {
		return Miss
	}

	return Revalidate
}

// acceptedByClient trata diretiva malformada como no-cache: na dúvida, valida.
func acceptedByClient(client Directives, age, ttl time.Duration) bool {
	if client.NoCache || client.Invalid {
		return false
	}

	if client.HasMaxAge && (client.MaxAge == 0 || age > client.MaxAge) {
		return false
	}

	return client.MinFresh == 0 || ttl >= client.MinFresh
}
