# edgeling: objetivo

CDN própria que se instala em servidores comuns. Nome provisório.

## Para quem

Quem administra os próprios servidores (VPS ou máquina física, Linux) e hospeda sites, APIs ou arquivos. Sabe mexer em DNS, systemd e arquivo de configuração. Não precisa saber Go nem ler a RFC.

## O que a pessoa consegue no final

1. Baixa um binário, escreve um `edgeling.toml` com o domínio e a origem, sobe o serviço e aponta o DNS.
2. O site passa a responder por HTTPS com cache correto: o que a origem marcou com prazo de cache (`s-maxage`, `max-age` ou `Expires`) é servido do disco; o resto passa direto para a origem. Requisição com cabeçalho que o edgeling não conhece (uma chave de API, `X-Requested-With`) chega à origem com ele e nunca é respondida com o cache de outra pessoa.
3. Publicou conteúdo novo? Invalida por URL, por tag, por prefixo ou tudo, com um comando, e o conteúdo antigo para de sair na hora.
4. Vê em métricas Prometheus quanto é acerto de cache, quanto vai para a origem e quanto disco usa.
5. Precisa de mais capacidade? Instala o mesmo binário em outro servidor, lista os nós e eles passam a dividir o cache e a propagar invalidação.
6. Dorme tranquila: um cliente malicioso não consegue envenenar o cache nem usar o edgeling para alcançar a rede interna.

## Critérios de aceite

Cada um é conferido com sim ou não. O comando e a saída ficam em `docs/validacao.md`.

1. **Primeiro uso.** Seguindo só o README, `edgeling run -c edgeling.toml` com um site entrega o conteúdo da origem; a segunda requisição ao mesmo recurso cacheável volta com `Cache-Status: edgeling; hit` e `Age`, e a origem registra uma única requisição. Prova: `scripts/demo.sh`.
2. **RFC 9111 por suíte externa.** `http-tests/cache-tests` (commit `9cb2113`, v0.4.6, com o patch fixo `qa/cache-tests.patch`) contra o edgeling, classificada por `determineTestResult` da própria suíte: zero `fail`, e zero `dependency_fail`, `setup_fail`, `harness_fail` e `retry` fora da lista `qa/cache-tests-esperado.json`, em que cada exceção tem motivo. Além disso, `freshness-max-age` e `vary-match` passam e pelo menos 80% dos testes obrigatórios e ótimos passam em cada grupo: frescor, `Vary`, validação e invalidação. Controle negativo: o mesmo script contra um proxy sem cache tem de reprovar. Prova: `scripts/cache-tests.sh` e `scripts/cache-tests.sh --controle`.
3. **RFC 9111 por tabela.** Testes de tabela do núcleo cobrem armazenamento (§3), frescor e idade (§4.2), validação (§4.3), invalidação (§4.4) e diretivas (§5.2), com cobertura de linhas ≥ 90% no pacote. Prova: `go test -cover ./internal/rfc9111/`.
4. **Coalescência.** 1000 requisições simultâneas a um recurso cacheável frio geram exatamente 1 requisição à origem; os seguidores recebem o primeiro byte antes de o líder terminar; resposta não cacheável nunca é entregue a mais de um cliente. Prova: `go test -race -run Coalesce ./internal/engine/`.
5. **Revalidação e stale.** Objeto expirado com `ETag` gera 1 requisição condicional e o `304` renova o objeto; `stale-while-revalidate` serve o antigo e revalida 1 vez em segundo plano; `stale-if-error` serve o antigo com a origem fora; `must-revalidate` com a origem fora responde `504`, nunca o antigo.
6. **Purge.** Por URL, tag (`Surrogate-Key` e `Cache-Tag`), prefixo e total. Depois que o purge responde `200`, nenhuma requisição nova recebe o conteúdo anterior, inclusive quando havia uma busca na origem em andamento iniciada antes do purge. O `200` só sai com o registro gravado em disco (`fsync`); se a gravação falhar, a resposta é `500`. Purge por URL vale para `http` e `https`; host fora da configuração recebe `404`. Sem token: `401`. A rota não existe no listener público.
7. **Envenenamento de cache.** A suíte adversarial passa: (a) `X-Forwarded-Host`, `X-Original-URL` e `X-HTTP-Method-Override` do cliente não chegam à origem em `GET`/`HEAD`, e a resposta a uma requisição com header inventado não é entregue a outro cliente; (b) `Host` fora da configuração recebe `421` e nada é armazenado; (c) `GET` com corpo não é armazenado nem servido do cache; (d) resposta com `Set-Cookie`, `private`, `no-store`, `Vary: *` ou sem frescor explícito não é armazenada; (e) a chave e o alvo enviado à origem são idênticos byte a byte para caminhos com `//`, `%2f`, `;` e `..%2f`; (f) requisição com `Authorization` só recebe cache quando a resposta permite (`public`, `s-maxage` ou `must-revalidate`); (g) origem que reflete `Origin` em `Access-Control-Allow-Origin` sem `Vary`: cada `Origin` recebe o seu; (h) chave fria e primeira requisição já com um cabeçalho que a origem cita no `Vary`: o corpo entregue e a variante gravada são os desse cabeçalho.
8. **SSRF.** Origem por nome que resolve para loopback, rede privada, link-local, `169.254.169.254`, CGNAT ou IPv4 mapeado em IPv6 é recusada na conexão (depois do DNS) com `502` e métrica, salvo `allow_private_origin = true`; redirect da origem não é seguido; alvo em forma absoluta e `CONNECT` são recusados; nenhuma rota de admin ou de purge faz requisição de saída para endereço informado pelo cliente.
9. **Range e condicional do cliente.** Com o objeto completo em cache, `Range` devolve `206` com os bytes certos e `If-None-Match` devolve `304`, ambos sem tocar a origem. Resposta em cache com status diferente de `200` (`301`, `404`) sai com o status guardado.
10. **TLS.** HTTPS com certificado de arquivo e HTTP/2 negociado; trocar o arquivo e mandar `SIGHUP` passa a servir o novo certificado sem derrubar conexões abertas; ACME emite certificado contra um Pebble local em nó único.
11. **Métricas.** `/metrics` no listener de admin é texto Prometheus válido e os números batem com o tráfego do teste (1 miss e 9 hits aparecem como 1 e 9).
12. **Vários nós.** Com 3 nós locais: o mesmo URL pedido aos três gera 1 busca na origem; derrubar o nó dono não produz nenhuma resposta 5xx para o cliente; purge feito em um nó vale nos três; nó que ficou fora e voltou não serve o que foi invalidado na ausência; `POST` com `200` recebido por um nó derruba o objeto guardado em outro; a mesma URL em `http` e em `https` tem objetos distintos, qualquer que seja o nó de entrada.
13. **Limite de disco.** Com `max_size = "50MB"` e 200 MB de objetos distintos, o diretório de cache, contando as escritas em andamento, nunca passa de 50 MB, inclusive com 50 buscas simultâneas, e os objetos mais recentes continuam em cache.
14. **Quedas.** `kill -9` no meio de uma escrita: o reinício é limpo e nenhum objeto truncado é servido. Origem fora sem stale: `502` ou `504` com `Cache-Status`. Configuração inválida no `SIGHUP`: a anterior continua valendo.
15. **Desempenho mínimo nesta máquina.** Hit de objeto de 10 KB, `GOMAXPROCS=2`, loopback: ≥ 5.000 req/s com p99 < 50 ms. Prova: `scripts/bench.sh`.
16. **Repositório.** Apache-2.0, `README.md` em português e `README.en.md` curto, guia de contribuição, código de conduta, política de segurança, modelos de issue e PR, CI (vet, testes com `-race`, build para linux/amd64, linux/arm64 e darwin/arm64), lista de primeiras tarefas e página em `site/` com prints e vídeo do produto rodando, gerados da sessão real do terminal sem gravar a tela do computador.
17. **O resto passa direto.** (a) `GET /api/pedidos` com `X-Api-Key` e resposta `private`: a origem recebe o cabeçalho, o cliente recebe o mesmo status que receberia sem o edgeling e nada é armazenado; (b) origem que só comprime com gzip: cliente com `Accept-Encoding: gzip, br` recebe `Content-Encoding: gzip`, e cliente sem `Accept-Encoding` recebe o corpo sem compressão; (c) resposta só com `Last-Modified`, sem `Cache-Control` nem `Expires`, nunca é servida do cache.

