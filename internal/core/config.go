package core

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
)

// TunFD is the descriptor of a TUN device the system made for the core,
// which then makes none of its own; 0 where the core makes it (desktops).
var TunFD int

// LocalDNSPort is where the core's resolver listens on this Mac, when it
// has one and devices on the LAN don't use it. A development build moves
// it, to run beside the released app.
var LocalDNSPort = 1053

// NodeSep separates a node's own name from the provider marker Moho appends
// (mihomo would otherwise see duplicate names across providers). Display
// names cut at it.
const NodeSep = "​‹"

// ProbeGroup is the selector the location probe points at a node.
const ProbeGroup = "MOHO-PROBE"

// ProbeListener is the listener that leaves by ProbeGroup.
const ProbeListener = "moho-probe"

// ProviderRef is an enabled provider and its file.
type ProviderRef struct {
	ID   string
	Path string
	// Hidden are nodes the user removed, by their names in the file: the
	// core leaves them out.
	Hidden []string
	// Only, when not nil, are the one node a composite node takes from the
	// file, by its name there: the core leaves out every other.
	Only []string
	// Via, when set, is the group its nodes dial out through: a composite
	// node's entry (EntryGroup).
	Via string
	// Payload, when set, are its nodes as the core is to read them in place
	// of the file: a config with inline proxy-providers, whose nodes the
	// core never looks for in a file's `proxies`.
	Payload []map[string]any
}

// Entry is the hidden group a composite node dials out through: one node
// of a provider, or the fastest of some of them.
type Entry struct {
	ID       string // the composite node's provider
	Provider string // whose nodes are the entry
	// Nodes are the entry's candidates by their names in that provider's
	// file: the one node for a fixed entry. None is no way out at all.
	Nodes   []string
	Fastest bool
}

// EntryGroup is the name of composite node id's entry group.
func EntryGroup(id string) string { return "bowel-entry-" + id }

// RuleSetRef is a rule set whose file is there to be read.
type RuleSetRef struct {
	ID       string
	Path     string
	Behavior string
}

// Input is everything the runtime config is made of.
type Input struct {
	Providers []ProviderRef
	// Entries are the composite nodes' entries, one for each provider that
	// has a Via. Its Provider is one of Providers.
	Entries   []Entry
	RuleSets  []RuleSetRef // a set with no entry here has no rule: the core refuses a RULE-SET it can't find
	Routes    []routes.Route
	UserRules []routes.UserRule // each with its route group, in the order of the list (routes.Lines)
	Mode      string
	MixedPort int
	AllowLan  bool
	Tun       bool
	Gateway   bool // LAN devices use this Mac as gateway and DNS (needs Tun): the resolver answers them on port 53, with fake IPs
	// GatewayLAN is the network the gateway serves, as this machine's
	// address on it has it; zero when unknown, and then the private
	// ranges stand for it (stunLines).
	GatewayLAN netip.Prefix
	// GatewayAddr is this machine's address on the gateway's LAN, where
	// the resolver listens on systems that bind it there
	// (gatewayDNSListen); zero when unknown.
	GatewayAddr netip.Addr
	LogLevel    string
	TestURL     string
	MainURLs    map[string]string // route id → what its automatic group tests; TestURL where absent
	// Scopes are the nodes a route's automatic group may pick from, by
	// route id; every node where absent. An empty list is no node at all:
	// a range is never widened on its own.
	Scopes map[string][]string
	// Orders are the nodes of a route's fallback group, first preferred,
	// by route id. Routes absent have no such group.
	Orders     map[string][]string
	ProbePort  int
	Controller map[string]any
	// Finish, when set, changes the finished config last: Android locks
	// its listeners there (app_android_listen.go).
	Finish func(cfg map[string]any) error
	// Refused, when set, is given what each line that refuses is there for.
	Refused Refusals

	// Dev keeps the machine's own networks off the proxy; see devnet.
	Dev devnet.Overlay
	// Devices are the gateway's devices with a route of their own
	// (devices.go): the app gives them only while the gateway is in effect.
	Devices []DeviceRoute

	// IPv6Usable is what Options.IPv6 Auto found of the current network.
	IPv6Usable bool

	// Imported, when set, is the routing to use instead of Routes: a
	// provider's own nodes, groups and rules. UserRules and RuleSets, which
	// name route groups it doesn't have, are left out with the rest.
	Imported *Imported
	// GroupURLs are what groups of Imported or Below are tested against in
	// place of what their config says, by name: the user's choice.
	GroupURLs map[string]string
	// Below, when set, is a provider's own routing used under Routes: what
	// none of their rules matches goes by its rules, in rule mode, and the
	// default route stands for where those send the rest (routes.Plan.Below).
	Below *Imported

	// Guard is takeover turned off while a route group has the exit lock:
	// the system proxy still points at the core, which sends everything
	// direct but the locked groups' traffic, which it refuses.
	Guard bool

	// Options are the 设置 window's; zero values fall back to Moho's.
	Options
}

// locks says whether the exit lock is on for one of bowel's own route
// groups. A provider's routing has none of them.
func (in Input) locks() bool { return in.Imported == nil && routes.AnyLocked(in.Routes) }

// guarding says whether the core is to refuse the locked groups' traffic.
func (in Input) guarding() bool { return in.Guard && in.locks() }

func providerName(id string) string { return "p-" + id }

// providerOf is the provider a node's full name says it came from.
func providerOf(node string) string {
	if i := strings.LastIndex(node, NodeSep); i >= 0 {
		return node[i+len(NodeSep):]
	}
	return ""
}

// exactly is a group filter that keeps just these node names. mihomo
// splits a filter at backticks, so one in a name is matched by any
// character.
func exactly(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strings.ReplaceAll(regexp.QuoteMeta(n), "`", ".")
	}
	return "^(?:" + strings.Join(quoted, "|") + ")$"
}

// excludeFilter is what provider p leaves out: the entries that only carry
// information, then the nodes the user removed. The core splits it on
// backticks and leaves out what any part matches; it matches the names as
// the file has them, before the override adds the provider's suffix. Each
// removed name matches literally and whole: a backtick is written \x60, not
// as one (it would split the filter) nor as "." (it would match any
// character), and the end is \z, as $ would also match before a final
// newline.
func excludeFilter(p ProviderRef) string {
	if len(p.Hidden) == 0 {
		return provider.InfoPattern
	}
	return provider.InfoPattern + "`" + hiddenPattern(p.Hidden)
}

// hiddenPattern is one part of an exclude-filter that matches each of names
// literally and whole (excludeFilter says how).
func hiddenPattern(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strings.ReplaceAll(regexp.QuoteMeta(n), "`", `\x60`)
	}
	return "^(?:" + strings.Join(quoted, "|") + `)\z`
}

// withTarget puts the target before a rule's trailing options:
// "GEOIP,CN,no-resolve" + DIRECT → "GEOIP,CN,DIRECT,no-resolve".
func withTarget(rule, target string) string {
	if r, ok := strings.CutSuffix(rule, ",no-resolve"); ok {
		return r + "," + target + ",no-resolve"
	}
	return rule + "," + target
}

