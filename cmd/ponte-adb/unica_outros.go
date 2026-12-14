//go:build !windows

package main

// unicaAberta só é conferida no Windows, onde a ponte roda de verdade.
func unicaAberta() bool { return true }
