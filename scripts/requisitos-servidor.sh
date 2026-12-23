#!/usr/bin/env bash
# Confere (e, se você deixar, instala) o que o ponte-adb-servidor precisa no servidor do agente.
#
#   sudo ./scripts/requisitos-servidor.sh [opções]
#
#   --sim                 instala o que faltar sem perguntar
#   --agente <usuário>    usuário que roda o Claude Code (padrão: quem chamou o sudo)
#   --android-home <dir>  onde fica o Android SDK (padrão: $ANDROID_HOME ou /opt/android-sdk)
#   --origem <ip/rede>    origem dos PCs, para liberar a porta 7070 no ufw
#   --dev                 confere também o Go (para compilar a ponte)
#
# Sem terminal (cron, pipe) e sem --sim, nada é instalado: o script só confere.
set -uo pipefail

REPO="isacna/advisor-adb"
REPLICANT="replicant-mcp@1.6.7"
PORTA_PC=7070
ADB_AGENTE="127.0.0.1:5038"
GO_MINIMO="1.25"
USUARIO_SERVICO="ponte-adb"
DADOS="/var/lib/ponte-adb"
BIN="/usr/local/bin/ponte-adb-servidor"
UNIT="/etc/systemd/system/ponte-adb-servidor.service"

SIM=0
DEV=0
AGENTE="${SUDO_USER:-root}"
ANDROID_HOME_ALVO="${ANDROID_HOME:-/opt/android-sdk}"
ORIGEM=""
while [ $# -gt 0 ]; do
	case "$1" in
	--sim) SIM=1 ;;
	--dev) DEV=1 ;;
	--agente) AGENTE="$2"; shift ;;
	--android-home) ANDROID_HOME_ALVO="$2"; shift ;;
	--origem) ORIGEM="$2"; shift ;;
	-h | --help) sed -n '2,12p' "$0"; exit 0 ;;
	*) echo "opção desconhecida: $1" >&2; exit 2 ;;
	esac
	shift
done

RAIZ="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEMP="$(mktemp -d)"
trap 'rm -rf "$TEMP"' EXIT
FALTAS=()

ok() { printf '\033[32m[OK   ]\033[0m %s: %s\n' "$1" "$2"; }
aviso() { printf '\033[33m[AVISO]\033[0m %s: %s\n' "$1" "$2"; }
falta() { printf '\033[31m[FALTA]\033[0m %s: %s\n' "$1" "$2"; FALTAS+=("$1"); }
resolvido() { # tira o último item de FALTAS quando a instalação deu certo
	unset 'FALTAS[${#FALTAS[@]}-1]'
	printf '        resolvido: %s\n' "$1"
}

confirmar() {
	[ "$SIM" = 1 ] && return 0
	[ -t 0 ] || return 1 # ninguém para responder: não instala
	local r
	read -r -p "$1 [s/N] " r
	[[ "$r" =~ ^([sS]|[sS][iI][mM]|[yY])$ ]]
}

versao_ge() { # versao_ge 1.25.3 1.25 -> verdadeiro se $1 >= $2
	[ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -n1)" = "$2" ]
}

como_agente() { sudo -u "$AGENTE" -H bash -lc "$1"; }

baixar_release() { # baixar_release <arquivo> <destino>: baixa da última release e confere o SHA-256
	local base="https://github.com/$REPO/releases/latest/download"
	curl -fsSL "$base/SHA256SUMS.txt" -o "$TEMP/SHA256SUMS.txt" &&
		curl -fsSL "$base/$1" -o "$TEMP/$1" &&
		(cd "$TEMP" && grep -E "[[:space:]]\*?$1\$" SHA256SUMS.txt | sha256sum -c --quiet -) &&
		install -m 0755 "$TEMP/$1" "$2"
}

echo
echo "== Ponte ADB: conferindo o servidor =="
echo

if [ "$(id -u)" != 0 ]; then
	echo "Rode com sudo: sudo $0 $*" >&2
	exit 1
fi
if ! command -v systemctl >/dev/null || [ ! -d /run/systemd/system ]; then
	echo "Este script precisa de Linux com systemd." >&2
	exit 1
fi
if ! id "$AGENTE" >/dev/null 2>&1; then
	echo "O usuário do agente '$AGENTE' não existe. Use --agente <usuário>." >&2
	exit 1
fi
APT=0
command -v apt-get >/dev/null && APT=1

