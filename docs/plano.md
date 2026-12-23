# edgeling: plano de implementação

> Para quem executa: use `superpowers:subagent-driven-development` ou `superpowers:executing-plans`, tarefa por tarefa, com teste primeiro. Leia antes `docs/objetivo.md` e `docs/arquitetura.md`: este plano parte deles e não repete o que está lá. Segunda versão do plano: o que mudou depois da revisão está em `docs/decisoes.md`.

**Objetivo:** um binário `edgeling` que serve sites por HTTPS com cache HTTP correto, purge, métricas e vários nós.

**Arquitetura:** núcleo puro (`rfc9111`, regra de validade do purge, HRW) cercado por camadas finas (disco, origem, listeners, cluster). O `engine` orquestra. Cada tarefa fecha um pacote ou um conjunto de pacotes que ninguém mais edita em paralelo.

**Stack:** Go 1.27.5, biblioteca padrão, `BurntSushi/toml` v1.6.0, `golang.org/x/crypto` v0.62.0. Teste: `testing/synctest`, `httptest`, `prometheus/common/expfmt`, Pebble v2.10.3, `http-tests/cache-tests` em `9cb2113` com `qa/cache-tests.patch`. Só em `qa/`, para prints e vídeo: `playwright-core` 1.66.1 e `@xterm/xterm` 6.0.0, com `package-lock.json`, usando o Google Chrome e o `ffmpeg` já instalados.

**Skills:** `ponytail`, `clean-code`, `clean-architecture`, `system-design`, `style-edsu` e as de Go já instaladas (`golang-code-style`, `golang-concurrency`, `golang-error-handling`, `golang-security`, `golang-testing`). Na página, `front-end-design-system`.

## Regras globais

- Esta máquina é dividida com outros times. A fila é o script `../programa/bin/vez` (caminho relativo à raiz do projeto), usado só nas provas deste plano, nunca dentro dos scripts do repositório.
- Build, teste e carga: `PESADO` nas provas abaixo quer dizer `python3 ../programa/bin/vez pesado 3 env GOMAXPROCS=2 GOFLAGS=-p=2`. Todo teste roda com `-race -count=1`. Servidor nunca roda atrás da fila.
- O que abre janela ou captura imagem roda atrás de `TELA`, que quer dizer `python3 ../programa/bin/vez tela 1`. Só a página do produto é capturada, em modo headless. Nada grava a tela do computador.
- Portas fixas só de 4150 a 4159, em `127.0.0.1`, vindas de variáveis com padrão nessa faixa: origem 4150; nó 1 em 4151 (público), 4152 (admin) e 4153 (cluster); nó 2 em 4154 a 4156; nó 3 em 4157 a 4159. Pebble usa 4150 e 4151, com o edgeling em 4152. Teste em Go usa `httptest` em `127.0.0.1:0` (porta dada pelo sistema, não colide).
- Script que sobe processo usa `scripts/lib.sh`: falha se a porta já estiver ocupada, guarda os PIDs que iniciou e encerra só esses na saída. Dois scripts de porta fixa não rodam ao mesmo tempo: `PORTAS` nas provas quer dizer `python3 ../programa/bin/vez edgelingportas 1`.
- Temporários só em pasta nova criada com `mktemp -d /tmp/edgeling-XXXXXX` (no macOS cai em `/private/tmp`; no CI Linux, em `/tmp`). Nunca usar nem apagar pasta que o script não criou.
- Git local: `git init` na T1. Commits pequenos, só com os arquivos da tarefa (`git commit -- <arquivos>`), ao fim de cada passo verde. Sem push, sem publicar, sem reescrever histórico.
- Nenhuma dependência além das citadas na stack, todas com versão travada. Sem `sudo`, sem instalar programa no sistema.
- Código e identificadores em inglês; README, mensagens ao operador e documentação em português.
- Tempo em teste é falso (`testing/synctest`). Nada de `time.Sleep` real para esperar estado.
- Simplificação consciente leva comentário `ponytail:` com o teto e a saída.
- Nada de segredo, dado pessoal real ou e-mail do dono em arquivo.
- O que não foi executado é escrito como não testado.

## Fluxo

T1 fio completo → (T2 política ∥ T4 segurança ∥ T6 TLS e instalação) → T3 motor → T5 purge e disco → T7 cluster → T8 repositório e página → T9 QA.

T3 só começa com T2, T4 e T6 fechadas. Na fase paralela, cada tarefa testa só os próprios pacotes; `internal/e2e` monta `engine`, `guard` e `origin` com `httptest` e não importa `serve` nem `cmd`, para a T6 não quebrar a compilação da T4. Só a T6 edita `go.mod` e `go.sum` nessa fase.

Resultado esperado no fim: os 17 critérios de `docs/objetivo.md` com comando e saída em `docs/validacao.md`.

## Cenários que o pedido não cita e o plano cobre

| Cenário | Onde |
|---|---|
| Purge chega com uma busca na origem em andamento | T5, carimbo de início da busca |
| Resposta não cacheável enfileirando clientes na coalescência | T3, hit-for-miss |
| Líder da coalescência desconecta | T3 |
| Origem corta a resposta no meio | T3 |
| Relógio recua e objeto antigo sobrevive ao purge | T5, carimbo monotônico |
| Origem em `127.0.0.1` (caso mais comum) contra o bloqueio de SSRF | T4, IP literal é intenção explícita |
| Origem escrita como `localhost` | T4 e T5, aviso no `edgeling check` e na subida |
| Cliente manda `no-cache` em massa | T3, revalidação coalescida e chave por site |
| `Vary` com valores infinitos | T3, teto de 64 variantes |
| API com `X-Api-Key` e resposta `private` | T1 e T3, passagem direta |
| Primeira requisição da URL já com `X-Inertia` ou `RSC` | T3, passagem direta grava a variante certa |
| Origem que só comprime com gzip, com e sem `Vary` | T3 e T4, `Accept-Encoding` em quatro valores |
| Origem reflete `Origin` no CORS sem `Vary` | T3, `Origin` sempre na chave |
| Site estático sem `Cache-Control` | T2, sem heurística |
| `POST` num nó, objeto guardado em outro | T7, invalidação por método entre nós |
| 50 downloads grandes ao mesmo tempo | T5, bytes em voo contam no limite |
| Queda de energia logo depois do purge | T5, `fsync` do diário |
| Nó volta depois de perder purges ou invalidações | T7, diário e contador de não entregues |
| ACME com vários nós atrás do mesmo nome | fora da v1, documentado em T6 e T8 |
| Disco cheio | T5 |

## Foco de revisão

Entradas que o objetivo implica e que quebram na mão de quem usa. Cada uma tem teste na tarefa dona.

