package main

import (
	"os"
	"syscall"
	"unsafe"
)

type termios = syscall.Termios

func makeRaw(fd uintptr) (*termios, error) {
	var oldState termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlReadTermios(), uintptr(unsafe.Pointer(&oldState))); errno != 0 {
		return nil, errno
	}
	newState := oldState
	newState.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	newState.Oflag &^= syscall.OPOST
	newState.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	newState.Cflag &^= syscall.CSIZE | syscall.PARENB
	newState.Cflag |= syscall.CS8
	newState.Cc[syscall.VMIN] = 1
	newState.Cc[syscall.VTIME] = 0
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlWriteTermios(), uintptr(unsafe.Pointer(&newState))); errno != 0 {
		return nil, errno
	}
	return &oldState, nil
}

func restore(fd uintptr, state *termios) {
	if state == nil {
		return
	}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlWriteTermios(), uintptr(unsafe.Pointer(state)))
}

func terminalSize() (int, int) {
	type winsize struct {
		row    uint16
		col    uint16
		xpixel uint16
		ypixel uint16
	}
	ws := &winsize{}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(ws))); errno != 0 {
		return 80, 24
	}
	if ws.col == 0 || ws.row == 0 {
		return 80, 24
	}
	return int(ws.col), int(ws.row)
}
