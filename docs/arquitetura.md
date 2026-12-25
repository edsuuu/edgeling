# edgeling: arquitetura

Um binário Go (`edgeling`), sem banco e sem serviço auxiliar. Go 1.27.5, módulo `github.com/edsuuu/edgeling`.

## Desenho

```
cliente ──▶ serve (80/443, TLS, HTTP/2)
              │
              ▼
            guard ── recusa: 400 / 405 / 421
              │ admite: site + chave + veredito (cache | bypass) + cabeçalhos desconhecidos
              ├── bypass ─────────────────────────────▶ origin ──▶ origem
              │     (escrita com 2xx/3xx invalida a URL aqui e nos outros nós)
              ▼
            cluster.Route(chave)
              ├── dono é outro nó ──▶ mTLS ──▶ nó dono (entra direto no engine)
              ▼ dono é este nó
            engine
              ├─ purge.Valid?  ├─ rfc9111.Decide  ├─ voo (coalescência) ou passagem direta
              ▼                                    ▼
            store (disco)  ◀───────────────────  origin ──▶ origem

admin (127.0.0.1:9180): /purge  /metrics  /healthz
cluster (mTLS, :9181):  requisições encaminhadas, /cluster/purge, /cluster/purges, /cluster/invalidate, /cluster/behind
```

## Módulos

| Pacote | Responsabilidade | Depende de |
|---|---|---|
| `internal/rfc9111` | Política pura das RFC 9111, 5861 e 9213. Sem rede, sem disco, sem relógio (recebe `now`). | `net/http` só pelo tipo `http.Header` |
| `internal/purge` | Marcas de invalidação, carimbo monotônico e diário em arquivo. | disco |
| `internal/store` | Objetos em disco, índice em memória, LRU, escrita em voo com leitores acompanhando. | disco |
| `internal/guard` | Admissão: `Host` para site, método, forma do alvo, limites, chave primária, classe de cada cabeçalho. | `config` |
| `internal/origin` | Transporte para a origem com bloqueio de endereço na conexão, montagem da requisição pela tabela de cabeçalhos e normalização de `Accept-Encoding`. | `config` |
| `internal/engine` | Orquestra: consulta, coalescência, passagem direta, busca, revalidação, stale, Range, invalidação por método. | os cinco acima, `metrics` |
| `internal/cluster` | Nós, hash rendezvous, encaminhamento, propagação e recuperação de purge, invalidação por método entre nós, certificados do cluster. | `purge`, `engine`, `metrics` |
| `internal/serve` | Listeners, TLS por arquivo e ACME, recarga, desligamento gracioso. | `config` |
| `internal/admin` | API de purge, `/metrics`, `/healthz`. Recebe do cluster só a função que propaga. | `purge`, `guard`, `metrics` |
| `internal/metrics` | Contadores, medidores e histogramas com saída em texto Prometheus. | nada |
| `internal/config` | TOML para struct, com validação. | `BurntSushi/toml` |
| `cmd/edgeling` | `run`, `check`, `purge`, `cluster`, `version`. | tudo |

Núcleo de domínio: `rfc9111`, a regra de validade de `purge` e `cluster.Owner`. São funções puras, testadas por tabela. Interface só existe onde há fronteira externa: a busca na origem entra no `engine` como função (`FetchFunc`), o que basta para os testes. `store` é usado direto, com diretório temporário nos testes.

Dependências externas: `github.com/BurntSushi/toml` v1.6.0 e `golang.org/x/crypto` v0.62.0 (`acme/autocert`). Só de teste: `github.com/prometheus/common/expfmt` (parser, para validar a saída) e `github.com/letsencrypt/pebble/v2` v2.10.3 (servidor ACME local).

## Fluxo de uma requisição

