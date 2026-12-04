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
	"flag"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"ponte-adb/internal/ponte"
)

type estado struct {
	mu     sync.Mutex
	sessao *yamux.Session
	origem string
}

func (e *estado) trocar(s *yamux.Session, origem string) {
	e.mu.Lock()
	antiga := e.sessao
	e.sessao, e.origem = s, origem
	e.mu.Unlock()
	if antiga != nil {
		_ = antiga.Close()
	}
}

func (e *estado) atual() *yamux.Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sessao != nil && e.sessao.IsClosed() {
		e.sessao = nil
	}
	return e.sessao
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	dir := flag.String("dados", padraoDados(), "pasta do certificado e do segredo")
	escuta := flag.String("escuta", ":7070", "endereço onde o PC se conecta")
	anuncio := flag.String("endereco", "", "host:porta que vai no código (padrão: IP desta máquina + porta de -escuta)")
	local := flag.String("adb-local", "127.0.0.1:5038", "onde o adb do agente se conecta (ADB_SERVER_SOCKET=tcp:...)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "uso: ponte-adb-servidor [opções]          inicia a ponte\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] codigo   só mostra o código de conexão\n")
		fmt.Fprintf(os.Stderr, "     ponte-adb-servidor [opções] novo-codigo  troca o segredo (o código antigo deixa de valer)\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.Arg(0) == "novo-codigo" {
		_ = os.Remove(filepath.Join(*dir, "token"))
	}
	cert, token, err := carregarOuCriar(*dir)
	if err != nil {
		log.Fatalf("não foi possível preparar %s: %v", *dir, err)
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

	if flag.Arg(0) == "codigo" || flag.Arg(0) == "novo-codigo" {
		fmt.Println(codigo)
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

	log.Printf("ponte pronta: PCs em %s, adb do agente em %s", *escuta, *local)
	log.Printf("para ver o código de conexão: ponte-adb-servidor codigo")

	go aceitarPCs(ln, token, versaoLocal, e)
	aceitarAgente(lnLocal, e)
}

func aceitarPCs(ln net.Listener, token, versaoLocal string, e *estado) {
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Printf("erro ao aceitar PC: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go apertoDeMao(c, token, versaoLocal, e)
	}
}

func apertoDeMao(c net.Conn, token, versaoLocal string, e *estado) {
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	var ola ponte.Ola
	if err := ponte.LerLinha(r, &ola); err != nil {
		_ = c.Close()
		return
	}
	if subtle.ConstantTimeCompare([]byte(ola.Token), []byte(token)) != 1 {
		log.Printf("recusado %s: código errado ou antigo", c.RemoteAddr())
		_ = ponte.EscreverLinha(c, ponte.Resposta{Mensagem: "código de conexão errado ou antigo: peça um novo"})
		_ = c.Close()
		return
	}
	if err := ponte.EscreverLinha(c, ponte.Resposta{OK: true, Mensagem: "conectado"}); err != nil {
		_ = c.Close()
		return
	}
	_ = c.SetDeadline(time.Time{})
	if r.Buffered() > 0 {
		_ = c.Close() // o PC não fala nada além do olá antes da sessão
		return
	}
	s, err := yamux.Server(c, ponte.ConfigYamux())
	if err != nil {
		_ = c.Close()
		return
	}
	origem := fmt.Sprintf("%s (%s)", ola.Computador, c.RemoteAddr())
	e.trocar(s, origem)
	log.Printf("PC conectado: %s, adb %s, aparelhos: %s", origem, ola.VersaoADB, lista(ola.Aparelhos))
	if versaoLocal != "" && ola.VersaoADB != "" && versaoLocal != ola.VersaoADB {
		log.Printf("aviso: adb do PC (%s) e deste servidor (%s) são de versões diferentes; se o agente não enxergar aparelhos, atualize o Platform-Tools no Android Studio", ola.VersaoADB, versaoLocal)
	}
	<-s.CloseChan()
	log.Printf("PC desconectado: %s", origem)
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

	// Nunca deixar o agente derrubar o adb do Android Studio.
	if pedido == "host:kill" || pedido == "host:kill-server" {
		_, _ = c.Write([]byte("OKAY"))
		_ = c.Close()
		return
	}

	s := e.atual()
	if s == nil {
		_, _ = c.Write(falha("nenhum PC conectado à ponte: abra o ponte-adb.exe no computador com o Android Studio"))
		_ = c.Close()
		return
	}
	st, err := s.Open()
	if err != nil {
		_, _ = c.Write(falha("a conexão com o PC caiu; aguarde o ponte-adb.exe reconectar"))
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

func falha(msg string) []byte {
	return []byte(fmt.Sprintf("FAIL%04x%s", len(msg), msg))
}

func lista(a []string) string {
	if len(a) == 0 {
		return "nenhum"
	}
	return strings.Join(a, ", ")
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
	certPath, chavePath, tokenPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "chave.pem"), filepath.Join(dir, "token")

	if _, err := os.Stat(certPath); os.IsNotExist(err) {
		if err := gerarCertificado(certPath, chavePath); err != nil {
			return tls.Certificate{}, "", err
		}
	}
	cert, err := tls.LoadX509KeyPair(certPath, chavePath)
	if err != nil {
		return tls.Certificate{}, "", err
	}

	tok, err := os.ReadFile(tokenPath)
	if err != nil || len(bytes.TrimSpace(tok)) == 0 {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return tls.Certificate{}, "", err
		}
		tok = []byte(hex.EncodeToString(b))
		if err := os.WriteFile(tokenPath, tok, 0o600); err != nil {
			return tls.Certificate{}, "", err
		}
	}
	return cert, string(bytes.TrimSpace(tok)), nil
}

func gerarCertificado(certPath, chavePath string) error {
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
	if err := os.WriteFile(chavePath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: chaveDer}), 0o600); err != nil {
		return err
	}
	return os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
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
