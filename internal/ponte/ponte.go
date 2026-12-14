// Package ponte reúne o que as duas pontas compartilham: o código de conexão,
// o aperto de mão e a cópia de dados entre conexões.
package ponte

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/hashicorp/yamux"
)

// Codigo é o que o usuário cola no executável do PC: endereço do servidor,
// segredo e impressão digital do certificado (fixa o servidor, sem CA).
type Codigo struct {
	Endereco    string `json:"h"`
	Token       string `json:"t"`
	Certificado string `json:"f"`
}

const prefixoCodigo = "PONTE-"

func (c Codigo) String() string {
	b, _ := json.Marshal(c)
	return prefixoCodigo + base64.RawURLEncoding.EncodeToString(b)
}

func LerCodigo(s string) (Codigo, error) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'")
	if !strings.HasPrefix(s, prefixoCodigo) {
		return Codigo{}, errors.New("o código deve começar com PONTE-")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, prefixoCodigo))
	if err != nil {
		return Codigo{}, errors.New("código incompleto: copie a linha inteira")
	}
	var c Codigo
	if err := json.Unmarshal(b, &c); err != nil || c.Endereco == "" || c.Token == "" || c.Certificado == "" {
		return Codigo{}, errors.New("código inválido: copie a linha inteira")
	}
	return c, nil
}

// ImpressaoDigital é o SHA-256 do certificado em hexadecimal.
func ImpressaoDigital(der []byte) string {
	s := sha256.Sum256(der)
	return hex.EncodeToString(s[:])
}

// ConfigTLSCliente aceita só o certificado cuja impressão digital veio no código.
func ConfigTLSCliente(impressao string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // a verificação é a impressão digital abaixo
		VerifyPeerCertificate: func(certs [][]byte, _ [][]*x509.Certificate) error {
			if len(certs) == 0 || ImpressaoDigital(certs[0]) != impressao {
				return errors.New("o servidor não é o do código de conexão")
			}
			return nil
		},
	}
}

// Ola é a primeira linha que o PC manda.
type Ola struct {
	Token      string   `json:"token"`
	Computador string   `json:"computador"`
	VersaoADB  string   `json:"versaoAdb"`
	Aparelhos  []string `json:"aparelhos"`
}

// Resposta é a linha que o servidor devolve.
type Resposta struct {
	OK       bool   `json:"ok"`
	Mensagem string `json:"mensagem"`
}

func EscreverLinha(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// TamanhoMaximoLinha limita o olá e a resposta. O servidor lê o olá antes de
// conferir o segredo; sem limite, qualquer um esgotaria a memória dele.
const TamanhoMaximoLinha = 16 * 1024

var ErrLinhaGrande = errors.New("linha grande demais")

func LerLinha(r *bufio.Reader, v any) error {
	var linha []byte
	for {
		parte, err := r.ReadSlice('\n')
		if len(linha)+len(parte) > TamanhoMaximoLinha {
			return ErrLinhaGrande
		}
		linha = append(linha, parte...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(linha, v)
	}
}

// ConfigYamux mantém a sessão viva atrás de NAT/firewall e detecta queda rápido.
func ConfigYamux() *yamux.Config {
	c := yamux.DefaultConfig()
	c.KeepAliveInterval = 15 * time.Second
	c.ConnectionWriteTimeout = 20 * time.Second
	c.LogOutput = io.Discard
	return c
}

// Encanar copia nos dois sentidos até um lado fechar.
func Encanar(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	copiar := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			_ = dst.Close()
		}
	}
	go copiar(a, b)
	go copiar(b, a)
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
}

// LerPedidoADB lê o primeiro pedido do protocolo do adb ("000Chost:version").
func LerPedidoADB(r io.Reader) (bruto []byte, pedido string, err error) {
	cab := make([]byte, 4)
	if _, err = io.ReadFull(r, cab); err != nil {
		return nil, "", err
	}
	var n int
	if _, err = fmt.Sscanf(string(cab), "%04x", &n); err != nil || n > 64*1024 {
		return cab, "", nil // não parece adb: repassa como veio
	}
	corpo := make([]byte, n)
	if _, err = io.ReadFull(r, corpo); err != nil {
		return nil, "", err
	}
	return append(cab, corpo...), string(corpo), nil
}

// PedidoADB monta um pedido no formato do adb: 4 dígitos hexa com o tamanho e o texto.
func PedidoADB(pedido string) []byte {
	return []byte(fmt.Sprintf("%04x%s", len(pedido), pedido))
}