1. Origem corta no meio do corpo: cliente percebe o corte, nada fica no cache. `TestEngineOriginAbortNotStored` (T3).
2. Líder lento ou que desconecta: seguidores recebem a resposta inteira. `TestCoalesceLeaderDisconnect` (T3).
3. Corpo sem `Content-Length` maior que `max_object_size`: entrega completa, não armazena, `tmp/` volta ao tamanho anterior. `TestEngineOversizeStreamNotStored` (T3).
4. Diretório de cache cheio ou sem permissão: resposta sai mesmo assim. `TestStoreWriteErrorServesPassThrough` (T5).
5. Relógio recua 1 hora entre a busca e o purge: o objeto fica inválido. `TestStampMonotonicUnderClockStepBack` (T5).
6. Chave fria e cabeçalho que a origem cita no `Vary`: a variante gravada é a do cabeçalho. `TestVaryFirstRequestForwardsHeader` (T3).
7. A suíte externa não pode passar sem testar: `scripts/cache-tests.sh --controle` (T3).

---

## T1. Fio de ponta a ponta

**Papel:** dev-back · **Modelo:** sonnet · **Effort:** high · **Depende:** nada

**Arquivos (criar):** `.gitignore`, `go.mod`, `cmd/edgeling/main.go`, `cmd/edgeling/run.go`, `internal/config/config.go`, `internal/config/config_test.go`, `internal/guard/guard.go`, `internal/origin/origin.go`, `internal/store/store.go`, `internal/store/store_test.go`, `internal/engine/engine.go`, `internal/metrics/metrics.go`, `internal/metrics/metrics_test.go`, `internal/admin/admin.go`, `internal/serve/serve.go`, `internal/e2e/e2e_test.go`, `scripts/lib.sh`, `scripts/demo.sh`, `edgeling.example.toml`, `qa/gravar.py`, `qa/player.html`, `qa/capturar.mjs`, `qa/package.json`, `qa/package-lock.json`.

**Resultado:** `git init` e `.gitignore` (binário, `qa/node_modules/`, `qa/tmp/`). `edgeling run -c edgeling.toml` com um site faz proxy de `GET`, armazena em disco respostas com `Cache-Control: max-age` e serve acerto com `Age` e `Cache-Status`. `/metrics` e `/healthz` no listener de admin. Aqui nascem as costuras que as próximas tarefas preenchem, com implementação mínima e sem stubs vazios:

- `guard.Admit` acha o site pelo `Host`, monta a chave e classifica os cabeçalhos pela tabela da arquitetura, devolvendo os desconhecidos em `Admission.Unknown`.
- `origin.NewRequest` copia a classe base mais os nomes recebidos em `extra`, e normaliza `Accept-Encoding`.
- O `engine` trata requisição com `Unknown` não vazio como bypass (a T3 refina para passagem direta com gravação), soma toda recusa em `edgeling_guard_rejected_total{reason}` a partir de `Admission.Reason` e converte `origin.ErrBlockedAddress` em `502` somando `edgeling_origin_blocked_total{site}`. Assim a T4 não precisa tocar no `engine`.
- `Meta.Stamp` é o relógio em nanossegundos.
- O caminho de prints e vídeo é provado já, com a saída da demo: `qa/gravar.py` roda um comando num pty e grava a saída com tempos (formato asciicast v2, só biblioteca padrão); `qa/player.html` mostra a gravação em xterm.js; `qa/capturar.mjs` abre a página no Chrome instalado (`playwright-core`, `channel: "chrome"`, headless, sem baixar navegador), avança a gravação em passos de 100 ms, fotografa cada passo e chama o `ffmpeg` do sistema para juntar em mp4. Se esse caminho não funcionar nesta máquina, a T1 para e registra o bloqueio em `docs/decisoes.md`, em vez de deixar para a T9.

**Interfaces que produz:**

```go
// config
type Config struct { Server Server; Cache Cache; TLS TLS; Sites []Site; Cluster Cluster }
type Site struct {
    Hosts []string; Origin, OriginHost, OriginCAFile, CertFile, KeyFile string
    AllowPrivateOrigin, IgnoreClientCacheControl, RedirectHTTP bool
    ForwardHeaders, DropHeaders []string
}
func Load(path string) (*Config, error)

// guard
type Verdict int // Cache, Bypass, Reject
type Admission struct { Site *config.Site; Verdict Verdict; Status int; Reason, Key string; Unknown []string }
func New(sites []config.Site) *Guard
func (g *Guard) Swap(sites []config.Site)
func (g *Guard) Admit(r *http.Request) Admission
func NormalizeHost(h string) string // minúsculas, sem porta, sem ponto final; o purge por URL usa a mesma

// origin
var ErrBlockedAddress = errors.New("origin address blocked")
func NewTransport(site config.Site) (http.RoundTripper, error) // DisableCompression: true
func NewRequest(ctx context.Context, in *http.Request, site *config.Site, extra []string) (*http.Request, error)
func NormalizeAcceptEncoding(v string) string // "br, gzip" | "br" | "gzip" | "identity"

// store
type Meta struct {
    Primary, Variant string; Status int; Header http.Header
    VaryNames, Tags []string; RequestTime, ResponseTime time.Time
    Stamp uint64; Size int64
}
func Open(dir string, maxBytes int64) (*Store, error)
func (s *Store) VaryNames(primary string) ([]string, bool)
func (s *Store) Get(variant string) (Meta, *os.File, bool)
func (s *Store) Begin(m Meta) (*Writer, error) // Writer: Write, Commit() error, Abort()
func (s *Store) Stats() (objects int, bytes int64)

// engine
type FetchFunc func(site *config.Site, req *http.Request) (*http.Response, error)
func New(st *store.Store, g *guard.Guard, m *metrics.Registry, fetch FetchFunc) *Engine
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request)

// metrics
func New() *Registry
func (r *Registry) Counter(name, help string, labels ...string) *Counter   // Inc(values ...string), Add
func (r *Registry) Gauge(name, help string, labels ...string) *Gauge       // Set
func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) *Histogram // Observe
func (r *Registry) WriteTo(w io.Writer) (int64, error)

// serve
func Run(ctx context.Context, cfg *config.Config, public, admin, cluster http.Handler, reload func() (*config.Config, error)) error
```

**Testes que provam:**
- `TestE2EMissThenHit`: duas requisições; a segunda traz `Cache-Status: edgeling; hit` e `Age`; contador da origem igual a 1.
- `TestE2EUnknownHost421`: `Host` fora da configuração responde `421` e soma em `edgeling_guard_rejected_total`.
- `TestE2EUnknownHeaderBypass`: `GET` com `X-Api-Key` e resposta `max-age=60`: a origem recebe o cabeçalho, duas requisições geram duas buscas, `Cache-Status` traz `fwd=bypass` e `detail="header:x-api-key"`.
- `TestE2EBlockedOrigin502`: `FetchFunc` devolve `ErrBlockedAddress`; resposta `502` e `edgeling_origin_blocked_total` igual a 1.
- `TestStoreBeginCommitGet`: `.meta` e `.body` existem só depois do `Commit`; `Abort` não deixa nada.
- `TestMetricsExposition`: a saída passa no parser `expfmt`.
- `TestMetricsMatchTraffic`: 10 requisições ao mesmo recurso; `edgeling_requests_total{cache="miss"}` é 1 e `{cache="hit"}` é 9.
- `TestConfigRejects`: site sem `hosts`, origem sem esquema, host repetido em dois sites e `forward_headers` ou `drop_headers` com nome da classe base ou da classe que nunca segue dão erro com o nome do campo.

