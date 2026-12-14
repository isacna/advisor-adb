// ponte-adb-servidor: recebe a conexão do PC com o Android Studio e oferece os
// aparelhos dele, em 127.0.0.1, para o adb do agente (ADB_SERVER_SOCKET).
package main

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"ponte-adb/internal/ponte"
)

// maxApertosPendentes limita conexões que ainda não mostraram o segredo.
const maxApertosPendentes = 32

type estado struct {
	mu     sync.Mutex
	sessao *yamux.Session
	origem string
	token  string // segredo com que a sessão atual entrou
}

func (e *estado) trocar(s *yamux.Session, origem, computador, token string) {
	e.mu.Lock()
	antiga, origemAntiga := e.sessao, e.origem
	e.sessao, e.origem, e.token = s, origem, token
	e.mu.Unlock()
	if antiga != nil && !antiga.IsClosed() {
		log.Printf("PC %s substituído por %s (mesmo código)", origemAntiga, origem)
		go avisarSubstituido(antiga, computador)
	}
}

// avisarSubstituido conta ao PC antigo quem tomou o lugar dele, para ele parar
// de reconectar em vez de disputar a vaga com o novo, e então o desconecta.
func avisarSubstituido(s *yamux.Session, computador string) {
	defer s.Close()
	st, err := s.Open()
	if err != nil {
		return
	}
	defer st.Close()
	_ = st.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := st.Write(ponte.PedidoADB(ponte.PrefixoSubstituido + ponte.Limpar(computador, 64))); err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, st) // espera o PC fechar o canal: sinal de que leu
}

func (e *estado) atual() *yamux.Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sessao != nil && e.sessao.IsClosed() {
		e.sessao = nil
	}
	return e.sessao
}

// derrubarSeTokenMudou fecha a sessão que entrou com um segredo que não vale mais.
func (e *estado) derrubarSeTokenMudou(token string) {
	e.mu.Lock()
	s, origem := e.sessao, e.origem
	mudou := s != nil && !s.IsClosed() && e.token != token
	if mudou {
		e.sessao = nil
	}
	e.mu.Unlock()
	if mudou {
		log.Printf("código de conexão trocado: desconectado %s", origem)
		_ = s.Close()
	}
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	dir := flag.String("dados", padraoDados(), "pasta do certificado e do segredo")
	escuta := flag.String("escuta", ":7070", "endereço onde o PC se conecta")
	anuncio := flag.String("endereco", "", "host:porta que vai no código (padrão: IP desta máquina + porta de -escuta)")
	local := flag.String("adb-local", "127.0.0.1:5038", "onde o adb do agente se conecta (ADB_SERVER_SOCKET=tcp:...)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "uso: ponte-adb-servidor [opções]                     inicia a ponte\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] codigo              mostra o código de conexão\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] novo-codigo         troca o segredo; quem usava o antigo é desconectado\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] emulador listar     aparelhos virtuais do PC e os ligados\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] emulador ligar <avd> [frio]   frio: sem Quick Boot (tela preta, offline)\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] emulador desligar <serial>\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor versao\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	switch flag.Arg(0) {
	case "", "codigo", "novo-codigo":
	case "emulador":
		os.Exit(comandoEmulador(*local, flag.Args()[1:]))
	case "versao":
		fmt.Println(versao())
		return
	default:
		flag.Usage()
		os.Exit(2)
	}

	cert, token, err := carregarOuCriar(*dir)
	if err != nil {
		log.Fatalf("não foi possível preparar %s: %v", *dir, err)
	}
	if flag.Arg(0) == "novo-codigo" {
		if token, err = trocarToken(*dir); err != nil {
			log.Fatalf("não foi possível trocar o segredo em %s: %v", *dir, err)
		}
	}
	endereco := *anuncio
	if endereco == "" {
		_, porta, _ := net.SplitHostPort(*escuta)
		endereco = net.JoinHostPort(ipLocal(), porta)
	}
	codigo := ponte.Codigo{
		Endereco:    endereco,
		Token:       token,
		Certificado: ponte.ImpressaoDigital(cert.Certificate[0]),
	}.String()

	if flag.Arg(0) != "" {
		fmt.Println(codigo)
		if flag.Arg(0) == "novo-codigo" {
			fmt.Fprintln(os.Stderr, "O serviço passa a aceitar só este código em até 5 segundos e desconecta quem usava o antigo.")
		}
		return
	}

	versaoLocal := versaoADB()
	e := &estado{}

	ln, err := tls.Listen("tcp", *escuta, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
	if err != nil {
		log.Fatalf("não foi possível escutar em %s: %v", *escuta, err)
	}
	lnLocal, err := net.Listen("tcp", *local)
	if err != nil {
		log.Fatalf("não foi possível escutar em %s (outro adb já está nessa porta? rode 'adb kill-server' com ADB_SERVER_SOCKET=tcp:%s): %v", *local, *local, err)
	}

	log.Printf("ponte %s pronta: PCs em %s, adb do agente em %s", versao(), *escuta, *local)
	log.Printf("para ver o código de conexão: ponte-adb-servidor codigo")

	go aceitarPCs(ln, *dir, versaoLocal, e)
	go vigiarSegredo(*dir, e)
	aceitarAgente(lnLocal, e)
}

