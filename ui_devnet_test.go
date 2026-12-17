package main

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/settings"
)

func TestDevnetSection(t *testing.T) {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		s.Settings = settings.Defaults.Clone()
		s.Dev = DevNet{
			Env: devnet.Env{
				Tailscale: devnet.Tailscale{Installed: true, State: "Running", Iface: "utun4", Suffix: "tail17b34.ts.net",
					Peers: []devnet.Peer{{Name: "mybox", IPs: []netip.Addr{netip.MustParseAddr("100.100.1.2")}}}},
				VPNs:      []devnet.Tunnel{{Iface: "utun5", Kind: "vpn", Prefixes: []netip.Prefix{netip.MustParsePrefix("10.8.0.0/16")}}},
				Resolvers: []devnet.Resolver{{Domain: "corp.example", Servers: []string{"10.8.0.53"}}},
			},
			Warnings: []string{"utun13 上有别的代理接管了默认路由，流量会先经过它，这里的设置管不到"},
			Exports:  exportsFor(s.Settings, devnet.Compile(devnet.Options{}, devnet.Env{})),
		}
	})
	dev := func() DevNet { return u.snap.Peek().Dev }
	tt := ui.NewTesterWith(u.settingsView, 760, 1360, ui.TesterOptions{})
	tt.Advance(time.Second)
	if err := tt.Click("开发者网络"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Tailscale", "已连接 · utun4 · tail17b34.ts.net · 1 台设备", "corp.example", "局域网域名", "我的内网", "终端代理"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if !strings.Contains(dev().Exports, "no_proxy=") || !strings.Contains(dev().Exports, ".ts.net") {
		t.Errorf("exports %s", dev().Exports)
	}
	shot(t, tt, "settings-devnet-full")

	// The command is one line; a click into it selects all of it, so
	// that ⌘C takes the whole command.
	in, ok := tt.AccessByRole(ui.RoleTextField, "终端代理")
	if !ok {
		t.Fatal("no field for the command")
	}
	if in.Bounds.H > 40 {
		t.Errorf("the command takes %.0f high: not one line", in.Bounds.H)
	}
	tt.ClickAt(ui.Point{X: in.Bounds.X + 20, Y: in.Bounds.Y + in.Bounds.H/2})
	tt.Frame()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != dev().Exports {
		t.Errorf("a click and ⌘C copied %q, not the command %q", got, dev().Exports)
	}
	noUntracked(t, tt)
}

func TestTailscaleWord(t *testing.T) {
	for want, ts := range map[string]devnet.Tailscale{
		"未发现":  {},
		"未连接":  {Installed: true, State: "Stopped"},
		"需要登录": {Installed: true, State: "NeedsLogin"},
	} {
		if got := tailscaleWord(ts); got != want {
			t.Errorf("%+v: %s, want %s", ts, got, want)
		}
	}
}

