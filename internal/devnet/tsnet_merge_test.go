package devnet

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// The core's own node joins a developer network's overlay: the tailnet goes
// to the node first, the catalog's direct ways stay, and the Tailscale
// app's interface (none on a phone, but a config may name one) gives way.
func TestWithTsnet(t *testing.T) {
	app := Tailscale{Iface: "utun4", Suffix: "tail1234.ts.net", MagicDNS: true,
		Peers: []Peer{{Name: "box", FQDN: "box.tail1234.ts.net", IPs: []netip.Addr{netip.MustParseAddr("100.64.0.9")}}}}
	dev := Compile(Options{Extra: []string{"corp.example"}}, Env{Tailscale: app})
	if dev.Empty() {
		t.Fatal("no developer overlay to merge with")
	}
	o := dev.WithTsnet(Tsnet{Hostname: "bowel-android", Domain: "tail.example.com", StateDir: "tailscale/ab12"})

	if len(o.Outbounds) != 1 || o.Outbounds[0].Tsnet == nil || o.Outbounds[0].Iface != "" {
		t.Fatalf("the app's outbound stays beside the node: %+v", o.Outbounds)
	}
	if o.Outbounds[0].Tsnet.StateDir != "tailscale/ab12" {
		t.Errorf("state dir lost: %+v", o.Outbounds[0].Tsnet)
	}
	for _, p := range o.Policy {
		if strings.HasSuffix(p.Server, "#"+TailscaleOutbound) {
			t.Errorf("a MagicDNS policy of the app's interface stays: %+v", p)
		}
	}
	// The tailnet's first, then the catalog's own.
	want := map[string]string{
		"x.ts.net":             TailscaleOutbound,
		"nas.tail.example.com": TailscaleOutbound,
		"100.100.1.2":          TailscaleOutbound,
		"git.corp.example":     Direct,
		"192.168.1.5":          Direct,
	}
	for host, target := range want {
		r, ok := o.Match(host)
		if !ok || r.Target != target {
			t.Errorf("%s goes by %+v (%v), want %s", host, r, ok, target)
		}
	}
	if !o.Covers("DOMAIN-SUFFIX,a.tail.example.com") || !o.Covers("IP-CIDR,100.70.0.0/16") || !o.Covers("DOMAIN,git.corp.example") {
		t.Error("Covers lost a side of the merge")
	}
	if !slices.Equal(o.TunExclude, dev.TunExclude) || !slices.Equal(o.SystemDNS, dev.SystemDNS) {
		t.Error("the developer overlay's own lists changed")
	}
	// dev is left as it was.
	if dev.Outbounds[0].Iface != "utun4" || dev.Outbounds[0].Tsnet != nil {
		t.Errorf("the merge wrote into its receiver: %+v", dev.Outbounds)
	}
}

// A tailnet name kept out of the developer overlay's fake-ip exceptions:
// only the node resolves it, and a public server answers NXDOMAIN
// (issue 573: Android's built-in Tailscale reached 100.x but not *.ts.net).
func TestWithTsnetKeepsTailnetNamesOutOfFakeIP(t *testing.T) {
	// The catalog's Mesh scenario puts +.ts.net and +.beta.tailscale.net in
	// Compile's fake-ip exceptions; Android compiles with nothing detected.
	dev := Compile(Options{}, Env{})
	if !slices.Contains(dev.FakeIPFilter, "+.ts.net") {
		t.Fatalf("the catalog no longer makes the exceptions this guards: %v", dev.FakeIPFilter)
	}
	for _, ts := range []Tsnet{
		{Hostname: "bowel-android"},
		{Hostname: "bowel-android", Domain: "tail.example.com"},
	} {
		o := dev.WithTsnet(ts)
		for _, entry := range []string{"+.ts.net", "+.beta.tailscale.net"} {
			if slices.Contains(o.FakeIPFilter, entry) {
				t.Errorf("%+v keeps %s in fake-ip: %v", ts, entry, o.FakeIPFilter)
			}
		}
		if ts.Domain != "" && slices.Contains(o.FakeIPFilter, "+."+ts.Domain) {
			t.Errorf("%+v keeps its own domain in fake-ip: %v", ts, o.FakeIPFilter)
		}
		// Other developer names keep their exceptions.
		if !slices.Contains(o.FakeIPFilter, "+.corp") {
			t.Errorf("%+v dropped a developer network's exception: %v", ts, o.FakeIPFilter)
		}
		// And the tailnet's names still go by the node.
		if r, ok := o.Match("box.tail0acd7d.ts.net"); !ok || r.Target != TailscaleOutbound {
			t.Errorf("%+v: ts.net goes by %+v (%v)", ts, r, ok)
		}
	}
}

// A developer network's own exceptions for names under a tailnet domain
// (a user's Extra entry, say) are the node's too.
func TestWithTsnetDropsNamesUnderTheNode(t *testing.T) {
	dev := Compile(Options{Extra: []string{"nas.tail0acd7d.ts.net", "corp.example"}}, Env{})
	o := dev.WithTsnet(Tsnet{Hostname: "p"})
	for _, entry := range o.FakeIPFilter {
		if strings.HasSuffix(strings.TrimPrefix(entry, "+."), ".ts.net") {
			t.Errorf("%s under ts.net stays in fake-ip: %v", entry, o.FakeIPFilter)
		}
	}
	if !slices.Contains(o.FakeIPFilter, "+.corp.example") {
		t.Errorf("a name outside the tailnet lost its exception: %v", o.FakeIPFilter)
	}
}

