#!/usr/bin/env bash
# Roda o edgeling de verdade em quatro cenas e grava cada uma em qa/tmp/*.cast com qa/gravar.py. O número no nome dá a
# ordem no vídeo; qa/capturar.mjs o tira do nome do print. O comando mostrado na tela é o mesmo que o shell executa.
# Usa as portas 4150 (origem) e 4151 a 4159 (público, admin e cluster de cada nó) em 127.0.0.1.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/lib.sh

export GOMAXPROCS="${GOMAXPROCS:-2}" GOFLAGS="${GOFLAGS:--p=2}"
repo=$PWD

require_free_port 4150 4151 4152 4153 4154 4155 4156 4157 4158 4159
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)
mkdir -p qa/tmp

echo "compilando o edgeling..."
go build -trimpath -o "$WORK/edgeling" ./cmd/edgeling

# A loja de mentira: um produto com o preço lido de preco.txt, e cada busca anotada em buscas.log.
cat >"$WORK/origem.py" <<'PY'
import http.server
import pathlib


class Loja(http.server.BaseHTTPRequestHandler):
    server_version, sys_version = "loja", ""

    def do_GET(self):
        with open("buscas.log", "a") as registro:
            registro.write(f"GET {self.path}\n")
        preco = pathlib.Path("preco.txt").read_text().strip()
        corpo = f'{{"produto": "caneca esmaltada", "preco": "{preco}"}}\n'.encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(corpo)))
        self.send_header("Cache-Control", "max-age=600")
        self.send_header("Surrogate-Key", "produto-42")
        self.end_headers()
        self.wfile.write(corpo)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("127.0.0.1", 4150), Loja).serve_forever()
PY

cd "$WORK"
echo "39,90" >preco.txt
echo "token-de-exemplo" >admin.token

cat >edgeling.toml <<'TOML'
[server]
http = "127.0.0.1:4151"
admin = "127.0.0.1:4152"
admin_token_file = "admin.token"

[cache]
dir = "cache"

[[site]]
hosts = ["loja.test"]
origin = "http://127.0.0.1:4150"
TOML

# Disponíveis dentro das cenas, que rodam num bash próprio dentro do pty.
titulo() {
    printf '\033[1;32m# %s\033[0m\n' "$1"
    sleep 1.2
}

mostrar() {
    printf '\033[32m$\033[0m %s\n' "$1"
    sleep 0.4
    eval "$1"
    sleep 1.4
}

cena_falta_acerto() {
    titulo "A origem marcou max-age=600. O mesmo produto, pedido duas vezes:"
    mostrar "curl -si -H 'Host: loja.test' http://127.0.0.1:4151/produtos/42"
    mostrar "curl -si -H 'Host: loja.test' http://127.0.0.1:4151/produtos/42"
    titulo "Buscas que chegaram à origem:"
    mostrar "cat buscas.log"
}

pede() { curl -s -D - -H 'Host: loja.test' "http://127.0.0.1:${1:-4151}/produtos/42" | grep -E 'Cache-Status|preco'; }

cena_purge() {
    titulo "A loja mudou o preço, mas o edgeling tem cópia válida por 10 minutos."
    mostrar "echo '49,90' > preco.txt"
    mostrar "curl -s -D - -H 'Host: loja.test' http://127.0.0.1:4151/produtos/42 | grep -E 'Cache-Status|preco'"
    titulo "A origem marcou o produto com Surrogate-Key: produto-42. Purge por tag:"
    mostrar "./edgeling purge -c edgeling.toml --tag produto-42"
    mostrar "curl -s -D - -H 'Host: loja.test' http://127.0.0.1:4151/produtos/42 | grep -E 'Cache-Status|preco'"
    mostrar "curl -s -D - -H 'Host: loja.test' http://127.0.0.1:4151/produtos/42 | grep -E 'Cache-Status|preco'"
}

cena_metricas() {
    titulo "Um pedido com cabeçalho que o edgeling não conhece passa direto:"
    mostrar "curl -s -D - -o /dev/null -H 'Host: loja.test' -H 'X-Api-Key: exemplo' http://127.0.0.1:4151/produtos/42 | grep Cache-Status"
    titulo "Tudo o que aconteceu, no /metrics do endereço de admin:"
    mostrar "curl -s http://127.0.0.1:4152/metrics | grep -E '^edgeling_(requests|origin_requests|store|purges)'"
}

