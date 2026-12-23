// ponte-adb: roda no computador com o Android Studio. Leva os aparelhos e
// emuladores do adb deste computador até o servidor do agente de IA.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/yamux"

	"ponte-adb/internal/ponte"
)

const adbLocal = "127.0.0.1:5037"

// config é o que fica salvo em %AppData%\ponte-adb\config.json.
type config struct {
	Codigo           string `json:"codigo"`
	PermitirEmulador bool   `json:"permitirEmulador,omitempty"`
}

func main() {
	defer pausarSeErro()

	cfgPath := caminhoConfig()
	cfg := lerConfig(cfgPath)
	novo, mudouConfig := false, false
	for _, a := range os.Args[1:] {
		switch strings.TrimLeft(a, "-/") {
		case "novo-codigo":
			novo = true
		case "permitir-emulador":
			mudouConfig = true
			cfg.PermitirEmulador = true
			gravarConfig(cfgPath, cfg)
			fmt.Println("O agente de IA agora pode ligar e desligar emuladores deste computador.")
		case "bloquear-emulador":
			mudouConfig = true
			cfg.PermitirEmulador = false
			gravarConfig(cfgPath, cfg)
			fmt.Println("O agente de IA não pode mais ligar nem desligar emuladores deste computador.")
		default:
			if strings.HasPrefix(a, "PONTE-") {
				fmt.Println("Não passe o código na linha de comando: cole quando o programa pedir.")
			} else {
				fmt.Printf("Opção desconhecida: %s (use --novo-codigo, --permitir-emulador ou --bloquear-emulador)\n", a)
			}
		}
	}

	if !unicaAberta() {
		if mudouConfig && !novo {
			fmt.Println("A Ponte ADB que já está aberta passa a usar essa configuração.")
			return
		}
		falhar("a Ponte ADB já está aberta neste computador. Use a janela que já está aberta (veja na barra de tarefas) ou feche-a antes de abrir outra.")
	}

	codigo, err := ponte.LerCodigo(cfg.Codigo)
	if err != nil || novo {
		codigo = pedirCodigo(cfgPath)
	}

	adb, err := acharADB()
	if err != nil {
		adb, err = oferecerADB(err)
	}
	if err != nil {
		falhar(err.Error())
	}
	titulo("Ponte ADB")
	fmt.Printf("adb: %s\n", adb)
	iniciar := exec.Command(adb, "start-server")
	iniciar.Stdout, iniciar.Stderr = os.Stdout, os.Stderr
	if err := iniciar.Run(); err != nil {
		falhar("não foi possível iniciar o adb: " + err.Error())
	}
	versao := ponte.VersaoDaSaida(saida(adb, "version"))
	if lerConfig(cfgPath).PermitirEmulador {
		fmt.Println("O agente pode ligar e desligar emuladores (para impedir: ponte-adb.exe --bloquear-emulador).")
	}

	espera := 2 * time.Second
	for {
		conectado, err := sessao(codigo, adb, versao, cfgPath)
		if err != nil {
			var outro substituido
			if errors.As(err, &outro) {
				esperarParaRetomar(string(outro))
				espera = 2 * time.Second
				continue
			}
			var recusa recusado
			if errors.As(err, &recusa) {
				fmt.Printf("\nO servidor recusou: %s\n", recusa.Error())
				c := lerConfig(cfgPath)
				c.Codigo = ""
				gravarConfig(cfgPath, c)
				codigo = pedirCodigo(cfgPath)
				continue
			}
			fmt.Printf("%s  sem conexão com o servidor (%v). Tentando de novo em %s...\n", hora(), resumo(err), espera)
		}
		if conectado {
			espera = 2 * time.Second
		}
		time.Sleep(espera)
		espera = min(espera*2, 30*time.Second)
	}
}

type recusado string

func (r recusado) Error() string { return string(r) }

// substituido traz o nome do computador que entrou no lugar deste.
type substituido string

func (s substituido) Error() string { return "substituído por " + string(s) }

// esperarParaRetomar para de reconectar: senão este PC e o outro se derrubariam
// sem fim. Só volta quando a pessoa pede.
func esperarParaRetomar(computador string) {
	quem := "Outro computador"
	if computador != "" {
		quem = fmt.Sprintf("O computador %q", computador)
	}
	if nome, _ := os.Hostname(); computador != "" && strings.EqualFold(computador, nome) {
		quem = "Outra janela da Ponte ADB neste mesmo computador"
	}
	fmt.Printf("\n%s  DESCONECTADO: %s se conectou ao servidor com o mesmo código.\n", hora(), quem)
	fmt.Println("        Só um computador usa a ponte por vez, então esta janela parou de tentar.")
	fmt.Print("        Feche esta janela, ou aperte Enter para tomar a vez de volta.")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		os.Exit(0)
	}
}