1. `serve` aceita a conexão. Limites: cabeçalhos até 16 KB, `ReadHeaderTimeout` 10 s, `IdleTimeout` 120 s, TLS mínimo 1.2.
2. `guard.Admit` normaliza o `Host` (minúsculas, sem porta, sem ponto final) e procura o site. Sem site: `421`. Alvo em forma absoluta para outro host, `CONNECT`, `TRACE`: recusa. Monta a chave primária `esquema://host/caminho?query` com os mesmos bytes que irão para a origem. Veredito `bypass` para método diferente de `GET`/`HEAD`, `GET` com corpo, `Upgrade` e `Cache-Control: no-store` na requisição (este último só sem `ignore_client_cache_control`). Para `GET`/`HEAD`, devolve também os nomes dos cabeçalhos desconhecidos (ver "Cabeçalhos da requisição").
3. Bypass vai por `httputil.ReverseProxy` com o transporte de `origin`. Nada é lido nem escrito no cache. De `Upgrade`, só `websocket` abre túnel: com `h2c` o cliente falaria direto com a origem, por fora da admissão. Método inseguro com resposta 2xx ou 3xx invalida, antes de responder ao cliente, a URL alvo e, se forem do mesmo host, `Location` e `Content-Location` (§4.4): neste nó e, com cluster, em todos os nós vivos (ver "Invalidação por método").
4. Veredito `cache` com cluster ligado: `cluster.Route(chave)`. Se o dono é outro nó vivo, a requisição segue por mTLS para ele e a resposta é repassada sem armazenar aqui. O salto leva o IP do cliente em `Edgeling-Client-IP` e o esquema original em `Edgeling-Proto`, aceitos só no listener do cluster. Erro de conexão antes do primeiro byte: marca o nó como fora e atende localmente.
5. `engine` consulta `store` pela chave primária e descobre os nomes do `Vary` já conhecidos. Requisição com cabeçalho desconhecido que esses nomes não cobrem segue por passagem direta. As demais: monta a requisição para a origem, calcula a chave da variante sobre ela e, se achou objeto e `purge.Valid` confirma, `rfc9111.Decide` diz se serve, revalida, serve antigo revalidando em segundo plano ou trata como falta.
6. Acerto com status `200`: `http.ServeContent` sobre o arquivo entrega o corpo e resolve `Range`, `If-Range`, `If-None-Match` e `If-Modified-Since` do cliente. Para não inventar `Content-Type` quando a origem não mandou, o cabeçalho é declarado vazio antes da chamada. Acerto com outro status (`301`, `404`, `410`…): o edgeling escreve o status e os cabeçalhos guardados e copia o corpo; `ServeContent` não é usado porque sempre responde `200` ou `206`. `Age` é calculado na hora nos dois casos.
7. Falta ou revalidação: entra num voo (ver Coalescência). `origin.NewRequest` monta a requisição pela tabela de cabeçalhos. Se o `Vary` da resposta citar um cabeçalho que o cliente enviou e que não foi repassado, a resposta não é entregue nem armazenada: os nomes do `Vary` são registrados na chave e a busca é refeita uma única vez com eles. A resposta é avaliada por `rfc9111.Storable`; se for armazenável, o corpo vai para um arquivo temporário enquanto é transmitido.
8. Toda resposta sai com `Cache-Status` (RFC 9211): `edgeling; hit; ttl=…`, `edgeling; fwd=miss; stored`, `edgeling; fwd=stale`, `edgeling; fwd=bypass`, com `collapsed` quando veio de um voo alheio e `detail="header:<nome>"` na passagem direta. `Surrogate-Key` e `Cache-Tag` são removidos da resposta ao cliente.

## Cabeçalhos da requisição (`GET` e `HEAD` sem corpo)

Cada cabeçalho do cliente cai em uma classe. A tabela mora em `guard`; `origin.NewRequest` monta a requisição a partir dela.

| Classe | Cabeçalhos | Vai para a origem | Entra na chave |
|---|---|---|---|
| Base | `Accept`, `Accept-Language`, `Accept-Encoding` (normalizado), `User-Agent`, `Referer`, `Cookie`, `Authorization`, `Sec-Fetch-*` | sim | só se a origem citar no `Vary` |
| Chaveados | `Origin`, os de `forward_headers` do site, os citados no `Vary` já conhecido da URL | sim | sim |
| Do cache | `Cache-Control`, `Pragma`, `If-*`, `Range` | não: o cache resolve (Range sem objeto passa direto) | não |
| Descartáveis | `Sec-*` fora `Sec-Fetch-*`, `DNT`, `Priority`, `Upgrade-Insecure-Requests`, os de `drop_headers` do site | não, salvo quando citados no `Vary` | só quando citados no `Vary` |
| Nunca seguem | `X-Forwarded-*`, `Forwarded`, `X-Original-URL`, `X-Rewrite-URL`, `X-HTTP-Method-Override`, `X-HTTP-Method`, `X-Method-Override`, hop-by-hop, `Edgeling-*`, e nome com `_` que imita um da tabela (`X_Forwarded_Host`) | não; o edgeling escreve `Host`, `Via`, `X-Forwarded-For`, `X-Forwarded-Proto` e `X-Forwarded-Host` | pelo valor que o edgeling escreveu |
| Desconhecidos | qualquer outro: `X-Api-Key`, `X-Requested-With`, `X-Inertia`, `RSC`… | sim | ver passagem direta |

Em `POST`, `PUT`, `PATCH` e `DELETE` os três cabeçalhos de troca de método seguem para a origem: numa escrita eles não envenenam nada, e há APIs que dependem deles.

**Passagem direta.** Requisição com cabeçalho desconhecido que o `Vary` conhecido da URL não cobre não é respondida do cache e não entra em voo. Vai sozinha para a origem com os cabeçalhos desconhecidos junto, e a resposta vai só para esse cliente. Ela só é armazenada se for armazenável e o `Vary` dela citar todos os desconhecidos enviados, que então passam a ser chaveados. Assim `GET /api/pedidos` com `X-Api-Key` chega inteiro à origem e nunca vira objeto, e a primeira requisição com `X-Inertia: true` já grava a variante certa. O operador vê o motivo em `Cache-Status` e no log de acesso. Para dar cache a um cabeçalho que a origem não declara no `Vary`, ele entra em `forward_headers` (passa a ser chaveado). Para um cabeçalho que um balanceador na frente injeta em toda requisição (um id de rastreio), `drop_headers`.

