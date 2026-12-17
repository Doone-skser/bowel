package devnet

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/netip"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/netif"
	"github.com/oboo/moho/internal/nowindow"
)

// Env is what this machine's networks look like now.
type Env struct {
	Tailscale Tailscale  `json:"tailscale"`
	VPNs      []Tunnel   `json:"vpns,omitempty"`
	Resolvers []Resolver `json:"resolvers,omitempty"`
	// DefaultDNS are the servers the system asks about every name no
	// resolver of its own claims: on macOS the primary service's, on Linux
	// without systemd-resolved those of /etc/resolv.conf. Under TUN the
	// core only answers in their place if they route into the TUN device.
	DefaultDNS []string `json:"defaultDns,omitempty"`
	// LocalDNS are the network's own servers while bowel has the system's
	// set to its placeholder (sysdns): the app fills it in, for the names
	// that are the system's to resolve.
	LocalDNS []string `json:"localDns,omitempty"`
	// DefaultTunnels are the tunnels that hold the default route, Tailscale
	// aside: a proxy's TUN, this one's included while it is on.
	DefaultTunnels []string `json:"defaultTunnels,omitempty"`
	// PrimaryIface is the physical interface that holds the default route.
	PrimaryIface string `json:"primaryIface,omitempty"`
	// IPv6 is what automatic IPv6 found; zero unless the setting is Auto.
	IPv6 IPv6State `json:"ipv6"`
}

// Tailscale is its state. Iface is "" unless it is up.
type Tailscale struct {
	Installed bool   `json:"installed"`
	State     string `json:"state,omitempty"` // Running, Stopped, NeedsLogin…
	Iface     string `json:"iface,omitempty"`
	Tailnet   string `json:"tailnet,omitempty"`
	Suffix    string `json:"suffix,omitempty"` // MagicDNS's, Headscale's own domain too
	MagicDNS  bool   `json:"magicDns,omitempty"`
	// AcceptDNS is whether the local Tailscale client has "Use Tailscale DNS"
	// (--accept-dns) enabled, which takes over macOS system DNS.
	AcceptDNS bool `json:"acceptDns,omitempty"`
	// DNSKnown is whether `tailscale dns status` reported the local DNS state.
	DNSKnown bool `json:"dnsKnown,omitempty"`
	// SplitDNS are the Split DNS routes configured by the control server
	// (from `tailscale dns status`), available even with --accept-dns=false.
	SplitDNS []SplitDNS     `json:"splitDns,omitempty"`
	Self     []netip.Addr   `json:"self,omitempty"`
	Peers    []Peer         `json:"peers,omitempty"`
	ExitNode string         `json:"exitNode,omitempty"` // the peer traffic leaves by
	Subnets  []netip.Prefix `json:"subnets,omitempty"`  // routes of other networks through it
	// Shadowed: the system sends the tailnet's addresses somewhere else,
	// as a proxy that excludes CGNAT by the physical gateway makes it do.
	Shadowed bool `json:"shadowed,omitempty"`
}

// SplitDNS is a domain whose lookups Tailscale's control server routes to
// dedicated nameservers.
type SplitDNS struct {
	Domain  string   `json:"domain"`
	Servers []string `json:"servers"`
}

// Peer is another machine on the tailnet.
type Peer struct {
	Name string       `json:"name"` // the short one
	FQDN string       `json:"fqdn,omitempty"`
	IPs  []netip.Addr `json:"ips"`
}

// Tunnel is a VPN's interface and the networks routed through it.
type Tunnel struct {
	Iface    string         `json:"iface"`
	Kind     string         `json:"kind"` // zerotier, wireguard, ppp, vpn
	Prefixes []netip.Prefix `json:"prefixes"`
}

// Resolver is a domain the system asks its own servers about.
type Resolver struct {
	Domain  string   `json:"domain"`
	Servers []string `json:"servers"` // host or host:port
	Iface   string   `json:"iface,omitempty"`
}

