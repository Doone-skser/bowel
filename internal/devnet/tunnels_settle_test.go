package devnet

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// settling is a machine read again and again: it counts the configs.
type settling struct {
	t       *testing.T
	s       TunnelSettler
	now     time.Time
	last    string
	reloads int
	notes   []string
}

func newSettling(t *testing.T) *settling {
	return &settling{t: t, now: time.Date(2026, 12, 17, 14, 52, 0, 0, time.UTC), last: Compile(Options{}, Env{}).Fingerprint()}
}

// after reads env d later.
func (m *settling) after(d time.Duration, env Env) Env {
	m.now = m.now.Add(d)
	got, notes := m.s.Settle(env, m.now)
	m.notes = append(m.notes, notes...)
	if f := Compile(Options{}, got).Fingerprint(); f != m.last {
		m.last = f
		m.reloads++
	}
	return got
}

// stays reads env every 20 seconds for d.
func (m *settling) stays(d time.Duration, env Env) (got Env) {
	for range d / (20 * time.Second) {
		got = m.after(20*time.Second, env)
	}
	return got
}

func tunnelOf(iface string, prefixes ...string) Tunnel {
	t := Tunnel{Iface: iface, Kind: tunnelKind(iface)}
	for _, p := range prefixes {
		t.Prefixes = append(t.Prefixes, netip.MustParsePrefix(p))
	}
	return t
}

func ula(i int) string { return fmt.Sprintf("fd5c:%x:7c9b::/64", i+1) }

func hasVPN(e Env, want Tunnel) bool {
	return slices.ContainsFunc(e.VPNs, func(t Tunnel) bool {
		return t.Iface == want.Iface && slices.Equal(t.Prefixes, want.Prefixes)
	})
}

// #621: Xcode's device pairing makes and removes utun5, with another
// network each time, for as long as it is open.
func TestSettlePairingTunnel(t *testing.T) {
	gaps := []time.Duration{20 * time.Second, 40 * time.Second, 30 * time.Second}
	for _, c := range []struct {
		name string
		gone bool // whether a reading falls between one tunnel and the next
	}{{"gone between", true}, {"changed in place", false}} {
		t.Run(c.name, func(t *testing.T) {
			m := newSettling(t)
			start := m.now
			m.after(0, Env{})
			for i := 0; m.now.Sub(start) < 104*time.Minute; i++ {
				if i%2 == 1 && c.gone {
					m.after(gaps[i%3], Env{})
				} else {
					m.after(gaps[i%3], Env{VPNs: []Tunnel{tunnelOf("utun5", ula(i))}})
				}
			}
			if m.reloads > settleChanges {
				t.Errorf("%d configs in %v", m.reloads, m.now.Sub(start))
			}
			if len(m.notes) != 1 || !strings.Contains(m.notes[0], "utun5 keeps changing") {
				t.Errorf("notes %q", m.notes)
			}
			// Xcode is closed: nothing of it stays.
			before := m.reloads
			if got := m.stays(6*time.Minute, Env{}); len(got.VPNs) != 0 || m.reloads > before+1 {
				t.Errorf("left %+v after %d more", got.VPNs, m.reloads-before)
			}
			if len(m.notes) != 2 || m.notes[1] != "utun5 has settled" {
				t.Errorf("notes %q", m.notes)
			}
			m.stays(settleWindow, Env{})
			if len(m.s.ifaces) != 0 {
				t.Errorf("remembers %v", m.s.ifaces)
			}
		})
	}
}

// Somebody who connects a VPN, and switches it off and on, waits for nothing.
func TestSettleOrdinaryVPN(t *testing.T) {
	m := newSettling(t)
	on := Env{VPNs: []Tunnel{tunnelOf("utun5", "10.8.0.0/16")}, Resolvers: []Resolver{{Domain: "corp.example", Servers: []string{"10.8.0.53"}, Iface: "utun5"}}}
	for i, env := range []Env{on, {}, on, {}} {
		got := m.after(time.Minute, env)
		if len(got.VPNs) != len(env.VPNs) || len(got.Resolvers) != len(env.Resolvers) || m.reloads != i+1 {
			t.Fatalf("change %d: %+v after %d configs", i, got, m.reloads)
		}
	}
	if len(m.notes) != 0 {
		t.Errorf("notes %q", m.notes)
	}
	// So too every ten minutes, all day.
	m = newSettling(t)
	for i := range 40 {
		env := []Env{on, {}}[i%2]
		if got := m.after(10*time.Minute, env); len(got.VPNs) != len(env.VPNs) {
			t.Fatalf("every ten minutes, change %d: %+v", i, got.VPNs)
		}
	}
	if len(m.notes) != 0 {
		t.Errorf("notes %q", m.notes)
	}
}