# O módulo zipfile do python3 não guarda a permissão de execução: quem chama ajusta.
extrair_zip() {
	if command -v unzip >/dev/null; then
		unzip -q "$1" -d "$2"
	else
		python3 -m zipfile -e "$1" "$2"
	fi
}

# 1. Ferramentas básicas
for f in curl unzip sha256sum ss; do
	if [ "$f" = unzip ] && ! command -v unzip >/dev/null && command -v python3 >/dev/null; then
		ok "$f" "não instalado; o python3 extrai no lugar dele"
	elif command -v "$f" >/dev/null; then
		ok "$f" "$(command -v "$f")"
	else
		falta "$f" "não instalado"
		pacote="$f"
		[ "$f" = sha256sum ] && pacote=coreutils
		[ "$f" = ss ] && pacote=iproute2
		if [ "$APT" = 1 ] && confirmar "Instalar $pacote com apt?"; then
			apt-get install -y "$pacote" >/dev/null && resolvido "$f"
		fi
	fi
done

# 2. Android Platform-Tools (adb) no servidor
ADB="$ANDROID_HOME_ALVO/platform-tools/adb"
if [ -x "$ADB" ]; then
	ok "adb" "$ADB ($("$ADB" version 2>/dev/null | sed -n 's/^Version //p'))"
else
	falta "adb" "não está em $ADB"
	if confirmar "Baixar o Android Platform-Tools oficial (dl.google.com) para $ANDROID_HOME_ALVO?"; then
		mkdir -p "$ANDROID_HOME_ALVO" &&
			curl -fsSL https://dl.google.com/android/repository/platform-tools-latest-linux.zip -o "$TEMP/pt.zip" &&
			rm -rf "$ANDROID_HOME_ALVO/platform-tools" &&
			extrair_zip "$TEMP/pt.zip" "$ANDROID_HOME_ALVO" &&
			chmod 755 "$ANDROID_HOME_ALVO/platform-tools/adb" &&
			chmod -R a+rX "$ANDROID_HOME_ALVO" &&
			resolvido "adb"
	fi
fi

# 3. Node, Claude Code e o MCP replicant (do usuário do agente)
if como_agente 'command -v node' >/dev/null 2>&1 && versao_ge "$(como_agente 'node -v' | tr -d v)" 18; then
	ok "Node" "$(como_agente 'node -v')"
else
	falta "Node" "precisa do Node 18 ou mais novo para o usuário $AGENTE"
	if [ "$APT" = 1 ] && confirmar "Instalar nodejs e npm com apt?"; then
		apt-get install -y nodejs npm >/dev/null && versao_ge "$(node -v | tr -d v)" 18 && resolvido "Node" ||
			echo "        o Node do apt é antigo; instale pelo https://nodejs.org (ou nvm) e rode de novo"
	fi
fi

if como_agente 'command -v claude' >/dev/null 2>&1; then
	ok "Claude Code" "$(como_agente 'claude --version' 2>/dev/null | head -n1)"
else
	falta "Claude Code" "comando claude não encontrado para o usuário $AGENTE"
	if command -v npm >/dev/null && confirmar "Instalar o Claude Code (npm install -g @anthropic-ai/claude-code)?"; then
		npm install -g @anthropic-ai/claude-code >/dev/null && resolvido "Claude Code"
	fi
fi

CONF_CLAUDE="$(getent passwd "$AGENTE" | cut -d: -f6)/.claude.json"
if [ -f "$CONF_CLAUDE" ] && grep -q '"replicant"' "$CONF_CLAUDE" && grep -q "tcp:$ADB_AGENTE" "$CONF_CLAUDE"; then
	ok "MCP replicant" "configurado com ADB_SERVER_SOCKET=tcp:$ADB_AGENTE"
else
	falta "MCP replicant" "não configurado (ou sem ADB_SERVER_SOCKET=tcp:$ADB_AGENTE) para $AGENTE"
	if como_agente 'command -v claude' >/dev/null 2>&1 && confirmar "Configurar o MCP replicant para $AGENTE?"; then
		como_agente "claude mcp remove replicant --scope user >/dev/null 2>&1; claude mcp add replicant --scope user -e ADB_SERVER_SOCKET=tcp:$ADB_AGENTE -e ANDROID_HOME=$ANDROID_HOME_ALVO -- npx -y $REPLICANT" >/dev/null &&
			resolvido "MCP replicant"
	fi
fi

