package settings

// The tailnet's subnets (Tailnet.Subnets): networks behind its subnet
// routers, which the core's node reaches once it accepts their routes.

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/oboo/moho/internal/i18n"
)

// tailnetRange is where Tailscale gives its nodes their addresses: it goes
// to the node whatever the list says.
var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

// subnetOf reads one entry of Tailnet.Subnets: a network in CIDR form,
// given back as its network address. It refuses what is not a network,
// what would send everything to the tailnet, the tailnet's own range, and
// IPv6, which Android's VPN does not carry (core.ipv6Leaks): a network of
// it would never reach the node.
func subnetOf(entry string) (netip.Prefix, error) {
	entry = strings.TrimSpace(entry)
	p, err := netip.ParsePrefix(entry)
	switch {
	case err != nil:
		return netip.Prefix{}, fmt.Errorf(i18n.T("「%s」不是网段：写成 192.168.50.0/24 这样，单台设备写 /32", "%s isn't a network: write it as 192.168.50.0/24, or /32 for one device"), entry)
	case p.Bits() == 0:
		return netip.Prefix{}, fmt.Errorf(i18n.T("「%s」会把所有流量都交给 tailnet", "%s would send all traffic to the tailnet"), entry)
	case !p.Addr().Is4():
		return netip.Prefix{}, fmt.Errorf(i18n.T("「%s」是 IPv6 网段：Android 的 VPN 目前只接 IPv4，请填 IPv4 网段", "%s is an IPv6 network: Android's VPN carries IPv4 only for now, so list IPv4 networks"), entry)
	case p.Overlaps(tailnetRange):
		return netip.Prefix{}, fmt.Errorf(i18n.T("「%s」和 tailnet 自己的 100.64.0.0/10 重叠，这一段本来就走 tailnet", "%s overlaps the tailnet's own 100.64.0.0/10, which goes to the tailnet anyway"), entry)
	}
	return p.Masked(), nil
}

// TidySubnets is list as it is kept: each network as its network address
// (192.168.50.1/24 as 192.168.50.0/24), without blanks or repeats. An
// entry that is not a network stays as it was, for Validate to name.
func TidySubnets(list []string) []string {
	var out []string
	for _, e := range list {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		if p, err := subnetOf(e); err == nil {
			e = p.String()
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// Tidy writes what can be written more than one way as it is kept: the
// tailnet's subnets as network addresses (TidySubnets). A change is tidied
// before Validate looks at it, so that what is shown and saved is the same.
func (s *Settings) Tidy() {
	s.Tailnet.Subnets = TidySubnets(s.Tailnet.Subnets)
}

// Routes are the networks that go to the node besides the tailnet's own:
// those of Subnets while AcceptRoutes is on, none otherwise. An entry
// Validate would refuse, from a settings file written by hand, is left out.
func (t Tailnet) Routes() []netip.Prefix {
	if !t.AcceptRoutes {
		return nil
	}
	var out []netip.Prefix
	for _, e := range t.Subnets {
		if p, err := subnetOf(e); err == nil && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
