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
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/gateway"
	"github.com/oboo/moho/internal/geodata"
	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/sysproxy"
)

// routingApp is an app on a real core with three nodes, on a port of its
// own and with the system proxy out of reach.
func routingApp(t *testing.T, prepare func(*settings.Settings)) (*App, map[string]NodeView) {
	t.Helper()
	if testing.Short() {
		t.Skip("starts the core")
	}
	saved := osProxy
	osProxy.enable = func(string, int, []string) error { t.Error("the test tried to enable the system proxy"); return nil }
	osProxy.disable = func() error { t.Error("the test tried to disable the system proxy"); return nil }
	osProxy.snapshot = func() (sysproxy.Saved, error) { return sysproxy.Saved{}, nil }
	osProxy.restore = func(context.Context, sysproxy.Saved) error {
		t.Error("the test tried to restore the system proxy")
		return nil
	}
	t.Cleanup(func() { osProxy = saved })
	savedGw := osGateway
	osGateway = func() gateway.System { return &gwFake{t: t} }
	t.Cleanup(func() { osGateway = savedGw })
	dir, err := os.MkdirTemp("", "mh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	if !exists(bundledCore()) {
		t.Skip("no core; run scripts/fetch-core.sh")
	}
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxies:\n  - {name: \"🇭🇰 香港 01\", type: direct}\n  - {name: \"JP-Tokyo-02\", type: direct}\n  - {name: \"🇺🇸 US (IEPL) 03\", type: direct}\n")
	}))
	t.Cleanup(sub.Close)
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	a.http = sub.Client()
	port, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.MixedPort = port
		if prepare != nil {
			prepare(s)
		}
	}); err != nil {
		t.Fatal(err)
	}
	a.copyGeo()
	if err := a.applyConfig(); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(a.shutdown)
	if _, err := a.addProvider(context.Background(), sub.URL+"/s"); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	nodes := map[string]NodeView{}
	for _, n := range a.snapshot().Nodes {
		if n.Where.Place != nil {
			nodes[n.Where.Place.Country] = n
		}
	}
	if len(nodes) != 3 {
		t.Fatalf("nodes: %+v", a.snapshot().Nodes)
	}
	return a, nodes
}

