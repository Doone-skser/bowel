package main

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/sysproxy"
)

func newWatchTestApp(t *testing.T) *App {
	t.Helper()
	dir, err := os.MkdirTemp("", "mh-watch")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })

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
	a.headless = true
	return a
}

// TestDevLoopWatchImmediateAndSettled verifies that devLoop reacts to devWatch
// notifications (instead of waiting for devEvery), still routes
// them through TunnelSettler (#621), respects away/tools ticks, and cancels
// the watcher cleanly on shutdown.
func TestDevLoopWatchImmediateAndSettled(t *testing.T) {
	savedProxy := osProxy
	osProxy.enable = func(string, int, []string) error { return nil }
	osProxy.disable = func() error { return nil }
	osProxy.snapshot = func() (sysproxy.Saved, error) { return sysproxy.Saved{}, nil }
	osProxy.restore = func(context.Context, sysproxy.Saved) error { return nil }
	defer func() { osProxy = savedProxy }()

	savedDetect, savedNow, savedWatch, savedWait, savedIPv6 := devDetect, devNow, devWatch, devWait, ipv6Watch
	defer func() {
		devDetect, devNow, devWatch, devWait, ipv6Watch = savedDetect, savedNow, savedWatch, savedWait, savedIPv6
	}()
	devWait = 0

	var mu sync.Mutex
	curEnv := devnet.Env{PrimaryIface: "en0"}
	curNow := time.Now()
	synced := make(chan struct{}, 32)
	devDetect = func(context.Context, bool) devnet.Env {
		mu.Lock()
		e := curEnv
		mu.Unlock()
		select {
		case synced <- struct{}{}:
		default:
		}
		return e
	}
	devNow = func() time.Time {
		mu.Lock()
		n := curNow
		mu.Unlock()
		return n
	}
	ipv6Watch = &fakeIPv6{state: ipv6Down}

	events := make(chan struct{}, 1)
	watchCtxDone := make(chan struct{})
	devWatch = func(ctx context.Context) <-chan struct{} {
		go func() {
			<-ctx.Done()
			close(watchCtxDone)
		}()
		return events
	}

	a := newWatchTestApp(t)

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		a.devLoop()
	}()
	defer func() {
		a.shutdown()
		<-loopDone
	}()

	trigger := func(d time.Duration, update func(*devnet.Env)) {
		t.Helper()
		a.dev.mu.Lock()
		prevAt := a.dev.at
		a.dev.mu.Unlock()
		mu.Lock()
		curNow = curNow.Add(d)
		update(&curEnv)
		mu.Unlock()
		events <- struct{}{}
		select {
		case <-synced:
		case <-time.After(2 * time.Second):
			t.Fatal("devLoop did not react to devWatch event")
		}
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			a.dev.mu.Lock()
			at := a.dev.at
			a.dev.mu.Unlock()
			if at.After(prevAt) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	// 1. Tailscale connects: picked up without waiting 20s.
	trigger(time.Second, func(e *devnet.Env) {
		e.Tailscale = devnet.Tailscale{
			Installed: true, State: "Running", Iface: "utun9",
			Suffix: "tail.corp.example.com", MagicDNS: true,
			SplitDNS: []devnet.SplitDNS{{Domain: "corp.example.com", Servers: []string{"10.1.1.1"}}},
		}
	})
	got := a.devEnv()
	if got.Tailscale.Iface != "utun9" || len(got.Tailscale.SplitDNS) != 1 {
		t.Fatalf("expected Tailscale detection, got %+v", got.Tailscale)
	}
	// Watch events must not increment periodic tools ticks.
	if a.tools.ticks != 0 {
		t.Fatalf("tools.ticks=%d, want 0", a.tools.ticks)
	}

	// 2. Flapping tunnel delivered via devWatch still goes through TunnelSettler (#621).
	for i := range 6 {
		prefix := netip.MustParsePrefix(fmt.Sprintf("fd5c:%x:7c9b::/64", i+1))
		trigger(30*time.Second, func(e *devnet.Env) {
			e.VPNs = []devnet.Tunnel{{Iface: "utun5", Kind: "vpn", Prefixes: []netip.Prefix{prefix}}}
		})
		trigger(30*time.Second, func(e *devnet.Env) {
			e.VPNs = nil
		})
	}
	// One more flap with a new prefix: utun5 must be held out of devEnv().VPNs.
	trigger(30*time.Second, func(e *devnet.Env) {
		e.VPNs = []devnet.Tunnel{{Iface: "utun5", Kind: "vpn", Prefixes: []netip.Prefix{netip.MustParsePrefix("fd5c:ff:7c9b::/64")}}}
	})
	for _, v := range a.devEnv().VPNs {
		if v.Iface == "utun5" {
			t.Fatalf("flapping tunnel utun5 should be held by TunnelSettler, got %+v", a.devEnv().VPNs)
		}
	}

	// 3. Background/away suppresses devSync on watch events.
	a.away.Store(true)
	events <- struct{}{}
	select {
	case <-synced:
		t.Fatal("devSync ran while away was true")
	case <-time.After(100 * time.Millisecond):
	}
	a.away.Store(false)

	// 4. shutdown cancels devWatch's context and ends devLoop promptly.
	a.shutdown()
	select {
	case <-watchCtxDone:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel devWatch context")
	}
	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("devLoop did not exit after shutdown")
	}
}

