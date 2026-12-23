# borda: validação

Gerado por `./scripts/aceite.sh` em 2026-12-23 05:57, no commit fb61675, go1.27.5 darwin/arm64, macOS 27.2.1.

Resultado: **17/17 passou**, depois de conferir à mão o critério 13. O script deu 16/17: a prova dele reprovou o 13 por um erro da própria prova (defeito 1 da Conferência manual).

| # | Critério | Resultado |
|---|---|---|
| 1 | Primeiro uso | passou |
| 2 | RFC 9111 por suíte externa | passou |
| 3 | RFC 9111 por tabela | passou |
| 4 | Coalescência | passou |
| 5 | Revalidação e stale | passou |
| 6 | Purge | passou |
| 7 | Envenenamento de cache | passou |
| 8 | SSRF | passou |
| 9 | Range e condicional do cliente | passou |
| 10 | TLS | passou |
| 11 | Métricas | passou |
| 12 | Vários nós | passou |
| 13 | Limite de disco | passou, conferido à mão (a prova do script falhou) |
| 14 | Quedas | passou |
| 15 | Desempenho mínimo | passou |
| 16 | Repositório | passou |
| 17 | O resto passa direto | passou |

## Evidência por critério

### 1. Primeiro uso: passou

- Comando: `./scripts/demo.sh`, e o README seguido à mão (ver Conferência manual)
- Data: 2026-12-23 05:52
- Não testado: o `git clone` do GitHub, porque o repositório não foi publicado

```
compilando a borda...

$ curl -i http://demo.test:4151/
HTTP/1.1 200 OK
Cache-Control: max-age=60
Cache-Status: borda; fwd=miss; stored
Content-Length: 15
Content-Type: text/plain; charset=utf-8
Date: Wed, 23 Dec 2026 08:52:28 GMT
Server: BaseHTTP/0.6 Python/3.9.6

olá da origem

$ curl -i http://demo.test:4151/
HTTP/1.1 200 OK
Accept-Ranges: bytes
Age: 1
Cache-Control: max-age=60
Cache-Status: borda; hit; ttl=58
Content-Length: 15
Content-Type: text/plain; charset=utf-8
Date: Wed, 23 Dec 2026 08:52:28 GMT
Server: BaseHTTP/0.6 Python/3.9.6

olá da origem

$ curl http://127.0.0.1:4152/metrics | grep borda_requests_total
borda_requests_total{site="demo.test",cache="hit"} 1
borda_requests_total{site="demo.test",cache="miss"} 1

OK: 1 miss, 1 hit, origem=1
```

### 2. RFC 9111 por suíte externa: passou

- Comando: `./scripts/cache-tests.sh` e `./scripts/cache-tests.sh --controle`
- Data: 2026-12-23 05:54

