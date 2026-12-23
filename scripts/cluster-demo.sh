#!/usr/bin/env bash
# Prova o critério 12 com uma origem e três nós de verdade nesta máquina: uma busca só na origem, nenhum 5xx quando o
# dono do objeto morre, e purge e POST valendo em todos, inclusive em quem estava fora.
# Usa as portas 4150 (origem) e 4151 a 4159 (público, admin e cluster de cada nó) em 127.0.0.1.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/lib.sh

export GOMAXPROCS="${GOMAXPROCS:-2}" GOFLAGS="${GOFLAGS:--p=2}"

require_free_port 4150 4151 4152 4153 4154 4155 4156 4157 4158 4159
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)

fail() {
    echo "FALHOU: $1" >&2
    tail -n 20 "$WORK"/no*.log >&2 || true
    exit 1
}

echo "compilando o edgeling..."
go build -o "$WORK/edgeling" ./cmd/edgeling

# O GET devolve o conteúdo de corpo.txt; o POST o troca por "publicado".
cat >"$WORK/origem.py" <<'PY'
import http.server
import pathlib
import sys

pasta = pathlib.Path(sys.argv[1])


class Origem(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        with open(pasta / "buscas.log", "a") as registro:
            registro.write(self.path + "\n")
        self.responde((pasta / "corpo.txt").read_bytes())

    def do_POST(self):
        (pasta / "corpo.txt").write_text("publicado")
        self.responde(b"ok")

    def responde(self, corpo):
        self.send_response(200)
        self.send_header("Content-Length", str(len(corpo)))
        self.send_header("Cache-Control", "max-age=600")
        self.end_headers()
        self.wfile.write(corpo)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("127.0.0.1", 4150), Origem).serve_forever()
PY

printf 'primeiro' >"$WORK/corpo.txt"
printf 'token-da-demo' >"$WORK/admin.token"
"$WORK/edgeling" cluster init -dir "$WORK" >/dev/null
"$WORK/edgeling" cluster cert -dir "$WORK" --host 127.0.0.1 >/dev/null

public_port() { echo $((4148 + 3 * $1)); }
admin_port() { echo $((4149 + 3 * $1)); }
cluster_port() { echo $((4150 + 3 * $1)); }

for node in 1 2 3; do
    peers=""
    for other in 1 2 3; do
        [[ $other == "$node" ]] || peers+="\"127.0.0.1:$(cluster_port "$other")\", "
    done
    cat >"$WORK/no$node.toml" <<TOML
[server]
http = "127.0.0.1:$(public_port "$node")"
admin = "127.0.0.1:$(admin_port "$node")"
admin_token_file = "$WORK/admin.token"

[cache]
dir = "$WORK/cache$node"

[[site]]
hosts = ["demo.test"]
origin = "http://127.0.0.1:4150"

[cluster]
self = "127.0.0.1:$(cluster_port "$node")"
peers = [$peers]
ca_file = "$WORK/cluster-ca.pem"
cert_file = "$WORK/127.0.0.1.pem"
key_file = "$WORK/127.0.0.1.key"
TOML
done

NODE_PIDS=()

start_node() {
    start "$WORK/edgeling" run -c "$WORK/no$1.toml" >>"$WORK/no$1.log"
    NODE_PIDS[$1]=$!
}

kill_node() {
    { kill -9 "${NODE_PIDS[$1]}" && wait "${NODE_PIDS[$1]}"; } 2>/dev/null || true
}

metric() {
    curl -sS --noproxy '*' "http://127.0.0.1:$(admin_port "$1")/metrics" | grep "^$2" || true
}

# Espera os três se encaminharem requisições.
wait_cluster() {
    local node attempt up
    for node in 1 2 3; do
        wait_port "$(admin_port "$node")"
        for attempt in $(seq 300); do
            up=$(metric "$node" edgeling_peer_up | grep -c ' 1$' || true)
            [[ $up == 2 ]] && continue 2
            sleep 0.1
        done
        fail "o nó $node não viu os outros dois"
    done
}

# Imprime o status e deixa o corpo em $WORK/resposta.N, do nó N.
request() {
    curl -sS --noproxy '*' --max-time 30 -o "$WORK/resposta.$1" -w '%{http_code}' "${@:2}" \
        --resolve "demo.test:$(public_port "$1"):127.0.0.1" "http://demo.test:$(public_port "$1")/artigo" || true
}

# Pede a cada nó e imprime quantos trouxeram o corpo esperado.
seen_in() {
    local node count=0
    for node in 1 2 3; do
        [[ $(request "$node") == 200 && $(cat "$WORK/resposta.$node") == "$1" ]] && count=$((count + 1))
    done
    echo "$count"
}

fetches() { wc -l <"$WORK/buscas.log" | tr -d ' '; }

start python3 "$WORK/origem.py" "$WORK"
wait_port 4150
for node in 1 2 3; do start_node "$node"; done
wait_cluster

