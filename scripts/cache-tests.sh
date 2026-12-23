#!/usr/bin/env bash
# Roda a suíte http-tests/cache-tests (RFC 9111) contra o edgeling e reprova o que qa/cache-tests-classifica.mjs reprovar.
# --controle põe um proxy sem cache no lugar do edgeling e exige a reprovação: prova de que a suíte sabe reprovar.
# Usa as portas 4150 (servidor da suíte), 4151 (edgeling) e 4152 (admin) em 127.0.0.1.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/lib.sh

export GOMAXPROCS="${GOMAXPROCS:-2}" GOFLAGS="${GOFLAGS:--p=2}"
commit=9cb211325a46d6708a1531b13537b625d8f58f30
mode="${1:-edgeling}"

if [[ $mode != edgeling && $mode != --controle ]]; then
    echo "uso: $0 [--controle]" >&2
    exit 2
fi

require_free_port 4150 4151 4152
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)
suite="$WORK/cache-tests"

echo "baixando a suíte em ${commit:0:7}..."
git init -q "$suite"
git -C "$suite" fetch -q --depth 1 https://github.com/http-tests/cache-tests.git "$commit"
git -C "$suite" checkout -q FETCH_HEAD
git -C "$suite" apply "$PWD/qa/cache-tests.patch"

# A suíte não traz package-lock.json. A única dependência que a execução usa (undici) vem travada de qa/.
cp qa/package.json qa/package-lock.json "$WORK/"
(cd "$WORK" && npm ci --ignore-scripts --no-audit --no-fund --loglevel=error)

if [[ $mode == --controle ]]; then
    go build -o "$WORK/nocache" ./internal/e2e/nocache
    start "$WORK/nocache" 127.0.0.1:4151 http://127.0.0.1:4150 2>"$WORK/proxy.log"
else
    go build -o "$WORK/edgeling" ./cmd/edgeling

    cat >"$WORK/edgeling.toml" <<TOML
[server]
http = "127.0.0.1:4151"
admin = "127.0.0.1:4152"

[cache]
dir = "$WORK/cache"

[[site]]
hosts = ["127.0.0.1"]
origin = "http://127.0.0.1:4150"
TOML

    start "$WORK/edgeling" run -c "$WORK/edgeling.toml" >"$WORK/proxy.log" 2>&1
fi

# Os npm_config_* são o que `npm run server` e `npm run cli` passariam à suíte.
start env npm_config_protocol=http npm_config_port=4150 npm_config_pidfile="$WORK/pid" \
    node "$suite/test-engine/server/server.mjs" >"$WORK/server.log" 2>&1
wait_port 4150
wait_port 4151

echo "rodando a suíte..."
env npm_config_base=http://127.0.0.1:4151 npm_config_id= npm_package_config_id= \
    node --no-warnings "$suite/test-engine/cli.mjs" >"$WORK/resultado.json"

if [[ -n ${CACHE_TESTS_RESULTADO:-} ]]; then
    cp "$WORK/resultado.json" "$CACHE_TESTS_RESULTADO"
fi

code=0
node qa/cache-tests-classifica.mjs "$suite" "$WORK/resultado.json" qa/cache-tests-esperado.json || code=$?

if [[ $mode == edgeling ]]; then
    exit "$code"
fi

# 1 é reprovação; qualquer outro código é o próprio classificador quebrado, e não prova nada.
if [[ $code != 1 ]]; then
    echo "controle: o classificador saiu com $code diante de um proxy sem cache" >&2
    exit 1
fi

echo "controle: proxy sem cache reprovado, como esperado"