**Prova:** `PESADO sh -c 'go vet ./... && go test -race -count=1 ./...' && PORTAS ./scripts/demo.sh && (cd qa && npm ci) && D=$(mktemp -d /tmp/edgeling-XXXXXX) && PORTAS python3 qa/gravar.py "$D/demo.cast" -- ./scripts/demo.sh && TELA node qa/capturar.mjs "$D/demo.cast" "$D/demo.mp4" && ffprobe -v error -show_entries format=duration "$D/demo.mp4"`
Esperado: `ok` em todos os pacotes; última linha da demo `OK: 1 miss, 1 hit, origem=1`; duração do mp4 maior que zero; `git log --oneline` com os commits da tarefa.

---

## T2. Política RFC 9111 pura

**Papel:** dev-back · **Modelo:** opus · **Effort:** high · **Depende:** T1 (paralela a T4 e T6)

**Arquivos (criar):** `internal/rfc9111/directives.go`, `storable.go`, `freshness.go`, `decide.go`, `validate.go`, `vary.go`, `invalidate.go` e um `_test.go` para cada.

**Resultado:** todas as regras de "Política de cache" da arquitetura como funções puras. Nenhuma importa `os`, `net` ou `time.Now`. Não há frescor heurístico: sem `s-maxage`, `max-age` ou `Expires` válidos, `Storable` recusa.

**Interfaces que produz:**

```go
type Directives struct {
    NoStore, NoCache, Private, Public, MustRevalidate, ProxyRevalidate, MustUnderstand, OnlyIfCached bool
    MaxAge, SMaxAge, MaxStale, MinFresh, StaleWhileRevalidate, StaleIfError time.Duration
    HasMaxAge, HasSMaxAge, HasMaxStale, MaxStaleAny, Invalid bool
}
func ParseCacheControl(h http.Header) Directives

type Stored struct { Status int; Header http.Header; RequestTime, ResponseTime time.Time }

func Storable(req *http.Request, status int, resp http.Header) (ok bool, reason string)
func FreshnessLifetime(status int, resp http.Header) (d time.Duration, ok bool) // ok=false: sem frescor explícito
func CurrentAge(s Stored, now time.Time) time.Duration

type Action int // Serve, Revalidate, ServeStaleRevalidate, Miss, GatewayTimeout
type Verdict struct { Action Action; StaleIfErrorUntil time.Time; TTL time.Duration }
func Decide(req http.Header, honorClient bool, s Stored, now time.Time) Verdict

func Conditional(s Stored) http.Header                  // If-None-Match, If-Modified-Since
func Freshen(stored, notModified http.Header) (header http.Header, ok bool) // ok=false: 304 de outra representação, refazer sem condicional
func VaryNames(resp http.Header) (names []string, star bool) // inclui accept-encoding quando há Content-Encoding
func VariantKey(primary string, names []string, sent http.Header) string // sent: cabeçalhos da requisição montada para a origem
func Tags(resp http.Header) []string                    // Surrogate-Key + Cache-Tag, até 64
func InvalidationTargets(method, primary string, status int, resp http.Header) []string // primary: Admission.Key; devolve chaves em http e https
```

**Testes que provam (tabelas, uma linha por caso, com o parágrafo da RFC no nome):**
- `TestStorable`: sem frescor explícito (só `Last-Modified`, só `ETag`, `public` sozinho), `no-store`, `private`, `Vary: *`, `206`, `Set-Cookie`, `Authorization` com e sem `public`/`s-maxage`/`must-revalidate`, `POST`.
- `TestFreshnessLifetime`: precedência `s-maxage` > `max-age` > `Expires`; `Expires: 0`; diretiva duplicada; `max-age=9999999999` vira 2³¹; só `Last-Modified` devolve `ok=false`; status ≥ 400 tem teto de 60 s.
- `TestCurrentAge`: os quatro exemplos do §4.2.3 e `Date` no futuro (idade zero, não negativa).
- `TestDecide`: fresco; expirado com validador; `no-cache` na resposta; `no-cache`, `max-age=0`, `min-fresh`, `max-stale` e `only-if-cached` do cliente; `honorClient=false` ignora todos; `must-revalidate`, `proxy-revalidate` e `s-maxage` proíbem antigo, inclusive `s-maxage=60, stale-while-revalidate=300`; janelas de `stale-while-revalidate` e `stale-if-error` com `max-age`.
- `TestFreshen`: `304` troca cabeçalhos, preserva `Content-Length` e não aceita `Content-Encoding` novo.
- `TestVaryNames`: `Vary: *`; nomes repetidos e em maiúsculas; `Content-Encoding: gzip` sem `Vary` devolve `accept-encoding`.
- `TestVariantKey`: ordem dos nomes não muda a chave; maiúsculas no nome não mudam; cabeçalho ausente e cabeçalho vazio dão a mesma chave.
- `TestInvalidationTargets`: `Location` de outro host fica de fora; `PATCH` conta como inseguro.

**Prova:** `PESADO go test -race -count=1 -cover ./internal/rfc9111/`
Esperado: `ok` e `coverage: ` ≥ 90%.

---

## T4. Segurança: admissão, cabeçalhos, chave e origem

**Papel:** dev-back · **Modelo:** opus · **Effort:** high · **Depende:** T1 (paralela a T2 e T6)

**Arquivos:** modificar `internal/guard/guard.go`, `internal/origin/origin.go`; criar `internal/guard/guard_test.go`, `internal/origin/dial.go`, `internal/origin/dial_test.go`, `internal/origin/request_test.go`, `internal/e2e/adversarial_test.go`. Não toca em `engine`, `serve` nem `cmd`.

**Resultado:** a tabela de "Cabeçalhos da requisição" e as seções "Envenenamento de cache" (itens 1, 2, 3, 5, 6, 7) e "SSRF" (itens 1, 2, 3, 7) da arquitetura implementadas e atacadas por teste. Assinaturas de T1 não mudam.

**Interfaces que produz:**

```go
func blocked(addr netip.Addr) bool                                   // faixas da arquitetura, depois de Unmap()
func dialControl(allowPrivate bool) func(network, address string, c syscall.RawConn) error
func ResolveWarning(ctx context.Context, site config.Site, lookup func(context.Context, string) ([]netip.Addr, error)) string
// "" quando está tudo certo; senão a frase para o operador, citando allow_private_origin. A T5 liga no check e na subida.
```