Duas regras valem em qualquer caminho e são o que os testes atacam:

1. Uma resposta só é armazenada se todo cabeçalho do cliente que chegou à origem for da classe base ou estiver na chave.
2. Uma resposta só é entregue ou armazenada se todo cabeçalho que o `Vary` dela cita e que o cliente enviou tiver chegado à origem. Os da classe que nunca segue contam pelo valor que o edgeling escreveu, então só os descartáveis podem cair nisso; a busca é refeita uma vez.

A chave da variante é calculada sobre a requisição montada para a origem, não sobre a do cliente. O que a origem não recebeu não entra na chave.

Para os cabeçalhos da classe base, quem garante a variante é a origem: se a resposta muda conforme `Cookie`, `User-Agent`, `Accept`, `Accept-Language`, `Referer` ou `Sec-Fetch-*`, ela precisa declarar `Vary`.

## Política de cache (RFC 9111, cache compartilhado)

- **Armazena** só resposta final e completa a `GET`. `HEAD` é servido a partir do `GET` armazenado.
- **Não armazena:** resposta sem frescor explícito (`s-maxage`, `max-age` ou `Expires` válidos), `no-store` (requisição ou resposta), `private`, `Vary: *`, status `206`, resposta com `Set-Cookie`, corpo incompleto, objeto maior que `max_object_size`, requisição com `Authorization` sem `public`, `s-maxage` ou `must-revalidate` na resposta. Recusar é sempre permitido pela RFC; armazenar errado não.
- **Frescor:** `s-maxage`, depois `max-age`, depois `Expires - Date`. Não há heurística: `Last-Modified` sozinho não dá prazo a nada. Informação de frescor inválida ou duplicada conta como expirado. `max-age` acima de 2³¹ vira 2³¹.
- **Erros:** status ≥ 400 tem teto de 60 s de frescor.
- **Idade:** fórmula do §4.2.3 com `request_time`, `response_time`, `Date` e `Age` recebidos. Diferenças negativas viram zero.
- **Diretivas do cliente:** `no-cache`, `max-age`, `min-fresh`, `max-stale` e `only-if-cached` (responde `504` sem objeto utilizável) são respeitadas. `ignore_client_cache_control = true` no site desliga isso, inclusive o `no-store`.
- **`CDN-Cache-Control` (RFC 9213):** quando é um Dictionary válido, vale no lugar de `Cache-Control` e de `Expires`. Com erro de sintaxe, a RFC manda ignorar o campo inteiro, e volta a valer o `Cache-Control`.
- **Validação:** `If-None-Match` com o `ETag` armazenado e `If-Modified-Since` com o `Last-Modified`, os dois quando existem (§4.3.1). `304` com `ETag` de outra representação não atualiza nada (§4.3.4). O `304` aceito atualiza os cabeçalhos armazenados (§3.2) regravando só o arquivo de metadados.
- **Antigo (stale):** proibido com `must-revalidate`, `proxy-revalidate`, `s-maxage` e `no-cache`. Permitido com `stale-while-revalidate`, `stale-if-error` (erro de rede ou 500, 502, 503, 504) e `max-stale` do cliente. Consequência que o README avisa: `s-maxage=60, stale-while-revalidate=300` nunca serve o antigo, porque `s-maxage` implica `proxy-revalidate` (§5.2.2.10). Quem quer o antigo usa `max-age` no lugar de `s-maxage`.
- **Quando o objeto sai:** por outra resposta armazenável, por escrita, por purge, ou quando a origem o desmente: resposta não armazenável a um pedido inteiro, sem `Authorization` e com o objeto já vencido. Dentro do prazo, um `401`, um `206` ou uma página com `Set-Cookie` é só de quem pediu e não tira nada dos outros. A exceção é o `304`: ele atualiza os cabeçalhos do próprio objeto (§3.2) e, se trouxer `no-store` ou `private`, o apaga mesmo dentro do prazo, a menos que o pedido tenha `Authorization`.
- **Variantes:** chave da variante é a primária mais os valores, na requisição montada para a origem, dos cabeçalhos chaveados e dos citados no `Vary`, em ordem alfabética. Espaço em volta de vírgula não conta, nem maiúscula em `Accept-Language` (§4.1). No máximo 64 variantes por chave; passou, sai a mais antiga. Os nomes do `Vary` de uma URL só aumentam: se a origem alterna entre dois `Vary`, os dois entram na chave.
- **`Accept-Encoding`:** vai para a origem normalizado em um de quatro valores, e é esse valor que entra na chave: `br, gzip` (cliente aceita os dois), `br`, `gzip` ou `identity`. Codificação com `q=0` conta como não aceita. O transporte usa `DisableCompression: true`, para o Go não acrescentar `gzip` nem descomprimir por conta própria. Resposta com `Content-Encoding` entra na variante por `Accept-Encoding` mesmo quando a origem esqueceu o `Vary` (nginx com `gzip_vary off`, o padrão), para que cliente sem suporte não receba bytes comprimidos.