// flap holds utun5: it ends gone, with nothing given for it.
func (m *settling) flap(rest Env) {
	for i := range 2 * settleChanges {
		env := rest
		if i%2 == 0 {
			env.VPNs = append([]Tunnel{tunnelOf("utun5", ula(i))}, rest.VPNs...)
			env.Resolvers = append([]Resolver{{Domain: "corp.example", Servers: []string{fmt.Sprintf("10.8.0.%d", i)}, Iface: "utun5"}}, rest.Resolvers...)
		}
		m.after(20*time.Second, env)
	}
	if !m.s.ifaces["utun5"].held {
		m.t.Fatal("not held")
	}
}

func TestSettleReleasesWhatIsStable(t *testing.T) {
	m := newSettling(t)
	m.flap(Env{})
	vpn := tunnelOf("utun5", "10.8.0.0/16")
	env := Env{VPNs: []Tunnel{vpn}}
	if got := m.after(20*time.Second, env); len(got.VPNs) != 0 {
		t.Fatalf("a new state while held: %+v", got.VPNs)
	}
	if got := m.stays(settleFor-20*time.Second, env); len(got.VPNs) != 0 {
		t.Fatalf("early: %+v", got.VPNs)
	}
	if got := m.after(20*time.Second, env); !hasVPN(got, vpn) {
		t.Fatalf("stable for %v and not used: %+v", settleFor, got.VPNs)
	}
	before := m.reloads
	m.stays(time.Hour, env)
	if m.reloads != before {
		t.Errorf("%d configs while nothing changed", m.reloads-before)
	}
}

// A change while held starts the wait again.
func TestSettleChangesWhileHeldCount(t *testing.T) {
	m := newSettling(t)
	m.flap(Env{})
	for i := range 5 {
		env := Env{VPNs: []Tunnel{tunnelOf("utun5", ula(100+i))}}
		if got := m.stays(settleFor-20*time.Second, env); len(got.VPNs) != 0 {
			t.Fatalf("round %d: %+v", i, got.VPNs)
		}
	}
}

// A VPN on a bad network reconnects to the same networks over and over. It
// has to work each time it is there.
func TestSettleReconnectingVPN(t *testing.T) {
	m := newSettling(t)
	vpn := tunnelOf("utun5", "10.8.0.0/16", "10.9.0.0/16")
	on := Env{
		VPNs: []Tunnel{vpn},
		Resolvers: []Resolver{
			{Domain: "aws", Servers: []string{"127.0.0.1:5053"}},
			{Domain: "corp.example", Servers: []string{"10.8.0.53"}, Iface: "utun5"},
		},
	}
	off := Env{Resolvers: on.Resolvers[:1]}
	for i := range 120 {
		if got := m.after(30*time.Second, on); !hasVPN(got, vpn) || len(got.Resolvers) != 2 {
			t.Fatalf("reconnect %d: not used: %+v", i, got)
		}
		m.after(30*time.Second, off)
	}
	if m.reloads > settleChanges+2 {
		t.Errorf("%d configs", m.reloads)
	}
	// Gone for good, it goes.
	if got := m.stays(settleFor, off); len(got.VPNs) != 0 || len(got.Resolvers) != 1 {
		t.Errorf("still %+v", got)
	}
}

// The resolvers of a held interface are held with it, and those of others,
// and the other tunnels, are as they are.
func TestSettleOthersUnaffected(t *testing.T) {
	m := newSettling(t)
	other := tunnelOf("utun7", "10.20.0.0/16")
	rest := Env{
		Tailscale: Tailscale{Installed: true, State: "Running", Iface: "utun4", Suffix: "tail17b34.ts.net", MagicDNS: true},
		VPNs:      []Tunnel{other},
		Resolvers: []Resolver{
			{Domain: "zeta.example", Servers: []string{"10.20.0.53"}, Iface: "utun7"},
			{Domain: "aws", Servers: []string{"127.0.0.1:5053"}},
			{Domain: "split.example", Servers: []string{magicResolver}, Iface: "utun4"},
			{Domain: "lab.example", Servers: []string{"192.168.1.1"}, Iface: "en0"},
		},
		PrimaryIface: "en0",
	}
	m.after(0, rest)
	m.flap(rest)
	before := m.reloads
	for i := range 20 {
		env := rest
		env.VPNs = []Tunnel{tunnelOf("utun5", "10.8.0.0/16", ula(100+i)), other}
		env.Resolvers = append([]Resolver{{Domain: "corp.example", Servers: []string{"10.8.0.53"}, Iface: "utun5"}}, rest.Resolvers...)
		got := m.after(20*time.Second, env)
		if len(got.VPNs) != 1 || !hasVPN(got, other) {
			t.Fatalf("VPNs %+v", got.VPNs)
		}
		if !slices.EqualFunc(got.Resolvers, rest.Resolvers, func(a, b Resolver) bool { return a.Domain == b.Domain }) {
			t.Fatalf("resolvers %+v", got.Resolvers)
		}
		if got.Tailscale.Iface != "utun4" || got.PrimaryIface != "en0" {
			t.Fatalf("env %+v", got)
		}
	}
	if m.reloads != before {
		t.Errorf("%d configs of a held interface", m.reloads-before)
	}
	// Another VPN, and another network, still count at once.
	env := rest
	env.VPNs = []Tunnel{other, tunnelOf("wg0", "10.30.0.0/16")}
	env.Resolvers = rest.Resolvers[:3]
	if got := m.after(20*time.Second, env); len(got.VPNs) != 2 || len(got.Resolvers) != 3 {
		t.Errorf("another's change: %+v", got)
	}
}