// RespostaADB monta "OKAY" ou "FAIL" seguido do tamanho e da mensagem, como o
// adb. A mensagem ganha "ponte: " na frente, para não ser confundida com uma do adb.
func RespostaADB(ok bool, msg string) []byte {
	msg = "ponte: " + msg
	if len(msg) > 0xffff {
		msg = msg[:0xffff]
	}
	status := "FAIL"
	if ok {
		status = "OKAY"
	}
	return []byte(fmt.Sprintf("%s%04x%s", status, len(msg), msg))
}

// LerRespostaADB lê o que RespostaADB escreve (e as respostas OKAY/FAIL do adb).
func LerRespostaADB(r io.Reader) (ok bool, msg string, err error) {
	cab := make([]byte, 4)
	if _, err = io.ReadFull(r, cab); err != nil {
		return false, "", err
	}
	status := string(cab)
	if status != "OKAY" && status != "FAIL" {
		return false, "", fmt.Errorf("resposta inesperada %q", status)
	}
	if _, err = io.ReadFull(r, cab); err != nil {
		if status == "OKAY" && errors.Is(err, io.EOF) {
			return true, "", nil
		}
		return false, "", err
	}
	var n int
	if _, err = fmt.Sscanf(string(cab), "%04x", &n); err != nil {
		return false, "", fmt.Errorf("resposta inesperada %q", cab)
	}
	corpo := make([]byte, n)
	if _, err = io.ReadFull(r, corpo); err != nil {
		return false, "", err
	}
	return status == "OKAY", string(corpo), nil
}

// ehPedidoHost diz se o pedido vai para o próprio servidor adb (host:, host-usb:,
// host-local:, host-serial:…, host-transport-id:…), e não para um aparelho.
func ehPedidoHost(pedido string) bool {
	return strings.HasPrefix(pedido, "host:") || strings.HasPrefix(pedido, "host-")
}

// EhKill reconhece o pedido que desliga o servidor adb, com qualquer prefixo host.
func EhKill(pedido string) bool {
	return ehPedidoHost(pedido) && (strings.HasSuffix(pedido, ":kill") || strings.HasSuffix(pedido, ":kill-server"))
}

// PedidoBloqueado diz por que o PC recusa um pedido, ou "" se aceita. Protege o
// PC de erros do agente, mas não é fronteira de segurança: quem controla o
// servidor ainda tem shell nos aparelhos e "adb reverse".
func PedidoBloqueado(pedido string) string {
	if !ehPedidoHost(pedido) {
		return ""
	}
	switch {
	case EhKill(pedido):
		return "a ponte não deixa desligar o adb do PC (o Android Studio usa o mesmo adb)"
	case strings.Contains(pedido, ":connect:"), strings.Contains(pedido, ":pair:"):
		return "a ponte não deixa o adb do PC se conectar a outros endereços da rede"
	}
	return ""
}

// PrefixoEmulador marca os pedidos que o ponte-adb.exe atende ele mesmo, sem
// passar ao adb: "ponte:emulador:listar", "ponte:emulador:ligar:<avd>" e
// "ponte:emulador:desligar:<serial>".
const PrefixoEmulador = "ponte:emulador:"

// PrefixoSubstituido é o aviso que o servidor manda ao PC antes de desconectá-lo
// porque outro PC entrou com o mesmo código: "ponte:substituido:<computador>".
const PrefixoSubstituido = "ponte:substituido:"

// PedidoReservado diz se um pedido do agente usa um prefixo "ponte:" que só o
// próprio servidor pode mandar ao PC.
func PedidoReservado(pedido string) bool {
	return strings.HasPrefix(pedido, "ponte:") && !strings.HasPrefix(pedido, PrefixoEmulador)
}

// Limpar troca caracteres de controle por "?" e corta em max caracteres, para
// texto vindo da outra ponta não bagunçar o log.
func Limpar(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			b.WriteString("…")
			break
		}
		if unicode.IsControl(r) {
			r = '?'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// ClienteTLS abre TLS sobre uma conexão já feita, conferindo a impressão digital.
func ClienteTLS(c net.Conn, impressao string) *tls.Conn {
	return tls.Client(c, ConfigTLSCliente(impressao))
}

// VersaoDaSaida tira "37.0.0-14910828" da saída de "adb version".
func VersaoDaSaida(saida string) string {
	for _, l := range strings.Split(saida, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "Version ") {
			return strings.TrimPrefix(l, "Version ")
		}
	}
	return ""
}
