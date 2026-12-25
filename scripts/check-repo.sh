#!/usr/bin/env bash
# Confere o que o repositório promete: arquivos, README, página sem recurso externo, nada pessoal, vet, testes com
# -race e os três builds cruzados. Imprime "repo OK" ou o primeiro problema.
set -euo pipefail
cd "$(dirname "$0")/.."

export GOFLAGS="${GOFLAGS:--p=2}"

fail() {
    echo "FALHOU: $1" >&2
    exit 1
}

for file in README.md README.en.md LICENSE NOTICE CONTRIBUTING.md CODE_OF_CONDUCT.md SECURITY.md \
    .github/ISSUE_TEMPLATE/bug.yml .github/ISSUE_TEMPLATE/ideia.yml .github/PULL_REQUEST_TEMPLATE.md \
    .github/workflows/ci.yml .github/workflows/release.yml .github/workflows/pages.yml \
    docs/primeiras-tarefas.md docs/configuracao.md site/index.html site/estilo.css site/pagina.js; do
    [[ -f $file ]] || fail "falta $file"
done

grep -q 'Apache License' LICENSE || fail "LICENSE não é a Apache"

for word in forward_headers allow_private_origin stale-while-revalidate; do
    grep -q -- "$word" README.md || fail "README não cita $word"
done

# HEAD com cache frio nunca é guardado: um comando de conferência com curl -I mostra "miss" para sempre.
head_commands=$(grep -rnE 'curl (-[A-Za-z]*I[A-Za-z]*|.*--head) ' README.md README.en.md docs/configuracao.md site/index.html || true)
[[ -z $head_commands ]] || fail "conferência com HEAD (use GET): $head_commands"

# A instalação à mão precisa criar o usuário que a unidade exige.
unit_user=$(sed -n 's/^User=//p' deploy/edgeling.service)
grep -qE "useradd .* $unit_user\$" README.md || fail "README não cria o usuário $unit_user da unidade"

# Só pode apontar para fora o que leva ao próprio repositório.
external=$(grep -rhoE "(src|href|srcset|poster)=[\"'](https?:)?//[^\"']*|url\([\"']?(https?:)?//[^)]*|@import[^;]*//[^;]*" \
    --include='*.html' --include='*.css' site | grep -vE '(href)=.https://github\.com/edsuuu/edgeling([/#]|$)' || true)
[[ -z $external ]] || fail "site/ usa recurso externo: $external"

while IFS= read -r page; do
    images=$(tr '\n' ' ' <"$page" | grep -oE '<img[^>]*>' | grep -vE '[[:space:]]alt=' || true)
    [[ -z $images ]] || fail "$page tem img sem alt: $images"
done < <(find site -name '*.html')

# Vale para o que está versionado e para o que ainda não foi adicionado. Domínios reservados para exemplo não contam.
repo_files() { git ls-files -z --cached --others --exclude-standard; }

paths=$(repo_files | xargs -0 grep -InE '/(Users|home)/[A-Za-z0-9._-]+' -- || true)
[[ -z $paths ]] || fail "caminho de pasta pessoal: $paths"

emails=$(repo_files | xargs -0 grep -IHnoE '[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}' -- |
    grep -vE '(\.(test|example|invalid|localhost)|@example\.(com|org|net))$' || true)
[[ -z $emails ]] || fail "endereço de e-mail: $emails"

# A tag inclui o teste que emite um certificado contra o Pebble, nas portas 4150 a 4152.
go vet -tags acme ./...
go test -race -count=1 -tags acme ./...

for target in linux/amd64 linux/arm64 darwin/arm64; do
    echo "build $target"
    CGO_ENABLED=0 GOOS=${target%/*} GOARCH=${target#*/} go build -trimpath -o /dev/null ./cmd/edgeling
done

echo "repo OK"