cena_cluster() {
    local dono node
    titulo "Três nós, uma origem. O mesmo produto, pedido aos três:"
    mostrar "for p in 4151 4154 4157; do curl -s -o /dev/null -H 'Host: loja.test' -w \"porta \$p: %{http_code} %header{cache-status}\\n\" http://127.0.0.1:\$p/produtos/42; done"
    mostrar "wc -l < buscas.log    # buscas na origem"
    for node in 1 2 3; do
        curl -s "http://127.0.0.1:$((4149 + 3 * node))/metrics" | grep -q '^edgeling_store_objects 1$' && dono=$node
    done
    titulo "O nó $dono é o dono do objeto. Ele morre sem aviso:"
    mostrar "kill -9 \$(cat no$dono.pid)"
    local vivos
    vivos=$(for node in 1 2 3; do [[ $node == "$dono" ]] || printf '%s ' $((4148 + 3 * node)); done)
    mostrar "for p in ${vivos% }; do curl -s -o /dev/null -H 'Host: loja.test' -w \"porta \$p: %{http_code} %header{cache-status}\\n\" http://127.0.0.1:\$p/produtos/42; done"
    titulo "Preço novo e purge em um só nó. Vale nos dois que estão de pé:"
    mostrar "echo '44,90' > preco.txt"
    node=$((dono == 1 ? 2 : 1))
    mostrar "./edgeling purge -c no$node.toml --url http://loja.test/produtos/42"
    mostrar "for p in ${vivos% }; do curl -s -H 'Host: loja.test' http://127.0.0.1:\$p/produtos/42; done"
}

export -f titulo mostrar pede cena_falta_acerto cena_purge cena_metricas cena_cluster

gravar() {
    python3 "$repo/qa/gravar.py" "$repo/qa/tmp/$1.cast" -- bash -c "$2"
}

start python3 origem.py
start ./edgeling run -c edgeling.toml >edgeling.log
single=$!
wait_port 4150
wait_port 4151
wait_port 4152

gravar 1-falta-acerto cena_falta_acerto
gravar 2-purge cena_purge
gravar 4-metricas cena_metricas

grep -q '"preco": "49,90"' <(pede) || { echo "FALHOU: o purge não trouxe o preço novo" >&2; exit 1; }

kill "$single"
wait "$single" 2>/dev/null || true
: >buscas.log

./edgeling cluster init -dir . >/dev/null
./edgeling cluster cert -dir . --host 127.0.0.1 >/dev/null

for node in 1 2 3; do
    peers=""
    for other in 1 2 3; do
        [[ $other == "$node" ]] || peers+="\"127.0.0.1:$((4150 + 3 * other))\", "
    done
    cat >"no$node.toml" <<TOML
[server]
http = "127.0.0.1:$((4148 + 3 * node))"
admin = "127.0.0.1:$((4149 + 3 * node))"
admin_token_file = "admin.token"

[cache]
dir = "cache$node"

[[site]]
hosts = ["loja.test"]
origin = "http://127.0.0.1:4150"

[cluster]
self = "127.0.0.1:$((4150 + 3 * node))"
peers = [$peers]
ca_file = "cluster-ca.pem"
cert_file = "127.0.0.1.pem"
key_file = "127.0.0.1.key"
TOML
    start ./edgeling run -c "no$node.toml" >"no$node.log"
    echo "$!" >"no$node.pid"
done

# Espera cada nó enxergar os outros dois.
for node in 1 2 3; do
    wait_port "$((4149 + 3 * node))"
    for attempt in $(seq 300); do
        [[ $(curl -s "http://127.0.0.1:$((4149 + 3 * node))/metrics" | grep -c '^edgeling_peer_up.* 1$') == 2 ]] && break
        [[ $attempt -lt 300 ]] || { echo "FALHOU: o nó $node não viu os outros" >&2; exit 1; }
        sleep 0.1
    done
done

gravar 3-cluster cena_cluster

! grep -lE "/(Users|home)/" "$repo"/qa/tmp/*.cast || { echo "FALHOU: gravação com caminho pessoal" >&2; exit 1; }
echo "cenas gravadas em qa/tmp/"