```
baixando a suíte em 9cb2113...

added 3 packages in 2s
rodando a suíte...
pass 295
optional_fail 25: freshness-expires-invalid-date, cc-resp-no-cache-revalidate, heuristic-200-cached, heuristic-203-cached, heuristic-204-cached, heuristic-404-cached, heuristic-405-cached, heuristic-410-cached, heuristic-414-cached, heuristic-501-cached, heuristic-599-cached, y2038-expires-rfc850-44-years, y2038-expires-rfc850-48-years, method-POST, status-200-must-understand, vary-cache-key, vary-normalise-lang-order, vary-normalise-lang-select, conditional-lm-fresh-no-lm, partial-store-partial-reuse-partial, partial-store-partial-reuse-partial-byterange, partial-store-partial-reuse-partial-absent, partial-store-partial-reuse-partial-suffix, partial-store-partial-complete, other-set-cookie
yes 87
no 41
setup_fail 4: y2038-age-generated-across-int32-max, headers-store-Set-Cookie, headers-store-Transfer-Encoding, 304-etag-update-response-Set-Cookie
dependency_fail 22: headers-omit-headers-listed-in-Cache-Control-no-cache-single, headers-omit-headers-listed-in-Cache-Control-no-cache, stale-close-must-revalidate, stale-close-proxy-revalidate, stale-close-no-cache, stale-close-s-maxage=2, stale-warning-stored, stale-warning-become, y2038-heuristic-future-next-day, y2038-heuristic-future-round-year, y2038-heuristic-future-uint32-max-plus-1, y2038-heuristic-past-int32-min, y2038-heuristic-past-minus-1, y2038-heuristic-past-epoch, y2038-if-unmodified-since-int32-min, y2038-if-unmodified-since-int32-max-plus-1, y2038-if-unmodified-since-uint32-max-plus-1, pragma-response-no-cache-heuristic, conditional-etag-forward-unquoted, head-200-update, head-410-update, other-heuristic-content-disposition-attachment
retry 1: 304-etag-update-response-ETag
grupo frescor: 34 de 37 obrigatórios e ótimos (91%)
grupo Vary: 24 de 27 obrigatórios e ótimos (88%)
grupo validação: 21 de 22 obrigatórios e ótimos (95%)
grupo invalidação: 8 de 8 obrigatórios e ótimos (100%)
cache-tests: OK
baixando a suíte em 9cb2113...

added 3 packages in 740ms
rodando a suíte...
pass 22
fail 6: freshness-s-maxage-shared, freshness-max-age-leading-zero, cc-resp-no-store-old-new, cc-resp-no-store-old-max-age, cdn-fresh-cc-nostore, interim-not-cached
optional_fail 25: freshness-max-age, freshness-max-age-max-plus, freshness-expires-future, cc-resp-no-cache-revalidate, cc-resp-no-cache-revalidate-fresh, cc-resp-must-revalidate-fresh, heuristic-200-cached, heuristic-203-cached, heuristic-204-cached, heuristic-404-cached, heuristic-405-cached, heuristic-410-cached, heuristic-414-cached, heuristic-501-cached, heuristic-599-cached, freshness-max-age-max-minus-1, freshness-max-age-max, freshness-max-age-max-plus-1, method-POST, cdn-max-age, cdn-max-age-max, cdn-max-age-max-plus, interim-102, interim-103, interim-no-header-reuse
yes 13
no 22
setup_fail 3: cc-resp-must-revalidate-stale, conditional-etag-vary-headers, 304-lm-use-stored-Test-Header
dependency_fail 384: freshness-max-age-stale, freshness-max-age-315360000, freshness-max-age-9223372036854775807, freshness-max-age-18446744073709551616, freshness-max-age-100-digits, freshness-max-age-age, freshness-max-age-date, freshness-max-age-date-9999, freshness-max-age-expires, freshness-max-age-expires-invalid, freshness-max-age-extension, freshness-max-age-case-insensitive, freshness-s-maxage-315360000, freshness-s-maxage-99999999999, freshness-s-maxage-9223372036854775807, freshness-s-maxage-18446744073709551616, freshness-s-maxage-100-digits, freshness-max-age-s-maxage-shared-longer, freshness-max-age-s-maxage-shared-longer-reversed, freshness-max-age-s-maxage-shared-longer-multiple, freshness-max-age-s-maxage-shared-shorter, freshness-max-age-s-maxage-shared-shorter-expires, freshness-max-age-quoted, freshness-max-age-ignore-quoted, freshness-max-age-ignore-quoted-rev, age-parse-nonnumeric, age-parse-negative, age-parse-float, age-parse-99999999999, age-parse-9223372036854775807, age-parse-18446744073709551616, age-parse-100-digits, age-parse-suffix, age-parse-prefix, age-parse-suffix-twoline, age-parse-prefix-twoline, age-parse-dup-0, age-parse-dup-0-twoline, age-parse-dup-old, age-parse-parameter, age-parse-numeric-parameter, freshness-expires-past, freshness-expires-old-date, freshness-expires-invalid, freshness-expires-invalid-date, freshness-expires-age-slow-date, freshness-expires-age-fast-date, freshness-expires-far-future, freshness-expires-int64-ns-max, freshness-expires-http-date-max, freshness-expires-rfc850, freshness-expires-ansi-c, freshness-expires-ansi-c-int64-ns-max, freshness-expires-ansi-c-http-date-max, freshness-expires-wrong-case-weekday, freshness-expires-wrong-case-month, freshness-expires-wrong-case-tz, freshness-expires-invalid-utc, freshness-expires-invalid-aest, freshness-expires-invalid-2-digit-year, freshness-expires-invalid-no-comma, freshness-expires-invalid-multiple-spaces, freshness-expires-invalid-date-dashes, freshness-expires-invalid-time-periods, freshness-expires-invalid-1-digit-hour, freshness-expires-invalid-multiple-lines, freshness-expires-wrong-weekday, headers-omit-headers-listed-in-Cache-Control-no-cache-single, headers-omit-headers-listed-in-Cache-Control-no-cache, stale-close, stale-503, stale-while-revalidate, stale-while-revalidate-99999999999, stale-while-revalidate-window, stale-sie-close, stale-sie-503, stale-sie-503-99999999999, stale-close-must-revalidate, stale-close-proxy-revalidate, stale-close-no-cache, stale-close-s-maxage=2, stale-warning-stored, stale-warning-become, y2038-max-age-4294967295, y2038-max-age-4294967296, y2038-s-maxage-2147483647, y2038-s-maxage-2147483648, y2038-s-maxage-4294967295, y2038-s-maxage-4294967296, y2038-stale-while-revalidate-2147483648, y2038-stale-while-revalidate-4294967296, y2038-stale-if-error-2147483648, y2038-stale-if-error-4294967296, age-parse-large-minus-one, age-parse-large, age-parse-larger, y2038-age-4294967295, y2038-age-4294967296, y2038-age-generated-near-int32-max, y2038-age-generated-across-int32-max, y2038-expires-past-int32-min, y2038-expires-past-minus-1, y2038-expires-past-epoch, y2038-max-age-expires-int32-min, y2038-max-age-expires-minus-1, y2038-max-age-expires-epoch, y2038-expires-nginx-max, y2038-expires-int32-max, freshness-expires-32bit, y2038-expires-next-day, y2038-expires-round-year, y2038-expires-uint32-max, y2038-expires-uint32-max-plus-1, y2038-date-expires-int32-max, y2038-date-expires-round-year, y2038-date-expires-uint32-max, y2038-date-max-age-stale-int32-max, y2038-date-max-age-stale-round-year, y2038-date-max-age-stale-uint32-max, y2038-date-past-int32-min, y2038-date-past-minus-1, y2038-date-past-epoch, y2038-heuristic-future-next-day, y2038-heuristic-future-round-year, y2038-heuristic-future-uint32-max-plus-1, y2038-heuristic-past-int32-min, y2038-heuristic-past-minus-1, y2038-heuristic-past-epoch, y2038-validate-lm-int32-min, y2038-validate-lm-minus-1, y2038-validate-lm-epoch, y2038-validate-lm-nginx-max, y2038-validate-lm-int32-max, y2038-validate-lm-int32-max-plus-1, y2038-validate-lm-next-day, y2038-validate-lm-round-year, y2038-validate-lm-uint32-max, y2038-validate-lm-uint32-max-plus-1, y2038-ims-future-int32-max-plus-1, y2038-ims-future-round-year, y2038-ims-future-uint32-max-plus-1, y2038-ims-past-int32-min, y2038-ims-past-minus-1, y2038-ims-past-epoch, y2038-preserve-int32-min, y2038-preserve-minus-1, y2038-preserve-epoch, y2038-preserve-nginx-max, y2038-preserve-int32-max, y2038-preserve-int32-max-plus-1, y2038-preserve-next-day, y2038-preserve-round-year, y2038-preserve-uint32-max, y2038-preserve-uint32-max-plus-1, y2038-expires-asctime-nginx-max, y2038-expires-asctime-int32-max, y2038-expires-asctime-int32-max-plus-1, y2038-expires-asctime-next-day, y2038-expires-asctime-round-year, y2038-expires-asctime-uint32-max, y2038-expires-asctime-uint32-max-plus-1, y2038-expires-rfc850-44-years, y2038-expires-rfc850-48-years, y2038-expires-rfc850-60-years, status-200-fresh, status-200-stale, status-203-fresh, status-203-stale, status-204-fresh, status-204-stale, status-299-fresh, status-299-stale, status-301-fresh, status-301-stale, status-302-fresh, status-302-stale, status-303-fresh, status-303-stale, status-307-fresh, status-307-stale, status-308-fresh, status-308-stale, status-400-fresh, status-400-stale, status-404-fresh, status-404-stale, status-410-fresh, status-410-stale, status-499-fresh, status-499-stale, status-500-fresh, status-500-stale, status-502-fresh, status-502-stale, status-503-fresh, status-503-stale, status-504-fresh, status-504-stale, status-599-fresh, status-599-stale, status-599-must-understand, status-200-must-understand, ccreq-ma0, ccreq-ma1, ccreq-magreaterage, ccreq-max-stale, ccreq-max-stale-age, ccreq-min-fresh, ccreq-min-fresh-age, ccreq-no-cache, ccreq-no-cache-lm, ccreq-no-cache-etag, ccreq-no-store, pragma-request-no-cache, pragma-request-extension, pragma-response-no-cache, pragma-response-no-cache-heuristic, pragma-response-extension, vary-match, vary-no-match, vary-omit-stored, vary-omit, vary-invalidate, vary-cache-key, vary-2-match, vary-2-no-match, vary-2-match-omit, vary-3-match, vary-3-no-match, vary-3-order, vary-3-omit, vary-normalise-combine, vary-normalise-lang-order, vary-normalise-lang-case, vary-normalise-lang-space, vary-normalise-lang-select, vary-normalise-space, vary-syntax-star, vary-syntax-star-star, vary-syntax-star-star-lines, vary-syntax-empty-star, vary-syntax-empty-star-lines, vary-syntax-star-foo, vary-syntax-foo-star, conditional-lm-fresh, conditional-lm-fresh-earlier, conditional-lm-stale, conditional-lm-fresh-no-lm, conditional-lm-fresh-rfc850, conditional-lm-validate-exact-2262, conditional-lm-validate-exact-9999, conditional-etag-strong-respond, conditional-304-etag, conditional-etag-precedence, conditional-etag-strong-respond-obs-text, conditional-etag-quoted-respond-unquoted, conditional-etag-unquoted-respond-unquoted, conditional-etag-unquoted-respond-quoted, conditional-etag-weak-respond, conditional-etag-weak-respond-lowercase, conditional-etag-weak-respond-backslash, conditional-etag-weak-respond-omit-slash, conditional-etag-strong-respond-multiple-first, conditional-etag-strong-respond-multiple-second, conditional-etag-strong-respond-multiple-last, conditional-etag-vary-headers-mismatch, conditional-etag-strong-generate, conditional-etag-weak-generate-weak, conditional-etag-strong-generate-unquoted, headers-omit-headers-listed-in-Connection, headers-store-Test-Header, headers-store-X-Test-Header, headers-store-Content-Foo, headers-store-X-Content-Foo, headers-store-Cache-Control, headers-store-Connection, headers-store-Content-Encoding, headers-store-Content-Length, headers-store-Content-Location, headers-store-Content-MD5, headers-store-Content-Range, headers-store-Content-Security-Policy, headers-store-Content-Type, headers-store-Clear-Site-Data, headers-store-ETag, headers-store-Expires, headers-store-Keep-Alive, headers-store-Proxy-Authenticate, headers-store-Proxy-Authentication-Info, headers-store-Proxy-Authorization, headers-store-Proxy-Connection, headers-store-Public-Key-Pins, headers-store-Set-Cookie, headers-store-Set-Cookie2, headers-store-TE, headers-store-Transfer-Encoding, headers-store-Upgrade, headers-store-X-Frame-Options, headers-store-X-XSS-Protection, 304-etag-update-response-Test-Header, 304-etag-update-response-X-Test-Header, 304-etag-update-response-Content-Foo, 304-etag-update-response-X-Content-Foo, 304-etag-update-response-Cache-Control, 304-etag-update-response-Content-Encoding, 304-etag-update-response-Content-Length, 304-etag-update-response-Content-Location, 304-etag-update-response-Content-MD5, 304-etag-update-response-Content-Range, 304-etag-update-response-Content-Security-Policy, 304-etag-update-response-Content-Type, 304-etag-update-response-Clear-Site-Data, 304-etag-update-response-ETag, 304-etag-update-response-Expires, 304-etag-update-response-Public-Key-Pins, 304-etag-update-response-Set-Cookie, 304-etag-update-response-Set-Cookie2, 304-etag-update-response-X-Frame-Options, 304-etag-update-response-X-XSS-Protection, head-writethrough, head-200-retain, head-200-freshness-update, head-200-update, head-410-update, invalidate-POST, invalidate-POST-failed, invalidate-PUT, invalidate-PUT-failed, invalidate-DELETE, invalidate-DELETE-failed, invalidate-M-SEARCH, invalidate-M-SEARCH-failed, invalidate-POST-location, invalidate-PUT-location, invalidate-DELETE-location, invalidate-M-SEARCH-location, invalidate-POST-cl, invalidate-PUT-cl, invalidate-DELETE-cl, invalidate-M-SEARCH-cl, partial-store-partial-reuse-partial, partial-store-complete-reuse-partial, partial-store-complete-reuse-partial-no-last, partial-store-complete-reuse-partial-suffix, partial-store-partial-reuse-partial-byterange, partial-store-partial-reuse-partial-absent, partial-store-partial-reuse-partial-suffix, partial-store-partial-complete, partial-use-headers, partial-use-stored-headers, other-authorization, other-authorization-public, other-authorization-must-revalidate, other-authorization-smaxage, other-age-gen, other-age-update-expires, other-age-update-max-age, other-date-update, other-dates-preserved-2262, other-dates-preserved-9999, other-date-update-expires, other-date-update-expires-update, query-args-different, query-args-same, other-heuristic-content-disposition-attachment, other-fresh-content-disposition-attachment, other-set-cookie, other-cookie, cdn-max-age-age, cdn-max-age-space-before-equals, cdn-max-age-space-after-equals, cdn-max-age-0, cdn-max-age-extension, cdn-max-age-case-insensitive, cdn-max-age-expires, cdn-max-age-cc-max-age-invalid-expires, cdn-max-age-0-expires, cdn-max-age-short-cc-max-age, cdn-max-age-long-cc-max-age, cdn-cc-invalid-sh-type-unknown, cdn-cc-invalid-sh-type-wrong, cdn-remove-age-exceed, cdn-date-update-exceed, cdn-expires-update-exceed
grupo frescor: 4 de 37 obrigatórios e ótimos (10%)
grupo Vary: 1 de 27 obrigatórios e ótimos (3%)
grupo validação: 0 de 22 obrigatórios e ótimos (0%)
grupo invalidação: 0 de 8 obrigatórios e ótimos (0%)

cache-tests: REPROVADO
freshness-max-age tem de passar e deu optional_fail
vary-match tem de passar e deu dependency_fail
exceção sobrando: y2038-if-unmodified-since-int32-min deu yes
exceção sobrando: y2038-if-unmodified-since-int32-max-plus-1 deu yes
exceção sobrando: y2038-if-unmodified-since-uint32-max-plus-1 deu yes
exceção sobrando: conditional-etag-forward-unquoted deu no
grupo frescor abaixo de 80%
grupo Vary abaixo de 80%
grupo validação abaixo de 80%
grupo invalidação abaixo de 80%
controle: proxy sem cache reprovado, como esperado
```

