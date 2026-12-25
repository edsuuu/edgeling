# edgeling: validação

Gerado por `./scripts/aceite.sh` em 2026-12-23 10:31, no commit b98dc37, go1.27.5 darwin/arm64, macOS 27.2.1.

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
- Data: 2026-12-23 10:26
- Não testado: o `git clone` do GitHub, porque o repositório não foi publicado

```
compilando o edgeling...

$ curl -i http://demo.test:4151/
HTTP/1.1 200 OK
Cache-Control: max-age=60
Cache-Status: edgeling; fwd=miss; stored
Content-Length: 15
Content-Type: text/plain; charset=utf-8
Date: Wed, 23 Dec 2026 13:26:06 GMT
Server: BaseHTTP/0.6 Python/3.9.6

olá da origem

$ curl -i http://demo.test:4151/
HTTP/1.1 200 OK
Accept-Ranges: bytes
Age: 2
Cache-Control: max-age=60
Cache-Status: edgeling; hit; ttl=57
Content-Length: 15
Content-Type: text/plain; charset=utf-8
Date: Wed, 23 Dec 2026 13:26:06 GMT
Server: BaseHTTP/0.6 Python/3.9.6

olá da origem

$ curl http://127.0.0.1:4152/metrics | grep edgeling_requests_total
edgeling_requests_total{site="demo.test",cache="hit"} 1
edgeling_requests_total{site="demo.test",cache="miss"} 1

OK: 1 miss, 1 hit, origem=1
```

### 2. RFC 9111 por suíte externa: passou

- Comando: `./scripts/cache-tests.sh` e `./scripts/cache-tests.sh --controle`
- Data: 2026-12-23 10:28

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

added 3 packages in 584ms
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
```

### 3. RFC 9111 por tabela: passou

- Comando: `go test -cover ./internal/rfc9111/`
- Data: 2026-12-23 10:28

```
ok  	github.com/edsuuu/edgeling/internal/rfc9111	0.213s	coverage: 99.6% of statements
```

### 4. Coalescência: passou

- Comando: `go test -race -run Coalesce ./internal/engine/` e `qa/ataques.py coalescencia`
- Data: 2026-12-23 10:28

```
    flight_test.go:72: 1000 clients, slowest first byte 50ms of 1.025s
