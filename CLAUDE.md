# Ponte ADB

Leva o adb de um PC com Android Studio até o servidor do agente (MCP `replicant` em `ADB_SERVER_SOCKET=tcp:127.0.0.1:5038`).

- **Para usar um aparelho ou ler logs:** siga `docs/runbook-agente.md`.
- **Instalação e operação:** `docs/instalacao.md`.

## Desenvolver aqui

- Go 1.25+, sem dependências além de `github.com/hashicorp/yamux`. `cmd/ponte-adb` (PC, compila para Windows),
  `cmd/ponte-adb-servidor` (Linux), `internal/ponte` (código de conexão, aperto de mão, cópia de dados).
- Mensagens ao usuário em português e sem jargão: quem usa o `.exe` pode ter pouca experiência.
- Nunca registre o código de conexão nem o segredo em log.
- Antes de commitar: `gofmt -l .` vazio, `go vet ./...` e um teste de ponta a ponta com um adb local em portas
  alternativas (`-escuta 127.0.0.1:17070 -adb-local 127.0.0.1:15038 -dados <pasta temporária>`).
- Commits: `<type>: <descrição em inglês>`. Release: veja o fim de `docs/instalacao.md`.