## Coalescência

Um voo por chave. O primeiro a chegar é o líder e faz a busca; os demais esperam os cabeçalhos.

- Resposta armazenável: os seguidores leem do arquivo temporário à medida que ele cresce. Nada de corpo em memória.
- Resposta não armazenável, ou que exige validação a cada uso (`no-cache`, `max-age=0`): os seguidores não recebem essa resposta. Cada um busca a sua, e a chave fica marcada por 10 s para que os próximos nem entrem na fila (hit-for-miss).
- Quem manda `Authorization` tem marca própria. Se a busca dele não se divide, os seguidores voltam ao cache e formam outro voo, em vez de irem todos à origem.
- `Vary` revelou que o seguidor é de outra variante: ele reentra com a chave da variante.
- A busca não morre se o líder desconectar (`context.WithoutCancel`), só pelos limites de tempo da origem ou por 60 s sem um byte do corpo. A que não será gravada é de um cliente só e morre com ele.
- Falha da origem também é dividida: quem esperava recebe o mesmo erro, ou o antigo quando `stale-if-error` cobre.
- Origem cortou no meio: os clientes têm a conexão abortada e nada é armazenado.
- Passou de `max_object_size` sem `Content-Length`: quem já está lendo recebe tudo; o que passou do limite segue pela memória, no ritmo do leitor mais lento, sem ir ao disco. Vale o mesmo quando o disco enche no meio. Quem leva mais de 60 s para receber um pedaço (até 32 KB) é cortado e solta os outros; o prazo sai a cada pedaço, para a pausa da origem não contar.
- Revalidação e revalidação em segundo plano usam o mesmo voo.
- Passagem direta não entra em voo: cada requisição com cabeçalho desconhecido faz a própria busca. É o mesmo custo de um bypass.

Protótipo descartável rodado no planejamento (Go 1.27.5, `GOMAXPROCS=2`, `-race`): 200 clientes, objeto de 4 MB vindo em 40 pedaços, origem recebeu 1 requisição, corpo idêntico para todos, primeiro byte do seguidor mais lento em 76 ms de 1,49 s totais. Com resposta `private`: 1 cliente servido pelo voo, 19 mandados buscar sozinhos.

## Purge

Regra única: **um objeto ou um voo só pode ser usado se o carimbo de início da busca for maior que toda marca que se aplica a ele.**

- Carimbo: `max(relógio em ns, último + 1)`. Sempre cresce, mesmo se o relógio recuar. O maior valor conhecido é recuperado do diário e do índice na subida.
- Marcas: por URL (`host/caminho?query`, sem o esquema: vale para `http` e `https` e para todas as variantes), por tag, por prefixo (lista, varredura linear, também sem esquema) e total. Objeto purgado é apagado na primeira consulta e não é revalidado.
- A marca compara com o início da busca, não com o fim. Busca iniciada antes do purge e terminada depois nasce inválida. Requisição que chega depois do purge não entra num voo anterior a ele; se entrou antes de os cabeçalhos mostrarem a tag, busca de novo quando eles chegam. O corpo renovado por um `304` leva o carimbo da chegada de quem revalidou, anterior à leitura do objeto.
- Tags vêm de `Surrogate-Key` (separadas por espaço) e `Cache-Tag` (por vírgula): até 64 por objeto.
- Diário em arquivo (`purge.log`), só acréscimo, até 100.000 registros. Ao compactar, o carimbo do registro mais novo descartado vira piso: tudo anterior ao piso é inválido. Invalida a mais, nunca a menos.
- O purge só responde `200` depois de `fsync` do diário. Se a gravação falhar (disco cheio, permissão), a marca fica valendo em memória e a resposta é `500` com o motivo: quem chamou sabe que um reinício pode desfazer o purge.
- Purge por URL ou prefixo normaliza o host como o `guard`. Host fora da configuração: `404`, sem abrir conexão.
- Invalidação por método não usa marca nem diário (ver abaixo): escrita frequente encheria os 100.000 registros e o piso da compactação derrubaria o cache inteiro.
- API: `POST /purge` no listener de admin com `Authorization: Bearer <token>` e corpo `{"url"|"tag"|"prefix": "…"}` ou `{"all": true}`. Comparação do token em tempo constante. Respostas: `200`, `202` (algum nó pendente), `400`, `401`, `404` (host fora da configuração) e `500` (diário não gravou). `edgeling purge` é o cliente de linha de comando.

### Invalidação por método

Depois de `POST`, `PUT`, `PATCH` ou `DELETE` com 2xx ou 3xx, para a URL alvo e para `Location` e `Content-Location` do mesmo host, nos dois esquemas:

- os objetos de todas as variantes são apagados do `store`;
- toda busca em voo dessas URLs é marcada: termina de entregar a quem já está nela, não armazena, e quem chega depois não entra nela.

