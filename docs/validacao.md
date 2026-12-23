# borda: validação

Gerado por `./scripts/aceite.sh` em 2026-12-23 05:29, no commit 49dc812, go1.27.5 darwin/arm64, macOS 27.2.1.

Resultado: **17/17 passou**.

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
| 13 | Limite de disco | passou |
| 14 | Quedas | passou |
| 15 | Desempenho mínimo | passou |
| 16 | Repositório | passou |
| 17 | O resto passa direto | passou |

## Evidência por critério

### 1. Primeiro uso: passou

- Comando: `./scripts/demo.sh`, e o README seguido à mão (ver Conferência manual)
- Data: 2026-12-23 05:24
- Não testado: o `git clone` do GitHub, porque o repositório não foi publicado

```
compilando a borda...

$ curl -i http://demo.test:4151/
HTTP/1.1 200 OK
Cache-Control: max-age=60
Cache-Status: borda; fwd=miss; stored
Content-Length: 15
Content-Type: text/plain; charset=utf-8
Date: Wed, 23 Dec 2026 08:24:39 GMT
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
Date: Wed, 23 Dec 2026 08:24:39 GMT
Server: BaseHTTP/0.6 Python/3.9.6

olá da origem

$ curl http://127.0.0.1:4152/metrics | grep borda_requests_total
borda_requests_total{site="demo.test",cache="hit"} 1
borda_requests_total{site="demo.test",cache="miss"} 1

OK: 1 miss, 1 hit, origem=1
```

### 2. RFC 9111 por suíte externa: passou

- Comando: `./scripts/cache-tests.sh` e `./scripts/cache-tests.sh --controle`
- Data: 2026-12-23 05:27

```
baixando a suíte em 9cb2113...

added 3 packages in 821ms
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

added 3 packages in 878ms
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
- Data: 2026-12-23 05:27

```
ok  	github.com/edsuuu/borda/internal/rfc9111	0.304s	coverage: 99.6% of statements
```

### 4. Coalescência: passou

- Comando: `go test -race -run Coalesce ./internal/engine/` e `qa/ataques.py coalescencia`
- Data: 2026-12-23 05:27

```
    flight_test.go:68: 1000 clients, slowest first byte 50ms of 1.025s
