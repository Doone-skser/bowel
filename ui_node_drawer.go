package main

// The node drawer: one way to change how a group leaves, wherever 总控
// shows its node. It comes up from the bottom over the page. At its top are
// the strategies, which take effect as they are pressed; under them the
// nodes, one press on which fixes the group on it and closes the drawer.
// Its filters only narrow what the list shows: what a group may choose
// from is configured in 路由组.

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/speed"
)

// drawerUI is the drawer's state. The filters last as long as it is open.
type drawerUI struct {
	open *ui.Signal[bool]
	rid  *ui.Signal[string]
	// sub is what is laid over the nodes, a step further in: the test
	// sites ("sites") or the download test ("bw"); "" for neither.
	sub *ui.Signal[string]

	q, region, src, proto *ui.Signal[string]
	usable, udp           *ui.Signal[bool]
	group, sort           *ui.Signal[string]
	site                  *ui.Signal[string] // the URL of the site the extra column has the tests of
	hi                    *ui.Signal[int]    // the row ↑ and ↓ are on, -1 for none
	hold                  *ui.Signal[bool]   // the pointer is over the list
	held                  []string
	heldFor               string
	drag                  *ui.Signal[float32]
	from                  float32
	undo                  *ui.Signal[*undoPolicy] // the choice last made, for showToasts
}

func newDrawerUI() drawerUI {
	return drawerUI{
		open: ui.NewSignal(false), rid: ui.NewSignal(""), sub: ui.NewSignal(""),
		q: ui.NewSignal(""), region: ui.NewSignal(""), src: ui.NewSignal(""), proto: ui.NewSignal(""),
		usable: ui.NewSignal(false), udp: ui.NewSignal(false),
		group: ui.NewSignal(""), sort: ui.NewSignal(""), site: ui.NewSignal(""),
		hi: ui.NewSignal(-1), hold: ui.NewSignal(false), drag: ui.NewSignal[float32](0),
		undo: ui.NewSignal[*undoPolicy](nil),
	}
}

// openDrawer opens the drawer on group rid, its filters cleared.
func (u *UI) openDrawer(rid string) {
	d := &u.drawer
	for _, f := range []*ui.Signal[string]{d.q, d.region, d.src, d.proto, d.sort, d.site, d.sub} {
		f.Set("")
	}
	d.usable.Set(false)
	d.udp.Set(false)
	d.hi.Set(-1)
	d.hold.Set(false)
	d.drag.Set(0)
	d.held, d.heldFor = nil, ""
	d.rid.Set(rid)
	d.open.Set(true)
}

// openExit opens what group rid's exit is changed in: the drawer on 总控,
// or, where there is none or the group has no node to choose, the group's
// own page.
func (u *UI) openExit(rid string) {
	if u.hasRoutesTab() && len(u.snapNow().Nodes) > 0 && ui.Untrack(func() bool { return u.picks(u.route(rid)) }) {
		u.openDrawer(rid)
		return
	}
	u.openRoutes(rid, "")
}

// close puts the drawer away, whatever is in it.
func (d *drawerUI) close() {
	d.sub.Set("")
	d.open.Set(false)
}

// drawerType is group rid's strategy as the drawer shows it. The global
// mode uses the node strategy of 其他流量 even while that goes direct.
func (u *UI) drawerType(rid string) string {
	if t := u.policyType(rid); u.snap.Get().Mode != "global" || t != "direct" && t != "follow" {
		return t
	}
	return u.policy(rid).Mode
}

// setDrawerType gives group rid strategy key at once. 顺序选择 without an
// order yet is begun in 路由组, where the order is made.
func (u *UI) setDrawerType(rid, key string) {
	if ui.Untrack(func() string { return u.drawerType(rid) }) == key {
		return
	}
	if key == routes.ModeOrder && len(u.policyNow(rid).Order) == 0 {
		u.drawer.close()
		u.openRoutes(rid, "")
		u.cellTab().Set("")
		u.setPolicyType(rid, key)
		return
	}
	was := ui.Untrack(func() routes.Policy { return u.savedPolicy(rid) })
	if u.snap.Peek().Mode == "global" {
		u.setStrategy(rid, key)
	} else {
		u.setPolicyType(rid, key)
	}
	for _, t := range policyTypes(rid) {
		if t[0] == key {
			u.offerUndo(rid, t[1], was)
		}
	}
}

// pickDrawn fixes group rid on node and closes the drawer.
func (u *UI) pickDrawn(rid, node string) {
	u.drawer.close()
	was := ui.Untrack(func() routes.Policy { return u.savedPolicy(rid) })
	done := func() {
		if was.Mode == routes.ModeFixed && was.Fixed == node && !was.Direct && !was.Follow {
			return // it was on it
		}
		u.offerUndo(rid, u.nodeDisplay(node), was)
	}
	if q := u.policyNow(rid); q.Direct && u.snap.Peek().Mode == "rule" { // back to a node
		u.undraftMode(rid)
		u.changeRouting(func(st *settings.Settings) {
			st.Routing.ChangePolicy(rid, func(q *routes.Policy) { q.Direct = false })
			st.Routing.PickNode(rid, node)
		}, func() { u.app.closeRoute(rid) })
		done()
		return
	}
	u.undraftMode(rid)
	if u.app == nil { // a test's UI
		u.changeRouting(func(st *settings.Settings) { st.Routing.PickNode(rid, node) }, nil)
		done()
		return
	}
	u.do(func() error {
		err := u.app.selectNode(rid, node)
		if err == nil {
			u.win.Update(done)
		}
		return err
	})
}

// undoPolicy is a choice made in the drawer that can be taken back.
type undoPolicy struct {
	say string
	fn  func()
}

