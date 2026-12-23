#!/bin/sh
# Instala o edgeling em um Linux com systemd: baixa o binário e a unidade da release, confere o SHA-256 e instala.
# Rode como root. Não sobrescreve configuração nem inicia o serviço.
#
#   EDGELING_VERSION   versão da release, como v1.0.0 (padrão: a mais recente)
#   EDGELING_BASE_URL  de onde baixar, no lugar do GitHub
#   DESTDIR            instala dentro desta pasta, sem criar usuário nem chamar o systemd (para empacotar e testar)
set -eu

fail() {
    echo "install.sh: $1" >&2
    exit 1
}

releases=https://github.com/edsuuu/edgeling/releases
version=${EDGELING_VERSION:-latest}
destdir=${DESTDIR:-}

if [ "$version" = latest ]; then
    base=${EDGELING_BASE_URL:-$releases/latest/download}
else
    base=${EDGELING_BASE_URL:-$releases/download/$version}
fi

case $(uname -m) in
x86_64 | amd64) binary=edgeling-linux-amd64 ;;
aarch64 | arm64) binary=edgeling-linux-arm64 ;;
*) fail "arquitetura sem binário publicado: $(uname -m)" ;;
esac

if [ -z "$destdir" ]; then
    [ "$(uname -s)" = Linux ] || fail "só instala em Linux"
    [ "$(id -u)" = 0 ] || fail "rode como root"
    command -v systemctl >/dev/null || fail "precisa de systemd"
fi

work=$(mktemp -d /tmp/edgeling-XXXXXX)
trap 'rm -rf "$work"' EXIT

for file in "$binary" edgeling.service SHA256SUMS; do
    curl -fsSL -o "$work/$file" "$base/$file" || fail "não consegui baixar $base/$file"
done

# Só instala o que está listado em SHA256SUMS e bate com ele.
for file in "$binary" edgeling.service; do
    line=$(grep " [ *]\{0,1\}$file\$" "$work/SHA256SUMS") || fail "SHA256SUMS não lista $file"
    (cd "$work" && echo "$line" | sha256sum -c - >/dev/null) || fail "SHA-256 de $file não confere"
done

mkdir -p "$destdir/usr/local/bin" "$destdir/etc/systemd/system" "$destdir/etc/edgeling"
# Copia ao lado e renomeia: trocar um binário em execução no lugar falharia.
install -m 0755 "$work/$binary" "$destdir/usr/local/bin/edgeling.novo"
mv -f "$destdir/usr/local/bin/edgeling.novo" "$destdir/usr/local/bin/edgeling"
install -m 0644 "$work/edgeling.service" "$destdir/etc/systemd/system/edgeling.service"

if [ -z "$destdir" ]; then
    id edgeling >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin edgeling
    systemctl daemon-reload
fi

cat <<'FIM'
edgeling instalado. Agora:
  1. escreva /etc/edgeling/edgeling.toml (o usuário edgeling precisa ler o arquivo e, se houver, os certificados)
  2. edgeling check -c /etc/edgeling/edgeling.toml
  3. systemctl enable --now edgeling     (numa atualização: systemctl restart edgeling)
FIM
