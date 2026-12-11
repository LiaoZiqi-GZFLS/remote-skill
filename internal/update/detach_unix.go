//go:build !windows

package update

import "syscall"

func updateDetachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
