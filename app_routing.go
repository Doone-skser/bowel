package main

// The route groups at run time: what the user set (settings.Routing, in
// internal/routes), the node lists the config needs for it, and keeping the
// core's selectors on what each group's strategy says.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// routes are the route groups as the user has them now. It is asked for
// many times a second, for each connection: built once per change.
func (a *App) routes() []routes.Route {
	gen := a.settings.Gen()
	a.routesMu.Lock()
	defer a.routesMu.Unlock()
	if a.routesAt != gen || a.routesNow == nil {
		s := a.settings.Get()
		im := a.importedLocked(s)
		switch {
		case im != nil && s.ImportedRouting != "":
			a.routesNow = im.Routes()
		case im != nil:
			a.routesNow = routes.Build(s.Routing, s.Rules)
			routes.ApartFrom(a.routesNow, im.Names)
		default:
			s.Routing.Below = "" // its provider is off, or can't be read: bowel's alone
			a.routesNow = routes.Build(s.Routing, s.Rules)
		}
		a.routesAt = gen
	}
	return a.routesNow
}

// fileNodes are the full names of the enabled providers' nodes, read from
// their files, since the config that loads them must already list them.
func (a *App) fileNodes() []string {
	var out []string
	for _, p := range a.providers.List() {
		if !p.Enabled {
			continue
		}
		for _, name := range a.providers.Names(p.ID) {
			out = append(out, name+core.NodeSep+p.ID)
		}
	}
	slices.Sort(out)
	return out
}

// nodeLists are the node lists the config needs for the groups' strategies.
func (a *App) nodeLists(all []routes.Route) (scopes, orders map[string][]string) {
	scopes, orders = map[string][]string{}, map[string][]string{}
	names := a.fileNodes()
	for _, r := range all {
		if !r.NodeGroups() {
			continue
		}
		q := r.Policy
		if q.Scoped() {
			list := []string{}
			for _, n := range names {
				country := ""
				if pl := a.loc.Guess(n, display(n)).Place; pl != nil {
					country = pl.Country
				}
				if inScope(q, n, providerOf(n), country) {
					list = append(list, n)
				}
			}
			scopes[r.ID] = list
		}
		if q.Mode == routes.ModeOrder || len(q.Order) > 0 {
			list := []string{}
			for _, n := range q.Order {
				if slices.Contains(names, n) {
					list = append(list, n) // one no longer there is skipped
				}
			}
			orders[r.ID] = list
		}
	}
	return scopes, orders
}

// inScope says whether node name, from provider, leaving from country, is
// in the range of q's automatic choice.
func inScope(q routes.Policy, name, provider, country string) bool {
	return q.FromProvider(provider) &&
		(len(q.Regions) == 0 || slices.Contains(q.Regions, country)) &&
		q.PicksAllow(name)
}

// wanted is what route r's selector should be on.
func wanted(r routes.Route) string {
	switch r.Policy.Mode {
	case routes.ModeOrder:
		return routes.Backup(r)
	case routes.ModeFixed:
		if r.Policy.Fixed != "" {
			return r.Policy.Fixed
		}
	}
	return routes.Auto(r)
}

// adoptSelections fills in the strategy of groups that have none, from
// what the core remembers: routes from before strategies existed were
// either on their automatic group or on a node the user picked.
func (a *App) adoptSelections() {
	if a.importedNow() != nil {
		return // the core's selectors are the source's groups, not the strategies'
	}
	s := a.settings.Get()
	all := a.routes()
	if !slices.ContainsFunc(all, func(r routes.Route) bool {
		return !r.Direct && !r.Follows() && r.Below == "" && s.Routing.Policy(r.ID).Mode == ""
	}) {
		return
	}
	var px map[string]mihomo.Proxy
	err := a.coreCall(3*time.Second, func(ctx context.Context, c *mihomo.Client) (err error) {
		px, err = a.core.Groups(ctx)
		return err
	})
	if err != nil {
		return
	}
	_, _ = a.settings.Update(func(st *settings.Settings) {
		for _, r := range all {
			if r.Direct || r.Follows() || r.Below != "" || st.Routing.Policy(r.ID).Mode != "" {
				continue
			}
			if now := px[routes.Group(r)].Now; now != "" && !routes.Internal(r, now) {
				st.Routing.PickNode(r.ID, now)
			} else {
				st.Routing.ChangePolicy(r.ID, func(q *routes.Policy) { q.Mode = routes.ModeAuto })
			}
		}
	})
}

