package ponte

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestCodigoIdaEVolta(t *testing.T) {
	c := Codigo{Endereco: "192.0.2.1:7070", Token: "abc", Certificado: "f00"}
	lido, err := LerCodigo("  \"" + c.String() + "\"\r\n")
	if err != nil || lido != c {
		t.Fatalf("LerCodigo = %+v, %v; quer %+v", lido, err, c)
	}
	for _, ruim := range []string{"", "PONTE-", "PONTE-!!!", "xyz", "PONTE-e30"} {
		if _, err := LerCodigo(ruim); err == nil {
			t.Errorf("LerCodigo(%q) deveria falhar", ruim)
		}
	}
}

func TestLerLinha(t *testing.T) {
	var o Ola
	r := bufio.NewReader(strings.NewReader(`{"token":"x","computador":"pc"}` + "\n" + "resto"))
	if err := LerLinha(r, &o); err != nil || o.Token != "x" || o.Computador != "pc" {
		t.Fatalf("LerLinha = %+v, %v", o, err)
	}

	grande := `{"token":"` + strings.Repeat("a", TamanhoMaximoLinha) + `"}` + "\n"
	if err := LerLinha(bufio.NewReader(strings.NewReader(grande)), &o); !errors.Is(err, ErrLinhaGrande) {
		t.Fatalf("linha grande: err = %v, quer ErrLinhaGrande", err)
	}
	semFim := strings.Repeat("a", 10*TamanhoMaximoLinha)
	if err := LerLinha(bufio.NewReader(strings.NewReader(semFim)), &o); !errors.Is(err, ErrLinhaGrande) {
		t.Fatalf("linha sem fim: err = %v, quer ErrLinhaGrande", err)
	}

	// Um pouco maior que o buffer do bufio, mas dentro do limite.
	medio := `{"token":"` + strings.Repeat("b", 6000) + `"}` + "\n"
	if err := LerLinha(bufio.NewReader(strings.NewReader(medio)), &o); err != nil || len(o.Token) != 6000 {
		t.Fatalf("linha média: len = %d, err = %v", len(o.Token), err)
	}
}

func TestPedidoADB(t *testing.T) {
	bruto, pedido, err := LerPedidoADB(bytes.NewReader(PedidoADB("host:version")))
	if err != nil || pedido != "host:version" || string(bruto) != "000chost:version" {
		t.Fatalf("LerPedidoADB = %q, %q, %v", bruto, pedido, err)
	}
	bruto, pedido, err = LerPedidoADB(strings.NewReader("GET / HTTP/1.1"))
	if err != nil || pedido != "" || string(bruto) != "GET " {
		t.Fatalf("pedido que não é adb = %q, %q, %v", bruto, pedido, err)
	}
}

func TestRespostaADB(t *testing.T) {
	for _, ok := range []bool{true, false} {
		okLido, msg, err := LerRespostaADB(bytes.NewReader(RespostaADB(ok, "olá")))
		if err != nil || okLido != ok || msg != "ponte: olá" {
			t.Fatalf("RespostaADB(%v) lida como %v, %q, %v", ok, okLido, msg, err)
		}
	}
	if ok, _, err := LerRespostaADB(strings.NewReader("OKAY")); err != nil || !ok {
		t.Fatalf("OKAY sem corpo: %v, %v", ok, err)
	}
	if _, _, err := LerRespostaADB(strings.NewReader("HUH?0000")); err == nil {
		t.Fatal("resposta inválida deveria falhar")
	}
}

func TestPedidoBloqueado(t *testing.T) {
	bloqueados := []string{
		"host:kill", "host:kill-server", "host-usb:kill", "host-local:kill",
		"host-serial:emulator-5554:kill", "host-transport-id:3:kill",
		"host:connect:192.0.2.5:5555", "host:pair:123456:192.0.2.5:4444",
	}
	for _, p := range bloqueados {
		if PedidoBloqueado(p) == "" {
			t.Errorf("%q deveria ser bloqueado", p)
		}
	}
	liberados := []string{
		"host:version", "host:devices-l", "host:track-devices", "host:transport:emulator-5554",
		"host-serial:emulator-5554:forward:tcp:8081;tcp:8081", "shell:echo kill", "reverse:forward:tcp:8081;tcp:8081",
		"ponte:emulador:listar", "",
	}
	for _, p := range liberados {
		if m := PedidoBloqueado(p); m != "" {
			t.Errorf("%q não deveria ser bloqueado (%s)", p, m)
		}
	}
	if !EhKill("host:kill") || EhKill("shell:kill") {
		t.Error("EhKill errado")
	}
}

func TestLimpar(t *testing.T) {
	if got := Limpar("pc\nfalso log\x1b[31m", 100); strings.ContainsAny(got, "\n\x1b") {
		t.Errorf("Limpar deixou controle: %q", got)
	}
	if got := Limpar("ábcdef", 3); got != "ábc…" {
		t.Errorf("Limpar cortou errado: %q", got)
	}
}

func TestPedidoReservado(t *testing.T) {
	for _, p := range []string{PrefixoSubstituido + "pc", "ponte:", "ponte:outra-coisa"} {
		if !PedidoReservado(p) {
			t.Errorf("%q deveria ser reservado", p)
		}
	}
	for _, p := range []string{PrefixoEmulador + "listar", "host:version", "shell:echo ponte:", ""} {
		if PedidoReservado(p) {
			t.Errorf("%q não deveria ser reservado", p)
		}
	}
}
