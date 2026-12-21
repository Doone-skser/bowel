package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// belowSub is a config with a group named as one of bowel's, 流媒体, and a
// rule for a site of a built-in service and one of the user's own.
const belowSub = `proxies:
  - {name: JP-01, type: direct}
  - {name: JP-02, type: direct}
proxy-groups:
  - {name: Japan, type: select, proxies: [JP-01, JP-02]}
  - {name: 流媒体, type: select, proxies: [Japan, DIRECT]}
rules:
  - DOMAIN-SUFFIX,mine.example,Japan
  - DOMAIN-SUFFIX,openai.com,流媒体
  - MATCH,Japan
`

// connTo is the connection the core made for a request to host.
func connTo(t *testing.T, a *App, host string) mihomo.Connection {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var now mihomo.Snapshot
		_ = a.coreCall(5e9, func(ctx context.Context, c *mihomo.Client) (err error) { now, err = c.Connections(ctx); return err })
		b, _ := json.Marshal(now)
		_, _ = w.Write(b)
	}))
	defer target.Close()
	pu, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(a.settings.Get().MixedPort))
	hc := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true}}
	resp, err := hc.Get("http://" + host + ":" + target.URL[strings.LastIndex(target.URL, ":")+1:])
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got mihomo.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Connections {
		if c.Metadata.Host == host {
			return c
		}
	}
	t.Fatalf("no connection to %s: %+v", host, got.Connections)
	return mihomo.Connection{}
}

func TestProviderRoutingUnderMine(t *testing.T) {
	a, id, serve := importedApp(t)
	ctx := context.Background()
	serve(belowSub)
	if err := a.updateProvider(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := a.updateSettings(func(s *settings.Settings) {
		s.Hosts = []string{"mine.example=127.0.0.1", "openai.com=127.0.0.1", "other.example=127.0.0.1"}
		s.Routing.ToggleService("lan") // which the names' address here is in
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.setRouting(id, true); err != nil {
		t.Fatal(err)
	}
	a.refresh()

	// Both sides' groups are there, the one whose name is taken apart.
	px := coreProxies(t, a)
	if got := px["流媒体"].All; !slices.Equal(got, []string{"Japan", "DIRECT"}) {
		t.Errorf("the config's 流媒体 = %v", got)
	}
	media := a.route("media")
	if routes.Group(media) == "流媒体" || px[routes.Group(media)].Type != "Selector" || routes.Title(media) != "流媒体" {
		t.Errorf("bowel's 流媒体 = %q, %+v", routes.Group(media), px[routes.Group(media)])
	}
	snap := a.snapshot()
	if snap.Imported != nil || snap.Below == nil || len(snap.Below.Groups) != 2 || snap.Below.PausedRules != 0 {
		t.Fatalf("imported %+v, below %+v", snap.Imported, snap.Below)
	}
	if r := a.providerView(mustProvider(t, a, id)).Routing; !r.InUse || !r.Below {
		t.Errorf("routing = %+v", r)
	}

	// Mine first, over the config's rule for the same site.
	c := connTo(t, a, "mine.example")
	if g := c.Chains[len(c.Chains)-1]; g != routes.Group(a.route("ai")) || a.routeOfGroup(g, c.Rule) != "ai" {
		t.Errorf("mine.example by %v", c.Chains)
	}
	// What bowel ships stands aside, so the config's rule takes it.
	c = connTo(t, a, "openai.com")
	if g := c.Chains[len(c.Chains)-1]; g != "流媒体" || a.routeOfGroup(g, c.Rule) != routes.Default {
		t.Errorf("openai.com by %v, route %q", c.Chains, a.routeOfGroup(g, c.Rule))
	}
	// The rest is the config's MATCH.
	if c = connTo(t, a, "other.example"); c.Chains[len(c.Chains)-1] != "Japan" {
		t.Errorf("other.example by %v", c.Chains)
	}
	// Kept, the built-in service goes before the config.
	if err := a.updateSettings(func(s *settings.Settings) { s.Routing.ToggleService("openai") }); err != nil {
		t.Fatal(err)
	}
	if c = connTo(t, a, "openai.com"); a.routeOfGroup(c.Chains[len(c.Chains)-1], c.Rule) != "ai" {
		t.Errorf("kept, openai.com by %v", c.Chains)
	}

	// The user can choose on both sides.
	if err := a.selectMember("Japan", "JP-02"); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	if e := a.snapshot().Exit; e == nil || !strings.HasPrefix(e.Node, "JP-02") || providerOf(e.Node) != id {
		t.Errorf("exit = %+v", e)
	}
	if _, err := a.addRule(routes.UserRule{Kind: routes.KindDomain, Value: "x.example", Route: "ai"}); err != nil {
		t.Errorf("a rule of mine: %v", err)
	}

	// An update changes the config's side alone; a broken one nothing.
	mine := a.settings.Get().Routing
	serve(strings.Replace(belowSub, "MATCH,Japan", "MATCH,Gone", 1))
	if err := a.updateProvider(ctx, id); err == nil {
		t.Error("a broken update was applied")
	}
	// This one takes a name of bowel's own.
	serve(strings.Replace(belowSub, "rules:", "  - {name: AI 服务, type: select, proxies: [JP-02]}\nrules:", 1))
	if err := a.updateProvider(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := coreProxies(t, a)["AI 服务"].All; !slices.Equal(got, []string{"JP-02"}) {
		t.Errorf("the config's AI 服务 = %v", got)
	}
	if c = connTo(t, a, "mine.example"); a.routeOfGroup(c.Chains[len(c.Chains)-1], c.Rule) != "ai" || c.Chains[len(c.Chains)-1] == "AI 服务" {
		t.Errorf("after the update, mine.example by %v", c.Chains)
	}
	if now := a.settings.Get().Routing; !routingCoreSame(now, mine) {
		t.Errorf("the update changed the plan: %+v", now)
	}

	// Off and on again, then bowel's alone.
	if err := a.setProviderEnabled(id, false); err != nil {
		t.Fatal(err)
	}
	if a.belowNow() != nil || a.route(routes.Default).Below != "" || !a.route(routes.Default).NodeGroups() {
		t.Error("the routing of a provider that is off is still used")
	}
	if err := a.setProviderEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	if a.belowNow() == nil {
		t.Error("enabled: the routing didn't come back")
	}
	if err := a.deleteProvider(id); err != nil {
		t.Fatal(err)
	}
	if b := a.settings.Get().Routing.Below; b != "" {
		t.Errorf("deleted, below = %q", b)
	}
}
