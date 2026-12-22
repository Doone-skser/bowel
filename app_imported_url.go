package main

// What a group of a provider's own routing is tested against, where the
// user chose it (issue #695): a group whose nodes only reach a private
// network can't open the test URL of the settings, and read as down while it
// worked. The choice is a setting beside the config
// (Settings.ImportedTestURLs), whose file stays as it came.
//
// Such a group is tested through its members as they are in the config. The
// node list has a provider's copy of each, which is what the other groups go
// by, and a copy of a node of a private network may never join it.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/speed"
)

// groupOfRoute is the group of the config in use that route r is, "" when
// it is none: a route of bowel's, or a rule that names a node.
func (a *App) groupOfRoute(s settings.Settings, r routes.Route) string {
	im := a.sourceRouting(s)
	if im == nil {
		return ""
	}
	name := routes.Group(r)
	if s.ImportedRouting == "" { // under bowel's, only what takes the rest is
		if r.Below == "" {
			return ""
		}
		name = im.Match()
	}
	if _, ok := im.GroupOf(name); !ok {
		return ""
	}
	return name
}

// routeURL is the test URL the user gave the config's group route r is, ""
// for none.
func (a *App) routeURL(s settings.Settings, r routes.Route) string {
	if len(s.ImportedTestURLs) == 0 {
		return ""
	}
	return s.GroupTestURL(routingSource(s), a.groupOfRoute(s, r))
}

// targetsOf is what route r is tested against, its main target first: the
// one the user gave its imported group, or Settings.TargetsOf.
func (a *App) targetsOf(s settings.Settings, r routes.Route) []routes.Target {
	if u := a.routeURL(s, r); u != "" {
		if t, err := routes.ParseTarget(u); err == nil {
			return []routes.Target{t}
		}
	}
	return s.TargetsOf(r.ID)
}

// routeURLs is routeURL of every route that has one, by the route's id.
func (a *App) routeURLs(s settings.Settings) map[string]string {
	out := map[string]string{}
	if len(s.ImportedTestURLs) == 0 {
		return out
	}
	for _, r := range a.routes() {
		if u := a.routeURL(s, r); u != "" {
			out[r.ID] = u
		}
	}
	return out
}

// memberName is the node of the node list as the groups of source's config
// have it, when px does: the proxy the traffic really goes by.
func memberName(px map[string]mihomo.Proxy, source, node string) string {
	if source != "" && providerOf(node) == source {
		if n := display(node); n != node {
			if _, ok := px[n]; ok {
				return n
			}
		}
	}
	return node
}

