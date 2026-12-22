package devnet

import (
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"strings"
)

// TailscaleOutbound is the name of the direct outbound bound to Tailscale.
const TailscaleOutbound = "Tailscale-net"

// The bounds on a very large tailnet: machines named in hosts and rules,
// and those of them in the system proxy's bypass list, which is short.
const (
	maxPeers      = 256
	maxShortNames = 64
)

// Direct is the core's own direct target.
const Direct = "DIRECT"

// Options are the user's choices.
type Options struct {
	Disabled []string // scenario ids
	Extra    []string // domain suffixes and networks
	// Proxied are the user's rules that send something to a proxy, as the
	// core writes them. What they name has to reach the core.
	Proxied []string
}

// Rule is one rule without its place in the list.
type Rule struct {
	Text   string `json:"text"` // the core's, without the target
	Target string `json:"target"`
}

// Outbound is a direct connection that leaves by one interface, or with
// Tsnet set, the core's own node of a tailnet.
type Outbound struct {
	Name  string `json:"name"`
	Iface string `json:"iface"`
	Tsnet *Tsnet `json:"tsnet,omitempty"`
}

// Tsnet is a node of a tailnet that runs inside the core: it needs no
// interface of the system's, so it works where the Tailscale app can't run
// beside bowel. Its state is kept in the core's folder.
type Tsnet struct {
	Hostname string `json:"hostname,omitempty"`
	AuthKey  string `json:"authKey,omitempty"`
	// ControlURL is the control server's, "" for Tailscale's own: a
	// self-hosted one, such as Headscale.
	ControlURL string `json:"controlUrl,omitempty"`
	// Domain is where the tailnet's MagicDNS names live besides ts.net, as
	// on a self-hosted control server (Headscale's base_domain).
	Domain string `json:"domain,omitempty"`
	// StateDir is the folder of its state, in the core's; "" is the core's
	// default.
	StateDir string `json:"stateDir,omitempty"`
	// AcceptRoutes has the node take the routes of the tailnet's subnet
	// routers, and Routes are the networks behind them that go to it.
	AcceptRoutes bool           `json:"acceptRoutes,omitempty"`
	Routes       []netip.Prefix `json:"routes,omitempty"`
}

// Policy sends a domain's questions to a server.
type Policy struct {
	Pattern string `json:"pattern"`
	Server  string `json:"server"`
}

// Overlay is what the core's config and the system proxy take from Compile.
// Each list is what to add: the user's own entries win over them.
type Overlay struct {
	Bypass       []string `json:"bypass"`
	NoProxy      []string `json:"noProxy"`
	FakeIPFilter []string `json:"fakeIpFilter"`
	Policy       []Policy `json:"policy,omitempty"`
	SystemDNS    []string `json:"systemDns,omitempty"` // patterns the system's own DNS answers
	// LocalDNS are the servers to ask about SystemDNS in place of the
	// system's, while those are bowel's placeholder (Env.LocalDNS).
	LocalDNS   []string            `json:"localDns,omitempty"`
	Hosts      map[string][]string `json:"hosts,omitempty"`
	Rules      []Rule              `json:"rules"`
	Outbounds  []Outbound          `json:"outbounds,omitempty"`
	TunExclude []string            `json:"tunExclude"`
	SniffSkip  []string            `json:"sniffSkip"`

	domains  []string
	prefixes []netip.Prefix
}

// Empty says nothing is to be added.
func (o Overlay) Empty() bool { return len(o.Rules) == 0 }

// Fingerprint changes when the config made from o would.
func (o Overlay) Fingerprint() string {
	b, _ := json.Marshal(o)
	return string(b)
}

// MergeBypass is user with o's entries after it.
func (o Overlay) MergeBypass(user []string) []string {
	return merge(user, o.Bypass)
}

// Merge is first, then those of more it lacks, keeping the order.
func Merge(first, more []string) []string { return merge(first, more) }

