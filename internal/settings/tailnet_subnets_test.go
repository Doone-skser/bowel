package settings

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// The subnets of 接受子网路由 are IPv4 networks; one that would take all
// traffic, the tailnet's own range, IPv6 (Android's VPN carries none) and
// what is no network are refused, each with words that say why.
func TestTailnetSubnetsValidate(t *testing.T) {
	cases := []struct {
		in, says string // says: a word the refusal holds, "" when taken
	}{
		{"192.168.50.0/24", ""},
		{" 10.0.0.0/8 ", ""},
		{"192.168.50.1/24", ""}, // kept as 192.168.50.0/24 (TidySubnets)
		{"192.168.50.9/32", ""},
		{"192.168.50.9", "/32"},
		{"192.168.50.0/33", "192.168.50.0/24"},
		{"nas.lan", "192.168.50.0/24"},
		{"0.0.0.0/0", "0.0.0.0/0"},
		{"::/0", "::/0"},
		{"fd00:50::/64", "IPv6"},
		{"100.64.0.0/10", "100.64.0.0/10"},
		{"100.100.0.0/16", "100.64.0.0/10"},
		{"100.0.0.0/8", "100.64.0.0/10"},
	}
	for _, c := range cases {
		s := Defaults.Clone()
		s.Tailnet = Tailnet{AcceptRoutes: true, Subnets: []string{"192.168.1.0/24", c.in}}
		err := s.Validate()
		switch {
		case c.says == "" && err != nil:
			t.Errorf("%q refused: %v", c.in, err)
		case c.says != "" && err == nil:
			t.Errorf("%q taken", c.in)
		case c.says != "" && (!strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), strings.TrimSpace(c.in))):
			t.Errorf("%q: %v", c.in, err)
		}
	}
	// The list is checked while the switch is off too: it is kept.
	s := Defaults.Clone()
	s.Tailnet.Subnets = []string{"0.0.0.0/0"}
	if s.Validate() == nil {
		t.Error("off, a list that takes everything was kept")
	}
}

// What is kept: the network address, no blanks, no repeats; what is no
// network stays for Validate to name.
func TestTidySubnets(t *testing.T) {
	got := TidySubnets([]string{" 192.168.50.7/24", "", "192.168.50.0/24", "10.1.2.3/8", "nas.lan", "  "})
	if want := []string{"192.168.50.0/24", "10.0.0.0/8", "nas.lan"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if TidySubnets(nil) != nil {
		t.Error("nothing became something")
	}
}

// Routes are what goes to the node: the subnets while the switch is on,
// and of those only what Validate takes, from a file written by hand.
func TestTailnetRoutes(t *testing.T) {
	tn := Tailnet{Subnets: []string{"192.168.50.0/24", "0.0.0.0/0", "10.1.2.3/16", "192.168.50.0/24"}}
	if tn.Routes() != nil {
		t.Errorf("off: %v", tn.Routes())
	}
	tn.AcceptRoutes = true
	want := []netip.Prefix{netip.MustParsePrefix("192.168.50.0/24"), netip.MustParsePrefix("10.1.0.0/16")}
	if got := tn.Routes(); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// Settings saved before the switch mean what they meant: no subnet routes;
// a file with them reads them back, and a copy shares no list.
func TestTailnetSubnetsSaved(t *testing.T) {
	old, err := Decode([]byte(`{"tailnet":{"on":true,"hostname":"pixel","stateId":"ab12"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if old.Tailnet.AcceptRoutes || old.Tailnet.Subnets != nil || old.Tailnet.Routes() != nil || !old.Tailnet.On {
		t.Errorf("old settings: %+v", old.Tailnet)
	}
	// Off and empty, nothing new is written.
	b, _ := json.Marshal(old.Tailnet)
	if strings.Contains(string(b), "acceptRoutes") || strings.Contains(string(b), "subnets") {
		t.Errorf("written %s", b)
	}
	s, err := Decode([]byte(`{"tailnet":{"on":true,"acceptRoutes":true,"subnets":["192.168.50.0/24"]}}`))
	if err != nil || !s.Tailnet.AcceptRoutes || !slices.Equal(s.Tailnet.Subnets, []string{"192.168.50.0/24"}) {
		t.Fatalf("%+v %v", s.Tailnet, err)
	}
	c := s.Clone()
	c.Tailnet.Subnets[0] = "10.0.0.0/8"
	if s.Tailnet.Subnets[0] != "192.168.50.0/24" {
		t.Error("a copy shares the subnets")
	}
}

// The tailnet, subnets and all, belongs to the device: an imported or
// restored configuration from another keeps this one's.
func TestTailnetSubnetsStayOnTheDevice(t *testing.T) {
	here := Defaults.Clone()
	here.Tailnet = Tailnet{On: true, AcceptRoutes: true, Subnets: []string{"192.168.50.0/24"}}
	from := Defaults.Clone()
	from.Tailnet = Tailnet{Subnets: []string{"10.0.0.0/8"}}
	from.takeMachine(here)
	if !from.Tailnet.AcceptRoutes || !slices.Equal(from.Tailnet.Subnets, []string{"192.168.50.0/24"}) {
		t.Errorf("took %+v", from.Tailnet)
	}
}