// offerUndo says what group rid now uses, with a button giving it back the
// strategy it had. Only the last choice has one: the toast of the one
// before gives way to it.
func (u *UI) offerUndo(rid, now string, was routes.Policy) {
	if u.snap.Peek().byConfig(rid) {
		return // its members are the core's, with no strategy to give back
	}
	say := fmt.Sprintf(i18n.T("「%s」已改为 %s", "%s now uses %s"), u.routeNow(rid).Name, now)
	u.drawer.undo.Set(&undoPolicy{say, func() {
		u.undraftMode(rid)
		u.changeRouting(func(st *settings.Settings) {
			st.Routing.ChangePolicy(rid, func(q *routes.Policy) {
				q.Mode, q.Fixed, q.Direct, q.Follow = was.Mode, was.Fixed, was.Direct, was.Follow
			})
		}, func() { u.app.closeRoute(rid) })
	}})
}

// drawRow is a row of the drawer's list: a heading or a node.
type drawRow struct {
	head string // a heading's, with what is under it
	sub  string

	n        NodeView
	site     NodeTest
	on, sw   bool // the node in use; being switched to
	fixed    bool // ✓ rather than ◆ on the one in use
	out      bool // not among what 自动最快 may choose
	from     string
	testing  bool
	siteTest bool // the site's test runs
	downs    bool // the download column shows
	loads    bool // a download test runs
	sites    bool // the site's column shows
	i        int  // its place among the nodes
}

func drawKey(r drawRow) string {
	if r.head != "" {
		return "\x00" + r.head
	}
	return r.n.Name
}

// drawList are the rows of the drawer's list: the nodes its filters leave,
// ordered and grouped as chosen.
func (u *UI) drawList() []drawRow {
	d := &u.drawer
	rid := d.rid.Get()
	sn := u.snap.Get()
	r := sn.route(rid)
	q := u.policy(rid)
	typ := u.drawerType(rid)
	query := strings.ToLower(strings.TrimSpace(d.q.Get()))
	region, src, proto := d.region.Get(), d.src.Get(), d.proto.Get()
	usable, udp, group, by, site := d.usable.Get(), d.udp.Get(), d.group.Get(), d.sort.Get(), d.site.Get()
	var tests map[string]NodeTest
	if site != "" && u.app != nil {
		tests = u.app.siteTests(site)
	}
	var list []drawRow
	for _, n := range sn.Nodes {
		n = n.On(rid)
		from := u.providerName(n.Provider)
		switch {
		case query != "" && !strings.Contains(strings.ToLower(n.Display+"\x00"+from+"\x00"+protoShort(n.Type)+"\x00"+placeName(n)), query),
			region == "?" && n.Where.Place != nil,
			region != "" && region != "?" && (n.Where.Place == nil || n.Where.Place.Country != region),
			src != "" && n.Provider != src,
			proto != "" && protoShort(n.Type) != proto,
			usable && !(n.Tested && n.Delay > 0),
			udp && !n.UDP:
			continue
		}
		on := r.Node == n.Name && r.Broken == ""
		list = append(list, drawRow{n: n, site: tests[n.Name], on: on, sw: on && u.pending("node:"+rid), fixed: typ == routes.ModeFixed,
			out: typ == routes.ModeAuto && !nodeInScope(q, n), from: from,
			testing: u.pending("test:" + rid), siteTest: u.pending("site:" + rid), loads: u.pending(bandwidthKey(rid)), sites: site != ""})
	}
	if by == "site" {
		rank := func(t NodeTest) int { return rankOf(NodeView{Tested: t.Tested, Delay: t.Delay}) }
		slices.SortStableFunc(list, func(a, b drawRow) int { return rank(a.site) - rank(b.site) })
	} else {
		sortNodes(list, func(r drawRow) NodeView { return r.n }, by)
	}
	downs := slices.ContainsFunc(list, func(r drawRow) bool { return r.n.Download != nil })
	// Under the pointer the rows hold their order while a test goes on, so
	// that none moves from under a press.
	sig := strings.Join([]string{rid, by, query, region, src, proto, fmt.Sprint(usable, udp, len(list))}, "\x00")
	if d.hold.Get() && d.heldFor == sig && by != "name" && by != "source" {
		prev := make([]drawRow, len(d.held))
		for i, name := range d.held {
			prev[i].n.Name = name
		}
		list = holdOrder(list, prev, func(r drawRow) string { return r.n.Name })
	}
	d.held, d.heldFor = d.held[:0], sig
	for i := range list {
		list[i].downs = downs
		d.held = append(d.held, list[i].n.Name)
	}
	if group != "" {
		list = grouped(list, group)
	}
	i := 0
	for k := range list {
		if list[k].head == "" {
			list[k].i = i
			i++
		}
	}
	return list
}

// grouped puts list under headings, by region, source or protocol, in the
// order each first comes, with how many there are and the fastest.
func grouped(list []drawRow, by string) []drawRow {
	key := func(r drawRow) string {
		switch by {
		case "src":
			return r.from
		case "proto":
			return protoShort(r.n.Type)
		}
		if pl := r.n.Where.Place; pl != nil {
			return regionMenuLabel(pl.Country)
		}
		return i18n.T("位置未知", "Unknown location")
	}
	var order []string
	in := map[string][]drawRow{}
	for _, r := range list {
		k := key(r)
		if in[k] == nil {
			order = append(order, k)
		}
		in[k] = append(in[k], r)
	}
	var out []drawRow
	for _, k := range order {
		best := 0
		for _, r := range in[k] {
			if r.n.Delay > 0 && (best == 0 || r.n.Delay < best) {
				best = r.n.Delay
			}
		}
		say := fmt.Sprintf(i18n.T("%d 个", "%d"), len(in[k]))
		if best > 0 {
			say += " · " + fmt.Sprintf(i18n.T("最快 %d ms", "fastest %d ms"), best)
		}
		out = append(append(out, drawRow{head: k, sub: say}), in[k]...)
	}
	return out
}

