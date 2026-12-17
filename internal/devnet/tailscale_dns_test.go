package devnet

import (
	"net/netip"
	"slices"
	"testing"
)

const dnsStatusDisabledSample = `
=== 'Use Tailscale DNS' status ===

Tailscale DNS: disabled.

(Run 'tailscale set --accept-dns=true' to start sending DNS queries to the Tailscale DNS resolver)

=== MagicDNS configuration ===

MagicDNS: enabled tailnet-wide (suffix = tail.corp.example.com)

Resolvers (in preference order):
  (no resolvers configured, system default will be used: see 'System DNS configuration' below)

Split DNS Routes:
  - corp.example.com               -> 10.1.1.1
  - corp.internal                  -> 10.2.2.2, 10.2.2.3
  - corp.example.com               -> 10.1.1.2, 198.18.0.2

Search Domains:
  - tail.corp.example.com
`

const dnsStatusEmptySample = `
=== 'Use Tailscale DNS' status ===

Tailscale DNS: enabled.

=== MagicDNS configuration ===

MagicDNS: disabled

Split DNS Routes:
  (none)
`

func TestApplyDNSStatus(t *testing.T) {
	var ts Tailscale
	applyDNSStatus(&ts, dnsStatusDisabledSample)
	if !ts.DNSKnown || ts.AcceptDNS {
		t.Fatalf("DNSKnown=%v AcceptDNS=%v, want true false", ts.DNSKnown, ts.AcceptDNS)
	}
	if !ts.MagicDNS || ts.Suffix != "tail.corp.example.com" {
		t.Fatalf("MagicDNS=%v Suffix=%q, want true tail.corp.example.com", ts.MagicDNS, ts.Suffix)
	}
	want := []SplitDNS{
		{Domain: "corp.example.com", Servers: []string{"10.1.1.1", "10.1.1.2"}},
		{Domain: "corp.internal", Servers: []string{"10.2.2.2", "10.2.2.3"}},
	}
	if len(ts.SplitDNS) != len(want) {
		t.Fatalf("SplitDNS=%+v, want %+v", ts.SplitDNS, want)
	}
	for i := range want {
		if ts.SplitDNS[i].Domain != want[i].Domain || !slices.Equal(ts.SplitDNS[i].Servers, want[i].Servers) {
			t.Errorf("%d: got %+v, want %+v", i, ts.SplitDNS[i], want[i])
		}
	}

	var ts2 Tailscale
	applyDNSStatus(&ts2, dnsStatusEmptySample)
	if !ts2.DNSKnown || !ts2.AcceptDNS || ts2.MagicDNS || len(ts2.SplitDNS) != 0 {
		t.Fatalf("enabled/empty sample: %+v", ts2)
	}
}

func TestCompileTailscaleSplitDNS(t *testing.T) {
	env := Env{
		Tailscale: Tailscale{
			Installed: true, State: "Running", Iface: "utun9",
			Suffix: "tail.corp.example.com", MagicDNS: true,
			Subnets: []netip.Prefix{netip.MustParsePrefix("10.1.0.0/16")},
			SplitDNS: []SplitDNS{
				{Domain: "corp.example.com", Servers: []string{"10.1.1.1", "10.1.1.2:5353"}},
				{Domain: "cgnat.example.org", Servers: []string{"100.64.0.10"}},
				{Domain: "public-split.example.org", Servers: []string{"8.8.8.8", "https://dns.example.org/dns-query"}},
			},
		},
		// With --accept-dns=true scutil --dns reports corp.example.com too:
		// it must keep its rule and bypass, and not add its servers twice.
		Resolvers: []Resolver{
			{Domain: "corp.example.com", Servers: []string{magicResolver}, Iface: "utun9"},
		},
	}

	o := Compile(Options{}, env)
	for _, want := range []Policy{
		{"+.corp.example.com", "10.1.1.1#" + TailscaleOutbound},
		{"+.corp.example.com", "10.1.1.2:5353#" + TailscaleOutbound},
		{"+.cgnat.example.org", "100.64.0.10#" + TailscaleOutbound},
		{"+.public-split.example.org", "8.8.8.8"},
		{"+.public-split.example.org", "https://dns.example.org/dns-query"},
		{"+.tail.corp.example.com", magicResolver + "#" + TailscaleOutbound},
	} {
		if !slices.Contains(o.Policy, want) {
			t.Errorf("missing policy %+v in %+v", want, o.Policy)
		}
	}
	for _, d := range []string{"+.corp.example.com", "+.cgnat.example.org", "+.public-split.example.org"} {
		if !slices.Contains(o.FakeIPFilter, d) {
			t.Errorf("missing fake-ip-filter %q in %v", d, o.FakeIPFilter)
		}
	}
	// A Split DNS domain goes by Tailscale-net, and the system proxy leaves
	// it alone, as it did when only scutil --dns reported it.
	splitRoutes := func(t *testing.T, o Overlay) {
		t.Helper()
		if r, ok := o.Match("git.corp.example.com"); !ok || r.Target != TailscaleOutbound {
			t.Errorf("git.corp.example.com: %+v, %v", r, ok)
		}
		if !slices.Contains(o.Bypass, "*.corp.example.com") || !slices.Contains(o.NoProxy, ".corp.example.com") {
			t.Errorf("corp.example.com not bypassed: %v %v", o.Bypass, o.NoProxy)
		}
	}
	splitRoutes(t, o)
	// No duplicate policy from env.Resolvers for corp.example.com.
	count := 0
	for _, p := range o.Policy {
		if p.Pattern == "+.corp.example.com" {
			count++
		}
	}
	if count != 2 {
		t.Errorf("expected 2 policies for +.corp.example.com, got %d: %+v", count, o.Policy)
	}

	// Disabling the Mesh scenario turns off Tailscale Split DNS together with it.
	// With --accept-dns=false only tailscale dns status reports it.
	envNoResolver := env
	envNoResolver.Resolvers = nil
	splitRoutes(t, Compile(Options{}, envNoResolver))
	meshOff := Compile(Options{Disabled: []string{Mesh}}, envNoResolver)
	for _, p := range meshOff.Policy {
		if p.Pattern == "+.corp.example.com" {
			t.Errorf("Mesh disabled still added policy %+v", p)
		}
	}
	if slices.Contains(meshOff.FakeIPFilter, "+.corp.example.com") {
		t.Errorf("Mesh disabled still added fake-ip-filter: %v", meshOff.FakeIPFilter)
	}

	// When Tailscale stops (Iface == ""), Split DNS policy disappears cleanly.
	stopped := envNoResolver
	stopped.Tailscale.Iface = ""
	stopped.Tailscale.State = "Stopped"
	oStopped := Compile(Options{}, stopped)
	for _, p := range oStopped.Policy {
		if p.Pattern == "+.corp.example.com" {
			t.Errorf("stopped Tailscale still has split DNS policy: %+v", p)
		}
	}
}

