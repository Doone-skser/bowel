package mihomo

import (
	"os"
	"strings"
)

// What a core's garbage collector starts with. It collects once garbage is
// half of what lives, not as much again, which is where most of the memory
// saved comes from. The limit is for a core that grows far past what any
// config needs. It counts all the Go runtime holds, and is no cap: a core
// that lives near it collects without pause and has little time left for
// traffic (issue 580, at 64 MiB). 10000 nodes with large rule sets live in
// some 80 MB.
const (
	memLimit = "256MiB"
	gcGrowth = "50"
)

// Env is the environment to start a core with: this process's, with the
// above where it sets none of its own.
func Env() []string {
	env := os.Environ()
	if os.Getenv("GOMEMLIMIT") == "" {
		env = append(env, "GOMEMLIMIT="+memLimit)
	}
	if os.Getenv("GOGC") == "" {
		env = append(env, "GOGC="+gcGrowth)
	}
	return env
}

// Limits are the GOMEMLIMIT and GOGC a core was started with. They hold
// until it ends: a running process's environment can't be changed.
type Limits struct {
	Mem string `json:"mem,omitempty"` // "" when the limits are not known
	GC  string `json:"gc,omitempty"`
}

// Known is whether they say anything: every core Env started has a
// GOMEMLIMIT.
func (l Limits) Known() bool { return l.Mem != "" }

// LimitsIn are the limits that env, a core's environment, starts it with.
// The last of a name counts, as when a process is started with it.
func LimitsIn(env []string) (l Limits) {
	for _, kv := range env {
		switch k, v, _ := strings.Cut(kv, "="); k {
		case "GOMEMLIMIT":
			l.Mem = v
		case "GOGC":
			l.GC = v
		}
	}
	return l
}
