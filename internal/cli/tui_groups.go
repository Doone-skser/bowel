package cli

// The TUI's keys for route groups, on the overview's route rows: n makes
// one, s sets its strategy, J and K move it down and up, e sets its test
// sites, Q turns 拦下 QUIC on or off, R renames and d deletes it; u brings back a built-in group that
// was deleted; in the node picker, o puts a node in
// the backup order or takes it out. The tools are groups.go's.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/oboo/moho/internal/i18n"
)

// groupHints are the overview's keys for the route in front; all of them
// with all set, for the help.
func (t *tui) groupHints(all bool) []hint {
	if _, _, ok := t.selectedRoute(); !ok && !all {
		return nil // on a switch: n works, and the help says so
	}
	return []hint{{"s", i18n.T("节点策略", "Strategy")}, {"J K", i18n.T("下移/上移", "Move down/up")}, {"e", i18n.T("测速站点", "Test sites")}, {"Q", i18n.T("拦下 QUIC", "Block QUIC")},
		{"n", i18n.T("新路由组", "New group")}, {"u", i18n.T("恢复路由组", "Restore group")}, {"R", i18n.T("重命名", "Rename")}, {"d", i18n.T("删除路由组", "Delete group")}, {"D", i18n.T("连同我加的规则删除", "Delete with my rules")}}
}

// selectedRoute is the route in front on the overview, and its row among
// the routes, when a route is in front.
func (t *tui) selectedRoute() (route, int, bool) {
	i := t.sel[tabHome] - len(t.toggles())
	if i < 0 || i >= len(t.st.Routes) {
		return route{}, i, false
	}
	return t.st.Routes[i], i, true
}

// groupOf reads route r as a route group, saying why when it can't.
func (t *tui) groupOf(r route) (groupView, bool) {
	var out groupsAnswer
	if _, err := t.c.get("list_route_groups", map[string]any{"route": r.ID}, &out); err != nil {
		t.say(err.Error(), true)
		return groupView{}, false
	}
	g, ok := out.group(r.ID)
	if !ok {
		t.say(i18n.T("正在使用导入配置自带的路由组，这里不能管理路由组", "An imported config's own groups are in use; route groups can't be managed here"), true)
	}
	return g, ok
}

// editTestURL asks for the test URL of route r where it is a group of an
// imported config, and says whether it is one.
func (t *tui) editTestURL(r route) bool {
	var out groupsAnswer
	if _, err := t.c.get("list_route_groups", map[string]any{"route": r.ID}, &out); err != nil || out.Group == "" {
		return false
	}
	t.input = &prompt{label: i18n.T("测速地址（reset 恢复默认）", "Test URL (reset for the default)"), buf: []rune(out.testURL()), submit: func(s string) {
		args := map[string]any{"route": r.ID}
		if s = strings.TrimSpace(s); strings.EqualFold(s, "reset") {
			args["reset"] = true
		} else {
			args["sites"] = []string{s}
		}
		t.call(i18n.T("正在试这个地址…", "Trying the address…"), fmt.Sprintf(i18n.T("%s 的测速地址已更新", "%s's test URL is set"), r.Name), "set_route_sites", args)
	}}
	return true
}

