package core

import "syscall"

// endWithParent has the kernel end the child when its parent goes, for a
// test's core: a child in its own process group outlives a test process
// that is killed.
func endWithParent(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGTERM }
