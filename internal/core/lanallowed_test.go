package core

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/oboo/moho/internal/routes"
)

// TestNarrowedLanKeepsThisComputerRealCore: with allowLan on and only the
// LAN's networks allowed, this computer still gets in by each of its ways:
// the mixed port (the system proxy's), over IPv4 and IPv6, the probe
// listener and an extra port, password or not.
//
// The ports are bound to loopback, so that nothing asks the firewall; who
// is let in is decided after that, by the address a connection comes from.
func TestNarrowedLanKeepsThisComputerRealCore(t *testing.T) {
	bin := coreBin(t)
	dir := t.TempDir()
	geo(t, dir)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte(yamlNodes), 0o600)
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer web.Close()

	mixed, probe, extra, six := mustFree(t), mustFree(t), mustFree(t), mustFree(t)
	ways := map[string]string{
		"the mixed port":     net.JoinHostPort("127.0.0.1", strconv.Itoa(mixed)),
		"the probe listener": net.JoinHostPort("127.0.0.1", strconv.Itoa(probe)),
		"an extra port":      net.JoinHostPort("127.0.0.1", strconv.Itoa(extra)),
	}
	hasSix := false
	if l, err := net.Listen("tcp", "[::1]:0"); err == nil {
		l.Close()
		hasSix = true
		ways["IPv6"] = net.JoinHostPort("::1", strconv.Itoa(six))
	}
	in := Input{
		Providers: []ProviderRef{{ID: "aaa", Path: filepath.Join(dir, "a.txt")}},
		Routes:    routes.Template(), Mode: "direct", MixedPort: mixed, LogLevel: "info", AllowLan: true,
		TestURL: "http://x/", ProbePort: probe, Controller: m.ControllerFields(),
		// A network of the documentation's: no address of this machine.
		Options: Options{FindProcess: "off", Authentication: []string{"u:p"}, LanAllowedIPs: []string{"192.0.2.0/24"},
			ExtraPorts: []ExtraPort{{Port: extra, Route: "ai"}}},
		Finish: func(cfg map[string]any) error {
			cfg["bind-address"] = "127.0.0.1"
			if hasSix {
				cfg["listeners"] = append(cfg["listeners"].([]any), map[string]any{"name": "six", "type": "mixed", "listen": "::1", "port": six})
			}
			return nil
		},
	}
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("apply: %v\n%s", err, m.logs.last(10))
	}
	defer m.Stop()

	for what, addr := range ways {
		client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
			Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr}), DisableKeepAlives: true}}
		var last string
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			res, err := client.Get(web.URL)
			if err == nil {
				res.Body.Close()
				if last = res.Status; res.StatusCode == http.StatusOK {
					break
				}
			} else {
				last = err.Error()
			}
			if time.Now().After(deadline) {
				t.Errorf("%s refuses this computer: %s", what, last)
				break
			}
		}
	}
}

// TestLanAllowed: loopback is added where the networks leave it out, and
// the list given is not touched.
func TestLanAllowed(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"192.168.0.0/16"}, []string{"192.168.0.0/16", "127.0.0.0/8", "::1/128"}},
		{[]string{"0.0.0.0/0", "::/0"}, []string{"0.0.0.0/0", "::/0"}},
		{[]string{"0.0.0.0/0"}, []string{"0.0.0.0/0", "::1/128"}},
		{[]string{"127.0.0.1/8", "::1/128"}, []string{"127.0.0.1/8", "::1/128"}},
		// Part of loopback is not all of it: 127.0.0.2 is this computer too.
		{[]string{"127.0.0.1/32", "::1/128"}, []string{"127.0.0.1/32", "::1/128", "127.0.0.0/8"}},
	} {
		given := slices.Grow(slices.Clone(c.in), 4)
		if got := lanAllowed(given); !slices.Equal(got, c.want) {
			t.Errorf("lanAllowed(%v) = %v, want %v", c.in, got, c.want)
		}
		if spare := given[:len(given)+1]; spare[len(given)] != "" {
			t.Errorf("lanAllowed(%v) wrote into the list it was given: %v", c.in, spare)
		}
	}
}
