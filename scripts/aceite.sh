#!/usr/bin/env bash
# Confere os 17 critérios de docs/objetivo.md, na ordem, mais os ataques manuais, e escreve docs/validacao.md.
# A seção "Conferência manual" do arquivo é escrita à mão e é preservada.
# Usa as portas 4150 a 4159 em 127.0.0.1. O critério 2 baixa a suíte externa pela rede, e o vídeo e os prints do 16
# saem de qa/cenas.sh e qa/capturar.mjs. Precisa de Go, Node, Python 3, curl e ffprobe.
set -uo pipefail
cd "$(dirname "$0")/.."
source scripts/lib.sh

export GOMAXPROCS="${GOMAXPROCS:-2}" GOFLAGS="${GOFLAGS:--p=2}"
report=docs/validacao.md
manual='## Conferência manual'
WORK=$(mktemp -d /tmp/edgeling-XXXXXX)
go build -o "$WORK/edgeling" ./cmd/edgeling || exit 1

passed=0
pending=()

# testes "TesteA TesteB" pacote...: cada nome precisa aparecer como PASS, porque -run sem casar nada também dá ok.
testes() {
    local names=$1 name code=0
    shift
    go test -race -count=1 -v -run "^(${names// /|})\$" "$@" >"$WORK/go.log" 2>&1 || code=1
    grep -E '^(--- (PASS|FAIL|SKIP)|ok|FAIL|panic)|_test\.go:[0-9]+' "$WORK/go.log"
    for name in $names; do
        grep -q "^--- PASS: $name " "$WORK/go.log" || { echo "sem PASS: $name"; code=1; }
    done
    return "$code"
}

fora() { python3 qa/ataques.py "$WORK/edgeling" "$@"; }

# Sem cores, sem caminho de pasta pessoal.
clean() { sed -e $'s/\x1b\\[[0-9;]*m//g' -e "s|$PWD|.|g" -e "s|$HOME|~|g" "$1"; }

# criterio número "título" "como repetir" "ressalva ou vazio". A função cN sai com 0 (passou), 3 (não testado) ou outro.
criterio() {
    local number=$1 title=$2 command=$3 caveat=$4 result=falhou code=0
    echo "critério $number: $title"
    "c$number" >"$WORK/$number.log" 2>&1 || code=$?
    case $code in
        0) result=passou passed=$((passed + 1)) ;;
        3) result='não testado' pending+=("$number não testado") ;;
        *) pending+=("$number falhou") ;;
    esac
    echo "  $result"
    printf '| %s | %s | %s |\n' "$number" "$title" "$result" >>"$WORK/tabela.md"
    {
        printf '\n### %s. %s: %s\n\n' "$number" "$title" "$result"
        printf -- '- Comando: %s\n- Data: %s\n' "$command" "$(date '+%Y-%m-%d %H:%M')"
        [[ -z $caveat ]] || printf -- '- Não testado: %s\n' "$caveat"
        printf '\n```\n'
        clean "$WORK/$number.log" | tail -n 45
        printf '```\n'
    } >>"$WORK/corpo.md"
}

c1() { ./scripts/demo.sh; }

c2() { ./scripts/cache-tests.sh && ./scripts/cache-tests.sh --controle | grep -vE '^(fail|dependency_fail|setup_fail|harness_fail|retry):'; }

c3() {
    go test -count=1 -cover ./internal/rfc9111/ | tee "$WORK/cover.log"
    awk '{ for (i = 1; i < NF; i++) if ($i == "coverage:") found = $(i + 1) + 0 } END { exit !(found >= 90) }' "$WORK/cover.log"
}

c4() {
    testes "TestCoalesceThousand TestCoalesceUncacheableNotShared TestCoalesceAlwaysRevalidated TestCoalesceAuthorizationNotShared TestCoalesceLeaderDisconnect TestCoalesceVaryMismatch TestCoalesceOriginFailureShared" ./internal/engine/ &&
        fora coalescencia
}

c5() { testes "TestRevalidate304Freshens TestRevalidationOutcomes TestStaleWhileRevalidate TestStaleIfError TestMustRevalidateNeverStale" ./internal/engine/; }