### 3. RFC 9111 por tabela: passou

- Comando: `go test -cover ./internal/rfc9111/`
- Data: 2026-12-23 05:54

```
ok  	github.com/edsuuu/borda/internal/rfc9111	0.319s	coverage: 99.6% of statements
```

### 4. Coalescência: passou

- Comando: `go test -race -run Coalesce ./internal/engine/` e `qa/ataques.py coalescencia`
- Data: 2026-12-23 05:55

```
    flight_test.go:68: 1000 clients, slowest first byte 50ms of 1.025s
--- PASS: TestCoalesceThousand (4.78s)
--- PASS: TestCoalesceUncacheableNotShared (0.04s)
--- PASS: TestCoalesceAlwaysRevalidated (0.01s)
--- PASS: TestCoalesceAuthorizationNotShared (0.01s)
--- PASS: TestCoalesceLeaderDisconnect (0.01s)
--- PASS: TestCoalesceVaryMismatch (0.01s)
--- PASS: TestCoalesceOriginFailureShared (0.01s)
ok  	github.com/edsuuu/borda/internal/engine	6.259s
ok     1000 pedidos simultâneos a um recurso frio: origem=1, corpos completos=1000
ok     seguidores recebem antes de o líder terminar: último primeiro byte em 0.51s, primeira resposta completa em 3.02s
ok     a borda continua de pé depois de 'coalescencia': pid ativo=True
```