// lanAllowed is nets as the core is given them (lan-allowed-ips): with this
// computer always among them. The core asks every connection to a listener
// without users of its own, those on 127.0.0.1 included, so networks that
// name only the LAN's would shut out the system proxy, Bowel's own probes
// and the extra ports.
func lanAllowed(nets []string) []string {
	out := slices.Clone(nets)
	for _, own := range []string{"127.0.0.0/8", "::1/128"} {
		p := netip.MustParsePrefix(own)
		if !slices.ContainsFunc(nets, func(n string) bool {
			q, err := netip.ParsePrefix(n)
			return err == nil && q.Bits() <= p.Bits() && q.Contains(p.Addr())
		}) {
			out = append(out, own)
		}
	}
	return out
}

// BuildConfig writes the mihomo config: one file proxy-provider per enabled
// provider, a selector per route with the groups it can point at (an
// automatic url-test one, and a fallback one if it has an order), every
// rule in the order of the route list after the developer networks' own
// (and the user's inside them), and a listener bound to the probe group.
func BuildConfig(in Input) ([]byte, error) {
	o := in.Options.Clone()
	o.Fill()
	// False also takes IPv6 off the TUN: the core then gives it no address,
	// and without one it doesn't route 2000::/3 or the rest of ::/0.
	ipv6 := o.IPv6.Enabled(in.IPv6Usable)
	// That IPv6 goes around the TUN, and with it around the exit lock: an
	// app that finds an IPv6 address by itself (its own DoH, an address it
	// knows) connects over this machine's network. So while a group is
	// locked under TUN, the TUN takes IPv6 too, and it meets the rules as
	// IPv4 does: a locked group's goes by the node or not at all, the rest
	// where it went before, out of this machine. DNS still answers no IPv6
	// addresses while IPv6 is off (the dns section's ipv6), so that apps
	// keep to IPv4 as they did. Off, IPv6 isn't probed, so whether this
	// network has it is unknown here; without it nothing more gets out.
	// The iOS tunnel takes IPv6 whatever the network has (TunFD, where
	// IPv6 leaks): it is set up once, before the app knows of a network
	// changed while it sleeps, and the core reads what it is handed.
	systemTunIPv6 := TunFD > 0 && ipv6Leaks
	// Strict-route on Windows refuses every IPv6 connection of the machine,
	// ::1 included, while the TUN has no IPv6 address (strictBlocksIPv6): so
	// with Auto it has one, also where the network has no IPv6 (#622). Off
	// keeps to IPv4 on purpose, the core's own connections included, which
	// don't keep to the dns section's ipv6: under strict-route that costs
	// ::1, until sing-tun lets loopback through itself.
	strictIPv6 := strictBlocksIPv6 && in.Tun && o.StrictRoute && o.IPv6 != IPv6Off
	coreIPv6 := ipv6 || ipv6Leaks && in.Tun && (systemTunIPv6 || in.locks()) || strictIPv6
	dev := in.Dev
	// The core ignores rules outside rule mode, and with them the way to
	// this machine's own networks; see rulesFor.
	// So does it the exit lock's: a locked group's rules hold in every mode.
	mode := in.Mode
	if !dev.Empty() || in.locks() {
		mode = "rule"
	}
	cfg := map[string]any{
		"mixed-port":          in.MixedPort,
		"allow-lan":           in.AllowLan,
		"mode":                mode,
		"log-level":           in.LogLevel,
		"ipv6":                coreIPv6,
		"unified-delay":       o.UnifiedDelay,
		"tcp-concurrent":      o.TCPConcurrent,
		"find-process-mode":   o.FindProcess,
		"keep-alive-interval": o.KeepAliveInterval,
		"disable-keep-alive":  o.DisableKeepAlive,
		"profile":             map[string]any{"store-selected": true},
		"geodata-mode":        true,
		"geodata-loader":      "memconservative",
		"geo-auto-update":     o.GeoAutoUpdate,
		"geo-update-interval": o.GeoUpdateInterval,
		"geox-url":            map[string]any{"geoip": o.GeoIPURL, "geosite": o.GeoSiteURL, "mmdb": o.MMDBURL},
	}
	if o.HTTPPort > 0 {
		cfg["port"] = o.HTTPPort
	}
	if o.SocksPort > 0 {
		cfg["socks-port"] = o.SocksPort
	}
	if in.AllowLan {
		cfg["lan-allowed-ips"] = lanAllowed(o.LanAllowedIPs)
	}
	if len(o.Authentication) > 0 {
		cfg["authentication"] = o.Authentication
		// This Mac (the system proxy, Moho's own probes) needs no password.
		cfg["skip-auth-prefixes"] = []string{"127.0.0.1/8", "::1/128"}
	}
	if o.Interface != "" {
		cfg["interface-name"] = o.Interface
	}
	if o.Fingerprint != "" {
		cfg["global-client-fingerprint"] = o.Fingerprint
	}
	for k, v := range in.Controller {
		if v != "" {
			cfg[k] = v
		}
	}
	// The dashboards' controller, unless Moho's own already took TCP.
	if own, _ := in.Controller["external-controller"].(string); own == "" && o.ExtController != "" {
		cfg["external-controller"] = o.ExtController
		cfg["secret"] = o.ExtSecret
	}
	hosts := map[string]any{}
	// The DNS servers in use that Moho knows the addresses of; the lines
	// below, the user's among them, replace these.
	servers := slices.Concat(o.Nameservers, o.Fallback, o.ProxyNameservers, o.DirectNameservers)
	if len(o.Nameservers) == 0 {
		servers = append(servers, DefaultNameservers...)
	}
	for _, list := range dnsPolicy(o.NameserverPolicy, dev.Policy) {
		servers = append(servers, list...)
	}
	for _, list := range dnsPolicy(o.ProxyNameserverPolicy, nil) {
		servers = append(servers, list...)
	}
	for _, s := range servers {
		if host := nameserverHost(s); len(NameserverHosts[host]) > 0 {
			hosts[host] = NameserverHosts[host]
		}
	}
	for k, v := range dev.Hosts {
		hosts[k] = v
	}
	for _, h := range o.Hosts {
		if k, v, ok := Pair(h); ok {
			hosts[k] = v
		}
	}
	if len(hosts) > 0 {
		cfg["hosts"] = hosts
	}
	if len(dev.Outbounds) > 0 {
		var out []any
		for _, b := range dev.Outbounds {
			if b.Tsnet != nil {
				out = append(out, tsnetProxy(b.Name, *b.Tsnet))
				continue
			}
			out = append(out, map[string]any{"name": b.Name, "type": "direct", "interface-name": b.Iface})
		}
		cfg["proxies"] = out
	}
	if o.Sniff {
		sniffer := map[string]any{
			"enable": true, "override-destination": o.SniffOverride,
			"force-dns-mapping": o.SniffForceDNSMapping, "parse-pure-ip": o.SniffParsePureIP,
			"sniff": map[string]any{
				"HTTP": map[string]any{"ports": o.SniffHTTP},
				"TLS":  map[string]any{"ports": o.SniffTLS},
				"QUIC": map[string]any{"ports": o.SniffQUIC},
			},
			"skip-domain": o.SniffSkip,
		}
		if len(dev.SniffSkip) > 0 {
			sniffer["skip-dst-address"] = dev.SniffSkip
		}
		cfg["sniffer"] = sniffer
	}

	use := []string{}
	providers := map[string]any{}
	for _, p := range in.Providers {
		name := providerName(p.ID)
		use = append(use, name)
		override := map[string]any{"additional-suffix": NodeSep + p.ID}
		pv := map[string]any{
			"type":         "file",
			"path":         p.Path,
			"health-check": expecting(map[string]any{"enable": true, "url": in.TestURL, "interval": o.HealthInterval, "lazy": true}, in.TestURL),
			"override":     override,
			// Entries that only say how much traffic is left and the like
			// are no nodes (provider.InfoPattern), and nor are the ones
			// the user removed.
			"exclude-filter": excludeFilter(p),
		}
		if p.Payload != nil {
			delete(pv, "path")
			pv["type"], pv["payload"] = "inline", p.Payload
		}
		if p.Only != nil {
			// The filter sees the names as the file has them, before the
			// suffix; one that matches nothing leaves the provider empty.
			pv["filter"] = exactly(p.Only)
		}
		if p.Via != "" {
			// The core looks the name up among the top-level groups when
			// the node dials: an entry group, never one of the routes, so
			// that no chain can lead back to itself.
			override["dialer-proxy"] = p.Via
		}
		providers[name] = pv
	}
	var entries []any
	for _, e := range in.Entries {
		// A group the core finds no node in is given COMPATIBLE, which goes
		// direct: while the entry's subscription hasn't come in, or once its
		// node is gone from it, this machine would dial the landing itself
		// (#481). empty-fallback names what the group is then, without
		// REJECT being a member a select would start on.
		g := map[string]any{"name": EntryGroup(e.ID), "hidden": true, "use": []string{providerName(e.Provider)}, "empty-fallback": "REJECT"}
		full := make([]string, len(e.Nodes))
		for i, n := range e.Nodes {
			full[i] = n + NodeSep + e.Provider
		}
		switch {
		case len(full) == 0:
			g["type"], g["proxies"] = "select", []string{"REJECT"}
			delete(g, "use")
			delete(g, "empty-fallback")
		case e.Fastest:
			g["type"], g["filter"], g["url"], g["interval"], g["lazy"] = "url-test", exactly(full), in.TestURL, o.URLTestInterval, true
			// The same tolerance the route groups get: without it the core moves
			// to whatever answered a millisecond sooner.
			g["tolerance"] = o.URLTestTolerance
			expecting(g, in.TestURL)
		default:
			g["type"], g["filter"] = "select", exactly(full[:1])
		}
		entries = append(entries, g)
	}
	if len(providers) > 0 {
		cfg["proxy-providers"] = providers
	}

	withNodes := func(g map[string]any, extra ...string) map[string]any {
		if len(use) > 0 {
			g["use"] = use
		}
		if len(extra) > 0 || len(use) == 0 {
			if len(extra) == 0 {
				extra = []string{"DIRECT"}
			}
			g["proxies"] = extra
		}
		return g
	}
	var groups []any
	var rules []string
	var err error
	if im := in.Imported; im != nil {
		if groups, err = im.runtimeGroups(in.GroupURLs); err != nil {
			return nil, err
		}
		rules = importedRules(in.Mode, dev, im.Rules, stunLines(in, o))
		if len(im.Proxies) > 0 {
			out, _ := cfg["proxies"].([]any)
			for _, p := range im.Proxies {
				out = append(out, p)
			}
			cfg["proxies"] = out
		}
		for name, p := range im.ProxyProviders {
			if _, taken := providers[name]; taken {
				return nil, fmt.Errorf(i18n.T("「%s」这个名字是 Bowel 自己用的", "The name %s is Bowel's own"), name)
			}
			providers[name] = p
			use = append(use, name) // the probe has to reach these nodes too
		}
		if len(providers) > 0 {
			cfg["proxy-providers"] = providers
		}
		if len(im.RuleProviders) > 0 {
			cfg["rule-providers"] = im.RuleProviders
		}
		if len(im.SubRules) > 0 {
			cfg["sub-rules"] = im.SubRules
		}
	} else {
		probed := slices.Clone(use)
		if im := in.Below; im != nil {
			// Its groups are made whole beside bowel's, which can use the
			// nodes the core downloads for it. Its inline ones bowel's
			// providers have already, under their own names.
			for _, name := range im.ProviderNames() {
				p := im.ProxyProviders[name]
				if _, taken := providers[name]; taken {
					return nil, fmt.Errorf(i18n.T("「%s」这个名字是 Bowel 自己用的", "The name %s is Bowel's own"), name)
				}
				providers[name] = p
				probed = append(probed, name)
				if !Inline(p) {
					use = append(use, name)
				}
			}
			if len(providers) > 0 {
				cfg["proxy-providers"] = providers
			}
			if len(im.Proxies) > 0 {
				out, _ := cfg["proxies"].([]any)
				for _, p := range im.Proxies {
					out = append(out, p)
				}
				cfg["proxies"] = out
			}
			if len(im.SubRules) > 0 {
				cfg["sub-rules"] = im.SubRules
			}
		}
		if groups, rules, err = templateRouting(in, o, dev, cfg, use, withNodes); err != nil {
			return nil, err
		}
		use = probed
	}
	// The entries are there under a provider's routing too: they name none
	// of its groups.
	groups = append(groups, entries...)
	groups = append(groups, withNodes(map[string]any{"name": ProbeGroup, "type": "select"}, "DIRECT"))
	cfg["proxy-groups"] = groups
	cfg["rules"] = rules
	listeners := []any{map[string]any{
		"name": ProbeListener, "type": "mixed", "listen": "127.0.0.1", "port": in.ProbePort, "proxy": ProbeGroup,
	}}
	// A provider's own routing has none of the route groups: there a port
	// names one of the config's own groups. One that names nothing that is
	// there stays closed. A port is the way in that the mixed port is, UDP
	// for SOCKS5 included; one open to the LAN has the mixed port's guards,
	// which the core gives every listener that has no users of its own.
	for _, e := range o.ExtraPorts {
		// A port is a way in to its group of its own, takeover or not.
		exit, ok := exitOf(in.Routes, e.Route, false)
		if im := in.Imported; im != nil {
			exit = e.Route
			_, ok = im.GroupOf(e.Route)
		}
		if ok {
			listen := "127.0.0.1"
			if e.Lan && in.AllowLan {
				listen = anyAddr()
			}
			listeners = append(listeners, map[string]any{
				"name": ExtraPortListener(e.Port), "type": "mixed", "listen": listen, "port": e.Port, "proxy": exit, "udp": true,
			})
		}
	}
	cfg["listeners"] = listeners

	if in.Tun {
		tun := map[string]any{
			"enable": true, "stack": o.TunStack, "auto-route": true, "auto-detect-interface": o.AutoDetectInterface,
			"strict-route": o.StrictRoute, "dns-hijack": o.DNSHijack, "mtu": o.TunMTU,
			"endpoint-independent-nat": o.EndpointIndependentNAT,
		}
		if o.TunDevice != "" {
			tun["device"] = o.TunDevice
		}
		if TunFD > 0 {
			// The system made the device (Android's VpnService) and routes
			// to it: the core reads the descriptor it was handed.
			tun["file-descriptor"] = TunFD
			tun["auto-route"], tun["auto-detect-interface"], tun["strict-route"] = false, false, false
			delete(tun, "device")
			// The core's own sockets go around the VPN, so the system stack,
			// which answers TCP from a socket of its own on the device's
			// address, can't: gvisor answers inside the core. The address
			// and DNS are the ones VpnService gave the device.
			tun["stack"], tun["mtu"] = "gvisor", 1500
			tun["inet4-address"] = []string{"198.18.0.1/30"}
			if systemTunIPv6 {
				// What PacketTunnelProvider.swift gives the device.
				tun["inet6-address"] = []string{"fdfe:dcba:9876::1/126"}
			}
			tun["dns-hijack"] = []string{"any:53"}
		}
		exclude := dev.TunExclude
		if strictIPv6 && !ipv6 && !in.locks() {
			// The network has no IPv6, and the TUN has its address for
			// strict-route alone: were it to take the internet's IPv6 too,
			// an app that holds such an address would wait for a timeout
			// where it now has no route and goes on to IPv4 (#484). Under a
			// lock the TUN keeps it, or it would go around the lock.
			exclude = append(slices.Clone(exclude), "2000::/3")
		}
		if len(exclude) > 0 {
			tun["route-exclude-address"] = exclude
		}
		if in.Gateway && gatewayFakeIPOnly {
			tun["route-address"] = []string{fakeIPPrefix(o.FakeIPRange)}
			if o.FakeIPRangeV6 != "" && ipv6 {
				if p, err := netip.ParsePrefix(o.FakeIPRangeV6); err == nil {
					tun["route-address"] = append(tun["route-address"].([]string), p.Masked().String())
				}
			}
		}
		cfg["tun"] = tun
	}
	gateway := in.Tun && in.Gateway
	if gateway {
		o.DNSMode = "fake-ip"
	}
	policy := dnsPolicy(o.NameserverPolicy, dev.Policy)
	// A locked group's names are asked by its node. A pattern the user or a
	// developer network gave exactly keeps its servers (addAbsent); a wider
	// one doesn't take a locked name, whose pattern is the more specific.
	locked := lockedDNS(in, o)
	switch {
	case in.Tun || o.DNS:
		dns := map[string]any{
			"enable": true, "ipv6": ipv6, "enhanced-mode": o.DNSMode,
			"default-nameserver": o.DefaultNameservers,
			"nameserver":         o.Nameservers,
			"use-hosts":          o.UseHosts,
			"use-system-hosts":   o.UseSystemHosts,
			"prefer-h3":          o.PreferH3,
			"respect-rules":      o.RespectRules,
		}
		if o.DNSMode == "fake-ip" {
			dns["fake-ip-range"] = o.FakeIPRange
			if o.FakeIPRangeV6 != "" && ipv6 {
				// mihomo reads fake-ip-range6, not fake-ip-range-v6 as #683
				// has it. Without IPv6 it would drop the range itself.
				dns["fake-ip-range6"] = o.FakeIPRangeV6
			}
			filter := o.FakeIPFilter
			if blocksSTUN(in, o) && !in.Gateway {
				filter = withoutSTUNFilter(filter)
			}
			dns["fake-ip-filter"] = devnet.Merge(filter, dev.FakeIPFilter)
		}
		if len(o.Fallback) > 0 {
			dns["fallback"] = o.Fallback
		}
		// The system's own servers, unless bowel has set those to its
		// placeholder for TUN: then the network's, which it kept.
		local := []string{"system"}
		if in.Tun && len(dev.LocalDNS) > 0 {
			local = dev.LocalDNS
		}
		for _, pattern := range dev.SystemDNS {
			if _, ok := policy[pattern]; !ok {
				policy[pattern] = local
			}
		}
		addAbsent(policy, locked)
		if len(policy) > 0 {
			dns["nameserver-policy"] = policy
		}
		switch {
		case gateway:
			dns["listen"] = gatewayDNSListen(in.GatewayAddr)
		case in.Tun:
			dns["listen"] = fmt.Sprintf("127.0.0.1:%d", LocalDNSPort)
		}
		directDNS(dns, o, local)
		cfg["dns"] = dns
	case len(dev.Policy) > 0:
		// Without a resolver of its own the core asks the system's servers
		// directly, which knows nothing of split DNS: this resolver is the
		// system's too, but for the domains that have servers of their own.
		addAbsent(policy, locked)
		dns := map[string]any{
			"enable": true, "ipv6": ipv6, "enhanced-mode": "normal", "nameserver": []string{"system"},
			"use-hosts": o.UseHosts, "use-system-hosts": o.UseSystemHosts, "nameserver-policy": policy,
		}
		directDNS(dns, o, nil)
		cfg["dns"] = dns
	default:
		// Neither TUN nor the built-in switch nor developer networks: the core
		// used to be given no resolver at all here. It needs one for the
		// nodes' own names, not only for the traffic's — a node whose server
		// is a domain cannot be dialled without it, and ECH asks DNS for its
		// config before the TLS handshake starts — so exactly those nodes
		// failed to test while every other provider was fine. Normal mode
		// answers with real addresses: with no tunnel there is nothing to map
		// fake ones back from.
		ns := o.Nameservers
		if len(ns) == 0 {
			ns = DefaultNameservers
		}
		dns := map[string]any{
			"enable": true, "ipv6": ipv6, "enhanced-mode": "normal", "nameserver": ns,
			"use-hosts": o.UseHosts, "use-system-hosts": o.UseSystemHosts,
		}
		addAbsent(policy, locked)
		if len(policy) > 0 {
			dns["nameserver-policy"] = policy
		}
		directDNS(dns, o, nil)
		cfg["dns"] = dns
	}
	if ipv6 && hidesIPv4(policy) {
		cfg["dns"].(map[string]any)["ipv6-timeout"] = ipv6OnlyWait
	}
	nodeDNS(cfg["dns"].(map[string]any), o)
	if in.Finish != nil {
		if err := in.Finish(cfg); err != nil {
			return nil, err
		}
	}
	return yaml.Marshal(cfg)
}