// Detector reads the machine. Tailscale's CLI starts a whole app bundle, so
// it is asked only when a tailnet address comes or goes, or a while on.
type Detector struct {
	mu     sync.Mutex
	ts     Tailscale
	tunnel string
	dnsSig string
	at     time.Time
}

// tailscaleEvery is how old what the CLI said may be: peers come and go
// without any interface changing.
const tailscaleEvery = 2 * time.Minute

// Detect reads what it can. What cannot be read is left out: a machine it
// knows nothing about gets just the catalog. timed lets what Tailscale's CLI
// said be renewed every tailscaleEvery, for when something wants its peers:
// otherwise it is asked only when a tailnet address comes or goes.
func (d *Detector) Detect(ctx context.Context, timed bool) Env {
	d.mu.Lock()
	defer d.mu.Unlock()
	tunnel, _ := cgnatTunnel()
	routes, resolvers, defaultDNS := osDetect(ctx)
	sig := dnsSignature(defaultDNS, resolvers)
	bin := tailscaleBin()
	if tunnel == "" && opensApp(bin) {
		// No tailnet address and the CLI is the Mac app: asking would
		// bring up its menu bar icon for little. Any other CLI is still
		// asked, so a logged-out Tailscale, or a tailnet off 100.64/10,
		// is still told apart.
		d.ts, d.tunnel, d.dnsSig, d.at = Tailscale{Installed: bin != ""}, "", sig, time.Now()
	} else if askTailscale(d.at.IsZero() || tunnel != d.tunnel || (tunnel != "" && sig != d.dnsSig), time.Since(d.at), timed && !opensApp(bin)) {
		d.ts, d.tunnel, d.dnsSig, d.at = detectTailscale(ctx, bin), tunnel, sig, time.Now()
	}
	e := Env{Tailscale: d.ts, Resolvers: resolvers, DefaultDNS: defaultDNS}
	if e.Tailscale.Iface == "" {
		e.Tailscale = tailscaleByInterface(e.Tailscale, tunnel, resolvers)
	}
	e.applyRoutes(routes)
	return e
}

func dnsSignature(defaultDNS []string, resolvers []Resolver) string {
	var b strings.Builder
	b.WriteString(strings.Join(defaultDNS, ","))
	for _, r := range resolvers {
		b.WriteByte('|')
		b.WriteString(r.Domain)
		b.WriteByte('=')
		b.WriteString(strings.Join(r.Servers, ","))
		b.WriteByte('@')
		b.WriteString(r.Iface)
	}
	return b.String()
}

// askTailscale says whether to run its CLI: when the tailnet address came,
// went or changed, or, timed, when what it said is old.
func askTailscale(changed bool, age time.Duration, timed bool) bool {
	return changed || timed && age > tailscaleEvery
}

// Detected says whether anything beyond the catalog was found to act on.
func (e Env) Detected() bool {
	return e.Tailscale.Iface != "" || len(e.VPNs) > 0 || len(e.Resolvers) > 0
}

// ---- Tailscale ----

// tailscaleBins are where its CLI is, as an app opened from Finder has
// little of the shell's PATH.
var tailscaleBins = []string{
	"tailscale", "/usr/local/bin/tailscale", "/opt/homebrew/bin/tailscale", "/usr/bin/tailscale", "/usr/sbin/tailscale",
	"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	`C:\Program Files\Tailscale\tailscale.exe`,
}

// tailscaleBin is its CLI's path, "" if there is none. Looking runs nothing.
func tailscaleBin() string {
	for _, bin := range tailscaleBins {
		if path, err := exec.LookPath(bin); err == nil {
			return path
		}
	}
	return ""
}

// opensApp says whether running bin starts the Mac app: the Standalone and
// App Store builds' CLI is the app itself, or a link to it, and its icon
// comes up in the menu bar while it answers.
func opensApp(bin string) bool {
	if bin == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	return strings.Contains(filepath.ToSlash(bin), ".app/")
}

func detectTailscale(ctx context.Context, path string) Tailscale {
	if path != "" {
		c, cancel := context.WithTimeout(ctx, 3*time.Second)
		out, err := nowindow.CommandContext(c, path, "status", "--json").Output()
		cancel()
		if err != nil && len(out) == 0 {
			return Tailscale{Installed: true}
		}
		ts := parseStatus(out)
		ts.Installed = true
		if ts.State == "Running" {
			ts.Iface = ifaceOf(ts.Self)
			// --json came with Tailscale 1.96: an older CLI refuses it,
			// and its text is read instead.
			c2, cancel2 := context.WithTimeout(ctx, 3*time.Second)
			dnsOut, _ := nowindow.CommandContext(c2, path, "dns", "status", "--json").Output()
			cancel2()
			if !applyDNSStatusJSON(&ts, dnsOut) {
				c3, cancel3 := context.WithTimeout(ctx, 3*time.Second)
				text, _ := nowindow.CommandContext(c3, path, "dns", "status").Output()
				cancel3()
				if len(text) > 0 {
					applyDNSStatus(&ts, string(text))
				}
			}
		}
		return ts
	}
	return Tailscale{}
}

// applyDNSStatusJSON reads `tailscale dns status --json` into ts, as
// applyDNSStatus does its text, and says whether it was JSON at all.
func applyDNSStatusJSON(ts *Tailscale, data []byte) bool {
	var st struct {
		TailscaleDNS   bool
		CurrentTailnet *struct {
			MagicDNSEnabled bool
			MagicDNSSuffix  string
		}
		SplitDNSRoutes map[string][]struct {
			Addr string
		}
	}
	if json.Unmarshal(data, &st) != nil {
		return false
	}
	ts.AcceptDNS, ts.DNSKnown = st.TailscaleDNS, true
	if t := st.CurrentTailnet; t != nil {
		ts.MagicDNS = t.MagicDNSEnabled
		if t.MagicDNSEnabled && ts.Suffix == "" {
			ts.Suffix = cleanDomain(t.MagicDNSSuffix)
		}
	}
	byDomain := map[string][]string{}
	for _, dom := range slices.Sorted(maps.Keys(st.SplitDNSRoutes)) {
		d := cleanDomain(dom)
		if d == "" {
			continue
		}
		for _, r := range st.SplitDNSRoutes[dom] {
			s := strings.TrimSpace(r.Addr)
			if s == "" || proxyDNS(s) || slices.Contains(byDomain[d], s) {
				continue
			}
			byDomain[d] = append(byDomain[d], s)
		}
	}
	setSplitDNS(ts, byDomain)
	return true
}

// applyDNSStatus reads `tailscale dns status` into ts, picking up Split DNS
// routes even when the local client has --accept-dns=false and does not write
// them into the OS resolver configuration.
func applyDNSStatus(ts *Tailscale, text string) {
	inSplit := false
	byDomain := map[string][]string{}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if inSplit {
			if line == "" || strings.HasPrefix(line, "===") || (!strings.HasPrefix(line, "-") && strings.HasSuffix(line, ":")) {
				inSplit = false
			} else if strings.HasPrefix(line, "-") {
				entry := strings.TrimSpace(strings.TrimPrefix(line, "-"))
				if dom, rhs, ok := strings.Cut(entry, "->"); ok {
					if d := cleanDomain(dom); d != "" {
						for _, s := range strings.FieldsFunc(rhs, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
							s = strings.TrimSpace(s)
							if s == "" || proxyDNS(s) || slices.Contains(byDomain[d], s) {
								continue
							}
							byDomain[d] = append(byDomain[d], s)
						}
					}
				}
				continue
			} else {
				continue
			}
		}
		switch {
		case strings.HasPrefix(line, "Tailscale DNS:"):
			rest := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "Tailscale DNS:")))
			switch {
			case strings.HasPrefix(rest, "enabled"):
				ts.AcceptDNS, ts.DNSKnown = true, true
			case strings.HasPrefix(rest, "disabled"):
				ts.AcceptDNS, ts.DNSKnown = false, true
			}
		case strings.HasPrefix(line, "MagicDNS:"):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "MagicDNS:"))
			lower := strings.ToLower(rest)
			if strings.HasPrefix(lower, "enabled") {
				ts.MagicDNS = true
				if ts.Suffix == "" {
					if _, after, ok := strings.Cut(rest, "suffix ="); ok {
						if suf, _, ok := strings.Cut(after, ")"); ok {
							ts.Suffix = cleanDomain(suf)
						}
					}
				}
			} else if strings.HasPrefix(lower, "disabled") {
				ts.MagicDNS = false
			}
		case line == "Split DNS Routes:":
			inSplit = true
		}
	}
	setSplitDNS(ts, byDomain)
}

// setSplitDNS puts the Split DNS routes by domain into ts, in order.
func setSplitDNS(ts *Tailscale, byDomain map[string][]string) {
	if len(byDomain) > 0 {
		routes := make([]SplitDNS, 0, len(byDomain))
		for d, ss := range byDomain {
			if len(ss) > 0 {
				routes = append(routes, SplitDNS{Domain: d, Servers: ss})
			}
		}
		slices.SortFunc(routes, func(a, b SplitDNS) int { return strings.Compare(a.Domain, b.Domain) })
		ts.SplitDNS = routes
	}
}

// parseStatus reads `tailscale status --json`.
func parseStatus(data []byte) Tailscale {
	type peer struct {
		DNSName      string
		HostName     string
		TailscaleIPs []netip.Addr
		ExitNode     bool
		ShareeNode   bool
	}
	var st struct {
		BackendState   string
		TailscaleIPs   []netip.Addr
		MagicDNSSuffix string
		CurrentTailnet *struct {
			Name            string
			MagicDNSSuffix  string
			MagicDNSEnabled bool
		}
		Peer map[string]peer
	}
	var ts Tailscale
	if json.Unmarshal(data, &st) != nil {
		return ts
	}
	ts.State, ts.Self, ts.Suffix = st.BackendState, st.TailscaleIPs, st.MagicDNSSuffix
	if t := st.CurrentTailnet; t != nil {
		ts.Tailnet, ts.MagicDNS = t.Name, t.MagicDNSEnabled
		if t.MagicDNSSuffix != "" {
			ts.Suffix = t.MagicDNSSuffix
		}
	}
	ts.Suffix = strings.TrimSuffix(ts.Suffix, ".")
	if ts.State != "Running" {
		return ts // what it says of its peers is from before it stopped
	}
	for _, p := range st.Peer {
		if p.ShareeNode && p.DNSName == "" {
			// Funnel's ingress relays: a score of nameless nodes, all
			// called funnel-ingress-node, that nobody reaches (#420).
			continue
		}
		fqdn := strings.TrimSuffix(p.DNSName, ".")
		name, _, _ := strings.Cut(fqdn, ".")
		if name == "" {
			name = strings.ToLower(p.HostName)
		}
		if p.ExitNode {
			ts.ExitNode = name
		}
		if name != "" && len(p.TailscaleIPs) > 0 {
			ips := slices.Clone(p.TailscaleIPs)
			slices.SortFunc(ips, netip.Addr.Compare)
			ts.Peers = append(ts.Peers, Peer{Name: name, FQDN: fqdn, IPs: ips})
		}
	}
	// Peer is a map: the order must not depend on it, or the overlay, and
	// with it the core's config, changes each time it is read.
	slices.SortFunc(ts.Peers, func(a, b Peer) int {
		return cmp.Or(strings.Compare(a.FQDN, b.FQDN), strings.Compare(a.Name, b.Name),
			slices.CompareFunc(a.IPs, b.IPs, netip.Addr.Compare))
	})
	return ts
}

// ifaceOf is the interface that holds one of addrs.
func ifaceOf(addrs []netip.Addr) string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifs {
		as, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range as {
			p, err := netip.ParsePrefix(a.String())
			if err == nil && slices.Contains(addrs, p.Addr().Unmap()) {
				return ifc.Name
			}
		}
	}
	return ""
}

// magicResolver is the address Tailscale answers DNS on.
const magicResolver = "100.100.100.100"

// tailscaleByInterface recognises Tailscale without its CLI: a tunnel with
// a CGNAT address, and the system asking its magic address.
func tailscaleByInterface(ts Tailscale, tunnel string, rs []Resolver) Tailscale {
	if tunnel == "" || (ts.State != "" && ts.State != "Running") {
		return ts // there is none, or it says it's off
	}
	if slices.ContainsFunc(rs, func(r Resolver) bool { return slices.Contains(r.Servers, magicResolver) }) {
		ts.Installed, ts.State, ts.Iface, ts.MagicDNS = true, "Running", tunnel, true
	}
	return ts
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func cgnatTunnel() (string, bool) {
	ifs, err := net.Interfaces()
	if err != nil {
		return "", false
	}
	for _, ifc := range ifs {
		if !isTunnel(ifc.Name) {
			continue
		}
		as, _ := ifc.Addrs()
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil && cgnat.Contains(p.Addr().Unmap()) {
				return ifc.Name, true
			}
		}
	}
	return "", false
}

// ---- Routes ----

// Route is a line of the routing table.
type Route struct {
	Prefix  netip.Prefix // zero for default
	Default bool
	Iface   string
}

// isTunnel says whether an interface is a VPN's: by its name, and where
// names are free (Linux, Windows) by what the system says it is. bridge
// and en interfaces are not: the core's DIRECT already reaches their
// networks.
func isTunnel(name string) bool {
	return tunnelName(name) || netif.Tunnel(name)
}

