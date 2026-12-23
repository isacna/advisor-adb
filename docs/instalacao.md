# Instalação (para pessoas)

São duas partes. Quem tem o aparelho (no Android Studio, no USB ou na rede) só precisa da **Parte 1**. A **Parte 2** é feita uma vez, por
quem administra o servidor onde roda o agente de IA (Claude Code).

## Parte 1 — no computador que alcança o aparelho (Windows)

Você precisa de:
- O adb (Android Platform-Tools). Já vem com o Android Studio; se faltar, o `ponte-adb.exe` oferece baixar do site
  oficial do Google. Para usar só um celular ou TV box, o Android Studio não é necessário.
- O **código de conexão**, que começa com `PONTE-`. Peça a quem administra o servidor.
- Estar na rede da empresa ou na VPN.

### Conferir tudo de uma vez (opcional)

Baixe `requisitos-pc.ps1` (pasta `scripts` do repositório) e rode no PowerShell, na pasta onde salvou:

```powershell
powershell -ExecutionPolicy Bypass -File .\requisitos-pc.ps1
```

Ele confere o adb, o emulador, os aparelhos virtuais, o `ponte-adb.exe` e a rede até o servidor. O que faltar, ele
oferece instalar ou baixar e **pergunta antes**. Para testar a rede antes de ter o código: `-Servidor <ip>:7070`.

### Passo a passo

