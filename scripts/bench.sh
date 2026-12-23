#!/usr/bin/env bash
# Mede o critério 15: acerto de um objeto de 10 KB com GOMAXPROCS=2 em loopback, pelo menos 5.000 req/s e p99 abaixo
# de 50 ms. O gerador de carga (internal/e2e/load) roda na mesma máquina e disputa processador com o edgeling.
# Usa as portas 4150 (origem), 4151 (público) e 4152 (admin) em 127.0.0.1.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/lib.sh

export GOMAXPROCS="${GOMAXPROCS:-2}" GOFLAGS="${GOFLAGS:--p=2}"

require_free_port 4150 4151 4152
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)

echo "compilando..."
go build -o "$WORK/edgeling" ./cmd/edgeling
go build -o "$WORK/load" ./internal/e2e/load

cat >"$WORK/edgeling.toml" <<TOML
[server]
http = "127.0.0.1:4151"
admin = "127.0.0.1:4152"

[cache]
dir = "$WORK/cache"

[[site]]
hosts = ["bench.test"]
origin = "http://127.0.0.1:4150"
TOML

# O log de acesso vai para arquivo, como num serviço de verdade: escrevê-lo faz parte do custo medido.
start "$WORK/edgeling" run -c "$WORK/edgeling.toml" >"$WORK/edgeling.log"
wait_port 4151

"$WORK/load" "$@" || {
    grep -v '"msg":"requisição"' "$WORK/edgeling.log" | tail -20 >&2
    exit 1
}