c6() {
    testes "TestPurgeURLBothSchemes TestPurgeEncodedURL TestPurgeByTagAndPrefix TestPurgeAuth TestPurgeUnknownHost404 TestPurgeDuringFlight TestPurgeFollowerOfOlderFlight TestPurgeDuringRevalidation TestPurgedObjectDoesNotCoverFailure TestJournalWriteFailure TestPurgeRequests TestPurgeCommand" \
        ./internal/e2e/ ./internal/engine/ ./internal/admin/ ./cmd/edgeling/
}

c7() {
    testes "TestAdversarialUnkeyedHeaderNotCached TestAdversarialUnknownHeaderNotShared TestAdversarialHopByHopHeaderNotForwarded TestAdversarialFatGetNotShared TestAdversarialUnknownHostNotStored TestAdversarialHostPortNotReflected TestE2ENeverShared TestSessionNeverShared TestOriginHeaderKeyed TestVaryFirstRequestForwardsHeader TestVaryCoversEveryUnknownHeader TestKeyEqualsOriginTarget TestTargetMatchesAdmit TestOriginIsNeverChosenByTheTarget TestStorable TestDecideAuthorization TestCoalesceAuthorizationNotShared" \
        ./internal/e2e/ ./internal/engine/ ./internal/guard/ ./internal/origin/ ./internal/rfc9111/
}

c8() {
    testes "TestBlocked TestDialGuardAfterDNS TestDialControlRefusesUnreadableAddress TestAdversarialPrivateOrigin502 TestAdversarialOriginRedirectNotFollowed TestGuardTargets TestPurgeUnknownHost404 TestE2EBlockedOrigin502" \
        ./internal/origin/ ./internal/e2e/ ./internal/guard/ && fora ssrf
}

c9() { testes "TestRangeAndConditionalFromCache TestCachedNon200KeepsStatus" ./internal/e2e/; }

# O teste do ACME usa portas fixas e fica atrás da tag acme.
c10() { testes "TestTLSBySNI TestHTTP2Negotiated TestReloadSwapsCertificate TestReloadInvalidKeepsOld TestACMEIssuesWithPebble" -tags acme ./internal/serve/; }

c11() { testes "TestMetricsExposition TestMetricsMatchTraffic" ./internal/metrics/ ./internal/e2e/; }

c12() {
    ./scripts/cluster-demo.sh &&
        testes "TestForwardOneFetch TestForwardFallback TestForwardKeepsScheme TestPurgeBroadcast TestRejoinCatchesUp TestUnsafeMethodInvalidatesOwner" ./internal/cluster/
}

c13() {
    testes "TestLRUEvictsOldest TestConcurrentWritesRespectMaxSize TestImpossibleObjectEvictsNothing TestReopenWithSmallerLimit" ./internal/store/ &&
        fora disco
}

c14() {
    testes "TestKillDuringWrite TestRecoverAfterCrash TestReloadSwapsSitesAndOrigins TestReloadInvalidKeepsOld" ./cmd/edgeling/ ./internal/store/ ./internal/serve/ &&
        fora origem-fora
}

# Reprovar com mais carga do que núcleos não diz nada sobre o edgeling: vira "não testado", com os números no relatório.
c15() {
    local load cores
    cores=$(getconf _NPROCESSORS_ONLN)
    load=$(uptime | sed 's/.*load average[s]*: *//' | cut -d' ' -f1 | tr -d ,)
    echo "carga média antes: $load em $cores núcleos"
    ./scripts/bench.sh && return 0
    awk -v l="$load" -v c="$cores" 'BEGIN { exit !(l > c) }' && return 3
    return 1
}

c16() {
    local duration page target
    ./scripts/check-repo.sh || return 1
    grep -q 'run: ./scripts/check-repo.sh' .github/workflows/ci.yml || { echo "o CI não roda o check-repo.sh"; return 1; }
    for target in 'go vet' '-race' linux/amd64 linux/arm64 darwin/arm64; do
        grep -q -- "$target" scripts/check-repo.sh || { echo "check-repo.sh sem $target"; return 1; }
    done
    for page in demo.mp4 falta-acerto.png purge.png cluster.png metricas.png; do
        [[ -s site/assets/$page ]] || { echo "falta site/assets/$page"; return 1; }
        grep -q "assets/$page" site/index.html || { echo "a página não usa assets/$page"; return 1; }
    done
    duration=$(ffprobe -v error -show_entries format=duration -of csv=p=0 site/assets/demo.mp4)
    echo "site/assets/demo.mp4: $duration s, usado na página com os quatro prints"
    awk -v d="$duration" 'BEGIN { exit !(d > 20) }'
}