// drawerRise is how the drawer comes up and goes.
var drawerRise = ui.Animation{Duration: 420 * time.Millisecond, Ease: motion.Ease}

// nodeDrawer is the drawer, shown while d.open is.
func (u *UI) nodeDrawer(p *pal) {
	d := &u.drawer
	c := ui.Current()
	ui.Watch(d.open.Get, func(open, was bool) {
		if was && !open && d.sub.Peek() != "" { // Escape goes back a step first
			d.sub.Set("")
			d.open.Set(true)
		}
	})
	// What it was opened for may go: the group, or the direct mode comes.
	ui.Watch(func() bool {
		sn := u.snap.Get()
		return d.open.Get() && (sn.Mode == "direct" && !sn.route(d.rid.Get()).Locked || sn.route(d.rid.Get()).ID == "")
	}, func(gone, _ bool) {
		if gone {
			c.Post(d.close)
		}
	})
	ui.DialogBase(d.open, func(backdrop, panel ui.Element) {
		size := c.Size()
		backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, .32)), s.Padding(0), s.Overflow(s.Clip))
		h := func() float32 { return min(720, round(size.Get().Height*.8)) }
		rise := ui.Untrack(h)
		panel.Key("node-drawer").Label(u.drawerTitle).Style(
			s.Width(func() float32 { return min(760, size.Get().Width-32) }), s.Height(h),
			// It stands on the screen's bottom edge: what is in it keeps
			// clear of the system's bar there.
			s.Padding(func() s.Edges { return s.Edges{Bottom: c.SafeArea().Get().Bottom} }), s.MarginBottom(func() float32 { return -d.drag.Get() }),
			s.Background(p.sheet), s.Radius(p.r(radiusLarge), p.r(radiusLarge), 0, 0), s.Overflow(s.Clip), s.NoShrink(true),
			s.Shadow(shadowDialog),
			ui.Animate(&ui.Transition{Animation: drawerRise, Pose: true}), s.Enter(s.Y(rise)), s.Exit(s.Y(rise)))
		// Made anew for the group it opens on, and as the routing turns
		// into a config's or back.
		type look struct {
			rid      string
			imported bool
		}
		ui.DynamicOn(func() look { return look{d.rid.Get(), u.snap.Get().byConfig(d.rid.Get())} }, func(l look) {
			u.drawerGrab(p)
			u.drawerHead(p, l.rid, l.imported)
			ui.DynamicOn(d.sub.Get, func(sub string) {
				switch {
				case sub != "":
					u.drawerStep(p, l.rid, sub)
				case l.imported:
					u.groupPicker(p, u.snap.Peek().route(l.rid))
					u.drawerFoot(p, l.rid, true)
				default:
					u.drawerPolicies(p, l.rid)
					rows := ui.NewMemoFunc(u.drawList, func(a, b []drawRow) bool { return reflect.DeepEqual(a, b) })
					u.drawerBar(p, l.rid, rows)
					ui.Dynamic(func() { u.drawerNotes(p, l.rid) })
					u.drawerRows(p, l.rid, rows)
					u.drawerFoot(p, l.rid, false)
				}
			})
		})
	})
}

// drawerTitle names what the drawer changes.
func (u *UI) drawerTitle() string {
	name := u.route(u.drawer.rid.Get()).Name
	if u.snap.Get().Mode == "global" && u.drawer.rid.Get() == routes.Default {
		name = u.flowWho()
	}
	return name + i18n.T(" · 节点和策略", " · Node and strategy")
}

// drawerGrab is the drawer's handle: pulled down far enough, it closes.
func (u *UI) drawerGrab(p *pal) {
	d := &u.drawer
	held := false
	ui.Box().Key("grab").Style(s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorGrab)).AccessHidden(true).OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			held, d.from = ev.Button == 0, ev.Y
		case ui.PointerMove:
			if held { // where it is in the window: the handle moves with it
				d.drag.Set(max(0, d.drag.Peek()+ev.Y-d.from))
			}
		case ui.PointerRelease, ui.PointerCancel:
			if held && d.drag.Peek() > 110 {
				d.close()
			} else {
				d.drag.Set(0)
			}
			held = false
		}
	}).Children(func() {
		ui.Box().Style(s.Width(36), s.Height(4), s.Radius(p.r(radiusMark)), s.Background(p.hair))
	})
}

func (u *UI) drawerHead(p *pal, rid string, imported bool) {
	ui.Row().Key("drawer-head").Style(s.Gap(10), s.Padding(0, paneX, 10, paneX), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		swatch(p.routeColor(rid), 10).Style(s.NoShrink(true))
		disp(ui.Text(u.drawerTitle), p).Style(s.FontSize(textSection), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		if routes.Lockable(rid) && !imported {
			u.lockToggle(p, rid)
		}
		ui.Spacer()
		iconBtn(p, "×", 18, i18n.T("关闭", "Close")).Key("drawer-close").Style(s.Margin(-4, -6, -4, 0)).OnClick(u.drawer.close)
	})
}

