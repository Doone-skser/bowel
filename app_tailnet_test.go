package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/settings"
)

// onTailnet makes the test Android's, where the node is the app's.
func onTailnet(t *testing.T) {
	t.Helper()
	was := canTailnet
	canTailnet = true
	t.Cleanup(func() { canTailnet = was; tnet.forget() })
}

func tailnetOverlayOf(t *testing.T, o devnet.Overlay) *devnet.Tsnet {
	t.Helper()
	for _, b := range o.Outbounds {
		if b.Name == devnet.TailscaleOutbound && b.Tsnet != nil {
			return b.Tsnet
		}
	}
	return nil
}

// The node goes into the overlay beside the developer networks', with
// those on or off, and only where the app runs it.
func TestOverlayWithTailnet(t *testing.T) {
	var s settings.Settings
	s.Tailnet = settings.Tailnet{On: true, StateID: "ab12", Domain: "tail.example.com"}
	if n := tailnetOverlayOf(t, overlayOf(s, devnet.Env{})); n != nil {
		t.Fatalf("off Android the overlay has the node: %+v", n)
	}
	onTailnet(t)
	o := overlayOf(s, devnet.Env{})
	n := tailnetOverlayOf(t, o)
	if n == nil {
		t.Fatalf("no node in %+v", o.Outbounds)
	}
	if n.Hostname != tailnetHostname || n.StateDir != filepath.Join("tailscale", "ab12") {
		t.Errorf("node %+v", n)
	}
	// The developer networks' own rules stay, after the tailnet's.
	if r, ok := o.Match("192.168.1.9"); !ok || r.Target != devnet.Direct {
		t.Errorf("the LAN lost its way: %+v %v", r, ok)
	}
	if r, ok := o.Match("nas.tail.example.com"); !ok || r.Target != devnet.TailscaleOutbound {
		t.Errorf("the tailnet's domain: %+v %v", r, ok)
	}
	if o.Rules[0].Target != devnet.TailscaleOutbound {
		t.Errorf("the tailnet's rules are not first: %+v", o.Rules[0])
	}
	// Developer networks off: the node alone.
	s.DevOff = true
	o = overlayOf(s, devnet.Env{})
	if tailnetOverlayOf(t, o) == nil {
		t.Fatal("developer networks off took the node out")
	}
	if _, ok := o.Match("192.168.1.9"); ok {
		t.Error("developer networks off still route the LAN")
	}
	// The node off: as before.
	s.DevOff, s.Tailnet.On = false, false
	if tailnetOverlayOf(t, overlayOf(s, devnet.Env{})) != nil {
		t.Error("the node is off but in the overlay")
	}
}

// The core's lines say how the node is: as the Flutter app read them.
func TestTailnetLines(t *testing.T) {
	onTailnet(t)
	line := func(level, msg string) string {
		return `time="2026-11-13T01:34:10-05:00" level=` + level + ` msg="[Tailscale](Tailscale-net) ` + msg + `"`
	}
	if tnet.take(`level=info msg="[TCP] 1.2.3.4 --> x"`) {
		t.Error("a line not of the node was taken")
	}
	tnet.take(line("info", "tsnet starting with hostname \"bowel-android\""))
	if st := tnet.status(); st.State != "starting" {
		t.Errorf("starting: %+v", st)
	}
	tnet.take(line("info", "To start this tsnet server, restart with TS_AUTHKEY set, or go to: https://login.tailscale.com/a/abc"))
	if st := tnet.status(); st.State != "login" || st.LoginURL != "https://login.tailscale.com/a/abc" {
		t.Errorf("login: %+v", st)
	}
	// The controller's stream quotes the message (manager.streamLogs).
	tnet.take(`level=info msg="[Tailscale](Tailscale-net) AuthLoop: state is Running; done"`)
	if st := tnet.status(); st.State != "on" || st.LoginURL != "" {
		t.Errorf("on: %+v", st)
	}
	tnet.take(line("error", "control: dial failed"))
	if st := tnet.status(); st.State != "error" || st.Error == "" {
		t.Errorf("error: %+v", st)
	}
	if len(tnet.Lines()) != 4 {
		t.Errorf("kept %d lines", len(tnet.Lines()))
	}
	on := settings.Tailnet{On: true}
	if st := tailnetStatusOf(on, false, tnet.status()); st.State != "idle" {
		t.Errorf("no core, yet %+v", st)
	}
	if st := tailnetStatusOf(settings.Tailnet{}, true, tnet.status()); st.State != "off" || st.Hostname != tailnetHostname {
		t.Errorf("off: %+v", st)
	}
	if st := tailnetStatusOf(on, true, tnet.status()); st.State != "error" {
		t.Errorf("running: %+v", st)
	}
	tnet.forget()
	if st := tailnetStatusOf(on, true, tnet.status()); st.State != "idle" || len(tnet.Lines()) != 0 {
		t.Errorf("forgotten, yet %+v", st)
	}
	if got := tailnetLogText(line("warning", "set exit node failed: x")); got != "warning · set exit node failed: x" {
		t.Errorf("log text %q", got)
	}
}