Tudo em memória e limitado pelo número de buscas em curso. Com cluster, o nó que atendeu a escrita manda o mesmo pedido a todos os nós vivos antes de responder ao cliente.

## Armazenamento

- `<dir>/objects/ab/<sha256 da chave da variante>.meta` (JSON) e `.body`. Escrita em `<dir>/tmp/` e `rename`: primeiro o corpo, depois os metadados. Objeto existe quando o `.meta` existe.
- Acesso por `os.Root`: nenhum caminho sai do diretório. A exceção é a leitura do corpo no acerto, por `os.Open`: o `os.Root` abre um nível por vez e levava metade do processador, e o nome é um SHA-256 calculado pelo edgeling.
- Sem `fsync` nos objetos: cache é descartável. O `purge.log` é a exceção (ver Purge). Na subida, `tmp/` é esvaziado, `.body` órfão é apagado e objeto cujo tamanho não bate com o `.meta` é removido.
- Índice em memória (chave primária, nomes do `Vary`, variantes, tamanho, último acesso), reconstruído lendo os `.meta` na subida.
- LRU exato com `container/list` e um mutex. Passou de `max_size`, sai o menos usado. Arquivo aberto por um leitor continua legível depois de removido.
- Os bytes das escritas em andamento (`tmp/`) e os `.meta` contam no uso. Com `Content-Length`, o espaço é reservado no início; sem ele, a cada pedaço. Sem espaço depois da expulsão, a resposta é entregue sem armazenar. Objetos e temporários nunca passam de `max_size`, com qualquer número de buscas simultâneas; o `purge.log` fica fora da conta.
- Duas buscas da mesma variante: vale a que começou por último, mesmo que termine antes.
- Disco cheio ou erro de escrita: a resposta é entregue sem armazenar e a métrica de erro sobe.

## Vários nós

- Lista estática de nós em `[cluster]`. Comunicação por mTLS (TLS 1.3) num listener próprio. `edgeling cluster init` cria a CA e `edgeling cluster cert` emite o certificado de cada nó (`crypto/x509`). O nome do nó é o endereço em `self`, e tem de ser escrito igual em `peers` dos outros.
- Dono da chave: hash rendezvous (HRW) sobre os nós vivos. Quando um nó cai, só as chaves dele mudam de dono.
- Requisição encaminhada entra pelo listener do cluster e é sempre atendida ali, nunca reencaminhada. O dono monta a chave com o esquema de `Edgeling-Proto`, não com o do salto mTLS: o objeto `http` e o `https` da mesma URL continuam distintos em qualquer nó de entrada. Cabeçalhos `Edgeling-*` vindos do listener público são descartados. É o `Edgeling-Proto` que separa o salto das rotas `/cluster/*`: um site pode ter esses caminhos.
- O nó de entrada atende sozinho quando o dono não responde, cai antes do primeiro byte ou devolve `421` (configurações diferentes durante uma recarga).
- `routing = "none"` desliga o encaminhamento e mantém a propagação. Serve para nós em regiões diferentes.

**Uma consulta só.** A cada 1 s, cada nó pede `GET /cluster/purges` a cada um dos outros. A mesma consulta serve de sonda, traz os purges que faltam e diz se invalidações se perderam:

- Fora depois de 2 consultas sem resposta, ou na primeira conexão recusada. Quem esperava os cabeçalhos daquele nó é solto e atendido localmente. Volta a receber requisições depois de 2 respostas boas, já sincronizado.
- Purge: o nó que recebe aplica, registra no diário e envia a todos. `200` quando todos confirmaram; `202` com a lista de pendentes quando algum está fora ou não confirmou. O diário guarda também os purges vindos dos outros, então o que um nó perdeu chega por qualquer um deles.
- Quem ficou para trás lê o diário do outro a partir da última posição. Diário truncado ou recriado, ou mais de 1.000 purges de atraso (cada um custa um `fsync`): purge total local. No primeiro contato o diário é lido desde o começo, sem esvaziar nada.
- Purge total local esvazia o `store` e marca as buscas em voo. Não gera registro no diário, então não se propaga.
- Cada nó aplica o purge com o próprio carimbo. Não depende de relógio sincronizado.

**Invalidação por método.** `POST /cluster/invalidate` com as chaves, para todos os nós vivos, com limite de 2 s por nó, antes de responder ao cliente. Vai a todos, e não só ao dono, porque um nó que atendeu como reserva pode ter cópia; isso também cobre `routing = "none"`. Envio que falha marca o nó como fora.

- Quem não recebeu fica anotado como devedor em `<cache.dir>/cluster.json`, com `fsync`, antes de o cliente ter a resposta. Na consulta seguinte ele fica sabendo, faz purge total local e confirma; só a confirmação apaga a anotação. Vale depois de reinício dos dois lados.
- A anotação não fica só com quem atendeu a escrita. Se alguém não recebeu, os que receberam ganham a lista (`POST /cluster/behind`) antes de o cliente ter a resposta e gravam a mesma dívida. A resposta de `/cluster/purges` também traz a lista, para um nó que estava fora na hora da escrita. Assim o ausente é avisado por qualquer nó de pé que saiba da perda.
- Teto: basta uma escrita perdida para o nó voltar com o cache frio. Saída: anel de invalidações com posição, como o diário.