// groupKey takes a key of the overview's that is about route groups.
func (t *tui) groupKey(k rune) {
	applying := i18n.T("正在应用…", "Applying…")
	if k == 'n' {
		t.input = &prompt{label: i18n.T("新建路由组（名字）", "New route group (its name)"), submit: func(name string) {
			t.call(applying, fmt.Sprintf(i18n.T("已新建路由组 %s", "Created route group %s"), name), "create_route_group", map[string]any{"name": name})
		}}
		return
	}
	if k == 'u' {
		t.chooseRestore()
		return
	}
	if !strings.ContainsRune("sJKeQRdD", k) {
		return
	}
	r, i, ok := t.selectedRoute()
	if !ok {
		t.say(i18n.T("先选中一个路由组", "Choose a route group first"), true)
		return
	}
	switch k {
	case 's':
		t.chooseStrategy(r)
	case 'J', 'K':
		d := 1
		if k == 'K' {
			d = -1
		}
		// Positions count from 1; the default route is last and stays there.
		at := i + 1 + d
		if r.ID == "default" || at < 1 || at > len(t.st.Routes)-1 {
			t.say(i18n.T("不能再移了：其他流量总在最后", "It can't go further: the default route is always last"), true)
			return
		}
		t.act(applying, fmt.Sprintf(i18n.T("%s 现在排第 %d", "%s is number %d now"), r.Name, at), func() error {
			_, err := t.c.call("move_route_group", map[string]any{"route": r.ID, "position": at})
			if err == nil {
				t.sel[tabHome] += d // the row goes with it
			}
			return err
		})
	case 'e':
		if t.editTestURL(r) {
			return
		}
		g, ok := t.groupOf(r)
		if !ok {
			return
		}
		if len(g.Sites) == 0 || g.Direct {
			t.say(i18n.T("这条路由不使用节点", "This route uses no node"), true)
			return
		}
		var urls []string
		for _, s := range g.Sites {
			urls = append(urls, s.URL)
		}
		t.input = &prompt{label: i18n.T("测速站点（空格隔开，第一个是主目标；reset 恢复默认）", "Test sites (separated by spaces, the main one first; reset for the defaults)"), buf: []rune(strings.Join(urls, " ")),
			submit: func(s string) {
				args := map[string]any{"route": r.ID}
				if strings.EqualFold(s, "reset") {
					args["reset"] = true
				} else {
					args["sites"] = strings.Fields(s)
				}
				t.call(i18n.T("正在试主目标…", "Trying the main site…"), fmt.Sprintf(i18n.T("%s 的测速站点已更新", "%s's test sites are set"), r.Name), "set_route_sites", args)
			}}
	case 'Q':
		g, ok := t.groupOf(r)
		if !ok {
			return
		}
		if !g.UsesNodes || g.Direct {
			t.say(i18n.T("这条路由直接连接，拦下 QUIC 不起作用", "This route goes direct, so blocking QUIC does nothing"), true)
			return
		}
		word := i18n.T("已拦下 QUIC，网页改用 TCP 走节点", "QUIC blocked: its sites fall back to TCP through the node")
		if g.BlockQuic {
			word = i18n.T("不再拦下 QUIC", "QUIC no longer blocked")
		}
		t.call(applying, r.Name+": "+word, "set_route_strategy", map[string]any{"route": r.ID, "blockQuic": !g.BlockQuic})
	case 'R':
		t.input = &prompt{label: fmt.Sprintf(i18n.T("把 %s 改名为", "Rename %s to"), r.Name), buf: []rune(r.Name), submit: func(name string) {
			t.call(applying, fmt.Sprintf(i18n.T("已改名为 %s", "Renamed to %s"), name), "rename_route_group", map[string]any{"route": r.ID, "name": name})
		}}
	case 'd':
		t.confirm = &ask{fmt.Sprintf(i18n.T("删除路由组 %s？它的服务和规则交给其他流量", "Delete route group %s? Its services and rules go to the default route"), r.Name), func() {
			t.call(applying, fmt.Sprintf(i18n.T("已删除 %s", "Removed %s"), r.Name), "delete_route_group", map[string]any{"route": r.ID})
		}}
	case 'D':
		t.confirm = &ask{fmt.Sprintf(i18n.T("删除路由组 %s 和我在里面加的规则、服务？内置服务交给其他流量", "Delete route group %s with my rules and services in it? Its built-in services go to the default route"), r.Name), func() {
			t.call(applying, fmt.Sprintf(i18n.T("已删除 %s", "Removed %s"), r.Name), "delete_route_group", map[string]any{"route": r.ID, "drop_rules": true})
		}}
	}
}

// chooseRestore opens the list of the groups that were deleted,
// to bring one back.
func (t *tui) chooseRestore() {
	var out groupsAnswer
	if _, err := t.c.get("list_route_groups", map[string]any{}, &out); err != nil {
		t.say(err.Error(), true)
		return
	}
	if len(out.Restorable) == 0 {
		t.say(i18n.T("没有可以恢复的路由组", "No route group to restore"), false)
		return
	}
	var ids, labels []string
	for _, g := range out.Restorable {
		ids, labels = append(ids, g.ID), append(labels, g.Name)
	}
	t.choose = &chooser{title: i18n.T("恢复路由组", "Restore a route group"), options: ids, labels: labels, current: -1, done: func(id string) {
		t.call(i18n.T("正在应用…", "Applying…"), fmt.Sprintf(i18n.T("已恢复路由组 %s 和它的服务", "Restored route group %s with its services"), id), "restore_route_group", map[string]any{"route": id})
	}}
}