// lockToggle is the exit lock as a button beside a group's name.
func (u *UI) lockToggle(p *pal, rid string) {
	on := func() bool { return u.shownSettings().Routing.Locked(rid) || u.route(rid).Locked }
	can := func() bool { t := u.policyType(rid); return on() || t != "direct" && t != "follow" }
	word := func() string {
		if w, _ := lockNow(u.route(rid)); on() && w != "" {
			return w
		}
		if on() {
			return i18n.T("已锁定出口", "Exit locked")
		}
		return i18n.T("锁定出口", "Lock exit")
	}
	b := ui.ButtonBase().Key("lock").Label(word).Checked(on).Disabled(func() bool { return !can() }).Tooltip(func() string {
		switch _, say := lockNow(u.route(rid)); {
		case !can():
			return i18n.T("这个策略不固定走节点，不能锁定", "This strategy doesn't always use a node, so it can't be locked")
		case on() && say != "":
			return say
		}
		return lockSay()
	}).OnClick(func() { u.setLocked(rid, !ui.Untrack(on)) })
	ctlFrame(b, p, ctlPlain, ctlS)
	b.Style(s.When(on, s.BorderColor(p.ink), s.Background(p.card)))
	b.Children(func() {
		col := func() s.Color {
			switch _, say := lockNow(u.route(rid)); {
			case on() && say != "":
				return p.signal
			case on():
				return p.ink
			}
			return p.ink2
		}
		ui.Icon(lockIcon).Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(col))
		ui.Text(word).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(col), s.NoWrap(true))
	})
}

// drawerPolicies are the strategies, each with what it comes to now. One
// pressed takes effect at once, and the drawer stays to show it.
func (u *UI) drawerPolicies(p *pal, rid string) {
	types := func() string {
		keep := []string{}
		for _, t := range policyTypes(rid) {
			if (t[0] == "follow" || t[0] == "direct") && u.snap.Get().Mode == "global" && !u.route(rid).Locked {
				continue // everything goes by one node
			}
			keep = append(keep, t[0])
		}
		return strings.Join(keep, " ")
	}
	locked := func() bool { return u.shownSettings().Routing.Locked(rid) }
	say := func(key string) string {
		q := u.policy(rid)
		r := u.route(rid)
		switch key {
		case routes.ModeAuto:
			if u.drawerType(rid) == key {
				if n, ok := u.node(r.Node); ok && r.Broken == "" {
					return fmt.Sprintf(i18n.T("当前 %s", "Now %s"), n.Display)
				}
			}
			return i18n.T("延迟最低的节点", "The lowest delay")
		case routes.ModeFixed:
			if u.drawerType(rid) == key && q.Fixed != "" {
				return u.nodeDisplay(q.Fixed)
			}
			return i18n.T("从下面选择节点", "Choose one below")
		case routes.ModeOrder:
			if len(q.Order) == 0 {
				return i18n.T("未设置顺序，去设置", "No order yet: set it")
			}
			names := make([]string, len(q.Order))
			for i, n := range q.Order {
				names[i] = u.nodeDisplay(n)
			}
			return strings.Join(names, " → ")
		case "follow":
			return i18n.T("与「其他流量」相同", "Uses its node")
		}
		return i18n.T("不经过节点", "No node")
	}
	ui.DynamicOn(types, func(list string) {
		keys := strings.Split(list, " ")
		cards := make([]ui.Element, len(keys))
		ui.Row().Key("drawer-policies").Role(ui.RoleRadioGroup).Label(i18n.T("节点策略", "Node strategy")).Style(s.Gap(8), s.Padding(0, paneX, 12, paneX), s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
			for i, key := range keys {
				label := ""
				for _, t := range policyTypes(rid) {
					if t[0] == key {
						label = t[1]
					}
				}
				on := func() bool { return u.drawerType(rid) == key }
				off := func() bool { return locked() && (key == "follow" || key == "direct") && !on() }
				rest := s.Of(s.BorderWidth(1), s.BorderColor(p.hair), s.Hover(s.Background(p.hover)))
				picked := s.Of(s.BorderColor(p.ink), s.Background(p.card), s.Hover(s.Background(p.card)))
				if flat(p) {
					rest, picked = controlEdge(p), s.Background(focusFill(p))
				}
				b := ui.ButtonBase().Key("type-"+key).Role(ui.RoleRadio).Checked(on).Label(label).Disabled(off).Style(s.Direction(s.Vertical), s.Align(s.Start), s.Gap(2), s.Padding(9, 11), s.Radius(p.r(radiusCard)), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0),
					rest, s.When(on, picked)).
					Tooltip(func() string {
						if off() {
							return i18n.T("已锁定出口，先关掉出口锁定", "The exit is locked; turn the lock off first")
						}
						return say(key)
					}).OnClick(func() { u.setDrawerType(rid, key) }).
					OnKey(func(e ui.KeyEvent) bool {
						by := 0
						switch e.Key {
						case ui.KeyRight, ui.KeyDown:
							by = 1
						case ui.KeyLeft, ui.KeyUp:
							by = len(keys) - 1
						default:
							return false
						}
						cards[(i+by)%len(keys)].Focus()
						return true
					})
				cards[i] = b
				b.Children(func() {
					ui.Text(label).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true))
					ui.Text(func() string { return say(key) }).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.MaxWidth(s.Fill))
				})
			}
		})
	})
}

