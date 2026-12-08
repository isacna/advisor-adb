package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"ponte-adb/internal/ponte"
)

// Só estas ações existem. O nome do AVD tem que estar na lista do próprio
// emulador e vai como argumento, nunca por um shell: quem fala com a porta do
// servidor não consegue rodar outra coisa neste computador.
var (
	nomeAVD      = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	serialEmu    = regexp.MustCompile(`^emulator-\d{1,5}$`)
	semPermissao = "quem usa o PC não liberou o agente para ligar emuladores. Peça para rodar: ponte-adb.exe --permitir-emulador"
)

// emulador atende "listar", "ligar:<avd>" e "desligar:<serial>".
func emulador(adb, acao string, permitido bool) (bool, string) {
	if !permitido {
		fmt.Printf("%s  o agente pediu para mexer no emulador (%s), mas isso não está liberado.\n", hora(), ponte.Limpar(acao, 80))
		return false, semPermissao
	}
	emu, err := acharEmulador(adb)
	if err != nil {
		return false, err.Error()
	}
	verbo, arg, _ := strings.Cut(acao, ":")
	switch verbo {
	case "listar":
		return listarEmuladores(adb, emu)
	case "ligar":
		nome, modo, _ := strings.Cut(arg, ":")
		if modo != "" && modo != "frio" {
			return false, "modo desconhecido; use ligar <avd> ou ligar <avd> frio"
		}
		return ligarEmulador(adb, emu, nome, modo == "frio")
	case "desligar":
		return desligarEmulador(adb, arg)
	}
	return false, "ação desconhecida; use listar, ligar <avd> ou desligar <serial>"
}

func listarEmuladores(adb, emu string) (bool, string) {
	avds := listarAVDs(emu)
	var b strings.Builder
	if len(avds) == 0 {
		b.WriteString("Nenhum aparelho virtual criado. Peça para criar um no Android Studio (Device Manager > Create Virtual Device).\n")
	} else {
		fmt.Fprintf(&b, "Aparelhos virtuais: %s\n", strings.Join(avds, ", "))
	}
	ligados := emuladoresLigados(adb)
	if len(ligados) == 0 {
		b.WriteString("Ligados: nenhum\n")
	} else {
		var l []string
		for _, s := range ligados {
			l = append(l, fmt.Sprintf("%s (%s)", s, nomeDoEmulador(adb, s)))
		}
		fmt.Fprintf(&b, "Ligados: %s\n", strings.Join(l, ", "))
	}
	return true, b.String()
}

// ligarEmulador abre o AVD. "frio" ignora o snapshot do Quick Boot: é o que
// resolve um emulador que abre com a tela preta e fica "offline" no adb.
func ligarEmulador(adb, emu, nome string, frio bool) (bool, string) {
	if !nomeAVD.MatchString(nome) || !slices.Contains(listarAVDs(emu), nome) {
		return false, fmt.Sprintf("não existe aparelho virtual chamado %q; veja os nomes com: emulador listar", nome)
	}
	for _, s := range emuladoresLigados(adb) {
		if nomeDoEmulador(adb, s) == nome {
			return true, fmt.Sprintf("%s já está ligado como %s", nome, s)
		}
	}
	args := []string{"-avd", nome}
	if frio {
		args = append(args, "-no-snapshot-load")
	}
	cmd := exec.Command(emu, args...)
	desanexar(cmd)
	if err := cmd.Start(); err != nil {
		return false, "não foi possível abrir o emulador: " + err.Error()
	}
	_ = cmd.Process.Release()
	fmt.Printf("%s  o agente ligou o emulador %s.\n", hora(), nome)
	if frio {
		return true, fmt.Sprintf("ligando %s do zero (sem Quick Boot). Pode levar 2 minutos até aparecer como device no adb.", nome)
	}
	return true, fmt.Sprintf("ligando %s. Espere o aparelho aparecer na lista do adb (pode levar 1 minuto). Se ficar offline por mais de 2 minutos, desligue e ligue com: emulador ligar %s frio", nome, nome)
}

func desligarEmulador(adb, serial string) (bool, string) {
	if !serialEmu.MatchString(serial) || !slices.Contains(emuladoresLigados(adb), serial) {
		return false, fmt.Sprintf("não há emulador ligado com o serial %q", serial)
	}
	if out, err := exec.Command(adb, "-s", serial, "emu", "kill").CombinedOutput(); err != nil {
		return false, "não foi possível desligar: " + strings.TrimSpace(string(out))
	}
	fmt.Printf("%s  o agente desligou o emulador %s.\n", hora(), serial)
	return true, serial + " desligando"
}

func acharEmulador(adb string) (string, error) {
	nome := "emulator"
	if runtime.GOOS == "windows" {
		nome = "emulator.exe"
	}
	// adb fica em <sdk>/platform-tools; o emulador em <sdk>/emulator.
	pastas := append([]string{filepath.Dir(filepath.Dir(adb))}, pastasSDK()...)
	for _, d := range pastas {
		c := filepath.Join(d, "emulator", nome)
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", errors.New("o Android Emulator não está instalado neste PC (Android Studio > Settings > Android SDK > SDK Tools > Android Emulator)")
}

func listarAVDs(emu string) []string {
	out, _ := exec.Command(emu, "-list-avds").Output()
	var r []string
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if nomeAVD.MatchString(l) {
			r = append(r, l)
		}
	}
	return r
}

func emuladoresLigados(adb string) []string {
	var r []string
	for _, a := range aparelhos(adb) {
		s, _, _ := strings.Cut(a, " ")
		if serialEmu.MatchString(s) {
			r = append(r, s)
		}
	}
	return r
}

// nomeDoEmulador pergunta ao console do emulador o nome do AVD.
func nomeDoEmulador(adb, serial string) string {
	out, _ := exec.Command(adb, "-s", serial, "emu", "avd", "name").Output()
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && l != "OK" {
			return l
		}
	}
	return "?"
}