func aceitarPCs(ln net.Listener, dir, versaoLocal string, e *estado) {
	pendentes := make(chan struct{}, maxApertosPendentes)
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Printf("erro ao aceitar PC: %v", err)
			time.Sleep(time.Second)
			continue
		}
		select {
		case pendentes <- struct{}{}:
		default:
			_ = c.Close() // muitas conexões sem se identificar ao mesmo tempo
			continue
		}
		go func() {
			s, origem := apertoDeMao(c, dir, versaoLocal, e)
			<-pendentes
			if s != nil {
				<-s.CloseChan()
				log.Printf("PC desconectado: %s", origem)
			}
		}()
	}
}

func apertoDeMao(c net.Conn, dir, versaoLocal string, e *estado) (*yamux.Session, string) {
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	var ola ponte.Ola
	if err := ponte.LerLinha(r, &ola); err != nil {
		_ = c.Close()
		return nil, ""
	}
	token, err := lerToken(dir)
	if err != nil {
		log.Printf("não consegui ler o segredo em %s: %v", dir, err)
		_ = ponte.EscreverLinha(c, ponte.Resposta{Mensagem: "o servidor está com problema; avise quem administra"})
		_ = c.Close()
		return nil, ""
	}
	if subtle.ConstantTimeCompare([]byte(ola.Token), []byte(token)) != 1 {
		log.Printf("recusado %s: código errado ou antigo", c.RemoteAddr())
		_ = ponte.EscreverLinha(c, ponte.Resposta{Mensagem: "código de conexão errado ou antigo: peça um novo"})
		_ = c.Close()
		return nil, ""
	}
	if err := ponte.EscreverLinha(c, ponte.Resposta{OK: true, Mensagem: "conectado"}); err != nil {
		_ = c.Close()
		return nil, ""
	}
	_ = c.SetDeadline(time.Time{})
	if r.Buffered() > 0 {
		_ = c.Close() // o PC não fala nada além do olá antes da sessão
		return nil, ""
	}
	s, err := yamux.Server(c, ponte.ConfigYamux())
	if err != nil {
		_ = c.Close()
		return nil, ""
	}
	origem := fmt.Sprintf("%s (%s)", ponte.Limpar(ola.Computador, 64), c.RemoteAddr())
	e.trocar(s, origem, ola.Computador, token)
	log.Printf("PC conectado: %s, adb %s, aparelhos: %s", origem, ponte.Limpar(ola.VersaoADB, 40), lista(ola.Aparelhos))
	if versaoLocal != "" && ola.VersaoADB != "" && versaoLocal != ola.VersaoADB {
		log.Printf("aviso: adb do PC (%s) e deste servidor (%s) são de versões diferentes; se o agente não enxergar aparelhos, atualize o Platform-Tools no Android Studio", ponte.Limpar(ola.VersaoADB, 40), versaoLocal)
	}
	return s, origem
}

// vigiarSegredo desconecta o PC quando alguém roda "novo-codigo".
func vigiarSegredo(dir string, e *estado) {
	for range time.Tick(5 * time.Second) {
		if token, err := lerToken(dir); err == nil {
			e.derrubarSeTokenMudou(token)
		}
	}
}

func aceitarAgente(ln net.Listener, e *estado) {
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Printf("erro ao aceitar o adb do agente: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go repassar(c, e)
	}
}

func repassar(c net.Conn, e *estado) {
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	bruto, pedido, err := ponte.LerPedidoADB(c)
	if err != nil {
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})

	// Nunca deixar o agente derrubar o adb do Android Studio. O PC também
	// recusa; aqui só responde OKAY para o "adb kill-server" do agente não dar erro.
	if ponte.EhKill(pedido) {
		_, _ = c.Write([]byte("OKAY"))
		_ = c.Close()
		return
	}
	if ponte.PedidoReservado(pedido) {
		_, _ = c.Write(ponte.RespostaADB(false, "pedido reservado à própria ponte"))
		_ = c.Close()
		return
	}

	s := e.atual()
	if s == nil {
		_, _ = c.Write(ponte.RespostaADB(false, "nenhum PC conectado à ponte: abra o ponte-adb.exe no computador com o Android Studio"))
		_ = c.Close()
		return
	}
	st, err := s.Open()
	if err != nil {
		_, _ = c.Write(ponte.RespostaADB(false, "a conexão com o PC caiu; aguarde o ponte-adb.exe reconectar"))
		_ = c.Close()
		return
	}
	if _, err := st.Write(bruto); err != nil {
		_ = st.Close()
		_ = c.Close()
		return
	}
	ponte.Encanar(c, st)
}

