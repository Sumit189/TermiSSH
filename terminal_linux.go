//go:build linux

package main

import "syscall"

func ioctlReadTermios() uintptr {
	return syscall.TCGETS
}

func ioctlWriteTermios() uintptr {
	return syscall.TCSETS
}