// ipv6OnlyWait is how long, in milliseconds, the core waits for a name's IPv6
// addresses after the answer for its IPv4 ones, where a policy hides those
// (hidesIPv4). The core's own 100 ms suits names that have both. There the
// IPv4 answer is empty and comes at once, so a name not yet in the cache
// whose IPv6 lookup took longer had no address at all, and its first
// connection went past the rules that match IPv6 (#677). The core has one
// wait for every name, so it is kept short.
const ipv6OnlyWait = 1000

// hidesIPv4 says whether a server of policy is asked for IPv6 addresses
// alone: the core's "#disable-ipv4=true" after the server.
func hidesIPv4(policy map[string][]string) bool {
	for _, servers := range policy {
		for _, s := range servers {
			_, params, _ := strings.Cut(s, "#")
			if slices.Contains(strings.Split(params, "&"), "disable-ipv4=true") {
				return true
			}
		}
	}
	return false
}

// nodeDNS gives the nodes' own names their servers: those the user chose
// for all of them, then, by pattern, those for some (#413). A provider's
// nodes may be names only its own DoH answers for, which the public servers
// say do not exist; a pattern hands them that DoH and leaves the other
// providers' nodes to theirs. Adding the DoH to the list for all instead
// would not do: the core asks a list's servers at once and takes the first
// answer, an empty one among them. The core refuses a policy with no list
// to fall back on, so the names the policy doesn't match keep the upstream
// servers, which answered for them before. A developer network's policy is
// the traffic's and doesn't come in here.
func nodeDNS(dns map[string]any, o Options) {
	if len(o.ProxyNameservers) > 0 {
		dns["proxy-server-nameserver"] = o.ProxyNameservers
	}
	policy := dnsPolicy(o.ProxyNameserverPolicy, nil)
	if len(policy) == 0 {
		return
	}
	if len(o.ProxyNameservers) == 0 {
		ns := o.Nameservers
		if len(ns) == 0 {
			ns = DefaultNameservers
		}
		dns["proxy-server-nameserver"] = ns
	}
	dns["proxy-server-nameserver-policy"] = policy
}