// TestDevLoopWaitsForLateSplitDNS verifies that when a VPN brings up routes
// (firing AF_ROUTE, in more than one burst) and registers split DNS a moment
// later (without another AF_ROUTE event), devLoop reads the networks once,
// after they settle, and sees both: one connect is one read and one reload.
func TestDevLoopWaitsForLateSplitDNS(t *testing.T) {
	savedProxy := osProxy
	osProxy.enable = func(string, int, []string) error { return nil }
	osProxy.disable = func() error { return nil }
	osProxy.snapshot = func() (sysproxy.Saved, error) { return sysproxy.Saved{}, nil }
	osProxy.restore = func(context.Context, sysproxy.Saved) error { return nil }
	defer func() { osProxy = savedProxy }()

	savedDetect, savedNow, savedWatch, savedWait, savedIPv6 := devDetect, devNow, devWatch, devWait, ipv6Watch
	defer func() {
		devDetect, devNow, devWatch, devWait, ipv6Watch = savedDetect, savedNow, savedWatch, savedWait, savedIPv6
	}()
	devWait = 400 * time.Millisecond

	var mu sync.Mutex
	curEnv := devnet.Env{PrimaryIface: "en0"}
	curNow := time.Now()
	synced := make(chan devnet.Env, 32)
	devDetect = func(context.Context, bool) devnet.Env {
		mu.Lock()
		e := curEnv
		mu.Unlock()
		synced <- e
		return e
	}
	devNow = func() time.Time {
		mu.Lock()
		n := curNow
		mu.Unlock()
		return n
	}
	ipv6Watch = &fakeIPv6{state: ipv6Down}

	events := make(chan struct{}, 1)
	devWatch = func(context.Context) <-chan struct{} { return events }

	a := newWatchTestApp(t)

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		a.devLoop()
	}()
	defer func() {
		a.shutdown()
		<-loopDone
	}()

	set := func(d time.Duration, e devnet.Env) {
		mu.Lock()
		curNow = curNow.Add(d)
		curEnv = e
		mu.Unlock()
	}
	none := func(what string, d time.Duration) {
		t.Helper()
		select {
		case e := <-synced:
			t.Fatalf("%s: read the networks too soon: %+v", what, e)
		case <-time.After(d):
		}
	}
	read := func(what string) devnet.Env {
		t.Helper()
		select {
		case e := <-synced:
			return e
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: the networks were not read", what)
		}
		return devnet.Env{}
	}
	stored := func(what string, vpns, resolvers int) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			got := a.devEnv()
			if len(got.VPNs) == vpns && len(got.Resolvers) == resolvers {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: got %+v", what, got)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	vpn := devnet.Tunnel{Iface: "utun6", Kind: "vpn", Prefixes: []netip.Prefix{netip.MustParsePrefix("10.8.0.0/16")}}
	resolver := devnet.Resolver{Domain: "corp.example", Servers: []string{"10.8.0.53"}, Iface: "utun6"}

	for round := range 2 {
		// Connect: the routes land in two bursts, the split DNS after them.
		set(time.Minute, devnet.Env{PrimaryIface: "en0", VPNs: []devnet.Tunnel{vpn}})
		events <- struct{}{}
		none(fmt.Sprintf("round %d first routes", round), 150*time.Millisecond)
		events <- struct{}{}
		none(fmt.Sprintf("round %d more routes", round), 150*time.Millisecond)
		set(time.Second, devnet.Env{PrimaryIface: "en0", VPNs: []devnet.Tunnel{vpn}, Resolvers: []devnet.Resolver{resolver}})
		if e := read(fmt.Sprintf("round %d connect", round)); len(e.VPNs) != 1 || len(e.Resolvers) != 1 {
			t.Fatalf("round %d: read before the split DNS landed: %+v", round, e)
		}
		stored(fmt.Sprintf("round %d connect", round), 1, 1)

		// Disconnect: one read once the routes are gone.
		set(time.Minute, devnet.Env{PrimaryIface: "en0"})
		events <- struct{}{}
		if e := read(fmt.Sprintf("round %d disconnect", round)); len(e.VPNs) != 0 || len(e.Resolvers) != 0 {
			t.Fatalf("round %d disconnect: %+v", round, e)
		}
		stored(fmt.Sprintf("round %d disconnect", round), 0, 0)
	}

	// Nothing is read again until the next event or tick.
	none("after the last read", 2*devWait)
	if a.tools.ticks != 0 {
		t.Fatalf("tools.ticks=%d, want 0", a.tools.ticks)
	}
}