func coreProxies(t *testing.T, a *App) map[string]mihomo.Proxy {
	t.Helper()
	var px map[string]mihomo.Proxy
	if err := a.coreCall(5*time.Second, func(ctx context.Context, c *mihomo.Client) (err error) {
		px, err = c.Proxies(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return px
}

func routeOf(t *testing.T, a *App, id string) routes.Route {
	t.Helper()
	for _, r := range a.routes() {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no route %q", id)
	return routes.Route{}
}

func changeRouting(t *testing.T, a *App, fn func(*routes.Plan)) {
	t.Helper()
	if err := a.updateSettings(func(s *settings.Settings) { fn(&s.Routing) }); err != nil {
		t.Fatal(err)
	}
	a.refresh()
}

// TestStrategiesOnCore: each strategy on a real core, and what the page
// says about it.
func TestStrategiesOnCore(t *testing.T) {
	a, n := routingApp(t, nil)
	hk, jp, us := n["HK"].Name, n["JP"].Name, n["US"].Name
	ai := routeOf(t, a, "ai")
	pid := a.core.Status().PID

	// A fresh app is 自动最快 over everything.
	r := routeIn(a.snapshot(), "ai")
	if r.Policy.Mode != routes.ModeAuto || !r.Auto || r.Broken != "" {
		t.Fatalf("fresh: %+v", r)
	}

	// A range narrows what 自动 may pick.
	changeRouting(t, a, func(p *routes.Plan) { p.ChangePolicy("ai", func(q *routes.Policy) { q.Regions = []string{"HK"} }) })
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{hk}) {
		t.Errorf("range = %q", got)
	}
	if r = routeIn(a.snapshot(), "ai"); r.Node != hk || r.Broken != "" {
		t.Errorf("in range: %+v", r)
	}

	// A range with nothing in it is red, and doesn't widen.
	changeRouting(t, a, func(p *routes.Plan) { p.ChangePolicy("ai", func(q *routes.Policy) { q.Regions = []string{"ZZ"} }) })
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{"REJECT"}) {
		t.Errorf("empty range = %q", got)
	}
	if r = routeIn(a.snapshot(), "ai"); r.Broken == "" || r.Node != "" {
		t.Errorf("empty range: %+v", r)
	}
	if is := a.brokenIssue(r, a.snapshot().Nodes, 0); is == nil || is.Action != "fix:ai" {
		t.Errorf("issue for it: %+v", is)
	}

	// 顺序备用 is a position of the selector; the list itself is config.
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) { q.Regions, q.Order = nil, []string{jp, us} })
		p.SetStrategy("ai", routes.ModeOrder, "")
	})
	px := coreProxies(t, a)
	if px[routes.Group(ai)].Now != routes.Backup(ai) || px[routes.BackupStep(ai, 1)].All[0] != us {
		t.Errorf("order: selector %+v, step %+v", px[routes.Group(ai)], px[routes.BackupStep(ai, 1)])
	}
	if r = routeIn(a.snapshot(), "ai"); r.Node != jp {
		t.Errorf("order: node %q, want %q (%+v)", r.Node, jp, r)
	}

	// 固定节点, and the choice of strategy reloads nothing.
	changeRouting(t, a, func(p *routes.Plan) { p.SetStrategy("ai", routes.ModeFixed, us) })
	if now := coreProxies(t, a)[routes.Group(ai)].Now; now != us {
		t.Errorf("fixed: selector on %q", now)
	}
	if r = routeIn(a.snapshot(), "ai"); r.Node != us || r.Auto {
		t.Errorf("fixed: %+v", r)
	}

	// Picking a node under 自动最快 fixes on it, and that lasts.
	changeRouting(t, a, func(p *routes.Plan) { p.SetStrategy("ai", routes.ModeAuto, "") })
	if err := a.selectNode("ai", jp); err != nil {
		t.Fatal(err)
	}
	if q := a.settings.Get().Routing.Policy("ai"); q.Mode != routes.ModeFixed || q.Fixed != jp || len(q.Order) != 2 {
		t.Errorf("picked: %+v", q)
	}
	if a.core.Status().PID != pid {
		t.Errorf("the core restarted: %d → %d", pid, a.core.Status().PID)
	}
}

// TestRoutingStructureOnCore: a custom group gets its own selector, its
// rules reach the core's config, and deleting it hands them on.
func TestRoutingStructureOnCore(t *testing.T) {
	a, _ := routingApp(t, nil)
	var gid, sid string
	if err := a.updateSettings(func(s *settings.Settings) {
		probe := s.Routing.Clone()
		gid = probe.AddGroup(s.Rules, "工作")
		sid = probe.AddService(s.Rules, gid, "内网")
		s.Routing = probe
		s.Rules = append(s.Rules, routes.UserRule{Kind: routes.KindSuffix, Value: "corp.example", Route: gid, Service: sid})
	}); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	r := routeIn(a.snapshot(), gid)
	if r.Name != "工作" || r.Node == "" {
		t.Fatalf("custom group: %+v", r)
	}
	if _, ok := coreProxies(t, a)[gid]; !ok {
		t.Errorf("no selector named %q", gid)
	}
	if cfg := coreConfig(t, a); !strings.Contains(cfg, "DOMAIN-SUFFIX,corp.example,"+gid) {
		t.Errorf("rule not at the core:\n%s", cfg)
	}
	if err := a.updateSettings(func(s *settings.Settings) { s.Routing.DeleteGroup(s.Rules, gid, "media") }); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if _, ok := coreProxies(t, a)[gid]; ok {
		t.Error("the deleted group's selector stayed")
	}
	if cfg := coreConfig(t, a); !strings.Contains(cfg, "DOMAIN-SUFFIX,corp.example,"+routes.Group(routeOf(t, a, "media"))) {
		t.Errorf("rule not handed on:\n%s", cfg)
	}
}