**Testes que provam:**
- `TestBlocked`: cada faixa da lista, mais `::ffff:10.0.0.1` e `64:ff9b::7f00:1`; `8.8.8.8` e `2606:4700::1` passam.
- `TestDialGuardAfterDNS`: resolvedor falso devolve `127.0.0.1` para `origem.test`; a conexão falha com `ErrBlockedAddress`. Com `allow_private_origin` passa. Com origem escrita como `127.0.0.1` passa.
- `TestResolveWarning`: `http://localhost:3000` gera aviso com `allow_private_origin`; `http://127.0.0.1:3000` e nome público não geram; com `allow_private_origin = true` não gera.
- `TestOriginRedirectNotFollowed`: `302` da origem chega ao cliente como `302`; o destino nunca recebe requisição.
- `TestHeaderClasses`: tabela com um nome de cada classe, mais maiúsculas e minúsculas, `Sec-Fetch-Site` (base), `Sec-CH-UA` (descartável), `X-Api-Key` (desconhecido), nome em `forward_headers` (chaveado) e nome em `drop_headers` (descartável).
- `TestRequestBuild`: de 14 cabeçalhos enviados (`X-Forwarded-Host`, `X-Original-URL`, `X-Rewrite-URL`, `X-HTTP-Method-Override`, `Forwarded`, `If-None-Match`, `Sec-CH-UA`, `DNT` e os da classe base), a origem recebe só a classe base e `Origin`; `X-Forwarded-For`, `X-Forwarded-Proto` e `X-Forwarded-Host` são os escritos pelo edgeling; os nomes passados em `extra` seguem.
- `TestNormalizeAcceptEncoding`: `gzip, deflate, br` vira `br, gzip`; `gzip` vira `gzip`; `br;q=0, gzip` vira `gzip`; vazio e `deflate` viram `identity`.
- `TestTransportNoAutoGzip`: origem que registra o `Accept-Encoding` recebido; requisição com `identity` chega como `identity`, e o corpo gzip da origem não é descomprimido pelo transporte.
- `TestGuardHostNormalization`: `EXEMPLO.com:443.` acha o site; `exemplo.com.evil.test` não.
- `TestGuardTargets`: alvo absoluto para outro host, `CONNECT`, `TRACE`, caminho com byte de controle ou `\` são recusados; cabeçalho `Edgeling-*` do público é removido.
- `TestGuardFatGetBypass`: `GET` com `Content-Length: 5` tem veredito `Bypass`.
- `TestKeyEqualsOriginTarget`: para `//a`, `/a%2fb`, `/a;x=1`, `/a/..%2fb`, `/a?b=1&a=2`, a chave termina com os mesmos bytes que a origem recebeu.
- `TestAdversarialUnkeyedHeaderNotCached` (e2e): a origem reflete `X-Forwarded-Host` no corpo; atacante envia o cabeçalho; a vítima recebe corpo sem o valor.
- `TestAdversarialUnknownHeaderNotShared` (e2e): a origem reflete `X-Evil` no corpo com `max-age=60`; atacante envia `X-Evil`; a vítima, sem o cabeçalho, recebe corpo sem o valor.

**Prova:** `PESADO sh -c "go test -race -count=1 ./internal/guard/ ./internal/origin/ && go test -race -count=1 -run Adversarial ./internal/e2e/"`
Esperado: `ok` em tudo.

---

## T6. TLS, recarga e instalação

**Papel:** dev-back · **Modelo:** sonnet · **Effort:** medium · **Depende:** T1 (paralela a T2 e T4)

**Arquivos:** modificar `internal/serve/serve.go`, `cmd/edgeling/main.go`, `cmd/edgeling/run.go`, `go.mod`, `go.sum`; criar `internal/serve/tls.go`, `internal/serve/tls_test.go`, `internal/serve/acme_test.go` (tag `acme`), `cmd/edgeling/check.go`, `deploy/edgeling.service`, `deploy/install.sh`.

**Resultado:** HTTPS com certificado por site (`GetCertificate` por SNI), HTTP/2, TLS mínimo 1.2. `SIGHUP` relê configuração e certificados e troca por ponteiro atômico; erro mantém o anterior. `SIGTERM` espera até 30 s. ACME por `autocert` com `HostPolicy` restrito aos hosts configurados, só em nó único. `redirect_http` por site. `edgeling check -c` valida o arquivo. Unidade systemd com `CAP_NET_BIND_SERVICE`, `CacheDirectory=edgeling`, `ProtectSystem=strict`, `NoNewPrivileges=yes`. `install.sh` baixa o binário da release, confere o SHA-256 e instala a unidade.

**Testes que provam:**
- `TestTLSBySNI`: dois sites, dois certificados; cada nome recebe o seu; nome desconhecido falha no handshake.
- `TestHTTP2Negotiated`: `resp.ProtoMajor == 2`.
- `TestReloadSwapsCertificate`: conexão aberta continua; conexão nova vê o certificado novo.
- `TestReloadInvalidKeepsOld`: TOML quebrado no `SIGHUP`; o serviço continua respondendo com a configuração anterior e registra o erro.
- `TestGracefulShutdown`: resposta lenta em curso termina; nova conexão é recusada.
- `TestACMEHostPolicy`: SNI fora da configuração não dispara emissão.
- `TestACMEIssuesWithPebble` (tag `acme`): sobe Pebble em 4150 e 4151, o edgeling em 4152, emite e serve o certificado. Falha com mensagem clara se alguma porta estiver ocupada.

**Prova:** `PESADO go test -race -count=1 ./internal/serve/ && PORTAS PESADO go test -count=1 -tags acme -run ACME ./internal/serve/ && sh -n deploy/install.sh`
Esperado: `ok`. A unidade systemd não roda nesta máquina: fica provada pelo job `install-smoke` do CI (T8) e registrada como não testada localmente.

---

## T3. Motor: coalescência, passagem direta, revalidação, antigo, variantes e Range

**Papel:** dev-back · **Modelo:** opus · **Effort:** xhigh · **Depende:** T2, T4, T6

**Arquivos:** modificar `internal/engine/engine.go`, `internal/store/store.go`; criar `internal/engine/flight.go`, `internal/engine/flight_test.go`, `internal/engine/engine_test.go`, `internal/store/tail.go`, `internal/e2e/rfc_test.go`, `internal/e2e/headers_test.go`, `internal/e2e/nocache/main.go`, `scripts/cache-tests.sh`, `qa/cache-tests.patch`, `qa/cache-tests-classifica.mjs`, `qa/cache-tests-esperado.json`.

**Resultado:** o `engine` passa a decidir tudo por `rfc9111`. Voos com streaming, hit-for-miss de 10 s, revalidação com `304`, antigo por `stale-while-revalidate` e `stale-if-error`, variantes com teto de 64, bypass por `httputil.ReverseProxy`, `Via` na requisição à origem. E os pontos que a revisão cobrou:

