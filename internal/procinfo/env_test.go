package procinfo

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"testing"
	"time"
)

// TestEnviron: a process's environment is read, and neither its arguments
// nor a process that is gone count as one.
func TestEnviron(t *testing.T) {
	if os.Getenv("BOWEL_TEST_ENVIRON") != "" { // the process below
		time.Sleep(time.Minute)
		return
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no environment of another process here")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestEnviron$", "--", "", "GOGC=argument")
	cmd.Env = []string{"BOWEL_TEST_ENVIRON=1", "GOMEMLIMIT=64MiB"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	env := Environ(cmd.Process.Pid)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !slices.Contains(env, "GOMEMLIMIT=64MiB") || slices.Contains(env, "GOGC=argument") {
		t.Errorf("environment: %q", env)
	}
	if env := Environ(cmd.Process.Pid); env != nil {
		t.Errorf("of a process that is gone: %q", env)
	}
}