func coreConfig(t *testing.T, a *App) string {
	t.Helper()
	b, err := os.ReadFile(a.core.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestAdoptSelections: settings from before strategies existed follow where
// the selector stands: a node means 固定节点, 自动 means 自动最快. The rules
// made before services stay in the group's 我添加的.
func TestAdoptSelections(t *testing.T) {
	old := routes.UserRule{Kind: routes.KindSuffix, Value: "old.example", Route: "ai"}
	a, n := routingApp(t, func(s *settings.Settings) { s.Rules = []routes.UserRule{old} })
	all := a.routes()
	sv, ok := routes.FindRule(all, old.Mihomo())
	if !ok || !sv.Mine || sv.Group != "ai" {
		t.Errorf("old rule landed in %+v", sv)
	}
	ai := routeOf(t, a, "ai")
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Routing = routes.Plan{} }); err != nil {
		t.Fatal(err)
	}
	if err := a.coreCall(5*time.Second, func(ctx context.Context, c *mihomo.Client) error {
		return c.Select(ctx, routes.Group(ai), n["JP"].Name)
	}); err != nil {
		t.Fatal(err)
	}
	a.adoptSelections()
	got := a.settings.Get().Routing
	if q := got.Policy("ai"); q.Mode != routes.ModeFixed || q.Fixed != n["JP"].Name {
		t.Errorf("ai adopted %+v", q)
	}
	if q := got.Policy(routes.Default); q.Mode != routes.ModeAuto {
		t.Errorf("default adopted %+v", q)
	}
}

// TestDefaultDirectInTheApp: going direct changes the core's config, what
// no rule matched counts as the default route, and it shows no exit node;
// in global mode the default route goes by its nodes again.
func TestDefaultDirectInTheApp(t *testing.T) {
	var off, on routes.Plan
	on.ChangePolicy(routes.Default, func(q *routes.Policy) { q.Direct = true })
	off.ChangePolicy(routes.Default, func(*routes.Policy) {})
	if routingCoreSame(off, on) {
		t.Error("going direct would not reach the core")
	}
	a, _ := routingApp(t, nil)
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy(routes.Default, func(q *routes.Policy) { q.Direct = true })
	})
	if cfg := coreConfig(t, a); !strings.Contains(cfg, "- MATCH,DIRECT") {
		t.Errorf("the core's rules:\n%s", cfg)
	}
	if got := a.routeOfGroup("DIRECT", "Match"); got != routes.Default {
		t.Errorf("unmatched traffic is on route %q", got)
	}
	if got := a.routeOfGroup("DIRECT", "GeoIP"); got != "direct" {
		t.Errorf("traffic a rule sent direct is on route %q", got)
	}
	snap := a.snapshot()
	if last := snap.Routes[len(snap.Routes)-1]; last.ID != routes.Default || !last.Direct || last.Node != "" {
		t.Errorf("last route: %+v", last)
	}
	if snap.Exit != nil {
		t.Errorf("an exit while going direct: %+v", snap.Exit)
	}
	if err := a.setMode("global"); err != nil {
		t.Fatal(err)
	}
	if r := routeIn(a.snapshot(), routes.Default); r.Direct || r.Node == "" {
		t.Errorf("global mode: %+v", r)
	}
	if now := coreProxies(t, a)["GLOBAL"].Now; now != "默认" {
		t.Errorf("global mode is on %q", now)
	}
}

