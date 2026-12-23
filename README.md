# Ponte ADB

Leva os emuladores, celulares e TV boxes que um computador alcança até o servidor onde roda o agente de IA
(Claude Code com o MCP `replicant`). Com ela, o agente lê o logcat, tira prints, toca na tela, instala e abre o app e,
se a pessoa liberar, liga e desliga emuladores.

- **Instalar (pessoas):** [docs/instalacao.md](docs/instalacao.md)
- **Usar o aparelho (agentes de IA):** [docs/runbook-agente.md](docs/runbook-agente.md)
- **Segurança:** [SECURITY.md](SECURITY.md)

## Casos de uso

| Situação | Como fica |
|---|---|
| **Desenvolver com o Android Studio** | o agente, no servidor, usa o emulador ou o celular USB do seu PC |
| **Ligar duas redes** | o aparelho (TV box, por exemplo) está numa rede que o servidor não alcança; um PC que alcança as duas serve de ponte |

```
TV box (rede A) ── adb por Wi-Fi/cabo ── PC com ponte-adb.exe ══TLS══ servidor do agente (rede B)
```

No segundo caso não é preciso Android Studio, rota nova nem VPN entre as redes. A ponte só
leva o adb, mas o shell do aparelho alcança a rede em que ele está: veja [SECURITY.md](SECURITY.md). Passo a passo:
[Aparelho em outra rede](docs/instalacao.md#aparelho-em-outra-rede-tv-box-celular-por-wi-fi).

## As duas pontas

São dois executáveis, um em cada ponta, sem SSH e sem configuração de rede:

| Ponta | Arquivo | O que faz |
|---|---|---|
| PC que alcança o aparelho | `ponte-adb.exe` | acha o adb (ou oferece instalar), conecta ao servidor e se reconecta sozinho |
| Servidor do agente | `ponte-adb-servidor` | gera o código de conexão e entrega os aparelhos ao agente em `127.0.0.1:5038` |

## Pré-requisitos

Um script em cada ponta confere tudo e oferece instalar o que faltar (pergunta antes de cada instalação):

```powershell
# PC com Android Studio (Windows)
powershell -ExecutionPolicy Bypass -File .\scripts\requisitos-pc.ps1
```

```bash
# Servidor do agente (Linux com systemd)
sudo ./scripts/requisitos-servidor.sh
```

## Uso no PC (quem desenvolve)

1. Abra o emulador no Android Studio (Device Manager), ou ligue o celular no USB com a depuração USB ativa.
   TV box ou celular pela rede: `adb connect <ip-do-aparelho>:<porta>`.
2. Dê dois cliques no `ponte-adb.exe`.
3. Na primeira vez, cole o código de conexão (começa com `PONTE-`) e aperte Enter. Ele fica salvo.
4. Deixe a janela aberta. Ela mostra `CONECTADO` e a lista de aparelhos. Para parar, feche a janela.

| Opção | Efeito |
|---|---|
| `ponte-adb.exe --novo-codigo` | pede um código novo |
| `ponte-adb.exe --permitir-emulador` | deixa o agente listar, ligar e desligar emuladores deste PC (fica salvo) |
| `ponte-adb.exe --bloquear-emulador` | volta ao padrão: o agente não liga nem desliga emuladores |

Se o servidor recusar o código, o programa pede outro sozinho.

## Uso no servidor

```bash
sudo ./scripts/requisitos-servidor.sh      # instala executável, usuário, serviço e MCP
sudo ponte-adb-servidor codigo             # mostra o código para entregar a quem usa o PC
sudo ponte-adb-servidor novo-codigo        # troca o segredo e desconecta quem usava o antigo
ponte-adb-servidor emulador listar         # aparelhos virtuais do PC (se a pessoa liberou)
ponte-adb-servidor emulador ligar <avd> [frio]   # frio: sem Quick Boot, para emulador com tela preta
ponte-adb-servidor emulador desligar <serial>
```

O serviço roda com o usuário de sistema `ponte-adb`, sem root. O MCP `replicant` precisa de
`ADB_SERVER_SOCKET=tcp:127.0.0.1:5038` no ambiente (o script configura).

## Desenvolver

Go 1.25+ (`scripts/requisitos-pc.ps1 -Dev` ou `requisitos-servidor.sh --dev` instalam).

```bash
go test ./...
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ponte-adb.exe ./cmd/ponte-adb
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ponte-adb-servidor ./cmd/ponte-adb-servidor
```

## Como funciona

- O PC abre a conexão (TLS 1.3) até o servidor na porta 7070. Por isso o PC não precisa abrir porta nenhuma.
- O código de conexão traz o endereço, um segredo de 192 bits e a impressão digital do certificado do servidor.
  O PC só aceita aquele servidor, e o servidor só aceita quem tem o segredo.
- Um PC por vez: se outro se conectar com o mesmo código, ele assume o lugar do anterior, e o anterior para de
  reconectar até a pessoa pedir.
- O adb do agente só é atendido em `127.0.0.1`. O PC recusa pedidos para desligar o adb dele (o Android Studio usa o
  mesmo) e para conectar o adb a outros endereços da rede.
- Ligar e desligar emuladores vem desligado e só aceita as três ações acima, com nomes conferidos na lista do
  próprio emulador. Não existe forma de rodar outro programa no PC pela ponte.
- Quem tem o código controla os aparelhos conectados. Trate o código como uma senha e troque-o com `novo-codigo` se vazar.
- Dados do servidor (certificado, chave e segredo) ficam em `/var/lib/ponte-adb/` (outra pasta: `-dados` ou
  `PONTE_ADB_DADOS`). Chave e segredo com permissão 600.

Limites e modelo de ameaça: [SECURITY.md](SECURITY.md).

## Licença

[MIT](LICENSE)
