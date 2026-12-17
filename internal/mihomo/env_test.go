package mihomo

import (
	"slices"
	"testing"
)

// What the user set for Go wins over bowel's own.
func TestEnvKeepsTheUsers(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "")
	t.Setenv("GOGC", "")
	if env := Env(); !slices.Contains(env, "GOMEMLIMIT="+memLimit) || !slices.Contains(env, "GOGC="+gcGrowth) {
		t.Errorf("a core starts without bowel's limits: %v", env)
	}
	t.Setenv("GOMEMLIMIT", "1GiB")
	t.Setenv("GOGC", "200")
	if env := Env(); slices.Contains(env, "GOMEMLIMIT="+memLimit) || slices.Contains(env, "GOGC="+gcGrowth) {
		t.Errorf("bowel's limits replace the user's: %v", env)
	}
	if l := LimitsIn(Env()); l != (Limits{"1GiB", "200"}) {
		t.Errorf("limits of that environment: %+v", l)
	}
}