**Subida.** Até sincronizar com cada nó, ou dá-lo por fora, o nó atende como falta: busca na origem e não lê o cache. Sincronizado quer dizer que não deve nada e que o outro já consegue enviar as próximas invalidações para cá. Com todos de pé leva de 1 a 2 s.

Limite: um nó isolado que continua recebendo clientes serve o que tem até a rede voltar, e uma invalidação que falhou no envio leva até 1 s para ser corrigida.

Limite: se todos os nós que sabem da escrita estiverem fora quando o ausente voltar, ninguém tem como avisá-lo. Ele serve o que tem até um deles voltar ou o prazo do objeto acabar. Com dois nós, basta quem atendeu a escrita cair antes de o outro voltar. Nesse caso, rode `edgeling purge --all` no nó que voltou.

## Decisões

| Decisão | Alternativa | Motivo |
|---|---|---|
| Motor de cache próprio | Souin, `httpcache`, Varnish na frente | Coalescência com streaming, purge sem corrida e tabela de cabeçalhos precisam estar no mesmo lugar. É o produto. |
| Objeto como dois arquivos | bbolt, Pebble, um arquivo com cabeçalho | `sendfile`, `rename` atômico, `304` regrava só os metadados, zero dependência. |
| Índice só em memória, refeito na subida | Índice persistido | Menos estado para corromper. Teto: ~1 milhão de objetos leva dezenas de segundos para subir. Saída: snapshot do índice. |
| Tabela de classes de cabeçalho; desconhecido vira passagem direta | Lista de bloqueio; descartar o desconhecido | Bloqueio nunca é completo. Descartar quebra API (`X-Api-Key` some e a origem responde `401`). Na passagem direta o cabeçalho chega à origem e a resposta só vira objeto se ele estiver na chave. |
| `Origin` sempre na chave | Confiar em `Vary: Origin` | Origem que reflete `Origin` em `Access-Control-Allow-Origin` sem `Vary` é comum, e o custo é uma variante por origem de CORS. |
| `Sec-Fetch-*` segue para a origem sem entrar na chave | Descartar com o resto de `Sec-*` | Origem que recusa requisição entre sites por `Sec-Fetch-Site` costuma aceitar quando o cabeçalho falta. Descartar desligaria essa defesa em silêncio. |
| Sem frescor heurístico | 10% de `Date - Last-Modified` | Site estático sem `Cache-Control` ficaria preso numa versão antiga por até 24 h sem ter pedido cache. A RFC permite não usar heurística. |
| Invalidação por método apaga e marca voos, sem diário | Registrar como purge | Escrita frequente encheria o diário e o piso da compactação invalidaria tudo. |
| Marca com carimbo no purge | Apagar arquivos na hora | Resolve a corrida com busca em voo e o purge por tag sem índice reverso. |
| Carimbo monotônico próprio | Relógio de parede | Um recuo do NTP deixaria objeto antigo valendo depois do purge. |
| HRW com lista estática | Anel consistente, gossip (`memberlist`) | HRW cabe em 15 linhas e dispensa anel. Lista estática dispensa protocolo de membros. |
| mTLS entre nós com CA gerada pelo binário | HMAC sobre HTTP, WireGuard obrigatório | HMAC só na requisição deixa a resposta adulterável, o que é envenenamento entre nós. |
| Purge puxado periodicamente além de empurrado | Fila de reenvio | Um mecanismo só cobre nó fora, partição e reinício. A mesma consulta é a sonda de saúde. |
| Devedor de invalidação gravado em disco, apagado por confirmação | Contador em memória e nó "incerto" | O contador esquecia a perda se o nó que atendeu a escrita também reiniciasse, e esvaziava caches à toa a cada reinício geral. |
| Bloqueio de endereço em `Dialer.Control` | Resolver o nome e checar antes | `Control` vê o IP que será de fato conectado, depois do DNS. Fecha DNS rebinding. |
| `acme/autocert` | CertMagic, lego | Cobre nó único com TLS-ALPN-01 e já é do ecossistema Go. Cluster fica com arquivo. |
| TOML | JSON, YAML | Operador precisa de comentário. Uma dependência sem transitivas. |
| Métricas escritas à mão | `prometheus/client_golang` | Contador, medidor e histograma em texto são poucas dezenas de linhas. |
| `http.ServeContent` para acertos com status `200` | Implementar Range e condicionais | A biblioteca padrão já segue a RFC 9110. Só serve para `200`: ela sempre escreve `200` ou `206` (`code := StatusOK` em `net/http/fs.go`), então os outros status são escritos à mão. |
| Respeitar `Cache-Control` do cliente por padrão | Ignorar, como CDNs comerciais | O objetivo é cache correto. A coalescência limita o abuso e há chave por site para desligar. |
| Range sem cache passa direto | Buscar o objeto inteiro e fatiar | Simples e correto. Teto: site só de vídeo nunca popula. Saída: preenchimento em segundo plano. |