// followPolicies puts every group's selector where its strategy says. A
// strategy is only a selector's position, so changing one reloads nothing.
func (a *App) followPolicies() error {
	if a.importedNow() != nil {
		return nil
	}
	all := a.routes()
	return a.coreCall(5*time.Second, func(ctx context.Context, c *mihomo.Client) error {
		px, err := a.core.Groups(ctx)
		if errors.Is(err, core.ErrLoading) {
			return nil // OnLoaded follows them
		}
		if err != nil {
			return err
		}
		// The nodes' tests are in the providers' lists, as last read.
		a.mu.Lock()
		withNodes := maps.Clone(px)
		addNodes(withNodes, a.nodeProxies)
		a.mu.Unlock()
		s := a.settings.Get()
		var first error
		for _, r := range all {
			g, ok := px[routes.Group(r)]
			if !r.NodeGroups() || !ok {
				continue
			}
			want := wanted(r)
			if n := a.downloadWant(r, s, withNodes); n != "" {
				want = n
			}
			if g.Now == want || !slices.Contains(g.All, want) {
				continue // a fixed node that is gone shows as broken
			}
			if err := c.Select(ctx, routes.Group(r), want); err != nil && first == nil {
				first = err
			}
		}
		return first
	})
}

// routingCoreSame says whether two plans give the core the same config:
// names and which selector position a strategy means are not in it.
func routingCoreSame(a, b routes.Plan) bool {
	return reflect.DeepEqual(coreView(a), coreView(b))
}

func coreView(p routes.Plan) routes.Plan {
	p = p.Clone()
	for i := range p.Groups {
		g := &p.Groups[i]
		g.Name, g.Policy.Fixed, g.Policy.DownloadEvery = "", "", 0
		if g.Policy.Mode == routes.ModeOrder || len(g.Policy.Order) > 0 {
			g.Policy.Mode = routes.ModeOrder
		} else {
			g.Policy.Mode = ""
		}
	}
	for i := range p.Services {
		p.Services[i].Name = ""
	}
	return p
}

// brokenWhy says why a group has no way out now, "" if it has one: "scope"
// (nothing usable in its range), "order" (none of its list works), "fixed"
// (its node doesn't). Only what has been tested counts as down.
func brokenWhy(q routes.Policy, nodes []NodeView, rid string) string {
	if len(nodes) == 0 {
		return ""
	}
	alive := func(n NodeView) bool { n = n.On(rid); return !n.Tested || n.Delay > 0 }
	switch q.Mode {
	case routes.ModeFixed:
		if !slices.ContainsFunc(nodes, func(n NodeView) bool { return n.Name == q.Fixed && alive(n) }) {
			return "fixed"
		}
	case routes.ModeOrder:
		if !slices.ContainsFunc(nodes, func(n NodeView) bool { return slices.Contains(q.Order, n.Name) && alive(n) }) {
			return "order"
		}
	default:
		if q.Scoped() && !slices.ContainsFunc(nodes, func(n NodeView) bool { return nodeInScope(q, n) && alive(n) }) {
			return "scope"
		}
	}
	return ""
}

func nodeInScope(q routes.Policy, n NodeView) bool {
	country := ""
	if n.Where.Place != nil {
		country = n.Where.Place.Country
	}
	return inScope(q, n.Name, n.Provider, country)
}