// TestMeshRow: the developer networks are a row of the 接管 cell on the
// board, which says how Tailscale is and opens the cell at 设置's page
// for them; the route list no longer has them, and 直连 no longer
// speaks of them.
func TestMeshRow(t *testing.T) {
	onTablet(t)
	u := routesFixture(t)
	u.page.Set("home")
	u.home.x.Set("")         // the board
	u.home.devOpen.Set(true) // 开发者配置 unfolded: its rows are what this is about
	open := func() *ui.Tester {
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
		tt.Advance(time.Second)
		return tt
	}
	if tt := open(); hasTextPart(tt, "已连接") {
		t.Errorf("Tailscale's state without it: %q", tt.Texts())
	}
	u.editSnap(func(s *Snapshot) {
		s.Dev.Env.Tailscale = devnet.Tailscale{Installed: true, State: "Running", Iface: "utun4",
			Peers: []devnet.Peer{{Name: "mybox"}, {Name: "nas"}}}
	})
	tt := open()
	if !hasTextPart(tt, "已连接 · 2 台设备") {
		t.Fatalf("no state: %q", tt.Texts())
	}
	shot(t, tt, "board-developer-networks")
	if err := tt.Click("开发者网络"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * time.Second)
	if u.home.x.Peek() != "takeover" || !tt.HasText("自动放行开发者网络") {
		t.Errorf("the cell opened %q: %q", u.home.x.Peek(), tt.Texts())
	}
	u.home.x.Set("routes")
	tt = open()
	if tt.HasText("开发者网络") && hasTextPart(tt, "总在最前") {
		t.Errorf("the route list still has the developer networks: %q", tt.Texts())
	}
	if err := tt.Click("直连"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if hasTextPart(tt, "MagicDNS") {
		t.Errorf("直连 still speaks of Tailscale: %q", tt.Texts())
	}
	noUntracked(t, tt)
	u.home.x.Set("")

	for want, c := range map[string]struct {
		s  func(*settings.Settings)
		ts devnet.Tailscale
	}{
		"没有自动直连": {func(s *settings.Settings) { s.DevOffScenarios = []string{devnet.Mesh} }, devnet.Tailscale{Installed: true, Iface: "utun4"}},
		"未连接":    {func(*settings.Settings) {}, devnet.Tailscale{Installed: true, State: "Stopped"}},
		"已连接":    {func(*settings.Settings) {}, devnet.Tailscale{Installed: true, Iface: "utun4"}},
	} {
		s := settings.Defaults.Clone()
		c.s(&s)
		if got := meshWord(s, c.ts); got != want {
			t.Errorf("%+v: %s, want %s", c.ts, got, want)
		}
	}
}

// TestAppSwitchFollowsTheApp: a switch over the app's state shows it as it
// changes, and a turn the app does not take goes back at its next report,
// though that says the same as the last.
func TestAppSwitchFollowsTheApp(t *testing.T) {
	state := ui.NewSignalFunc(false, nil) // every report wakes, as the snapshot's
	var asked []bool
	tt := ui.NewTester(func() {
		appSwitch(palette(), state.Get, func(on bool) { asked = append(asked, on) }).Label("开关")
	}, 200, 100)
	tt.Advance(time.Second)
	if tt.Checked("开关") {
		t.Fatal("on before the app is")
	}
	state.Set(true)
	tt.Advance(time.Second)
	if !tt.Checked("开关") {
		t.Fatal("the switch didn't follow the app on")
	}
	if err := tt.Click("开关"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(asked) != 1 || asked[0] {
		t.Fatalf("asked the app %v, want [false]", asked)
	}
	state.Set(true) // the app didn't take it: still on
	tt.Advance(time.Second)
	if !tt.Checked("开关") {
		t.Error("a turn the app refused stayed off")
	}
	noUntracked(t, tt)
}

func TestDevnetTailscaleDNSUI(t *testing.T) {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		s.Settings = settings.Defaults.Clone()
		s.Settings.Tun = true
		s.Dev = DevNet{
			Env: devnet.Env{
				Tailscale: devnet.Tailscale{
					Installed: true, State: "Running", Iface: "utun9",
					Suffix: "tail.corp.example.com", MagicDNS: true, DNSKnown: true, AcceptDNS: true,
					Peers:    []devnet.Peer{{Name: "mybox", IPs: []netip.Addr{netip.MustParseAddr("100.100.1.2")}}},
					SplitDNS: []devnet.SplitDNS{{Domain: "corp.example.com", Servers: []string{"10.1.1.1"}}},
				},
			},
			Warnings: []string{"Tailscale 已开启接管系统 DNS（Use Tailscale DNS），会导致 TUN 下按域名的分流规则失效。请在 Tailscale 中关闭「Use Tailscale DNS」（或运行 tailscale set --accept-dns=false）；关闭后 Bowel 会继续自动接管 MagicDNS 和 Split DNS 分流"},
		}
	})
	tt := ui.NewTesterWith(u.settingsView, 760, 1360, ui.TesterOptions{})
	tt.Advance(time.Second)
	if err := tt.Click("开发者网络"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{
		"Tailscale MagicDNS",
		"Tailscale 接管着系统 DNS（Use Tailscale DNS）",
		"Tailscale Split DNS",
		"corp.example.com → 10.1.1.1",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	shot(t, tt, "settings-devnet-tailscale-dns")
	noUntracked(t, tt)

	// Board summary facts include Tailscale Split DNS even when Resolvers is empty.
	foundSplit := false
	for _, f := range u.devnetFacts() {
		if f[0] == "分流 DNS" && strings.Contains(f[1], "corp.example.com") {
			foundSplit = true
		}
	}
	if !foundSplit {
		t.Errorf("devnetFacts missing Tailscale Split DNS: %+v", u.devnetFacts())
	}

	// The value is MagicDNS alone; taking over the system's DNS is the
	// description's.
	for want, ts := range map[string]devnet.Tailscale{
		"已开启": {MagicDNS: true, AcceptDNS: true, DNSKnown: true},
		"未开启": {AcceptDNS: true, DNSKnown: true},
		"未知":  {},
	} {
		if got := tailscaleMagicDNSWord(ts); got != want {
			t.Errorf("%+v: %q, want %q", ts, got, want)
		}
	}
}

func TestDevReportAcceptDNSWarning(t *testing.T) {
	a := &App{}
	a.dev.env = devnet.Env{
		Tailscale: devnet.Tailscale{Installed: true, State: "Running", Iface: "utun9", MagicDNS: true, AcceptDNS: true, DNSKnown: true},
	}
	s := settings.Defaults.Clone()
	s.Tun = true
	r := a.devReport(s, false)
	if !slicesContainsSub(r.Warnings, "--accept-dns=false") {
		t.Errorf("expected Tailscale DNS warning under TUN, got %q", r.Warnings)
	}
	s.Tun = false
	if r := a.devReport(s, false); slicesContainsSub(r.Warnings, "--accept-dns=false") {
		t.Errorf("unexpected Tailscale DNS warning without TUN: %q", r.Warnings)
	}
	s.Tun = true
	a.dev.env.Tailscale.AcceptDNS = false
	if r := a.devReport(s, false); slicesContainsSub(r.Warnings, "--accept-dns=false") {
		t.Errorf("unexpected Tailscale DNS warning when AcceptDNS is false: %q", r.Warnings)
	}
}

func slicesContainsSub(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
