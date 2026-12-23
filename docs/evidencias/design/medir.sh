#!/usr/bin/env bash
# Mede os quatro pedidos que a página desenha: falta, acerto, falta depois do purge e passagem direta.
# A origem de teste espera 120 ms antes de responder. Mediana de 21 pedidos de cada tipo, pelo time_total do curl.
# Portas 4150 (origem), 4151 (público) e 4152 (admin) em 127.0.0.1.
set -euo pipefail
cd "$(dirname "$0")/../../.."
source scripts/lib.sh

require_free_port 4150 4151 4152
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)
go build -o "$WORK/edgeling" ./cmd/edgeling

cat >"$WORK/origem.py" <<'PY'
import http.server, time


class Origem(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        time.sleep(0.12)
        corpo = b"artigo\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(corpo)))
        self.send_header("Cache-Control", "max-age=600")
        self.end_headers()
        self.wfile.write(corpo)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("127.0.0.1", 4150), Origem).serve_forever()
PY

printf 'token-de-medicao' >"$WORK/admin.token"
cat >"$WORK/edgeling.toml" <<TOML
[server]
http = "127.0.0.1:4151"
admin = "127.0.0.1:4152"
admin_token_file = "$WORK/admin.token"

[cache]
dir = "$WORK/cache"

[[site]]
hosts = ["demo.test"]
origin = "http://127.0.0.1:4150"
TOML

start python3 "$WORK/origem.py"
start "$WORK/edgeling" run -c "$WORK/edgeling.toml" >"$WORK/edgeling.log"
wait_port 4150
wait_port 4151
wait_port 4152

ask() {
    curl -sS --noproxy '*' -o /dev/null -D "$WORK/cabecalhos" -w '%{time_total}\n' "$@" \
        --resolve demo.test:4151:127.0.0.1 http://demo.test:4151/artigo
}

purge() { "$WORK/edgeling" purge -c "$WORK/edgeling.toml" --url http://demo.test/artigo >/dev/null; }

report() {
    sort -n "$WORK/tempos" | awk -v nome="$1" 'NR==11 {printf "%s: %.1f ms\n", nome, $1*1000}'
    grep -i -E '^(cache-status|age):' "$WORK/cabecalhos" | tr -d '\r'
}

measure() {
    local name=$1 before=$2
    shift 2
    : >"$WORK/tempos"
    for _ in $(seq 21); do
        $before
        ask "$@" >>"$WORK/tempos"
    done
    report "$name"
}

measure "falta" purge
ask >/dev/null
measure "acerto" true
measure "depois do purge" purge
measure "com X-Api-Key" true -H 'X-Api-Key: chave-de-teste'
