package core

import (
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/oboo/moho/internal/devnet"
)

// The phone's own node of a tailnet is a tailscale proxy with its state in
// the core's folder, and the tailnet's addresses and names go to it in every
// mode, names as names: only the node knows MagicDNS.
func TestTsnetOutbound(t *testing.T) {
	dev := devnet.TsnetOverlay(devnet.Tsnet{Hostname: "pixel", AuthKey: "tskey-auth-x", StateDir: "tailscale/ab12"})
	for _, mode := range []string{"rule", "global", "direct"} {
		cfg := build(t, devInput(mode, dev))
		if cfg["mode"] != "rule" {
			t.Errorf("%s: mode = %v", mode, cfg["mode"])
		}
		proxies, _ := cfg["proxies"].([]any)
		if len(proxies) != 1 {
			t.Fatalf("%s: proxies = %v", mode, proxies)
		}
		p := proxies[0].(map[string]any)
		want := map[string]any{"name": devnet.TailscaleOutbound, "type": "tailscale", "hostname": "pixel", "auth-key": "tskey-auth-x", "state-dir": "tailscale/ab12", "udp": true}
		for k, v := range want {
			if p[k] != v {
				t.Errorf("%s: %s = %v, want %v", mode, k, p[k], v)
			}
		}
		rules := strs(cfg["rules"])
		for _, r := range []string{
			"DOMAIN-SUFFIX,ts.net," + devnet.TailscaleOutbound,
			"IP-CIDR,100.64.0.0/10," + devnet.TailscaleOutbound + ",no-resolve",
			"IP-CIDR6,fd7a:115c:a1e0::/48," + devnet.TailscaleOutbound + ",no-resolve",
		} {
			if !slices.Contains(rules, r) {
				t.Errorf("%s: no %q in %v", mode, r, rules)
			}
		}
		last := rules[len(rules)-1]
		if want := map[string]string{"global": "MATCH,GLOBAL", "direct": "MATCH,DIRECT"}[mode]; want != "" && last != want {
			t.Errorf("%s: last rule %q", mode, last)
		}
		dns, _ := cfg["dns"].(map[string]any)
		if f := strs(dns["fake-ip-filter"]); slices.Contains(f, "+.ts.net") {
			t.Errorf("%s: ts.net kept from fake-ip: %v", mode, f)
		}
		tun, _ := cfg["tun"].(map[string]any)
		if tun != nil && tun["route-exclude-address"] != nil {
			t.Errorf("%s: TUN excludes %v", mode, tun["route-exclude-address"])
		}
	}
}

// On a self-hosted control server (Headscale) the node is told where it
// is, and the tailnet's own MagicDNS domain goes to the node in every
// mode, as a name, beside ts.net.
func TestTsnetHeadscale(t *testing.T) {
	dev := devnet.TsnetOverlay(devnet.Tsnet{ControlURL: "http://hs.example.com:8080", Domain: "Tail.Example.com", AuthKey: "0123abcd"})
	for _, mode := range []string{"rule", "global", "direct"} {
		cfg := build(t, devInput(mode, dev))
		p := cfg["proxies"].([]any)[0].(map[string]any)
		if p["control-url"] != "http://hs.example.com:8080" || p["auth-key"] != "0123abcd" {
			t.Errorf("%s: proxy = %v", mode, p)
		}
		rules := strs(cfg["rules"])
		for _, r := range []string{
			"DOMAIN-SUFFIX,tail.example.com," + devnet.TailscaleOutbound,
			"DOMAIN-SUFFIX,ts.net," + devnet.TailscaleOutbound,
			"IP-CIDR,100.64.0.0/10," + devnet.TailscaleOutbound + ",no-resolve",
		} {
			if !slices.Contains(rules, r) {
				t.Errorf("%s: no %q in %v", mode, r, rules)
			}
		}
		dns, _ := cfg["dns"].(map[string]any)
		if f := strs(dns["fake-ip-filter"]); slices.Contains(f, "+.tail.example.com") {
			t.Errorf("%s: the domain kept from fake-ip: %v", mode, f)
		}
	}
}

// Without a key or a name the core's defaults stand.
func TestTsnetOutboundDefaults(t *testing.T) {
	cfg := build(t, devInput("rule", devnet.TsnetOverlay(devnet.Tsnet{})))
	p := cfg["proxies"].([]any)[0].(map[string]any)
	if _, ok := p["auth-key"]; ok {
		t.Errorf("auth-key = %v", p["auth-key"])
	}
	if _, ok := p["hostname"]; ok {
		t.Errorf("hostname = %v", p["hostname"])
	}
	if _, ok := p["control-url"]; ok {
		t.Errorf("control-url = %v", p["control-url"])
	}
	if p["state-dir"] != TsnetStateDir {
		t.Errorf("state-dir = %v", p["state-dir"])
	}
}

// With 接受子网路由 on, the node accepts the subnet routers' routes and
// the networks listed go to it in every mode, ahead of the catalog's
// private networks' DIRECT and of every route group's rule; off, the
// outbound and the rules are as before (issue 474).
func TestTsnetAcceptRoutes(t *testing.T) {
	dev := devnet.Compile(devnet.Options{}, devnet.Env{})
	nets := []netip.Prefix{netip.MustParsePrefix("192.168.50.0/24")}
	on := dev.WithTsnet(devnet.Tsnet{AcceptRoutes: true, Routes: nets})
	for _, mode := range []string{"rule", "global", "direct"} {
		cfg := build(t, devInput(mode, on))
		p := cfg["proxies"].([]any)[0].(map[string]any)
		if p["accept-routes"] != true {
			t.Errorf("%s: proxy = %v", mode, p)
		}
		rules := strs(cfg["rules"])
		mine := slices.Index(rules, "IP-CIDR,192.168.50.0/24,"+devnet.TailscaleOutbound+",no-resolve")
		lan := slices.Index(rules, "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve")
		if mine < 0 || lan < 0 || lan < mine {
			t.Errorf("%s: the subnet at %d, the LAN at %d: %v", mode, mine, lan, rules)
		}
		// No rule that could take the address comes before it: an
		// IP-CIDR, GEOIP or MATCH of a route group's or the catalog's.
		for _, r := range rules[:max(mine, 0)] {
			kind, _, _ := strings.Cut(r, ",")
			if slices.Contains([]string{"IP-CIDR", "IP-CIDR6", "GEOIP", "MATCH", "RULE-SET"}, kind) && !strings.Contains(r, ","+devnet.TailscaleOutbound) {
				t.Errorf("%s: %q comes before the subnet", mode, r)
			}
		}
	}
	off := build(t, devInput("rule", dev.WithTsnet(devnet.Tsnet{Routes: nets})))
	if p := off["proxies"].([]any)[0].(map[string]any); p["accept-routes"] != nil {
		t.Errorf("off: proxy = %v", p)
	}
	if slices.ContainsFunc(strs(off["rules"]), func(r string) bool { return strings.Contains(r, "192.168.50.0/24") }) {
		t.Errorf("off: rules %v", off["rules"])
	}
}

// The real core takes the node with its routes accepted and the rules of
// the subnets, in every mode, with TUN or not. MOHO_TEST_MIHOMO names
// another core to check with, such as the one Android ships
// (mobile/android/build.sh's MIHOMO_VERSION).
func TestCoreAcceptsTsnetRoutes(t *testing.T) {
	bin, geo := bundledMihomo(t)
	if other := os.Getenv("MOHO_TEST_MIHOMO"); other != "" {
		bin = other
	}
	dir := coreDir(t, geo)
	dev := devnet.Compile(devnet.Options{}, devnet.Env{}).WithTsnet(devnet.Tsnet{
		Hostname: "bowel-android", StateDir: "tailscale/ab12", AcceptRoutes: true,
		Routes: []netip.Prefix{netip.MustParsePrefix("192.168.50.0/24"), netip.MustParsePrefix("10.20.0.0/16")},
	})
	for _, mode := range []string{"rule", "global", "direct"} {
		for _, tun := range []bool{false, true} {
			in := devInput(mode, dev)
			in.Tun = tun
			b, err := BuildConfig(in)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), "accept-routes: true") {
				t.Fatalf("%s: no accept-routes in\n%s", mode, b)
			}
			path := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(bin, "-t", "-d", dir, "-f", path).CombinedOutput(); err != nil {
				t.Errorf("%s tun=%v: %v\n%s\n%s", mode, tun, err, out, b)
			}
		}
	}
}