--- PASS: TestCoalesceThousand (7.14s)
--- PASS: TestCoalesceUncacheableNotShared (0.17s)
--- PASS: TestCoalesceAlwaysRevalidated (0.04s)
--- PASS: TestCoalesceAuthorizationNotShared (0.01s)
--- PASS: TestCoalesceLeaderDisconnect (0.02s)
--- PASS: TestCoalesceVaryMismatch (0.01s)
--- PASS: TestCoalesceOriginFailureShared (0.01s)
ok  	github.com/edsuuu/borda/internal/engine	8.697s
ok     1000 pedidos simultâneos a um recurso frio: origem=1, corpos completos=1000
ok     seguidores recebem antes de o líder terminar: último primeiro byte em 0.51s, primeira resposta completa em 3.03s
ok     a borda continua de pé depois de 'coalescencia': pid ativo=True
```

### 5. Revalidação e stale: passou

- Comando: `go test -race` nos testes de revalidação de `internal/engine`
- Data: 2026-12-23 05:27

```
--- PASS: TestRevalidate304Freshens (0.02s)
--- PASS: TestRevalidationOutcomes (0.05s)
--- PASS: TestStaleWhileRevalidate (0.02s)
--- PASS: TestStaleIfError (0.03s)
--- PASS: TestMustRevalidateNeverStale (0.02s)
ok  	github.com/edsuuu/borda/internal/engine	1.502s
```

### 6. Purge: passou

- Comando: `go test -race` nos testes de purge de `e2e`, `engine`, `admin` e `cmd/borda`
- Data: 2026-12-23 05:27
- Não testado: queda de energia depois do `200`

```
--- PASS: TestPurgeURLBothSchemes (0.11s)
--- PASS: TestPurgeEncodedURL (0.02s)
--- PASS: TestPurgeByTagAndPrefix (0.07s)
--- PASS: TestPurgeAuth (0.02s)
--- PASS: TestPurgeUnknownHost404 (0.01s)
--- PASS: TestPurgeDuringFlight (0.06s)
ok  	github.com/edsuuu/borda/internal/e2e	1.691s
--- PASS: TestPurgeFollowerOfOlderFlight (0.03s)
--- PASS: TestPurgeDuringRevalidation (0.02s)
--- PASS: TestPurgedObjectDoesNotCoverFailure (0.02s)
ok  	github.com/edsuuu/borda/internal/engine	1.420s
--- PASS: TestJournalWriteFailure (0.03s)
--- PASS: TestPurgeRequests (0.18s)
ok  	github.com/edsuuu/borda/internal/admin	1.531s
--- PASS: TestPurgeCommand (0.06s)
ok  	github.com/edsuuu/borda/cmd/borda	1.375s
```

### 7. Envenenamento de cache: passou

- Comando: `go test -race` na suíte adversarial
- Data: 2026-12-23 05:27

```
--- PASS: TestAdversarialUnkeyedHeaderNotCached (0.20s)
--- PASS: TestAdversarialUnknownHeaderNotShared (0.06s)
--- PASS: TestAdversarialHopByHopHeaderNotForwarded (0.01s)
--- PASS: TestAdversarialFatGetNotShared (0.02s)
--- PASS: TestAdversarialUnknownHostNotStored (0.01s)
--- PASS: TestAdversarialHostPortNotReflected (0.01s)
--- PASS: TestE2ENeverShared (0.12s)
--- PASS: TestVaryFirstRequestForwardsHeader (0.04s)
--- PASS: TestVaryCoversEveryUnknownHeader (0.01s)
--- PASS: TestOriginHeaderKeyed (0.02s)
--- PASS: TestSessionNeverShared (0.05s)
ok  	github.com/edsuuu/borda/internal/e2e	1.979s
--- PASS: TestCoalesceAuthorizationNotShared (0.03s)
ok  	github.com/edsuuu/borda/internal/engine	1.186s
--- PASS: TestTargetMatchesAdmit (0.00s)
ok  	github.com/edsuuu/borda/internal/guard	1.242s
--- PASS: TestKeyEqualsOriginTarget (0.03s)
--- PASS: TestOriginIsNeverChosenByTheTarget (0.00s)
ok  	github.com/edsuuu/borda/internal/origin	1.306s
--- PASS: TestDecideAuthorization (0.00s)
--- PASS: TestStorable (0.00s)
ok  	github.com/edsuuu/borda/internal/rfc9111	1.423s
```

### 8. SSRF: passou

- Comando: `go test -race` nos testes de origem, alvo e redirect, e `qa/ataques.py ssrf`
- Data: 2026-12-23 05:27

```
--- PASS: TestBlocked (0.00s)
--- PASS: TestDialControlRefusesUnreadableAddress (0.00s)
--- PASS: TestDialGuardAfterDNS (0.01s)
ok  	github.com/edsuuu/borda/internal/origin	1.387s
--- PASS: TestAdversarialOriginRedirectNotFollowed (0.01s)
--- PASS: TestAdversarialPrivateOrigin502 (0.01s)
--- PASS: TestE2EBlockedOrigin502 (0.01s)
--- PASS: TestPurgeUnknownHost404 (0.02s)
ok  	github.com/edsuuu/borda/internal/e2e	1.425s
--- PASS: TestGuardTargets (0.00s)
ok  	github.com/edsuuu/borda/internal/guard	1.113s
ok     origem por nome que resolve para loopback: status=502, Cache-Status='borda; fwd=miss', origem=0, bloqueadas=1
ok     CONNECT: ['HTTP/1.1 405 Method Not Allowed']
ok     alvo em forma absoluta: ['HTTP/1.1 400 Bad Request']
ok     a borda continua de pé depois de 'ssrf': pid ativo=True
```

### 9. Range e condicional do cliente: passou

- Comando: `go test -race` em `internal/e2e`
- Data: 2026-12-23 05:27

```
--- PASS: TestCachedNon200KeepsStatus (0.05s)
--- PASS: TestRangeAndConditionalFromCache (0.02s)
ok  	github.com/edsuuu/borda/internal/e2e	1.502s
```

### 10. TLS: passou

- Comando: `go test -race` em `internal/serve`, com Pebble no próprio processo
- Data: 2026-12-23 05:27
- Não testado: Let's Encrypt real e renovação, que pedem domínio e IP público

```
--- PASS: TestACMEIssuesWithPebble (1.12s)
--- PASS: TestTLSBySNI (0.07s)
--- PASS: TestHTTP2Negotiated (0.03s)
--- PASS: TestReloadSwapsCertificate (0.03s)
--- PASS: TestReloadInvalidKeepsOld (0.03s)
ok  	github.com/edsuuu/borda/internal/serve	2.723s
```

### 11. Métricas: passou

- Comando: `go test -race` em `internal/metrics` e `internal/e2e`
- Data: 2026-12-23 05:27

```
--- PASS: TestMetricsExposition (0.00s)
ok  	github.com/edsuuu/borda/internal/metrics	1.363s
--- PASS: TestMetricsMatchTraffic (0.05s)
ok  	github.com/edsuuu/borda/internal/e2e	1.451s
```

### 12. Vários nós: passou

- Comando: `./scripts/cluster-demo.sh` e `go test -race` em `internal/cluster`
- Data: 2026-12-23 05:28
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
--- PASS: TestForwardOneFetch (0.20s)
--- PASS: TestForwardFallback (0.16s)
--- PASS: TestForwardKeepsScheme (0.16s)
--- PASS: TestPurgeBroadcast (0.20s)
--- PASS: TestRejoinCatchesUp (0.23s)
--- PASS: TestUnsafeMethodInvalidatesOwner (0.30s)
ok  	github.com/edsuuu/borda/internal/cluster	2.558s
```

