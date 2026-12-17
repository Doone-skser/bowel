package main

import (
	"strings"
	"testing"

	"github.com/oboo/moho/internal/cli"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/settings"
)

// quicLine is what refuses a rule's UDP 443 in the core's config.
const quicLine = "AND,((NETWORK,UDP),(DST-PORT,443),("

// coreConfigNow is the config the app would give the core now.
func coreConfigNow(t *testing.T, a *App) string {
	t.Helper()
	s := a.settings.Get()
	cfg, err := a.buildConfig(s, overlayOf(s, a.devEnv()), a.importedNow())
	if err != nil {
		t.Fatal(err)
	}
	return string(cfg)
}

// TestRouteGroupsBlockQUIC: 拦下 QUIC is set and read back by an agent and
// from the command line, and goes into the core's rules for that group
// alone; 直连, which never uses a node, can't take it.
func TestRouteGroupsBlockQUIC(t *testing.T) {
	a, _, run, _, _ := groupsApp(t)
	setPolicy(t, a, "allow")
	srv, s := a.mcpServer(), &mcp.Session{}
	out, err := callTool(t, srv, s, "set_route_strategy", map[string]any{"route": "ai", "blockQuic": true})
	if err != nil || out["changed"] != true || !plan(a).Policy("ai").BlockQUIC {
		t.Fatalf("blockQuic: %v %v %+v", out, err, plan(a).Policy("ai"))
	}
	if g := out["groups"].([]any)[0].(map[string]any); g["blockQuic"] != true {
		t.Errorf("the group read back: %v", g)
	}
	cfg := coreConfigNow(t, a)
	if !strings.Contains(cfg, quicLine+"DOMAIN-SUFFIX,openai.com)),REJECT") {
		t.Errorf("the AI group's QUIC isn't refused:\n%s", cfg)
	}
	if strings.Contains(cfg, quicLine+"DOMAIN-SUFFIX,netflix.com)") {
		t.Error("another group's QUIC is refused")
	}
	out, err = callTool(t, srv, s, "list_route_groups", map[string]any{"route": "media"})
	if g := out["groups"].([]any)[0].(map[string]any); err != nil || g["blockQuic"] != nil {
		t.Errorf("media read back: %v %v", g, err)
	}
	if _, err := callTool(t, srv, s, "set_route_strategy", map[string]any{"route": "direct", "blockQuic": true}); err == nil || plan(a).Policy("direct").BlockQUIC {
		t.Errorf("直连 took it: %v", err)
	}

	// Going direct, the option is kept and does nothing.
	if _, err := callTool(t, srv, s, "set_route_strategy", map[string]any{"route": "ai", "direct": true}); err != nil {
		t.Fatal(err)
	}
	if cfg := coreConfigNow(t, a); strings.Contains(cfg, quicLine) || !plan(a).Policy("ai").BlockQUIC {
		t.Errorf("going direct: kept %v", plan(a).Policy("ai").BlockQUIC)
	}
	if code, text, errOut := run("", "route", "show", "ai"); code != 0 || !strings.Contains(text, "Block QUIC") || !strings.Contains(text, "no effect while it goes direct") {
		t.Errorf("route show ai: %d %q %q", code, text, errOut)
	}

	if code, _, errOut := run("", "route", "quic", "ai", "off"); code != 0 || plan(a).Policy("ai").BlockQUIC {
		t.Errorf("route quic ai off: %d %q", code, errOut)
	}
	if code, text, errOut := run("", "route", "quic", "media", "on"); code != 0 || !plan(a).Policy("media").BlockQUIC || !strings.Contains(text, "QUIC blocked") {
		t.Errorf("route quic media on: %d %q %q", code, text, errOut)
	}
	if g := groupJSON(t, run, "media"); g["blockQuic"] != true {
		t.Errorf("route show media --json: %v", g)
	}
	if code, _, errOut := run("", "route", "quic", "direct", "on"); code == 0 {
		t.Errorf("route quic direct on: %d %q", code, errOut)
	}
	if code, _, errOut := run("", "route", "quic", "media", "maybe"); code != cli.ExitUsage || !strings.Contains(errOut, "on or off") {
		t.Errorf("route quic maybe: %d %q", code, errOut)
	}
}

// TestBlockQUICUnderImportedRouting: under a config's own routing,
// Bowel's group options don't apply: the option saved on its groups
// writes nothing into the imported rules, and is there again on the way
// back.
func TestBlockQUICUnderImportedRouting(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the core")
	}
	a, id, _ := importedApp(t)
	if _, err := a.settings.Update(func(st *settings.Settings) {
		st.Routing.SetBlockQUIC("media", true)
		st.Routing.SetBlockQUIC("default", true)
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.setImportedRouting(id); err != nil {
		t.Fatal(err)
	}
	if cfg := coreConfigNow(t, a); strings.Contains(cfg, "DST-PORT,443") {
		t.Errorf("a QUIC line in the imported routing:\n%s", cfg)
	}
	if err := a.setImportedRouting(""); err != nil {
		t.Fatal(err)
	}
	if cfg := coreConfigNow(t, a); !strings.Contains(cfg, "AND,((NETWORK,UDP),(DST-PORT,443)),REJECT") {
		t.Errorf("back to Bowel's routing, the option is gone:\n%s", cfg)
	}
}
