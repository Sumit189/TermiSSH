//go:build darwin || freebsd || netbsd || openbsd

package main

import "syscall"

func ioctlReadTermios() uintptr {
	return syscall.TIOCGETA
}

func ioctlWriteTermios() uintptr {
	return syscall.TIOCSETA
}
