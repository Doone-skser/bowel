package main

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// Made up: no account has these.
const (
	fakeNodeKey  = "tskey-auth-made-up-for-the-test"
	fakeNodeKey2 = "tskey-auth-another-made-up-one"
)

// nodeApp is mcpApp with a node set up, and the details its approvals show.
func nodeApp(t *testing.T) (a *App, details *[]string) {
	t.Helper()
	a, _, _ = mcpApp(t)
	details = new([]string)
	askAgent = func(_ context.Context, _, _, detail string) (bool, bool, error) {
		*details = append(*details, detail)
		return true, false, nil
	}
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.Tailnet = settings.Tailnet{On: true, Hostname: "box", AuthKey: fakeNodeKey}
	}); err != nil {
		t.Fatal(err)
	}
	return a, details
}

// withCore lets a's changes reach a real core, with the rule data that comes
// with the app and a port of its own, and ends it with the test.
func withCore(t *testing.T, a *App) {
	t.Helper()
	if testing.Short() {
		t.Skip("starts the core")
	}
	if !exists(bundledCore()) {
		t.Skip("no core; run scripts/fetch-core.sh")
	}
	port, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.settings.Update(func(s *settings.Settings) { s.MixedPort = port }); err != nil {
		t.Fatal(err)
	}
	a.copyGeo()
	t.Cleanup(func() { a.shutdown() })
}

// Each server reads the settings alike: what is secret in a group of them
// says that it is set, and the rest of the group as it is.
func TestSettingsReadNested(t *testing.T) {
	a, _ := nodeApp(t)
	for name, srv := range map[string]*mcp.Server{"mcp": a.mcpServer(), "http": a.mcpHTTPServer(), "cli": a.cliServer()} {
		out, err := callTool(t, srv, &mcp.Session{}, "get_settings", nil)
		if err != nil {
			t.Fatal(name, err)
		}
		if b, _ := json.Marshal(out); strings.Contains(string(b), fakeNodeKey) {
			t.Errorf("%s: the stored value is shown", name)
		}
		node := out["settings"].(map[string]any)["tailnet"].(map[string]any)
		if node["authKey"] != "••••" || node["hostname"] != "box" {
			t.Errorf("%s: tailnet = %v", name, node)
		}
	}
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Tailnet.AuthKey = "" }); err != nil {
		t.Fatal(err)
	}
	out, _ := callTool(t, a.mcpServer(), &mcp.Session{}, "get_settings", nil)
	if v, ok := out["settings"].(map[string]any)["tailnet"].(map[string]any)["authKey"]; ok {
		t.Errorf("not set, yet shown as %v", v)
	}
}

// The developer networks' view has the node among its exits.
func TestDevNetworkReadNested(t *testing.T) {
	a, _ := nodeApp(t)
	onTailnet(t)
	out, err := callTool(t, a.mcpServer(), &mcp.Session{}, "get_dev_network", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), fakeNodeKey) {
		t.Error("the stored value is shown")
	}
	if !strings.Contains(string(b), `"hostname":"box"`) {
		t.Errorf("the node is gone from the exits: %v", out["outbounds"])
	}
	// What the core is given still has it.
	o := overlayOf(a.settings.Get(), a.devEnv())
	if n := tailnetOverlayOf(t, o); n == nil || n.AuthKey != fakeNodeKey {
		t.Errorf("the core's node: %+v", n)
	}
}