c17() { testes "TestApiKeyPassesThrough TestGzipOnlyOrigin TestLastModifiedOnlyNotCached" ./internal/e2e/; }

criterio 1 "Primeiro uso" '`./scripts/demo.sh`, e o README seguido à mão (ver Conferência manual)' 'o `git clone` do GitHub, porque o repositório não foi publicado'
criterio 2 "RFC 9111 por suíte externa" '`./scripts/cache-tests.sh` e `./scripts/cache-tests.sh --controle`' ''
criterio 3 "RFC 9111 por tabela" '`go test -cover ./internal/rfc9111/`' ''
criterio 4 "Coalescência" '`go test -race -run Coalesce ./internal/engine/` e `qa/ataques.py coalescencia`' ''
criterio 5 "Revalidação e stale" '`go test -race` nos testes de revalidação de `internal/engine`' ''
criterio 6 "Purge" '`go test -race` nos testes de purge de `e2e`, `engine`, `admin` e `cmd/edgeling`' 'queda de energia depois do `200`'
criterio 7 "Envenenamento de cache" '`go test -race` na suíte adversarial' ''
criterio 8 "SSRF" '`go test -race` nos testes de origem, alvo e redirect, e `qa/ataques.py ssrf`' ''
criterio 9 "Range e condicional do cliente" '`go test -race` em `internal/e2e`' ''
criterio 10 "TLS" '`go test -race` em `internal/serve`, com Pebble no próprio processo' "Let's Encrypt real e renovação, que pedem domínio e IP público"
criterio 11 "Métricas" '`go test -race` em `internal/metrics` e `internal/e2e`' ''
criterio 12 "Vários nós" '`./scripts/cluster-demo.sh` e `go test -race` em `internal/cluster`' 'nós em máquinas ou redes diferentes e partição de rede'
criterio 13 "Limite de disco" '`go test -race` em `internal/store` e `qa/ataques.py disco`' ''
criterio 14 "Quedas" '`go test -race` de queda e recarga, e `qa/ataques.py origem-fora`' 'queda de energia'
criterio 15 "Desempenho mínimo" '`./scripts/bench.sh`, com a máquina dividida com outros times' 'com a máquina livre'
criterio 16 "Repositório" '`./scripts/check-repo.sh`, mais vídeo e prints na página' 'os workflows no GitHub (CI, release e Pages) e a unidade systemd em Linux'
criterio 17 "O resto passa direto" '`go test -race` em `internal/e2e`' ''

echo "ataques manuais..."
attacks=ok
fora parado host transfer-encoding idiomas inventados token >"$WORK/ataques.log" 2>&1 || attacks=falhou
grep -E '^FALHOU' "$WORK/ataques.log" || true

summary="$passed/17 passou"
((${#pending[@]} == 0)) || summary+=" (pendentes: ${pending[*]})"

# A parte escrita à mão sai do arquivo antigo antes de ele ser regravado.
if [[ -f $report ]]; then
    sed -n "/^$manual\$/,\$p" "$report" >"$WORK/manual.md"
fi

{
    printf '# edgeling: validação\n\n'
    printf 'Gerado por `./scripts/aceite.sh` em %s, no commit %s, %s, %s.\n\n' \
        "$(date '+%Y-%m-%d %H:%M')" "$(git rev-parse --short HEAD)" "$(go version | cut -d' ' -f3-)" "macOS $(sw_vers -productVersion 2>/dev/null || uname -r)"
    printf 'Resultado: **%s**.\n\n| # | Critério | Resultado |\n|---|---|---|\n' "$summary"
    cat "$WORK/tabela.md"
    printf '\n## Evidência por critério\n'
    cat "$WORK/corpo.md"
    printf '\n## Ataques manuais: %s\n\nComando: `python3 qa/ataques.py edgeling parado host transfer-encoding idiomas inventados token`.\n\n```\n' "$attacks"
    clean "$WORK/ataques.log"
    printf '```\n'
    [[ ! -s $WORK/manual.md ]] || { printf '\n'; cat "$WORK/manual.md"; }
} >"$report"

echo "$summary"
[[ $attacks == ok ]] || { echo "ataques manuais com falha: ver $report"; exit 1; }
# "Não testado" fica na lista acima; só reprovação derruba a cadeia de prova.
[[ " ${pending[*]-} " != *" falhou "* ]]