// sessao conecta, atende o servidor até a conexão cair e diz se chegou a conectar.
func sessao(codigo ponte.Codigo, adb, versao, cfgPath string) (bool, error) {
	d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	raw, err := d.Dial("tcp", codigo.Endereco)
	if err != nil {
		return false, err
	}
	c := ponte.ClienteTLS(raw, codigo.Certificado)
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	nome, _ := os.Hostname()
	if err := ponte.EscreverLinha(c, ponte.Ola{Token: codigo.Token, Computador: nome, VersaoADB: versao, Aparelhos: aparelhos(adb)}); err != nil {
		_ = c.Close()
		return false, err
	}
	var resp ponte.Resposta
	if err := ponte.LerLinha(bufio.NewReader(c), &resp); err != nil {
		_ = c.Close()
		return false, err
	}
	if !resp.OK {
		_ = c.Close()
		return false, recusado(ponte.Limpar(resp.Mensagem, 200))
	}
	_ = c.SetDeadline(time.Time{})

	s, err := yamux.Client(c, ponte.ConfigYamux())
	if err != nil {
		_ = c.Close()
		return false, err
	}
	defer s.Close()

	fmt.Printf("\n%s  CONECTADO ao servidor %s.\n", hora(), codigo.Endereco)
	fmt.Println("        O agente de IA já pode ver os logs e usar os aparelhos abaixo.")
	fmt.Println("        Deixe esta janela aberta. Para parar, feche a janela.")
	go mostrarAparelhos(s, adb)

	trocado := make(chan string, 1)
	for {
		st, err := s.Accept()
		if err != nil {
			select {
			case quem := <-trocado:
				return true, substituido(quem)
			default:
			}
			fmt.Printf("%s  conexão com o servidor caiu.\n", hora())
			return true, nil
		}
		go atender(st, s, trocado, adb, cfgPath)
	}
}

// atender confere o primeiro pedido do servidor e o passa ao adb deste PC, ou
// atende ele mesmo os pedidos de emulador e o aviso de que outro PC entrou.
func atender(st net.Conn, s *yamux.Session, trocado chan<- string, adb, cfgPath string) {
	_ = st.SetReadDeadline(time.Now().Add(30 * time.Second))
	bruto, pedido, err := ponte.LerPedidoADB(st)
	if err != nil {
		_ = st.Close()
		return
	}
	_ = st.SetReadDeadline(time.Time{})

	if quem, ok := strings.CutPrefix(pedido, ponte.PrefixoSubstituido); ok {
		select {
		case trocado <- ponte.Limpar(quem, 64):
		default:
		}
		_ = st.Close()
		_ = s.Close()
		return
	}

	if motivo := ponte.PedidoBloqueado(pedido); motivo != "" {
		fmt.Printf("%s  pedido recusado (%s): %s\n", hora(), ponte.Limpar(pedido, 80), motivo)
		_, _ = st.Write(ponte.RespostaADB(false, motivo))
		_ = st.Close()
		return
	}
	if strings.HasPrefix(pedido, ponte.PrefixoEmulador) {
		ok, msg := emulador(adb, strings.TrimPrefix(pedido, ponte.PrefixoEmulador), lerConfig(cfgPath).PermitirEmulador)
		_, _ = st.Write(ponte.RespostaADB(ok, msg))
		_ = st.Close()
		return
	}

	a, err := net.DialTimeout("tcp", adbLocal, 5*time.Second)
	if err != nil {
		_ = exec.Command(adb, "start-server").Run()
		if a, err = net.DialTimeout("tcp", adbLocal, 5*time.Second); err != nil {
			_, _ = st.Write(ponte.RespostaADB(false, "o adb do PC não está respondendo"))
			_ = st.Close()
			return
		}
	}
	if _, err := a.Write(bruto); err != nil {
		_ = a.Close()
		_ = st.Close()
		return
	}
	ponte.Encanar(st, a)
}

