# Segurança

## Como avisar de uma vulnerabilidade

Não abra issue pública. Use o [aviso privado de vulnerabilidade do GitHub](../../security/advisories/new) deste
repositório. Responderemos assim que possível.

## Em quem cada ponta confia

| Quem | Pode | Não pode |
|---|---|---|
| Quem tem o código `PONTE-...` | ocupar o lugar do PC conectado e entregar aparelhos (reais ou falsos) ao agente | nada no servidor além da porta da ponte |
| O servidor (ou quem o controlar) | tudo o que o adb permite nos aparelhos ligados ao PC: shell, instalar apps, ler telas e logs, `adb reverse` (que alcança serviços em `localhost` do PC pelo aparelho) | rodar programas no PC. Com `--permitir-emulador`, só listar, ligar e desligar emuladores existentes |
| Qualquer usuário ou processo local do servidor | usar `127.0.0.1:5038` sem senha, com os mesmos poderes do agente | — |
| A rede no meio | ver que há tráfego TLS 1.3 até a porta 7070 | ler ou alterar o tráfego (o PC fixa o certificado do servidor) |

Consequências práticas:

- **O código é uma senha.** Entregue por canal privado. Se vazar: `sudo ponte-adb-servidor novo-codigo` (o serviço
  passa a recusar o antigo e desconecta quem o usava em até 5 segundos).
- **Use um servidor de um dono só.** Como a porta `127.0.0.1:5038` não tem senha (o protocolo do adb não tem), qualquer
  conta local do servidor controla os aparelhos do PC conectado.
- **Prefira emulador a celular pessoal.** Num celular físico o agente tem os mesmos poderes de um `adb` no USB.
- **Ligar duas redes abre um caminho entre elas.** A ponte não roteia tráfego, mas quem controla o servidor tem shell no
  aparelho e, por ele, alcança o que o aparelho alcança na rede dele. Confirme que a política da rede permite esse uso e
  feche a ponte quando não precisar dela.
- **O que vem do aparelho não é confiável para o agente.** Quem tem o código pode conectar um aparelho falso; telas,
  logs e textos de apps podem tentar dar instruções ao agente (prompt injection).
- **Os filtros do PC não são uma fronteira de segurança.** O `ponte-adb.exe` recusa `kill`, `connect` e `pair` para
  proteger o Android Studio e a rede do PC de erros do agente, mas um servidor comprometido ainda tem shell nos
  aparelhos e `adb reverse`. Proteja o servidor.

## Medidas no código

- TLS 1.3 com a impressão digital SHA-256 do certificado fixada no código de conexão (sem CA).
- Segredo de 192 bits, comparado em tempo constante; nunca escrito em log.
- Antes da autenticação: linha de no máximo 16 KiB, 10 s de prazo e no máximo 32 conexões pendentes.
- Serviço sem root (`User=ponte-adb`) e com as proteções do systemd (`ProtectSystem=strict`, `NoNewPrivileges`,
  filtro de chamadas de sistema, sem capabilities).
- Texto vindo do PC (nome do computador, aparelhos) é limpo antes de ir para o log.
- Instalação do adb no PC: só se ele faltar e a pessoa aceitar na janela. O endereço (HTTPS, `dl.google.com`) é fixo no
  código e o servidor não participa. O Google não publica SHA-256 para esse endereço: a confiança é no TLS do site.
- Ações de emulador: desligadas por padrão, nomes conferidos na lista do emulador, executadas sem shell.

## Releases

Cada release traz `SHA256SUMS.txt`. Os scripts de `scripts/` conferem o SHA-256 antes de instalar. Os executáveis
não são assinados; o Windows mostra um aviso na primeira execução.