--- PASS: TestCoalesceThousand (4.25s)
--- PASS: TestCoalesceUncacheableNotShared (0.06s)
--- PASS: TestCoalesceAlwaysRevalidated (0.03s)
--- PASS: TestCoalesceAuthorizationNotShared (0.07s)
--- PASS: TestCoalesceLeaderDisconnect (0.04s)
--- PASS: TestCoalesceVaryMismatch (0.04s)
--- PASS: TestCoalesceOriginFailureShared (0.02s)
ok  	github.com/edsuuu/edgeling/internal/engine	5.791s
ok     1000 pedidos simultâneos a um recurso frio: origem=1, corpos completos=1000
ok     seguidores recebem antes de o líder terminar: último primeiro byte em 0.51s, primeira resposta completa em 3.02s
ok     o edgeling continua de pé depois de 'coalescencia': pid ativo=True
```

### 5. Revalidação e stale: passou

- Comando: `go test -race` nos testes de revalidação de `internal/engine`
- Data: 2026-12-23 10:28

```
--- PASS: TestRevalidate304Freshens (0.02s)
--- PASS: TestRevalidationOutcomes (0.09s)
--- PASS: TestStaleWhileRevalidate (0.03s)
--- PASS: TestStaleIfError (0.03s)
--- PASS: TestMustRevalidateNeverStale (0.02s)
ok  	github.com/edsuuu/edgeling/internal/engine	1.318s
```

### 6. Purge: passou

- Comando: `go test -race` nos testes de purge de `e2e`, `engine`, `admin` e `cmd/edgeling`
- Data: 2026-12-23 10:28
- Não testado: queda de energia depois do `200`

```
--- PASS: TestPurgeURLBothSchemes (0.05s)
--- PASS: TestPurgeEncodedURL (0.02s)
--- PASS: TestPurgeByTagAndPrefix (0.05s)
--- PASS: TestPurgeAuth (0.02s)
--- PASS: TestPurgeUnknownHost404 (0.01s)
--- PASS: TestPurgeDuringFlight (0.04s)
ok  	github.com/edsuuu/edgeling/internal/e2e	1.570s
--- PASS: TestPurgeFollowerOfOlderFlight (0.02s)
--- PASS: TestPurgeDuringRevalidation (0.01s)
--- PASS: TestPurgedObjectDoesNotCoverFailure (0.01s)
ok  	github.com/edsuuu/edgeling/internal/engine	1.187s
--- PASS: TestJournalWriteFailure (0.02s)
--- PASS: TestPurgeRequests (0.15s)
ok  	github.com/edsuuu/edgeling/internal/admin	1.513s
--- PASS: TestPurgeCommand (0.04s)
ok  	github.com/edsuuu/edgeling/cmd/edgeling	1.407s
```

### 7. Envenenamento de cache: passou

- Comando: `go test -race` na suíte adversarial
- Data: 2026-12-23 10:28

```
--- PASS: TestAdversarialUnkeyedHeaderNotCached (0.29s)
--- PASS: TestAdversarialUnknownHeaderNotShared (0.05s)
--- PASS: TestAdversarialHopByHopHeaderNotForwarded (0.01s)
--- PASS: TestAdversarialFatGetNotShared (0.02s)
--- PASS: TestAdversarialUnknownHostNotStored (0.01s)
--- PASS: TestAdversarialHostPortNotReflected (0.01s)
--- PASS: TestE2ENeverShared (0.14s)
--- PASS: TestVaryFirstRequestForwardsHeader (0.04s)
--- PASS: TestVaryCoversEveryUnknownHeader (0.01s)
--- PASS: TestOriginHeaderKeyed (0.01s)
--- PASS: TestSessionNeverShared (0.05s)
ok  	github.com/edsuuu/edgeling/internal/e2e	2.014s
--- PASS: TestCoalesceAuthorizationNotShared (0.04s)
ok  	github.com/edsuuu/edgeling/internal/engine	1.333s
--- PASS: TestTargetMatchesAdmit (0.00s)
ok  	github.com/edsuuu/edgeling/internal/guard	1.283s
--- PASS: TestKeyEqualsOriginTarget (0.01s)
--- PASS: TestOriginIsNeverChosenByTheTarget (0.00s)
ok  	github.com/edsuuu/edgeling/internal/origin	1.492s
--- PASS: TestDecideAuthorization (0.00s)
--- PASS: TestStorable (0.00s)
ok  	github.com/edsuuu/edgeling/internal/rfc9111	1.233s
```

### 8. SSRF: passou

- Comando: `go test -race` nos testes de origem, alvo e redirect, e `qa/ataques.py ssrf`
- Data: 2026-12-23 10:28

```
--- PASS: TestBlocked (0.00s)
--- PASS: TestDialControlRefusesUnreadableAddress (0.00s)
--- PASS: TestDialGuardAfterDNS (0.00s)
ok  	github.com/edsuuu/edgeling/internal/origin	1.387s
--- PASS: TestAdversarialOriginRedirectNotFollowed (0.01s)
--- PASS: TestAdversarialPrivateOrigin502 (0.01s)
--- PASS: TestE2EBlockedOrigin502 (0.01s)
--- PASS: TestPurgeUnknownHost404 (0.01s)
ok  	github.com/edsuuu/edgeling/internal/e2e	1.346s
--- PASS: TestGuardTargets (0.00s)
ok  	github.com/edsuuu/edgeling/internal/guard	1.334s
ok     origem por nome que resolve para loopback: status=502, Cache-Status='edgeling; fwd=miss', origem=0, bloqueadas=1
ok     CONNECT: ['HTTP/1.1 405 Method Not Allowed']
ok     alvo em forma absoluta: ['HTTP/1.1 400 Bad Request']
ok     o edgeling continua de pé depois de 'ssrf': pid ativo=True
```

### 9. Range e condicional do cliente: passou

- Comando: `go test -race` em `internal/e2e`
- Data: 2026-12-23 10:28

```
--- PASS: TestCachedNon200KeepsStatus (0.13s)
--- PASS: TestRangeAndConditionalFromCache (0.03s)
ok  	github.com/edsuuu/edgeling/internal/e2e	1.512s
```

### 10. TLS: passou

- Comando: `go test -race` em `internal/serve`, com Pebble no próprio processo
- Data: 2026-12-23 10:29
- Não testado: Let's Encrypt real e renovação, que pedem domínio e IP público

```
--- PASS: TestACMEIssuesWithPebble (1.11s)
--- PASS: TestTLSBySNI (0.04s)
--- PASS: TestHTTP2Negotiated (0.01s)
--- PASS: TestReloadSwapsCertificate (0.04s)
--- PASS: TestReloadInvalidKeepsOld (0.03s)
ok  	github.com/edsuuu/edgeling/internal/serve	2.760s
```

### 11. Métricas: passou

- Comando: `go test -race` em `internal/metrics` e `internal/e2e`
- Data: 2026-12-23 10:29

```
--- PASS: TestMetricsExposition (0.00s)
ok  	github.com/edsuuu/edgeling/internal/metrics	1.226s
--- PASS: TestMetricsMatchTraffic (0.05s)
ok  	github.com/edsuuu/edgeling/internal/e2e	1.199s
```

### 12. Vários nós: passou

- Comando: `./scripts/cluster-demo.sh` e `go test -race` em `internal/cluster`
- Data: 2026-12-23 10:29
- Não testado: nós em máquinas ou redes diferentes e partição de rede

```
compilando o edgeling...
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
--- PASS: TestForwardOneFetch (0.34s)
--- PASS: TestForwardFallback (0.31s)
--- PASS: TestForwardKeepsScheme (0.31s)
--- PASS: TestPurgeBroadcast (0.48s)
--- PASS: TestRejoinCatchesUp (0.58s)
--- PASS: TestUnsafeMethodInvalidatesOwner (0.77s)
ok  	github.com/edsuuu/edgeling/internal/cluster	4.216s
```

### 13. Limite de disco: passou

- Comando: `go test -race` em `internal/store` e `qa/ataques.py disco`
- Data: 2026-12-23 10:29

```
--- PASS: TestLRUEvictsOldest (4.18s)
--- PASS: TestImpossibleObjectEvictsNothing (0.06s)
--- PASS: TestConcurrentWritesRespectMaxSize (3.19s)
--- PASS: TestReopenWithSmallerLimit (0.03s)
ok  	github.com/edsuuu/edgeling/internal/store	9.033s
ok     200 MB em cache de 50 MB com 50 buscas simultâneas: respostas inteiras=200, maior tamanho visto em cache/=48.8 MB
ok     os mais recentes continuam em cache: 10 dos 10 últimos guardados em hit, 198 guardados
ok     o edgeling continua de pé depois de 'disco': pid ativo=True
```

### 14. Quedas: passou

- Comando: `go test -race` de queda e recarga, e `qa/ataques.py origem-fora`
- Data: 2026-12-23 10:29
- Não testado: queda de energia

```
--- PASS: TestKillDuringWrite (0.12s)
--- PASS: TestReloadSwapsSitesAndOrigins (0.07s)
ok  	github.com/edsuuu/edgeling/cmd/edgeling	1.343s
--- PASS: TestRecoverAfterCrash (0.13s)
ok  	github.com/edsuuu/edgeling/internal/store	1.477s
--- PASS: TestReloadInvalidKeepsOld (0.04s)
ok  	github.com/edsuuu/edgeling/internal/serve	1.380s
ok     origem fora, sem cópia: status=502, Cache-Status='edgeling; fwd=miss'
ok     origem fora, com cópia fresca: status=200, Cache-Status='edgeling; hit; ttl=598'
ok     o edgeling continua de pé depois de 'origem-fora': pid ativo=True
```

### 15. Desempenho mínimo: passou

- Comando: `./scripts/bench.sh`, com a máquina dividida com outros times
- Data: 2026-12-23 10:29
- Não testado: com a máquina livre

```
carga média antes: 11.93 em 8 núcleos
compilando...
objeto=10240 bytes conexões=50 tempo=10.003s
acertos=139515 falhas=0 buscas na origem=1
req/s=13947 p50=2.384125ms p99=19.477333ms máximo=110.44575ms
bench: OK
```

### 16. Repositório: passou

- Comando: `./scripts/check-repo.sh`, mais vídeo e prints na página
- Data: 2026-12-23 10:30
- Não testado: os workflows no GitHub (CI, release e Pages) e a unidade systemd em Linux

```
ok  	github.com/edsuuu/edgeling/cmd/edgeling	1.660s
ok  	github.com/edsuuu/edgeling/internal/admin	1.515s
ok  	github.com/edsuuu/edgeling/internal/cluster	6.272s
ok  	github.com/edsuuu/edgeling/internal/config	1.349s
ok  	github.com/edsuuu/edgeling/internal/e2e	2.939s
?   	github.com/edsuuu/edgeling/internal/e2e/load	[no test files]
?   	github.com/edsuuu/edgeling/internal/e2e/nocache	[no test files]
ok  	github.com/edsuuu/edgeling/internal/engine	6.785s
ok  	github.com/edsuuu/edgeling/internal/guard	1.303s
ok  	github.com/edsuuu/edgeling/internal/metrics	1.523s
ok  	github.com/edsuuu/edgeling/internal/origin	1.381s
ok  	github.com/edsuuu/edgeling/internal/purge	7.370s
ok  	github.com/edsuuu/edgeling/internal/rfc9111	1.446s
ok  	github.com/edsuuu/edgeling/internal/serve	2.571s
ok  	github.com/edsuuu/edgeling/internal/store	5.378s
build linux/amd64
build linux/arm64
build darwin/arm64
repo OK
site/assets/demo.mp4: 44.600000 s, usado na página com os quatro prints
```

### 17. O resto passa direto: passou

- Comando: `go test -race` em `internal/e2e`
- Data: 2026-12-23 10:30

```
--- PASS: TestApiKeyPassesThrough (0.03s)
--- PASS: TestGzipOnlyOrigin (0.09s)
--- PASS: TestLastModifiedOnlyNotCached (0.01s)
ok  	github.com/edsuuu/edgeling/internal/e2e	1.332s
```

## Ataques manuais: ok

Comando: `python3 qa/ataques.py edgeling parado host transfer-encoding idiomas inventados token`.

```
ok     um cliente que não lê não prende os outros da mesma busca: status=200, recebidos=41943040 de 41943040, em 61s, origem=1, Cache-Status='edgeling; fwd=miss; collapsed'
ok     o edgeling continua de pé depois de 'parado': pid ativo=True
ok     Host b'site.test evil.test': ['HTTP/1.1 400 Bad Request: malformed Host header']
ok     Host b'site .test': ['HTTP/1.1 400 Bad Request: malformed Host header']
ok     Host b'site.test\tevil.test': ['HTTP/1.1 400 Bad Request: malformed Host header']
ok     Host b'site.test\r\nHost: evil.test': ['HTTP/1.1 400 Bad Request']
ok     nada chegou à origem: origem=0
ok     o edgeling continua de pé depois de 'host': pid ativo=True
ok     duas linhas Transfer-Encoding: ['HTTP/1.1 501 Not Implemented']
ok     chunked, chunked: ['HTTP/1.1 501 Not Implemented']
ok     identity e chunked: ['HTTP/1.1 501 Not Implemented']
ok     espaço antes dos dois-pontos: ['HTTP/1.1 400 Bad Request: invalid header name']
ok     nada chegou à origem: origem=0
ok     a origem recebe um enquadramento só: pedidos à origem com os dois cabeçalhos=0
ok     Content-Length junto de chunked: fecha a conexão depois de responder (RFC 9112 §6.1): respostas na mesma conexão=1, segundo pedido levado à origem=0
ok     o edgeling continua de pé depois de 'transfer-encoding': pid ativo=True
ok     10.000 variantes de Accept-Language: respostas com o próprio idioma=10000, objetos guardados=64, memória 13 -> 20 MB
ok     o edgeling continua de pé depois de 'idiomas': pid ativo=True
ok     10.000 cabeçalhos inventados: passagens diretas=10000, objetos=1, linhas em /metrics=54, memória 14 -> 19 MB, pedido limpo='edgeling; hit; ttl=595'
ok     o edgeling continua de pé depois de 'inventados': pid ativo=True
ok     purge com token errado em laço: status={401: 2000}, objeto depois='edgeling; hit; ttl=599', healthz=200, purges contados=0
ok     o edgeling continua de pé depois de 'token': pid ativo=True
```

## Conferência manual

Feita em 23/12/2026, das 06:28 às 06:55, por quem não escreveu o código, no commit `b001346`. Substitui a anterior, feita no `5c55dcd`, e confere as correções que entraram depois dela.

É anterior à troca de nome do projeto: comandos e saídas abaixo foram passados para o nome atual, sem rodar tudo de novo. O que foi refeito está em "Depois da troca de nome", no fim.

### README seguido do zero

Clone novo em pasta temporária, com os blocos do README rodados sem alteração, menos a linha do `git clone`.

| Passo | Resultado | O que apareceu |
|---|---|---|
| 1. Compilar | passou, com ressalva | `go build` sem erro. O clone saiu do repositório local: o GitHub não foi testado |
| 2 a 4. Origem, `edgeling.toml`, token, `check` e `run` | passou | `configuração válida: edgeling.toml` |
| 5. Dois pedidos | passou | `fwd=miss; stored` e depois `hit; ttl=59`, com uma busca na origem |
| Purge `--url`, `--tag`, `--prefix`, `--all` | passou | `{"applied":["local"]}`; `--url` e `--all` levam o pedido seguinte a `fwd=miss; stored` |
| Purge pela API | passou | `401` sem token, `200` com token, `404` para host desconhecido. No endereço público a rota não existe |
| Tabela "Minha página não entra no cache" | passou | `HEAD` e `Range` sem cópia, `X-Api-Key`, `DELETE`, `GET` com corpo e `no-store` como descrito |
| `Host` fora da configuração | passou | `421` |
| `SIGHUP` com arquivo quebrado e depois corrigido | passou | a anterior continua valendo; depois `configuração recarregada` |
| `toml` mínimo de produção, `edgeling.example.toml`, `cluster init` e `cert` | passou | aceitos por `edgeling check`; quatro arquivos criados |
| Instalação à mão com systemd | não testado | não há Linux nesta máquina |

Onde travou: em nenhum passo.

### Conferência por fora dos critérios

Origem e cliente escritos só para esta conferência, contra o binário compilado pelo README, com TLS ligado: 48 verificações, todas passaram.

| Critério | O que foi visto |
|---|---|
| 1 e 11 | `hit` com `Age`; 1 falta e 9 acertos contados como 1 e 9 |
| 4 | 1000 pedidos, 200 por vez, a um objeto frio: uma busca, corpos inteiros |
| 5 | `304` renova; `stale-while-revalidate` com uma revalidação; `stale-if-error` com `503` e com a origem fora; `must-revalidate` dá `504` |
| 6 | URL, tag nos dois cabeçalhos e prefixo; purge no meio de uma busca lenta: o pedido seguinte já traz o conteúdo novo |
| 7 | itens (a) a (h), com `//a//b`, `/a%2fb`, `/a;b=1` e `/a/..%2fb` chegando à origem byte a byte |
| 8 | nome que resolve para loopback dá `502` e conta na métrica; `CONNECT` dá `405`, alvo absoluto dá `400`, redirect não seguido |
| 9 | `206`, `304` e `404` do cache sem tocar a origem |
| 10 | HTTP/2 pelo `curl`; certificado trocado no `SIGHUP` com a conexão aberta respondendo |
| 14 | `kill -9` no meio da gravação de um objeto: reinício limpo, objeto buscado de novo e inteiro, os outros ainda em `hit` |
| 17 | itens (a), (b) e (c) |