## Fora da v1

- HTTP/3 (a biblioteca padrão do Go 1.27 não traz servidor HTTP/3).
- Compressão ou transformação de conteúdo no nó (gzip, brotli, imagens).
- WAF, limite de taxa e proteção contra bots.
- DNS, roteamento geográfico e anycast: quem distribui clientes entre nós é o DNS ou o balanceador da pessoa.
- ACME em cluster (exige DNS-01 ou armazenamento compartilhado). Cluster usa certificado de arquivo.
- Descoberta automática de nós. A lista é estática.
- Réplica de objetos entre nós.
- Armazenar respostas parciais (`206`) e preencher o objeto em segundo plano num Range sem cache.
- Purge suave, pré-aquecimento por URL, regras de reescrita, TTL forçado por caminho e normalização de query.
- Frescor heurístico: resposta sem `s-maxage`, `max-age` ou `Expires` não é armazenada.
- Várias origens por site com failover e health check de origem.
- Painel web. Na v1 a visão é pelas métricas.
- Windows.

## Depende de terceiros ou do dono

- Certificado real do Let's Encrypt exige domínio e IP público. Na v1 o ACME é provado com Pebble.
- Teste do serviço systemd só roda em Linux. O Docker desta máquina está desligado; a prova fica no job de CI.
- Cluster é provado com 3 processos na mesma máquina, não com servidores em redes diferentes.
- A suíte `cache-tests` roda com um patch de poucas linhas (`qa/cache-tests.patch`): ela identifica cada requisição por cabeçalhos próprios (`Req-Num`, `Test-ID`, `Test-Name`), que para o edgeling são desconhecidos e levariam tudo para a passagem direta. O patch leva esses dados em `User-Agent`, prende o servidor da suíte em `127.0.0.1` e corrige o cliente dela nos testes de `1xx`, que não rodam no Node 24.