// From `tailscale dns status --json` (Tailscale 1.96 and later).
const dnsStatusJSONSample = `{
  "TailscaleDNS": false,
  "CurrentTailnet": {
    "MagicDNSEnabled": true,
    "MagicDNSSuffix": "tail.corp.example.com",
    "SelfDNSName": "dev.tail.corp.example.com."
  },
  "SplitDNSRoutes": {
    "corp.example.com": [
      {"Addr": "10.1.1.1"},
      {"Addr": "198.18.0.2"}
    ],
    "corp.example.com.": [
      {"Addr": "10.1.1.1"},
      {"Addr": "10.1.1.2:5353"}
    ],
    "corp.internal": [
      {"Addr": "10.2.2.2"},
      {"Addr": "https://dns.example.org/dns-query"}
    ],
    "empty.example.com": []
  },
  "SearchDomains": ["tail.corp.example.com"]
}`

const dnsStatusJSONEmptySample = `{
  "TailscaleDNS": true,
  "CurrentTailnet": {
    "MagicDNSEnabled": false,
    "MagicDNSSuffix": "tail.corp.example.com"
  },
  "SplitDNSRoutes": {}
}`

func TestApplyDNSStatusJSON(t *testing.T) {
	var ts Tailscale
	if !applyDNSStatusJSON(&ts, []byte(dnsStatusJSONSample)) {
		t.Fatal("sample not read as JSON")
	}
	if ts.Suffix != "tail.corp.example.com" || !ts.MagicDNS || ts.AcceptDNS || !ts.DNSKnown {
		t.Fatalf("got %+v", ts)
	}
	want := []SplitDNS{
		{Domain: "corp.example.com", Servers: []string{"10.1.1.1", "10.1.1.2:5353"}},
		{Domain: "corp.internal", Servers: []string{"10.2.2.2", "https://dns.example.org/dns-query"}},
	}
	if len(ts.SplitDNS) != len(want) {
		t.Fatalf("SplitDNS=%+v, want %+v", ts.SplitDNS, want)
	}
	for i := range want {
		if ts.SplitDNS[i].Domain != want[i].Domain || !slices.Equal(ts.SplitDNS[i].Servers, want[i].Servers) {
			t.Errorf("%d: got %+v, want %+v", i, ts.SplitDNS[i], want[i])
		}
	}

	// The suffix `tailscale status --json` gave stays.
	keep := Tailscale{Suffix: "existing.ts.net"}
	applyDNSStatusJSON(&keep, []byte(dnsStatusJSONSample))
	if keep.Suffix != "existing.ts.net" {
		t.Errorf("Suffix=%q, want existing.ts.net", keep.Suffix)
	}

	// Use Tailscale DNS on, MagicDNS off, no routes.
	empty := Tailscale{MagicDNS: true}
	applyDNSStatusJSON(&empty, []byte(dnsStatusJSONEmptySample))
	if empty.Suffix != "" || len(empty.SplitDNS) != 0 || empty.MagicDNS || !empty.AcceptDNS || !empty.DNSKnown {
		t.Errorf("empty sample: %+v", empty)
	}

	// An older CLI refuses --json and prints nothing on stdout: the text
	// is read instead (applyDNSStatus).
	for _, out := range []string{"", "not json"} {
		var bad Tailscale
		if applyDNSStatusJSON(&bad, []byte(out)) || bad.DNSKnown || len(bad.SplitDNS) != 0 {
			t.Errorf("%q read as JSON: %+v", out, bad)
		}
	}
}