Não testado por fora: rede privada, link-local, CGNAT e IPv4 mapeado do critério 8, e o `500` quando a gravação do purge falha. Esses ficam com os testes do projeto.

### Correções da conferência anterior

| Defeito | Agora |
|---|---|
| 1. Prova do critério 13 reprovava sem motivo | corrigido: `qa/ataques.py edgeling disco` deu 10 de 10 em cinco rodadas seguidas |
| 2. `Content-Length` com `chunked` não fechava a conexão | corrigido: uma resposta, conexão fechada, o segundo pedido não chega à origem. `POST` comum continua reaproveitando a conexão |
| 3. Teste do ACME fora do `check-repo.sh` | corrigido: roda com `-tags acme`. O CI no GitHub não foi testado |
| 4. Três itens de "Fora da v1" ausentes do README | corrigido |
| 5. Quadro do cluster na página era um resumo | corrigido: as 17 linhas são iguais às da execução de hoje |
| Cliente parado congelava os outros da mesma busca | corrigido: o outro cliente recebe os 40 MB em 61 s. Uma pausa de 70 s da origem não corta a resposta, em HTTP/1.1 nem em HTTP/2 |

### Rodadas do aceite.sh nesta conferência

| Hora | Resultado | Motivo do que falhou |
|---|---|---|
| 06:30 a 06:35 | 11/17 | critérios 4, 8, 10, 12, 13 e 14, todos com `address already in use`: outra sessão rodava as provas do edgeling nas mesmas portas |
| 06:42 a 06:48 | 17/17 | nenhum; é a que está no topo deste arquivo |