### 13. Limite de disco: passou

- Comando: `go test -race` em `internal/store` e `qa/ataques.py disco`
- Data: 2026-12-23 05:28

```
--- PASS: TestLRUEvictsOldest (1.73s)
--- PASS: TestImpossibleObjectEvictsNothing (0.00s)
--- PASS: TestConcurrentWritesRespectMaxSize (4.48s)
--- PASS: TestReopenWithSmallerLimit (0.03s)
ok  	github.com/edsuuu/borda/internal/store	7.719s
ok     200 MB em cache de 50 MB com 50 buscas simultâneas: respostas inteiras=200, maior tamanho visto em cache/=49.0 MB
ok     os mais recentes continuam em cache: 10 de 10 em hit
ok     a borda continua de pé depois de 'disco': pid ativo=True
```

### 14. Quedas: passou

- Comando: `go test -race` de queda e recarga, e `qa/ataques.py origem-fora`
- Data: 2026-12-23 05:28
- Não testado: queda de energia

```
--- PASS: TestKillDuringWrite (0.08s)
--- PASS: TestReloadSwapsSitesAndOrigins (0.01s)
ok  	github.com/edsuuu/borda/cmd/borda	1.267s
--- PASS: TestRecoverAfterCrash (0.01s)
ok  	github.com/edsuuu/borda/internal/store	1.361s
--- PASS: TestReloadInvalidKeepsOld (0.05s)
ok  	github.com/edsuuu/borda/internal/serve	1.354s
ok     origem fora, sem cópia: status=502, Cache-Status='borda; fwd=miss'
ok     origem fora, com cópia fresca: status=200, Cache-Status='borda; hit; ttl=599'
ok     a borda continua de pé depois de 'origem-fora': pid ativo=True
```

### 15. Desempenho mínimo: passou

- Comando: `./scripts/bench.sh`, com a máquina dividida com outros times
- Data: 2026-12-23 05:28
- Não testado: com a máquina livre

```
carga média antes: 19.82 em 8 núcleos
compilando...
objeto=10240 bytes conexões=50 tempo=10.001s
acertos=157216 falhas=0 buscas na origem=1
req/s=15720 p50=2.025042ms p99=19.179292ms máximo=92.8585ms
bench: OK
```

### 16. Repositório: passou

- Comando: `./scripts/check-repo.sh`, mais vídeo e prints na página
- Data: 2026-12-23 05:29
- Não testado: os workflows no GitHub (CI, release e Pages) e a unidade systemd em Linux

```
ok  	github.com/edsuuu/borda/cmd/borda	1.608s
ok  	github.com/edsuuu/borda/internal/admin	1.295s
ok  	github.com/edsuuu/borda/internal/cluster	8.589s
ok  	github.com/edsuuu/borda/internal/config	1.515s
ok  	github.com/edsuuu/borda/internal/e2e	3.585s
?   	github.com/edsuuu/borda/internal/e2e/load	[no test files]
?   	github.com/edsuuu/borda/internal/e2e/nocache	[no test files]
ok  	github.com/edsuuu/borda/internal/engine	11.078s
ok  	github.com/edsuuu/borda/internal/guard	1.332s
ok  	github.com/edsuuu/borda/internal/metrics	1.403s
ok  	github.com/edsuuu/borda/internal/origin	1.395s
ok  	github.com/edsuuu/borda/internal/purge	11.821s
ok  	github.com/edsuuu/borda/internal/rfc9111	1.135s
ok  	github.com/edsuuu/borda/internal/serve	1.389s
ok  	github.com/edsuuu/borda/internal/store	10.379s
build linux/amd64
build linux/arm64
build darwin/arm64
repo OK
site/assets/demo.mp4: 45.000000 s, usado na página com os quatro prints
```

### 17. O resto passa direto: passou

- Comando: `go test -race` em `internal/e2e`
- Data: 2026-12-23 05:29

```
--- PASS: TestApiKeyPassesThrough (0.03s)
--- PASS: TestGzipOnlyOrigin (0.10s)
--- PASS: TestLastModifiedOnlyNotCached (0.03s)
ok  	github.com/edsuuu/borda/internal/e2e	1.321s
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
ok     10.000 cabeçalhos inventados: passagens diretas=10000, objetos=1, linhas em /metrics=54, memória 13 -> 19 MB, pedido limpo='borda; hit; ttl=594'
ok     a borda continua de pé depois de 'inventados': pid ativo=True
ok     purge com token errado em laço: status={401: 2000}, objeto depois='borda; hit; ttl=599', healthz=200, purges contados=0
ok     a borda continua de pé depois de 'token': pid ativo=True
```

## Conferência manual

Feita em 23/12/2026 por quem não escreveu o código, no commit `49dc812`.

### README seguido do zero

Cópia limpa em pasta temporária, com os blocos `sh` extraídos do próprio README e rodados sem alteração.

| Passo | Resultado | O que apareceu |
|---|---|---|
| 1. Compilar | passou, com ressalva | `go build` terminou sem erro. O `git clone` do GitHub não foi testado (repositório não publicado): a cópia saiu do repositório local |
| 2. Origem de teste | passou | subiu em `127.0.0.1:4150` |
| 3. `borda.toml` e token | passou | arquivos criados |
| 4. `check` e `run` | passou | `configuração válida: borda.toml` |
| 5. Dois pedidos | passou | `fwd=miss; stored` e depois `hit; ttl=59`; uma busca na origem |
| Purge `--url`, `--tag`, `--prefix`, `--all` | passou | `{"applied":["local"]}` e o pedido seguinte volta a `fwd=miss; stored` |
| Purge sem token, com token errado e pelo listener público | passou | `401`, `401` e `501` da própria origem de teste (a rota não existe na borda) |
| `SIGHUP` com arquivo quebrado | passou | `configuração não recarregada; a anterior continua valendo` |
| Tabela "Minha página não entra no cache" | passou | `HEAD` dá `fwd=miss`; `X-Api-Key` dá `fwd=bypass; detail="header:x-api-key"` |
| Trechos de "Em produção" e exemplo | passou | `borda check` aceita os dois `toml` do README e o `borda.example.toml` |
| `borda cluster init` e `cert` | passou | os quatro arquivos descritos |
| Instalação à mão com systemd | não testado | não há Linux nesta máquina |

Onde travou: em nenhum passo.

### Defeitos, para o dev

Nenhum reprova um dos 17 critérios.

**1. `Content-Length` junto de `Transfer-Encoding: chunked` não fecha a conexão (baixa).**

- Passos: `python3 qa/ataques.py borda transfer-encoding`. Na mão: um `POST` com os dois cabeçalhos, corpo `0\r\n\r\n` seguido de um `GET /depois` na mesma conexão.
- Esperado: uma resposta e conexão fechada (RFC 9112 §6.1: o servidor responde e fecha).
- Obtido: duas respostas na mesma conexão, e o `GET /depois` chega à origem como pedido separado.
- Alcance: a origem não recebe enquadramento ambíguo (a borda reescreve o pedido). O risco existe só com um intermediário na frente que aceite os dois cabeçalhos e conte pelo `Content-Length`.
- Origem do comportamento: o `net/http` do Go 1.27.5 faz o mesmo sem a borda. Se não houver correção barata, entra nos limites do README.

**2. O teste do ACME não roda no CI (baixa).**

- Passos: `go test -v ./internal/serve/ | grep ACME` não mostra nada; o arquivo tem `//go:build acme`.
- Esperado: a prova do critério 10 roda no CI, ou o README diz como rodar.
- Obtido: `check-repo.sh`, o CI e a seção "Desenvolvimento" do README não usam `-tags acme`. O `scripts/aceite.sh` usa.

**3. O README omite três itens de "Fora da v1" (trivial).**

- Passos: comparar "Limites conhecidos" do README com "Fora da v1" de `docs/objetivo.md`.
- Esperado: os mesmos itens.
- Obtido: faltam regras de reescrita, TTL forçado por caminho e normalização de query.

### Lista de limites

Conferida por leitura contra `docs/objetivo.md` e a página. Além do defeito 3, os itens batem. Nem todo limite foi provocado em execução.

### Vídeo, prints e página

- `qa/cenas.sh` roda o binário de verdade num pty; `qa/capturar.mjs` reproduz no Chrome headless. A tela do computador não foi gravada.
- A página foi aberta em 375, 768 e 1440 px, nos dois temas, servida em `127.0.0.1`: sem rolagem horizontal, sem erro no console e com o vídeo carregando. Prints em `docs/evidencias/design/`.
- Em 375 px o texto dos prints do terminal fica pequeno demais para ler na página; tocar na imagem abre o arquivo inteiro.
- Não testado: a página no GitHub Pages, em Safari ou Firefox, e a reprodução do vídeo até o fim no navegador.

### Critério 15: duas medidas no mesmo dia

A tabela acima traz só a última rodada. Na primeira, às 04:58, o bench reprovou: 8.319 req/s com p99 de 67 ms, acima dos 50 ms, com a carga média da máquina perto de 25. Na rodada de 05:28, com carga 19,8, deu 15.720 req/s com p99 de 19 ms. O p99 segue a carga dos outros times, como na tabela de `docs/decisoes.md`. Com a máquina livre, não foi medido.
