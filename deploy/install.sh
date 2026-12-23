#!/bin/sh
# Instala a borda em um Linux com systemd: baixa o binário e a unidade da release, confere o SHA-256 e instala.
# Rode como root. Não sobrescreve configuração nem inicia o serviço.
#
#   BORDA_VERSION   versão da release, como v1.0.0 (padrão: a mais recente)
#   BORDA_BASE_URL  de onde baixar, no lugar do GitHub
#   DESTDIR         instala dentro desta pasta, sem criar usuário nem chamar o systemd (para empacotar e testar)
set -eu

fail() {
    echo "install.sh: $1" >&2
    exit 1
}

releases=https://github.com/edsuuu/borda/releases
version=${BORDA_VERSION:-latest}
destdir=${DESTDIR:-}

if [ "$version" = latest ]; then
    base=${BORDA_BASE_URL:-$releases/latest/download}
else
    base=${BORDA_BASE_URL:-$releases/download/$version}
fi

case $(uname -m) in
x86_64 | amd64) binary=borda-linux-amd64 ;;
aarch64 | arm64) binary=borda-linux-arm64 ;;
*) fail "arquitetura sem binário publicado: $(uname -m)" ;;
esac

if [ -z "$destdir" ]; then
    [ "$(uname -s)" = Linux ] || fail "só instala em Linux"
    [ "$(id -u)" = 0 ] || fail "rode como root"
    command -v systemctl >/dev/null || fail "precisa de systemd"
fi

work=$(mktemp -d /tmp/borda-XXXXXX)
trap 'rm -rf "$work"' EXIT

for file in "$binary" borda.service SHA256SUMS; do
    curl -fsSL -o "$work/$file" "$base/$file" || fail "não consegui baixar $base/$file"
done

# Só instala o que está listado em SHA256SUMS e bate com ele.
for file in "$binary" borda.service; do
    line=$(grep " [ *]\{0,1\}$file\$" "$work/SHA256SUMS") || fail "SHA256SUMS não lista $file"
    (cd "$work" && echo "$line" | sha256sum -c - >/dev/null) || fail "SHA-256 de $file não confere"
done

mkdir -p "$destdir/usr/local/bin" "$destdir/etc/systemd/system" "$destdir/etc/borda"
# Copia ao lado e renomeia: trocar um binário em execução no lugar falharia.
install -m 0755 "$work/$binary" "$destdir/usr/local/bin/borda.novo"
mv -f "$destdir/usr/local/bin/borda.novo" "$destdir/usr/local/bin/borda"
install -m 0644 "$work/borda.service" "$destdir/etc/systemd/system/borda.service"

if [ -z "$destdir" ]; then
    id borda >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin borda
    systemctl daemon-reload
fi

cat <<'FIM'
borda instalada. Agora:
  1. escreva /etc/borda/borda.toml (o usuário borda precisa ler o arquivo e, se houver, os certificados)
  2. borda check -c /etc/borda/borda.toml
  3. systemctl enable --now borda     (numa atualização: systemctl restart borda)
FIM
