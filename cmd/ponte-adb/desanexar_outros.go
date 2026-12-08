//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// desanexar faz o emulador continuar aberto quando o terminal da ponte fecha.
func desanexar(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