- **Passagem direta** no lugar do bypass da T1 para cabeçalho desconhecido: sem leitura do cache, sem voo, com gravação só quando o `Vary` da resposta cita todos os desconhecidos enviados.
- **Regra do `Vary`:** resposta cujo `Vary` cita cabeçalho que o cliente enviou e que não foi repassado não é entregue nem armazenada; os nomes são registrados e a busca é refeita uma vez.
- **Chave da variante** sobre a requisição montada para a origem, com `Origin` e `forward_headers` sempre incluídos.
- **Acerto:** `http.ServeContent` só para status `200`; os demais saem com o status guardado.
- **Invalidação por método:** `Invalidate` apaga as variantes da URL nos dois esquemas e marca as buscas em voo dela; roda antes de a resposta da escrita sair.

**Interfaces:**
- Consome: tudo de T2; `origin.NewRequest(ctx, in, site, extra)` recebendo os nomes do `Vary` conhecido, `forward_headers`, `Origin` e, na passagem direta, os desconhecidos.
- Produz:

```go
func (w *Writer) NewReader() (body io.ReadCloser, ok bool) // acompanha o arquivo em escrita; EOF só depois de Commit; ok=false: a escrita já terminou
func (w *Writer) Relay(p []byte) error                   // depois do limite: entrega pela memória a quem já lê, sem gravar
func (w *Writer) Discard()                               // a escrita segue, mas não vira objeto
func (s *Store) UpdateMeta(variant string, m Meta) error // regrava só o .meta; ErrReplaced se o corpo já é outro
func (s *Store) LearnVary(primary string, names []string)
func (s *Store) Delete(variant string)
func (s *Store) DeletePrimary(primary string)
func (s *Store) Clear()

func (e *Engine) Invalidate(primaries ...string) // apaga do store e marca os voos dessas URLs
func (e *Engine) InvalidateAll()                 // purge total local: Clear e marca todos os voos, sem diário
func (e *Engine) OnInvalidate(f func(primaries []string)) // a T7 liga aqui o envio aos outros nós; chamado antes de responder
```

**`scripts/cache-tests.sh`:** cria `D=$(mktemp -d /tmp/edgeling-XXXXXX)`, clona `http-tests/cache-tests` em `9cb2113` dentro de `D`, aplica `qa/cache-tests.patch` com `git apply` (falha se não aplicar), roda `npm ci` com o `package-lock.json` de `qa/` (a suíte não traz um), sobe o servidor da suíte em 4150, sobe o edgeling em `127.0.0.1:4151` com origem `http://127.0.0.1:4150` (IP literal) e cache em `D`, roda o `cli.mjs` da suíte com `npm_config_base=http://127.0.0.1:4151` e chama `node qa/cache-tests-classifica.mjs "$D/cache-tests" "$D/resultado.json" qa/cache-tests-esperado.json`. Usa `scripts/lib.sh`: falha se 4150 ou 4151 estiver ocupada e encerra só o que iniciou.

- **O patch** (poucas linhas, conferido contra o código em `9cb2113`): em `test-engine/client/fetching.mjs`, os três `init.headers.push` de `Test-Name`, `Test-ID` e `Req-Num` viram um `User-Agent` que carrega o id do teste e o número da requisição; em `test-engine/server/handle-test.mjs`, as duas leituras de `request.headers['req-num']` passam a ler esse número do `User-Agent`; em `test-engine/server/server.mjs`, `server.listen(port)` vira `server.listen(port, '127.0.0.1')`; em `test-engine/client/test.mjs`, os testes de resposta `1xx` usam o `fetch` do mesmo `undici` de onde vem o `Agent` (com o do Node 24 eles param em `AbortError`, com ou sem o edgeling). Primeiro passo da tarefa: procurar com `grep -rn "test-id\|test-name\|req-num" test-engine/` qualquer outra leitura e cobri-la no patch.
- **O classificador** importa `determineTestResult` e `resultTypes` de `test-engine/lib/results.mjs` e a lista de testes de `tests/index.mjs` da cópia clonada (é o que o `cli.mjs` da suíte usa; `summary.mjs` não serve fora do navegador). Reprova, com código de saída diferente de zero, se: houver algum `fail`; houver `dependency_fail`, `setup_fail`, `harness_fail` ou `retry` cujo id não esteja em `qa/cache-tests-esperado.json` com motivo; `freshness-max-age` ou `vary-match` não der `pass`; ou, em algum dos quatro grupos, menos de 80% dos testes `required` e `optimal` derem `pass`. Grupos por arquivo da suíte: frescor (`cc-freshness.mjs`, `expires-freshness.mjs`), `Vary` (`vary.mjs`, `vary-parse.mjs`), validação (`conditional-etag.mjs`, `conditional-lm.mjs`, `update304.mjs`), invalidação (`invalidation.mjs`). Imprime uma linha por tipo de resultado e uma por grupo, e `cache-tests: OK` no fim.
- **A lista de exceções** começa vazia. Só entra o que o edgeling recusa por decisão registrada (por exemplo os `heuristic-*-cached`, que são `optimal` e aparecem como `optional_fail`, fora da conta de reprovação). Exceção sem frase de motivo faz o classificador falhar.
- **Controle negativo:** `scripts/cache-tests.sh --controle` troca o edgeling por `internal/e2e/nocache` (um `httputil.NewSingleHostReverseProxy` de uma dúzia de linhas) na mesma porta e exige que o classificador **reprove**. Se ele aprovar um proxy sem cache, o script sai com erro.