// directDNS gives the connections that go direct servers of their own. The
// upstream ones answer for them otherwise, and a public server's answer is
// not always an address the network at hand can reach: a company's network
// may reach a site only at the addresses its own DNS gives. The policy still
// comes first, so split DNS keeps its servers. local stands for "system"
// where that is not the system's own: under TUN it is bowel's placeholder,
// a public server, and the network's own servers are what was meant (#241).
func directDNS(dns map[string]any, o Options, local []string) {
	if len(o.DirectNameservers) == 0 {
		return
	}
	servers := o.DirectNameservers
	if len(local) > 0 && !slices.Equal(local, []string{"system"}) {
		servers = nil
		for _, s := range o.DirectNameservers {
			if s == "system" {
				servers = devnet.Merge(servers, local)
			} else {
				servers = devnet.Merge(servers, []string{s})
			}
		}
	}
	dns["direct-nameserver"] = servers
	dns["direct-nameserver-follow-policy"] = true
}

// expecting gives g, a group or a health check that tests url, the statuses
// that count as an answer from it, where the site tells a refusal by its
// status (routes.Expected). A node the site turns away is then dead to
// that group: an automatic one doesn't choose it, and a locked one with no
// other is left with REJECT. Every test of the same URL must say the same,
// the app's own too, as the core keeps one result per node and URL.
func expecting(g map[string]any, url string) map[string]any {
	if e := routes.Expected(url); e != "" {
		g["expected-status"] = e
	}
	return g
}

