//go:build !ios

package procinfo

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// environ asks the kernel for the process's arguments, which its
// environment follows. It refuses for a process of another user, as a
// setuid root one is.
func environ(pid int) []string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil
	}
	return parseProcargs(b)
}

// parseProcargs reads the environment out of kern.procargs2: the number of
// arguments, the executable's path with NULs after it, the arguments, and
// the environment up to an empty string. What the kernel itself tells the
// process (executable_path=…) may follow without one, and reads as more of
// the environment.
func parseProcargs(b []byte) []string {
	if len(b) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(b))
	_, b, _ = bytes.Cut(b[4:], []byte{0})
	b = bytes.TrimLeft(b, "\x00")
	var env []string
	for i := 0; len(b) > 0; i++ {
		var s []byte
		s, b, _ = bytes.Cut(b, []byte{0})
		if i < argc {
			continue
		}
		if len(s) == 0 {
			break
		}
		env = append(env, string(s))
	}
	return env
}