### Defeitos, para o dev

Nenhum reprova um dos 17 critérios.

**1. Porta ocupada vira "falhou" no relatório (baixa).**

- Passos: rodar `./scripts/aceite.sh` com outro processo em `127.0.0.1:4150` ou `4152`.
- Esperado: esperar a porta, como fazem os scripts que usam `scripts/lib.sh`, ou marcar "não testado".
- Obtido: `qa/ataques.py` e o teste do ACME saem na hora com `Address already in use`, e o critério aparece como `falhou`.

**2. O token do purge nasce legível por todos (baixa).**

- Passos: passo 3 do README, com o `umask` padrão `022`.
- Esperado: `admin.token` legível só pelo dono, ou um aviso do `edgeling check`.
- Obtido: permissão `0644`, sem aviso. Em servidor com outros usuários, qualquer um deles pode fazer purge.
- Corrigido: o README cria o arquivo com `umask 077`.

### Vídeo, prints e página

- `site/assets/demo.mp4` (44,8 s, 1040x640) e os quatro prints existem, estão em `site/index.html` e mostram o edgeling num terminal, com uma loja fictícia. Foram gravados antes das últimas correções. `qa/cenas.sh` rodado de novo no commit atual deu o mesmo texto nas quatro cenas, fora a data, então não foram regravados.
- Os números da primeira dobra foram medidos de novo com `docs/evidencias/design/medir.sh`: 130,5, 1,0, 129,3 e 128,6 ms. A página mostra 128,7, 0,9, 126,8 e 129,1.
- A página foi servida em `127.0.0.1` e aberta no Chrome sem janela em 375 e 1440 px, nos dois temas: sem rolagem horizontal, sem erro no console, quatro imagens carregadas e vídeo tocando até o fim, a 16 vezes a velocidade.
- Não testado: a página no GitHub Pages, em Safari ou Firefox, e o contraste.

