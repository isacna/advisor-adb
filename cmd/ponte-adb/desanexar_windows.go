package main

import (
	"os/exec"
	"syscall"
)

// desanexar faz o emulador continuar aberto quando a janela da ponte fecha.
func desanexar(cmd *exec.Cmd) {
	const detachedProcess, createNewProcessGroup = 0x00000008, 0x00000200
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup}
}