// Another control server logs out; the same one, or a new name, does not.
func TestTailnetMoved(t *testing.T) {
	was := settings.Tailnet{On: true, AuthKey: "tskey-a", StateID: "old", Domain: "x.example"}
	same := was
	same.Hostname = "phone"
	if tailnetMoved(was, &same, "new") || same.StateID != "old" {
		t.Errorf("a rename moved: %+v", same)
	}
	to := was
	to.ControlURL = "https://hs.example.com/"
	if !tailnetMoved(was, &to, "new") || to.StateID != "new" || to.AuthKey != "" || to.Domain != "x.example" {
		t.Errorf("to Headscale: %+v", to)
	}
	back := to
	back.ControlURL = ""
	if !tailnetMoved(to, &back, "n2") || back.Domain != "" {
		t.Errorf("back to Tailscale's own keeps the domain: %+v", back)
	}
}

// Logging out leaves the new node's folder alone.
func TestTailnetRemoveOthers(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"tailscaled.state", "old", "keep"} {
		if err := os.MkdirAll(filepath.Join(root, n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tailnetRemoveOthers(root, "keep")
	es, _ := os.ReadDir(root)
	if len(es) != 1 || es[0].Name() != "keep" {
		t.Errorf("left %v", es)
	}
}

// 接受子网路由 through MCP (and so the CLI and TUI, which change settings
// through it): the networks are kept as network addresses, a list that
// would take everything is refused, and the node takes what is listed,
// ahead of the LAN's DIRECT (issue 474).
func TestTailnetAcceptRoutesSettings(t *testing.T) {
	a, _ := nodeApp(t)
	withCore(t, a) // the node stays out of the core: canTailnet is off yet
	srv := a.mcpServer()
	update := func(node string) error {
		_, err := callTool(t, srv, &mcp.Session{}, "update_settings",
			map[string]any{"changes": map[string]json.RawMessage{"tailnet": json.RawMessage(node)}})
		return err
	}
	if err := update(`{"acceptRoutes":true,"subnets":["192.168.50.7/24"," 10.20.0.0/16",""]}`); err != nil {
		t.Fatal(err)
	}
	tn := a.settings.Get().Tailnet
	if !tn.AcceptRoutes || !slices.Equal(tn.Subnets, []string{"192.168.50.0/24", "10.20.0.0/16"}) || tn.Hostname != "box" {
		t.Fatalf("saved %+v", tn)
	}
	for _, bad := range []string{`["0.0.0.0/0"]`, `["100.64.0.0/10"]`, `["fd00::/64"]`, `["nas.lan"]`} {
		if err := update(`{"subnets":` + bad + `}`); err == nil {
			t.Errorf("%s taken", bad)
		}
	}
	if got := a.settings.Get().Tailnet.Subnets; len(got) != 2 {
		t.Errorf("a refused list changed it: %q", got)
	}

	onTailnet(t)
	o := overlayOf(a.settings.Get(), devnet.Env{})
	if n := tailnetOverlayOf(t, o); n == nil || !n.AcceptRoutes || len(n.Routes) != 2 {
		t.Fatalf("the node: %+v", n)
	}
	for host, target := range map[string]string{"192.168.50.7": devnet.TailscaleOutbound, "10.20.1.1": devnet.TailscaleOutbound, "192.168.1.9": devnet.Direct} {
		if r, ok := o.Match(host); !ok || r.Target != target {
			t.Errorf("%s goes by %+v, want %s", host, r, target)
		}
	}
	// Off, the list stays and nothing of it is used.
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Tailnet.AcceptRoutes = false }); err != nil {
		t.Fatal(err)
	}
	o = overlayOf(a.settings.Get(), devnet.Env{})
	if n := tailnetOverlayOf(t, o); n == nil || n.AcceptRoutes || len(n.Routes) != 0 {
		t.Errorf("off, the node: %+v", n)
	}
	if r, _ := o.Match("192.168.50.7"); r.Target != devnet.Direct {
		t.Errorf("off, 192.168.50.7 goes by %+v", r)
	}
}
