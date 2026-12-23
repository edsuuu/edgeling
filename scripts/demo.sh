#!/usr/bin/env bash
# Sobe uma origem de mentira e o edgeling na frente dela, e mostra uma falta seguida de um acerto.
# Usa as portas 4150 (origem), 4151 (público) e 4152 (admin) em 127.0.0.1.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/lib.sh

export GOMAXPROCS="${GOMAXPROCS:-2}" GOFLAGS="${GOFLAGS:--p=2}"
pause="${EDGELING_DEMO_PAUSA:-1}"

require_free_port 4150 4151 4152
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)

echo "compilando o edgeling..."
go build -o "$WORK/edgeling" ./cmd/edgeling

cat >"$WORK/origem.py" <<'PY'
import http.server
import sys


class Origem(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        with open(sys.argv[1], "a") as registro:
            registro.write(self.path + "\n")
        corpo = "olá da origem\n".encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Content-Length", str(len(corpo)))
        self.send_header("Cache-Control", "max-age=60")
        self.end_headers()
        self.wfile.write(corpo)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("127.0.0.1", 4150), Origem).serve_forever()
PY

cat >"$WORK/edgeling.toml" <<TOML
[server]
http = "127.0.0.1:4151"
admin = "127.0.0.1:4152"

[cache]
dir = "$WORK/cache"

[[site]]
hosts = ["demo.test"]
origin = "http://127.0.0.1:4150"
TOML

start python3 "$WORK/origem.py" "$WORK/origem.log"
start "$WORK/edgeling" run -c "$WORK/edgeling.toml" >"$WORK/edgeling.log"
wait_port 4150
wait_port 4151
wait_port 4152

request() {
    printf '\n\033[33m$ curl -i http://demo.test:4151/\033[0m\n'
    curl -sS -i --noproxy '*' --resolve demo.test:4151:127.0.0.1 http://demo.test:4151/ | tee "$WORK/$1"
    sleep "$pause"
}

fail() {
    echo "FALHOU: $1" >&2
    cat "$WORK/edgeling.log" >&2
    exit 1
}

request first
request second

grep -q '^Cache-Status: edgeling; fwd=miss; stored' "$WORK/first" || fail "a primeira requisição não foi uma falta armazenada"
grep -q '^Cache-Status: edgeling; hit' "$WORK/second" || fail "a segunda requisição não foi um acerto"
grep -q '^Age: ' "$WORK/second" || fail "o acerto veio sem Age"

fetches=$(wc -l <"$WORK/origem.log" | tr -d ' ')
[[ $fetches == 1 ]] || fail "a origem recebeu $fetches requisições"

printf '\n\033[33m$ curl http://127.0.0.1:4152/metrics | grep edgeling_requests_total\033[0m\n'
curl -sS --noproxy '*' http://127.0.0.1:4152/metrics | grep '^edgeling_requests_total'
sleep "$pause"

printf '\nOK: 1 miss, 1 hit, origem=%s\n' "$fetches"