echo "30 requisições, alternando os 3 nós"
for i in $(seq 0 29); do
    [[ $(request $((i % 3 + 1))) == 200 ]] || fail "uma das 30 requisições não deu 200"
done
echo "origem=$(fetches)"
[[ $(fetches) == 1 ]] || fail "a origem recebeu mais de uma busca"

owner=""
for node in 1 2 3; do
    [[ $(metric "$node" edgeling_store_objects) == "edgeling_store_objects 1" ]] && owner=$node
done
[[ -n $owner ]] || fail "nenhum nó guardou o objeto"
survivors=$(echo 1 2 3 | tr -d "$owner")

echo "kill -9 no nó $owner, dono do objeto, no meio de 200 requisições, e mais 30 aos outros dois"
export WORK
export -f request public_port
: >"$WORK/durante"
for i in $(seq 100); do echo $survivors; done | xargs -n 1 -P 8 bash -c 'printf "%s\n" "$(request "$1")"' _ >>"$WORK/durante" 2>/dev/null &
traffic=$!
# Por contagem, e não por tempo: uma máquina rápida termina as 200 antes de qualquer pausa fixa.
for attempt in $(seq 1000); do
    [[ $(wc -l <"$WORK/durante") -ge 20 ]] && break
    sleep 0.01
done
[[ -s $WORK/durante && $(wc -l <"$WORK/durante") -lt 200 ]] || fail "o nó não morreria no meio do tráfego"
kill_node "$owner"
wait "$traffic"
[[ $(wc -l <"$WORK/durante") -eq 200 ]] || fail "nem todas as 200 requisições terminaram"
errors=$(grep -vc '^200$' "$WORK/durante" || true)
for i in $(seq 15); do
    for node in $survivors; do
        status=$(request "$node")
        [[ $status == 200 ]] || { errors=$((errors + 1)); echo "nó $node: $status"; }
    done
done
echo "5xx=$errors depois da queda"
[[ $errors == 0 ]] || fail "um cliente viu a queda"

printf 'segundo' >"$WORK/corpo.txt"
set -- $survivors
echo "purge no nó $1 com o nó $owner fora"
"$WORK/edgeling" purge -c "$WORK/no$1.toml" --url http://demo.test/artigo
start_node "$owner"
wait_port "$(public_port "$owner")"
[[ $(request "$owner") == 200 && $(cat "$WORK/resposta.$owner") == segundo ]] || fail "o nó que voltou serviu o conteúdo de antes do purge"
echo "o nó $owner voltou com o conteúdo novo"
wait_cluster

[[ $(seen_in segundo) == 3 ]] || fail "os três deviam ter o segundo conteúdo"
printf 'terceiro' >"$WORK/corpo.txt"
[[ $(seen_in segundo) == 3 ]] || fail "sem purge, o cache devia continuar valendo"
echo "purge no nó 2"
"$WORK/edgeling" purge -c "$WORK/no2.toml" --url http://demo.test/artigo
seen=$(seen_in terceiro)
echo "purge visto em $seen/3"
[[ $seen == 3 ]] || fail "um nó serviu o conteúdo purgado"

echo "POST no nó 3"
[[ $(request 3 -X POST -d publicar) == 200 ]] || fail "o POST não deu 200"
seen=$(seen_in publicado)
echo "POST invalidou em $seen/3"
[[ $seen == 3 ]] || fail "um nó serviu o conteúdo de antes do POST"

printf 'antigo' >"$WORK/corpo.txt"
"$WORK/edgeling" purge -c "$WORK/no2.toml" --url http://demo.test/artigo
[[ $(seen_in antigo) == 3 ]] || fail "os três deviam ter o conteúdo de antes da escrita"
set -- $survivors
echo "kill -9 no nó $owner, POST no nó $1, kill -9 no nó $1, e o nó $owner volta só com o nó $2 de pé"
kill_node "$owner"
[[ $(request "$1" -X POST -d publicar) == 200 ]] || fail "o POST não deu 200"
kill_node "$1"
log="$WORK/no$owner.log"
synced=$(grep -c 'cluster sincronizado' "$log")
start_node "$owner"
# Sem pedir nada a ele: antes de sincronizar ele buscaria na origem e guardaria o conteúdo novo por cima do antigo.
for attempt in $(seq 300); do
    [[ $(grep -c 'cluster sincronizado' "$log") -gt $synced ]] && break
    [[ $attempt -lt 300 ]] || fail "o nó $owner não sincronizou"
    sleep 0.1
done
for node in "$owner" "$2"; do
    [[ $(request "$node") == 200 && $(cat "$WORK/resposta.$node") == publicado ]] || fail "o nó $node serviu o conteúdo de antes do POST que o nó $owner perdeu"
done
echo "POST perdido pelo nó $owner chegou a ele pelo nó $2"

echo "OK"
