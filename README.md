# edgeling

Cache HTTP na frente do seu site, no seu servidor. Um binário Go, sem banco e sem serviço auxiliar: HTTPS, cache conforme a RFC 9111, purge, métricas Prometheus e vários nós dividindo o cache.

[Página do projeto](https://edsuuu.github.io/edgeling/) · [English version](README.en.md) · [Todas as opções](docs/configuracao.md) · [Limites conhecidos](#limites-conhecidos)

![Quatro pedidos desenhados como voltas na escala do tempo: 129,7 ms na falta, 0,8 ms no acerto, 128,9 ms depois do purge e 127,7 ms na passagem direta](docs/evidencias/design/dark-1440-dobra.png)

Tempos medidos em uma máquina só, com uma origem de teste que espera 120 ms. Mediana de 21 pedidos pelo `curl`.

O edgeling só guarda o que a origem manda guardar (`s-maxage`, `max-age` ou `Expires`). O resto passa direto. Requisição com cabeçalho que ele não conhece (uma chave de API, `X-Requested-With`) chega à origem com ele e não é respondida com o cache de outra pessoa.

## Instalação em 5 passos

Precisa de Go 1.27 e, para este teste, de Python 3 fazendo o papel do seu site. Usa só `127.0.0.1`, nas portas 4150 a 4152.

1. Compile.

```sh
git clone https://github.com/edsuuu/edgeling && cd edgeling
go build -trimpath -o edgeling ./cmd/edgeling
```

2. Suba uma origem de teste, em outro terminal. Ela marca a resposta com `max-age=60`.

```sh
python3 -c '
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
class Origem(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Cache-Control", "max-age=60")
        self.send_header("Content-Length", "3")
        self.end_headers()
        self.wfile.write(b"oi\n")
ThreadingHTTPServer(("127.0.0.1", 4150), Origem).serve_forever()'
```

3. Escreva o `edgeling.toml` e o token do purge.

```sh
cat > edgeling.toml <<'TOML'
[server]
http = "127.0.0.1:4151"
admin = "127.0.0.1:4152"
admin_token_file = "admin.token"

[cache]
dir = "cache"

[[site]]
hosts = ["exemplo.test"]
origin = "http://127.0.0.1:4150"
TOML
(umask 077; openssl rand -hex 32 > admin.token)
```

4. Confira o arquivo e suba o edgeling.

```sh
./edgeling check -c edgeling.toml
./edgeling run -c edgeling.toml
```

5. Em outro terminal, peça duas vezes. A primeira resposta traz `fwd=miss; stored`, a segunda traz `hit`.

```sh
curl -s -D - -o /dev/null -H 'Host: exemplo.test' http://127.0.0.1:4151/ | grep -i cache-status
curl -s -D - -o /dev/null -H 'Host: exemplo.test' http://127.0.0.1:4151/ | grep -i cache-status
```

### Minha página não entra no cache

Toda resposta sai com o cabeçalho `Cache-Status`. Peça a página duas vezes e leia a segunda.

| O que você lê | O que significa | O que fazer |
|---|---|---|
| `edgeling; hit; ttl=…` | Saiu do cache | Nada |
| `edgeling; fwd=miss; stored` | Foi à origem e guardou | Peça de novo |
| `edgeling; fwd=miss` sem `stored` | A resposta não pode ser guardada | A origem precisa mandar `max-age`, `s-maxage` ou `Expires`. Com `Set-Cookie`, `private`, `no-store` ou `Vary: *` ela nunca é guardada. `HEAD` (`curl -I`) e `Range` sem o objeto em cache também aparecem assim: confira com `GET` |
| `edgeling; fwd=bypass; detail="header:nome"` | Passagem direta: chegou um cabeçalho que o edgeling não conhece | Ver abaixo |
| `edgeling; fwd=bypass` | Método diferente de `GET` e `HEAD`, `GET` com corpo, WebSocket ou `Cache-Control: no-store` no pedido | É o esperado |
| `edgeling; fwd=stale` | O objeto venceu e foi preciso voltar à origem | Aumente o prazo se isso for cedo demais |

**Passagem direta** quer dizer que o pedido vai à origem com o cabeçalho desconhecido e a resposta vale só para quem pediu. Três saídas:

- A resposta muda conforme o cabeçalho: ponha o nome em `forward_headers`. Ele passa a fazer parte da chave do cache.
- O cabeçalho é ruído, como o id de rastreio que um balanceador injeta: ponha em `drop_headers`. Ele é removido antes de chegar à origem.
- A origem já sabe disso: mande `Vary` citando o cabeçalho.

```toml
[[site]]
hosts = ["exemplo.com"]
origin = "http://127.0.0.1:3000"
forward_headers = ["X-Requested-With"]
drop_headers = ["X-Amzn-Trace-Id"]
```

## Em produção

`edgeling.toml` mínimo, em um servidor:

```toml
[server]
http = ":80"

[cache]
dir = "/var/cache/edgeling"
max_size = "20GB"

[[site]]
hosts = ["exemplo.com"]
origin = "http://127.0.0.1:3000"
```

Aponte o DNS do site para o servidor. Para HTTPS, `tls.mode = "files"` (seu certificado) ou `"acme"` (Let's Encrypt), em [docs/configuracao.md](docs/configuracao.md). `systemctl reload` ou `SIGHUP` troca sites e certificados sem derrubar conexões.

No Linux com systemd, `deploy/install.sh` baixa o binário de uma release, confere o SHA-256 e instala o serviço.

Enquanto não houver release publicada, instale à mão. Compile no servidor (passo 1 acima), grave o `edgeling.toml` de produção como `producao.toml` na pasta do repositório e rode:

```sh
sudo useradd --system --user-group --no-create-home --shell /usr/sbin/nologin edgeling
sudo install -m 0755 edgeling /usr/local/bin/edgeling
sudo install -m 0644 deploy/edgeling.service /etc/systemd/system/edgeling.service
sudo install -d -m 0755 /etc/edgeling
sudo install -m 0640 -g edgeling producao.toml /etc/edgeling/edgeling.toml
sudo -u edgeling /usr/local/bin/edgeling check -c /etc/edgeling/edgeling.toml
sudo systemctl daemon-reload
sudo systemctl enable --now edgeling
```

A unidade roda como o usuário `edgeling` e cria `/var/cache/edgeling` sozinha. Certificados e o `admin.token`, se houver, também precisam ser legíveis por esse usuário.

## Purge

Precisa de `server.admin_token_file`. O `200` só sai depois de gravado em disco, e nenhum pedido novo recebe o conteúdo anterior.

```sh
./edgeling purge -c edgeling.toml --url http://exemplo.test/
./edgeling purge -c edgeling.toml --tag produto-42     # Surrogate-Key ou Cache-Tag da origem
./edgeling purge -c edgeling.toml --prefix http://exemplo.test/blog/
./edgeling purge -c edgeling.toml --all
```

`--url` e `--prefix` comparam os bytes do caminho como o navegador os envia. Pela API: `POST /purge` no endereço de admin, com `Authorization: Bearer <token>` e `{"url": "…"}`, `{"tag": "…"}`, `{"prefix": "…"}` ou `{"all": true}`.

## Métricas

`GET /metrics` no endereço de admin (`127.0.0.1:9180` por padrão), em texto Prometheus. `GET /healthz` responde se o serviço está de pé.

- `edgeling_requests_total{site,cache}`: acerto, falta, antigo, revalidado, passagem direta, coalescido, encaminhado e erro.
- `edgeling_origin_requests_total{site,code}`, `edgeling_origin_duration_seconds`, `edgeling_origin_blocked_total`.
- `edgeling_store_bytes`, `edgeling_store_objects`, `edgeling_store_evictions_total`, `edgeling_store_errors_total`.
- `edgeling_request_duration_seconds`, `edgeling_response_bytes_total`, `edgeling_purges_total`, `edgeling_guard_rejected_total`.
- Em cluster, `edgeling_peer_up{peer}` e `edgeling_peer_forward_total{peer,result}`.

O log de acesso sai em JSON na saída padrão.

## Vários nós

O mesmo binário em cada servidor. Cada objeto tem um nó dono; purge e `POST` em um nó valem em todos; se o dono cai, outro atende.

```sh
mkdir -p certs
./edgeling cluster init -dir certs
./edgeling cluster cert -dir certs --host 10.0.0.1     # um por nó
```

```toml
[cluster]
self = "10.0.0.1:9181"
peers = ["10.0.0.2:9181", "10.0.0.3:9181"]
ca_file = "/etc/edgeling/cluster-ca.pem"
cert_file = "/etc/edgeling/10.0.0.1.pem"
key_file = "/etc/edgeling/10.0.0.1.key"
```

Cada nó é escrito em `peers` dos outros exatamente como em `self`. A porta do cluster fica aberta só entre os nós. `scripts/cluster-demo.sh` sobe três nós nesta máquina e derruba o dono no meio do tráfego.

## Modelo de segurança

- **Envenenamento de cache.** A chave usa os mesmos bytes enviados à origem. `X-Forwarded-*`, `X-Original-URL` e os cabeçalhos de troca de método do cliente não chegam à origem em `GET`. Cabeçalho desconhecido segue, mas a resposta só é compartilhada se ele estiver na chave. `Host` fora da configuração recebe `421`.
- **O que depende da sua origem.** Se a resposta muda conforme `Cookie`, `User-Agent`, `Accept`, `Accept-Language`, `Referer` ou `Sec-Fetch-*`, ela precisa declarar `Vary`. Sem isso, a resposta de um visitante pode ser entregue a outro.
- **SSRF.** A origem vem só do arquivo. Nome que resolve para loopback, rede privada ou link-local é recusado na conexão, salvo `allow_private_origin = true`; IP escrito em `origin` vale. Redirecionamento da origem não é seguido.
- **Sessão.** Resposta com `Set-Cookie` nunca é guardada, e `Authorization` segue a RFC 9111 §3.5.
- **Admin e cluster.** Admin em loopback, token no purge; entre nós, TLS mútuo.

Para relatar uma falha, veja [SECURITY.md](SECURITY.md).

## Limites conhecidos

Cache:

- Sem `s-maxage`, `max-age` ou `Expires`, nada é guardado. Não há frescor por heurística.
- `s-maxage` proíbe servir o conteúdo vencido: `s-maxage=60, stale-while-revalidate=300` nunca serve o antigo. Para isso, use `max-age`.
- Página `private` ou `no-cache` com `ETag` volta sempre inteira (`200`), porque o condicional do cliente não segue para a origem.
- `Range` sem o objeto em cache passa direto e não o preenche.
- Uma tag além da 64ª de um objeto é ignorada.

Rede e origem:

- Origem por nome que resolve para rede interna, como `localhost`, precisa de `allow_private_origin` ou de IP literal.
- Origem que fecha conexão parada antes de 4 s pode causar `502` em uma escrita.
- Cliente que leva mais de 60 s para receber um pedaço de até 32 KB é cortado, quando a resposta de um `GET` vem da origem. No acerto, na escrita (`POST` e parecidos), no WebSocket e no pedido com `no-store` não há esse prazo.
- Resposta com prazo e sem `Content-Length` que passa de `max_object_size`, ou que enche o cache no meio, chega a todos os que estão na mesma busca no ritmo do mais lento. Quem para de ler cai nos 60 s acima, mas quem lê devagar, sem parar, segura os outros até o fim. Se a origem mandar `Content-Length`, isso não acontece: cada cliente faz a própria busca.
- Pedido HTTP/1.1 com corpo `chunked` fecha a conexão depois da resposta.
- `X-Real-IP` e parecidos seguem com o valor do cliente. Na origem, confie só em `X-Forwarded-For`.

Cluster:

- Resposta que já começou a vir do nó dono é cortada se ele cair: o cliente precisa pedir de novo. Quem estava ligado direto ao nó que caiu também.
- Nó que reinicia num cluster com escritas pode voltar com o cache frio.
- Se todos os nós que sabem de uma escrita estiverem fora quando um ausente voltar, ele serve o antigo até um deles voltar ou o prazo acabar. Rode `edgeling purge --all` no nó que voltou.
- Nó isolado que continua recebendo clientes serve o que tem até a rede voltar.
- Tirar `[cluster]` de um nó e depois repor não avisa os outros do intervalo: rode `purge --all`.

Fora da v1: HTTP/3, compressão ou transformação no nó, WAF e limite de taxa, DNS e anycast, ACME em cluster, descoberta de nós, réplica de objetos, purge suave e pré-aquecimento, regras de reescrita, TTL forçado por caminho, normalização de query, várias origens por site com health check, painel web e Windows.

### O que ainda não foi testado

- A unidade systemd e o `install.sh` em Linux de verdade fora do job do CI.
- Let's Encrypt real e renovação de certificado (o ACME foi testado contra o Pebble local).
- Nós em máquinas ou redes diferentes, IPv6 entre nós, queda de energia e partição de rede.
- Os workflows deste repositório no GitHub.

## Desenvolvimento

```sh
go test -race -tags acme ./...   # o teste do ACME usa as portas 4150 a 4152
./scripts/demo.sh            # falta e acerto
./scripts/cluster-demo.sh    # três nós
./scripts/cache-tests.sh     # suíte http-tests/cache-tests (precisa de Node e rede)
./scripts/check-repo.sh      # o que o CI confere
```

[CONTRIBUTING.md](CONTRIBUTING.md) · [primeiras tarefas](docs/primeiras-tarefas.md) · [arquitetura](docs/arquitetura.md) · licença [Apache-2.0](LICENSE)