### Critério 15: medidas do dia

| Hora | req/s | p99 | Carga média, em 8 núcleos | Resultado |
|---|---|---|---|---|
| 04:58 | 8.319 | 67 ms | perto de 25 | reprovou |
| 05:28 | 15.720 | 19 ms | 19,8 | passou |
| 05:46 | 16.608 | 12 ms | 17,7 | passou |
| 05:56 | 12.934 | 19 ms | 12,1 | passou |
| 06:18 | 24.925 | 9 ms | 5,8 | passou |
| 06:46 | 15.396 | 22 ms | 9,4 | passou |

A primeira passou do limite de 50 ms com a máquina dividida com outros times. Com a máquina livre, não foi medido.

### Depois da troca de nome

Feita em 23/12/2026 por quem fez a troca, e não por outra pessoa.

- `./scripts/aceite.sh` inteiro, com o resultado no topo deste arquivo. Ele roda os cinco comandos do job `test` do CI.
- `install.sh` com `DESTDIR` e um binário `linux/arm64` compilado na hora: baixou por `file://`, conferiu o SHA-256 e gravou o binário e a unidade nos caminhos novos. Não foi rodado em Linux nem como root.
- Prints e vídeo regravados com `qa/cenas.sh` e `qa/capturar.mjs`. Os quatro prints e um quadro a cada 2 s do vídeo (44,6 s) foram olhados, e nenhum mostra o nome anterior. O vídeo tocou até o fim no Chrome, a 16 vezes a velocidade.
- Página aberta no Chrome sem janela em 375, 768 e 1440 px, nos dois temas: sem rolagem horizontal e sem erro no console. As imagens estão em `docs/evidencias/design/`.
- Contraste calculado no navegador para todo texto da página e do design system: o menor é 8,1 no escuro. No claro é 3,95, no número grande do acerto, em que o mínimo AA é 3. Nenhum texto ficou abaixo do mínimo.
- O `Tab` percorre menu, botões e links com contorno de 2 px. Com movimento reduzido não há animação, e sem JavaScript a primeira dobra aparece inteira.
- Não testado: Safari, Firefox, leitor de tela, a página no GitHub Pages e os workflows no GitHub.

