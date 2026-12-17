package devnet

import (
	"slices"
	"testing"
)

// scutilIPv6 is `scutil --dns` on a Mac whose Tailscale lists its IPv6
// resolver beside 100.100.100.100, for its own suffix and for a Split DNS
// domain (lan), and whose VPN has an IPv6 server on a port of its own.
const scutilIPv6 = `DNS configuration

resolver #1
  nameserver[0] : 192.168.50.1
  if_index : 15 (en0)

resolver #2
  domain   : lan.
  nameserver[0] : 100.100.100.100
  nameserver[1] : fd7a:115c:a1e0::53
  if_index : 26 (utun4)
  flags    : Supplemental, Request A records, Request AAAA records

resolver #3
  domain   : tail17b34.ts.net.
  nameserver[0] : 100.100.100.100
  nameserver[1] : fd7a:115c:a1e0::53
  if_index : 26 (utun4)
  flags    : Supplemental, Request A records, Request AAAA records

resolver #4
  domain   : corp.example
  nameserver[0] : fd00:8::53
  port     : 5353
  if_index : 20 (utun5)

resolver #5
  domain   : lab.example
  nameserver[0] : fd00:9::53
  port     : 53

DNS configuration (for scoped queries)
`

// IPv6 servers are reported as the system has them, bracketed only when
// they carry a port.
func TestParseResolversIPv6(t *testing.T) {
	got := parseResolvers(scutilIPv6, proxyDNS)
	want := []Resolver{
		{Domain: "lan", Servers: []string{magicResolver, "fd7a:115c:a1e0::53"}, Iface: "utun4"},
		{Domain: "tail17b34.ts.net", Servers: []string{magicResolver, "fd7a:115c:a1e0::53"}, Iface: "utun4"},
		{Domain: "corp.example", Servers: []string{"[fd00:8::53]:5353"}, Iface: "utun5"},
		{Domain: "lab.example", Servers: []string{"fd00:9::53"}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Domain != want[i].Domain || got[i].Iface != want[i].Iface || !slices.Equal(got[i].Servers, want[i].Servers) {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// An IPv6 server asked through an outbound is bracketed: the core reads
// "fd7a:115c:a1e0::53#Tailscale-net" as a host and port and refuses the
// whole config ("too many colons in address").
func TestPolicyBracketsIPv6Servers(t *testing.T) {
	env := runningEnv()
	env.Resolvers = parseResolvers(scutilIPv6, proxyDNS)
	o := Compile(Options{}, env)
	for _, p := range []Policy{
		{"+.lan", magicResolver + "#" + TailscaleOutbound},
		{"+.lan", "[fd7a:115c:a1e0::53]#" + TailscaleOutbound},
		{"+.corp.example", "[fd00:8::53]:5353#VPN-utun5"},
		{"+.lab.example", "[fd00:9::53]"},
	} {
		if !slices.Contains(o.Policy, p) {
			t.Errorf("no %+v in %+v", p, o.Policy)
		}
	}
}

// A Split DNS server Tailscale's control server gives on an IPv6 address
// of the tailnet goes through Tailscale-net, bracketed.
func TestSplitDNSBracketsIPv6Servers(t *testing.T) {
	env := runningEnv()
	env.Tailscale.SplitDNS = []SplitDNS{{Domain: "int.example", Servers: []string{"fd7a:115c:a1e0::9"}}}
	o := Compile(Options{}, env)
	if p := (Policy{"+.int.example", "[fd7a:115c:a1e0::9]#" + TailscaleOutbound}); !slices.Contains(o.Policy, p) {
		t.Errorf("no %+v in %+v", p, o.Policy)
	}
}

func TestCoreServer(t *testing.T) {
	for in, want := range map[string]string{
		"10.8.0.53":            "10.8.0.53",
		"127.0.0.1:5053":       "127.0.0.1:5053",
		"fd7a:115c:a1e0::53":   "[fd7a:115c:a1e0::53]",
		"[fd00:8::53]:5353":    "[fd00:8::53]:5353",
		"fe80::1%en0":          "[fe80::1%25en0]",
		"[fe80::1%utun5]:5353": "[fe80::1%25utun5]:5353",
		"dns.corp.example":     "dns.corp.example",
	} {
		if got := CoreServer(in); got != want {
			t.Errorf("CoreServer(%q) = %q, want %q", in, got, want)
		}
	}
}
