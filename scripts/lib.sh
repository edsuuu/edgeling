# Para scripts que sobem processos: source scripts/lib.sh
# Encerra só o que o próprio script iniciou e apaga só a pasta que ele criou em WORK.
PIDS=()
WORK=""

port_in_use() {
    (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}

# Espera até 30 s: outra prova que esteja terminando ainda segura a porta por um instante.
require_free_port() {
    local port attempt
    for port in "$@"; do
        for attempt in $(seq 60); do
            port_in_use "$port" || continue 2
            sleep 0.5
        done
        if port_in_use "$port"; then
            echo "porta $port já está em uso" >&2
            exit 1
        fi
    done
}

start() {
    "$@" &
    PIDS+=("$!")
}

wait_port() {
    local attempt
    for attempt in $(seq 100); do
        port_in_use "$1" && return 0
        sleep 0.1
    done
    echo "a porta $1 não abriu" >&2
    return 1
}

cleanup() {
    if ((${#PIDS[@]})); then
        kill "${PIDS[@]}" 2>/dev/null || true
        wait "${PIDS[@]}" 2>/dev/null || true
    fi
    if [[ -n $WORK ]]; then
        rm -rf "$WORK"
    fi
}

trap cleanup EXIT
