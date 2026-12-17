//go:build !windows

package core

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/oboo/moho/internal/routes"
)

// TestCoreEndsWithTestProcess: a core a test starts the usual way ends with
// the test process, even one that is killed outright and runs no cleanup.
// A test process here starts a core, says its pid, and is killed.
func TestCoreEndsWithTestProcess(t *testing.T) {
	if os.Getenv("MOHO_CORE_CHILD") == "1" {
		startAndHang(t)
		return
	}
	if testing.Short() {
		t.Skip("starts the core")
	}
	bin := coreBin(t)
	dir, err := os.MkdirTemp("", "mh") // short: unix socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command(os.Args[0], "-test.run=^TestCoreEndsWithTestProcess$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "MOHO_CORE_CHILD=1", "MOHO_CORE="+bin, "MOHO_CORE_DIR="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Whatever happens below, neither process outlives this test.
	pid := 0
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if pid > 0 && alive(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}()
	got := make(chan int, 1)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if p, ok := strings.CutPrefix(sc.Text(), "core pid "); ok {
				n, _ := strconv.Atoi(p)
				got <- n
			}
		}
		close(got)
	}()
	select {
	case pid = <-got:
	case <-time.After(60 * time.Second):
		t.Fatal("the child started no core")
	}
	if pid <= 1 || !alive(pid) {
		t.Fatalf("the child's core %d is not running", pid)
	}
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if !gone(pid, 10*time.Second) {
		t.Fatalf("core %d still runs after the test process that started it was killed", pid)
	}
}

// startAndHang is the child's part: a core on a port of its own, its pid
// said, then nothing until the process is killed.
func startAndHang(t *testing.T) {
	bin := coreBin(t)
	dir := filepath.Join(os.Getenv("MOHO_CORE_DIR"), "core")
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	geo(t, dir)
	cfg, err := BuildConfig(Input{Routes: routes.Template(), Mode: "rule", MixedPort: mustFree(t), LogLevel: "info",
		TestURL: "http://t", ProbePort: mustFree(t), Controller: m.ControllerFields()})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("start: %v", err)
	}
	os.Stdout.WriteString("core pid " + strconv.Itoa(m.Status().PID) + "\n")
	select {}
}

func TestReservedPortIn(t *testing.T) {
	for _, tc := range []struct {
		cfg  string
		want int
	}{
		{"mixed-port: 7899\n", 7899},
		{"mixed-port: 17899\n", 17899},
		{"mixed-port: 40001\nport: 7899\n", 7899},
		{"mixed-port: 40001\nlisteners:\n  - {name: a, type: mixed, port: 7899}\n", 7899},
		{"mixed-port: 40001\nlisteners:\n  - {name: a, type: mixed, port: \"17899\"}\n", 17899},
		{"mixed-port: 40001\nlisteners:\n  - {name: a, type: mixed, port: 40002}\n", 0},
		{"not: [yaml\n", 0},
	} {
		if got := reservedPortIn([]byte(tc.cfg)); got != tc.want {
			t.Errorf("%q: %d, want %d", tc.cfg, got, tc.want)
		}
	}
}

// A test that would run a core on the installed app's port stops there.
func TestGuardPortsPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "7899") {
			t.Errorf("recovered %v", r)
		}
	}()
	guardPorts([]byte("mixed-port: 7899\n"))
}