func mostrarAparelhos(s *yamux.Session, adb string) {
	var antes []string
	primeira := true
	for !s.IsClosed() {
		agora := aparelhos(adb)
		if primeira || !slices.Equal(agora, antes) {
			if len(agora) == 0 {
				fmt.Printf("%s  Nenhum aparelho. Abra um emulador no Android Studio (Device Manager) ou ligue o celular no USB com a depuração USB ativada.\n", hora())
			} else {
				fmt.Printf("%s  Aparelhos: %s\n", hora(), strings.Join(agora, ", "))
			}
			antes, primeira = agora, false
		}
		select {
		case <-s.CloseChan():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func aparelhos(adb string) []string {
	var r []string
	for _, l := range strings.Split(saida(adb, "devices"), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && f[0] != "List" {
			if f[1] == "device" {
				r = append(r, f[0])
			} else {
				r = append(r, f[0]+" ("+traduzirEstado(f[1])+")")
			}
		}
	}
	return r
}

func traduzirEstado(e string) string {
	switch e {
	case "unauthorized":
		return "aceite a depuração na tela do celular"
	case "offline":
		return "desconectado"
	}
	return e
}

func saida(adb string, args ...string) string {
	out, _ := exec.Command(adb, args...).Output()
	return string(out)
}

func acharADB() (string, error) {
	nome := "adb"
	if runtime.GOOS == "windows" {
		nome = "adb.exe"
	}
	var candidatos []string
	for _, d := range pastasSDK() {
		candidatos = append(candidatos, filepath.Join(d, "platform-tools", nome))
	}
	for _, c := range candidatos {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	if p, err := exec.LookPath(nome); err == nil {
		return p, nil
	}
	return "", errors.New("não encontrei o adb. Abra o Android Studio > Settings > Languages & Frameworks > Android SDK > SDK Tools e instale o \"Android SDK Platform-Tools\"")
}

// pastasSDK são os lugares onde o Android Studio costuma pôr o SDK.
func pastasSDK() []string {
	var r []string
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if d := os.Getenv(v); d != "" {
			r = append(r, d)
		}
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		r = append(r, filepath.Join(d, "Android", "Sdk"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		r = append(r,
			filepath.Join(h, "AppData", "Local", "Android", "Sdk"),
			filepath.Join(h, "Library", "Android", "sdk"),
			filepath.Join(h, "Android", "Sdk"))
	}
	return r
}

func caminhoConfig() string {
	if d, err := os.UserConfigDir(); err == nil {
		_ = os.MkdirAll(filepath.Join(d, "ponte-adb"), 0o700)
		return filepath.Join(d, "ponte-adb", "config.json")
	}
	return "ponte-adb.json"
}

func lerConfig(path string) config {
	var c config
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func gravarConfig(path string, c config) {
	b, _ := json.Marshal(c)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func pedirCodigo(path string) ponte.Codigo {
	titulo("Ponte ADB - primeira configuração")
	fmt.Println("Cole o código de conexão (começa com PONTE-) e aperte Enter.")
	fmt.Println("Quem cuida do servidor do agente gera esse código.")
	in := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("> ")
		linha, err := in.ReadString('\n')
		if err != nil && linha == "" {
			falhar("nenhum código informado")
		}
		c, err := ponte.LerCodigo(linha)
		if err != nil {
			fmt.Println("   " + err.Error())
			continue
		}
		cfg := lerConfig(path)
		cfg.Codigo = strings.TrimSpace(linha)
		gravarConfig(path, cfg)
		fmt.Println("   Código salvo. Nas próximas vezes é só abrir o programa.")
		return c
	}
}

func titulo(t string) {
	fmt.Printf("\n== %s ==\n", t)
}

func hora() string { return time.Now().Format("15:04:05") }

func resumo(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "não é o do código"):
		return "o servidor não confere com o código; peça um código novo"
	case strings.Contains(s, "refused"), strings.Contains(s, "recusou"):
		return "servidor desligado ou porta bloqueada"
	case strings.Contains(s, "timeout"), strings.Contains(s, "i/o timeout"):
		return "servidor não respondeu: confira a rede/VPN"
	}
	return s
}

var falhou bool

func falhar(msg string) {
	fmt.Println("\nERRO: " + msg)
	falhou = true
	pausarSeErro()
	os.Exit(1)
}

func pausarSeErro() {
	if falhou && runtime.GOOS == "windows" {
		fmt.Print("\nAperte Enter para fechar.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
}