// With no developer overlay (turned off) the merge is the node's alone.
func TestWithTsnetAlone(t *testing.T) {
	ts := Tsnet{Hostname: "h"}
	a, b := Overlay{}.WithTsnet(ts), TsnetOverlay(ts)
	if a.Fingerprint() != b.Fingerprint() {
		t.Errorf("merge with nothing:\n%s\nwant\n%s", a.Fingerprint(), b.Fingerprint())
	}
}

// The networks behind the tailnet's subnet routers go to the node ahead of
// the catalog's private networks, which send the rest of 192.168.0.0/16
// and the like DIRECT as before (issue 474). Off, they are not there.
func TestWithTsnetRoutes(t *testing.T) {
	dev := Compile(Options{Extra: []string{"10.8.0.0/16"}}, Env{})
	routes := []netip.Prefix{netip.MustParsePrefix("192.168.50.0/24"), netip.MustParsePrefix("10.8.3.0/24"), netip.MustParsePrefix("172.16.0.0/12")}
	o := dev.WithTsnet(Tsnet{Hostname: "bowel-android", AcceptRoutes: true, Routes: routes})
	want := map[string]string{
		"192.168.50.7": TailscaleOutbound,
		"192.168.1.5":  Direct,
		"10.8.3.9":     TailscaleOutbound, // narrower than the user's own 10.8.0.0/16
		"10.8.4.9":     Direct,
		"10.1.2.3":     Direct,
		"172.20.0.1":   TailscaleOutbound, // the catalog's whole range, taken whole
		"100.100.1.2":  TailscaleOutbound,
	}
	for host, target := range want {
		if r, ok := o.Match(host); !ok || r.Target != target {
			t.Errorf("%s goes by %+v (%v), want %s", host, r, ok, target)
		}
	}
	// In the core the first rule that matches wins: each network's own
	// rule comes before every wider one of the catalog's that holds it.
	at := func(text string) int {
		return slices.IndexFunc(o.Rules, func(r Rule) bool { return r.Text == text })
	}
	for _, pair := range [][2]string{
		{"IP-CIDR,192.168.50.0/24,no-resolve", "IP-CIDR,192.168.0.0/16,no-resolve"},
		{"IP-CIDR,10.8.3.0/24,no-resolve", "IP-CIDR,10.8.0.0/16,no-resolve"},
		{"IP-CIDR,10.8.3.0/24,no-resolve", "IP-CIDR,10.0.0.0/8,no-resolve"},
		{"IP-CIDR,172.16.0.0/12,no-resolve", "IP-CIDR,172.16.0.0/12,no-resolve"},
	} {
		mine, theirs := at(pair[0]), slices.IndexFunc(o.Rules, func(r Rule) bool { return r.Text == pair[1] && r.Target == Direct })
		if mine < 0 || o.Rules[mine].Target != TailscaleOutbound {
			t.Errorf("no rule %s to the node in %v", pair[0], o.Rules)
		}
		if theirs >= 0 && theirs < mine {
			t.Errorf("%s (DIRECT) comes before %s", pair[1], pair[0])
		}
	}
	if !o.Covers("IP-CIDR,192.168.50.128/25") || !o.Outbounds[0].Tsnet.AcceptRoutes {
		t.Error("the node or Covers lost the routes")
	}

	// Off, the routes are not used, even when listed.
	off := dev.WithTsnet(Tsnet{Routes: routes})
	if r, ok := off.Match("192.168.50.7"); !ok || r.Target != Direct {
		t.Errorf("off, 192.168.50.7 goes by %+v", r)
	}
	if n := len(off.Rules); n != len(dev.WithTsnet(Tsnet{}).Rules) {
		t.Errorf("off, %d rules", n)
	}
}

// An IPv6 network goes as IP-CIDR6, and a network the tailnet has anyway
// is not listed twice.
func TestTsnetOverlayRoutes(t *testing.T) {
	o := TsnetOverlay(Tsnet{AcceptRoutes: true, Routes: []netip.Prefix{
		netip.MustParsePrefix("fd00:50::/64"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.168.50.1/24"),
	}})
	var texts []string
	for _, r := range o.Rules {
		if r.Target != TailscaleOutbound {
			t.Errorf("rule %+v", r)
		}
		texts = append(texts, r.Text)
	}
	for _, want := range []string{"IP-CIDR6,fd00:50::/64,no-resolve", "IP-CIDR,192.168.50.0/24,no-resolve"} {
		if !slices.Contains(texts, want) {
			t.Errorf("no %s in %v", want, texts)
		}
	}
	n := 0
	for _, s := range texts {
		if strings.Contains(s, "100.64.0.0/10") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("100.64.0.0/10 %d times in %v", n, texts)
	}
}