// drawerBar narrows the list, and tests what it shows.
func (u *UI) drawerBar(p *pal, rid string, rows *ui.Memo[[]drawRow]) {
	d := &u.drawer
	names := func() []string {
		var out []string
		for _, r := range rows.Peek() {
			if r.head == "" {
				out = append(out, r.n.Name)
			}
		}
		return out
	}
	// count is how many nodes field of which is v.
	count := func(of func(NodeView) string, v string) string {
		n := 0
		for _, x := range u.snap.Peek().Nodes {
			if v == "" || of(x) == v {
				n++
			}
		}
		return fmt.Sprint(n)
	}
	filter := func(key, name string, sig *ui.Signal[string], of func(NodeView) string, word func(string) string) {
		ui.DynamicOn(sig.Get, func(cur string) {
			shown := name
			if cur != "" {
				shown = word(cur)
			}
			b := selectBtn(p, shown, ctlS, false).Key("f-" + key)
			if cur != "" {
				b.Style(s.BorderColor(p.ink), s.Background(p.card))
			}
			b.Menu(func(m *ui.Menu) {
				m.Item(fmt.Sprintf(i18n.T("全部%s", "Any %s"), strings.ToLower(name))).ID("all").Radio(cur == "").Trailing(count(of, "")).OnClick(func() { sig.Set("") })
				var seen []string
				for _, n := range u.snap.Peek().Nodes {
					if v := of(n); v != "" && !slices.Contains(seen, v) {
						seen = append(seen, v)
					}
				}
				slices.SortFunc(seen, func(a, b string) int { return naturalCompare(word(a), word(b)) })
				for _, v := range seen {
					m.Item(word(v)).ID(v).Radio(cur == v).Trailing(count(of, v)).OnClick(func() { sig.Set(v) })
				}
			})
		})
	}
	toggle := func(key, name, tip string, sig *ui.Signal[bool]) {
		b := ui.ButtonBase().Key("f-" + key).Label(name).Role(ui.RoleToggleButton).Checked(sig.Get).Tooltip(tip).OnClick(func() { sig.Set(!sig.Peek()) })
		col := ctlFrame(b, p, ctlPlain, ctlS)
		on := s.Of(s.BorderColor(p.ink), s.Background(p.card))
		if flat(p) {
			on = s.Background(focusFill(p))
		}
		b.Style(s.When(sig.Get, on)).Children(func() { ctlWord(p, name, col, 500) })
	}
	hangs(ui.Row(), p, true, true).Key("drawer-bar").Style(s.Gap(6), s.Padding(0, paneX, 10, paneX), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		box := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(120), s.Height(ctlH(ctlM)), s.Gap(6), s.Padding(0, 10), s.Align(s.Center), s.Radius(p.r(ctlR)), controlEdge(p))
		fieldState(box, p).Children(func() {
			searchGlyph(p.faint)
			q := ui.TextInputBase(d.q).Placeholder(i18n.T("搜索节点", "Search nodes")).Key("drawer-q").Label(i18n.T("搜索节点", "Search nodes")).
				OnKey(func(e ui.KeyEvent) bool { return u.drawerKey(rid, e, rows.Peek()) }).
				Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(ctlWordSize()), s.TextColor(p.ink)).FocusRing(false)
			if focusUnasked() {
				q.AutoFocus()
			}
			ui.Show(func() bool { return d.q.Get() != "" }, func() {
				ui.ButtonBase().Key("q-clear").Style(s.Padding(0, 4)).Label(i18n.T("清除搜索", "Clear the search")).OnClick(func() { d.q.Set("") }).Children(func() {
					ui.Text("×").Style(s.FontSize(textBody), s.TextColor(p.mute))
				})
			})
		})
		ui.Watch(d.q.Get, func(q, _ string) {
			if q == "" {
				d.hi.Set(-1)
				return
			}
			d.hi.Set(0)
		})
		filter("region", i18n.T("地区", "Region"), d.region, func(n NodeView) string {
			if n.Where.Place == nil {
				return "?"
			}
			return n.Where.Place.Country
		}, func(v string) string {
			if v == "?" {
				return i18n.T("位置未知", "Unknown location")
			}
			return regionMenuLabel(v)
		})
		filter("src", i18n.T("来源", "Source"), d.src, func(n NodeView) string { return n.Provider }, func(v string) string { return u.providerNameNow(v) })
		filter("proto", i18n.T("协议", "Protocol"), d.proto, func(n NodeView) string { return protoShort(n.Type) }, func(v string) string { return v })
		toggle("ok", i18n.T("可用", "Usable"), i18n.T("只显示测速通过的节点", "Only nodes that passed their last test"), d.usable)
		toggle("udp", "UDP", i18n.T("只显示支持 UDP 的节点", "Only nodes that carry UDP"), d.udp)
		u.drawerTests(p, rid, names)
	})
}

// drawerKey is a key in the drawer's search: ↑ and ↓ go along the nodes,
// Enter takes the one they are on, Escape clears the words first.
func (u *UI) drawerKey(rid string, e ui.KeyEvent, rows []drawRow) bool {
	d := &u.drawer
	n := 0
	for _, r := range rows {
		if r.head == "" {
			n++
		}
	}
	switch e.Key {
	case ui.KeyDown:
		d.hi.Set(min(d.hi.Peek()+1, n-1))
	case ui.KeyUp:
		d.hi.Set(max(d.hi.Peek()-1, 0))
	case ui.KeyEnter:
		for _, r := range rows {
			if r.head == "" && r.i == d.hi.Peek() {
				u.pickDrawn(rid, r.n.Name)
				break
			}
		}
	case ui.KeyEscape:
		if d.q.Peek() == "" {
			return false
		}
		d.q.Set("")
	default:
		return false
	}
	return true
}

// providerNameNow is providerName read once.
func (u *UI) providerNameNow(id string) string {
	return ui.Untrack(func() string { return u.providerName(id) })
}