### 5. Revalidação e stale: passou

- Comando: `go test -race` nos testes de revalidação de `internal/engine`
- Data: 2026-12-23 05:55

```
--- PASS: TestRevalidate304Freshens (0.01s)
--- PASS: TestRevalidationOutcomes (0.05s)
--- PASS: TestStaleWhileRevalidate (0.01s)
--- PASS: TestStaleIfError (0.02s)
--- PASS: TestMustRevalidateNeverStale (0.02s)
ok  	github.com/edsuuu/borda/internal/engine	1.459s
```

### 6. Purge: passou

- Comando: `go test -race` nos testes de purge de `e2e`, `engine`, `admin` e `cmd/borda`
- Data: 2026-12-23 05:55
- Não testado: queda de energia depois do `200`

```
--- PASS: TestPurgeURLBothSchemes (0.11s)
--- PASS: TestPurgeEncodedURL (0.03s)
--- PASS: TestPurgeByTagAndPrefix (0.10s)
--- PASS: TestPurgeAuth (0.02s)
--- PASS: TestPurgeUnknownHost404 (0.01s)
--- PASS: TestPurgeDuringFlight (0.07s)
ok  	github.com/edsuuu/borda/internal/e2e	1.774s
--- PASS: TestPurgeFollowerOfOlderFlight (0.02s)
--- PASS: TestPurgeDuringRevalidation (0.02s)
--- PASS: TestPurgedObjectDoesNotCoverFailure (0.01s)
ok  	github.com/edsuuu/borda/internal/engine	1.227s
--- PASS: TestJournalWriteFailure (0.03s)
--- PASS: TestPurgeRequests (0.16s)
ok  	github.com/edsuuu/borda/internal/admin	1.527s
--- PASS: TestPurgeCommand (0.05s)
ok  	github.com/edsuuu/borda/cmd/borda	1.463s
```

