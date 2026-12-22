package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// meshSub is the setup of issue #695: a group whose node reaches a private
// network only, and one for the internet. Auto is chosen in by the core, with
// a status only its own URL gives.
const meshSub = `proxies:
  - {name: EasyTier, type: direct}
  - {name: Exit, type: direct}
proxy-groups:
  - {name: MESH, type: select, proxies: [EasyTier]}
  - {name: AWG, type: select, proxies: [Exit]}
  - {name: Auto, type: fallback, proxies: [EasyTier, Exit], url: "http://127.0.0.1:9/", interval: 300, expected-status: 204}
rules:
  - DOMAIN-SUFFIX,mesh.example,MESH
  - DOMAIN-SUFFIX,auto.example,Auto
  - MATCH,AWG
`

// TestImportedGroupTestURL: one group of an imported config is given a test
// URL of its own, from the command line; its test and its state go by that,
// any HTTP answer being up, while the others stay on the settings' URL, which
// nothing here answers. It stays through updates of the config and is the
// group's again when its name comes back; the config's file is never changed.
func TestImportedGroupTestURL(t *testing.T) {
	a, _, run, _, _ := groupsApp(t)
	ctx := context.Background()
	refused := httptest.NewServer(nil)
	refused.Close() // a port nothing listens on
	if err := a.updateSettings(func(s *settings.Settings) {
		s.TestURL, s.RouteTargets = refused.URL+"/204", map[string][]routes.Target{routes.Default: {{Name: "gone", URL: refused.URL + "/204"}}}
	}); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	mesh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(mesh.Close)
	var body atomic.Value
	body.Store(meshSub)
	conf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body.Load().(string)) }))
	t.Cleanup(conf.Close)
	v, err := a.addProvider(ctx, conf.URL+"/full")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.setImportedRouting(v.ID); err != nil {
		t.Fatal(err)
	}
	a.refresh()

	// down says whether the news is that group's node fails, which takes two
	// failures in a row. test has three rounds for it: the first may join a
	// test that was already running, from before what the test here changed.
	route := func(group string) RouteView {
		for _, r := range a.snapshot().Routes {
			if r.Group == group {
				return r
			}
		}
		t.Fatalf("no route of group %s", group)
		return RouteView{}
	}
	test := func(group string) {
		t.Helper()
		for range 3 {
			if err := a.testGroup(ctx, group); err != nil {
				t.Fatal(err)
			}
		}
	}
	down := func(group string) bool {
		snap := a.snapshot()
		var only []RouteView
		for _, r := range snap.Routes {
			if r.Group == group {
				only = append(only, r)
			}
		}
		if snap.Routes = only; len(only) == 0 {
			t.Fatalf("no route of group %s", group)
		}
		_, all := a.judgeAll(true, a.settings.Get(), a.core.Status(), Takeover{}, snap, nil)
		for _, is := range all {
			if strings.HasPrefix(is.Text, only[0].Name+":") && is.Short == "Node down" {
				return true
			}
		}
		return false
	}
	test("MESH")
	test("AWG")
	if !down("MESH") || !down("AWG") {
		t.Fatalf("on a URL nothing answers: MESH down %v, AWG down %v; want both", down("MESH"), down("AWG"))
	}
	awg, was := route("AWG").Main, route("MESH").Main

	// Refused while nothing answers on it, and set when something does.
	if code, _, errOut := run("", "route", "sites", "MESH", refused.URL); code == 0 || !strings.Contains(errOut, "didn't answer") {
		t.Errorf("a URL nothing answers: %d %q", code, errOut)
	}
	if code, _, errOut := run("", "route", "sites", "MESH", mesh.URL, mesh.URL+"/2"); code == 0 || !strings.Contains(errOut, "one test URL") {
		t.Errorf("two URLs: %d %q", code, errOut)
	}
	if a.settings.Get().ImportedTestURLs != nil {
		t.Errorf("saved all the same: %v", a.settings.Get().ImportedTestURLs)
	}
	if code, out, errOut := run("", "route", "sites", "MESH", mesh.URL); code != 0 || !strings.Contains(out, mesh.URL) {
		t.Fatalf("route sites MESH: %d %q %q", code, out, errOut)
	}
	if got := a.settings.Get().GroupTestURL(v.ID, "MESH"); got != mesh.URL {
		t.Fatalf("saved %q", got)
	}
	if code, out, _ := run("", "route", "sites", "MESH"); code != 0 || !strings.Contains(out, mesh.URL) {
		t.Errorf("read back: %d %q", code, out)
	}
	if code, out, _ := run("", "route", "sites", "AWG"); code != 0 || !strings.Contains(out, "default") {
		t.Errorf("AWG: %d %q", code, out)
	}

	// Its 401 is an answer: up. AWG is as it was.
	before := hits.Load()
	for range 2 { // the first may join a test already running, as above
		if err := a.testRoute(ctx, route("MESH").ID); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() == before {
		t.Error("the route's test didn't go to the group's URL")
	}
	if r := route("MESH"); r.Main.URL != mesh.URL || len(r.Sites) != 0 || down("MESH") {
		t.Errorf("MESH: %+v, down %v", r.Main, down("MESH"))
	}
	for _, n := range a.snapshot().Nodes {
		if r := route("MESH"); n.Name == r.Node {
			if n = n.On(r.ID); !n.Tested || n.Delay == 0 {
				t.Errorf("MESH's node: %+v", n.Routes[r.ID])
			}
		}
	}
	test("AWG")
	if r := route("AWG"); r.Main != awg || !down("AWG") {
		t.Errorf("AWG changed: %+v, down %v", r.Main, down("AWG"))
	}

	// A group the core chooses in is tested on it by the core too, without
	// the status that was its old URL's.
	inCore := func(group string) map[string]any {
		var cfg struct {
			Groups []map[string]any `yaml:"proxy-groups"`
		}
		b, err := os.ReadFile(a.core.ConfigPath())
		if err == nil {
			err = yaml.Unmarshal(b, &cfg)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range cfg.Groups {
			if g["name"] == group {
				return g
			}
		}
		t.Fatalf("no group %s in the core's config", group)
		return nil
	}
	if g := inCore("Auto"); g["url"] != "http://127.0.0.1:9/" || g["expected-status"] != 204 {
		t.Errorf("Auto isn't tested as its config says: %v", g)
	}
	if err := a.setGroupURL("Auto", mesh.URL+"/auto"); err != nil {
		t.Fatal(err)
	}
	if g := inCore("Auto"); g["url"] != mesh.URL+"/auto" || g["expected-status"] != nil {
		t.Errorf("Auto in the core: %v", g)
	}

	// An update of the config keeps it, whatever else it changes.
	file := func() string { b, _ := os.ReadFile(a.providers.Path(v.ID)); return string(b) }
	next := strings.Replace(meshSub, "rules:", "  - {name: New, type: select, proxies: [Exit]}\nrules:\n  - DOMAIN-SUFFIX,new.example,New", 1)
	body.Store(next)
	if err := a.updateProvider(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if r := route("MESH"); r.Main.URL != mesh.URL {
		t.Errorf("after an update MESH is tested on %q", r.Main.URL)
	}
	if strings.Contains(file(), mesh.URL) || !strings.Contains(file(), "name: MESH") {
		t.Error("the config's file was changed")
	}
	// Renamed, it is another group; its name back, so is its URL.
	body.Store(strings.ReplaceAll(next, "MESH", "MESH2"))
	if err := a.updateProvider(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if r := route("MESH2"); r.Main != was {
		t.Errorf("the renamed group took the old one's: %+v", r.Main)
	}
	body.Store(next)
	if err := a.updateProvider(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if r := route("MESH"); r.Main.URL != mesh.URL {
		t.Errorf("its name back, MESH is tested on %q", r.Main.URL)
	}

	// The state follows the endpoint down as well.
	mesh.Close()
	test("MESH")
	if !down("MESH") {
		t.Error("nothing answers on the group's URL, and it reads as up")
	}

	// Taken back, and gone with the provider.
	if code, out, errOut := run("", "route", "sites", "MESH", "--reset"); code != 0 || !strings.Contains(out, "default") {
		t.Errorf("reset: %d %q %q", code, out, errOut)
	}
	if r := route("MESH"); r.Main != was {
		t.Errorf("reset: %+v", r.Main)
	}
	if a.settings.Get().GroupTestURL(v.ID, "Auto") == "" {
		t.Error("the reset took Auto's too")
	}
	if err := a.deleteProvider(v.ID); err != nil {
		t.Fatal(err)
	}
	if left := a.settings.Get().ImportedTestURLs; len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// TestImportedGroupTestURLMerged: merged under the user's rules, the
// config's groups can be given one too, one that no route stands for
// included, and bowel's own groups keep their sites.
func TestImportedGroupTestURLMerged(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the core")
	}
	a, _, _ := importedApp(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(site.Close)
	conf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, meshSub) }))
	t.Cleanup(conf.Close)
	v, err := a.addProvider(context.Background(), conf.URL+"/full")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.setRouting(v.ID, true); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	srv, s := a.mcpServer(), &mcp.Session{}
	setPolicy(t, a, "allow")
	for _, g := range []string{"MESH", routes.Default} {
		if out, err := callTool(t, srv, s, "set_route_sites", map[string]any{"route": g, "sites": []string{site.URL}}); err != nil || out["changed"] != true {
			t.Fatalf("%s: %v %v", g, out, err)
		}
	}
	st := a.settings.Get()
	if st.GroupTestURL(v.ID, "MESH") != site.URL || st.GroupTestURL(v.ID, "AWG") != site.URL || len(st.RouteTargets) != 0 {
		t.Errorf("saved %v, bowel's %v", st.ImportedTestURLs, st.RouteTargets)
	}
	if err := a.testRoute(context.Background(), routes.Default); err != nil {
		t.Error(err)
	}
	for _, r := range a.snapshot().Routes {
		if own := r.Main.URL == site.URL; own != (r.ID == routes.Default) {
			t.Errorf("%s is tested on %q", r.ID, r.Main.URL)
		}
	}
}

// ownTests is what the window's tests become: those of a group with a URL of
// its own go through the group's member, the others stay, and the node such
// a group is on is there with no window.
func TestImportedGroupTestURLKeptTested(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the core")
	}
	a, id, _ := importedApp(t)
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(site.Close)
	if err := a.setImportedRouting(id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.settings.Update(func(s *settings.Settings) { s.SetGroupTestURL(id, "Streaming", site.URL) }); err != nil {
		t.Fatal(err)
	}
	a.refresh() // no window: nothing drawn asks for it
	for end := time.Now().Add(20 * time.Second); hits.Load() == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the group's node was never tested on its URL")
		}
		a.keepMeasured()
	}
}