// scopeMiss is why range q leaves node n out: the first of its filters that
// does, in the order the range's rows show them ("region", "provider", then
// for the nodes picked by hand "node" when n isn't picked, or "except" when
// it is and the picks are left out), or "" when n is in the range.
func scopeMiss(q routes.Policy, n NodeView) string {
	country := ""
	if n.Where.Place != nil {
		country = n.Where.Place.Country
	}
	switch {
	case len(q.Regions) > 0 && !slices.Contains(q.Regions, country):
		return "region"
	case !q.FromProvider(n.Provider):
		return "provider"
	case !q.PicksAllow(n.Name) && q.ExceptNodes:
		return "except"
	case !q.PicksAllow(n.Name):
		return "node"
	}
	return ""
}

// scopeWord is a range in words: its regions, its providers, then how
// many nodes were picked by hand.
func scopeWord(q routes.Policy, provName func(string) string) string {
	out := ""
	add := func(s string) {
		if out != "" {
			out += i18n.T("、", ", ")
		}
		out += s
	}
	for _, r := range q.Regions {
		add(r)
	}
	for _, id := range q.Providers {
		if q.ExceptProviders {
			add(fmt.Sprintf(i18n.T("不用 %s", "not %s"), provName(id)))
		} else {
			add(provName(id))
		}
	}
	if n := len(q.Nodes); n > 0 {
		if q.ExceptNodes {
			add(fmt.Sprintf(i18n.T("排除 %d 个节点", "exclude %d nodes"), n))
		} else {
			add(fmt.Sprintf(i18n.T("%d 个节点", "%d nodes"), n))
		}
	}
	return out
}

// withoutPicks is q's range before the nodes picked by hand narrow it:
// what there is to pick from.
func withoutPicks(q routes.Policy) routes.Policy {
	q.Nodes = nil
	return q
}

// brokenIssue is what the title bar says about a broken group.
func (a *App) brokenIssue(r RouteView, nodes []NodeView, also int) *Issue {
	is := &Issue{Level: "error", Action: "fix:" + r.ID}
	switch r.Broken {
	case "fixed":
		name := r.Policy.Fixed
		if n := slices.IndexFunc(nodes, func(n NodeView) bool { return n.Name == name }); n >= 0 {
			name = nodes[n].Display
		}
		is.Text = fmt.Sprintf(i18n.T("「%s」固定的 %s 不通", "%s: its fixed node %s is down"), r.Name, name)
		is.Detail = i18n.T("固定节点不会自动切换，这个路由组现在连不上。", "A fixed node doesn't switch by itself, so this route group can't connect now.")
		is.Label = i18n.T("换节点", "Change node")
	case "order":
		is.Text = fmt.Sprintf(i18n.T("「%s」备用列表里的节点都不通", "%s: every node on its list is down"), r.Name)
		is.Detail = i18n.T("这个路由组现在连不上。", "This route group can't connect now.")
		is.Label = i18n.T("调整顺序", "Edit order")
	case "all":
		is.Text = fmt.Sprintf(i18n.T("「%s」的节点都不通", "%s: every node is down"), r.Name)
		is.Label = i18n.T("换节点", "Change node")
	default:
		is.Text = fmt.Sprintf(i18n.T("「%s」的范围（%s）里没有可用节点", "%s: no usable node in its range (%s)"), r.Name, scopeWord(r.Policy, a.providerTitle))
		is.Detail = i18n.T("范围不会被悄悄放宽，这个路由组现在连不上。", "A range is never widened on its own, so this route group can't connect now.")
		is.Label = i18n.T("改范围", "Change range")
	}
	if r.Locked {
		// Not a group that merely can't connect: the lock is what refuses.
		is.Detail = lockedOutSay()
	}
	if also > 0 {
		is.Text += fmt.Sprintf(i18n.T("，另有 %d 个路由组也是", ", and %d more route groups"), also)
	}
	return is
}

func (a *App) providerTitle(id string) string {
	if p, ok := a.providers.Get(id); ok {
		return p.Name
	}
	return id
}

// logPolicyErr records a selector that would not move.
func logPolicyErr(err error) {
	if err != nil {
		log.Println("route group:", err)
	}
}