// TestGroupDirectInTheApp: a route group that goes direct reaches the
// core, shows no node, and still counts its own traffic, by its group's
// name; what other rules send direct stays 直连's. Back on a node, it is on
// the one it was fixed to.
func TestGroupDirectInTheApp(t *testing.T) {
	var off, on routes.Plan
	on.ChangePolicy("ai", func(q *routes.Policy) { q.Direct = true })
	off.ChangePolicy("ai", func(*routes.Policy) {})
	if routingCoreSame(off, on) {
		t.Error("going direct would not reach the core")
	}
	a, n := routingApp(t, nil)
	changeRouting(t, a, func(p *routes.Plan) { p.PickNode("ai", n["JP"].Name) })
	if now := coreProxies(t, a)["AI 服务"].Now; now != n["JP"].Name {
		t.Fatalf("ai is on %q", now)
	}
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) { q.Direct = true })
	})
	cfg := coreConfig(t, a)
	if !strings.Contains(cfg, "- DOMAIN-SUFFIX,openai.com,AI 服务") || strings.Contains(cfg, "AI 服务·自动") {
		t.Errorf("the core's config:\n%s", cfg)
	}
	if g := coreProxies(t, a)["AI 服务"]; g.Now != "DIRECT" || len(g.All) != 1 {
		t.Errorf("the group in the core: %+v", g)
	}
	if got := a.routeOfGroup("AI 服务", "DomainSuffix"); got != "ai" {
		t.Errorf("the group's traffic is on route %q", got)
	}
	if got := a.routeOfGroup("DIRECT", "GeoIP"); got != "direct" {
		t.Errorf("traffic a rule sent direct is on route %q", got)
	}
	if r := routeIn(a.snapshot(), "ai"); !r.Direct || r.Node != "" {
		t.Errorf("ai: %+v", r)
	}
	if err := a.selectNode("ai", n["JP"].Name); err == nil {
		t.Error("a node chosen for a group that goes direct")
	}
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) { q.Direct = false })
	})
	if r := routeIn(a.snapshot(), "ai"); r.Direct || r.Node != n["JP"].Name {
		t.Errorf("ai back on a node: %+v", r)
	}
	if now := coreProxies(t, a)["AI 服务"].Now; now != n["JP"].Name {
		t.Errorf("back on a node, ai is on %q", now)
	}
}

// TestPickedNodesOnCore: nodes picked by hand are 自动最快's range, across
// regions, narrowed further by a region or source, kept by name, and a
// range of picks that are all gone is red without widening (#129).
func TestPickedNodesOnCore(t *testing.T) {
	a, n := routingApp(t, nil)
	hk, jp, us := n["HK"].Name, n["JP"].Name, n["US"].Name
	ai := routeOf(t, a, "ai")
	sorted := func(s ...string) []string { slices.Sort(s); return s }

	changeRouting(t, a, func(p *routes.Plan) { p.ChangePolicy("ai", func(q *routes.Policy) { q.Nodes = []string{hk, us} }) })
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, sorted(hk, us)) {
		t.Errorf("picked = %q", got)
	}
	if r := routeIn(a.snapshot(), "ai"); r.Broken != "" || r.Node == jp {
		t.Errorf("picked: %+v", r)
	}
	if w := scopeWord(a.settings.Get().Routing.Policy("ai"), func(id string) string { return id }); !strings.Contains(w, "2") {
		t.Errorf("in words: %q", w)
	}

	// A region narrows the picks; it doesn't add to them.
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) { q.Regions = []string{"US", "JP"} })
	})
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{us}) {
		t.Errorf("picked in US, JP = %q", got)
	}

	// Picks are names: one the subscription no longer has is skipped, and
	// when none is left the group is red rather than wider.
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) { q.Regions, q.Nodes = nil, []string{"gone‹x", jp} })
	})
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{jp}) {
		t.Errorf("with one gone = %q", got)
	}
	changeRouting(t, a, func(p *routes.Plan) { p.ChangePolicy("ai", func(q *routes.Policy) { q.Nodes = []string{"gone‹x"} }) })
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{"REJECT"}) {
		t.Errorf("all gone = %q", got)
	}
	if r := routeIn(a.snapshot(), "ai"); r.Broken != "scope" {
		t.Errorf("all gone: %+v", r)
	}

	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) {
			q.Regions, q.Nodes, q.ExceptNodes = []string{"JP", "US"}, []string{jp, "gone‹x"}, true
		})
	})
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{us}) {
		t.Errorf("excluding JP in JP, US = %q", got)
	}
	if picked := a.pickedBy(jp); slices.Contains(picked, routes.Title(ai)) {
		t.Errorf("an excluded node is reported as picked by %q", picked)
	}

	// 全部 again.
	changeRouting(t, a, func(p *routes.Plan) {
		p.ChangePolicy("ai", func(q *routes.Policy) { q.Regions, q.Nodes, q.ExceptNodes = nil, nil, false })
	})
	if got := coreProxies(t, a)[routes.Auto(ai)].All; len(got) != 3 {
		t.Errorf("all = %q", got)
	}
}

