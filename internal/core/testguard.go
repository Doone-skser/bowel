package core

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"
)

// inTest: this process is a test binary. A core a test starts must end
// with it, and must keep off the ports the installed app and the dev build
// listen on. On macOS the core is not the app's child (startCore in
// proc_darwin.go), so nothing ends it when the test process goes unless
// something watches for that; elsewhere a child outlives its parent too.
var inTest = testing.Testing()

// testOwnerEnv names the pid of the test process a test's core is to end
// with, when that is not the process that starts it: a test that has
// another process start a core and exit, for this one to take over (a
// handover), sets it for that process.
const testOwnerEnv = "BOWEL_TEST_CORE_OWNER"

// testOwner is the pid of the test process this process's cores end with.
func testOwner() int {
	if p, err := strconv.Atoi(os.Getenv(testOwnerEnv)); err == nil && p > 1 {
		return p
	}
	return os.Getpid()
}

// Reserved ports: the release app's mixed port (settings.Defaults) and the
// dev build's (debug.go's devMixedPort). The core package does not import
// either, so they are spelled out here.
var reservedPorts = []int{7899, 17899}

// guardPorts stops a test that is about to run a core on a reserved port:
// it would take the installed app's or the dev build's port, or fail to
// because one of them has it. It panics rather than returning an error,
// which an app under test may log and go on from. Outside tests it does
// nothing.
func guardPorts(cfg []byte) {
	if !inTest {
		return
	}
	if p := reservedPortIn(cfg); p != 0 {
		panic(fmt.Sprintf("core: a test started a core on port %d, which the installed app or the dev build uses; set the config's ports from core.FreePort()", p))
	}
}

// guardPortsIn is guardPorts for the config file at path.
func guardPortsIn(path string) {
	if !inTest {
		return
	}
	if b, err := os.ReadFile(path); err == nil {
		guardPorts(b)
	}
}

// reservedPortIn is the first reserved port that cfg listens on, else 0.
func reservedPortIn(cfg []byte) int {
	var c struct {
		Port      int `yaml:"port"`
		Socks     int `yaml:"socks-port"`
		Redir     int `yaml:"redir-port"`
		TProxy    int `yaml:"tproxy-port"`
		Mixed     int `yaml:"mixed-port"`
		Listeners []struct {
			Port any `yaml:"port"`
		} `yaml:"listeners"`
	}
	if yaml.Unmarshal(cfg, &c) != nil {
		return 0
	}
	ports := []int{c.Port, c.Socks, c.Redir, c.TProxy, c.Mixed}
	for _, l := range c.Listeners {
		switch p := l.Port.(type) {
		case int:
			ports = append(ports, p)
		case string: // mihomo takes "7899" too
			var n int
			if _, err := fmt.Sscan(p, &n); err == nil {
				ports = append(ports, n)
			}
		}
	}
	for _, p := range ports {
		for _, r := range reservedPorts {
			if p == r {
				return p
			}
		}
	}
	return 0
}
