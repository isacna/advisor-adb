//go:build unix

package main

import (
	"os"
	"syscall"
)

// igualarDono passa o arquivo para o dono da pasta quando quem roda é o root
// (por exemplo "sudo ponte-adb-servidor novo-codigo"), para o serviço, que roda
// com usuário próprio, continuar lendo.
func igualarDono(arquivo, dir string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	return os.Chown(arquivo, int(s.Uid), int(s.Gid))
}
