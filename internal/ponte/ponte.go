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

func LerLinha(r *bufio.Reader, v any) error {
	linha, err := r.ReadBytes('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(linha, v)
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