## Segurança

### Envenenamento de cache

1. **Chave:** esquema, host validado, caminho e query com os mesmos bytes enviados à origem. Nenhuma normalização de caminho: só o byte que não pode ir cru (`|`, `"`, acento) é codificado, igual na chave e no envio. `\` no caminho, espaço e byte de controle são recusados com `400`.
2. **Cabeçalhos para a origem:** pela tabela de "Cabeçalhos da requisição" e suas duas regras. Os de troca de URL, de método e `X-Forwarded-*` do cliente nunca seguem. Cabeçalho desconhecido segue, mas a resposta só é compartilhada se ele estiver na chave. `Origin` está sempre na chave. Para a classe base (`Cookie`, `User-Agent`, `Accept`, `Accept-Language`, `Referer`, `Sec-Fetch-*`) o edgeling não protege sozinho: origem que varia a resposta por eles sem declarar `Vary` pode ter o cache envenenado, e o README diz isso.
3. **Corpo em `GET`/`HEAD`:** bypass.
4. **Sessão:** resposta com `Set-Cookie` nunca é armazenada; nada é armazenado sem frescor explícito; `Authorization` segue o §3.5.
5. **Negação de serviço por cache (CPDoS):** erro só com frescor explícito e teto de 60 s; cabeçalhos de troca de método não chegam à origem; resposta a requisição com cabeçalho desconhecido (inclusive gigante) não é compartilhada.
6. **Host:** só os da configuração. `origin_host` fixo ou o host validado.
7. **Desync:** o servidor HTTP do Go recusa mensagens ambíguas e a requisição para a origem é montada do zero.
8. **Explosão de variantes:** teto de 64 por chave.
9. **Cache deception:** o edgeling nunca força cache por extensão ou caminho. Quem decide é a origem.
10. **Entre nós:** mTLS. **Purge e métricas:** listener de admin em loopback, token obrigatório no purge.

### SSRF

1. Origem só vem do arquivo de configuração. Não existe função que busque URL informada pelo cliente.
2. `Dialer.Control` recusa loopback, privados (10/8, 172.16/12, 192.168/16, fc00::/7), link-local (169.254/16, fe80::/10), CGNAT (100.64/10), não especificado (0/8 e ::), multicast, 192.0.0.0/24, 198.18.0.0/15, 240.0.0.0/4, 64:ff9b::/96, 64:ff9b:1::/48 e IPv4 mapeado em IPv6. Origem escrita como IP literal na configuração é intenção explícita e passa. Origem por nome só alcança essas faixas com `allow_private_origin = true`. Como `origin = "http://localhost:3000"` é nome e daria `502` só no primeiro uso, `edgeling check` e a subida resolvem o nome uma vez e avisam, citando `allow_private_origin`, quando ele cai numa faixa bloqueada. É aviso, não proteção: quem bloqueia continua sendo o `Control`.
3. Redirect da origem é repassado ao cliente, nunca seguido.
4. Invalidação por `Location` e `Content-Location` só calcula chave; não busca.
5. Encaminhamento só para nós da lista, por mTLS.
6. ACME só emite para hosts da configuração (`HostPolicy`).
7. TLS da origem verificado; `origin_ca_file` para CA própria.

Protótipo rodado no planejamento: com `Control` no `Dialer`, foram recusados `127.0.0.1`, `localhost`, `[::1]`, `[::ffff:127.0.0.1]`, `0.0.0.0`, `169.254.169.254`, `10.0.0.1`, `2130706433`, `0x7f.1` e `127.1`.

## Falhas

| Falha | Comportamento |
|---|---|
| Origem fora | `stale-if-error` serve o antigo; senão `502` (erro) ou `504` (tempo), com `Cache-Status` |
| Origem corta no meio | Conexão do cliente abortada, nada armazenado |
| Disco cheio | Entrega sem armazenar, métrica `edgeling_store_errors_total` |
| Gravação do `purge.log` falha | Purge responde `500`; a marca vale em memória até o reinício |
| Queda de energia logo depois de um purge com `200` | O registro está no disco (`fsync`); o purge continua valendo |
| Nó fora durante uma escrita (`POST` com 2xx) | Ao voltar, faz purge total local antes de ler o cache, se um nó que saiba da escrita estiver de pé. Limite documentado |
| `cluster.json` ilegível | O diário dos outros é lido desde o começo, e os outros esvaziam o cache |
| Rede bloqueada num sentido só | O nó que ninguém alcança atende sem cache e não recebe requisições |
| Objeto corrompido | Removido, vira falta |
| `kill -9` | `tmp/` limpo e órfãos apagados na subida |
| Nó dono fora | Atende localmente e o HRW redistribui |
| Nó volta sem alcançar nenhum outro | Serve o cache local; purge aceito só por nós que estão fora chega quando um deles voltar. Limite documentado. |
| Configuração ou certificado inválido no `SIGHUP` | Mantém o anterior e registra o erro |
| `SIGTERM` | Para de aceitar, espera até 30 s as respostas em curso |
| Relógio recua | Idade nunca negativa; purge protegido pelo carimbo |

## Configuração

```toml
[server]
http  = ":80"
https = ":443"
admin = "127.0.0.1:9180"
admin_token_file = "/etc/edgeling/admin.token"