// drawerTests is 测速: every node listed, a site of the group's through each
// of them, a download, and the sites themselves.
func (u *UI) drawerTests(p *pal, rid string, names func() []string) {
	d := &u.drawer
	ui.DynamicOn(func() string {
		switch {
		case u.pending(bandwidthKey(rid)):
			return i18n.T("下载测速中…", "Downloading…")
		case u.pending("test:" + rid), u.pending("site:" + rid):
			return i18n.T("测速中…", "Testing…")
		}
		return ""
	}, func(busy string) {
		if busy != "" {
			b := ui.ButtonBase().Key("test").Label(busy).Disabled(true).DimDisabled(false).Busy(true)
			col := ctlFrame(b, p, ctlPlain, ctlM)
			b.Children(func() { shimmer(ctlWord(p, busy, col, 500), true, p) })
			return
		}
		selectBtn(p, i18n.T("测速", "Test"), ctlM, false).Key("test").Menu(func(m *ui.Menu) {
			r := u.routeNow(rid)
			m.Item(i18n.T("全部测速", "Test all")).Subtitle(i18n.T("测列表里每个节点的延迟，在这个分组的测速站点上", "Tests the delay of every node listed, on this group's test sites")).OnClick(func() {
				u.do(func() error { return u.app.testRoute(bg(), rid) })
			})
			for i, t := range r.Targets {
				if i == 0 {
					continue // the list's own delay
				}
				m.Item(t.Name).ID("site:" + t.URL).Radio(d.site.Peek() == t.URL).Subtitle(i18n.T("经列表里的每个节点打开它，看哪些能用", "Opens it through every node listed, to see which can")).OnClick(func() {
					d.site.Set(t.URL)
					d.sort.Set("site")
					list := names()
					u.do(func() error { return u.app.testSite(bg(), rid, t.URL, list) })
				})
			}
			label := i18n.T("测下载…", "Downloads…")
			if u.policyNow(rid).ByDownload() && !r.Direct {
				label = i18n.T("现在测一轮…", "Test round now…")
			}
			m.Item(label).ID("bw").Subtitle(i18n.T("经延迟最低的几个节点下载测速文件，开始前会先告诉你用掉多少流量", "Downloads a test file through the few nodes with the lowest delay. You're told how much traffic it uses before it starts")).OnClick(func() {
				list := names()
				if u.app != nil {
					u.home.bwPlan = u.app.planBandwidth(rid, list)
				} else { // a test's UI
					u.home.bwPlan = bandwidthPlan{Nodes: list, Cap: speed.DownloadCap, MaxBytes: int64(len(list)) * speed.DownloadCap, URL: settings.Defaults.DownloadURL}
				}
				d.sub.Set("bw")
			})
			m.Separator()
			m.Item(i18n.T("测速站点…", "Test sites…")).ID("sites").Subtitle(i18n.T("延迟按第一个站点测，其余的经当前节点测来参考", "Delays are tested on the first site; the rest only through the current node, for reference")).OnClick(func() {
				u.cellTargetsNew().Set("")
				u.cellTargetsErr().Set("")
				d.sub.Set("sites")
			})
		})
	})
}

// drawerNotes are what is wrong with the group's nodes, and how its other
// test sites do through the one it uses.
func (u *UI) drawerNotes(p *pal, rid string) {
	r := u.route(rid)
	note := func(text string, bad bool) {
		col := p.mute
		if bad {
			col = p.signal
		}
		ui.Text(text).Style(s.FontSize(textMeta), s.TextColor(col), s.Padding(0, paneX, 8, paneX), s.NoShrink(true))
	}
	typ := u.drawerType(rid)
	switch {
	case typ == "direct":
		note(i18n.T("当前直接连接，选择节点后改为使用节点", "Connects directly now. Choose a node to use it instead"), false)
	case typ == "follow":
		note(i18n.T("当前与「其他流量」相同，选择节点后改为使用这个节点", "Goes the same way as Other now. Choose a node to use it instead"), false)
	case r.Broken != "" && r.Locked:
		note(lockedOutSay(), true)
	case r.Broken != "" && typ == routes.ModeFixed:
		note(fmt.Sprintf(i18n.T("%s 不通。选定的节点不会自动切换，请换一个能用的。", "%s is down. A chosen node doesn't switch by itself: pick one that works."), u.nodeDisplay(u.policy(rid).Fixed)), true)
	case r.Broken != "":
		note(fmt.Sprintf(i18n.T("「%s」范围内的节点都不可用", "None of the nodes %s may use work"), r.Name), true)
	case u.policy(rid).ByDownload() && typ == routes.ModeAuto:
		note(u.downloadSay(r, u.policy(rid)), false)
	}
	if downloadsAlike(u.snap.Get().Nodes) {
		note(i18n.T("测出来的下载速度都差不多：瓶颈可能在本地网络，换节点帮助不大。", "The download speeds came out about the same: the limit is likely your own connection, and another node won't help much."), false)
	}
	if typ != "direct" && typ != "follow" {
		u.siteStrip(p, r, u.pending("test:"+rid), "home")
	}
}

const (
	drawTicksW = 46
	drawMarkW  = 16
)

// drawColW is the width of a delay's column: Japanese's word for a timeout
// is longer.
func drawColW() float32 {
	if i18n.Lang() == "ja" {
		return 76
	}
	return nodeColW
}