// chooseStrategy opens the list of route r's strategies: the three,
// following the default route, and going without a node.
func (t *tui) chooseStrategy(r route) {
	g, ok := t.groupOf(r)
	if !ok {
		return
	}
	if !g.UsesNodes || g.Strategy == nil {
		t.say(i18n.T("这条路由不使用节点", "This route uses no node"), true)
		return
	}
	options := slices.Clone(strategies)
	if r.ID != "default" { // the default route is what the others follow
		options = append(options, "follow")
	}
	options = append(options, "direct")
	labels := []string{
		strategyName("auto") + "  " + i18n.T("范围里最快的节点，不通就换", "the fastest node of its range, moving on when it fails"),
		strategyName("order") + "  " + i18n.T("按顺序用第一个能用的节点（在选节点里按 o 排）", "the first node that works of a list (o in the node list sets it)"),
		strategyName("fixed") + "  " + i18n.T("一个节点，不自动切换", "one node, nothing automatic"),
	}
	if r.ID != "default" {
		labels = append(labels, i18n.T("跟随默认", "Same as Other")+"  "+i18n.T("和其他流量走同一个出口，节点策略保留", "the way Other goes now; the strategy is kept"))
	}
	labels = append(labels, i18n.T("直接连接", "Direct")+"  "+i18n.T("不经过节点，节点策略保留", "no node; the strategy is kept"))
	cur := slices.Index(options, g.Strategy.Mode)
	switch {
	case g.Follow:
		cur = slices.Index(options, "follow")
	case g.Direct:
		cur = len(options) - 1
	}
	t.choose = &chooser{title: fmt.Sprintf(i18n.T("%s的节点策略", "%s's strategy"), g.Name), options: options, labels: labels, current: cur, sel: max(cur, 0), done: func(o string) {
		args := map[string]any{"route": r.ID}
		word := strategyName(o)
		switch o {
		case "direct":
			args["direct"], word = true, i18n.T("直接连接", "Direct")
		case "follow":
			args["follow"], word = true, i18n.T("跟随默认", "Same as Other")
		default:
			args["mode"] = o
			if g.Follow {
				args["follow"] = false
			} else if g.Direct {
				args["direct"] = false
			}
			if o == "fixed" {
				t.chooseFixed(r, g, args)
				return
			}
		}
		t.call(i18n.T("正在应用…", "Applying…"), g.Name+": "+word, "set_route_strategy", args)
	}}
}

// chooseFixed opens the node list for group g, on route r, to choose the
// node a change to a fixed node keeps to: Enter sends args with that node,
// strategy and node in one call; Esc, or a list that can't be had, changes
// nothing. The node saved from before is in front, to take again or not.
func (t *tui) chooseFixed(r route, g groupView, args map[string]any) {
	p := &picker{route: r}
	t.pick = p
	if err := t.loadNodes(false); err != nil {
		t.pick = nil
		t.say(err.Error(), true)
		return
	}
	if len(p.nodes) == 0 {
		t.pick = nil
		t.say(i18n.T("没有可选的节点，节点策略没变", "No nodes to choose from; the strategy is unchanged"), true)
		return
	}
	want := p.current
	if g.Strategy != nil && g.Strategy.Fixed != "" {
		want = g.Strategy.Fixed
	}
	for i, n := range p.nodes {
		if n.Name == want {
			p.sel = i
		}
	}
	p.fix = func(n node) {
		args["node"] = n.Name
		t.call(i18n.T("正在应用…", "Applying…"), g.Name+": "+strategyName("fixed")+" · "+n.Label, "set_route_strategy", args)
	}
}

// handleFixPicker takes a key in the node list of chooseFixed: the keys
// that would change the route some other way (a, o) do nothing here.
func (t *tui) handleFixPicker(k key) {
	p := t.pick
	switch {
	case k.name == "esc" || k.name == "left" || k.name == "rune" && (k.r == 'q' || k.r == 'h'):
		t.pick = nil
	case k.name == "enter" && p.sel < len(p.nodes):
		t.pick = nil
		p.fix(p.nodes[p.sel])
	case k.name == "rune" && k.r == 't' && !p.route.Direct:
		t.act(i18n.T("正在测速…", "Testing…"), i18n.T("测速完成", "Tested"), func() error { return t.loadNodes(true) })
	}
}

// loadOrder reads the picker's route's backup order.
func (t *tui) loadOrder() {
	p := t.pick
	var out groupsAnswer
	if _, err := t.c.get("list_route_groups", map[string]any{"route": p.route.ID}, &out); err != nil {
		return
	}
	if g, ok := out.group(p.route.ID); ok && g.Strategy != nil {
		p.order = g.Strategy.Order
	}
}

// toggleOrder puts node n in the picker's route's backup order, last, or
// takes it out, and makes the route use that order.
func (t *tui) toggleOrder(n node) {
	p := t.pick
	t.loadOrder()
	order := slices.Clone(p.order)
	if i := slices.Index(order, n.Name); i >= 0 {
		order = slices.Delete(order, i, i+1)
	} else {
		order = append(order, n.Name)
	}
	t.act(i18n.T("正在应用…", "Applying…"), fmt.Sprintf(i18n.T("%s 的备用顺序有 %d 个节点", "%s's backup order has %d nodes"), p.route.Name, len(order)), func() error {
		_, err := t.c.call("set_route_strategy", map[string]any{"route": p.route.ID, "order": order})
		return err
	})
	if t.pick != nil {
		t.loadOrder()
	}
}