1. Baixe o `ponte-adb.exe` na página de releases do repositório (o arquivo mais recente).
2. Salve num lugar fixo, por exemplo `Documentos\ponte-adb.exe`.
3. Abra um emulador no Android Studio (**Device Manager → ▶**) ou ligue o celular no USB com a
   **depuração USB** ativada (Opções do desenvolvedor). Para TV box ou celular pela rede, veja
   [Aparelho em outra rede](#aparelho-em-outra-rede-tv-box-celular-por-wi-fi).
4. Dê dois cliques no `ponte-adb.exe`.
   - Se o Windows mostrar "O Windows protegeu o computador", clique em **Mais informações → Executar assim mesmo**.
     O aviso aparece porque o arquivo não é assinado.
5. Na primeira vez, cole o código de conexão e aperte **Enter**. Ele fica salvo para as próximas vezes.
6. Pronto quando aparecer:

   ```
   CONECTADO ao servidor <ip-do-servidor>:7070.
   Aparelhos: emulator-5554
   ```

7. **Deixe a janela aberta** enquanto quiser que o agente use o aparelho. Para desligar, feche a janela.

### Aparelho em outra rede (TV box, celular por Wi-Fi)

Use quando o servidor não alcança o aparelho, mas o seu computador alcança os dois. O computador vira a ponte entre as
duas redes, e o Android Studio não é necessário.

1. No aparelho, ative as **Opções do desenvolvedor** e a **Depuração sem fio** (ou "Depuração pela rede"). Anote o
   endereço e a porta que ele mostra.
2. Abra o `ponte-adb.exe` uma vez. Se faltar o adb, aceite a instalação.
3. Em outro PowerShell, conecte o aparelho. Se o adb estiver em outra pasta, use o caminho que a janela da ponte mostra
   em `adb:`:

   ```powershell
   $adb = "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe"
   & $adb connect <ip-do-aparelho>:<porta>
   ```

   Se o aparelho pedir autorização, toque em **Permitir**. Se a conexão falhar e ele tiver a opção **Parear com
   código**, rode antes `& $adb pair <ip-do-aparelho>:<porta-de-pareamento>`. Essa porta é diferente da de conexão.
4. A janela da ponte deve mostrar `Aparelhos: <ip-do-aparelho>:<porta>` em alguns segundos.

A porta da depuração sem fio **pode mudar** quando o aparelho reinicia. Se ele sumir da lista, veja a porta nova na tela
dele e repita o `connect`. Só dá para fazer isso no computador: a ponte recusa `connect` e `pair` vindos do servidor.

> Desligue a depuração pela rede quando não estiver usando, e só a ative em redes de confiança.

### Deixar o agente ligar emuladores (opcional)

Por padrão o agente só usa aparelhos que você já ligou. Para ele mesmo poder listar, ligar e desligar os emuladores
do seu Android Studio, abra o PowerShell na pasta do arquivo e rode uma vez:

```powershell
.\ponte-adb.exe --permitir-emulador
```

Para desfazer: `.\ponte-adb.exe --bloquear-emulador`. A janela da ponte avisa sempre que o agente liga ou desliga um
emulador. O agente não consegue rodar nenhum outro programa no seu computador.

### Se algo der errado

| Mensagem na janela | O que fazer |
|---|---|
| `Falta o adb` | Aperte **Enter** para o programa baixar e instalar. |
| `não encontrei o adb` | Abra o programa de novo e aceite a instalação. Ou, no Android Studio → Settings → Languages & Frameworks → Android SDK → SDK Tools → marque **Android SDK Platform-Tools** → Apply. |
| `servidor não respondeu: confira a rede/VPN` | Confira a VPN. No PowerShell, `Test-NetConnection <ip-do-servidor> -Port 7070` deve dar `TcpTestSucceeded : True`. Se der `False`, avise quem administra o servidor (firewall). |
| `servidor desligado ou porta bloqueada` | O serviço do servidor está parado. Avise quem administra o servidor. |
| `O servidor recusou: código de conexão errado ou antigo` | O código mudou. Peça o novo e cole quando o programa pedir. |
| `o servidor não confere com o código` | O servidor foi reinstalado. Peça um código novo e rode `ponte-adb.exe --novo-codigo`. |
| `Nenhum aparelho` | Abra um emulador ou ligue o celular no USB. Aparelho pela rede: repita o `adb connect`, pois a porta pode ter mudado. |
| `(aceite a depuração na tela do celular)` | Desbloqueie o celular e toque em **Permitir** no aviso de depuração USB. |
| Emulador abre com a **tela preta** e não sai disso | O snapshot do Quick Boot estragou. Feche o emulador e, no Android Studio, Device Manager → ⋮ → **Cold Boot Now**. |
| `o agente pediu para mexer no emulador, mas isso não está liberado` | Só libere se quiser: `ponte-adb.exe --permitir-emulador`. |

Para trocar o código a qualquer momento: abra o PowerShell na pasta do arquivo e rode `.\ponte-adb.exe --novo-codigo`.

> O código de conexão funciona como uma senha: quem tem o código controla os aparelhos ligados na sua ponte.
> Não mande em grupo nem cole em chamado público.

## Parte 2 — no servidor do agente (Linux, uma vez)

Use um servidor (ou VM) de um dono só: qualquer conta local do servidor consegue usar os aparelhos da ponte.
Veja [SECURITY.md](../SECURITY.md).

### Jeito rápido: o script

No clone do repositório:

```bash
sudo ./scripts/requisitos-servidor.sh --agente <usuário-do-claude-code> --origem <rede-dos-pcs>
```

Ele confere e, perguntando antes, resolve: curl/unzip, Android Platform-Tools em `/opt/android-sdk`, Node, Claude Code,
o MCP `replicant` com `ADB_SERVER_SOCKET=tcp:127.0.0.1:5038`, o executável, o usuário de sistema `ponte-adb`, a unit
do systemd, o serviço no ar, as portas e o firewall (ufw). Rode de novo até aparecer `Tudo certo`.

Opções: `--sim` (instala sem perguntar), `--android-home <dir>`, `--dev` (instala também o Go para compilar).

**Atualizando uma instalação antiga (serviço como root):** o script passa `/var/lib/ponte-adb` para o usuário
`ponte-adb`, troca a unit e reinicia o serviço. O código de conexão **não muda**; o PC reconecta sozinho.

### Jeito manual

Pré-requisitos: Android SDK Platform-Tools (os exemplos usam `/opt/android-sdk`; ajuste ao seu `ANDROID_HOME`),
Claude Code, Node 18+ (para o MCP `replicant`).

1. **Instalar o executável.** Baixe `ponte-adb-servidor` da release, ou compile com Go 1.25+:

   ```bash
   go build -trimpath -ldflags="-s -w" -o /usr/local/bin/ponte-adb-servidor ./cmd/ponte-adb-servidor
   ```

2. **Criar o usuário do serviço e ligar o serviço** (sobe sozinho quando a máquina reinicia):

   ```bash
   useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin ponte-adb
   cp deploy/ponte-adb-servidor.service /etc/systemd/system/
   systemctl daemon-reload
   systemctl enable --now ponte-adb-servidor
   ```

   Os dados (certificado, chave e segredo) ficam em `/var/lib/ponte-adb/`. Faça backup dessa pasta: sem ela, todo
   mundo precisa de um código novo.

3. **Liberar a porta 7070 no firewall**, só para a origem dos PCs (a rede deles, ou o gateway/NAT por onde chegam):

   ```bash
   ufw allow from <origem-dos-pcs> to any port 7070 proto tcp comment 'ponte-adb'
   ```

   Para descobrir a origem certa: `tcpdump -ni any 'tcp dst port 7070'` enquanto o PC tenta conectar.

4. **Configurar o MCP do agente** para usar a ponte. O `replicant` precisa falar com o adb na porta `5038`:

   ```bash
   claude mcp add replicant --scope user \
     -e ADB_SERVER_SOCKET=tcp:127.0.0.1:5038 \
     -e ANDROID_HOME=/opt/android-sdk \
     -- npx -y replicant-mcp@1.6.7
   ```

   Com `--scope user`, vale para todas as sessões do Claude Code desse usuário do servidor.

5. **Gerar o código** e entregar a quem usa o PC (por canal privado):

   ```bash
   sudo ponte-adb-servidor codigo
   ```

### Operação

| Tarefa | Comando |
|---|---|
| Conferir tudo | `sudo ./scripts/requisitos-servidor.sh` |
| Ver se está no ar | `systemctl status ponte-adb-servidor` |
| Ver quem está conectado | `journalctl -u ponte-adb-servidor -n 20` |
| Mostrar o código atual | `sudo ponte-adb-servidor codigo` |
| Trocar o código (vale na hora e desconecta quem usava o antigo) | `sudo ponte-adb-servidor novo-codigo` |
| Emuladores do PC (se a pessoa liberou) | `ponte-adb-servidor emulador listar` / `ligar <avd> [frio]` / `desligar <serial>` |
| Testar pela linha de comando | `ADB_SERVER_SOCKET=tcp:127.0.0.1:5038 /opt/android-sdk/platform-tools/adb devices -l` |

Um PC por vez: se outro PC se conectar com o mesmo código, ele assume o lugar do anterior. O log registra
`PC ... substituído por ...`, e a janela do PC anterior avisa e para de reconectar até a pessoa apertar Enter.
O `ponte-adb.exe` também não abre duas vezes no mesmo computador.

### Gerar uma release nova

```bash
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ponte-adb.exe ./cmd/ponte-adb
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ponte-adb-servidor ./cmd/ponte-adb-servidor
(cd dist && sha256sum ponte-adb.exe ponte-adb-servidor > SHA256SUMS.txt)
gh release create vX.Y.Z dist/ponte-adb.exe dist/ponte-adb-servidor dist/SHA256SUMS.txt
```

Compile a partir de um checkout limpo (`git status` vazio) da tag da release.
