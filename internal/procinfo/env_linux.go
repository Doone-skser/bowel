package procinfo

import (
	"os"
	"strconv"
	"strings"
)

// environ reads /proc, which refuses for a process with more rights than
// this one, as a setuid root one has.
func environ(pid int) []string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil || len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
}
