package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// groupHit is a group pack whose service hit takes the test's host and
// openai.com, with a rule set and an app; more is put after its services.
func groupHit(site, more string) string {
	return `id: play
names: {en: Play}
group:
  names: {zh: 游戏, en: Games}
  policy: {strategy: {region: [JP]}, quic: block}
services:
  - id: hit
    names: {en: Hit}
    domains: [` + hitHost + `, openai.com]
    rulesets: [` + site + `/set.list]
    apps: {windows: [HitApp.exe], macos: [{name: HitApp.app}], linux: [hitapp]}
  - id: side
    names: {en: Side}
    domains: [side.example]
    rulesets: [` + site + `/set.list]
` + more
}

func noPacksLeft(t *testing.T, a *App) {
	t.Helper()
	if entries, _ := os.ReadDir(a.packs.Dir()); len(entries) != 0 {
		t.Fatalf("pack files left behind: %v", entries)
	}
	if s := a.settings.Get(); len(packIDs(s)) != 0 || len(a.ruleSetIDs(s)) != 0 {
		t.Fatalf("the settings name packs %v, rule sets %v", packIDs(s), a.ruleSetIDs(s))
	}
	if entries, _ := filepath.Glob(filepath.Join(a.ruleSets.Dir(), "play.*")); len(entries) != 0 {
		t.Fatalf("rule sets left behind: %v", entries)
	}
}

func openaiOff(a *App) bool {
	s, _ := serviceOf(a.routes(), "openai")
	return slices.ContainsFunc(s.Rules, func(r routes.Rule) bool { return r.Text == "DOMAIN-SUFFIX,openai.com" && r.Off })
}