### Página em três navegadores

Feita em 23/12/2026 por quem corrigiu a página, e não por outra pessoa. Comando: `cd qa && npm test`, com `@playwright/test` 1.66.1, no macOS arm64.

| Navegador | Casos | Resultado |
|---|---|---|
| Chromium | 70 | 70 passaram |
| Firefox | 70 | 70 passaram |
| WebKit | 70 | 70 passaram |

- São 48 casos por navegador para `site/index.html` e `docs/design/design-system.html`: 320, 375, 768, 1024, 1440 e 1920 px, tema escuro e claro, com e sem movimento reduzido. Os outros 22 cobrem primeira dobra, Repetir, vídeo, `Tab`, sem JavaScript e a prova da conferência.
- Cada caso reprova rolagem lateral, texto cortado, sobreposto, coberto ou partido, alvo menor que 24 px, controle fora da tela, imagem quebrada, fonte que não carrega, erro no console, contraste abaixo de AA e movimento indevido.
- Prova da conferência: 12 estragos aplicados à página aberta, e cada um precisa sair com o nome dele. Numa cópia da pasta com um parágrafo cortado e outro sobreposto, os 6 casos rodados reprovaram, dois por navegador.
- A versão publicada antes desta correção reprovava: 5 px de rolagem lateral em 320 px, links do menu e "Lista completa de limites" com 18 px de altura, e o desenho da volta por cima do texto, que não podia ser selecionado. O WebKit mostrou também que a cor dos botões mudava com transição mesmo com movimento reduzido.
- Prints de 320, 375, 768 e 1440 px olhados nos dois temas, em `docs/evidencias/design/`. O teste não tinha acusado o "0,8 ms" em duas linhas a 320 px nem os prints de terminal ilegíveis no celular. Os dois foram corrigidos.
- `qa/capturar.mjs` rodado inteiro com as gravações existentes: os oito prints saíram idênticos aos da página, byte a byte. O vídeo publicado não mudou.
- Com Verdana no lugar da fonte do sistema, para imitar as letras largas do Linux, os casos de 320 px passaram nos três navegadores.
- O primeiro job `site` no Linux reprovou 3 de 210: a primeira dobra em 320 px, um por navegador. Com a DejaVu Sans, o defeito se repetiu no Mac com o mesmo número (577 px de 568). Corrigido, termina em 520 px, e os 27 casos de 320 px passaram.
- No commit `001b529`, o job `site` passou no Linux com 210 casos. A página publicada passou nos 42 casos de 375 e 1440 px, 14 por navegador, e os arquivos no ar são iguais aos de `site/`.
- Não testado: Safari do iPhone e Chrome do Android em aparelho; leitor de tela; a reprodução do vídeo até o fim nesta rodada.