// drawerRows is the list of nodes under its columns' names.
func (u *UI) drawerRows(p *pal, rid string, rows *ui.Memo[[]drawRow]) {
	d := &u.drawer
	type cols struct {
		by, group, site, main string
		downs                 bool
		n                     int
	}
	ui.DynamicOn(func() cols {
		list := rows.Get()
		k := cols{by: d.sort.Get(), group: d.group.Get(), main: u.route(rid).Main.Name}
		for _, r := range list {
			if r.head == "" {
				k.n++
				k.downs = r.downs
			}
		}
		if url := d.site.Get(); url != "" {
			k.site = url
			for _, t := range u.route(rid).Targets {
				if t.URL == url {
					k.site = t.Name
				}
			}
		}
		return k
	}, func(k cols) {
		head := func(key, name, tip string, start bool) {
			b := tableSortHead(p, "draw-sort-"+key, name, k.by == key, start, start, !start, func() { d.sort.Set(key) }).Style(s.NoShrink(true)).Tooltip(tip)
			if !start {
				b.Style(s.Width(drawColW()))
			}
		}
		tableHeadRule(ui.Row().Key("draw-cols").Style(s.Gap(nodeGap), s.Padding(7, paneX, 5, paneX), s.Align(s.Center), s.NoShrink(true)), p).Children(func() {
			head("name", i18n.T("名称", "Name"), i18n.T("按节点名称排序", "Sort by name"), true)
			head("source", i18n.T("来源顺序", "Source order"), i18n.T("按提供商里的顺序", "As the providers list them"), true)
			by := [][2]string{{"", i18n.T("不分组", "Not grouped")}, {"region", i18n.T("按地区", "By region")}, {"src", i18n.T("按来源", "By source")}, {"proto", i18n.T("按协议", "By protocol")}}
			word := by[0][1]
			for _, g := range by {
				if g[0] == k.group {
					word = g[1]
				}
			}
			ui.ButtonBase().Key("draw-group").Group().Label(word).Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Menu(func(m *ui.Menu) {
				for _, g := range by {
					m.Item(g[1]).ID("g" + g[0]).Radio(g[0] == k.group).OnClick(func() { d.group.Set(g[0]) })
				}
			}).Children(func() {
				tableHeadText(p, word, p.mute).Style(s.GroupHover(s.TextColor(p.ink)))
				chevron(p.mute, false)
			})
			ui.Text(fmt.Sprintf(i18n.T("%d 个", "%d"), k.n)).Style(s.FontSize(textLabel), s.FontFeatures("tnum"), s.TextColor(p.faint), s.NoWrap(true))
			ui.Spacer()
			tableHeadText(p, i18n.T("稳定性", "Stability"), p.mute).Style(s.Width(drawTicksW), s.NoShrink(true))
			head("ping", "Ping", i18n.T("从这台电脑 ping 节点服务器的耗时，不经过节点；服务器不回应时显示 —", "Time for the node's server to answer a ping from this computer, not going through the node. — if it doesn't answer"), false)
			main := k.main
			if main == "" {
				main = "URL"
			}
			head("", main, fmt.Sprintf(i18n.T("经节点请求 %s 的耗时，自动选择也按它", "Time to request %s through the node, which Auto also goes by"), ui.Untrack(func() string { return u.route(rid).Main.URL })), false)
			if k.site != "" {
				head("site", k.site, i18n.T("经每个节点打开它的耗时", "Time to open it through each node"), false)
			}
			if k.downs {
				head("down", i18n.T("下载", "Down"), i18n.T("经节点下载测速文件的速度，点「测下载」时才测", "How fast the test file came down through the node, tested when you click Downloads"), false)
			}
			ui.Box().Style(s.Width(drawMarkW), s.NoShrink(true))
		})
	})
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(30, paneX)).Children(func() {
			ui.Text(i18n.T("没有符合条件的节点", "No nodes match")).Style(s.FontSize(textBody), s.TextColor(p.mute))
		})
	}, func() {
		l := ui.List(rows.Get, drawKey, func(r drawRow, _ ui.ListRow) {
			if r.head != "" {
				ui.Row().Key(drawKey(r)).Style(s.Padding(10, paneX, 5, paneX), s.Align(s.Baseline), s.Justify(s.SpaceBetween), s.Background(p.sheet)).Children(func() {
					ui.Text(r.head).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink))
					ui.Text(r.sub).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute))
				})
				return
			}
			u.drawerNode(p, rid, r)
		}).Header(func(r drawRow) bool { return r.head != "" })
		// It opens on the node in use, and follows ↑ and ↓.
		at := func(ok func(drawRow) bool) int { return slices.IndexFunc(rows.Peek(), ok) }
		if i := ui.Untrack(func() int { return slices.IndexFunc(rows.Get(), func(r drawRow) bool { return r.on }) }); i > 3 {
			ui.Current().Post(func() { l.ScrollTo(i, s.Center) })
		}
		ui.Watch(d.hi.Get, func(hi, _ int) {
			if i := at(func(r drawRow) bool { return r.head == "" && r.i == hi }); hi >= 0 && i >= 0 {
				l.ScrollTo(i, s.Center)
			}
		})
		l.Key("drawer-nodes").Style(s.Grow(1), s.Basis(0), s.MinHeight(0)).OnHover(d.hold.Set)
	})
}