// TestGroupPackInTheCore: a group pack imported from a link makes its
// group and services in one change and decides connections in the real
// core. An update changes rules only: new apps and services wait for a
// yes, and one left out goes. A backup carries it; deleting it gives back
// what it took, and its group comes back with its settings.
func TestGroupPackInTheCore(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newPackSite(t, "")
	site.set(groupHit(site.srv.URL, ""))
	a.http = site.srv.Client()
	ctx := context.Background()
	link := site.srv.URL + "/hit.yaml"
	before := a.settings.Get().Routing.Clone()

	f, err := a.checkPack(ctx, link)
	if err != nil || f.Pack == nil {
		t.Fatalf("check: %v %v", err, f.Findings)
	}
	noPacksLeft(t, a) // asked about and cancelled

	yes := true
	gid, err := a.importPack(ctx, f, packChoice{Policy: &routes.Policy{Mode: routes.ModeAuto, Regions: []string{"JP"}}, QUIC: &yes})
	if err != nil {
		t.Fatal(err)
	}
	g := routeOf(t, a, gid)
	if g.Pack != "play" || !g.Policy.BlockQUIC || !slices.Equal(g.Policy.Regions, []string{"JP"}) {
		t.Fatalf("its group: %+v", g)
	}
	if got := len(a.settings.Get().Routing.Groups) - len(before.GroupOrder()); got != 1 {
		t.Fatalf("%d new groups", got)
	}
	hit, ok := serviceOf(a.routes(), "play/hit")
	if !ok || hit.Group != gid || !openaiOff(a) {
		t.Fatalf("its service: %+v, openai.com taken: %v", hit, openaiOff(a))
	}
	if rule, payload := hitOf(t, a); !strings.EqualFold(rule, "DomainSuffix") || payload != hitHost {
		t.Fatalf("the core matched %s %s", rule, payload)
	}
	if refs := a.ruleSetRefs(a.settings.Get()); len(refs) != 2 || refs[0].ID != "play.hit.1" {
		t.Fatalf("the core's rule sets: %+v", refs)
	}
	if _, err := a.importPack(ctx, f, packChoice{}); err == nil {
		t.Fatal("imported twice")
	}

	// The user's changes: a rule off, Side moved, with a rule of their own
	// in the group. The update adds a site, an app and a service.
	err = a.updateSettings(func(s *settings.Settings) {
		s.Routing.ToggleRule("play/hit", "DOMAIN-SUFFIX,openai.com")
		s.Routing.MoveService(s.Rules, "play/side", "dev")
		s.Rules = append(s.Rules, routes.UserRule{Kind: routes.KindSuffix, Value: "mine.example", Route: gid})
	})
	if err != nil {
		t.Fatal(err)
	}
	next := groupHit(site.srv.URL, "  - {id: late, names: {en: Late}, domains: [late.example], rulesets: ["+site.srv.URL+"/set.list], apps: {windows: [Late.exe], macos: [{name: Late.app}], linux: [late]}}\n")
	next = strings.NewReplacer("openai.com]", "openai.com, more.example]", "[HitApp.exe]", "[HitApp.exe, NewApp.exe]", "[{name: HitApp.app}]", "[{name: HitApp.app}, {name: NewApp.app}]", "[hitapp]", "[hitapp, newapp]", "quic: block", "quic: allow").Replace(next)
	site.set(next)
	if err := a.updatePack(ctx, "play"); err != nil {
		t.Fatal(err)
	}
	hit, _ = serviceOf(a.routes(), "play/hit")
	live, newApp := liveTexts(hit), thisApp("NewApp")
	if !slices.Contains(live, "DOMAIN-SUFFIX,more.example") || slices.Contains(live, "DOMAIN-SUFFIX,openai.com") || slices.Contains(live, appRule(newApp)) {
		t.Fatalf("after the update: %q", live)
	}
	if side, _ := serviceOf(a.routes(), "play/side"); side.Group != "dev" || !routeOf(t, a, gid).Policy.BlockQUIC {
		t.Fatal("the update changed what the user set")
	}
	if _, ok := serviceOf(a.routes(), "play/late"); ok {
		t.Fatal("the new service is used before a yes")
	}
	if _, ok := a.ruleSets.Get("play.late.1"); ok {
		t.Fatal("the new service's rule set was fetched before a yes")
	}
	v := a.snapshot().Packs["play"]
	if len(v.Pending) != 3 || len(v.Waiting) != 1 || v.Waiting[0].ID != "late" || v.Waiting[0].Sets != 1 || v.Name == "" {
		t.Fatalf("what waits: %+v", v)
	}
	if err := a.agreePackApps("play/hit"); err != nil {
		t.Fatal(err)
	}
	if err := a.agreePackServices(ctx, "play", "late"); err != nil {
		t.Fatal(err)
	}
	hit, _ = serviceOf(a.routes(), "play/hit")
	late, ok := serviceOf(a.routes(), "play/late")
	if !slices.Contains(liveTexts(hit), appRule(newApp)) || !ok || late.Group != gid || !slices.Contains(liveTexts(late), appRule(thisApp("Late"))) {
		t.Fatalf("agreed: %q, %+v", liveTexts(hit), late)
	}
	if v := a.snapshot().Packs["play"]; len(v.Pending)+len(v.Waiting) != 0 {
		t.Fatalf("still waiting: %+v", v)
	}
	if _, ok := a.ruleSets.Get("play.late.1"); !ok {
		t.Fatal("the new service's rule set isn't there")
	}

	// A backup carries all of it.
	backup := filepath.Join(t.TempDir(), "c.bowel")
	if err := a.exportConfig(backup, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.removePack("play/hit"); err != nil { // any of its services takes the pack
		t.Fatal(err)
	}
	noPacksLeft(t, a)
	if openaiOff(a) {
		t.Fatal("OpenAI didn't get openai.com back")
	}
	if r := a.settings.Get().Rules; r[len(r)-1].Route != routes.Default {
		t.Fatalf("the user's rule: %+v", r)
	}
	if err := a.importConfig(backup, ""); err != nil {
		t.Fatal(err)
	}
	late, ok = serviceOf(a.routes(), "play/late")
	if !ok || late.Missing || late.Group != gid || routeOf(t, a, gid).Pack != "play" {
		t.Fatalf("restored from the backup: %+v", late)
	}
	if _, ok := a.ruleSets.Get("play.hit.1"); !ok {
		t.Fatal("its rule set didn't come back")
	}

	// An update that leaves services out: Late, in the group, goes; Side,
	// which the user moved, stays as theirs, its rule set too.
	short := next[:strings.Index(next, "  - id: side")]
	site.set(short)
	if err := a.updatePack(ctx, "play"); err != nil {
		t.Fatal(err)
	}
	if _, ok := serviceOf(a.routes(), "play/late"); ok {
		t.Fatal("a service the pack dropped is still there")
	}
	plan := a.settings.Get().Routing
	i := slices.IndexFunc(plan.Services, func(s routes.ServiceConf) bool { return s.Source == site.srv.URL+"/set.list" })
	if i < 0 || plan.Services[i].Group != "dev" {
		t.Fatalf("Side's rule set isn't the user's: %+v", plan.Services)
	}
	if _, ok := a.ruleSets.Get(plan.Services[i].ID); !ok {
		t.Fatal("its file wasn't copied")
	}
	if !slices.ContainsFunc(a.settings.Get().Rules, func(r routes.UserRule) bool { return r.Value == "side.example" && r.Route == "dev" }) {
		t.Fatal("Side's site isn't the user's")
	}
	if err := a.updateSettings(func(s *settings.Settings) { s.Rules = s.Routing.RemoveService(s.Rules, plan.Services[i].ID) }); err != nil {
		t.Fatal(err)
	}

	// Deleted and brought back from its link, with its settings.
	if err := a.removeGroupPack("play"); err != nil {
		t.Fatal(err)
	}
	rec, ok := a.settings.Get().Routing.Deleted(gid)
	if !ok || rec.Source != link || !a.settings.Get().Routing.Uninstalled(gid) {
		t.Fatalf("record %+v %v", rec, ok)
	}
	f, err = a.fetchRemovedPack(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	back, err := a.importPack(ctx, f, packChoice{Restore: &packRestore{Group: gid, Keep: true, MoveBack: true}})
	if err != nil || back != gid {
		t.Fatalf("back as %s: %v", back, err)
	}
	g = routeOf(t, a, gid)
	if !g.Policy.BlockQUIC || !slices.Equal(g.Policy.Regions, []string{"JP"}) || !openaiOff(a) {
		t.Fatalf("not as it was: %+v", g.Policy)
	}
	if !slices.ContainsFunc(a.settings.Get().Rules, func(r routes.UserRule) bool { return r.Value == "mine.example" && r.Route == gid }) {
		t.Fatal("the user's rule didn't move back")
	}
	if _, err := a.importPack(ctx, f, packChoice{Restore: &packRestore{Group: gid}}); err == nil {
		t.Fatal("restored twice")
	}
}

// A change the settings refuse leaves the pack as it was: an import
// nothing behind it.
func TestGroupPackImportUndone(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newPackSite(t, "")
	site.set(groupHit(site.srv.URL, ""))
	a.http = site.srv.Client()
	ctx := context.Background()
	f, err := a.checkPack(ctx, site.srv.URL+"/hit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.importPack(ctx, f, packChoice{Policy: &routes.Policy{Mode: "no such mode"}}); err == nil {
		t.Fatal("a policy that can't be was taken")
	}
	noPacksLeft(t, a)
	if openaiOff(a) {
		t.Fatal("openai.com was taken")
	}
	if _, err := a.importPack(ctx, f, packChoice{Restore: &packRestore{Group: "g9"}}); err == nil {
		t.Fatal("restored a group that was never deleted")
	}
	noPacksLeft(t, a)
}

// A group pack from the gallery follows it, and is fetched from it again
// to bring its group back.
func TestGalleryGroupPack(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	body := func(version, more string) string {
		return "format: 1\nid: play\nversion: " + version + "\nnames: {en: Play}\ngroup: {names: {en: Games}}\nservices:\n  - {id: hit, names: {en: Hit}, domains: [" + hitHost + more + "]}\n"
	}
	site := newGallerySite(t, map[string]string{"play": body("1.0.0", "")})
	a.http = site.srv.Client()
	useGallery(t, a, site)
	ctx := context.Background()
	fetch := func() *pack.Fetched {
		idx, err := a.galleryPacks(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		e, _ := idx.Find("play")
		f, err := a.fetchGalleryPack(ctx, e)
		if err != nil || f.Pack == nil {
			t.Fatalf("fetch: %v", err)
		}
		return f
	}
	gid, err := a.importPack(ctx, fetch(), packChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if sv, v, ok := a.galleryInstalled("play"); !ok || v != "1.0.0" || sv.Group != gid {
		t.Fatalf("installed: %+v %s %v", sv, v, ok)
	}
	site.publish(t, map[string]string{"play": body("1.1.0", ", more.example")})
	if err := a.updatePack(ctx, "play"); err != nil {
		t.Fatal(err)
	}
	if sv, _ := serviceOf(a.routes(), "play/hit"); !slices.Contains(liveTexts(sv), "DOMAIN-SUFFIX,more.example") {
		t.Fatalf("not updated: %q", liveTexts(sv))
	}
	if err := a.removeGroupPack("play"); err != nil {
		t.Fatal(err)
	}
	rec, _ := a.settings.Get().Routing.Deleted(gid)
	f, err := a.fetchRemovedPack(ctx, rec)
	if err != nil || f.Gallery != "play" {
		t.Fatalf("again: %v %+v", err, f)
	}
	if back, err := a.importPack(ctx, f, packChoice{Restore: &packRestore{Group: gid, Keep: true}}); err != nil || back != gid {
		t.Fatalf("back as %s: %v", back, err)
	}
}