## Página com as voltas na dobra (25/12/2026)

Feita por quem refez a página, e não por outra pessoa. Comando: `cd qa && npx playwright test --workers=1`, com `@playwright/test` 1.66.1, no macOS arm64.

| Navegador | Casos | Resultado |
|---|---|---|
| Chromium | 112 | 112 passaram |
| Firefox | 112 | 112 passaram |
| WebKit | 112 | 112 passaram |

- Os 336 casos passaram de novo numa cópia com Verdana no lugar da fonte do sistema, para imitar as letras largas do Linux. Nessa cópia, a folga exigida entre texto e trilho foi de 10 px, e não de 4.
- Casos novos: o acerto é a maior letra da dobra (220 px em 1440, 96 px em 375) e cabe nela nas seis larguras; cada volta tem o tamanho do tempo; o ponto sai do cliente, chega ao fim da volta e retorna; pausar, continuar e repetir; tema escuro por padrão e a escolha lembrada; copiar com e sem permissão; trilho e ponto com 3:1; alvo de 44 px até 640 px de largura.
- São 15 estragos na prova da conferência, e cada um saiu com o nome dele.
- A revisão achou um defeito que a primeira versão deste teste não via: de 641 a cerca de 700 px, a curva do trilho passava por cima do texto. A conferência nova percorre o contorno de cada volta e acusa linha de texto a menos de 4 px dele. No CSS anterior ela reprovou 641x900, 667x375 e 700x900. Com Verdana, acusou também 768x600.
- Além das seis larguras, cada página roda em 13 tamanhos intermediários, no escuro: 640, 641, 667x375, 700, 740x360, 767, 768x600, 844x390, 932x430, 999, 1000, 1180 e 1280 px.
- Primeira dobra olhada depois da correção: 320, 375, 768, 1440 e 1920 px, nos dois temas; 641, 667, 700, 740, 767, 768x600, 844, 932, 1000 e 1024 px, só no escuro. A página inteira foi olhada, em tamanho reduzido, em 320, 375 e 1920 px no claro e em 667, 700, 767 e 1440 px no escuro. As outras larguras foram só testadas. Prints em `docs/evidencias/design/`.
- Antes da correção, o meio do movimento foi olhado nos três navegadores (1440 e 375 px, no escuro). Depois dela, só no Chromium, em 1440 px.
- Em cinza e com o cinza invertido, ao lado das 17 dobras de 24/12, a página só lembra a versão anterior dela mesma, por causa das voltas.
- As conferências de texto e arquivo do `check-repo.sh` passaram. O `go vet` e os testes Go com `-race` também passaram. Os três builds cruzados não rodaram: o produto não mudou.
- Não testado: CI no Linux com esta página, Safari do iPhone, Chrome do Android e leitor de tela.