// comandoEmulador fala com o serviço pela porta do adb do agente, que repassa
// o pedido ao ponte-adb.exe do PC.
func comandoEmulador(local string, args []string) int {
	var pedido string
	switch {
	case len(args) == 1 && args[0] == "listar":
		pedido = "listar"
	case len(args) == 2 && (args[0] == "ligar" || args[0] == "desligar"):
		pedido = args[0] + ":" + args[1]
	case len(args) == 3 && args[0] == "ligar" && args[2] == "frio":
		pedido = "ligar:" + args[1] + ":frio"
	default:
		fmt.Fprintln(os.Stderr, "uso: ponte-adb-servidor emulador listar | ligar <avd> [frio] | desligar <serial>")
		return 2
	}
	c, err := net.DialTimeout("tcp", local, 5*time.Second)
	if err != nil {
		fmt.Fprintf(os.Stderr, "o serviço ponte-adb-servidor não está respondendo em %s: %v\n", local, err)
		return 1
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(60 * time.Second))
	if _, err := c.Write(ponte.PedidoADB(ponte.PrefixoEmulador + pedido)); err != nil {
		fmt.Fprintln(os.Stderr, "erro ao falar com o serviço:", err)
		return 1
	}
	ok, msg, err := ponte.LerRespostaADB(c)
	switch {
	case err != nil && errors.Is(err, os.ErrDeadlineExceeded):
		fmt.Fprintln(os.Stderr, "o PC não respondeu a tempo")
		return 1
	case err != nil || !strings.HasPrefix(msg, "ponte: "):
		// Um ponte-adb.exe antigo repassa o pedido ao adb, que não o entende.
		fmt.Fprintln(os.Stderr, "o ponte-adb.exe do PC é de uma versão sem suporte a emulador: peça para baixar a versão nova")
		return 1
	}
	msg = strings.TrimPrefix(msg, "ponte: ")
	if !ok {
		fmt.Fprintln(os.Stderr, msg)
		return 1
	}
	fmt.Println(strings.TrimRight(msg, "\n"))
	return 0
}

func lista(a []string) string {
	if len(a) == 0 {
		return "nenhum"
	}
	var r []string
	for i, s := range a {
		if i == 16 {
			r = append(r, "…")
			break
		}
		r = append(r, ponte.Limpar(s, 80))
	}
	return strings.Join(r, ", ")
}

func versao() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(desconhecida)"
}

// padraoDados é o mesmo para o serviço (systemd, sem HOME) e para o comando
// "codigo" rodado no terminal; senão cada um geraria um certificado.
func padraoDados() string {
	if d := os.Getenv("PONTE_ADB_DADOS"); d != "" {
		return d
	}
	if os.Geteuid() == 0 {
		return "/var/lib/ponte-adb"
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "ponte-adb")
	}
	return ".ponte-adb"
}

func carregarOuCriar(dir string) (tls.Certificate, string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, "", err
	}
	certPath, chavePath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "chave.pem")

	if _, err := os.Stat(certPath); os.IsNotExist(err) {
		if err := gerarCertificado(dir, certPath, chavePath); err != nil {
			return tls.Certificate{}, "", err
		}
	}
	cert, err := tls.LoadX509KeyPair(certPath, chavePath)
	if err != nil {
		return tls.Certificate{}, "", err
	}

	tok, err := lerToken(dir)
	if err != nil {
		if tok, err = trocarToken(dir); err != nil {
			return tls.Certificate{}, "", err
		}
	}
	return cert, tok, nil
}

// lerToken só lê: o serviço nunca cria segredo enquanto roda.
func lerToken(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "token"))
	if err != nil {
		return "", err
	}
	tok := string(bytes.TrimSpace(b))
	if tok == "" {
		return "", errors.New("arquivo do segredo vazio")
	}
	return tok, nil
}

func trocarToken(dir string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	return tok, gravar(dir, "token", []byte(tok), 0o600)
}

// gravar escreve num arquivo temporário e renomeia, para o serviço nunca ler um
// arquivo pela metade. Rodando como root, o arquivo fica com o dono da pasta
// (o usuário do serviço), senão o serviço não conseguiria lê-lo.
func gravar(dir, nome string, dados []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(dir, "."+nome+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(dados); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	if err := igualarDono(tmp.Name(), dir); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, nome))
}

func gerarCertificado(dir, certPath, chavePath string) error {
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	modelo := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "ponte-adb"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, &chave.PublicKey, chave)
	if err != nil {
		return err
	}
	chaveDer, err := x509.MarshalECPrivateKey(chave)
	if err != nil {
		return err
	}
	if err := gravar(dir, filepath.Base(chavePath), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: chaveDer}), 0o600); err != nil {
		return err
	}
	return gravar(dir, filepath.Base(certPath), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

func ipLocal() string {
	c, err := net.Dial("udp", "10.255.255.255:9")
	if err == nil {
		defer c.Close()
		return c.LocalAddr().(*net.UDPAddr).IP.String()
	}
	return "127.0.0.1"
}

func versaoADB() string {
	adb := "adb"
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if d := os.Getenv(v); d != "" {
			adb = filepath.Join(d, "platform-tools", "adb")
		}
	}
	cmd := exec.Command(adb, "version")
	cmd.Env = append(os.Environ(), "ADB_SERVER_SOCKET=tcp:127.0.0.1:1") // não tocar em servidor nenhum
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return ponte.VersaoDaSaida(string(out))
}