### 7. Envenenamento de cache: passou

- Comando: `go test -race` na suíte adversarial
- Data: 2026-12-23 05:55

```
--- PASS: TestAdversarialUnkeyedHeaderNotCached (0.70s)
--- PASS: TestAdversarialUnknownHeaderNotShared (0.23s)
--- PASS: TestAdversarialHopByHopHeaderNotForwarded (0.07s)
--- PASS: TestAdversarialFatGetNotShared (0.06s)
--- PASS: TestAdversarialUnknownHostNotStored (0.02s)
--- PASS: TestAdversarialHostPortNotReflected (0.05s)
--- PASS: TestE2ENeverShared (0.34s)
--- PASS: TestVaryFirstRequestForwardsHeader (0.21s)
--- PASS: TestVaryCoversEveryUnknownHeader (0.03s)
--- PASS: TestOriginHeaderKeyed (0.07s)
--- PASS: TestSessionNeverShared (0.15s)
ok  	github.com/edsuuu/borda/internal/e2e	3.356s
--- PASS: TestCoalesceAuthorizationNotShared (0.04s)
ok  	github.com/edsuuu/borda/internal/engine	1.410s
--- PASS: TestTargetMatchesAdmit (0.00s)
ok  	github.com/edsuuu/borda/internal/guard	1.361s
--- PASS: TestKeyEqualsOriginTarget (0.01s)
--- PASS: TestOriginIsNeverChosenByTheTarget (0.00s)
ok  	github.com/edsuuu/borda/internal/origin	1.368s
--- PASS: TestDecideAuthorization (0.00s)
--- PASS: TestStorable (0.00s)
ok  	github.com/edsuuu/borda/internal/rfc9111	1.454s
```

### 8. SSRF: passou

- Comando: `go test -race` nos testes de origem, alvo e redirect, e `qa/ataques.py ssrf`
- Data: 2026-12-23 05:55

```
--- PASS: TestBlocked (0.00s)
--- PASS: TestDialControlRefusesUnreadableAddress (0.00s)
--- PASS: TestDialGuardAfterDNS (0.00s)
ok  	github.com/edsuuu/borda/internal/origin	1.310s
--- PASS: TestAdversarialOriginRedirectNotFollowed (0.04s)
--- PASS: TestAdversarialPrivateOrigin502 (0.04s)
--- PASS: TestE2EBlockedOrigin502 (0.03s)
--- PASS: TestPurgeUnknownHost404 (0.03s)
ok  	github.com/edsuuu/borda/internal/e2e	1.348s
--- PASS: TestGuardTargets (0.00s)
ok  	github.com/edsuuu/borda/internal/guard	1.332s
ok     origem por nome que resolve para loopback: status=502, Cache-Status='borda; fwd=miss', origem=0, bloqueadas=1
ok     CONNECT: ['HTTP/1.1 405 Method Not Allowed']
ok     alvo em forma absoluta: ['HTTP/1.1 400 Bad Request']
ok     a borda continua de pé depois de 'ssrf': pid ativo=True
```

### 9. Range e condicional do cliente: passou

- Comando: `go test -race` em `internal/e2e`
- Data: 2026-12-23 05:55

```
--- PASS: TestCachedNon200KeepsStatus (0.28s)
--- PASS: TestRangeAndConditionalFromCache (0.12s)
ok  	github.com/edsuuu/borda/internal/e2e	1.789s
```

### 10. TLS: passou

- Comando: `go test -race` em `internal/serve`, com Pebble no próprio processo
- Data: 2026-12-23 05:55
- Não testado: Let's Encrypt real e renovação, que pedem domínio e IP público

```
--- PASS: TestACMEIssuesWithPebble (1.16s)
--- PASS: TestTLSBySNI (0.06s)
--- PASS: TestHTTP2Negotiated (0.03s)
--- PASS: TestReloadSwapsCertificate (0.07s)
--- PASS: TestReloadInvalidKeepsOld (0.04s)
ok  	github.com/edsuuu/borda/internal/serve	2.761s
```

