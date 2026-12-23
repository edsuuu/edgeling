# Primeiras tarefas

Cada uma cabe em um PR. Abra uma issue antes, para combinar o desenho.

| # | Tarefa | Onde começar | Tamanho |
|---|---|---|---|
| 1 | Responder `304` ao condicional do cliente quando a origem responde `304` a página `private` ou `no-cache` | `internal/engine` | médio |
| 2 | Purge por prefixo com árvore de prefixos, no lugar da varredura linear | `internal/purge/marks.go` | pequeno |
| 3 | Certificados de cluster com validade curta, relidos no `SIGHUP` | `internal/cluster/certs.go` | médio |
| 4 | Velocidade mínima para o leitor lento que segura os outros na coalescência (quem para de ler já cai em 60 s) | `internal/store/tail.go` | médio |
| 5 | Dividir o mutex do índice, depois de medir disputa no perfil | `internal/store/store.go` | médio |
| 6 | Preencher o objeto em segundo plano num `Range` sem cache | `internal/engine` | médio |
| 7 | Purge suave: marcar como vencido em vez de apagar | `internal/purge`, `internal/engine` | médio |
| 8 | Várias origens por site, com failover e health check | `internal/origin`, `internal/config` | grande |
| 9 | Tempo de conexão parada com a origem configurável por site | `internal/origin/origin.go` | pequeno |
| 10 | Traduzir a documentação para inglês | `README.en.md`, `docs/` | médio |
| 11 | Guardar o certificado ACME fora da pasta do cache | `internal/serve/tls.go`, `internal/config` | pequeno |
