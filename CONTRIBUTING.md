# Como contribuir

1. Abra uma issue antes de mudar comportamento. Para começar, veja [docs/primeiras-tarefas.md](docs/primeiras-tarefas.md).
2. Teste primeiro. Toda correção traz o teste que falhava sem ela.
3. Antes do PR: `gofmt`, `./scripts/check-repo.sh` (roda `go vet` e os testes). Mudou a política de cache: `./scripts/cache-tests.sh` e `./scripts/cache-tests.sh --controle`. Mudou `site/` ou o design system: `cd qa && npm ci && npx playwright install && npm test`.
4. Sem dependência nova sem combinar na issue.

Código e identificadores em inglês; mensagens ao operador e documentação em português. Commits curtos, um assunto cada. O desenho está em [docs/arquitetura.md](docs/arquitetura.md) e os motivos em [docs/decisoes.md](docs/decisoes.md).

Os scripts usam as portas 4150 a 4159 em `127.0.0.1`; não rode dois ao mesmo tempo.

Ao contribuir, você concorda em licenciar o trabalho sob a Apache-2.0 e em seguir o [código de conduta](CODE_OF_CONDUCT.md).