### 11. Métricas: passou

- Comando: `go test -race` em `internal/metrics` e `internal/e2e`
- Data: 2026-12-23 05:55

```
--- PASS: TestMetricsExposition (0.00s)
ok  	github.com/edsuuu/borda/internal/metrics	1.337s
--- PASS: TestMetricsMatchTraffic (0.05s)
ok  	github.com/edsuuu/borda/internal/e2e	1.404s
```

### 12. Vários nós: passou

- Comando: `./scripts/cluster-demo.sh` e `go test -race` em `internal/cluster`
- Data: 2026-12-23 05:55
- Não testado: nós em máquinas ou redes diferentes e partição de rede

```
compilando a borda...
30 requisições, alternando os 3 nós
origem=1
kill -9 no nó 2, dono do objeto, no meio de 200 requisições, e mais 30 aos outros dois
5xx=0 depois da queda
purge no nó 1 com o nó 2 fora
{"applied":["127.0.0.1:4153","127.0.0.1:4159"],"pending":["127.0.0.1:4156"]}
o nó 2 voltou com o conteúdo novo
purge no nó 2
{"applied":["127.0.0.1:4156","127.0.0.1:4153","127.0.0.1:4159"]}
purge visto em 3/3
POST no nó 3
POST invalidou em 3/3
{"applied":["127.0.0.1:4156","127.0.0.1:4153","127.0.0.1:4159"]}
kill -9 no nó 2, POST no nó 1, kill -9 no nó 1, e o nó 2 volta só com o nó 3 de pé
POST perdido pelo nó 2 chegou a ele pelo nó 3
OK
--- PASS: TestForwardOneFetch (0.18s)
--- PASS: TestForwardFallback (0.16s)
--- PASS: TestForwardKeepsScheme (0.16s)
--- PASS: TestPurgeBroadcast (0.37s)
--- PASS: TestRejoinCatchesUp (0.36s)
--- PASS: TestUnsafeMethodInvalidatesOwner (0.39s)
ok  	github.com/edsuuu/borda/internal/cluster	2.789s
```

### 13. Limite de disco: passou, conferido à mão

- Comando: `go test -race` em `internal/store` e `qa/ataques.py disco`
- Data: 2026-12-23 05:55

```
--- PASS: TestLRUEvictsOldest (2.55s)
--- PASS: TestImpossibleObjectEvictsNothing (0.00s)
--- PASS: TestConcurrentWritesRespectMaxSize (2.78s)
--- PASS: TestReopenWithSmallerLimit (0.01s)
ok  	github.com/edsuuu/borda/internal/store	6.887s
ok     200 MB em cache de 50 MB com 50 buscas simultâneas: respostas inteiras=200, maior tamanho visto em cache/=48.0 MB
FALHOU os mais recentes continuam em cache: 6 de 10 em hit
ok     a borda continua de pé depois de 'disco': pid ativo=True
```

O `FALHOU` acima é da prova, não da borda: ela conta como "mais recentes" os números de pedido mais altos, e com 50 conexões em ritmos diferentes alguns deles terminam bem antes do fim. Medida por fora, com a mesma divisão de trabalho, em 15 rodadas: maior tamanho do diretório, com o `purge.log`, 49,0 MB; os 10 últimos objetos a terminar em `hit` em 15 de 15; todo objeto ausente tinha terminado entre o 89º e o 150º lugar de 200, e só cabem 49.

### 14. Quedas: passou

- Comando: `go test -race` de queda e recarga, e `qa/ataques.py origem-fora`
- Data: 2026-12-23 05:56
- Não testado: queda de energia

```
--- PASS: TestKillDuringWrite (0.08s)
--- PASS: TestReloadSwapsSitesAndOrigins (0.03s)
ok  	github.com/edsuuu/borda/cmd/borda	1.502s
--- PASS: TestRecoverAfterCrash (0.05s)
ok  	github.com/edsuuu/borda/internal/store	1.215s
--- PASS: TestReloadInvalidKeepsOld (0.05s)
ok  	github.com/edsuuu/borda/internal/serve	1.360s
ok     origem fora, sem cópia: status=502, Cache-Status='borda; fwd=miss'
ok     origem fora, com cópia fresca: status=200, Cache-Status='borda; hit; ttl=599'
ok     a borda continua de pé depois de 'origem-fora': pid ativo=True
```

### 15. Desempenho mínimo: passou

- Comando: `./scripts/bench.sh`, com a máquina dividida com outros times
- Data: 2026-12-23 05:56
- Não testado: com a máquina livre

```
carga média antes: 12.11 em 8 núcleos
compilando...
objeto=10240 bytes conexões=50 tempo=10.004s
acertos=129391 falhas=0 buscas na origem=1
req/s=12934 p50=2.686666ms p99=18.772959ms máximo=81.129ms
bench: OK
```

### 16. Repositório: passou

- Comando: `./scripts/check-repo.sh`, mais vídeo e prints na página
- Data: 2026-12-23 05:56
- Não testado: os workflows no GitHub (CI, release e Pages) e a unidade systemd em Linux

