//go:build darwin
package msg

import (
	"syscall"
	"unsafe"
)

const TIOCGETA = 0x40487413

func IsTerminal(fd uintptr) bool {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		fd,
		TIOCGETA,
		uintptr(unsafe.Pointer(&termios)),
		0, 0, 0,
	)
	IsTerm = errno == 0
	return IsTerm
}