# 4. Go (só para desenvolver)
if [ "$DEV" = 1 ]; then
	GO="$(command -v go || echo /usr/local/go/bin/go)"
	if [ -x "$GO" ] && versao_ge "$("$GO" env GOVERSION | sed 's/^go//')" "$GO_MINIMO"; then
		ok "Go" "$("$GO" version)"
	else
		falta "Go" "precisa do Go $GO_MINIMO ou mais novo"
		if confirmar "Instalar o Go mais recente em /usr/local/go (go.dev, com SHA-256 conferido)?"; then
			arq="$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -n1).linux-$(dpkg --print-architecture 2>/dev/null || echo amd64).tar.gz"
			curl -fsSL "https://dl.google.com/go/$arq" -o "$TEMP/$arq" &&
				echo "$(curl -fsSL "https://dl.google.com/go/$arq.sha256")  $TEMP/$arq" | sha256sum -c --quiet - &&
				rm -rf /usr/local/go && tar -C /usr/local -xzf "$TEMP/$arq" &&
				ln -sf /usr/local/go/bin/go /usr/local/bin/go && ln -sf /usr/local/go/bin/gofmt /usr/local/bin/gofmt &&
				resolvido "Go"
		fi
	fi
fi

# 5. Executável da ponte. Versões até a v0.1.x não têm o comando "versao" (e o
# tratariam como "iniciar a ponte"), então a versão é reconhecida pela ajuda.
binario_novo() { [ -x "$BIN" ] && "$BIN" -h 2>&1 | grep -q 'emulador'; }
if binario_novo; then
	ok "ponte-adb-servidor" "$BIN ($("$BIN" versao))"
else
	if [ -x "$BIN" ]; then
		falta "ponte-adb-servidor" "versão antiga em $BIN (roda como root e não troca o código na hora)"
	else
		falta "ponte-adb-servidor" "não está em $BIN"
	fi
	if command -v go >/dev/null && [ -f "$RAIZ/go.mod" ] && confirmar "Compilar a partir de $RAIZ?"; then
		(cd "$RAIZ" && go build -trimpath -ldflags="-s -w" -o "$TEMP/bin" ./cmd/ponte-adb-servidor) &&
			install -m 0755 "$TEMP/bin" "$BIN" && resolvido "ponte-adb-servidor"
	elif confirmar "Baixar da última release do GitHub (com SHA-256 conferido)?"; then
		baixar_release ponte-adb-servidor "$BIN" && resolvido "ponte-adb-servidor"
	fi
fi

# 6. Usuário do serviço e pasta de dados
if id "$USUARIO_SERVICO" >/dev/null 2>&1; then
	ok "usuário $USUARIO_SERVICO" "existe"
else
	falta "usuário $USUARIO_SERVICO" "o serviço não roda mais como root"
	if confirmar "Criar o usuário de sistema $USUARIO_SERVICO?"; then
		useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$USUARIO_SERVICO" &&
			resolvido "usuário $USUARIO_SERVICO"
	fi
fi
if [ -d "$DADOS" ] && id "$USUARIO_SERVICO" >/dev/null 2>&1; then
	errados="$(find "$DADOS" ! -user "$USUARIO_SERVICO" | head -n1)"
	if [ -z "$errados" ]; then
		ok "pasta $DADOS" "pertence a $USUARIO_SERVICO (o código continua o mesmo)"
	else
		falta "pasta $DADOS" "tem arquivos de outro dono (instalação antiga, como root)"
		if confirmar "Passar $DADOS para $USUARIO_SERVICO? (o código de conexão não muda)"; then
			chown -R "$USUARIO_SERVICO:$USUARIO_SERVICO" "$DADOS" && chmod 700 "$DADOS" && resolvido "pasta $DADOS"
		fi
	fi
fi

# 7. Unit do systemd
UNIT_NOVA="$RAIZ/deploy/ponte-adb-servidor.service"
if [ ! -f "$UNIT_NOVA" ]; then
	curl -fsSL "https://raw.githubusercontent.com/$REPO/main/deploy/ponte-adb-servidor.service" -o "$TEMP/unit" && UNIT_NOVA="$TEMP/unit"
fi
UNIT_AJUSTADA="$TEMP/unit-ajustada"
sed "s#^Environment=ANDROID_HOME=.*#Environment=ANDROID_HOME=$ANDROID_HOME_ALVO#" "$UNIT_NOVA" >"$UNIT_AJUSTADA" 2>/dev/null
if [ -f "$UNIT" ] && cmp -s "$UNIT" "$UNIT_AJUSTADA"; then
	ok "serviço (unit)" "$UNIT atualizada"