```
ok  	github.com/edsuuu/borda/cmd/borda	1.582s
ok  	github.com/edsuuu/borda/internal/admin	1.467s
ok  	github.com/edsuuu/borda/internal/cluster	7.069s
ok  	github.com/edsuuu/borda/internal/config	1.531s
ok  	github.com/edsuuu/borda/internal/e2e	3.060s
?   	github.com/edsuuu/borda/internal/e2e/load	[no test files]
?   	github.com/edsuuu/borda/internal/e2e/nocache	[no test files]
ok  	github.com/edsuuu/borda/internal/engine	8.584s
ok  	github.com/edsuuu/borda/internal/guard	1.358s
ok  	github.com/edsuuu/borda/internal/metrics	1.343s
ok  	github.com/edsuuu/borda/internal/origin	1.388s
ok  	github.com/edsuuu/borda/internal/purge	10.559s
ok  	github.com/edsuuu/borda/internal/rfc9111	1.347s
ok  	github.com/edsuuu/borda/internal/serve	1.722s
ok  	github.com/edsuuu/borda/internal/store	7.755s
build linux/amd64
build linux/arm64
build darwin/arm64
repo OK
site/assets/demo.mp4: 44.800000 s, usado na página com os quatro prints
```

### 17. O resto passa direto: passou

- Comando: `go test -race` em `internal/e2e`
- Data: 2026-12-23 05:56

```
--- PASS: TestApiKeyPassesThrough (0.02s)
--- PASS: TestGzipOnlyOrigin (0.03s)
--- PASS: TestLastModifiedOnlyNotCached (0.01s)
ok  	github.com/edsuuu/borda/internal/e2e	1.470s
```

## Ataques manuais: falhou

Comando: `python3 qa/ataques.py borda host transfer-encoding idiomas inventados token`.

```
ok     Host b'site.test evil.test': ['HTTP/1.1 400 Bad Request: malformed Host header']
ok     Host b'site .test': ['HTTP/1.1 400 Bad Request: malformed Host header']
ok     Host b'site.test\tevil.test': ['HTTP/1.1 400 Bad Request: malformed Host header']
ok     Host b'site.test\r\nHost: evil.test': ['HTTP/1.1 400 Bad Request']
ok     nada chegou à origem: origem=0
ok     a borda continua de pé depois de 'host': pid ativo=True
ok     duas linhas Transfer-Encoding: ['HTTP/1.1 501 Not Implemented']
ok     chunked, chunked: ['HTTP/1.1 501 Not Implemented']
ok     identity e chunked: ['HTTP/1.1 501 Not Implemented']
ok     espaço antes dos dois-pontos: ['HTTP/1.1 400 Bad Request: invalid header name']
ok     nada chegou à origem: origem=0
ok     a origem recebe um enquadramento só: pedidos à origem com os dois cabeçalhos=0
FALHOU Content-Length junto de chunked: fecha a conexão depois de responder (RFC 9112 §6.1): respostas na mesma conexão=2, segundo pedido levado à origem=1
ok     a borda continua de pé depois de 'transfer-encoding': pid ativo=True
ok     10.000 variantes de Accept-Language: respostas com o próprio idioma=10000, objetos guardados=64, memória 13 -> 20 MB
ok     a borda continua de pé depois de 'idiomas': pid ativo=True
ok     10.000 cabeçalhos inventados: passagens diretas=10000, objetos=1, linhas em /metrics=54, memória 13 -> 19 MB, pedido limpo='borda; hit; ttl=596'
ok     a borda continua de pé depois de 'inventados': pid ativo=True
ok     purge com token errado em laço: status={401: 2000}, objeto depois='borda; hit; ttl=599', healthz=200, purges contados=0
ok     a borda continua de pé depois de 'token': pid ativo=True
```

## Conferência manual

Feita em 23/12/2026, das 05:41 às 06:00, por quem não escreveu o código, no commit `fb61675`. Substitui a conferência anterior, feita no `49dc812`; entre os dois não mudou código da borda, só documentação, página e provas.

### README seguido do zero

Clone novo em pasta temporária, com os blocos `sh` extraídos do próprio README e rodados sem alteração, menos a linha do `git clone`.

| Passo | Resultado | O que apareceu |
|---|---|---|
| 1. Compilar | passou, com ressalva | `go build` terminou sem erro. O clone saiu do repositório local: o GitHub não foi testado |
| 2 e 3. Origem, `borda.toml` e token | passou | origem em `127.0.0.1:4150`, arquivos criados |
| 4. `check` e `run` | passou | `configuração válida: borda.toml` |
| 5. Dois pedidos | passou | `fwd=miss; stored` e depois `hit; ttl=59` |
| Purge `--url`, `--tag`, `--prefix`, `--all` | passou | `{"applied":["local"]}` e o pedido seguinte volta a `fwd=miss; stored` |
| Purge pela API | passou | `401` sem token, `200` com token; no endereço público a rota não existe (`501` da origem de teste) |
| Tabela "Minha página não entra no cache" | passou | `HEAD` e `Range` sem cópia dão `fwd=miss`; `X-Api-Key` dá `fwd=bypass; detail="header:x-api-key"`; `DELETE` dá `fwd=bypass` |
| `Host` fora da configuração | passou | `421` |
| `SIGHUP` com arquivo quebrado e depois corrigido | passou | `configuração não recarregada; a anterior continua valendo` e depois `configuração recarregada` |
| `toml` mínimo de produção e `borda.example.toml` | passou | `borda check` aceita os dois |
| `borda cluster init` e `cert` | passou | os quatro arquivos descritos |
| Instalação à mão com systemd | não testado | não há Linux nesta máquina |

Onde travou: em nenhum passo.

