package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// travaUnica fica aberta até o programa fechar; o Windows a solta sozinho.
var travaUnica syscall.Handle

// nomeTrava só muda no teste de ponta a ponta (-ldflags -X), para rodar ao lado
// de uma ponte de verdade.
var nomeTrava = `Local\ponte-adb`

// unicaAberta diz se esta é a única ponte aberta nesta sessão do Windows. Duas
// pontes com o mesmo código se derrubam do servidor a cada poucos segundos.
func unicaAberta() bool {
	nome, _ := syscall.UTF16PtrFromString(nomeTrava)
	h, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(nome)))
	if h == 0 {
		return true // sem a trava, segue como antes
	}
	travaUnica = syscall.Handle(h)
	return !errors.Is(err, syscall.ERROR_ALREADY_EXISTS)
}