**Testes que provam:**
- `TestCoalesceThousand`: 1000 goroutines, objeto de 4 MB em 40 pedaços; origem = 1; SHA-256 igual em todos; primeiro byte do seguidor mais lento antes de 50% do tempo total.
- `TestCoalesceUncacheableNotShared`: resposta `private` com corpo único por requisição; nenhum corpo aparece em dois clientes; a segunda leva nem espera (hit-for-miss).
- `TestCoalesceLeaderDisconnect`, `TestEngineOriginAbortNotStored`, `TestEngineOversizeStreamNotStored` (ver Foco de revisão).
- `TestCoalesceVaryMismatch`: seguidor com outro `Accept-Language` não recebe a variante do líder.
- `TestRevalidate304Freshens`: 1 requisição condicional; `Age` volta a zero; corpo não é regravado.
- `TestStaleWhileRevalidate`: resposta imediata com o antigo e exatamente 1 busca em segundo plano para 50 clientes.
- `TestStaleIfError` e `TestMustRevalidateNeverStale` (`504`).
- `TestRangeAndConditionalFromCache`: `Range: bytes=10-19` devolve `206` com os 10 bytes; `If-None-Match` devolve `304`; origem não é tocada.
- `TestCachedNon200KeepsStatus`: `301` com `Location` e `404`, ambos com `max-age=60`: a segunda requisição sai do cache com `301` (e o mesmo `Location`) e `404`, não `200`; `HEAD` devolve o mesmo status sem corpo.
- `TestUnsafeMethodInvalidates`: `POST` com `200` derruba o `GET` armazenado da mesma URL, em `http` e em `https`.
- `TestUnsafeMethodInvalidatesFlight`: `GET` lento em curso, `POST` com `200` responde, novo `GET` faz outra busca; o resultado do voo antigo não fica no cache.
- `TestVariantCap`: a 65ª variante expulsa a primeira.
- `TestNoContentTypeNotSniffed`: origem sem `Content-Type`, resposta do cache também sem.
- `TestSessionNeverShared` (e2e): resposta com `Set-Cookie` pedida por dois clientes gera duas buscas; requisição com `Authorization` e resposta só com `max-age` não recebe nem gera cache.
- `TestClientNoCacheCoalesced`: 100 clientes com `Cache-Control: no-cache` ao mesmo tempo geram 1 revalidação; com `ignore_client_cache_control` geram zero.
- `TestVaryFirstRequestForwardsHeader` (e2e): origem que responde conforme `X-Foo` com `Vary: X-Foo`. Chave fria, primeira requisição já com `X-Foo: a`: corpo de `a`; segunda com `X-Foo: a`: acerto com corpo de `a`; sem `X-Foo`: busca nova com o corpo padrão; origem recebeu 2 requisições. Mesmo roteiro com `Sec-CH-UA-Mobile: ?1` (descartável): o corpo é o da variante e a origem recebeu a busca refeita uma única vez.
- `TestApiKeyPassesThrough` (e2e): `GET /api/pedidos` com `X-Api-Key` e resposta `private`: a origem recebe a chave, o cliente recebe `200`, nada é armazenado, e duas requisições simultâneas não dividem a resposta.
- `TestGzipOnlyOrigin` (e2e): origem que só fala gzip e manda `Vary: Accept-Encoding`: cliente com `gzip, br` recebe `Content-Encoding: gzip`; cliente sem `Accept-Encoding` recebe o corpo sem compressão. Repetido com a origem sem `Vary`: o resultado é o mesmo.
- `TestOriginHeaderKeyed` (e2e): origem reflete `Origin` em `Access-Control-Allow-Origin` com `max-age=60` e sem `Vary`; atacante aquece com `Origin: https://evil.test`; a vítima com `Origin: https://app.test` recebe `https://app.test`.
- `TestLastModifiedOnlyNotCached` (e2e): resposta só com `Last-Modified`; duas requisições geram duas buscas.

**Prova:** `PESADO go test -race -count=1 ./internal/engine/ ./internal/store/ ./internal/e2e/ && PORTAS ./scripts/cache-tests.sh && PORTAS ./scripts/cache-tests.sh --controle`
Esperado: `ok` nos três pacotes; `cache-tests: OK`; e, no controle, `controle: proxy sem cache reprovado, como esperado`.

---

## T5. Saída do cache: purge, API de admin, LRU e recuperação

**Papel:** dev-back · **Modelo:** sonnet · **Effort:** high · **Depende:** T3

**Arquivos:** criar `internal/purge/marks.go`, `internal/purge/journal.go`, `internal/purge/marks_test.go`, `internal/store/lru.go`, `internal/store/recover.go`, `internal/store/lru_test.go`, `internal/admin/purge.go`, `internal/admin/purge_test.go`, `cmd/edgeling/purge.go`, `internal/e2e/purge_test.go`, `scripts/bench.sh`; modificar `internal/engine/engine.go`, `internal/engine/flight.go`, `internal/store/store.go`, `internal/admin/admin.go`, `cmd/edgeling/main.go`, `cmd/edgeling/run.go`, `cmd/edgeling/check.go`.

**Resultado:** seções "Purge" e "Armazenamento" da arquitetura completas. `edgeling purge --url|--tag|--prefix|--all`. `engine.New` ganha `*purge.Marks`. `Meta.Stamp` passa a vir de `Marks.Stamp()` no início da busca. E os pontos que a revisão cobrou:

- `Marks.Apply` grava no diário e faz `fsync` antes de devolver; erro de gravação mantém a marca em memória e volta como erro, que a API transforma em `500`.
- Marca por URL e por prefixo ignora o esquema. A API normaliza o host com `guard.NormalizeHost` e responde `404` para host fora da configuração, sem abrir conexão.
- Os bytes em escrita contam no uso do `store`: reserva no `Begin` quando há `Content-Length`, a cada `Write` quando não há. Sem espaço depois da expulsão, o `Writer` desiste e a entrega continua.
- `edgeling check` e a subida chamam `origin.ResolveWarning` para cada site e imprimem o aviso.
- `scripts/bench.sh` mede o critério 15 com um gerador de carga em Go dentro de `internal/e2e` (sem ferramenta externa), em 4150 e 4151.

**Interfaces que produz:**

```go
type Record struct { Origin string; Epoch, Seq uint64; Kind, Value string } // Kind: url | tag | prefix | all
func Open(dir string) (*Marks, error)
func (m *Marks) Stamp() uint64
func (m *Marks) Apply(r Record) (applied bool, err error) // applied=false se já visto; err: a marca vale em memória, o diário não gravou
func (m *Marks) Valid(primary string, tags []string, stamp uint64) bool
func (m *Marks) Since(epoch, index uint64) (recs []Record, next uint64, gap bool)
func (m *Marks) Epoch() uint64

// engine
func New(st *store.Store, g *guard.Guard, marks *purge.Marks, m *metrics.Registry, fetch FetchFunc) *Engine

// admin: POST /purge  {"url":"…"} | {"tag":"…"} | {"prefix":"…"} | {"all":true}
// 200 {"applied":[…]} · 202 {"applied":[…],"pending":[…]} · 400 · 401 · 404 host fora da configuração · 500 diário não gravou
```