### Conferência por fora dos critérios

Além das provas do projeto, um cliente e uma origem escritos só para esta conferência, contra o binário compilado pelo README, com TLS ligado.

| Critério | O que foi visto |
|---|---|
| 1 | `hit` com `Age`, uma busca na origem |
| 4 | 1000 pedidos, 200 por vez, a um objeto frio: uma busca, corpos inteiros |
| 5 | `304` renova; `stale-while-revalidate` com uma revalidação; `stale-if-error` com a origem fora; `must-revalidate` dá `504` |
| 6 | por URL, `401` sem token, `404` para host fora da configuração |
| 7 | itens (a) a (h), inclusive `//a//b`, `/a%2fb`, `/a;b=1` e `/a/..%2fb` chegando à origem byte a byte |
| 8 | `CONNECT` dá `405`, alvo absoluto dá `400`, redirect guardado e não seguido |
| 9 | `206` com os bytes certos, `304` e `404` do cache sem tocar a origem |
| 10 | HTTP/2 pelo `curl`; certificado trocado no `SIGHUP` com a conexão aberta respondendo |
| 12 | `http` e `https` da mesma URL são dois objetos; `cluster-demo.sh` rodado três vezes seguidas, `OK` nas três |
| 14 | `502` sem cópia; `kill -9` com o servidor parado de escrever e reinício com o objeto inteiro (a queda no meio da escrita é do `TestKillDuringWrite`) |
| 17 | itens (a), (b) e (c) |

### Rodadas do aceite.sh nesta conferência

| Hora | Resultado | Motivo do que falhou |
|---|---|---|
| 05:42 a 05:47 | 16/17 | critério 12: `porta 4155 já está em uso`, por outro processo de teste na mesma máquina. Repetido com as portas livres, passou |
| 05:52 a 05:57 | 16/17 | critério 13: defeito 1 abaixo |

Nenhuma rodada única do script deu 17/17 nesta conferência.

### Defeitos, para o dev

Nenhum reprova um dos 17 critérios.

**1. A prova do critério 13 reprova sem motivo, de vez em quando (média).**

- Passos: `python3 qa/ataques.py borda disco`, várias vezes, com a máquina ocupada.
- Esperado: sempre `ok`, porque a borda expulsa os objetos certos.
- Obtido: `FALHOU os mais recentes continuam em cache` em 2 de 7 rodadas (6 e 7 de 10).
- Causa: a função `disco` confere os pedidos de número 190 a 199, e não os últimos a terminar. Cada conexão recebe quatro objetos, e a mais rápida termina o dela antes das outras.
- Efeito: o `aceite.sh` sai com erro e o relatório acusa a borda.

**2. `Content-Length` junto de `Transfer-Encoding: chunked` não fecha a conexão (baixa).**

- Passos: `python3 qa/ataques.py borda transfer-encoding`.
- Esperado: uma resposta e conexão fechada (RFC 9112 §6.1).
- Obtido: duas respostas na mesma conexão, e o `GET /depois` chega à origem como pedido separado.
- Alcance: a origem não recebe enquadramento ambíguo, porque a borda reescreve o pedido. O risco existe só com um intermediário na frente que aceite os dois cabeçalhos e conte pelo `Content-Length`.
- Segue aberto desde a conferência anterior, que viu o mesmo no `net/http` do Go 1.27.5 sem a borda. Falta corrigir ou pôr nos limites do README.

**3. O teste do ACME não roda no CI (baixa).** `check-repo.sh`, o CI e a seção "Desenvolvimento" do README não usam `-tags acme`; só o `aceite.sh` usa. Segue aberto.

**4. O README omite três itens de "Fora da v1" (trivial).** Faltam regras de reescrita, TTL forçado por caminho e normalização de query. Segue aberto.

**5. O quadro do cluster na página é um resumo (trivial).** O texto diz "a saída de `scripts/cluster-demo.sh`", mas faltam as linhas em JSON e o trecho final do `POST` perdido. Os números batem com a execução.

### Vídeo, prints e página

- `site/assets/demo.mp4` (44,8 s, 1040x640) e os quatro prints existem, estão em `site/index.html` e mostram a borda rodando num terminal, com uma loja fictícia. Saem de `qa/cenas.sh`, que roda o binário num pty, e de `qa/capturar.mjs`. Não foram regravados, porque o código não mudou.
- A página foi aberta no Chrome sem janela em 375, 768 e 1440 px, nos dois temas: sem rolagem horizontal, com as quatro imagens carregadas e o vídeo tocando até o fim, a 16 vezes a velocidade. Aberta pelo arquivo, sem servidor.
- Em 375 px o texto dos prints do terminal fica pequeno demais para ler; tocar na imagem abre o arquivo inteiro.
- Não testado: a página no GitHub Pages e em Safari ou Firefox. O contraste não foi medido de novo.

### Critério 15: quatro medidas no mesmo dia

| Hora | req/s | p99 | Carga média, em 8 núcleos | Resultado |
|---|---|---|---|---|
| 04:58 | 8.319 | 67 ms | perto de 25 | reprovou |
| 05:28 | 15.720 | 19 ms | 19,8 | passou |
| 05:46 | 16.608 | 12 ms | 17,7 | passou |
| 05:56 | 12.934 | 19 ms | 12,1 | passou |

A primeira passou do limite de 50 ms com a máquina dividida com outros times. Com a máquina livre, não foi medido.