// A change is approved and reported without its value, is not lost for
// looking the same as before, and leaves alone what it doesn't name.
func TestSettingsUpdateNested(t *testing.T) {
	a, details := nodeApp(t)
	withCore(t, a)
	srv := a.mcpServer()
	update := func(node string) (map[string]any, error) {
		return callTool(t, srv, &mcp.Session{}, "update_settings",
			map[string]any{"changes": map[string]json.RawMessage{"tailnet": json.RawMessage(node)}})
	}

	out, err := update(`{"hostname":"box2"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.settings.Get().Tailnet; got.Hostname != "box2" || got.AuthKey != fakeNodeKey {
		t.Errorf("after a change of the name alone: name %q, key kept %v", got.Hostname, got.AuthKey == fakeNodeKey)
	}
	said, _ := json.Marshal(out)

	out, err = update(`{"authKey":"` + fakeNodeKey2 + `"}`)
	if err != nil {
		t.Fatal(err)
	}
	if a.settings.Get().Tailnet.AuthKey != fakeNodeKey2 {
		t.Errorf("the new value was not saved: %v", out)
	}
	more, _ := json.Marshal(out)
	all := string(said) + string(more) + strings.Join(*details, "\n")
	if strings.Contains(all, fakeNodeKey) || strings.Contains(all, fakeNodeKey2) {
		t.Error("a value is shown in an approval or an answer")
	}
	if len(*details) != 2 || !strings.Contains((*details)[1], "tailnet.authKey") {
		t.Errorf("the approval doesn't say what changes: %q", *details)
	}

	// Written back as it was read, also as a client that escapes it sends it.
	// A server of one's own takes a key of any form, so nothing else refuses it.
	if _, err := update(`{"controlUrl":"https://hs.example.com"}`); err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"••••", strings.Repeat(`\u2022`, 4)} {
		if _, err := update(`{"hostname":"box3","authKey":"` + hidden + `"}`); err == nil {
			t.Errorf("%s was taken for a value", hidden)
		}
		if _, err := callTool(t, srv, &mcp.Session{}, "update_settings",
			map[string]any{"changes": map[string]json.RawMessage{"extSecret": json.RawMessage(`"` + hidden + `"`)}}); err == nil {
			t.Errorf("extSecret: %s was taken for a value", hidden)
		}
	}
	if got := a.settings.Get(); got.Tailnet.AuthKey != fakeNodeKey2 || got.Tailnet.Hostname != "box2" || got.ExtSecret != "" {
		t.Error("a refused change was kept")
	}
}

// A setting named as a secret is in secretKeys, however deep it is: one
// added later fails here until it is.
func TestSecretKeysAreAll(t *testing.T) {
	secret := regexp.MustCompile(`(?i)secret|passw|token|authkey|apikey|privatekey|authentication|credential`)
	known := map[string]bool{}
	for _, k := range secretKeys {
		known[k] = true
	}
	found := 0
	var walk func(rt reflect.Type, at string)
	walk = func(rt reflect.Type, at string) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct {
			return
		}
		for i := range rt.NumField() {
			f := rt.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" || !f.IsExported() {
				continue
			}
			path := at
			if !f.Anonymous || name != "" {
				if name == "" {
					name = f.Name
				}
				path = strings.TrimPrefix(at+"."+name, ".")
				if secret.MatchString(name) {
					found++
					if !known[path] {
						t.Errorf("%s is not in secretKeys", path)
					}
				}
			}
			walk(f.Type, path)
		}
	}
	walk(reflect.TypeFor[settings.Settings](), "")
	if found != len(secretKeys) {
		t.Errorf("found %d secrets in the settings, secretKeys has %d", found, len(secretKeys))
	}
}

// A switch inside a group waits for the user as any other setting does.
func TestSettingsUpdateNestedAsks(t *testing.T) {
	a, asks, answer := mcpApp(t)
	on := true
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Tailnet.AutoLogin = &on }); err != nil {
		t.Fatal(err)
	}
	srv := a.mcpServer()
	off := map[string]any{"changes": map[string]any{"tailnet": map[string]any{"autoLogin": false}}}

	if _, err := callTool(t, srv, &mcp.Session{}, "update_settings", off); err == nil || *asks != 1 || !a.settings.Get().Tailnet.AutoLogins() {
		t.Errorf("refused: %v, asks %d, on %v", err, *asks, a.settings.Get().Tailnet.AutoLogins())
	}
	setPolicy(t, a, "deny")
	if _, err := callTool(t, srv, &mcp.Session{}, "update_settings", off); err == nil || *asks != 1 || !a.settings.Get().Tailnet.AutoLogins() {
		t.Errorf("deny: %v, asks %d, on %v", err, *asks, a.settings.Get().Tailnet.AutoLogins())
	}
	withCore(t, a)
	setPolicy(t, a, "ask")
	*answer = [2]bool{true, false}
	if _, err := callTool(t, srv, &mcp.Session{}, "update_settings", off); err != nil || *asks != 2 || a.settings.Get().Tailnet.AutoLogins() {
		t.Errorf("allowed: %v, asks %d, on %v", err, *asks, a.settings.Get().Tailnet.AutoLogins())
	}
}

func TestHideInLinks(t *testing.T) {
	for in, want := range map[string]string{
		"https://speed.example.com/__down?bytes=50000000": "https://speed.example.com/__down?bytes=50000000",
		"tls://1.1.1.1":                                       "tls://1.1.1.1",
		"me@example.com":                                      "me@example.com",
		"https://example.com/@scope/pkg":                      "https://example.com/@scope/pkg",
		"https://me:made-up@example.com/a":                    "https://••••@example.com/a",
		"https://made@up@example.com/a":                       "https://••••@example.com/a",
		"+.corp.example=https://made-up@dns.example.com/q":    "+.corp.example=https://••••@dns.example.com/q",
		"https://example.com/a?b=1&access_token=made-up&c=2":  "https://example.com/a?b=1&access_token=••••&c=2",
		"https://example.com/a?X-Amz-Signature=made-up#frag":  "https://example.com/a?X-Amz-Signature=••••#frag",
		`Get "https://example.com/a?TOKEN=made-up": no route`: `Get "https://example.com/a?TOKEN=••••": no route`,
	} {
		if got := hideInLinks(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// What signs in inside a link the user typed is hidden wherever the link is
// read, the rest of the link is not, and a change of it is said.
func TestLinksRead(t *testing.T) {
	const made = "made-up-9f3"
	a, _, _ := mcpApp(t)
	link := func(host string) string { return "https://me:" + made + "@" + host + "/x?token=" + made + "&n=1" }
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.TestURL, s.DownloadURL, s.GeoIPURL = link("test.example.com"), link("down.example.com"), link("geo.example.com")
		s.Nameservers = []string{link("dns.example.com"), "https://doh.pub/dns-query"}
		s.Tailnet.ControlURL = link("hs.example.com")
		s.RouteTargets = map[string][]routes.Target{"ai": {{Name: "site", URL: link("site.example.com")}}}
		s.Routing.AddRuleSet(s.Rules, "ai", "a set", link("rules.example.com"))
	}); err != nil {
		t.Fatal(err)
	}
	old := a.settings.Get()
	seen := ""
	for name, srv := range map[string]*mcp.Server{"mcp": a.mcpServer(), "http": a.mcpHTTPServer(), "cli": a.cliServer()} {
		for _, tool := range []string{"get_settings", "list_rules", "list_routes", "list_route_groups"} {
			out, err := callTool(t, srv, &mcp.Session{}, tool, nil)
			if err != nil {
				t.Fatal(name, tool, err)
			}
			b, _ := json.Marshal(out)
			seen += string(b)
			if strings.Contains(string(b), made) {
				t.Errorf("%s %s shows a link's login or key", name, tool)
			}
		}
	}
	for _, h := range []string{"test", "down", "geo", "dns", "hs", "site", "rules"} {
		if !strings.Contains(seen, "https://••••@"+h+".example.com/x?token=••••") {
			t.Errorf("the rest of the %s link is gone", h)
		}
	}

	// The same link with another login, in a value, a list and a group.
	next := old.Clone()
	swap := func(s string) string { return strings.ReplaceAll(s, made, "other-1c7") }
	next.GeoIPURL, next.Nameservers[0], next.Tailnet.ControlURL = swap(next.GeoIPURL), swap(next.Nameservers[0]), swap(next.Tailnet.ControlURL)
	diff := a.settingsDiff(old, next)
	all := strings.Join(diff, "\n")
	for _, k := range []string{"geoipUrl: ", "nameservers: ", "tailnet: "} {
		if !strings.Contains(all, k) {
			t.Errorf("the change of %s is not said: %q", k, diff)
		}
	}
	if strings.Contains(all, made) || strings.Contains(all, "other-1c7") {
		t.Errorf("the diff shows a link's login or key")
	}
	next = old.Clone()
	next.GeoIPURL = "https://geo.example.com/x?n=1&token=" + made
	last := next.Clone()
	last.GeoIPURL = swap(last.GeoIPURL)
	if d := a.settingsDiff(next, last); len(d) != 1 || strings.Contains(d[0], "1c7") {
		t.Errorf("a later parameter's change: %q", d)
	}
	if d := a.settingsDiff(old, old.Clone()); len(d) != 0 {
		t.Errorf("no change, yet %q", d)
	}

	// Read and written back, a link is not its hidden form.
	hidden := hideInLinks(old.GeoIPURL)
	if _, err := callTool(t, a.mcpServer(), &mcp.Session{}, "update_settings", map[string]any{"changes": map[string]any{"geoipUrl": hidden}}); err == nil || !strings.Contains(err.Error(), "hidden") {
		t.Errorf("the hidden form was taken: %v", err)
	}
	// A list of sites is replaced whole: one that stays keeps what it had.
	was := old.TargetsOf("ai")[0].URL
	list, err := siteList(old, "ai", []string{hideInLinks(was), "https://new.example.com"})
	if err != nil || len(list) != 2 || list[0].URL != was {
		t.Errorf("a site that stays: %v, kept %v", err, len(list) > 0 && list[0].URL == was)
	}
	if _, err := siteList(old, "ai", []string{"https://••••@elsewhere.example.com"}); err == nil {
		t.Error("a hidden form of no site was taken")
	}
	r := RouteView{Node: "n", Main: old.TargetsOf("ai")[0]}
	if b, _ := json.Marshal(mcpSites(Snapshot{}, r)); strings.Contains(string(b), made) {
		t.Error("a route's sites show a link's login or key")
	}
	if w := siteWords(old.TargetsOf("ai")); strings.Contains(w, made) {
		t.Error("the approval of sites shows a link's login or key")
	}
}

// settingsFields are the keys the settings have, as their struct says.
func settingsFields() (keys []string) {
	for _, f := range reflect.VisibleFields(reflect.TypeFor[settings.Settings]()) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.IsExported() && !f.Anonymous && name != "" && name != "-" {
			keys = append(keys, name)
		}
	}
	return keys
}

// Every setting is listed and can be changed whatever it is now: one that
// settings.json leaves out while it is empty (omitempty, omitzero) is read
// as empty, and what is read can be written back.
func TestSettingsKnownWhenEmpty(t *testing.T) {
	a, _, _ := mcpApp(t)
	empty := settings.Settings{MixedPort: a.settings.Get().MixedPort}
	for name, st := range map[string]settings.Settings{"defaults": a.settings.Get(), "empty": empty} {
		if _, err := a.settings.Update(func(s *settings.Settings) { *s = st.Clone() }); err != nil {
			t.Fatal(err)
		}
		out, err := callTool(t, a.mcpServer(), &mcp.Session{}, "get_settings", nil)
		if err != nil {
			t.Fatal(err)
		}
		read, can := out["settings"].(map[string]any), map[string]bool{}
		for _, k := range out["editable"].([]any) {
			can[k.(string)] = true
		}
		keys := settingsFields()
		if len(read) != len(keys) {
			t.Errorf("%s: %d settings are read, the struct has %d", name, len(read), len(keys))
		}
		for _, k := range keys {
			v, ok := read[k]
			if !ok {
				t.Errorf("%s: get_settings leaves out %s", name, k)
			}
			if slices.Contains(notEditable, k) {
				if can[k] {
					t.Errorf("%s: %s is said to be editable", name, k)
				}
				continue
			}
			if !can[k] {
				t.Errorf("%s: %s is not said to be editable", name, k)
			}
			b, _ := json.Marshal(v)
			patch, err := a.settingsPatch(map[string]json.RawMessage{k: b}, false, false)
			if err != nil {
				t.Errorf("%s: %s written back as %s: %v", name, k, b, err)
				continue
			}
			next := st.Clone()
			if err := json.Unmarshal(patch, &next); err != nil {
				t.Errorf("%s: %s: %v", name, k, err)
			}
			if d := a.settingsDiff(st, next); len(d) != 0 {
				t.Errorf("%s: %s written back as it was read changes %q", name, k, d)
			}
		}
		if _, err := a.settingsPatch(map[string]json.RawMessage{"traySpeedThreeLines": json.RawMessage("true")}, false, false); err == nil {
			t.Errorf("%s: a setting there is none of was taken", name)
		}
	}
}

// A setting that settings.json leaves out while it is empty is set, and
// emptied again: each is a change, said with the values it has.
func TestSettingsEmptyAndBack(t *testing.T) {
	a, _, _ := mcpApp(t)
	withCore(t, a)
	setPolicy(t, a, "allow")
	srv := a.mcpServer()
	for _, c := range []struct{ key, set, empty, said, saidBack string }{
		{"traySpeedTwoLines", `true`, `false`, "traySpeedTwoLines: false → true", "traySpeedTwoLines: true → false"},
		{"vpnOnDemand", `true`, `false`, "vpnOnDemand: false → true", "vpnOnDemand: true → false"},
		{"commonRegions", `["JP"]`, `[]`, "commonRegions: + JP", "commonRegions: − JP"},
		{"heroRoute", `"ai"`, `""`, `heroRoute: "" → ai`, `heroRoute: ai → ""`},
		{"nearby", `{"name":"desk"}`, `{"name":""}`, `"name":"desk"`, `"name":"desk"`},
		{"tailnet", `{"hostname":"box"}`, `{"hostname":""}`, `{"on":false} → {"hostname":"box","on":false}`, `{"hostname":"box","on":false} → {"on":false}`},
	} {
		for _, step := range [][2]string{{c.set, c.said}, {c.empty, c.saidBack}} {
			out, err := callTool(t, srv, &mcp.Session{}, "update_settings",
				map[string]any{"changes": map[string]json.RawMessage{c.key: json.RawMessage(step[0])}})
			if err != nil {
				t.Errorf("%s to %s: %v", c.key, step[0], err)
				continue
			}
			changed, _ := out["changed"].([]any)
			if len(changed) != 1 || !strings.Contains(changed[0].(string), step[1]) {
				t.Errorf("%s to %s: said %v, want %s", c.key, step[0], out, step[1])
			}
		}
		// What settings.json left out it leaves out again.
		if raw := secretRaw(a.settings.Get(), c.key); raw != "" {
			t.Errorf("%s: emptied, yet saved as %s", c.key, raw)
		}
	}
}