// drawerNode is a node in the drawer.
func (u *UI) drawerNode(p *pal, rid string, r drawRow) {
	n := r.n
	d := &u.drawer
	u.see(n.Name, ui.Untrack(func() string { return u.route(rid).Main.URL }))
	if site := d.site.Peek(); r.sites && site != "" {
		u.see(n.Name, site)
	}
	u.seePing(n.Name)
	more := protoShort(n.Type) + " · " + r.from
	if n.Where.Place == nil || !strings.Contains(n.Display, placeName(n)) {
		more = placeName(n) + " · " + more
	}
	hi := func() bool { return d.hi.Get() == r.i }
	b := ui.ButtonBase().Key(n.Name).Label(n.Display).Style(s.Direction(s.Horizontal), s.Gap(nodeGap), s.Padding(8, paneX), s.Align(s.Center), s.BorderColor(p.hair2), ruleB(p))
	tableRowFill(b, p, r.on)
	b.Style(s.When(hi, s.Background(p.hover))).Tooltip(fmt.Sprintf(i18n.T("订阅里的名称：%s", "Named in the subscription: %s"), display(n.Name))).OnClick(func() { u.pickDrawn(rid, n.Name) })
	num := func(text string, col s.Color) {
		ui.Text(text).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.Width(drawColW()), s.NoShrink(true), s.NoWrap(true), s.TextAlign(s.End), s.TextColor(col))
	}
	b.Children(func() {
		ui.Show(func() bool { return hi() }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(2), s.Background(p.ink))
		})
		flagBadge(p, nodeFlag(n), 14)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			shimmer(ui.Text(n.Display).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true)), r.sw, p)
			ui.Row().Style(s.Gap(5), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				ui.Text(more).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if !n.UDP {
					ui.Text(i18n.T("· 不支持 UDP", "· no UDP")).Style(s.FontSize(textMeta), s.TextColor(p.warn), s.NoWrap(true), s.NoShrink(true))
				}
				if r.out {
					ui.Text(i18n.T("· 不在自动选择范围内", "· outside Auto's range")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
				}
			})
		})
		ui.Row().Style(s.Width(drawTicksW), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			if hist := n.History; len(hist) > 0 && !r.testing {
				stabilityBars(p, hist[max(0, len(hist)-8):], 3, 12)
			}
		})
		num(fmtMs(n.Ping, n.Ping > 0), delayColor(p, n.Ping, n.Ping > 0))
		value := func(n NodeView, busy bool) {
			switch {
			case busy && !n.Tested:
				num("…", p.mute)
			case p.timedOut(n.Delay, n.Tested):
				ui.Row().Style(s.Width(drawColW()), s.NoShrink(true), s.Justify(s.End)).Children(func() { failedDelay(p, n, 11) })
			default:
				num(fmtDelay(n), delayColor(p, n.Delay, n.Tested))
			}
		}
		value(n, r.testing)
		if r.sites {
			t := r.site
			value(NodeView{Delay: t.Delay, Tested: t.Tested, Refused: t.Refused}, r.siteTest)
		}
		if r.downs {
			downloadCell(p, n.Download, r.loads)
		}
		ui.Row().Style(s.Width(drawMarkW), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
			switch {
			case r.on && r.fixed:
				ui.Icon(checkIcon).Style(s.Width(13), s.Height(13), s.TextColor(p.ink))
			case r.on:
				ui.Text("◆").Style(s.FontSize(textLabel), s.TextColor(p.ink))
			}
		})
	})
}

// drawerFoot says what a press on a node does, and leads to where the
// group's range and rules are.
func (u *UI) drawerFoot(p *pal, rid string, imported bool) {
	say := func() string {
		q := u.policy(rid)
		switch {
		case imported && !u.importedChooses(rid):
			return "" // the list says the core chooses
		case imported:
			return i18n.T("导入的配置：只能选择该分组的成员", "Imported config: only this group's members can be chosen")
		case u.route(rid).Locked:
			return i18n.T("出口已锁定，节点不可用时断开，不改为直接连接", "Exit locked: cut off when no node works, never sent direct")
		case u.snap.Get().Mode == "global":
			return i18n.T("切换到规则模式后，「其他流量」也使用这个节点", "Back in rule mode, Other uses this node too")
		}
		switch u.drawerType(rid) {
		case routes.ModeAuto:
			n := 0
			for _, nd := range u.snap.Get().Nodes {
				if nodeInScope(q, nd) {
					n++
				}
			}
			return fmt.Sprintf(i18n.T("从 %d 个节点中自动选择 · 点击节点可固定使用", "Chooses among %d nodes · press one to stay on it"), n)
		case routes.ModeFixed:
			if q.Fixed != "" {
				return fmt.Sprintf(i18n.T("已选定 %s，不会自动切换", "%s is chosen and doesn't switch by itself"), u.nodeDisplay(q.Fixed))
			}
		}
		return i18n.T("点击节点可固定使用，不再自动切换", "Press a node to stay on it, with no switching by itself")
	}
	ui.Row().Key("drawer-foot").Style(s.Gap(12), s.Padding(11, paneX, 14, paneX), s.Align(s.Center), s.NoShrink(true), ruleT(p), s.BorderColor(p.hair)).Children(func() {
		ui.Text(say).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).Tooltip(say)
		ui.DynamicOn(func() string {
			switch t := u.drawerType(rid); {
			case imported:
				return i18n.T("查看此分组 →", "View this group →")
			case t == "direct" || t == "follow" || t == routes.ModeFixed:
				return i18n.T("配置此分组 →", "Configure this group →")
			case t == routes.ModeOrder:
				return i18n.T("修改顺序和规则 →", "Change the order and rules →")
			}
			return i18n.T("修改范围和规则 →", "Change the range and rules →")
		}, func(label string) {
			link(p, label, func() {
				u.drawer.close()
				u.openRoutes(rid, "")
				u.cellTab().Set("")
			})
		})
	})
}

// drawerStep is a step further in: the test sites, or what a download test
// will take.
func (u *UI) drawerStep(p *pal, rid, sub string) {
	d := &u.drawer
	back := func() { d.sub.Set("") }
	in := motion
	in.Duration = 260 * time.Millisecond
	ui.Column().Key("step-"+sub).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), ruleT(p), s.BorderColor(p.hair),
		ui.Animate(&ui.Transition{Animation: in, Opacity: true, Pose: true}), s.Enter(s.Opacity(0), s.X(24))).Children(func() {
		ui.Row().Style(s.Padding(10, paneX, 0, paneX), s.NoShrink(true)).Children(func() {
			link(p, i18n.T("‹ 返回", "‹ Back"), back)
		})
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, paneX, 20, paneX)).Children(func() {
			ui.Column().Style(s.Gap(space3), s.Width(520)).Children(func() {
				if sub == "sites" {
					u.targetsBody(p, rid, back)
					return
				}
				u.bandwidthBody(p, rid, u.home.bwPlan, back)
			})
		})
	})
}
