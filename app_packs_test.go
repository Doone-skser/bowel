package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// packSite serves a pack at /hit.yaml, which can change, and a rule set at
// /set.list, over https as a pack's link must be.
type packSite struct {
	mu   sync.Mutex
	body string
	srv  *httptest.Server
}

func newPackSite(t *testing.T, body string) *packSite {
	t.Helper()
	s := &packSite{body: body}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch r.URL.Path {
		case "/hit.yaml":
			_, _ = io.WriteString(w, s.body)
		case "/set.list":
			_, _ = io.WriteString(w, "DOMAIN-SUFFIX,set.example\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *packSite) set(body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body = body
}

func hitPack(site string) string {
	return `name: Hit
domains: [` + hitHost + `, openai.com]
rulesets: [` + site + `/set.list]
apps:
  windows: [HitApp.exe]
  macos: [{name: HitApp.app}]
  linux: [hitapp]
policy: {group: new, lock: true, strategy: {region: [JP]}, quic: block, udp: true}
`
}

func liveTexts(s routes.Service) []string {
	var out []string
	for _, l := range s.Live() {
		out = append(out, l.Text)
	}
	return out
}

func appRule(app string) string {
	return routes.UserRule{Kind: routes.KindApp, Value: app}.Mihomo()
}

// thisApp is the name the test pack gives its app on this platform.
func thisApp(base string) string {
	switch pack.Platform {
	case "windows":
		return base + ".exe"
	case "macos":
		return base + ".app"
	}
	return strings.ToLower(base)
}

// TestPackInTheCore: a service pack imported from a link decides
// connections in the real core, in a group of its own with the policy the
// user confirmed, its sites taken from OpenAI. An update changes its rules
// and not the user's changes, an app it adds waits for a yes, a backup
// carries it, and removing it leaves nothing behind.
func TestPackInTheCore(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newPackSite(t, "")
	site.set(hitPack(site.srv.URL))
	a.http = site.srv.Client()
	ctx := context.Background()

	f, err := a.checkPack(ctx, site.srv.URL+"/hit.yaml")
	if err != nil || f.Pack == nil {
		t.Fatalf("check: %v %v", err, f.Findings)
	}
	// Asked about and not confirmed, nothing is there (取消).
	if len(a.packs.IDs()) != 0 || len(packIDs(a.settings.Get())) != 0 {
		t.Fatal("checking a pack installed it")
	}

	// Not locked: a lock while takeover is off would guard the system
	// proxy, which a test leaves alone.
	yes, no := true, false
	sid, err := a.importPack(ctx, f, packChoice{Policy: &routes.Policy{Mode: routes.ModeAuto, Regions: []string{"JP"}}, Lock: &no, QUIC: &yes})
	if err != nil {
		t.Fatal(err)
	}
	all := a.routes()
	sv, ok := serviceOf(all, sid)
	if !ok || sv.Pack != "hit" {
		t.Fatalf("no service %s", sid)
	}
	g := routeOf(t, a, sv.Group)
	if routes.Title(g) != "Hit" || g.Locked || !g.Policy.BlockQUIC || g.Policy.Mode != routes.ModeAuto || !slices.Equal(g.Policy.Regions, []string{"JP"}) {
		t.Fatalf("its group: %q locked %v quic %v %+v", routes.Title(g), g.Locked, g.Policy.BlockQUIC, g.Policy)
	}
	if rule, payload := hitOf(t, a); !strings.EqualFold(rule, "DomainSuffix") || payload != hitHost {
		t.Fatalf("the core matched %s %s", rule, payload)
	}
	if m, ok := serviceOf(all, sid); !ok || len(m.Sets) != 1 {
		t.Fatal("its rule set")
	}
	if _, ok := a.ruleSets.Get(sid + ".1"); !ok {
		t.Fatal("its rule set wasn't fetched")
	}
	if refs := a.ruleSetRefs(a.settings.Get()); len(refs) != 1 || refs[0].ID != sid+".1" {
		t.Fatal("the core isn't given its rule set")
	}
	var lines []string
	for _, l := range routes.Lines(all, a.settings.Get().Rules) {
		if l.Route == g.ID {
			lines = append(lines, l.Text)
		}
	}
	want := []string{appRule(thisApp("HitApp")), "DOMAIN-SUFFIX," + hitHost, "DOMAIN-SUFFIX,openai.com", "RULE-SET," + routes.RuleSetProvider(sid+".1") + ",no-resolve"}
	if pack.Platform != "windows" && pack.Platform != "macos" && pack.Platform != "linux" {
		want = want[1:]
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("its lines %q, want %q", lines, want)
	}
	openai, _ := serviceOf(all, "openai")
	if !slices.ContainsFunc(openai.Rules, func(r routes.Rule) bool { return r.Text == "DOMAIN-SUFFIX,openai.com" && r.Off }) {
		t.Fatal("OpenAI still has openai.com")
	}
	if _, err := a.importPack(ctx, f, packChoice{}); err == nil {
		t.Fatal("imported twice")
	}

	// The user's changes, then an update that adds a site and an app and
	// asks for no lock any more.
	if err := a.updateSettings(func(s *settings.Settings) { s.Routing.ToggleRule(sid, "DOMAIN-SUFFIX,openai.com") }); err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(hitPack(site.srv.URL), "openai.com]", "openai.com, more.example]", 1)
	next = strings.NewReplacer("[HitApp.exe]", "[HitApp.exe, NewApp.exe]", "[{name: HitApp.app}]", "[{name: HitApp.app}, {name: NewApp.app}]", "[hitapp]", "[hitapp, newapp]", "quic: block", "quic: allow").Replace(next)
	site.set(next)
	if err := a.updatePack(ctx, "hit"); err != nil {
		t.Fatal(err)
	}
	sv, _ = serviceOf(a.routes(), sid)
	live := liveTexts(sv)
	if !slices.Contains(live, "DOMAIN-SUFFIX,more.example") || slices.Contains(live, "DOMAIN-SUFFIX,openai.com") {
		t.Fatalf("after the update: %q", live)
	}
	if !routeOf(t, a, sv.Group).Policy.BlockQUIC {
		t.Fatal("the update changed the policy")
	}
	newApp := thisApp("NewApp")
	if !slices.Equal(sv.Pending, []string{newApp}) || slices.Contains(live, appRule(newApp)) {
		t.Fatalf("the new app is used before a yes: pending %q, live %q", sv.Pending, live)
	}
	if v := a.snapshot().Packs["hit"]; len(v.Pending) != 3 {
		t.Fatalf("pending on every platform: %+v", v)
	}
	if err := a.agreePackApps("hit"); err != nil {
		t.Fatal(err)
	}
	sv, _ = serviceOf(a.routes(), sid)
	if len(sv.Pending) != 0 || !slices.Contains(liveTexts(sv), appRule(newApp)) {
		t.Fatalf("agreed: pending %q, live %q", sv.Pending, liveTexts(sv))
	}

	// A backup carries the pack, its rule set and the user's changes.
	backup := filepath.Join(t.TempDir(), "c.bowel")
	if err := a.exportConfig(backup, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.removePack(sid); err != nil {
		t.Fatal(err)
	}
	if ids := a.packs.IDs(); len(ids) != 0 {
		t.Fatalf("left behind: %v", ids)
	}
	if entries, _ := os.ReadDir(a.packs.Dir()); len(entries) != 0 {
		t.Fatalf("files left behind: %v", entries)
	}
	if _, ok := a.ruleSets.Get(sid + ".1"); ok {
		t.Fatal("its rule set is left")
	}
	openai, _ = serviceOf(a.routes(), "openai")
	if slices.ContainsFunc(openai.Rules, func(r routes.Rule) bool { return r.Off }) {
		t.Fatal("OpenAI didn't get openai.com back")
	}
	if err := a.importConfig(backup, ""); err != nil {
		t.Fatal(err)
	}
	sv, ok = serviceOf(a.routes(), sid)
	if !ok || sv.Missing || slices.Contains(liveTexts(sv), "DOMAIN-SUFFIX,openai.com") || !slices.Contains(liveTexts(sv), "DOMAIN-SUFFIX,more.example") {
		t.Fatalf("restored: %+v", sv)
	}
	if _, ok := a.ruleSets.Get(sid + ".1"); !ok {
		t.Fatal("its rule set didn't come back")
	}
}

// A pack pasted where a rule set is asked for is told apart, and a rule
// list is not taken for one.
func TestIsPack(t *testing.T) {
	if !isPack("https://x.example/p.yaml", []byte("name: X\ndomains: [x.example]\n")) {
		t.Error("a pack")
	}
	for _, data := range []string{"payload:\n  - x.example\n", "DOMAIN-SUFFIX,x.example\n", "rules:\n  - DOMAIN,x.example,DIRECT\n", "name: X\ndomains: [x.example]\nproxies: []\n"} {
		if isPack("https://x.example/p.yaml", []byte(data)) {
			t.Errorf("not a pack: %q", data)
		}
	}
	if isPack("https://x.example/c.yaml#rules=Proxy", []byte("name: X\ndomains: [x.example]\n")) {
		t.Error("a config's target is a rule set")
	}
}