// A route's fallback group is there to leave a dead node, so it looks more
// often than the automatic groups do, and sooner after connections fail
// (issue 460). Neither is a setting.
const (
	// BackupInterval is how often, in seconds, the core tests the steps of
	// a fallback group in use: what a node that takes connections and then
	// stalls, or one carrying only UDP, waits for, since the core counts
	// neither as a failure. A shorter test interval of the user's wins.
	BackupInterval = 60
	// BackupMaxFailed is the core's max-failed-times: that many connections
	// failing within one test timeout (5 s) of the first make it test the
	// steps at once. The core's own 5 needs five connections at the same
	// moment. 2 is the least there is: the core only starts counting at the
	// first failure and compares at the second, so 1 reads as 2.
	BackupMaxFailed = 2
)

// templateRouting is the groups and rules of Moho's own route groups.
func templateRouting(in Input, o Options, dev devnet.Overlay, cfg map[string]any, use []string, withNodes func(map[string]any, ...string) map[string]any) ([]any, []string, error) {
	var groups []any
	var def routes.Route
	for _, r := range in.Routes {
		if r.ID == routes.Default {
			def = r
		}
	}
	if def.Name == "" {
		return nil, nil, errors.New(i18n.T("模板里没有默认路由", "The template has no default route"))
	}
	if in.Below != nil {
		// The default route's own group stays, holding where the config
		// sends the rest: rules, groups and global mode lead to it.
		own, err := in.Below.runtimeGroups(in.GroupURLs)
		if err != nil {
			return nil, nil, err
		}
		groups = append(own, map[string]any{"name": routes.Group(def), "type": "select", "proxies": []string{cmp.Or(in.Below.Match(), "DIRECT")}})
	}
	for _, r := range in.Routes {
		if r.OwnExit() {
			groups = append(groups, map[string]any{"name": routes.Group(r), "type": "select", "proxies": []string{"DIRECT"}})
		}
		if r.Follows() {
			to := routes.Group(def)
			if def.Direct {
				to = "DIRECT"
			}
			groups = append(groups, map[string]any{"name": routes.Group(r), "type": "select", "proxies": []string{to}})
		}
		if !r.NodeGroups() {
			continue
		}
		mainURL := in.MainURLs[r.ID]
		if mainURL == "" {
			mainURL = in.TestURL
		}
		auto := expecting(map[string]any{"name": routes.Auto(r), "type": "url-test", "url": mainURL, "interval": o.URLTestInterval, "tolerance": o.URLTestTolerance, "lazy": true}, mainURL)
		// A group the core finds no node in is given COMPATIBLE, which goes
		// direct: a subscription that failed to come down, or a node that is
		// gone from it, would let a locked group out. REJECT among its members
		// is what it is left with then; with a node that answers, the test
		// picks the node.
		if names, scoped := in.Scopes[r.ID]; !scoped && r.Locked {
			auto = withNodes(auto, "REJECT")
		} else if !scoped {
			auto = withNodes(auto)
		} else if len(names) == 0 {
			auto["proxies"] = []string{"REJECT"} // nothing in range: no way out, not another way out
		} else {
			auto["use"], auto["filter"] = use, exactly(names)
			if r.Locked {
				auto["proxies"] = []string{"REJECT"}
			}
		}
		groups = append(groups, auto)
		members := []string{routes.Auto(r)}
		if order, ok := in.Orders[r.ID]; ok {
			// The interval is the group's own: it has no "use", so the
			// test is of its steps alone, one request each, and only
			// while traffic passes through it.
			backup := expecting(map[string]any{"name": routes.Backup(r), "type": "fallback", "url": mainURL, "interval": min(o.URLTestInterval, BackupInterval), "max-failed-times": BackupMaxFailed, "lazy": true}, mainURL)
			var steps []string
			for i, n := range order {
				step := routes.BackupStep(r, i)
				steps = append(steps, step)
				g := map[string]any{"name": step, "type": "select", "use": []string{providerName(providerOf(n))}, "filter": exactly([]string{n})}
				if r.Locked {
					// A step whose node is gone would be COMPATIBLE, which
					// goes direct and passes the fallback's test. A select
					// would take REJECT first; a test takes the node.
					g["type"], g["url"], g["interval"], g["lazy"], g["proxies"] = "url-test", mainURL, o.URLTestInterval, true, []string{"REJECT"}
					expecting(g, mainURL)
				}
				groups = append(groups, g)
			}
			if len(steps) == 0 {
				steps = []string{"REJECT"}
			}
			backup["proxies"] = steps
			groups = append(groups, backup)
			members = append(members, routes.Backup(r))
		}
		groups = append(groups, withNodes(map[string]any{"name": routes.Group(r), "type": "select"}, members...))
	}
	sets := map[string]any{}
	for _, s := range in.RuleSets {
		sets[routes.RuleSetProvider(s.ID)] = map[string]any{"type": "file", "behavior": s.Behavior, "format": "yaml", "path": s.Path}
	}
	given := maps.Clone(sets)
	if in.Below != nil {
		for name, p := range in.Below.RuleProviders {
			if _, taken := given[name]; taken {
				return nil, nil, fmt.Errorf(i18n.T("「%s」这个名字是 Bowel 自己用的", "The name %s is Bowel's own"), name)
			}
			given[name] = p
		}
	}
	if len(given) > 0 {
		cfg["rule-providers"] = given
	}
	// With the exit lock, rule mode's list is kept outside it too, and while
	// takeover is off (guard): a group that isn't locked sends its traffic
	// where the mode (or, off, no bowel) would, and a locked one's rules keep
	// their place, so that a group above it still comes first.
	guard := in.guarding()
	lockMode := in.locks() && (guard || in.Mode != "rule")
	other := modeTarget(in.Mode)
	if guard {
		other = "DIRECT"
	}
	// A rule of the user's inside a developer network goes before the
	// network's own, which go before every route group's: the interface
	// shows both at the top of the list.
	var mine, rest []string
	// The lines are taken group by group (Lines of one group is its part of
	// the list), for the devices with a route of their own: their rules go
	// in before the first group that holds for every device (heldFor), and
	// the held groups' lines further down are repeated for them there.
	devAt, held := -1, []heldLine{}
	for _, r := range routes.Listed(in.Routes) {
		if devAt < 0 && !heldFor(in.Routes, r.ID) {
			devAt = len(rest)
		}
		for _, l := range routes.Lines([]routes.Route{r}, in.UserRules) {
			if _, ok := sets[routes.RuleSetProvider(l.Set)]; l.Set != "" && !ok {
				continue
			}
			target, ok := exitOf(in.Routes, l.Route, guard)
			if !ok {
				continue
			}
			locked := isLocked(in.Routes, l.Route)
			if lockMode && !locked {
				target = other
			}
			var lines []string
			quic := blocksQUIC(in.Routes, l.Route, target)
			if quic {
				if block, ok := quicBlock(l.Core()); ok {
					lines = append(lines, block)
					in.Refused.add(block, Refusal{l.Route, WhyQUIC})
				}
			}
			lines = append(lines, withTarget(l.Core(), target))
			in.Refused.add(lines[len(lines)-1], refusedWhy(in.Routes, l.Route, guard))
			if locked && target != "REJECT" {
				if hold, ok := udpHold(l.Core()); ok {
					lines = append(lines, hold)
					in.Refused.add(hold, Refusal{l.Route, WhyUDP})
				}
			}
			if l.Mine && dev.Covers(l.Text) {
				mine = append(mine, lines...)
				continue
			}
			rest = append(rest, lines...)
			if devAt >= 0 && heldFor(in.Routes, r.ID) {
				held = append(held, heldLine{l, target, locked && target != "REJECT", quic})
			}
		}
	}
	if devAt < 0 {
		devAt = len(rest)
	}
	if !lockMode && in.Mode == "rule" { // the app gives devices only while the gateway is in effect
		top, section := deviceRules(in, held, guard)
		mine = append(top, mine...)
		rest = slices.Concat(rest[:devAt], section, rest[devAt:])
	}
	stun := stunLines(in, o)
	for _, line := range stun {
		in.Refused.add(line, Refusal{"", WhySTUN})
	}
	match := routes.Group(def)
	if def.Direct {
		match = "DIRECT"
	}
	if in.Below != nil {
		rest = append(rest, in.Below.Rules...) // and what they leave is the default route's
	}
	if !lockMode && blocksQUIC(in.Routes, def.ID, match) {
		rest = append(rest, quicLine)
		in.Refused.add(quicLine, Refusal{def.ID, WhyQUIC})
	}
	if lockMode {
		return groups, slices.Concat(mine, ownRules(dev), stun, rest, []string{"MATCH," + other}), nil
	}
	return groups, rulesFor(in.Mode, dev, mine, slices.Concat(stun, rest), match), nil
}

