# Segurança

Não abra issue pública para uma falha de segurança. Use "Report a vulnerability" na aba Security do repositório (relato privado do GitHub), com os passos para reproduzir e a versão (`edgeling version`).

Interessam em especial: conteúdo de um cliente entregue a outro, envenenamento de cache, acesso à rede interna pelo edgeling (SSRF), contorno do token de purge ou do TLS entre nós, e travamento com poucas requisições.

Só a versão mais recente recebe correção. O modelo de segurança está no [README](README.md#modelo-de-segurança).