func TestInScopePicks(t *testing.T) {
	q := routes.Policy{Nodes: []string{"a‹p", "b‹q"}}
	for _, c := range []struct {
		name, provider, country string
		want                    bool
	}{{"a‹p", "p", "HK", true}, {"b‹q", "q", "", true}, {"c‹p", "p", "HK", false}} {
		if got := inScope(q, c.name, c.provider, c.country); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	q.Providers = []string{"q"}
	if inScope(q, "a‹p", "p", "HK") || !inScope(q, "b‹q", "q", "") {
		t.Error("a source narrows the picks")
	}
	if !q.Scoped() || (routes.Policy{}).Scoped() || withoutPicks(q).Nodes != nil {
		t.Error("Scoped / withoutPicks")
	}
}

// TestInScopeExcept (#272): a range that leaves a provider out takes every
// other's nodes, and says which it leaves out.
func TestInScopeExcept(t *testing.T) {
	q := routes.Policy{Providers: []string{"home"}, ExceptProviders: true}
	if inScope(q, "a‹home", "home", "CN") || !inScope(q, "b‹air", "air", "HK") {
		t.Error("except home")
	}
	if w := scopeWord(q, func(id string) string { return "回家" }); !strings.Contains(w, "不用 回家") {
		t.Errorf("scopeWord = %q", w)
	}
}

// TestInScopeExceptPicks: a hand-picked range can leave its picks out
// instead, which is what the phone's 排除所选 sets.
func TestInScopeExceptPicks(t *testing.T) {
	q := routes.Policy{Nodes: []string{"a‹p"}, ExceptNodes: true}
	if inScope(q, "a‹p", "p", "HK") || !inScope(q, "b‹p", "p", "HK") {
		t.Error("except the picked node")
	}
	if w := scopeWord(q, func(id string) string { return id }); !strings.Contains(w, "排除 1 个节点") {
		t.Errorf("scopeWord = %q", w)
	}
}

// TestHiddenNodesOnCore: a node removed from its Provider (#160) is gone
// from the core and from the ranges that picked it by hand; a range it was
// all of is red rather than wider, and restoring it makes the group whole.
func TestHiddenNodesOnCore(t *testing.T) {
	a, n := routingApp(t, nil)
	hk, us := n["HK"].Name, n["US"].Name
	ai := routeOf(t, a, "ai")
	pid := providerOf(hk)
	changeRouting(t, a, func(p *routes.Plan) { p.ChangePolicy("ai", func(q *routes.Policy) { q.Nodes = []string{hk, us} }) })

	picked, err := a.hideNode(hk, true)
	if err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if !slices.Contains(picked, routes.Title(ai)) {
		t.Errorf("picked by = %q", picked)
	}
	px := coreProxies(t, a)
	if _, ok := px[hk]; ok {
		t.Errorf("the core still has %q", hk)
	}
	if got := px[routes.Auto(ai)].All; !slices.Equal(got, []string{us}) {
		t.Errorf("range without it = %q", got)
	}
	snap := a.snapshot()
	if slices.ContainsFunc(snap.Nodes, func(v NodeView) bool { return v.Name == hk }) {
		t.Error("the page still lists it")
	}
	if i := slices.IndexFunc(snap.Providers, func(v ProviderView) bool { return v.ID == pid }); i < 0 || !slices.Equal(snap.Providers[i].Hidden, []string{display(hk)}) {
		t.Errorf("providers = %+v", snap.Providers)
	}

	if _, err := a.hideNode(us, true); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if got := coreProxies(t, a)[routes.Auto(ai)].All; !slices.Equal(got, []string{"REJECT"}) {
		t.Errorf("all removed = %q", got)
	}
	if r := routeIn(a.snapshot(), "ai"); r.Broken != "scope" {
		t.Errorf("all removed: %+v", r)
	}
	if q := a.settings.Get().Routing.Policy("ai"); !slices.Equal(q.Nodes, []string{hk, us}) {
		t.Errorf("the picks changed: %q", q.Nodes)
	}

	for _, node := range []string{hk, us} {
		if _, err := a.hideNode(node, false); err != nil {
			t.Fatal(err)
		}
	}
	a.refresh()
	if got := coreProxies(t, a)[routes.Auto(ai)].All; len(got) != 2 {
		t.Errorf("restored = %q", got)
	}
	if _, err := a.hideNode("no-marker", true); err == nil {
		t.Error("a node of no provider")
	}
}

// TestMoveProviderOnCore (#272): moving a provider first lists its nodes
// first, in the snapshot and in the core's groups; leaving it out of a
// range keeps the others' nodes, and one added later's too.
func TestMoveProviderOnCore(t *testing.T) {
	a, _ := routingApp(t, nil)
	first := a.providers.List()[0].ID
	p, err := a.providers.Add(context.Background(), nil, "trojan://pw@two.example:443#second-node")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.applyConfig(); err != nil {
		t.Fatal(err)
	}
	ai := routeOf(t, a, "ai")
	at := func(list []string) int {
		return slices.IndexFunc(list, func(n string) bool { return strings.Contains(n, "second-node") })
	}
	if got := coreProxies(t, a)[routes.Auto(ai)].All; at(got) != len(got)-1 {
		t.Errorf("before the move, the second's node isn't last: %q", got)
	}
	if err := a.moveProvider(p.ID, first); err != nil {
		t.Fatal(err)
	}
	snap := a.snapshot()
	if snap.Providers[0].ID != p.ID || !strings.Contains(snap.Nodes[0].Name, "second-node") {
		t.Errorf("snapshot after the move: %v / %v", snap.Providers[0].ID, snap.Nodes[0].Name)
	}
	if got := coreProxies(t, a)[routes.Auto(ai)].All; at(got) != 0 {
		t.Errorf("after the move, the second's node isn't first: %q", got)
	}

	// Leave the first provider out: only the second's node is in range.
	changeRouting(t, a, func(pl *routes.Plan) {
		pl.ChangePolicy("ai", func(q *routes.Policy) { q.Providers, q.ExceptProviders = []string{first}, true })
	})
	got := coreProxies(t, a)[routes.Auto(ai)].All
	if len(got) != 1 || !strings.Contains(got[0], "second-node") {
		t.Errorf("all but the first: %q", got)
	}
	if _, err := a.providers.Add(context.Background(), nil, "trojan://pw@three.example:443#third-node"); err != nil {
		t.Fatal(err)
	}
	if err := a.applyConfig(); err != nil {
		t.Fatal(err)
	}
	if got := coreProxies(t, a)[routes.Auto(ai)].All; len(got) != 2 {
		t.Errorf("a provider added later isn't in range: %q", got)
	}
}

// TestGeoRulesOnCore: the user's rules for GeoSite and GeoIP lists reach
// the core as it reads them, and one whose list the data doesn't hold is
// left out, where it would have made the core refuse the whole config.
func TestGeoRulesOnCore(t *testing.T) {
	a, _ := routingApp(t, nil)
	if !exists(filepath.Join(a.core.Dir, geodata.SiteFile)) {
		t.Skip("no GeoSite data; run scripts/fetch-core.sh")
	}
	old, oldHolds := routes.GeoLists, routes.GeoHolds
	t.Cleanup(func() { routes.GeoLists, routes.GeoHolds = old, oldHolds })
	geodata.Use(a.core.Dir)
	var add []routes.UserRule
	for _, text := range []string{"GEOSITE,YouTube,Proxy", "geosite:google@cn", "geoip:telegram"} {
		r, err := routes.ParseRule("", text, "ai")
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		add = append(add, r)
	}
	if r, err := routes.ParseRule(routes.KindGeo, "no-such-list", "ai"); err == nil {
		t.Fatalf("a list the data hasn't: %+v", r)
	}
	gone := routes.UserRule{Kind: routes.KindGeo, Value: "no-such-list", Route: "ai"} // saved before the data dropped it
	if err := a.updateSettings(func(s *settings.Settings) { s.Rules = append(append(s.Rules, add...), gone) }); err != nil {
		t.Fatalf("the core took the rules badly: %v", err)
	}
	cfg := coreConfig(t, a)
	ai := routes.Group(routeOf(t, a, "ai"))
	for _, want := range []string{"GEOSITE,youtube," + ai, "GEOSITE,google@cn," + ai, "GEOIP,telegram," + ai + ",no-resolve"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("no %q at the core:\n%s", want, cfg)
		}
	}
	if strings.Contains(cfg, "no-such-list") {
		t.Errorf("the list the data hasn't reached the core:\n%s", cfg)
	}
}