// stunPorts are the ports STUN servers listen on: the standard ones (RFC
// 8489: 3478, and 5349 over TLS/DTLS) and Google's, which browsers and
// many apps use by default.
var stunPorts = []string{"3478", "5349", "19302-19309"}

// stunDomains match the names STUN servers go by: a label "stun",
// "stun1", "stun2"… followed by the rest of a name, as in
// stun.l.google.com, stun1.l.google.com, stun.cloudflare.com and
// global.stun.twilio.com. Two patterns, the name's first label and a later
// one, with no parentheses, which a logic rule can't hold.
var stunDomains = []string{`^stun[0-9]*\.`, `\.stun[0-9]*\.`}

// lanSources stand for the LAN when the gateway's own network is unknown
// (Input.GatewayLAN): the ranges a device on a LAN sends from.
var lanSources = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}

// blocksSTUN says whether the switch is in effect: under TUN, which brings
// browsers' UDP to the rules, and in rule mode alone. In direct mode a
// page leaves by this machine's address anyway, which is what STUN would
// find; in global mode STUN leaves by the same exit as the page. Only rule
// mode can send the two different ways.
func blocksSTUN(in Input, o Options) bool {
	return o.BlockSTUN && in.Tun && in.Mode == "rule"
}

// stunLines are the lines that refuse STUN, or none when the switch is
// not in effect (blocksSTUN). They go after the way to this machine's own
// networks (ownRules: the LAN, the tailnet) and before every route group's
// rules, so that a STUN server under a site's name (stun.l.google.com
// under google.com) is refused before that site's rule takes it. The lines
// themselves also pass over private names and addresses and the tailnet's,
// so that with those networks' rules turned off a STUN or TURN server on
// the LAN (coturn, Jitsi) still answers. Both a server's name and its
// ports are refused for UDP alone, which is what WebRTC's STUN uses, so
// that TCP to them (TURN over TCP, a site on the same name) still goes by
// the rules. With the gateway on, the lines hold for this machine's own
// traffic alone, by leaving out what comes from the LAN it serves: 3478 is
// also where game consoles test their NAT type.
func stunLines(in Input, o Options) []string {
	if !blocksSTUN(in, o) {
		return nil
	}
	var notFrom string
	if in.Gateway {
		if in.GatewayLAN.IsValid() {
			notFrom = ",(NOT,((SRC-IP-CIDR," + in.GatewayLAN.Masked().String() + ")))"
		} else {
			var lan []string
			for _, src := range lanSources {
				lan = append(lan, "(SRC-IP-CIDR,"+src+")")
			}
			notFrom = ",(NOT,((OR,(" + strings.Join(lan, ",") + "))))"
		}
	}
	var rules []string
	for _, d := range stunDomains {
		rules = append(rules, "AND,((NETWORK,UDP),(DOMAIN-REGEX,"+d+"),(NOT,((GEOSITE,private)))"+notFrom+"),REJECT")
	}
	for _, port := range stunPorts {
		rules = append(rules, "AND,((NETWORK,UDP),(DST-PORT,"+port+"),(NOT,((OR,((GEOIP,private),(IP-CIDR,"+tailnetRange+")))))"+notFrom+"),REJECT")
	}
	return rules
}

// tailnetRange is where Tailscale gives its nodes their addresses.
const tailnetRange = "100.64.0.0/10"