**Testes que provam:**
- `TestMarksValid`: tabela com URL, tag, prefixo e total; carimbo igual ao da marca é inválido; marca de `https://site/a` invalida `http://site/a`.
- `TestStampMonotonicUnderClockStepBack` (Foco de revisão).
- `TestJournalReplay`: reabrir o diretório devolve as mesmas respostas de `Valid`.
- `TestJournalCompactionFloor`: com 100.001 registros, objeto anterior ao piso é inválido.
- `TestJournalWriteFailure`: diário em arquivo que recusa escrita: `Apply` devolve erro, `Valid` já responde falso para o objeto, e a API responde `500`.
- `TestPurgeDuringFlight` (e2e): busca lenta em curso, purge por URL responde `200`, nova requisição faz segunda busca e recebe o corpo novo; quem já estava no voo recebe o antigo.
- `TestPurgeByTagAndPrefix` (e2e): só os objetos com a tag ou o prefixo voltam a ser falta.
- `TestPurgeURLBothSchemes` (e2e): objeto guardado por `http` e por `https`; purge de `https://Site.Test:443/a` derruba os dois.
- `TestPurgeAuth`: sem token `401`; token errado `401`; `POST /purge` no listener público `404` ou `421`.
- `TestPurgeUnknownHost404`: purge de `http://169.254.169.254/` e de host com erro de digitação respondem `404`; nenhuma conexão de saída é aberta e nenhuma marca é criada.
- `TestLRUEvictsOldest`: `max_size` de 50 MB, 200 objetos de 1 MB; uso ≤ 50 MB; os 10 últimos presentes.
- `TestConcurrentWritesRespectMaxSize`: `max_size` de 50 MB, 50 escritas simultâneas de 10 MB sem `Content-Length`; o tamanho de `objects/` mais `tmp/`, medido a cada pedaço, nunca passa de 50 MB; todos os clientes recebem o corpo inteiro.
- `TestRecoverAfterCrash`: `.body` órfão, `.meta` com tamanho divergente e arquivo em `tmp/` somem na abertura.
- `TestStoreWriteErrorServesPassThrough` (Foco de revisão).
- `TestCheckWarnsLocalhostOrigin`: `edgeling check` com `origin = "http://localhost:3000"` sai com código zero e imprime o aviso com `allow_private_origin`.

**Prova:** `PESADO sh -c "go test -race -count=1 ./internal/purge/ ./internal/store/ ./internal/admin/ ./cmd/edgeling/ && go test -race -count=1 -run Purge ./internal/e2e/" && PORTAS PESADO ./scripts/bench.sh`
Esperado: `ok` e, no bench, `req/s >= 5000` e `p99 < 50ms`.

---

## T7. Vários nós: roteamento, purge e invalidação entre nós

**Papel:** dev-back · **Modelo:** opus · **Effort:** high · **Depende:** T5

**Arquivos:** criar `internal/cluster/hrw.go`, `internal/cluster/peers.go`, `internal/cluster/forward.go`, `internal/cluster/sync.go`, `internal/cluster/certs.go`, um `_test.go` para cada, `cmd/edgeling/cluster.go`, `scripts/cluster-demo.sh`; modificar `cmd/edgeling/main.go`, `cmd/edgeling/run.go`, `internal/admin/purge.go`, `internal/engine/engine.go`.

**Resultado:** seção "Vários nós" da arquitetura. `edgeling cluster init` e `edgeling cluster cert --host`. Listener de cluster com mTLS atende requisição encaminhada (direto no `engine`), `POST /cluster/purge`, `GET /cluster/purges?epoch=&index=` e `POST /cluster/invalidate`. Métricas `edgeling_peer_up` e `edgeling_peer_forward_total`. E os pontos que a revisão cobrou:

- **Invalidação por método entre nós:** `Cluster.Invalidate` é ligado em `engine.OnInvalidate`. Manda as chaves a todos os nós vivos, com limite de 2 s por nó, antes de a resposta da escrita sair. Envio que falha marca o nó como fora e soma no contador de não entregues daquele par.
- **Quem volta:** a resposta de `/cluster/purges` leva o contador de não entregues para quem pergunta e a marca de incerto. Diferença em relação ao último valor visto, ou incerto, dispara `engine.InvalidateAll()` antes de `Ready()`.
- **Esquema no salto:** `Forward` manda `Edgeling-Client-IP` e `Edgeling-Proto`; `ServeLocal` monta a chave e o `X-Forwarded-Proto` com o esquema de `Edgeling-Proto`. Os dois cabeçalhos só são aceitos no listener do cluster.

**Interfaces que produz:**

```go
func Owner(key string, alive []string) string // HRW: maior sha256(nó + "\x00" + chave)
func New(cfg config.Cluster, marks *purge.Marks, local http.Handler, m *metrics.Registry) (*Cluster, error)
func (c *Cluster) Route(key string) (peer string, local bool)
func (c *Cluster) Forward(w http.ResponseWriter, r *http.Request, peer string) error // erro só antes do primeiro byte
func (c *Cluster) Broadcast(rec purge.Record) (applied, pending []string)
func (c *Cluster) Invalidate(primaries []string) // todos os nós vivos; conta o que não entregou
func (c *Cluster) Handler() http.Handler
func (c *Cluster) Ready() bool // purge sincronizado com os nós alcançáveis

// engine: roteamento entra depois do guard e antes da consulta ao cache
func (e *Engine) SetRouter(route func(key string) (peer string, local bool), forward func(http.ResponseWriter, *http.Request, string) error)
func (e *Engine) ServeLocal(w http.ResponseWriter, r *http.Request) // usado pelo listener do cluster; nunca roteia
```

Enquanto `Ready()` for falso, o nó atende como falta (busca na origem, não lê o cache).

**Testes que provam:**
- `TestOwnerStable`: 10.000 chaves e 3 nós; tirar um nó muda só as chaves dele (as demais mantêm o dono); distribuição entre 25% e 42% por nó.
- `TestForwardOnce`: requisição que entra pelo listener do cluster nunca é reencaminhada.
- `TestForwardFallback`: dono recusa conexão; o cliente recebe `200` atendido localmente; o nó fica marcado como fora.
- `TestForwardKeepsScheme`: a mesma URL pedida por `http` no nó A e por `https` no nó A, com dono B: B guarda dois objetos, a origem recebe `X-Forwarded-Proto` `http` e `https`, e `Edgeling-Proto` vindo do listener público é ignorado.
- `TestClusterRejectsWithoutClientCert`: sem certificado da CA do cluster, o handshake falha.
- `TestPurgeBroadcast`: purge em A invalida em B e C; resposta `200` com os três em `applied`.
- `TestPurgePendingWhenPeerDown`: C fora; resposta `202` com C em `pending`.
- `TestRejoinCatchesUp`: C fora durante o purge; ao voltar, sincroniza antes de `Ready()` e não serve o objeto invalidado.
- `TestRejoinGapPurgesAll`: diário de A recriado (época nova); C faz purge total local, e A e B continuam com seus objetos.
- `TestUnsafeMethodInvalidatesOwner`: 3 nós, `routing = hash`; `GET /artigo/1` guardado em B; `POST /artigo/1` entra em A e a origem responde `200`; o `GET` seguinte, por qualquer nó, gera busca nova e traz o corpo novo. Repetido com `routing = none` e o objeto guardado nos três.
- `TestUnsafeMethodInvalidatesRemoteFlight`: `GET` lento em voo em B, `POST` com `200` em A; o resultado do voo não fica no cache de B.
- `TestRejoinAfterMissedInvalidation`: C fora durante o `POST`; ao voltar, faz purge total local antes de `Ready()` e não serve o artigo antigo. Sem `POST` na ausência, C mantém o cache.
- `TestRoutingNone`: sem encaminhamento, com propagação.