// ownTests are the tests the groups with a URL of their own need: tests, what
// the window shows, with the nodes on those URLs as the groups have them, and
// the node each such group is on, which nothing else keeps tested.
func (a *App) ownTests(s settings.Settings, px map[string]mihomo.Proxy, tests []speed.Target) []speed.Target {
	urls := a.routeURLs(s)
	if len(urls) == 0 {
		return tests
	}
	own := map[string]bool{}
	for _, u := range urls {
		own[u] = true
	}
	for _, u := range mainURLs(s) {
		delete(own, u) // shown for other routes too: the list's own nodes are tested on it
	}
	out := make([]speed.Target, 0, len(tests)+len(urls))
	for _, t := range tests {
		if own[t.URL] {
			t.Node = memberName(px, routingSource(s), t.Node)
		}
		out = append(out, t)
	}
	for _, r := range a.routes() {
		u := urls[r.ID]
		if n := currentNode(px, r); u != "" && n != "" && n != "DIRECT" {
			if t := (speed.Target{Node: n, URL: u}); !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// testGroup tests, now, each member of group name of the config in use, and
// the node at the end of what it is on: on the group's own test URL, or what
// it is tested against without one.
func (a *App) testGroup(ctx context.Context, name string) error {
	s := a.settings.Get()
	im := a.sourceRouting(s)
	if im == nil {
		return errors.New(i18n.T("没有这个路由组", "No such route group"))
	}
	if _, ok := im.GroupOf(name); !ok {
		return errors.New(i18n.T("没有这个路由组", "No such route group"))
	}
	if _, err := a.core.Client(); err != nil {
		return err
	}
	done := a.begin("test-group:" + name)
	defer done()
	ctx, cancel := context.WithTimeout(ctx, testWait)
	defer cancel()
	a.mu.Lock()
	px, provNodes := a.proxies, a.provNodes
	a.mu.Unlock()
	leaf := name
	for i := 0; i < 16 && px[leaf].Now != ""; i++ {
		leaf = px[leaf].Now
	}
	url := s.GroupTestURL(routingSource(s), name)
	if url == "" {
		main := s.TargetsOf(routes.Default)
		for _, r := range a.routes() {
			if a.groupOfRoute(s, r) == name {
				main = s.TargetsOf(r.ID)
				break
			}
		}
		url = main[0].URL
		leaf = a.listedNode(leaf, provNodes) // what the route's state is read from
	}
	var list []speed.Target
	for _, m := range append(slices.Clone(px[name].All), leaf) {
		if t := (speed.Target{Node: m, URL: url}); m != name && !slices.Contains(list, t) {
			list = append(list, t)
		}
	}
	a.tests.Now(ctx, list)
	a.readTests()
	if ctx.Err() != nil {
		return errors.New(i18n.T("还没有测完，其余的结果会陆续出来", "Not all tested yet; the rest of the results will follow"))
	}
	return nil
}

// setGroupURL has group name of the config in use tested against url, as
// typed; "" takes that back. As with a route's main target, one that
// nothing answers on is refused: a group that chooses by its tests would find
// every member dead.
func (a *App) setGroupURL(name, url string) error {
	s := a.settings.Get()
	im := a.sourceRouting(s)
	if im == nil {
		return errors.New(i18n.T("没有这个路由组", "No such route group"))
	}
	if _, ok := im.GroupOf(name); !ok {
		return errors.New(i18n.T("没有这个路由组", "No such route group"))
	}
	if url = strings.TrimSpace(url); url != "" {
		t, err := routes.ParseTarget(url)
		if err != nil {
			return err
		}
		url = t.URL
	}
	id := routingSource(s)
	if url == s.GroupTestURL(id, name) {
		return nil
	}
	done := a.begin("group-url:" + name)
	defer done()
	if url != "" {
		if err := a.tryGroup(name, url); err != nil {
			return err
		}
	}
	if err := a.updateSettings(func(s *settings.Settings) { s.SetGroupTestURL(id, name, url) }); err != nil {
		return err
	}
	go func() { _ = a.testGroup(context.Background(), name) }()
	return nil
}

// tryGroup requests url through group name as it is, then through its
// members until one gets an answer: the core may have it on the wrong one
// for want of a URL they can reach. With no members known (no core has run)
// there is nothing to try it with.
func (a *App) tryGroup(name, url string) error {
	a.mu.Lock()
	members := slices.Clone(a.proxies[name].All)
	a.mu.Unlock()
	if len(members) == 0 {
		return nil
	}
	c, err := a.core.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), siteTimeout+mainTimeout)
	defer cancel()
	if a.request(ctx, c, speed.Target{Node: name, URL: url}, mainTimeout) == nil {
		return nil
	}
	next, answered := make(chan string), make(chan struct{}, 1)
	var wg sync.WaitGroup
	for range min(testWorkers, len(members)) {
		wg.Go(func() {
			for m := range next {
				if a.request(ctx, c, speed.Target{Node: m, URL: url}, mainTimeout) == nil {
					select {
					case answered <- struct{}{}:
					default:
					}
					cancel() // one is enough
				}
			}
		})
	}
	for _, m := range members {
		select {
		case next <- m:
		case <-ctx.Done():
		}
	}
	close(next)
	wg.Wait()
	select {
	case <-answered:
		return nil
	default:
	}
	return errors.New(i18n.T("这个地址经这个组的节点都没有响应，没有保存。只能用 http 访问的地址要写上 http://", "This address didn't answer through any of the group's nodes, so it wasn't saved. Start one that only speaks http with http://"))
}

// importedGroupNamed is the config's group s names: a route's id, or the
// group's name, which one that only other groups use has alone. "" is none.
func (a *App) importedGroupNamed(name string) string {
	s := a.settings.Get()
	im := a.sourceRouting(s)
	if im == nil {
		return ""
	}
	if r, err := a.findRoute(name); err == nil {
		return a.groupOfRoute(s, r)
	}
	i := slices.IndexFunc(im.Groups, func(g map[string]any) bool { return core.GroupName(g) == strings.TrimSpace(name) })
	if i < 0 {
		return ""
	}
	return core.GroupName(im.Groups[i])
}

// mcpGroupURL is set_route_sites for group of the config in use: one site,
// or none to take back what it was given.
func (a *App) mcpGroupURL(ctx context.Context, s *mcp.Session, group string, sites []string) (any, error) {
	if len(sites) > 1 {
		return nil, errors.New(i18n.T("导入配置里的组只能设置一个测速地址", "A group of an imported config takes one test URL"))
	}
	st := a.settings.Get()
	old, next := st.GroupTestURL(routingSource(st), group), ""
	if len(sites) == 1 {
		next = strings.TrimSpace(sites[0])
		if strings.Contains(next, hiddenSecret) {
			if old == "" || hideInLinks(old) != next {
				return nil, fmt.Errorf("%s: give the real link, not the hidden one", next)
			}
			next = old
		}
		t, err := routes.ParseTarget(next)
		if err != nil {
			return nil, err
		}
		next = t.URL
	}
	answer := func(changed bool) map[string]any {
		out := map[string]any{"changed": changed, "group": group}
		snap := a.snapshot()
		if v := snap.config(); v != nil {
			out["imported"] = mcpImported(v)
		}
		return out
	}
	if next == old {
		return answer(false), nil
	}
	word := func(u string) string {
		if u == "" {
			return i18n.T("默认", "default")
		}
		return hideInLinks(u)
	}
	err := a.change(ctx, s, words{"更改测速地址", "Change the test URL"}, fmt.Sprintf("%s: %s → %s", group, word(old), word(next)),
		func() error { return a.setGroupURL(group, next) })
	if err != nil {
		return nil, err
	}
	return answer(true), nil
}