else
	falta "serviço (unit)" "$([ -f "$UNIT" ] && echo 'diferente da versão do repositório' || echo 'não instalada')"
	if ! binario_novo; then
		echo "        atualize o ponte-adb-servidor primeiro: a unit nova não funciona com o executável antigo"
	elif [ -s "$UNIT_AJUSTADA" ] && confirmar "Instalar a unit em $UNIT?"; then
		install -m 0644 "$UNIT_AJUSTADA" "$UNIT" && systemctl daemon-reload && resolvido "serviço (unit)"
	fi
fi

# 8. Serviço no ar
if systemctl is-enabled --quiet ponte-adb-servidor 2>/dev/null && systemctl is-active --quiet ponte-adb-servidor; then
	ok "serviço" "ativo e liga com a máquina"
	dono="$(ps -o user= -p "$(systemctl show -p MainPID --value ponte-adb-servidor)" 2>/dev/null | tr -d ' ')"
	if [ "$dono" != "$USUARIO_SERVICO" ]; then
		falta "serviço sem root" "roda como ${dono:-?}, não como $USUARIO_SERVICO"
		if confirmar "Reiniciar o serviço para usar a unit nova? (o PC reconecta sozinho)"; then
			systemctl restart ponte-adb-servidor && sleep 2 && systemctl is-active --quiet ponte-adb-servidor && resolvido "serviço sem root"
		fi
	fi
else
	falta "serviço" "parado ou não habilitado"
	if [ -x "$BIN" ] && [ -f "$UNIT" ] && confirmar "Habilitar e iniciar o ponte-adb-servidor?"; then
		systemctl enable --now ponte-adb-servidor >/dev/null 2>&1 && sleep 2 && systemctl is-active --quiet ponte-adb-servidor &&
			resolvido "serviço"
	fi
fi
if systemctl is-active --quiet ponte-adb-servidor; then
	for p in ":$PORTA_PC" "$ADB_AGENTE"; do
		if ss -ltnH "sport = :${p##*:}" | grep -q .; then ok "porta $p" "escutando"; else falta "porta $p" "ninguém escutando; veja journalctl -u ponte-adb-servidor -n 30"; fi
	done
	if ss -ltnH "sport = :${ADB_AGENTE##*:}" | grep -qvE '127\.0\.0\.1:'; then
		falta "porta $ADB_AGENTE" "aberta para fora de 127.0.0.1: qualquer um na rede controlaria os aparelhos"
	fi
fi

# 9. Firewall
if command -v ufw >/dev/null && ufw status | grep -q "Status: active"; then
	if ufw status | grep -qE "^$PORTA_PC(/tcp)?[[:space:]]"; then
		ok "firewall (ufw)" "porta $PORTA_PC liberada: $(ufw status | grep -E "^$PORTA_PC(/tcp)?[[:space:]]" | awk '{print $NF}' | paste -sd, -)"
		if ufw status | grep -E "^$PORTA_PC(/tcp)?[[:space:]]" | grep -q "Anywhere"; then
			aviso "firewall (ufw)" "porta $PORTA_PC aberta para qualquer origem; prefira só a rede dos PCs"
		fi
	else
		falta "firewall (ufw)" "porta $PORTA_PC fechada: o PC não consegue conectar"
		if [ -z "$ORIGEM" ] && [ "$SIM" = 0 ] && [ -t 0 ]; then
			read -r -p "De qual IP ou rede chegam os PCs (ex.: 192.168.0.0/24)? Enter para pular: " ORIGEM
		fi
		if [ -n "$ORIGEM" ] && confirmar "Liberar a porta $PORTA_PC só para $ORIGEM?"; then
			ufw allow from "$ORIGEM" to any port "$PORTA_PC" proto tcp comment 'ponte-adb' >/dev/null && resolvido "firewall (ufw)"
		elif [ -z "$ORIGEM" ]; then
			echo "        use --origem <ip/rede>; para descobrir: tcpdump -ni any 'tcp dst port $PORTA_PC' enquanto o PC tenta conectar"
		fi
	fi
else
	aviso "firewall" "ufw inativo ou ausente; confira se a porta $PORTA_PC chega a este servidor só da rede dos PCs"
fi

echo
if [ "${#FALTAS[@]}" -eq 0 ]; then
	printf '\033[32mTudo certo.\033[0m Código de conexão para o PC: sudo %s codigo\n' "$BIN"
	exit 0
fi
printf '\033[31mAinda falta:\033[0m %s\n' "$(IFS=,; echo "${FALTAS[*]}" | sed 's/,/, /g')"
exit 1