func tunnelName(name string) bool {
	for _, p := range []string{"utun", "ppp", "ipsec", "tun", "tap", "wg", "zt", "feth", "gpd", "nordlynx", "tailscale"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// fromSystem turns the system's routes into the ones read here, the
// default route traffic takes first: applyRoutes takes the first that is
// off a tunnel for the primary interface.
func fromSystem(rs []netif.Route) []Route {
	rs = slices.Clone(rs)
	slices.SortStableFunc(rs, func(a, b netif.Route) int {
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		if !a.Default {
			return 0
		}
		if a.Main != b.Main {
			if a.Main {
				return -1
			}
			return 1
		}
		return a.Metric - b.Metric
	})
	out := make([]Route, 0, len(rs))
	for _, r := range rs {
		// An IPv6 default says nothing of where IPv4 leaves, and the
		// primary interface is IPv4's.
		if r.Default && r.Prefix.IsValid() && !r.Prefix.Addr().Is4() {
			continue
		}
		o := Route{Default: r.Default, Iface: r.Iface}
		if !r.Default {
			o.Prefix = r.Prefix
		}
		out = append(out, o)
	}
	return out
}

var resolvedLink = regexp.MustCompile(`^Link \d+ \(([^)]+)\):\s*(.*)$`)

// resolvedLinks reads `resolvectl dns` or `resolvectl domain`: what each
// link has, a long list going on over indented lines.
//
//	Global:
//	Link 2 (enp3s0): 192.168.1.1
//	Link 5 (tailscale0): tail17b34.ts.net ~corp.example
func resolvedLinks(text string) map[string][]string {
	out := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(text, "\n") {
		if m := resolvedLink.FindStringSubmatch(strings.TrimRight(line, " \r")); m != nil {
			cur = m[1]
			out[cur] = append(out[cur], strings.Fields(m[2])...)
		} else if cur != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			out[cur] = append(out[cur], strings.Fields(line)...)
		} else {
			cur = ""
		}
	}
	return out
}

// parseResolved reads systemd-resolved's links into the domains the
// system asks servers of their own about: the routing domains ("~name")
// of any link, and a tunnel's search domains too. The search domain of
// the network the machine is on is not one: its servers are the default.
func parseResolved(dns, domains string, own func(server string) bool, tunnel func(iface string) bool) []Resolver {
	servers := resolvedLinks(dns)
	byLink := resolvedLinks(domains)
	links := make([]string, 0, len(byLink))
	for l := range byLink {
		links = append(links, l)
	}
	slices.Sort(links)
	var out []Resolver
	for _, link := range links {
		var ss []string
		for _, s := range servers[link] {
			s, _, _ = strings.Cut(s, "#") // the name its certificate is for
			if i := strings.Index(s, "%"); i >= 0 && !strings.Contains(s, "]") {
				s = s[:i]
			}
			if s == "" || (own != nil && own(s)) {
				continue
			}
			ss = append(ss, s)
		}
		if len(ss) == 0 {
			continue
		}
		for _, d := range byLink[link] {
			routing := strings.HasPrefix(d, "~")
			d = cleanDomain(strings.TrimPrefix(d, "~"))
			if d == "" || d == "local" || strings.HasSuffix(d, ".arpa") || !(routing || tunnel(link)) {
				continue
			}
			out = append(out, Resolver{Domain: d, Servers: slices.Clone(ss), Iface: link})
		}
	}
	return dedupeResolvers(out)
}

// splitResolvers are the domains Windows sends to servers of their own,
// from one rule of its name resolution policy table or one adapter:
// names as ".corp.example" or "corp.example", servers separated by
// semicolons, commas or spaces.
func splitResolvers(names []string, servers, iface string, own func(server string) bool) []Resolver {
	var ss []string
	for _, s := range strings.FieldsFunc(servers, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		if own != nil && own(s) {
			continue
		}
		ss = append(ss, s)
	}
	if len(ss) == 0 {
		return nil
	}
	var out []Resolver
	for _, n := range names {
		d := cleanDomain(n)
		if d == "" || d == "local" || strings.HasSuffix(d, ".arpa") {
			continue
		}
		out = append(out, Resolver{Domain: d, Servers: slices.Clone(ss), Iface: iface})
	}
	return out
}

func tunnelKind(name string) string {
	switch {
	case strings.HasPrefix(name, "zt"), strings.HasPrefix(name, "feth"):
		return "zerotier"
	case strings.HasPrefix(name, "wg"):
		return "wireguard"
	case strings.HasPrefix(name, "ppp"), strings.HasPrefix(name, "ipsec"):
		return "ppp"
	}
	return "vpn"
}

// parseRoutes reads `netstat -rn`.
func parseRoutes(text string) []Route {
	var out []Route
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[0] == "Destination" {
			continue
		}
		iface := f[3]
		// The I flag scopes a route to one interface: every utun has such
		// a default, and none of them takes anyone's traffic.
		if strings.Contains(f[3], "#") || !isName(iface) || strings.Contains(f[2], "I") {
			continue
		}
		if f[0] == "default" {
			out = append(out, Route{Default: true, Iface: iface})
			continue
		}
		if p, ok := parseDest(f[0]); ok {
			out = append(out, Route{Prefix: p, Iface: iface})
		}
	}
	return out
}

func isName(s string) bool {
	return s != "" && s[0] >= 'a' && s[0] <= 'z'
}

// parseDest reads a destination as netstat writes it: "10", "100.64/10",
// "192.168.50", "1.1.1.1", "fd7a::/48", "fe80::%utun0/64".
func parseDest(s string) (netip.Prefix, bool) {
	addr, bitsText, hasBits := strings.Cut(s, "/")
	if i := strings.Index(addr, "%"); i >= 0 {
		addr = addr[:i]
	}
	if strings.Contains(addr, ":") {
		ip, err := netip.ParseAddr(addr)
		if err != nil {
			return netip.Prefix{}, false
		}
		bits := 128
		if hasBits {
			if bits, err = strconv.Atoi(bitsText); err != nil {
				return netip.Prefix{}, false
			}
		}
		p, err := ip.Prefix(bits)
		return p, err == nil
	}
	parts := strings.Split(addr, ".")
	if len(parts) > 4 {
		return netip.Prefix{}, false
	}
	var b [4]byte
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > 255 {
			return netip.Prefix{}, false
		}
		b[i] = byte(n)
	}
	bits := 8 * len(parts)
	if hasBits {
		n, err := strconv.Atoi(bitsText)
		if err != nil || n < 0 || n > 32 {
			return netip.Prefix{}, false
		}
		bits = n
	}
	p, err := netip.AddrFrom4(b).Prefix(bits)
	return p, err == nil
}

