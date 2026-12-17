//go:build !linux && !windows

package core

import "syscall"

// endWithParent: only Linux ends a child with its parent. macOS's core is
// watched by the shell that starts it instead (endWith in proc_darwin.go).
func endWithParent(*syscall.SysProcAttr) {}