// withoutSTUNFilter is the fake-ip filter without the default entry that
// keeps STUN servers' names out of fake-ip. With that entry their real
// addresses come back, and a connection to one reaches the core as an
// address alone, which the name rule can't match; without it the core
// knows the name and refuses it. With the gateway on the entry stays: the
// LAN's devices ask the same resolver, and a console's NAT test wants
// STUN servers' real addresses. The port lines still refuse this
// machine's own STUN then.
func withoutSTUNFilter(filter []string) []string {
	return slices.DeleteFunc(slices.Clone(filter), func(f string) bool { return f == "+.stun.*.*" })
}

// modeTarget is where a mode other than rule sends everything.
func modeTarget(mode string) string {
	if mode == "global" {
		return "GLOBAL"
	}
	return "DIRECT"
}

// ownRules are the developer networks' rules, with their targets.
func ownRules(dev devnet.Overlay) []string {
	var own []string
	for _, r := range dev.Rules {
		own = append(own, withTarget(r.Text, r.Target))
	}
	return own
}

// ipv6Leaks says whether IPv6 the TUN doesn't take gets out around it.
// Android's VPN refuses a family it was given no address or route of
// (VpnService.Builder.allowFamily), and bowel's gives it IPv4 alone.
var ipv6Leaks = runtime.GOOS != "android"

// strictBlocksIPv6 says whether strict-route refuses all IPv6 while the TUN
// has no IPv6 address. On Windows sing-tun does it with a firewall rule that
// makes no exception for loopback: TCP to ::1 fails with 10013, and with it
// programs that only talk to themselves there, as VMware Horizon does. With
// an address there is no such rule.
var strictBlocksIPv6 = runtime.GOOS == "windows"

// gatewayFakeIPOnly says whether TUN takes only the fake IPs while the
// gateway is on. On Windows the LAN's adapter must forward for the
// gateway (Windows forwards only what arrives on an adapter that
// forwards), and an adapter that forwards sends what this machine's own
// programs send by the route table alone: the adapter the core binds its
// connections to (IP_UNICAST_IF, or its address) no longer counts. With
// TUN's routes taking the whole internet, the core's own connections, to
// its nodes, its resolvers and DIRECT, would come back into TUN, which
// refuses them as a loop, and nothing would get out. The fake IPs are
// what the devices are given (the gateway answers their queries with
// them) and nothing the core dials is one, so with TUN taking those alone
// the devices' traffic goes to the core and the core's own goes out by
// the LAN. A connection to an address no query gave goes on to the
// router, as without the gateway.
var gatewayFakeIPOnly = runtime.GOOS == "windows"

// gatewayDNSOnLAN says whether the gateway's resolver listens on the LAN
// address rather than on every address. On Windows, Internet Connection
// Sharing's resolver (which WSL, Hyper-V and the mobile hotspot start)
// may already hold 0.0.0.0:53; the core can bind beside it, but on :: or
// 0.0.0.0 the queries the devices send go to Sharing's, which refuses
// them. A socket bound to the address itself takes them first. This
// machine's own queries reach the core through TUN's DNS hijack whatever
// it listens on.
var gatewayDNSOnLAN = runtime.GOOS == "windows"

// gatewayDNSListen is where the gateway's resolver listens.
func gatewayDNSListen(lan netip.Addr) string {
	if gatewayDNSOnLAN && lan.Is4() {
		return netip.AddrPortFrom(lan, 53).String()
	}
	return "0.0.0.0:53"
}

// fakeIPPrefix is the network of the fake IPs as a route; the setting is
// the first address and the prefix ("198.18.0.1/16").
func fakeIPPrefix(r string) string {
	if p, err := netip.ParsePrefix(r); err == nil {
		return p.Masked().String()
	}
	return "198.18.0.0/16"
}

// isLocked says whether route id has the exit lock.
func isLocked(all []routes.Route, id string) bool {
	return slices.ContainsFunc(all, func(r routes.Route) bool { return r.ID == id && r.Locked })
}

// udpHold is the line that goes right after a locked group's rule, so
// that its UDP leaves by the node or not at all. The core passes over a
// rule whose group can't carry UDP, its node having none, and tries the
// next: QUIC or a call would then take another group's rule, or MATCH,
// and go out by another node or by none. This refuses it instead, and
// QUIC falls back to TCP, which the node carries. TCP fails its first
// condition at once. False for a rule it can't be written for.
func udpHold(rule string) (string, bool) {
	// A rule for ports held to a network is a logic rule already, which
	// logicSafe can't take: TCP's has no UDP to hold, UDP's is held by
	// its ports.
	if network, ports, ok := routes.PortRule(rule); ok && network != "" {
		if network == "tcp" {
			return "", false
		}
		rule = "DST-PORT," + ports
	}
	sub, ok := logicSafe(rule)
	if !ok {
		return "", false
	}
	return "AND,((NETWORK,UDP),(" + sub + ")),REJECT", true
}

// quicPort is the port QUIC goes to as browsers and most apps send it:
// HTTP/3's. QUIC on another port is not told from other UDP.
const quicPort = "443"

// quicBlock is the line that goes right before a rule of a group that
// refuses its QUIC (Route.BlocksQUIC): the rule's UDP 443 is refused
// before the rule takes it, and the site falls back to TCP, which the rule
// sends by the group's node. The exit lock's hold (udpHold) still goes
// after the rule: this one is the group's QUIC, that one the UDP its node
// can't carry. False for a rule it can't be written for: one of TCP alone
// has no QUIC, and a value logicSafe can't write is left unwrapped. Every
// kind a group holds (domains, keywords, GeoSite, addresses, GeoIP, apps,
// ports, rule sets) can be: TestQUICBlockAccepted has the core take them.
func quicBlock(rule string) (string, bool) {
	if network, ports, ok := routes.PortRule(rule); ok && network != "" {
		if network == "tcp" {
			return "", false
		}
		rule = "DST-PORT," + ports
	}
	sub, ok := logicSafe(rule)
	if !ok {
		return "", false
	}
	return "AND,((NETWORK,UDP),(DST-PORT," + quicPort + "),(" + sub + ")),REJECT", true
}

// quicLine is the line that refuses the default route's QUIC, before
// MATCH, which has no rule of its own to wrap.
const quicLine = "AND,((NETWORK,UDP),(DST-PORT," + quicPort + ")),REJECT"

// blocksQUIC says whether route id's QUIC is refused where its rules send
// it to target: by its group alone. A rule sent elsewhere (REJECT, DIRECT,
// where a mode or a lock send everything) is the group's no longer.
func blocksQUIC(all []routes.Route, id, target string) bool {
	for _, r := range all {
		if r.ID == id {
			return r.BlocksQUIC() && target == routes.Group(r)
		}
	}
	return false
}

// logicSafe is rule as it can stand inside a logic rule, which the core
// cuts up at its parentheses. A value with a parenthesis in it, as an
// app's name or a keyword can have, is written as the same match by a
// regular expression, with each character but letters and digits by its
// code. Domains, addresses and rule sets never have one.
func logicSafe(rule string) (string, bool) {
	if !strings.ContainsAny(rule, "()") {
		return rule, true
	}
	kind, value, _ := strings.Cut(rule, ",")
	switch kind {
	case "PROCESS-NAME":
		return "PROCESS-NAME-REGEX,^" + quoteRegex(value) + "$", true
	case "PROCESS-PATH-WILDCARD":
		parts := strings.Split(value, "*")
		for i, part := range parts {
			parts[i] = strings.ReplaceAll(quoteRegex(part), `\x3f`, ".")
		}
		return "PROCESS-PATH-REGEX,^" + strings.Join(parts, ".*") + "$", true
	case "DOMAIN-KEYWORD":
		return "DOMAIN-REGEX," + quoteRegex(value), true
	case "DOMAIN":
		return "DOMAIN-REGEX,^" + quoteRegex(value) + "$", true
	}
	return "", false
}