// tunnels groups routes by tunnel, leaving what is no network of a VPN's:
// the addresses of the hosts in one, link-local and multicast ones.
func tunnels(routes []Route, tailscale string) (vpn []Tunnel, subnets []netip.Prefix, holders []string) {
	byName := map[string][]netip.Prefix{}
	claimed := map[string]bool{}
	for _, r := range routes {
		if !isTunnel(r.Iface) {
			continue
		}
		if r.Default || isHalf(r.Prefix) {
			if r.Iface != tailscale {
				claimed[r.Iface] = true
			}
			continue
		}
		if !worthRouting(r.Prefix) {
			continue
		}
		byName[r.Iface] = append(byName[r.Iface], r.Prefix)
	}
	for name := range claimed {
		holders = append(holders, name)
	}
	slices.Sort(holders)
	for name, ps := range byName {
		slices.SortFunc(ps, netip.Prefix.Compare)
		ps = slices.Compact(ps)
		if name == tailscale {
			for _, p := range ps {
				if !inMesh(p) {
					subnets = append(subnets, p)
				}
			}
			continue
		}
		if claimed[name] {
			continue
		}
		vpn = append(vpn, Tunnel{Iface: name, Kind: tunnelKind(name), Prefixes: ps})
	}
	slices.SortFunc(vpn, func(a, b Tunnel) int { return strings.Compare(a.Iface, b.Iface) })
	return vpn, subnets, holders
}

// isHalf is a piece of the default route, as a proxy's TUN adds them: 128/1,
// 64/2 and so on down to 1/8. A VPN's own routes are narrower than that.
func isHalf(p netip.Prefix) bool {
	a := p.Addr()
	if a.IsMulticast() || a.IsPrivate() {
		return false
	}
	return (p.Bits() >= 1 && p.Bits() <= 7) || p == netip.PrefixFrom(netip.AddrFrom4([4]byte{1}), 8)
}

func worthRouting(p netip.Prefix) bool {
	a := p.Addr()
	if p.IsSingleIP() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsLoopback() {
		return false
	}
	return !a.IsLinkLocalMulticast()
}