func merge(first, more []string) []string {
	out := slices.Clone(first)
	seen := map[string]bool{}
	for _, s := range out {
		seen[s] = true
	}
	for _, s := range more {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Covers says whether a rule of the core's is about something o handles,
// which o's own rules, tried before every route group's, take first; a
// rule of the user's there goes before them.
func (o Overlay) Covers(text string) bool {
	kind, rest, _ := strings.Cut(text, ",")
	value, _, _ := strings.Cut(rest, ",")
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX":
		value = strings.ToLower(value)
		for _, d := range o.domains {
			if value == d || strings.HasSuffix(value, "."+d) {
				return true
			}
		}
	case "IP-CIDR", "IP-CIDR6":
		p, err := netip.ParsePrefix(value)
		if err != nil {
			return false
		}
		for _, c := range o.prefixes {
			if c.Bits() <= p.Bits() && c.Contains(p.Addr()) {
				return true
			}
		}
	}
	return false
}

// Keeps says whether a connection the core matched by payload, leaving by
// chains, goes the same way in every mode.
func (o Overlay) Keeps(payload string, chains []string) bool {
	for _, b := range o.Outbounds {
		if slices.Contains(chains, b.Name) {
			return true
		}
	}
	if payload == "" {
		return false
	}
	for _, r := range o.Rules {
		_, rest, _ := strings.Cut(r.Text, ",")
		value, _, _ := strings.Cut(rest, ",")
		if value == payload {
			return true
		}
	}
	return false
}

// Match is the rule of o that host, a name or an address, comes under.
func (o Overlay) Match(host string) (Rule, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	ip, ipErr := netip.ParseAddr(host)
	for _, r := range o.Rules {
		kind, rest, _ := strings.Cut(r.Text, ",")
		value, _, _ := strings.Cut(rest, ",")
		switch kind {
		case "DOMAIN":
			if host == value {
				return r, true
			}
		case "DOMAIN-SUFFIX":
			if host == value || strings.HasSuffix(host, "."+value) {
				return r, true
			}
		case "IP-CIDR", "IP-CIDR6":
			if p, err := netip.ParsePrefix(value); ipErr == nil && err == nil && p.Contains(ip) {
				return r, true
			}
		}
	}
	return Rule{}, false
}

// builder gathers entries, the first of any name winning.
type builder struct {
	o         Overlay
	domains   map[string]bool
	prefixes  map[netip.Prefix]bool
	domainRs  []Rule
	exactRs   []Rule
	cidrRs    []cidrRule
	shortName int
	// shortToCore keeps machines' short names out of the bypass list.
	shortToCore bool
	// What the user's rules want from the core.
	wantDomains  []string
	wantPrefixes []netip.Prefix
}

type cidrRule struct {
	p      netip.Prefix
	target string
}

// Compile makes the overlay of env and the catalog.
func Compile(opts Options, env Env) Overlay {
	b := &builder{domains: map[string]bool{}, prefixes: map[netip.Prefix]bool{}, o: Overlay{Hosts: map[string][]string{}}}
	off := func(id string) bool { return slices.Contains(opts.Disabled, id) }
	b.want(opts.Proxied)

	// What is measured first: a network it names goes by its interface,
	// not by the catalog's DIRECT.
	if !off(Mesh) {
		b.tailscale(env)
	}
	if !off(VPN) {
		b.tunnels(env)
		b.resolvers(env)
	}
	for _, s := range scenarios {
		if off(s.ID) {
			continue
		}
		for _, l := range s.Literal {
			b.o.Bypass = append(b.o.Bypass, l)
			b.o.NoProxy = append(b.o.NoProxy, l)
		}
		for _, d := range s.Domains {
			if b.domain(d, Direct) && s.Unlisted {
				b.o.SystemDNS = append(b.o.SystemDNS, "+."+d)
			}
		}
		for _, c := range s.CIDRs {
			b.cidr(netip.MustParsePrefix(c), Direct, slices.Contains(s.Outside, c))
		}
		b.o.FakeIPFilter = append(b.o.FakeIPFilter, s.RealIP...)
	}
	for _, e := range opts.Extra {
		if p, d, ok := parseExtra(e); ok {
			if d != "" {
				// A company's own names are often in its own DNS alone, or
				// there at other addresses than the public ones (split DNS):
				// the network at hand answers them, as it does .corp's.
				if b.domain(d, Direct) {
					b.o.SystemDNS = append(b.o.SystemDNS, "+."+cleanDomain(d))
				}
			} else {
				b.cidr(p, Direct, true)
			}
		}
	}
	if len(b.o.SystemDNS) > 0 {
		b.o.LocalDNS = slices.Clone(env.LocalDNS)
	}
	return b.finish()
}

func (b *builder) tailscale(env Env) {
	ts := env.Tailscale
	if ts.Iface == "" {
		return
	}
	b.o.Outbounds = append(b.o.Outbounds, Outbound{Name: TailscaleOutbound, Iface: ts.Iface})
	names := append([]string{ts.Suffix}, tailnetDomains...)
	if ts.Shadowed {
		// The system's own route would lose this traffic; the core's
		// outbound, bound to the interface, does not.
		b.wantDomains = append(b.wantDomains, names...)
		b.wantPrefixes = append(b.wantPrefixes, cgnat)
		b.shortToCore = true
	}
	for _, d := range names {
		if b.domain(d, TailscaleOutbound) && ts.MagicDNS {
			b.o.Policy = append(b.o.Policy, Policy{"+." + cleanDomain(d), magicResolver + "#" + TailscaleOutbound})
		}
	}
	b.tailscaleSplitDNS(ts)
	for _, c := range meshCIDRs {
		b.cidr(netip.MustParsePrefix(c), TailscaleOutbound, true)
	}
	for _, p := range ts.Subnets {
		b.cidr(p, TailscaleOutbound, false)
	}
	for _, p := range ts.Peers[:min(len(ts.Peers), maxPeers)] {
		ips := hostIPs(p.IPs)
		if _, dup := b.o.Hosts[strings.ToLower(p.Name)]; dup {
			continue // the first of a name keeps it
		}
		b.o.Hosts[strings.ToLower(p.Name)] = ips
		// MagicDNS answers with both families and the core tries both, and
		// it knows the machines that joined since Detect last looked.
		if p.FQDN != "" && !ts.MagicDNS {
			b.o.Hosts[strings.ToLower(p.FQDN)] = ips
		}
		b.short(p.Name, TailscaleOutbound)
	}
}

// tailscaleSplitDNS adds the Split DNS domains the control server set
// (`tailscale dns status`), which the system's resolvers lack when
// Tailscale runs with --accept-dns=false. They go as the system's own
// Tailscale resolvers do (resolvers), by Tailscale-net, but are asked of
// their own servers, since 100.100.100.100 no longer forwards them; a
// server reached over the tailnet is asked through Tailscale-net. Coming
// first, they win over the same domains in the system's resolvers.
func (b *builder) tailscaleSplitDNS(ts Tailscale) {
	for _, sd := range ts.SplitDNS {
		if len(sd.Servers) == 0 || !b.domain(sd.Domain, TailscaleOutbound) {
			continue
		}
		d := cleanDomain(sd.Domain)
		for _, s := range sd.Servers {
			server := CoreServer(s)
			if tailscaleReaches(ts, s) {
				server = through(s, TailscaleOutbound)
			}
			b.o.Policy = append(b.o.Policy, Policy{"+." + d, server})
		}
	}
}

// tailscaleReaches says whether DNS server s is reached over Tailscale's
// interface: in the tailnet's own ranges or behind its subnet routes.
func tailscaleReaches(ts Tailscale, server string) bool {
	if strings.Contains(server, "://") {
		return false
	}
	host := server
	if h, _, err := net.SplitHostPort(server); err == nil {
		host = h
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, c := range meshCIDRs {
		if netip.MustParsePrefix(c).Contains(ip) {
			return true
		}
	}
	for _, p := range ts.Subnets {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// TsnetOverlay sends the tailnet's addresses and names (ts.net's, and
// t.Domain's), and the networks behind its subnet routers (t.Routes), to
// the core's own node of it, and touches nothing else:
// there is no system proxy or system route to keep them from, and its
// names must reach the core as names (fake-ip), since only the node knows
// MagicDNS. Short names are not handled: the node's peers are not known
// before it runs.
func TsnetOverlay(t Tsnet) Overlay {
	b := &builder{domains: map[string]bool{}, prefixes: map[netip.Prefix]bool{}, o: Overlay{Hosts: map[string][]string{}}}
	b.o.Outbounds = []Outbound{{Name: TailscaleOutbound, Tsnet: &t}}
	for _, d := range append(slices.Clone(tailnetDomains), t.Domain) {
		if d = cleanDomain(d); d == "" || b.domains[d] {
			continue
		}
		b.domains[d] = true
		b.o.domains = append(b.o.domains, d)
		b.domainRs = append(b.domainRs, Rule{"DOMAIN-SUFFIX," + d, TailscaleOutbound})
	}
	routes := slices.Clone(t.Routes)
	if !t.AcceptRoutes {
		routes = nil
	}
	for _, c := range meshCIDRs {
		routes = append(routes, netip.MustParsePrefix(c))
	}
	// The rules come before every other's (WithTsnet), the catalog's
	// private networks' DIRECT among them, and the narrowest of them first
	// (finish).
	for _, p := range routes {
		if p = p.Masked(); !p.IsValid() || b.prefixes[p] {
			continue
		}
		b.prefixes[p] = true
		b.o.prefixes = append(b.o.prefixes, p)
		b.cidrRs = append(b.cidrRs, cidrRule{p, TailscaleOutbound})
	}
	return b.finish()
}

// InTailnet says whether host, a name or an address, is one only a
// tailnet reaches: Tailscale's ranges and MagicDNS's domains, and more,
// the tailnet's own (Tsnet.Domain).
func InTailnet(host string, more ...string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		a = a.Unmap()
		return slices.ContainsFunc(meshCIDRs, func(c string) bool { return netip.MustParsePrefix(c).Contains(a) })
	}
	return slices.ContainsFunc(append(slices.Clone(tailnetDomains), more...), func(d string) bool {
		d = cleanDomain(d)
		return d != "" && (host == d || strings.HasSuffix(host, "."+d))
	})
}

// tailnetDomains are where MagicDNS names live, whatever the tailnet.
var tailnetDomains = []string{"ts.net", "beta.tailscale.net"}

// hostIPs is what a hosts entry may hold. The core picks one of an entry's
// addresses at random and tries no other, so a machine with both families
// would fail half the time for a service that listens on IPv4 only.
func hostIPs(addrs []netip.Addr) []string {
	var v4, v6 []string
	for _, ip := range addrs {
		if ip.Is4() {
			v4 = append(v4, ip.String())
		} else {
			v6 = append(v6, ip.String())
		}
	}
	if len(v4) > 0 {
		return v4
	}
	return v6
}

func tunnelOutbound(iface string) string { return "VPN-" + iface }

func (b *builder) tunnels(env Env) {
	for _, t := range env.VPNs {
		b.o.Outbounds = append(b.o.Outbounds, Outbound{Name: tunnelOutbound(t.Iface), Iface: t.Iface})
		for _, p := range t.Prefixes {
			b.cidr(p, tunnelOutbound(t.Iface), false)
		}
	}
}

// outboundFor is what reaches a resolver's server: the interface the
// system sends it to, when that is a tunnel we have an outbound for.
func (b *builder) outboundFor(env Env, r Resolver) string {
	if env.Tailscale.Iface != "" && (r.Iface == env.Tailscale.Iface || slices.Contains(r.Servers, magicResolver)) {
		return TailscaleOutbound
	}
	if r.Iface != "" && slices.ContainsFunc(b.o.Outbounds, func(o Outbound) bool { return o.Iface == r.Iface }) {
		return tunnelOutbound(r.Iface)
	}
	return ""
}

func (b *builder) resolvers(env Env) {
	for _, r := range env.Resolvers {
		out := b.outboundFor(env, r)
		target := Direct
		if out != "" {
			target = out
		}
		if !b.domain(r.Domain, target) {
			continue
		}
		for _, s := range r.Servers {
			server := CoreServer(s)
			if out != "" {
				server = through(s, out)
			}
			b.o.Policy = append(b.o.Policy, Policy{"+." + r.Domain, server})
		}
	}
}

// CoreServer is server as the core's nameserver lists take it. The core
// brackets a bare IPv6 address itself, but not one with "#outbound" after
// it: "fd7a:115c:a1e0::53#Tailscale-net" is read as host and port and
// refused, so the brackets go on here. The core reads the server as a URL,
// so a zone's "%" is written "%25".
func CoreServer(server string) string {
	if a, err := netip.ParseAddr(server); err == nil && a.Is6() {
		return "[" + strings.ReplaceAll(server, "%", "%25") + "]"
	}
	if host, port, err := net.SplitHostPort(server); err == nil && strings.Contains(host, "%") {
		return "[" + strings.ReplaceAll(host, "%", "%25") + "]:" + port
	}
	return server
}

// through is server asked by way of outbound.
func through(server, outbound string) string { return CoreServer(server) + "#" + outbound }

// want notes what the user's rules send to a proxy.
func (b *builder) want(rules []string) {
	for _, text := range rules {
		kind, rest, _ := strings.Cut(text, ",")
		value, _, _ := strings.Cut(rest, ",")
		switch kind {
		case "DOMAIN", "DOMAIN-SUFFIX":
			if d := cleanDomain(value); d != "" {
				b.wantDomains = append(b.wantDomains, d)
			}
		case "IP-CIDR", "IP-CIDR6":
			if p, err := netip.ParsePrefix(value); err == nil {
				b.wantPrefixes = append(b.wantPrefixes, p.Masked())
			}
		}
	}
}

// wantsUnder says whether a rule of the user's sends d, or a name under d,
// to a proxy: then the system must not keep d from the core.
func (b *builder) wantsUnder(d string) bool {
	return slices.ContainsFunc(b.wantDomains, func(w string) bool { return w == d || strings.HasSuffix(w, "."+d) })
}

// domain adds a suffix and says whether it was new.
func (b *builder) domain(d, target string) bool {
	d = cleanDomain(d)
	if d == "" || b.domains[d] {
		return false
	}
	b.domains[d] = true
	b.o.domains = append(b.o.domains, d)
	b.domainRs = append(b.domainRs, Rule{"DOMAIN-SUFFIX," + d, target})
	if !b.wantsUnder(d) {
		b.o.Bypass = append(b.o.Bypass, "*."+d)
		b.o.NoProxy = append(b.o.NoProxy, "."+d)
	}
	b.o.FakeIPFilter = append(b.o.FakeIPFilter, "+."+d)
	return true
}

// short adds a single-label name of a machine.
func (b *builder) short(name, target string) {
	name = cleanDomain(name)
	if name == "" || strings.Contains(name, ".") || b.domains[name] {
		return
	}
	b.domains[name] = true
	b.o.domains = append(b.o.domains, name)
	b.exactRs = append(b.exactRs, Rule{"DOMAIN," + name, target})
	b.o.FakeIPFilter = append(b.o.FakeIPFilter, name)
	if !b.shortToCore && b.shortName < maxShortNames {
		b.shortName++
		b.o.Bypass = append(b.o.Bypass, name)
		b.o.NoProxy = append(b.o.NoProxy, name)
	}
}

func (b *builder) cidr(p netip.Prefix, target string, outside bool) {
	p = p.Masked()
	if b.prefixes[p] {
		return
	}
	b.prefixes[p] = true
	b.o.prefixes = append(b.o.prefixes, p)
	b.cidrRs = append(b.cidrRs, cidrRule{p, target})
	if !slices.ContainsFunc(b.wantPrefixes, p.Overlaps) {
		b.o.NoProxy = append(b.o.NoProxy, p.String())
		if p.Addr().Is4() {
			b.o.Bypass = append(b.o.Bypass, p.String())
		}
		if outside {
			b.o.TunExclude = append(b.o.TunExclude, p.String())
		}
	}
	if !p.Addr().IsLoopback() {
		b.o.SniffSkip = append(b.o.SniffSkip, p.String())
	}
}

func (b *builder) finish() Overlay {
	o := b.o
	// The longest first, so that a narrower one is not hidden by a wider.
	slices.SortStableFunc(b.domainRs, func(x, y Rule) int { return len(y.Text) - len(x.Text) })
	slices.SortStableFunc(b.cidrRs, func(x, y cidrRule) int { return y.p.Bits() - x.p.Bits() })
	o.Rules = append(o.Rules, b.exactRs...)
	o.Rules = append(o.Rules, b.domainRs...)
	for _, r := range b.cidrRs {
		kind := "IP-CIDR,"
		if r.p.Addr().Is6() {
			kind = "IP-CIDR6,"
		}
		o.Rules = append(o.Rules, Rule{kind + r.p.String() + ",no-resolve", r.target})
	}
	o.Bypass, o.NoProxy = merge(nil, o.Bypass), merge(nil, o.NoProxy)
	return o
}
