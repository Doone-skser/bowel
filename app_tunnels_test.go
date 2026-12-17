package main

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/sysproxy"
)

// #621: a tunnel that another app makes and removes every half minute, with
// a new network each time, is not a reload of the running core each time. A
// VPN that comes up still is, at once.
func TestChangingTunnelDoesNotReload(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the core")
	}
	savedProxy := osProxy
	osProxy.enable = func(string, int, []string) error { return nil }
	osProxy.disable = func() error { return nil }
	osProxy.snapshot = func() (sysproxy.Saved, error) { return sysproxy.Saved{}, nil }
	osProxy.restore = func(context.Context, sysproxy.Saved) error { return nil }
	defer func() { osProxy = savedProxy }()
	savedDetect, savedNow, savedWatch := devDetect, devNow, ipv6Watch
	env, now := devnet.Env{PrimaryIface: "en0"}, time.Now()
	devDetect = func(context.Context, bool) devnet.Env { return env }
	devNow = func() time.Time { return now }
	ipv6Watch = &fakeIPv6{state: ipv6Down}
	defer func() { devDetect, devNow, ipv6Watch = savedDetect, savedNow, savedWatch }()

	dir, err := os.MkdirTemp("", "mh")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	mygo.App.SetPath(mygo.PathUserData, dir)
	defer mygo.App.SetPath(mygo.PathUserData, "")
	if !exists(bundledCore()) {
		t.Skip("no core; run scripts/fetch-core.sh")
	}
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	port, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.settings.Update(func(s *settings.Settings) { s.MixedPort = port }); err != nil {
		t.Fatal(err)
	}
	a.copyGeo()
	a.detectDev(time.Second)
	if err := a.applyConfig(); err != nil {
		t.Fatal(err)
	}
	defer a.shutdown()

	written := func() int64 {
		t.Helper()
		fi, err := os.Stat(a.core.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		return fi.ModTime().UnixNano()
	}
	config := func() string {
		t.Helper()
		b, err := os.ReadFile(a.core.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	writes, last := 0, written()
	// sync is a turn of devLoop, after d, with these tunnels there.
	sync := func(d time.Duration, tunnels ...devnet.Tunnel) {
		t.Helper()
		now = now.Add(d)
		env.VPNs = tunnels
		a.devSync()
		if at := written(); at != last {
			writes, last = writes+1, at
		}
	}
	tunnel := func(iface, network string) devnet.Tunnel {
		return devnet.Tunnel{Iface: iface, Kind: "vpn", Prefixes: []netip.Prefix{netip.MustParsePrefix(network)}}
	}

	// The report's 1 hour 44 minutes.
	for i := range 104 {
		sync(30*time.Second, tunnel("utun5", fmt.Sprintf("fd5c:%x:7c9b::/64", i+1)))
		sync(30 * time.Second)
	}
	if writes > 4 {
		t.Errorf("the config was written %d times for one changing tunnel", writes)
	}
	if strings.Contains(config(), "VPN-utun5") {
		t.Error("the changing tunnel is in the config")
	}

	// Meanwhile a VPN comes up, and is used at once.
	vpn := tunnel("utun7", "10.8.0.0/16")
	writes = 0
	sync(20*time.Second, tunnel("utun5", "fddb:1::/64"), vpn)
	if writes != 1 || !strings.Contains(config(), "IP-CIDR,10.8.0.0/16,VPN-utun7") {
		t.Errorf("a VPN came up and the config, written %d times, doesn't have it", writes)
	}

	// Once the tunnel stays, it is used as any other.
	writes = 0
	for range 15 {
		sync(20*time.Second, tunnel("utun5", "fddb:1::/64"), vpn)
	}
	if writes != 1 || !strings.Contains(config(), "IP-CIDR6,fddb:1::/64,VPN-utun5") {
		t.Errorf("the tunnel stayed and the config, written %d times, doesn't have it", writes)
	}
}
