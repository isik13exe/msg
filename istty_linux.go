//go:build linux
package msg

import (
	"syscall"
	"unsafe"
)

func IsTerminal(fd uintptr) bool {
	var ws struct {
		Row, Col, Xpixel, Ypixel uint16
	}
	_, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		fd,
		syscall.TIOCGWINSZ,
		uintptr(unsafe.Pointer(&ws)),
		0, 0, 0,
	)
	IsTerm = errno == 0
	return IsTerm
}