// quoteRegex is s as a regular expression that matches it alone: every
// ASCII character but a letter or a digit by its code, so that none is
// a parenthesis, a comma or anything else the core or the expression
// would read. The core's expressions ignore case, as its names do.
func quoteRegex(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c < 0x80 && !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9') {
			fmt.Fprintf(&b, `\x%02x`, c)
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// exitOf is what the core sends route id's traffic to: the route's group,
// or DIRECT or REJECT for a route that has none. A locked route's is
// REJECT where it has no node to go by: while guard says takeover is off,
// and when it goes direct by choice. False if there is no such route.
func exitOf(all []routes.Route, id string, guard bool) (string, bool) {
	for _, r := range all {
		if r.ID != id {
			continue
		}
		switch {
		case r.Locked && (guard || r.Direct):
			return "REJECT", true
		case r.Reject:
			return "REJECT", true
		case r.OwnExit(): // DIRECT, by its own group
		case r.Follows(): // the default route's way, by its own group
		case r.Direct:
			return "DIRECT", true
		}
		return routes.Group(r), true
	}
	return "", false
}

// ExtraPortListener is the name of the listener of an extra port.
func ExtraPortListener(port int) string { return fmt.Sprintf("bowel-port-%d", port) }

// TsnetStateDir is where the core keeps a tsnet node's state, under its
// own folder: the core refuses a path outside it.
const TsnetStateDir = "tailscale"

// tsnetProxy is the core's node of a tailnet.
func tsnetProxy(name string, t devnet.Tsnet) map[string]any {
	dir := TsnetStateDir
	if t.StateDir != "" {
		dir = t.StateDir
	}
	p := map[string]any{"name": name, "type": "tailscale", "state-dir": dir, "udp": true}
	if t.Hostname != "" {
		p["hostname"] = t.Hostname
	}
	if t.AuthKey != "" {
		p["auth-key"] = t.AuthKey
	}
	if t.ControlURL != "" {
		p["control-url"] = t.ControlURL
	}
	if t.AcceptRoutes {
		p["accept-routes"] = true
	}
	return p
}

// rulesFor is the rule list. Outside rule mode the core would ignore the
// list and send everything one way, so the mode becomes the list's last
// line and the routes' rules are left out: the way to this machine's own
// networks stays, and all else goes as the mode says.
func rulesFor(mode string, dev devnet.Overlay, mine, rest []string, def string) []string {
	own := ownRules(dev)
	switch {
	case dev.Empty() || mode == "rule":
		return slices.Concat(mine, own, rest, []string{"MATCH," + def})
	case mode == "global":
		return append(own, "MATCH,GLOBAL")
	}
	return append(own, "MATCH,DIRECT")
}

// dnsPolicy is the user's "pattern=server" entries, and those of dev for
// the patterns the user says nothing about.
func dnsPolicy(user []string, dev []devnet.Policy) map[string][]string {
	policy := map[string][]string{}
	for _, p := range user {
		if k, v, ok := Pair(p); ok {
			policy[k] = append(policy[k], v)
		}
	}
	mine := maps.Clone(policy)
	for _, p := range dev {
		if _, ok := mine[p.Pattern]; !ok {
			policy[p.Pattern] = append(policy[p.Pattern], p.Server)
		}
	}
	return policy
}

// addAbsent adds to policy the patterns of more it has no servers for.
func addAbsent(policy, more map[string][]string) {
	for k, v := range more {
		if _, ok := policy[k]; !ok {
			policy[k] = v
		}
	}
}

// lockedDNS is the nameserver-policy that asks a locked group's names of
// DNS servers by the group, through its node: the user's fallback servers,
// those for names abroad, or else LockedNameservers. Not the core's own
// nameservers, which are for this country's names: asked from abroad they
// answer slowly, fail, or answer for the wrong place (#349). The core
// answers an app's A and AAAA questions itself under fake-ip, but asks
// upstream the others (the HTTPS records browsers want, TXT) and, in other
// modes, all of them: from this machine's address, to servers it can see,
// for names that are to leave by the node alone. Through the group they
// leave by the node, or, with none to go by, not at all.
//
// Only rules that name domains have a pattern: suffixes, whole names,
// GeoSite lists, rule sets of domains. A keyword has none in the policy,
// nor has an app: its questions go as before. A group whose name the core
// would read as a server's options (& or =) gets none either.
func lockedDNS(in Input, o Options) map[string][]string {
	if !in.locks() || in.guarding() {
		return nil
	}
	servers := proxiable(o.Fallback)
	if len(servers) == 0 {
		servers = LockedNameservers
	}
	behavior := map[string]string{}
	for _, s := range in.RuleSets {
		behavior[s.ID] = s.Behavior
	}
	out := map[string][]string{}
	for _, l := range routes.Lines(in.Routes, in.UserRules) {
		i := slices.IndexFunc(in.Routes, func(r routes.Route) bool { return r.ID == l.Route })
		if i < 0 || !in.Routes[i].Locked || in.Routes[i].Direct {
			continue
		}
		group := routes.Group(in.Routes[i])
		key := policyPattern(l, behavior)
		if _, taken := out[key]; key == "" || taken || strings.ContainsAny(group, "&=") {
			continue
		}
		via := make([]string, len(servers))
		for j, s := range servers {
			// The core reads the part after # as the proxy, unescaped,
			// and an IPv6 server before it only in brackets.
			via[j] = devnet.CoreServer(s) + "#" + strings.ReplaceAll(group, "%", "%25")
		}
		out[key] = via
	}
	return out
}

// policyPattern is the nameserver-policy pattern of the names a rule line
// matches, or "" when it matches none the policy can say.
func policyPattern(l routes.Line, behavior map[string]string) string {
	if l.Set != "" {
		// A rule set's file that isn't there is left out of the rules, and
		// the core refuses one of addresses as a policy.
		if b, ok := behavior[l.Set]; !ok || b == "ipcidr" {
			return ""
		}
		return "rule-set:" + routes.RuleSetProvider(l.Set)
	}
	kind, rest, _ := strings.Cut(l.Text, ",")
	value, _, _ := strings.Cut(rest, ",")
	switch kind {
	case "DOMAIN-SUFFIX":
		return "+." + value
	case "DOMAIN":
		return value
	case "GEOSITE":
		return "geosite:" + value
	}
	return ""
}

// proxiable are the servers of list that can be asked through a proxy:
// not the system's, nor DHCP's, nor a tailnet's, nor one the user already
// sends by a proxy of its own.
func proxiable(list []string) []string {
	var out []string
	for _, s := range list {
		scheme, _, found := strings.Cut(strings.ToLower(s), "://")
		if s == "system" || strings.Contains(s, "#") || found && !slices.Contains([]string{"udp", "tcp", "tls", "https", "quic"}, scheme) {
			continue
		}
		out = append(out, s)
	}
	return out
}