`scripts/cluster-demo.sh`: sobe 1 origem (4150) e 3 nós (4151 a 4159) com certificados gerados na hora, faz 30 requisições alternando os nós, mata o dono, repete, faz purge num nó e confere nos três, e faz um `POST` num nó e confere que o `GET` nos três traz o corpo novo.

**Prova:** `PESADO go test -race -count=1 ./internal/cluster/ && PORTAS ./scripts/cluster-demo.sh`
Esperado na demo: `origem=1`, `5xx=0 depois da queda`, `purge visto em 3/3`, `POST invalidou em 3/3`.

---

## T8. Repositório, CI e página

**Papel:** dev-front · **Modelo:** sonnet · **Effort:** medium · **Depende:** T7

**Arquivos (criar):** `README.md`, `README.en.md`, `LICENSE` (Apache-2.0), `NOTICE`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `.github/ISSUE_TEMPLATE/bug.yml`, `.github/ISSUE_TEMPLATE/ideia.yml`, `.github/PULL_REQUEST_TEMPLATE.md`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `.github/workflows/pages.yml`, `docs/primeiras-tarefas.md`, `docs/configuracao.md`, `site/index.html`, `site/estilo.css`, `scripts/check-repo.sh`.

**Resultado:**
- README: o que é, instalação em 5 passos, `edgeling.toml` mínimo, purge, métricas, cluster, modelo de segurança e limites conhecidos.
- O passo a passo do README tem um bloco "minha página não entra no cache": como ler `Cache-Status`, o que é passagem direta, quando usar `forward_headers` e `drop_headers`, e que a origem precisa mandar `max-age`, `s-maxage` ou `Expires`.
- Limites conhecidos, além de "Fora da v1" e "Falhas": `s-maxage` proíbe servir o antigo, então `s-maxage=60, stale-while-revalidate=300` nunca serve stale (usar `max-age`); origem por nome que resolve para rede interna (`localhost`) precisa de `allow_private_origin` ou de IP literal; para `Cookie`, `User-Agent`, `Accept`, `Accept-Language`, `Referer` e `Sec-Fetch-*` a origem precisa declarar `Vary`; nó que reinicia num cluster com escritas pode voltar com o cache frio; página `private` ou `no-cache` com `ETag` volta sempre inteira, porque o condicional do cliente não segue para a origem. Os mesmos pontos em `docs/configuracao.md`, junto de cada opção.
- CI: `go vet`, `go test -race -count=1 ./...`, build para linux/amd64, linux/arm64 e darwin/arm64, `scripts/cache-tests.sh` e `scripts/cache-tests.sh --controle`, e job `install-smoke` em Ubuntu que roda `deploy/install.sh` com o binário do próprio build, `systemctl start edgeling` e um `curl` de falta seguido de acerto.
- Release por tag: binários e `SHA256SUMS`, com `go build -trimpath`.
- Página: tokens e direção da arquitetura, seções "o que é", "como instala", "como prova" (prints e vídeo que a T9 grava em `site/assets/`), "limites". Sem recurso externo.
- `docs/primeiras-tarefas.md`: pelo menos 8 itens tirados de "Fora da v1" e dos comentários `ponytail:`.

**Prova:** `PESADO ./scripts/check-repo.sh`
O script confere: todos os arquivos acima existem; `LICENSE` contém `Apache License`; o README contém `forward_headers`, `allow_private_origin` e `stale-while-revalidate`; `site/` não tem `src=` nem `href=` apontando para outro domínio além do repositório; todo `<img>` tem `alt`; nenhum arquivo do repositório contém caminho de pasta pessoal nem endereço de e-mail pessoal; `go vet ./... && go test -race -count=1 ./...` passa; os três builds cruzados passam. Esperado: `repo OK`.

---

## T9. QA com prints e vídeo reais

**Papel:** qa · **Modelo:** sonnet · **Effort:** high · **Depende:** T8

**Arquivos (criar):** `scripts/aceite.sh`, `qa/cenas.sh`, `docs/validacao.md`, `site/assets/demo.mp4`, `site/assets/falta-acerto.png`, `site/assets/purge.png`, `site/assets/cluster.png`, `site/assets/metricas.png`. Não edita código do produto: defeito encontrado volta para a tarefa dona.

**Resultado:**
- Uma pessoa que não escreveu o código segue o README do zero num diretório limpo e anota onde travou.
- `scripts/aceite.sh` roda os 17 critérios na ordem e grava em `docs/validacao.md`, para cada um: comando, saída resumida, data, e `passou`, `falhou` ou `não testado` com o motivo.
- `qa/cenas.sh` roda o produto de verdade em quatro cenas, cada uma gravada com `qa/gravar.py` (caminho provado na T1): falta e acerto com `curl -i`, purge por tag, queda do nó dono no cluster e `/metrics`. `qa/capturar.mjs` reproduz as cenas em sequência no Chrome headless, salva o último quadro de cada uma como print (o nome da cena é o nome do print: `falta-acerto`, `purge`, `cluster`, `metricas`) e junta tudo em `demo.mp4`. Nenhuma captura da tela do computador.
- Ataques manuais além dos testes: `Host` com espaço, `Transfer-Encoding` duplicado, 10.000 variantes de `Accept-Language`, 10.000 cabeçalhos inventados diferentes, purge com token errado em laço.
- Lista de limites conferida contra o README.

**Prova:** `PORTAS ./scripts/aceite.sh && PORTAS ./qa/cenas.sh && TELA node qa/capturar.mjs qa/tmp/*.cast site/assets/demo.mp4 && ffprobe -v error -show_entries format=duration site/assets/demo.mp4 && PESADO ./scripts/check-repo.sh`
Esperado: `17/17 passou` (ou a lista do que ficou `não testado`, com motivo), duração do vídeo maior que 20 s, quatro prints em `site/assets/`, `repo OK`.

---

## Checklist de pronto

- [ ] T1: `scripts/demo.sh` imprime `OK: 1 miss, 1 hit, origem=1`; repositório Git criado; mp4 de teste gerado sem gravar a tela
- [ ] T2: cobertura de `internal/rfc9111` ≥ 90%; nada é armazenado sem frescor explícito
- [ ] T4: cada cabeçalho cai na classe certa; os 10 endereços internos são recusados depois do DNS
- [ ] T6: troca de certificado sem derrubar conexão; ACME contra Pebble
- [ ] T3: `cache-tests: OK`, controle negativo reprovado, 1000 requisições viram 1 na origem, `X-Api-Key` chega à origem, gzip passa
- [ ] T5: purge vence a busca em voo e sobrevive a queda de energia; disco respeita `max_size` com escritas simultâneas; bench ≥ 5.000 req/s
- [ ] T7: 3 nós, 1 busca na origem, zero 5xx na queda do dono, purge em 3/3, `POST` invalida em 3/3
- [ ] T8: `repo OK`
- [ ] T9: `docs/validacao.md` com os 17 critérios, vídeo e 4 prints em `site/assets/`
- [ ] Revisor que não escreveu o código aprovou