[cache]
dir = "/var/cache/edgeling"
max_size = "20GB"
max_object_size = "1GB"

[tls]
mode = "files"            # files | acme | off
acme_email = ""

[[site]]
hosts  = ["exemplo.com", "www.exemplo.com"]
origin = "http://127.0.0.1:3000"
cert_file = "/etc/edgeling/exemplo.pem"
key_file  = "/etc/edgeling/exemplo.key"
# origin_host, origin_ca_file, allow_private_origin,
# ignore_client_cache_control, redirect_http
# forward_headers = ["X-Requested-With"]   # seguem para a origem e entram na chave
# drop_headers    = ["X-Amzn-Trace-Id"]    # removidos antes de classificar

[cluster]
self  = "10.0.0.1:9181"
peers = ["10.0.0.2:9181", "10.0.0.3:9181"]
routing = "hash"          # hash | none
ca_file = "/etc/edgeling/cluster-ca.pem"
cert_file = "/etc/edgeling/node.pem"
key_file  = "/etc/edgeling/node.key"
```

## Métricas

`edgeling_requests_total{site,cache}` (`hit`, `miss`, `stale`, `revalidated`, `bypass`, `collapsed`, `forwarded`, `error`), `edgeling_request_duration_seconds`, `edgeling_origin_requests_total{site,code}`, `edgeling_origin_duration_seconds`, `edgeling_response_bytes_total{site}`, `edgeling_store_bytes`, `edgeling_store_objects`, `edgeling_store_evictions_total`, `edgeling_store_errors_total`, `edgeling_purges_total{kind}`, `edgeling_guard_rejected_total{reason}`, `edgeling_origin_blocked_total{site}`, `edgeling_peer_up{peer}`, `edgeling_peer_forward_total{peer,result}`.

Log de acesso em JSON por `log/slog` na saída padrão. Na passagem direta, o campo `bypass` traz o cabeçalho que a causou (`header:x-requested-with`).

## Página (`site/`)

Único lugar com tela. HTML, CSS e um JavaScript curto (`site/pagina.js`: tema, andamento do percurso e copiar), sem build e sem recurso externo. Os tokens estão no topo de `site/estilo.css` e a demo dos componentes em `docs/design/design-system.html`.

A primeira dobra é o desenho: cada um dos quatro pedidos medidos por `docs/evidencias/design/medir.sh` (falta, acerto, falta depois do purge e passagem direta) é uma volta que sai da borda esquerda da janela, onde está o cliente, e retorna. O comprimento está na escala do tempo. A linha verde é o nó, a 0,8 ms do cliente, e é nela que o acerto volta. O tempo do acerto é o maior elemento da página (220 px em 1440) e o título tem 20 px, na linha da marca. Até 767 px de largura o trilho fica em pé, à esquerda de cada tempo, com a altura na mesma escala: deitado em menos que isso, a curva passa por cima do texto.

Um ponto percorre cada volta, na ordem dos pedidos: 2 s até a origem e 120 ms no acerto. O botão ao lado da nota pausa, continua e repete. Com `prefers-reduced-motion` ou sem JavaScript, tudo aparece inteiro e parado.

A última volta fecha a página: a ida leva os passos da instalação e o retorno traz o `Cache-Status` do acerto.

A assinatura e o símbolo (`site/assets/simbolo.svg`) usam o mesmo traço das voltas. No "e", a barra verde é o acerto e o arco é o caminho pela origem. No percurso, verde é acerto ou nó, e cinza é quem foi à origem.

Preto neutro e verde-limão. Abre sempre no escuro; o claro fica no botão do rodapé e a escolha é lembrada. Oxanium 600 e 800 (SIL OFL, WOFF2 em `site/assets/`) nos tempos e títulos, texto em fonte do sistema, dado em monoespaçada.

Prints e vídeo saem sem gravar a tela. A sessão real do terminal é gravada em arquivo (`qa/gravar.py`, pty da biblioteca padrão do Python, saída com tempos), reproduzida quadro a quadro numa página local com xterm.js e fotografada pelo Google Chrome já instalado, em modo headless, pelo Playwright (dependências travadas em `qa/package.json`). O `ffmpeg` do sistema junta os quadros em mp4. Cada print sai em duas versões da mesma gravação: 100 colunas e, para telas de até 640 px, 44 colunas (`-mobile.png`).

`qa/site.spec.ts` abre a página e o design system no Chromium, no Firefox e no WebKit, em seis larguras de 320 a 1920 px, nos dois temas, com e sem movimento reduzido. Em 13 tamanhos entre elas, confere só o tema escuro parado. O job `site` do CI roda o mesmo comando. Roda sob `vez tela 1`.
