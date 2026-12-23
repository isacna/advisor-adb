# Ponte ADB

Leva o adb de um PC (emulador, celular no USB ou aparelho de outra rede, como TV box) até o servidor do agente (MCP `replicant` em `ADB_SERVER_SOCKET=tcp:127.0.0.1:5038`).

- **Para usar um aparelho ou ler logs:** siga `docs/runbook-agente.md`.
- **Instalação e operação:** `docs/instalacao.md`. Pré-requisitos: `scripts/requisitos-pc.ps1` e
  `scripts/requisitos-servidor.sh`.
- **Segurança e modelo de ameaça:** `SECURITY.md`.

## Desenvolver aqui

- Go 1.25+ (`scripts/requisitos-pc.ps1 -Dev` instala), sem dependências além de `github.com/hashicorp/yamux`. `cmd/ponte-adb` (PC, compila para Windows),
  `cmd/ponte-adb-servidor` (Linux), `internal/ponte` (código de conexão, aperto de mão, cópia de dados).
- Mensagens ao usuário em português e sem jargão: quem usa o `.exe` pode ter pouca experiência.
- Nunca registre o código de conexão nem o segredo em log. Texto vindo da outra ponta passa por `ponte.Limpar`.
- Nada de IPs, hostnames, e-mails ou nomes de apps internos em código, docs ou commits: o repositório é público.
  Use `<ip-do-servidor>` e endereços de documentação (192.0.2.x). Commits com o e-mail noreply do GitHub.
- O PC nunca executa nada pedido pelo servidor além das ações fixas de `cmd/ponte-adb/emulador.go`.
- Antes de commitar: `gofmt -l .` vazio, `go vet ./...` (com `GOOS=windows` e `GOOS=linux`), `go test ./...` e um teste de ponta a ponta com um adb local em portas
  alternativas (`-escuta 127.0.0.1:17070 -adb-local 127.0.0.1:15038 -dados <pasta temporária>`).
- Commits: `<type>: <descrição em inglês>`. Release: veja o fim de `docs/instalacao.md`.