func inMesh(p netip.Prefix) bool {
	for _, c := range meshCIDRs {
		m := netip.MustParsePrefix(c)
		if m.Bits() <= p.Bits() && m.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func (e *Env) applyRoutes(routes []Route) {
	vpn, subnets, holders := tunnels(routes, e.Tailscale.Iface)
	e.VPNs, e.DefaultTunnels = vpn, holders
	e.Tailscale.Subnets = subnets
	e.Tailscale.Shadowed = shadowed(routes, e.Tailscale.Iface)
	for _, r := range routes {
		if r.Default && !isTunnel(r.Iface) {
			e.PrimaryIface = r.Iface
			break
		}
	}
}

// shadowed says whether the route that takes the tailnet's addresses is
// another interface's. Host routes say nothing about the rest of the range.
func shadowed(routes []Route, iface string) bool {
	if iface == "" {
		return false
	}
	bits, on := -1, ""
	for _, r := range routes {
		if r.Default || r.Prefix.IsSingleIP() || !r.Prefix.Addr().Is4() || !r.Prefix.Overlaps(cgnat) {
			continue
		}
		if r.Prefix.Bits() > bits || (r.Prefix.Bits() == bits && r.Iface == iface) {
			bits, on = r.Prefix.Bits(), r.Iface
		}
	}
	return bits >= 0 && on != iface
}

// ---- Resolvers ----

var (
	scutilServer = regexp.MustCompile(`^nameserver\[\d+\]\s*:\s*(\S+)`)
	scutilIface  = regexp.MustCompile(`^if_index\s*:\s*\d+\s*\((\S+)\)`)
)

// parseResolvers reads `scutil --dns`, up to its scoped section: the
// domains the system sends somewhere of their own.
func parseResolvers(text string, own func(server string) bool) []Resolver {
	var out []Resolver
	var cur *Resolver
	port, mdns := "", false
	flush := func() {
		defer func() { cur, port, mdns = nil, "", false }()
		if cur == nil || mdns || cur.Domain == "" || len(cur.Servers) == 0 ||
			strings.HasSuffix(cur.Domain, ".arpa") || cur.Domain == "local" {
			return
		}
		var servers []string
		for _, s := range cur.Servers {
			if own != nil && own(s) {
				continue
			}
			if port != "" && port != "53" {
				s = net.JoinHostPort(s, port)
			}
			servers = append(servers, s)
		}
		if len(servers) == 0 {
			return
		}
		cur.Servers = servers
		out = append(out, *cur)
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "DNS configuration (for scoped"):
			flush()
			return dedupeResolvers(out)
		case strings.HasPrefix(line, "resolver #"):
			flush()
			cur = &Resolver{}
		case cur == nil:
		case strings.HasPrefix(line, "domain"):
			if _, v, ok := strings.Cut(line, ":"); ok {
				cur.Domain = cleanDomain(v)
			}
		case strings.HasPrefix(line, "port"):
			if _, v, ok := strings.Cut(line, ":"); ok {
				port = strings.TrimSpace(v)
			}
		case strings.HasPrefix(line, "options") && strings.Contains(line, "mdns"):
			mdns = true
		default:
			if m := scutilServer.FindStringSubmatch(line); m != nil {
				cur.Servers = append(cur.Servers, m[1])
			} else if m := scutilIface.FindStringSubmatch(line); m != nil {
				cur.Iface = m[1]
			}
		}
	}
	flush()
	return dedupeResolvers(out)
}

// parseDefaultDNS reads the servers of `scutil --dns`'s first resolver that
// is for no domain of its own: the one every other name goes to.
func parseDefaultDNS(text string) []string {
	var servers []string
	in, skip := false, false
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "resolver #"), strings.HasPrefix(line, "DNS configuration (for scoped"):
			if in && !skip && len(servers) > 0 {
				return servers
			}
			if !strings.HasPrefix(line, "resolver #") {
				return nil
			}
			in, skip, servers = true, false, nil
		case !in:
		case strings.HasPrefix(line, "domain"), strings.HasPrefix(line, "options") && strings.Contains(line, "mdns"):
			skip = true
		case strings.HasPrefix(line, "flags"):
			// A supplemental resolver can list search domains without a domain field.
			_, flags, _ := strings.Cut(line, ":")
			for flag := range strings.SplitSeq(flags, ",") {
				if strings.TrimSpace(flag) == "Supplemental" {
					skip = true
					break
				}
			}
		default:
			if m := scutilServer.FindStringSubmatch(line); m != nil {
				servers = append(servers, m[1])
			}
		}
	}
	if in && !skip {
		return servers
	}
	return nil
}

// parseResolvConf reads the nameservers of a resolv.conf.
func parseResolvConf(text string) []string {
	var servers []string
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "nameserver" {
			servers = append(servers, f[1])
		}
	}
	return servers
}

func dedupeResolvers(rs []Resolver) []Resolver {
	seen := map[string]bool{}
	var out []Resolver
	for _, r := range rs {
		if !seen[r.Domain] {
			seen[r.Domain] = true
			out = append(out, r)
		}
	}
	return out
}

// proxyDNS says whether server is a TUN's own fake resolver.
func proxyDNS(server string) bool {
	ip, err := netip.ParseAddr(server)
	return err == nil && netip.MustParsePrefix("198.18.0.0/15").Contains(ip)
}
