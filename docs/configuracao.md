# Configuração

Um arquivo TOML, passado com `-c` (padrão: `edgeling.toml`). Chave desconhecida é erro. `edgeling check -c edgeling.toml` valida sem abrir portas. O exemplo comentado está em [edgeling.example.toml](../edgeling.example.toml).

Só `[[site]]` muda com `SIGHUP` (`systemctl reload`), junto com os arquivos de certificado. Mudar `[server]`, `[cache]`, `[tls]` ou `[cluster]` pede reinício, e a recarga inteira é recusada.

## [server]

| Opção | Padrão | O que faz e o limite |
|---|---|---|
| `http` | `:80` | Endereço HTTP. Com TLS ligado continua servindo os sites sem `redirect_http`. |
| `https` | `:443` | Usado quando `tls.mode` não é `off`. |
| `admin` | `127.0.0.1:9180` | `/metrics`, `/healthz` e `/purge`. Deixe em loopback: `/metrics` não pede token. |
| `admin_token_file` | vazio | Sem ele o purge responde `401`. Arquivo ausente ou vazio impede a subida. Trocar o token pede reinício. |

## [cache]

| Opção | Padrão | O que faz e o limite |
|---|---|---|
| `dir` | obrigatório | Objetos, diário de purge e certificados ACME. Apagar a pasta perde o cache e os certificados. |
| `max_size` | `1GB` | Unidades decimais (`KB`, `MB`, `GB`, `TB`). Conta corpos, metadados e escritas em andamento; o `purge.log` (uns 15 MB no pior caso) fica fora. Cheio, sai o menos usado. |
| `max_object_size` | `100MB` | Objeto maior é entregue inteiro e não é guardado. |

## [tls]

| Opção | Padrão | O que faz e o limite |
|---|---|---|
| `mode` | `off` | `off`, `files` ou `acme`. Com `files`, cada certificado precisa valer para todos os `hosts` do site. Conexão sem SNI ou com nome fora da configuração falha. |
| `acme_email` | vazio | Contato no Let's Encrypt. O `acme` usa TLS-ALPN-01 (porta 443 aberta para a internet), só funciona com um servidor e não aceita IP nem nome sem ponto. |

## [[site]]

| Opção | Padrão | O que faz e o limite |
|---|---|---|
| `hosts` | obrigatório | Nomes atendidos. Fora deles a resposta é `421`. |
| `origin` | obrigatório | `http://host:porta` ou `https://host:porta`, sem caminho. Uma origem por site, sem health check. |
| `origin_host` | o do cliente | `Host` enviado à origem. |
| `origin_ca_file` | vazio | CA própria para origem em `https`. |
| `allow_private_origin` | `false` | Libera origem escrita por nome que resolve para rede interna (`localhost`, `app.internal`). IP escrito em `origin` não precisa. |
| `ignore_client_cache_control` | `false` | Ignora `Cache-Control` do cliente, inclusive `no-store`, como as CDNs comerciais. Quem recarrega a página não força mais ida à origem. |
| `forward_headers` | vazio | Cabeçalhos que seguem para a origem e entram na chave. Cada valor diferente é uma variante (teto de 64 por URL): não use com valor único por visitante. |
| `drop_headers` | vazio | Cabeçalhos removidos antes de chegar à origem. A origem deixa de vê-los. |
| `cert_file`, `key_file` | vazio | Com `tls.mode = "files"`. Trocados no `SIGHUP`. |
| `redirect_http` | `false` | `308` do HTTP para o HTTPS. |

Nomes já tratados pelo edgeling (`Cookie`, `Accept`, `Authorization`, `X-Forwarded-*` e outros) são recusados nas duas listas. Para `Cookie`, `User-Agent`, `Accept`, `Accept-Language`, `Referer` e `Sec-Fetch-*`, quem separa as variantes é a origem, com `Vary`.

## [cluster]

Omitida, o edgeling roda sozinho.

| Opção | Padrão | O que faz e o limite |
|---|---|---|
| `self` | obrigatório | Endereço deste nó, como os outros o alcançam. É o nome dele. |
| `peers` | obrigatório | Lista estática dos outros nós, escritos como o `self` de cada um. |
| `routing` | `hash` | `hash` divide o cache; `none` só propaga purge e escrita. |
| `ca_file`, `cert_file`, `key_file` | obrigatórios | De `edgeling cluster init` e `edgeling cluster cert`. Valem 10 anos; a troca pede reinício. |

Os limites de cluster estão no [README](../README.md#limites-conhecidos). Para cabeçalhos de resposta da origem: `s-maxage` proíbe servir o antigo, então `stale-while-revalidate` e `stale-if-error` só valem com `max-age`. `CDN-Cache-Control` (RFC 9213) vale no lugar de `Cache-Control`.
