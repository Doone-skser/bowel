package core

import (
	"slices"
	"testing"

	"github.com/oboo/moho/internal/routes"
)

// TestFakeIPRangeV6: the IPv6 range goes to the core under mihomo's own
// key, fake-ip-range6, only where it is set, the resolver hands out fake
// IPs and IPv6 is on (#683). Empty, as by default, the core gets none, and
// AAAA queries keep their empty answer.
func TestFakeIPRangeV6(t *testing.T) {
	in := Input{Routes: routes.Template(), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x", Tun: true}
	in.Options = DefaultOptions.Clone()
	in.IPv6 = IPv6On
	if err := in.Options.Validate(); err != nil {
		t.Fatal(err)
	}
	if dns := dnsOf(t, in); dns["fake-ip-range6"] != nil || dns["fake-ip-range-v6"] != nil {
		t.Fatalf("by default: %v", dns)
	}

	in.FakeIPRangeV6 = "fdfe:dcba:9877::1/64"
	if err := in.Options.Validate(); err != nil {
		t.Fatal(err)
	}
	if dns := dnsOf(t, in); dns["fake-ip-range6"] != "fdfe:dcba:9877::1/64" || dns["fake-ip-range"] != DefaultOptions.FakeIPRange {
		t.Fatalf("set: %v", dns)
	}

	off := in
	off.IPv6 = IPv6Off
	if dns := dnsOf(t, off); dns["fake-ip-range6"] != nil {
		t.Errorf("IPv6 off: %v", dns)
	}
	redir := in
	redir.DNSMode = "redir-host"
	if dns := dnsOf(t, redir); dns["fake-ip-range6"] != nil {
		t.Errorf("redir-host: %v", dns)
	}
}

// Where TUN takes only the fake IPs (gatewayFakeIPOnly), it takes the IPv6
// ones too, or the addresses AAAA answers give would go around it.
func TestFakeIPRangeV6GatewayRoute(t *testing.T) {
	defer func(was bool) { gatewayFakeIPOnly = was }(gatewayFakeIPOnly)
	gatewayFakeIPOnly = true
	in := Input{Routes: routes.Template(), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x", Tun: true, Gateway: true}
	in.Options = DefaultOptions.Clone()
	in.IPv6 = IPv6On
	in.FakeIPRangeV6 = "fdfe:dcba:9877::1/64"

	got, _ := tunOf(t, in)["route-address"].([]any)
	if !slices.Equal(got, []any{"198.18.0.0/16", "fdfe:dcba:9877::/64"}) {
		t.Fatalf("route-address %v", got)
	}
	in.IPv6 = IPv6Off
	got, _ = tunOf(t, in)["route-address"].([]any)
	if !slices.Equal(got, []any{"198.18.0.0/16"}) {
		t.Fatalf("IPv6 off: route-address %v", got)
	}
}