// Where the system has another server for the same domain while the tunnel
// is gone, the config doesn't alternate between the two.
func TestSettleSharedDomain(t *testing.T) {
	m := newSettling(t)
	on := Env{VPNs: []Tunnel{tunnelOf("utun5", "10.8.0.0/16")}, Resolvers: []Resolver{{Domain: "corp.example", Servers: []string{"10.8.0.53"}, Iface: "utun5"}}}
	off := Env{Resolvers: []Resolver{{Domain: "corp.example", Servers: []string{"192.168.1.1"}}}}
	for range 60 {
		m.after(20*time.Second, on)
		m.after(20*time.Second, off)
	}
	if m.reloads > settleChanges+2 {
		t.Errorf("%d configs", m.reloads)
	}
}

// The name of a held tunnel may go to bowel's own TUN, or to Tailscale.
// What the one before had must not be sent into it.
func TestSettleNameTakenOver(t *testing.T) {
	for name, taken := range map[string]Env{
		"proxy":     {DefaultTunnels: []string{"utun5"}},
		"tailscale": {Tailscale: Tailscale{Installed: true, State: "Running", Iface: "utun5"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newSettling(t)
			vpn := Env{VPNs: []Tunnel{tunnelOf("utun5", "10.8.0.0/16")}}
			for range settleChanges {
				m.after(20*time.Second, vpn)
				m.after(20*time.Second, Env{})
			}
			if got := m.after(20*time.Second, Env{}); len(got.VPNs) != 1 {
				t.Fatalf("not held: %+v", got)
			}
			if got := m.after(20*time.Second, taken); len(got.VPNs) != 0 {
				t.Errorf("given %+v", got.VPNs)
			}
		})
	}
}

// Routes and split DNS may arrive a few seconds apart during a single VPN
// connect (or clear a few seconds apart on disconnect). With AF_ROUTE waking
// detection right after the routes land, those intermediate states must merge
// into one change rather than spending settleChanges twice as fast.
func TestSettleIntermediateDNSMerges(t *testing.T) {
	m := newSettling(t)
	routesOnly := Env{VPNs: []Tunnel{tunnelOf("utun6", "10.8.0.0/16")}}
	full := Env{
		VPNs:      routesOnly.VPNs,
		Resolvers: []Resolver{{Domain: "corp.example", Servers: []string{"10.8.0.53"}, Iface: "utun6"}},
	}
	for round := range 2 {
		got := m.after(time.Minute, routesOnly)
		if len(got.VPNs) != 1 || len(got.Resolvers) != 0 {
			t.Fatalf("round %d routesOnly: %+v", round, got)
		}
		// Split DNS arrives 3s later without another route event.
		got = m.after(3*time.Second, full)
		if len(got.VPNs) != 1 || len(got.Resolvers) != 1 {
			t.Fatalf("round %d full: %+v", round, got)
		}
		// Teardown clears DNS first, then removes routes 2s later.
		got = m.after(time.Minute, routesOnly)
		if len(got.VPNs) != 1 || len(got.Resolvers) != 0 {
			t.Fatalf("round %d teardown dns: %+v", round, got)
		}
		got = m.after(2*time.Second, Env{})
		if len(got.VPNs) != 0 || len(got.Resolvers) != 0 {
			t.Fatalf("round %d off: %+v", round, got)
		}
	}
	h := m.s.ifaces["utun6"]
	if h == nil || len(h.changes) != 4 || h.held {
		t.Fatalf("two on/off cycles with intermediate DNS should count as 4 changes and not hold: %+v", h)
	}
	if len(m.notes) != 0 {
		t.Errorf("unexpected notes: %q", m.notes)
	}

	// Continuous in-place flapping every 2s still hits settleChanges once
	// enough settleMerge windows pass, so it cannot evade holding.
	m2 := newSettling(t)
	for i := range 30 {
		m2.after(2*time.Second, Env{VPNs: []Tunnel{tunnelOf("utun5", ula(i))}})
	}
	if h2 := m2.s.ifaces["utun5"]; h2 == nil || !h2.held {
		t.Fatalf("continuous rapid flapping was not held: %+v", h2)
	}
}
