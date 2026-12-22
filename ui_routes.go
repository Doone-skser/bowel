package main

// 路由组: where traffic goes. A strict tree: a rule belongs to one service,
// a service to one route group, and only a group has an exit. The left
// column lists the groups, the right is the chosen one: its strategy, the
// same control as 代理's in-place expansion, and its services with their
// rules. Every change applies at once.
//
// Design: docs/product-ia.md and prototype/groups.html.

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/geo"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/speed"
)

type routesUI struct {
	// drafts are the groups' unapplied changes to their nodes, by group
	// (ui_routes_draft.go): a map made anew on each change, never changed
	// in place. orderFocus is the button of an order's row that is to
	// take the focus, which follows a row moved from the keyboard
	// (focusOrder), "" for none.
	drafts     *ui.Signal[map[string]*policyDraft]
	orderFocus *ui.Signal[string]
	// detail is the open group's side of the list, for a remote to go into.
	detail ui.Element

	group *ui.Signal[string] // the group shown
	svc   *ui.Signal[string] // the service open, "" for none
	test  *ui.Signal[string] // 测试一个地址
	// phoneSort: on a phone, the list of groups shows ↑ and ↓ on each row
	// to reorder them, as a desktop drags (ui_phone_routes.go).
	phoneSort *ui.Signal[bool]
	// fillDNS: the imported config's page is asking before it copies the
	// config's DNS into the settings.
	fillDNS *ui.Signal[bool]
	// The dialog of an imported group's test URL: open, whose, what is
	// typed and what was wrong with it (ui_imported_url.go).
	urlOpen               *ui.Signal[bool]
	urlOf, urlNew, urlErr *ui.Signal[string]

	// The group's name as typed, and whose it is; focusName has its field
	// take the focus as it is made, a group just made.
	name, nameOf, nameErr *ui.Signal[string]
	nameEl                ui.Element
	focusName             bool

	// The open service's name as typed, and whose it is.
	sname, snameOf, snameErr *ui.Signal[string]

	// The new rule of the open service, and its field as last made.
	rule, kind, ruleErr *ui.Signal[string]
	resolve             *ui.Signal[bool] // a rule of addresses looks names up (UserRule.Resolve)
	ruleEl              ui.Element
	conflict            *ui.Signal[*ruleConflict]
	picker              appPicker            // the apps a rule of kind 应用 can be for
	apps                *ui.Signal[[]string] // the apps picked for new rules of kind 应用
	appsOpen            *ui.Signal[bool]     // their dropdown shows
	appsListed          *ui.Signal[int]      // the listings picker took: its fields are no signals

	// The rule of the user's edited in its row, by its text as mihomo
	// writes it ("" for none), and what it becomes.
	editing                               *ui.Signal[string]
	editVal, editKind, editRoute, editErr *ui.Signal[string]

	delOf   *ui.Signal[string] // the group 删除分组's dialog is about
	delOpen *ui.Signal[bool]   // that dialog shows
	delTo   *ui.Signal[string] // who inherits a group being deleted
	delDrop *ui.Signal[bool]   // the user's own rules and services go with it
	delPack *ui.Signal[bool]   // and the group pack it is of, its services wherever they are

	// itemDel is the service or the rule 删除's dialog asks about, while
	// itemOpen shows it (itemDeleteDialog).
	itemDel  *ui.Signal[itemDel]
	itemOpen *ui.Signal[bool]

	// reveal is a service just opened, made or moved here, to bring into
	// view once it shows.
	reveal *ui.Signal[string]

	rs ruleSetDraft // 导入规则集

	// dsc is the open group's body scroll (detailScroll), which its title
	// folds away by (headFolds); listIn how far what 路由组's list has
	// that the board's lacks has come in, 0 to 1 (slideIn), nil once in.
	dsc    *ui.Signal[*ui.ScrollState]
	listIn *ui.Animated

	// order is what the list's order makes of the rules; added is the
	// rule just added, by its routes.ShadowKey, to say what the order
	// makes of it while that holds.
	order *ui.Memo[routeOrder]
	added *ui.Signal[string]
}

// newRoutesUI makes the routes cell's state for u.
func newRoutesUI(u *UI) routesUI {
	str := func() *ui.Signal[string] { return ui.NewSignal("") }
	no := func() *ui.Signal[bool] { return ui.NewSignal(false) }
	return routesUI{
		drafts:     ui.NewSignalFunc(map[string]*policyDraft(nil), nil),
		orderFocus: str(),
		group:      str(), svc: str(), test: str(),
		phoneSort: no(), fillDNS: no(), urlOpen: no(), urlOf: ui.NewSignal(""), urlNew: ui.NewSignal(""), urlErr: ui.NewSignal(""),
		name: str(), nameOf: str(), nameErr: str(),
		sname: str(), snameOf: str(), snameErr: str(),
		rule: str(), kind: str(), ruleErr: str(),
		resolve:  no(),
		conflict: ui.NewSignal[*ruleConflict](nil),
		apps:     ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
		appsOpen: no(), appsListed: ui.NewSignal(0),
		editing: str(), editVal: str(), editKind: str(), editRoute: str(), editErr: str(),
		delOf: str(), delOpen: no(), delTo: str(), delDrop: no(), delPack: no(),
		itemDel: ui.NewSignal(itemDel{}), itemOpen: no(),
		reveal: str(),
		rs:     newRuleSetDraft(),
		dsc:    ui.NewSignal[*ui.ScrollState](nil),
		order:  ui.NewMemoFunc(u.orderNow, nil),
		added:  str(),
	}
}

// The board's state the routes cell reads and sets (homeUI's): which cell
// is expanded and which group in it, the detail's tab, the node list's
// filters, and the dialogs of its 测速.
func (u *UI) cellX() *ui.Signal[string]          { return u.home.x }
func (u *UI) cellSub() *ui.Signal[string]        { return u.home.sub }
func (u *UI) cellTab() *ui.Signal[string]        { return u.home.dtab }
func (u *UI) cellRegion() *ui.Signal[string]     { return u.home.region }
func (u *UI) cellQuery() *ui.Signal[string]      { return u.home.query }
func (u *UI) cellPicking() *ui.Signal[string]    { return u.home.picking }
func (u *UI) cellRegionsEdit() *ui.Signal[bool]  { return u.home.regionsEdit }
func (u *UI) cellTargetsOpen() *ui.Signal[bool]  { return u.home.targetsOpen }
func (u *UI) cellTargetsNew() *ui.Signal[string] { return u.home.targetsNew }
func (u *UI) cellTargetsErr() *ui.Signal[string] { return u.home.targetsErr }
func (u *UI) cellBwOpen() *ui.Signal[bool]       { return u.home.bwOpen }
func (u *UI) closeCell()                         { u.cellX().Set(""); u.cellSub().Set("") }
func (u *UI) clearNodeFilter() {
	u.cellRegion().Set("")
	u.cellQuery().Set("")
	u.cellPicking().Set("")
}
func (u *UI) settingsNow() settings.Settings { return ui.Untrack(u.shownSettings) }
func (u *UI) builtNow() []routes.Route       { return ui.Untrack(u.built) }
func (u *UI) snapNow() Snapshot              { return u.snap.Peek() }
func (u *UI) policyNow(rid string) routes.Policy {
	return ui.Untrack(func() routes.Policy { return u.policy(rid) })
}
func (u *UI) routeNow(rid string) RouteView        { return u.snap.Peek().route(rid) }
func (u *UI) nodeNow(name string) (NodeView, bool) { return nodeIn(u.snap.Peek().Nodes, name) }
func (u *UI) importedNow() bool                    { return u.snap.Peek().Imported != nil }
func (u *UI) imported() bool                       { return u.snap.Get().Imported != nil }
func (u *UI) drafting(rid string) func() bool      { return func() bool { return u.drafted(rid) } }
func (u *UI) groupTitle(rid string) func() string  { return func() string { return u.route(rid).Name } }
func (u *UI) exitWordNow(r RouteView) string {
	return ui.Untrack(func() string { return u.exitWord(r) })
}
func (u *UI) orderNowFor(rid string) []string { return u.policyNow(rid).Order }
func nodeIn(nodes []NodeView, name string) (NodeView, bool) {
	for _, n := range nodes {
		if n.Name == name {
			return n, true
		}
	}
	return NodeView{}, false
}

// built is the route groups of the settings shown. Read in a binding, it
// follows them.
func (u *UI) built() []routes.Route {
	s := u.shownSettings()
	return routes.Build(s.Routing, s.Rules)
}

// groupOf is group id among all.
func groupOf(all []routes.Route, id string) (routes.Route, bool) {
	if i := slices.IndexFunc(all, func(g routes.Route) bool { return g.ID == id }); i >= 0 {
		return all[i], true
	}
	return routes.Route{}, false
}

// serviceOf is service id among all's.
func serviceOf(all []routes.Route, id string) (routes.Service, bool) {
	for _, g := range all {
		if i := slices.IndexFunc(g.Services, func(s routes.Service) bool { return s.ID == id }); i >= 0 {
			return g.Services[i], true
		}
	}
	return routes.Service{}, false
}

// ruleConflict is a rule that is already in another service.
type ruleConflict struct {
	rule routes.UserRule
	from routes.Service
}

// routeKinds are the choices for a new rule's kind; "" guesses. An
// application is among them where a rule for one can work.
func routeKinds() []string {
	out := []string{"", routes.KindSuffix, routes.KindDomain, routes.KindKeyword, routes.KindIP, routes.KindGeo, routes.KindGeoIP, routes.KindPort}
	if routes.AppRules {
		out = append(out, routes.KindApp)
	}
	return out
}

func routeKindLabels() []string {
	out := []string{i18n.T("自动识别", "Detect")}
	for _, k := range routeKinds()[1:] {
		out = append(out, routes.KindName(k))
	}
	return out
}

// openRoutes shows 路由组 at a group, and in it a service if svc is given.
// On desktop it switches to the 路由组 tab; on phones, tablets and TVs it
// expands the routes cell on 代理 instead.
func (u *UI) openRoutes(group, svc string) {
	if u.hasRoutesTab() {
		u.page.Set("routes")
	} else {
		u.page.Set("home")
		u.cellX().Set("routes")
	}
	if group != "" {
		u.cellSub().Set("") // so that the group opens afresh, its drafts cleared
		u.openGroup(group)
	}
	u.routes.svc.Set(svc)
	u.routes.reveal.Set(svc)
	if svc != "" {
		u.cellTab().Set("rules")
	}
}

// ruleHome is where in 路由组 the rule a connection matched lives, read
// once, as ruleOf.
func (u *UI) ruleHome(cn Conn) (group, svc string, ok bool) {
	if u.snap.Peek().Imported != nil {
		return "", "", false // the rule is the config's: nowhere here to show it
	}
	st := ui.Untrack(u.shownSettings)
	sv, found := routes.FindMatched(routes.Build(st.Routing, st.Rules), cn.Rule, cn.Payload)
	return sv.Group, sv.ID, found
}

func (u *UI) selectGroup(id string) {
	r := &u.routes
	r.group.Set(id)
	r.svc.Set("")
	r.nameOf.Set("")
	r.nameErr.Set("")
	r.reveal.Set("")
	u.clearNodeFilter()
	if u.cellX().Peek() == "routes" || u.page.Peek() == "routes" {
		u.cellSub().Set(id) // a group moved to or left for opens in the detail
	}
	u.clearRuleDraft()
	u.closeRuleSetImport()
}

func (u *UI) clearRuleDraft() {
	r := &u.routes
	for _, s := range []*ui.Signal[string]{r.rule, r.ruleErr, r.snameOf, r.snameErr, r.editing, r.editErr, r.added} {
		s.Set("")
	}
	r.conflict.Set(nil)
	r.resolve.Set(false)
}

// setRule puts r in the rules, or takes it out, and closes the connections
// it matches that go elsewhere, so that the change shows.
func (u *UI) setRule(r routes.UserRule, removed bool) {
	keep := r.Route
	if removed {
		keep = ""
	}
	u.changeRouting(func(s *settings.Settings) {
		if removed {
			s.Rules = routes.Remove(s.Rules, r)
			return
		}
		s.Routing.Claim(s.Rules, r)
		s.Rules = routes.Upsert(s.Rules, r)
	}, func() { u.app.reroute(r, keep) })
}

// policy is route rid's policy as the page shows it: the settings', with
// the group's unapplied changes if it has any (savedPolicy is without).
// Read in a binding, it follows both.
func (u *UI) policy(rid string) routes.Policy {
	q := u.savedPolicy(rid)
	if d := u.draft(rid); d != nil {
		q = draftOnto(q, d.base, d.cur)
	}
	return q
}

// setStrategy switches group rid to mode. That is a selector's position,
// set at once, but for the first switch to 顺序选择: its list is the
// config's, so it begins in the group's draft, with the list it is seeded
// with. Choosing another strategy takes that switch out of the draft again.
func (u *UI) setStrategy(rid, mode string) {
	if u.policyNow(rid).Mode == mode {
		return
	}
	cur := u.routeNow(rid).Node
	u.clearNodeFilter()
	saved := ui.Untrack(func() routes.Policy { return u.savedPolicy(rid) })
	if mode == routes.ModeOrder && saved.Mode != routes.ModeOrder && len(saved.Order) == 0 {
		u.draftPolicy(rid, func(q *routes.Policy) {
			if len(q.Order) == 0 && cur != "" {
				q.Order = []string{cur}
			}
			q.Mode = routes.ModeOrder
		})
		return
	}
	u.undraftMode(rid)
	if saved.Mode != mode {
		u.changeRouting(func(s *settings.Settings) { s.Routing.SetStrategy(rid, mode, cur) }, nil)
	}
}

// changePolicy edits a group's strategy settings at once. Which nodes it
// may use is changed in its draft instead (draftPolicy).
func (u *UI) changePolicy(rid string, fn func(*routes.Policy)) {
	u.changeRouting(func(s *settings.Settings) { s.Routing.ChangePolicy(rid, fn) }, nil)
}

func modeName(mode string) string {
	switch mode {
	case routes.ModeOrder:
		return i18n.T("顺序备用", "Backup order")
	case routes.ModeFixed:
		return i18n.T("固定节点", "Fixed node")
	}
	return i18n.T("自动最快", "Fastest")
}

// setExitDirect says whether group rid's traffic goes without a node, or
// by its own node, and closes its connections, so that the change shows.
// Either way it stops following the default route.
func (u *UI) setExitDirect(rid string, on bool) {
	u.changeRouting(func(s *settings.Settings) {
		s.Routing.ChangePolicy(rid, func(q *routes.Policy) { q.Direct, q.Follow = on, false })
	}, func() { u.app.closeRoute(rid) })
}

// setFollow sends group rid's traffic the way the default route goes, and
// closes its connections, so that the change shows.
func (u *UI) setFollow(rid string) {
	u.changeRouting(func(s *settings.Settings) {
		s.Routing.ChangePolicy(rid, func(q *routes.Policy) { q.Direct, q.Follow = false, true })
	}, func() { u.app.closeRoute(rid) })
}

// chip is one choice of a row of toggles. It keeps the width widest takes
// chosen, the widest its label gets, so that in a row that wraps, choosing
// never moves a chip to another line from under the pointer. widest is the
// label with its highest count; a lower one has no more digits, but can be
// wider, as 0 is than 1, so the digits are measured as the widest there is.
func chip(p *pal, key, label, widest string, on bool, onClick func()) {
	chipStruck(p, key, label, widest, on, false, onClick)
}

// chipStruck is a chip whose label, if struck, is crossed out: a choice
// that leaves its thing out.
func chipStruck(p *pal, key, label, widest string, on, struck bool, onClick func()) {
	face := p.face(style.Of(style.FontSize(p.measureSize(textMeta)), style.FontWeight(600)))
	measure := func(s string) float32 { return ui.ShapeText(s, face, 0).Width }
	digit, dw := '0', float32(0)
	for d := '0'; d <= '9'; d++ {
		if w := measure(string(d)); w > dw {
			digit, dw = d, w
		}
	}
	tw := measure(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return digit
		}
		return r
	}, widest))
	b := ui.ButtonBase().Key(key).Style(style.Height(ctlChipH), style.Padding(0, 10), style.Radius(p.r(radiusPill)), style.NoShrink(true), style.MinWidth(tw+20), style.Justify(style.Center), style.Align(style.Center)).Role(ui.RoleCheckBox).Checked(on)
	if on {
		b.Style(style.Background(p.hair2))
	} else {
		b.Style(style.Pressed(style.Background(p.hair)))
	}
	col, w := p.mute, 500
	if on {
		col, w = p.ink, 600
	}
	b.OnClick(onClick).Children(func() {
		ui.Text(label).Style(style.FontSize(textMeta), style.FontWeight(style.Weight(w)), style.TextColor(col), style.NoWrap(true), style.Strikethrough(struck))
	})
}

// toggled is list with v added, or taken out if it was in.
func toggled(list []string, v string) []string {
	if i := slices.Index(list, v); i >= 0 {
		return slices.Delete(slices.Clone(list), i, i+1)
	}
	return append(slices.Clone(list), v)
}

// scopeChips is 自动最快's range in the node list's filter box: which
// nodes the fastest is picked from, and how. As 活动's conditions, only
// what is set shows, a chip whose menu changes it and whose × sets it
// back; ＋ 筛选 after the search holds them all. q is the group's policy
// as the chips are made; their menus read it as they open.
func (u *UI) scopeChips(p *pal, rid string, q routes.Policy) []scopeField {
	fields := []scopeField{u.regionMenu(p, rid, q), u.providerMenu(p, rid, q), u.nodesMenu(p, rid, q), u.byMenu(p, rid, q)}
	for _, f := range fields {
		if f.set {
			scopeChip(p, f)
		}
	}
	ui.Show(func() bool { return u.cellPicking().Get() == rid }, func() {
		ui.ButtonBase().Key("done").Style(style.Padding(3, 6)).OnClick(func() { u.cellPicking().Set("") }).Children(func() {
			ui.Text(i18n.T("完成", "Done")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.Underline(true), style.NoWrap(true))
		})
	})
	return fields
}

// scopeField is one of the node list's filters: its chip's key, what it
// is and what is chosen, whether that is other than all, how to go back
// to all, and its menu.
type scopeField struct {
	key, label, value string
	set               bool
	reset             func()
	build             func(m *ui.Menu)
}

// scopeChip is a filter that is set: its menu, and × setting it back,
// inside one bordered pill so hover/focus never splits between the two.
func scopeChip(p *pal, f scopeField) {
	ui.Row().Key("chip:"+f.key).Style(style.Align(style.Center), style.NoShrink(true), style.Radius(p.r(radiusInner)), style.BorderWidth(1), style.BorderColor(p.hair), style.Background(p.hair2), style.Overflow(style.Clip)).Children(func() {
		scopePill(p, f.key, f.label, f.value, f.build).Style(style.BorderWidth(0), style.Radius(0))
		ui.Box().Style(style.Width(1), style.AlignSelf(style.Stretch), style.Background(p.hair)).IgnoreInput(true).AccessHidden(true)
		x := ui.ButtonBase().Key("x:"+f.key).Group().Style(style.Padding(0, 7, 0, 5), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Background(p.hair2)).
			Label(i18n.T("去掉这个条件", "Remove this condition")).Tooltip(i18n.T("去掉这个条件", "Remove this condition")).OnClick(f.reset)
		x.Children(func() {
			ui.Text("×").Style(style.FontSize(textBody), style.TextColor(p.mute))
		})
	})
}

// scopeAdd is ＋ 筛选: each filter a submenu, its value beside it.
func scopeAdd(p *pal, fields func() []scopeField) {
	label := i18n.T("＋ 筛选", "＋ Filter")
	b := ui.ButtonBase().Key("fadd").Label(label)
	col := ctlFrame(b, p, ctlQuiet, ctlChipH)
	b.Style(style.Radius(p.r(ctlR-1)), style.Padding(0, 9))
	b.Children(func() { ctlWord(p, label, col, 600).Style(style.FontSize(textMeta), ctlQuietWord(p)) })
	b.Menu(func(m *ui.Menu) {
		m.MaxWidth(320)
		for _, f := range fields() {
			m.Submenu(f.label, f.build).ID(f.key).Trailing(f.value)
		}
	})
}

// commonRegionsRow is the common regions being chosen, as chips, under
// the filter box while 地区's 调整常用地区 is on. The counts are of the
// sources q, the group's policy as the row is made, allows.
func (u *UI) commonRegionsRow(p *pal, q routes.Policy) {
	ui.Row().Key("common").Style(style.Wrap(true), style.GapX(2), style.GapY(4), style.Align(style.Center), style.Padding(0, paneX, space3, paneX), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
		ui.Dynamic(func() {
			nodes := u.snap.Get().Nodes
			count := func(match func(NodeView) bool) string {
				n := 0
				for _, v := range nodes {
					if match(v) {
						n++
					}
				}
				return fmt.Sprintf(" %d", n)
			}
			u.commonEditor(p, u.shownSettings().CommonRegions, regionCounts(nodes), func(r string) (label, widest string) {
				in := func(n NodeView) bool { return n.Where.Place != nil && n.Where.Place.Country == r }
				return r + count(func(n NodeView) bool {
					return in(n) && q.FromProvider(n.Provider)
				}), r + count(in)
			})
		})
	})
}

// nodeRegion is one of the node list's regions: a country, "" for all,
// or "?" for nodes whose place isn't known.
type nodeRegion struct{ id, flag, label string }

// regionChip is the region the list shows outside 自动最快: a chip in the
// filter box while one is chosen, and ＋ 筛选's 地区, whose menu has each
// region's nodes counted.
func (u *UI) regionChip(p *pal, regions []nodeRegion) []scopeField {
	count := func(id string) int {
		n := 0
		for _, v := range u.snap.Peek().Nodes {
			switch pl := v.Where.Place; {
			case id == "", id == "?" && pl == nil, pl != nil && pl.Country == id:
				n++
			}
		}
		return n
	}
	word := func(r nodeRegion) string {
		switch {
		case r.id == "":
			return i18n.T("全部地区", "All regions")
		case r.flag != "" && r.flag != "-":
			return r.flag + " " + r.label
		}
		return r.label
	}
	field := func(cur string) scopeField {
		shown := regions[0]
		for _, r := range regions {
			if r.id == cur {
				shown = r
			}
		}
		value := word(shown)
		if shown.id == "" {
			value = i18n.T("全部", "All")
		}
		return scopeField{key: "region", label: i18n.T("地区", "Where"), value: value, set: cur != "",
			reset: func() { u.cellRegion().Set("") },
			build: func(m *ui.Menu) {
				now := u.cellRegion().Peek()
				for _, r := range regions {
					n := count(r.id)
					if n == 0 && r.id != "" && r.id != now {
						continue
					}
					item := r
					if r.id != "" && r.id != "?" {
						item.label = regionMenuLabel(r.id)
					}
					m.Item(word(item)).ID("r" + r.id).Radio(now == r.id).Trailing(fmt.Sprint(n)).OnClick(func() { u.cellRegion().Set(r.id) })
				}
			}}
	}
	ui.DynamicOn(u.cellRegion().Get, func(cur string) {
		if f := field(cur); f.set {
			scopeChip(p, f)
		}
	})
	return []scopeField{field(u.cellRegion().Peek())}
}

// routeTestBtn is the node list's 测速, as 提供商's: a dropdown of the
// tests, which while one runs says so. byDownload is a group that picks
// by download speed, whose download test is a round of its schedule now
// (issue 267); shown is the nodes the filters leave, which a download
// test takes its nodes from.
func (u *UI) routeTestBtn(p *pal, rid string, testing, downloading, byDownload bool, shown func() []string) {
	if testing || downloading {
		label := i18n.T("测速中…", "Testing…")
		if downloading {
			label = i18n.T("下载测速中…", "Downloading…")
		}
		// Busy: the toolkit's dimming would fade the shimmer that says so.
		b := ui.ButtonBase().Key("test").Label(label).Disabled(true).DimDisabled(false).Busy(true)
		col := ctlFrame(b, p, ctlPlain, ctlM)
		b.Children(func() { shimmer(ctlWord(p, label, col, 500), true, p) })
		return
	}
	b := selectBtn(p, i18n.T("测速", "Test"), ctlM, false).Key("test")
	bwLabel := i18n.T("测下载", "Downloads")
	bwTip := i18n.T("经延迟最低的几个节点各下载一个测速文件，比较真实的下载速度；会用掉一些流量，开始前会先告诉你", "Download a test file through the few nodes with the lowest delay, to compare real download speeds. It uses some traffic; you're told how much before it starts")
	if byDownload {
		bwLabel = i18n.T("现在测一轮", "Test round now")
		bwTip = i18n.T("不等下一轮，现在就测，测完换到下载最快的节点，下一轮从测完时算起；开始前会先告诉你用掉多少流量", "Run the next round now instead of waiting: the fastest download is chosen, and the next round is counted from then. You're told how much traffic it uses before it starts")
	}
	b.Menu(func(m *ui.Menu) {
		m.Item(i18n.T("全部测速", "Test all")).Subtitle(i18n.T("测列表里每个节点的延迟，在这个分组的测速站点上", "Tests the delay of every node listed, on this group's test sites")).OnClick(func() {
			u.do(func() error { return u.app.testRoute(bg(), rid) })
		})
		m.Item(bwLabel).Subtitle(bwTip).OnClick(func() {
			nodes := shown()
			if u.app != nil {
				u.home.bwPlan = u.app.planBandwidth(rid, nodes)
			} else { // a test's UI: the rows the plan is made from
				u.home.bwPlan = bandwidthPlan{Nodes: nodes, Cap: speed.DownloadCap, MaxBytes: int64(len(nodes)) * speed.DownloadCap, URL: settings.Defaults.DownloadURL}
			}
			u.cellBwOpen().Set(true)
		})
		m.Separator()
		m.Item(i18n.T("测速站点…", "Test sites…")).Subtitle(i18n.T("延迟按第一个站点测，其余的经当前节点测来参考", "Delays are tested on the first site; the rest only through the current node, for reference")).OnClick(func() {
			u.cellTargetsOpen().Set(true)
			u.cellTargetsNew().Set("")
			u.cellTargetsErr().Set("")
		})
	})
}

// nodesMenu is 自动最快's 节点: every node the regions and sources allow,
// or the ones picked in the list, which are the only ones used or the
// ones left out.
func (u *UI) nodesMenu(p *pal, rid string, q routes.Policy) scopeField {
	picking := u.cellPicking().Peek() == rid
	value := i18n.T("全部", "All")
	switch {
	case len(q.Nodes) > 0 && q.ExceptNodes:
		value = fmt.Sprintf(i18n.T("已排除 %d", "%d excluded"), len(q.Nodes))
	case len(q.Nodes) > 0:
		value = fmt.Sprintf(i18n.T("已选 %d", "%d picked"), len(q.Nodes))
	case picking:
		value = i18n.T("挑选中", "Picking")
	}
	all := func() {
		u.cellPicking().Set("")
		u.draftPolicy(rid, func(q *routes.Policy) { q.Nodes, q.ExceptNodes = nil, false })
	}
	return scopeField{key: "nodes-menu", label: i18n.T("节点", "Nodes"), value: value, set: len(q.Nodes) > 0 || picking,
		reset: all,
		build: func(m *ui.Menu) {
			q := u.policyNow(rid)
			picking := u.cellPicking().Peek() == rid
			m.Item(i18n.T("全部节点", "All nodes")).ID("all").Radio(len(q.Nodes) == 0 && !picking).OnClick(all)
			pick := i18n.T("在列表里挑选…", "Pick in the list…")
			if len(q.Nodes) > 0 {
				pick = i18n.T("在列表里改选…", "Change the picks…")
			}
			m.Item(pick).ID("pick").Radio(len(q.Nodes) > 0 || picking).OnClick(func() { u.cellPicking().Set(rid) })
			if picking || len(q.Nodes) > 0 {
				m.Separator()
				m.Item(i18n.T("只用所选", "Only these")).ID("only").Radio(!q.ExceptNodes).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) { q.ExceptNodes = false })
				})
				m.Item(i18n.T("排除所选", "All but these")).ID("except").Radio(q.ExceptNodes).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) { q.ExceptNodes = true })
				})
			}
		}}
}

// byMenu is 自动最快's 选法: by delay, or by download speed on a schedule.
func (u *UI) byMenu(p *pal, rid string, q routes.Policy) scopeField {
	every := func(hrs int) string { return fmt.Sprintf(i18n.T("每 %d 小时", "Every %d h"), hrs) }
	value := i18n.T("延迟", "Delay")
	if q.DownloadEvery > 0 {
		value = i18n.T("下载速度 · ", "Download · ") + every(q.DownloadEvery)
	}
	set := func(hrs int) func() {
		return func() { u.changePolicy(rid, func(q *routes.Policy) { q.DownloadEvery = hrs }) }
	}
	return scopeField{key: "by-menu", label: i18n.T("选法", "By"), value: value, set: q.DownloadEvery > 0,
		reset: set(0),
		build: func(m *ui.Menu) {
			q := u.policyNow(rid)
			m.Item(i18n.T("延迟最低", "Lowest delay")).ID("delay").Radio(q.DownloadEvery == 0).OnClick(set(0))
			m.Separator()
			m.Item(i18n.T("下载速度最快，测速间隔：", "Fastest download, tested:")).ID("dl-head").Disabled(true)
			for _, hrs := range routes.DownloadEveries {
				m.Item(every(hrs)).ID(fmt.Sprint("every", hrs)).Radio(q.DownloadEvery == hrs).OnClick(set(hrs))
			}
		}}
}

// exitWord is where a group leaves now, in a few words. Read in a binding,
// it follows the nodes.
func (u *UI) exitWord(r RouteView) string {
	if r.Direct {
		return noNodeWord(r)
	}
	switch r.Broken {
	case "":
	case "fixed":
		return fmt.Sprintf(i18n.T("%s 不通", "%s is down"), u.nodeDisplay(r.Policy.Fixed))
	default:
		return i18n.T("没有可用节点", "No usable node")
	}
	if n, ok := u.node(r.Node); ok {
		return nodeFlag2(n) + n.Display
	}
	return "—"
}

func (u *UI) nodeDisplay(name string) string {
	if n, ok := u.node(name); ok {
		return n.Display
	}
	return geo.Label(display(name))
}

// nodeFlag2 is a node's flag as text, with a space after it.
func nodeFlag2(n NodeView) string {
	if n.Where.Place != nil && n.Where.Place.Flag != "" {
		return n.Where.Place.Flag + " "
	}
	return ""
}

// policyWord is a strategy in a few words: 自动最快 · HK.
func (u *UI) policyWord(r RouteView) string {
	if u.following(r.ID) {
		return followWord()
	}
	if r.Direct {
		return noNodeWord(r)
	}
	q := u.policy(r.ID)
	switch q.Mode {
	case routes.ModeOrder:
		if i := slices.Index(q.Order, r.Node); i >= 0 && r.Broken == "" {
			return fmt.Sprintf(i18n.T("顺序备用 · 第 %d 位", "Backup order · No. %d"), i+1)
		}
	case routes.ModeAuto:
		name := modeName(q.Mode)
		if q.ByDownload() {
			name = i18n.T("下载最快", "Fastest download")
		}
		if w := scopeWord(q, u.providerName); w != "" {
			return name + " · " + w
		}
		return name
	}
	return modeName(q.Mode)
}

// delayWord is a group's delay, and whether its node was tested.
func (u *UI) delayWord(r RouteView) (string, style.Color, bool) {
	n, ok := u.node(r.Node)
	if r.Direct || r.Broken != "" || !ok {
		return "—", style.Transparent, false
	}
	n = n.On(r.ID)
	u.see(n.Name, r.Main.URL)
	return fmtDelay(n), style.Transparent, n.Tested
}

// ---- The page ----

// groupDrag and setDrag are a route group and a rule set being dragged to
// another's place, by their ids.
type (
	groupDrag string
	setDrag   string
)

// shiftGroup moves group id by one place, up or down, in the match order.
func (u *UI) shiftGroup(id string, by int) {
	ids := u.settingsNow().Routing.GroupOrder()
	if i := slices.Index(ids, id); i >= 0 && i+by >= 0 && i+by < len(ids) && routes.Movable(ids[i+by]) {
		u.changeRouting(func(s *settings.Settings) { s.Routing.MoveGroup(id, ids[i+by]) }, nil)
	}
}

// sortsGroup makes group id's row b the place of a group dragged to it.
// mark, called among the row's children, draws the edge the dragged group
// would come in at: under this one if it comes from above, over it if from
// below. The group is dragged by its grip (groupGrip), not by the row: the
// rest of the row scrolls the list under a finger, and opens the group.
func (u *UI) sortsGroup(p *pal, b ui.Element, id string) (mark func()) {
	order := func() []string { return u.settingsNow().Routing.GroupOrder() }
	sortsByKey(b, func(by int) { u.shiftGroup(id, by) })
	return sortsRow(p, b, func(d groupDrag) bool { return string(d) != id },
		func(d groupDrag) bool { return slices.Index(order(), string(d)) < slices.Index(order(), id) },
		func(d groupDrag) {
			u.changeRouting(func(s *settings.Settings) { s.Routing.MoveGroup(string(d), id) }, nil)
		})
}

// groupGrip is the handle group id's row b is dragged by: the row's left
// edge, w wide and as tall as the row (dragGrip).
func (u *UI) groupGrip(p *pal, b ui.Element, id string, w float32) ui.Element {
	return dragGrip(p, b, groupDrag(id), w, sideGripIn)
}

// gripsNow is whether rows have handles: a remote drags nothing, it holds
// OK on a row, or has ↑ and ↓ beside it.
func gripsNow() bool { return !remoteUI() && !tvNative() }

// dragGrip is the handle row b is dragged by, carrying v: its left edge,
// w wide and as tall as the row, the grip in it in DIPs in. The grip is
// always there on a phone and a tablet, whose fingers point at nothing, and
// on a desktop while the pointer is on the row; while it drags, the row
// fades where it was. Called after what it lies on, as the row's
// mark, which it is dragged by too. A finger on it drags at once, rather
// than scrolls the list. A press on it that drags nothing is its own, not
// the row's: what the row does when clicked, it is given too.
func dragGrip(p *pal, b ui.Element, v any, w, in float32) ui.Element {
	dragging := ui.NewSignal(false)
	b.Group().Style(ui.LiveOpacity(func() float32 {
		if dragging.Get() {
			return .35
		}
		return 1
	}))
	g := ui.Column().Key("grip").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(w), style.Padding(0, 0, 0, in), style.Justify(style.Center), style.Align(style.Start),
		style.Cursor(style.CursorGrab), style.When(dragging, style.Cursor(style.CursorGrabbing))).
		Drag(v).OnDragging(dragging.Set).OnPointer(func(ui.PointerEvent) {}).DragAxis(style.Vertical).Tooltip(sortHint()).AccessHidden(true)
	return g.Children(func() {
		if !gripsNow() {
			return
		}
		rest := p.faint
		if !ui.Untrack(onPhone) && !onPad() {
			rest = rest.Alpha(0)
		}
		grip(rest, 8, style.GroupHover(style.Background(p.mute)), style.When(dragging, style.Background(p.ink2)))
	})
}

// grip is three bars, the mark of a row that can be dragged, in a box of
// size; more styles the bars, as their color under the pointer.
func grip(col style.Color, size float32, more ...style.Attr) ui.Element {
	return ui.Column().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Stretch), style.Gap(2.5)).IgnoreInput(true).AccessHidden(true).Children(func() {
		for range 3 {
			ui.Box().Style(style.Height(1.5), style.Radius(radiusMark), style.Background(col)).Style(more...)
		}
	})
}

// testerPath is where the address being tested goes, as one chip: the
// node it leaves by, which opens its group at the rule; the group, the
// service and the rule in its tooltip. Nothing while the field is empty.
// It follows what is typed and the settings.
func (u *UI) testerPath(p *pal) {
	st := &u.routes
	quiet := func(word, tip string, col style.Color) {
		ui.Text(word).Style(style.FontSize(textMeta), style.TextColor(col), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Margin(0, 6, 0, 0)).Tooltip(tip)
	}
	ui.Dynamic(func() {
		typed := st.test.Get()
		if strings.TrimSpace(typed) == "" {
			return
		}
		conn, err := routes.ParseConn(typed)
		if err != nil {
			quiet(i18n.T("看不懂", "Can't read it"), err.Error(), p.signal)
			return
		}
		s := u.shownSettings()
		all := routes.Build(s.Routing, s.Rules)
		host := conn.Host
		if r, ok := u.takenByDev(all, routes.Active(all, s.Rules), host); ok && host != "" { // before every group
			to := r.Target
			if to == devnet.Direct {
				to = i18n.T("直接连接", "Direct")
			}
			chip := ui.Row().Key("dev").Style(style.Gap(6), style.Align(style.Center), style.Padding(3, 8), style.Radius(p.r(radiusInner)), style.Background(p.paper), style.Shrink(1), style.MinWidth(0)).
				Tooltip(i18n.T("开发者网络", "Developer networks") + " / " + r.Text + " → " + to)
			chip.Children(func() {
				swatch(p.faint, 8).Style(style.NoShrink(true))
				ui.Text(to).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
			return
		}
		id, rule, set, _, sure := routes.ExplainConn(conn, routes.Active(all, s.Rules), all, u.matchRuleSet())
		if !sure {
			switch u.snap.Get().Mode {
			case "direct":
				quiet(i18n.T("直接连接", "Direct"), i18n.T("直连模式", "Direct mode"), p.ink2)
				return
			case "global":
				v := u.route(routes.Default)
				quiet(u.exitWord(v), i18n.T("全局模式", "Global mode")+" · "+v.Name, p.ink2)
				return
			}
		}
		seen := false
		if !sure && host != "" {
			conns := u.act.conns.Get()
			for i := len(conns) - 1; i >= 0; i-- {
				if cn := conns[i]; (cn.Host == host || cn.IP == host) && cn.Route != "" {
					id, rule, seen = cn.Route, actRule(cn), true
					break
				}
			}
		}
		if id == "" {
			v := u.route(routes.Default)
			to := v.Name
			if v.Direct {
				to = noNodeWord(v)
			}
			if im := u.snap.Get().Below; im != nil {
				quiet(fmt.Sprintf(i18n.T("按「%s」的规则", "By the rules of %s"), im.Name), i18n.T("你的规则没有命中它。实际命中了哪条规则，可以在「活动」里看。", "None of your rules takes it. Activity shows which rule a connection matched."), p.ink2)
				return
			}
			word := fmt.Sprintf(i18n.T("兜底：%s", "Fallback: %s"), to)
			tip := fmt.Sprintf(i18n.T("连接时若仍未命中其他规则，将走「%s」。当前出口：%s", "If no other rule matches at connection time, traffic uses %s. Current exit: %s"), v.Name, u.exitWord(v))
			quiet(word, tip, p.ink2)
			return
		}
		v := u.route(id)
		if !sure && !seen {
			tip := fmt.Sprintf(i18n.T("前面有规则会先解析这个域名，按解析到的 IP 匹配。没被它们接走时走「%s」", "A rule before it looks the name up and matches the IP it gets. If that rule doesn't take it, traffic uses %s"), v.Name)
			quiet(i18n.T("取决于解析结果", "Depends on DNS result"), tip, p.ink2)
			return
		}
		var sv routes.Service
		found := false
		if !seen {
			if set != "" {
				sv, found = routes.FindMatched(all, "RuleSet", routes.RuleSetProvider(set))
			} else {
				sv, found = routes.FindRule(all, rule)
			}
		}
		tip := v.Name
		if found {
			tip += " / " + routes.ServiceTitle(sv)
		}
		tip += " / " + rule
		svc := ""
		if found {
			svc = sv.ID
		}
		node := u.exitWord(v)
		ui.ButtonBase().Key("see").Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Padding(3, 8), style.Radius(p.r(radiusInner)), style.Background(p.paper), style.Shrink(1), style.MinWidth(0)).
			Label(fmt.Sprintf(i18n.T("查看 %s：%s", "View %s: %s"), v.Name, node)).Tooltip(tip).
			OnClick(func() { u.openRoutes(id, svc) }).Children(func() {
			swatch(p.routeColor(id), 8).Style(style.NoShrink(true))
			ui.Text(node).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Icon(nextIcon).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(p.faint))
		})
	})
}

// hasMine tells whether r's 我添加的 has rules.
func hasMine(r routes.Route) bool {
	for _, s := range r.Services {
		if s.Mine && len(s.Rules) > 0 {
			return true
		}
	}
	return false
}

// groupName is a route group's name as a title, which can be edited in
// place where the group can be renamed: in 路由组 and in the home page's
// detail of the group. It follows a rename made elsewhere.
func (u *UI) groupName(p *pal, all []routes.Route, r routes.Route, size float32) ui.Element {
	st := &u.routes
	rid := r.ID
	if routes.Fixed(rid) {
		return ui.Text(routes.Title(r)).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
	}
	title := func() string {
		if g, ok := groupOf(u.built(), rid); ok {
			return routes.Title(g)
		}
		return ""
	}
	ui.Watch(title, func(t, _ string) {
		if st.nameOf.Peek() != rid || st.nameErr.Peek() == "" {
			st.name.Set(t)
			st.nameOf.Set(rid)
			st.nameErr.Set("")
		}
	})
	refused := func() bool { return st.nameErr.Get() != "" && st.nameOf.Get() == rid }
	in := ui.TextInput(st.name).Key("name").Ref(&st.nameEl).Label(i18n.T("路由组名字", "Route group name")).
		Style(style.FontSize(size), style.FontWeight(600), style.TextColor(p.ink), style.Padding(0, 4), style.Margin(0, 0, 0, -4), style.Radius(p.r(radiusInner)),
			// Reads as the title until it's being edited.
			style.BorderWidth(1), style.BorderColor(style.Transparent), style.Background(style.Transparent),
			style.Focused(style.BorderColor(p.hair)), style.When(refused, style.BorderColor(p.signal)))
	if st.focusName {
		st.focusName = false
		in.AutoFocus()
	}
	return in.OnChange(func() {
		name := st.name.Peek()
		st.nameOf.Set(rid)
		st.nameErr.Set(routes.GroupNameError(u.builtNow(), rid, name))
		if st.nameErr.Peek() == "" {
			u.changeRouting(func(s *settings.Settings) { s.Routing.RenameGroup(rid, name) }, nil)
		}
	})
}

// groupServices is a route group's services and their rules, to open, edit
// and add to: 路由组's, and the 策略明细 of the home page's detail. r is
// the group, by its id: the services listed follow the settings. mineUp
// puts 我添加的 first.
func (u *UI) groupServices(p *pal, all []routes.Route, r routes.Route, mineUp bool) {
	st := &u.routes
	rid := r.ID
	if im := u.snap.Peek().Below; im != nil && routes.Pointless(rid) {
		detailNote(p, fmt.Sprintf(i18n.T("上面的规则都没命中时，按「%s」自带的 %d 条规则分流 · 只读，在配置文件里修改。", "What no rule above matched goes by the %[2]d rules %[1]s comes with · read-only, changed in the config."), im.Name, im.Rules)).Style(style.Margin(0, 0, 10, 0))
	} else if routes.Pointless(rid) {
		ui.Text(pointlessNote()).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Padding(9, 12), style.Radius(p.r(radiusBox)), style.Background(p.hair2), style.Margin(0, 0, 10, 0))
	}
	u.packGroupHead(p, rid)
	u.servicesHead(p, r)
	ui.Show(st.rs.open, func() { u.ruleSetImport(p, all, r) })
	mineAt := func(s routes.Service) int {
		switch {
		case s.Source != "": // up here, so that one just imported is in view
			return 1
		case !s.Mine:
			return 2
		case mineUp:
			return 0
		}
		return 3
	}
	listed := func() []routes.Service {
		g, _ := groupOf(u.built(), rid)
		list := slices.DeleteFunc(slices.Clone(g.Services), func(sv routes.Service) bool {
			return sv.Mine && routes.Pointless(rid) && len(sv.Rules) == 0 // nothing can be added there
		})
		slices.SortStableFunc(list, func(a, b routes.Service) int { return mineAt(a) - mineAt(b) })
		return remoteSorted(u, "sets:"+rid, list, func(sv routes.Service) string { return sv.ID })
	}
	ui.Column().Children(func() {
		ui.For(listed, func(sv routes.Service) string { return sv.ID }, func(sv routes.Service) { u.serviceRow(p, rid, sv) })
	})
}

func (u *UI) servicesHead(p *pal, r routes.Route) {
	if ui.Untrack(onPhone) { // a finger's buttons, and the menu in a sheet
		u.servicesHeadPhone(p, r.ID)
		return
	}
	rid := r.ID
	head := hangs(ui.Row(), p, false, true).Style(style.Gap(8), style.Align(style.Center), style.Padding(4, 0, 8, 0))
	head.Children(func() {
		count := func() string {
			g, _ := groupOf(u.built(), rid)
			return fmt.Sprintf(i18n.T("服务 · %d", "Services · %d"), servicesListed(g))
		}
		ui.Text(count).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
		if routes.Pointless(rid) { // nothing put here would change anything
			return
		}
		ui.Spacer() // what can be added is at the end, under 更多
		// Short, so it is read whole in the detail's narrow column; the
		// select's label says it in full. It gives way where the detail is
		// narrow, so the buttons stay in view. The prompt shows on the
		// button, not as a choice in the menu, which lists the services of
		// the other groups as it opens.
		sel := selectBtn(p, i18n.T("移入服务…", "Move here…"), ctlM, false).Key("move-in")
		sel.Label(i18n.T("移入已有服务…", "Move a service here…")).Style(style.Shrink(1), style.MinWidth(96), style.MaxWidth(200))
		sel.Menu(func(m *ui.Menu) {
			for _, g := range u.builtNow() {
				if g.ID == rid {
					continue
				}
				for _, s := range g.Services {
					if !s.Mine {
						m.Item(routes.Title(g) + " / " + routes.ServiceTitle(s)).OnClick(func() { u.pullService(rid, s.ID) })
					}
				}
			}
		})
		// As tall as the menu beside them: one row of controls.
		button(p, i18n.T("＋ 导入规则集", "＋ Import rule set"), ctlPlain, ctlM).Key("import-set").OnClick(u.openRuleSetImport)
		button(p, i18n.T("＋ 导入服务包", "＋ Import service pack"), ctlPlain, ctlM).Key("import-pack").OnClick(func() { u.openPackImport(rid) })
		button(p, i18n.T("＋ 新建服务", "＋ New service"), ctlPlain, ctlM).Key("new-service").OnClick(func() { u.newService(rid) })
	})
}

// servicesListed is the count over a group's services: those it has, and
// 我添加的 once it holds rules, which is then a row like them. Empty, that
// row is only where a rule is added, and is not counted.
func servicesListed(r routes.Route) int {
	n := 0
	for _, s := range r.Services {
		if !s.Mine || len(s.Rules) > 0 {
			n++
		}
	}
	return n
}

// ruleNames is how the first rules of a service read in its row. Two that
// read alike, as GeoSite's private and GeoIP's, or cn and CN, say their
// kind.
func ruleNames(live []routes.Rule) []string {
	shown := make([]string, 0, len(live))
	for _, l := range live {
		shown = append(shown, l.Shown())
	}
	for i, l := range live {
		for j, o := range live {
			if j != i && o.Kind != l.Kind && strings.EqualFold(o.Shown(), l.Shown()) {
				shown[i] = fmt.Sprintf(i18n.T("%s（%s）", "%s (%s)"), l.Shown(), routes.KindName(l.Kind))
				break
			}
		}
	}
	return shown
}

// serviceRow is service s of group rid in 分组规则's list, made anew as s
// changes.
func (u *UI) serviceRow(p *pal, rid string, s routes.Service) {
	st := &u.routes
	sub := func() (string, bool) {
		live := s.Live()
		switch {
		case s.Source != "":
			return u.ruleSetRowWord(s)
		case s.Pack != "":
			return u.packRowWord(s)
		case s.Off:
			return i18n.T("已停用，这些流量回到「其他流量」", "Off: its traffic goes back to Other"), false
		case s.Aside && len(live) == 0:
			return asideWord(), false
		case len(live) > 0:
			shown := ruleNames(live[:min(2, len(live))])
			w := fmt.Sprintf(i18n.T("%d 条规则 · %s", "%d rules · %s"), len(live), strings.Join(shown, i18n.T("、", ", ")))
			if len(live) > 2 {
				w += i18n.T(" 等", " and more")
			}
			return w, false
		}
		return i18n.T("还没有规则", "No rules yet"), false
	}
	// Edge to edge: out through the list's padding, its line and its
	// hover the detail's width, its words where the padding had them.
	row := ui.Column().Key(s.ID).Style(style.Margin(0, -paneX), style.BorderColor(p.hair2), ruleB(p))
	u.revealOn(row, s.ID)
	row.Children(func() {
		if !tvNative() || s.Source == "" {
			b := u.serviceHead(p, s, sub)
			if s.Source != "" {
				u.remoteMoves(b, "sets:"+rid, s.ID, routes.ServiceTitle(s), func() []string {
					g, _ := groupOf(u.built(), rid)
					var sets []string
					for _, o := range g.Services {
						if o.Source != "" {
							sets = append(sets, o.ID)
						}
					}
					return sets
				}, func(to string) {
					u.changeRouting(func(st *settings.Settings) { st.Routing.MoveRuleSet(s.ID, to) }, nil)
				})
			}
			return
		}
		// On a TV, whose remote cannot drag a rule set, ↑ and ↓ beside it
		// (tvMoves), among the group's rule sets as dragging moves it.
		ui.Row().Key("tv").Style(style.Gap(4), style.Padding(0, paneX, 0, 0), style.Align(style.Center)).Children(func() {
			u.serviceHead(p, s, sub).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
			sets := func() []string {
				g, _ := groupOf(u.built(), rid)
				var sets []string
				for _, o := range g.Services {
					if o.Source != "" {
						sets = append(sets, o.ID)
					}
				}
				return sets
			}
			ui.DynamicOn(func() string { return strings.Join(sets(), "\x00") }, func(string) {
				sets := ui.Untrack(sets)
				at := slices.Index(sets, s.ID)
				move := func(to string) func() {
					return func() {
						u.changeRouting(func(st *settings.Settings) { st.Routing.MoveRuleSet(s.ID, to) }, nil)
					}
				}
				var up, down func()
				if at > 0 {
					up = move(sets[at-1])
				}
				if at >= 0 && at < len(sets)-1 {
					down = move(sets[at+1])
				}
				u.tvMoves(p, "set:"+s.ID, routes.ServiceTitle(s), up, down)
			})
		})
	})
	_ = st
}

// revealOn brings e, service id's, into view once reveal names it: as
// little as shows it, gliding.
func (u *UI) revealOn(e ui.Element, id string) {
	st := &u.routes
	c := ui.Current()
	ui.Watch(func() bool { return st.reveal.Get() == id }, func(on, _ bool) {
		if !on {
			return
		}
		st.reveal.Set("")
		c.Post(func() { e.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &ui.Smooth}) })
	})
}

// serviceHead is serviceRow's own: the service's row, which opens it; a
// rule set's is dragged to reorder. sub is what goes under its name, and
// whether that is bad news.
func (u *UI) serviceHead(p *pal, s routes.Service, sub func() (string, bool)) ui.Element {
	b := ui.ButtonBase().Key("head").Style(style.Direction(style.Horizontal), style.Gap(10), style.Padding(9, paneX), style.Align(style.Center), style.Hover(style.Background(p.hover)))
	if s.Source != "" { // rule sets apply in the order they are listed in
		over := ui.NewSignal(false)
		b.Drag(setDrag(s.ID))
		b.OnDrop(func(id setDrag, _ ui.Point) {
			over.Set(false)
			if string(id) != s.ID {
				u.changeRouting(func(st *settings.Settings) { st.Routing.MoveRuleSet(string(id), s.ID) }, nil)
			}
		})
		b.OnDragOver(func(id setDrag, in bool) { over.Set(in && string(id) != s.ID) })
		// It would take this one's place.
		b.Style(style.When(over, style.Background(p.hair), style.Hover(style.Background(p.hair))))
	}
	if s.Off || s.Aside && len(s.Live()) == 0 {
		b.Style(style.Opacity(.5))
	}
	// A press goes on to the service's own page (servicePage), with a
	// way back to this list.
	b.Label(routes.ServiceTitle(s)).OnClick(func() { u.pushService(s.ID) }).Children(func() {
		// Where its rules come from leads it, as a rule's kind does.
		sourceMark(p.mute, s, 16)
		ui.Column().Style(style.Gap(2), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.Text(routes.ServiceTitle(s)).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true))
			ui.Text(func() string { w, _ := sub(); return w }).Style(style.FontSize(textMeta), style.SingleLine(true), style.TextColor(func() style.Color {
				if _, bad := sub(); bad {
					return p.signal
				}
				return p.mute
			}))
		})
		pageChevron(p.mute, false)
	})
	return b
}

// serviceEditor is service sid's page's body: its name, then adding a rule
// over its rules, or a rule set's source and what it holds. s is the
// service as the page was made; what it holds follows the settings.
func (u *UI) serviceEditor(p *pal, s routes.Service) {
	sid := s.ID
	ed := ui.Column().Key("editor").Style(style.Gap(8), style.Padding(2, 0, 12, 0))
	ed.Children(func() {
		if !s.Builtin && !s.Mine && s.Pack == "" {
			u.serviceName(p, s)
		}
		if s.Source != "" {
			u.ruleSetBody(p, s)
			return
		}
		if s.Pack != "" { // where it comes from, over its rules, which can't be added to
			u.packBody(p, s)
		}
		// Adding comes first, over the rules it adds to.
		if !routes.Pointless(s.Group) && s.Pack == "" {
			u.ruleInput(p, s)
		}
		if s.Mine {
			ui.Text(i18n.T("在「活动」里点「让它走…」加的规则放在这里。", "Rules made with Send via… in Activity land here.")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		}
		now := func() routes.Service {
			sv, _ := serviceOf(u.built(), sid)
			return sv
		}
		ui.Show(func() bool { return len(now().Rules) == 0 }, func() {
			ui.Text(i18n.T("还没有规则，在上面加一条。", "No rules yet. Add one above.")).Style(style.FontSize(textMeta), style.TextColor(p.faint), style.Padding(6, 0))
		})
		ui.Column().Children(func() {
			ui.For(func() []ruleItem {
				sv := now()
				head := sv
				head.Rules = nil
				out := make([]ruleItem, len(sv.Rules))
				for i, l := range sv.Rules {
					out[i] = ruleItem{head, l}
				}
				return out
			}, func(it ruleItem) string { return it.l.Text }, func(it ruleItem) { u.ruleLine(p, it.s, it.l) })
		})
		exceptNote(p, s)
		// Moving it, its own group, 停用 and deleting it are in the group's
		// title (serviceToggle, groupMore).
	})
}

// ruleItem is a rule of a service's list, with the service it is in, its
// rules left out: a row is made anew as either changes.
type ruleItem struct {
	s routes.Service
	l routes.Rule
}

func (u *UI) serviceName(p *pal, s routes.Service) {
	st := &u.routes
	sid := s.ID
	ui.Watch(func() string {
		sv, _ := serviceOf(u.built(), sid)
		return sv.Name
	}, func(name, _ string) {
		if st.snameOf.Peek() != sid || st.snameErr.Peek() == "" {
			st.sname.Set(name)
			st.snameOf.Set(sid)
			st.snameErr.Set("")
		}
	})
	refused := func() string {
		if st.snameOf.Get() != sid {
			return ""
		}
		return st.snameErr.Get()
	}
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(i18n.T("名字", "Name")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
			in := ctlField(ui.TextInput(st.sname).Key("sname").Label(i18n.T("服务名字", "Service name")), p, ctlS).
				Style(style.Width(220), style.When(func() bool { return refused() != "" }, style.BorderColor(p.signal)))
			in.OnChange(func() {
				name := st.sname.Peek()
				st.snameOf.Set(sid)
				st.snameErr.Set(routes.ServiceNameError(u.builtNow(), sid, name))
				if st.snameErr.Peek() == "" {
					u.changeRouting(func(st *settings.Settings) { st.Routing.RenameService(sid, name) }, nil)
				}
			})
		})
		ui.Show(func() bool { return refused() != "" }, func() {
			ui.Text(refused).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.Margin(0, 0, 0, 36))
		})
	})
}

// ruleLine is rule l of service s in its list: its row, or, while it is
// being edited, the row editing it.
func (u *UI) ruleLine(p *pal, s routes.Service, l routes.Rule) {
	st := &u.routes
	edited := func() bool { return !l.Builtin && st.editing.Get() == l.Text }
	ui.Show(edited, func() { u.ruleEdit(p, s, l) }, func() {
		// Edge to edge, as 分组规则's rows: out through the page's
		// padding.
		ui.Column().Key(l.Text).Style(style.Margin(0, -ruleEdge), style.Padding(0, ruleEdge), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Padding(5, 0), style.Align(style.Center)).Children(func() { u.ruleRow(p, s, l) })
			u.ruleOrderNote(p, s, l)
		})
	})
}

// ruleEdge is how far a service page's rows reach out past its editor's
// content to the page's edges: the page's padding.
const ruleEdge = paneX

// ruleRow is a rule's line: what it matches, and what can be done to it. A
// rule that never matches, a group above taking it all, reads as off.
func (u *UI) ruleRow(p *pal, s routes.Service, l routes.Rule) {
	st := &u.routes
	off := func() bool {
		if l.Off || s.Off || s.Aside && l.Builtin {
			return true
		}
		_, hid := u.routes.order.Get().shadows[routes.ShadowKey(s.ID, l.Text)]
		return hid
	}
	col := func() style.Color {
		if off() {
			return p.faint
		}
		return p.ink
	}
	// Its kind leads it as a mark, so a long list reads at a glance; the
	// kind in words is the mark's tooltip.
	kindMark(func() style.Color {
		if off() {
			return p.faint
		}
		return p.mute
	}, l.Kind)
	// A long rule wraps rather than ends in "…": all of it is what it matches.
	// Its actions come right after it, not at the far end of the row, and
	// quiet: framed, one after each rule, they outshone the rules.
	ui.Text(l.Shown()).Style(style.Font(actMono), style.FontSize(textBody), style.TextColor(col), style.Shrink(1), style.MinWidth(0))
	if !l.Builtin && l.User(s).Unlisted() {
		ui.Text(unlistedWord()).Style(style.FontSize(textLabel), style.TextColor(p.signal), style.NoWrap(true), style.NoShrink(true))
	}
	// Its app was put on the list of apps that skip Bowel after it (vpn_rules.go).
	if !l.Builtin {
		ui.Show(func() bool { return appSkipsBowel(l.User(s), excludedApps(u.shownSettings())) }, func() {
			ui.Text(skipsBowelWord()).Style(style.FontSize(textLabel), style.TextColor(p.signal), style.NoShrink(true))
		})
	}
	if routes.Resolvable(l.Kind) {
		on := ui.NewSignal(l.Resolve)
		ui.Checkbox(on, resolveWord()).Key("r").Style(style.FontSize(textLabel), style.NoShrink(true)).OnChange(func() { u.setResolve(s, l, on.Peek()) })
	}
	if l.Builtin {
		label := i18n.T("停用", "Turn off")
		if l.Off {
			label = i18n.T("启用", "Turn on")
		}
		quietBtn(p, label).Key("toggle").OnClick(func() {
			u.changeRouting(func(st *settings.Settings) { st.Routing.ToggleRule(s.ID, l.Text) }, nil)
		})
		return
	}
	if slices.Contains(routeKinds()[1:], l.Kind) {
		quietBtn(p, i18n.T("编辑", "Edit")).Key("edit").OnClick(func() {
			st.editVal.Set(l.Value)
			st.editKind.Set(l.Kind)
			st.editRoute.Set(s.Group)
			st.editErr.Set("")
			st.editing.Set(l.Text)
		})
	}
	quietBtn(p, i18n.T("删除", "Delete")).Key("delete").OnClick(func() {
		u.askDelete(itemDel{rule: l.User(s), text: l.Shown(), in: routes.ServiceTitle(s)})
	})
}

// setResolve says whether rule l of service s, one of addresses, looks
// names up to match (UserRule.Resolve).
func (u *UI) setResolve(s routes.Service, l routes.Rule, on bool) {
	if l.Builtin {
		u.changeRouting(func(st *settings.Settings) { st.Routing.SetResolve(s.ID, l.Text, on) }, nil)
		return
	}
	old := l.User(s)
	next := old
	next.Resolve = on
	u.changeRouting(func(st *settings.Settings) { st.Rules = routes.Edit(st.Rules, old, next) }, func() { u.app.reroute(next, next.Route) })
}

// resolveWord names UserRule.Resolve, beside a rule of addresses.
func resolveWord() string { return i18n.T("匹配时解析域名", "Resolve to match") }

// resolveNote says what UserRule.Resolve does and costs.
func resolveNote() string {
	return i18n.T("连接只带域名、没有 IP 时（TUN 的 fake-ip、代理端口），先查 DNS 拿到 IP 再匹配；不勾选时这样的连接直接交给下一条规则。勾选后，前面规则没认出的每个域名都要多查一次 DNS。",
		"When a connection comes with a domain and no IP (TUN's fake-ip, the proxy ports), look the domain up and match its IP; unticked, such a connection goes on to the next rule. Ticked, every domain the rules before this one miss costs a DNS lookup.")
}

// ruleEdit is the row of a rule of the user's being edited: what it
// matches, how, and the route group it goes by. Saving it refuses a rule
// another service has; Escape leaves the rule as it was.
func (u *UI) ruleEdit(p *pal, s routes.Service, l routes.Rule) {
	st := &u.routes
	old := l.User(s)
	typed := func() bool { return strings.TrimSpace(st.editVal.Get()) != "" }
	parsed := func() (routes.UserRule, error) {
		next, err := routes.ParseRule(st.editKind.Get(), st.editVal.Get(), st.editRoute.Get())
		next.Resolve = next.Resolve || old.Resolve && routes.Resolvable(next.Kind)
		return next, err
	}
	ready := func() bool { _, err := parsed(); return typed() && err == nil }
	stop := func() {
		st.editing.Set("")
		st.editErr.Set("")
	}
	save := func() {
		if !ui.Untrack(ready) {
			return
		}
		next := ui.Untrack(func() routes.UserRule { r, _ := parsed(); return r })
		st.editErr.Set("")
		if appSkipsBowel(next, excludedApps(u.settingsNow())) {
			st.editErr.Set(skipsBowelErr(next.Value).Error())
			return
		}
		if next.Mihomo() != old.Mihomo() {
			if from, ok := routes.FindRule(u.builtNow(), next.Mihomo()); ok {
				if from.ID == s.ID && next.Route == s.Group {
					st.editErr.Set(i18n.T("这条规则已经在这个服务里了", "That rule is already in this service"))
				} else {
					path := u.routeNow(from.Group).Name + " / " + routes.ServiceTitle(from)
					st.editErr.Set(fmt.Sprintf(i18n.T("%s 已经在 %s 里，一条规则只能属于一个服务。", "%s is already in %s; a rule belongs to one service."), next.Describe(), path))
				}
				return
			}
		}
		st.editing.Set("")
		u.changeRouting(func(set *settings.Settings) { set.Rules = routes.Edit(set.Rules, old, next) }, func() {
			u.app.reroute(old, "")
			u.app.reroute(next, next.Route)
		})
	}
	escAway(stop)
	ui.Column().Key(l.Text).Style(style.Gap(4), style.Padding(6, 0), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			bad := func() bool {
				_, err := parsed()
				return st.editErr.Get() != "" || typed() && err != nil
			}
			in := ui.TextInput(st.editVal).OnSubmit(save)
			ctlField(in.Key("edit").Label(i18n.T("编辑规则", "Edit rule")).AutoFocus(), p, ctlM).
				Style(style.Font(actMono), style.Grow(1), style.Basis(0), style.MinWidth(0), style.When(bad, style.BorderColor(p.signal))).
				OnChange(func() { st.editErr.Set("") })
			kindSelect(p, st.editKind, func() { st.editErr.Set("") })
			ui.Text(i18n.T("走", "via")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
			// In the sidebar's order; 其他流量 only for a rule already there.
			chosen := func() string {
				gl, gids := groupChoices(u.built(), old.Route)
				return gl[max(0, slices.Index(gids, st.editRoute.Get()))]
			}
			sel := selectBtn(p, chosen, ctlM, false).Key("route")
			sel.Label(i18n.T("路由组", "Route group")).Style(style.Width(130))
			sel.Menu(func(m *ui.Menu) {
				gl, gids := groupChoices(u.builtNow(), old.Route)
				for i, id := range gids {
					m.Item(gl[i]).Radio(id == st.editRoute.Peek()).OnClick(func() {
						st.editRoute.Set(id)
						st.editErr.Set("")
					})
				}
			})
			b := btn(p, i18n.T("保存", "Save")).Key("save")
			b.Style(ui.LiveOpacity(func() float32 {
				if ready() {
					return 1
				}
				return .45
			})).OnClick(save)
			btn(p, i18n.T("取消", "Cancel")).Key("cancel").OnClick(stop)
		})
		note := func() (string, bool) {
			next, err := parsed()
			switch {
			case st.editErr.Get() != "":
				return st.editErr.Get(), true
			case !typed():
				return "", false
			case err != nil:
				return err.Error(), true
			}
			return fmt.Sprintf(i18n.T("保存后：%s · %s", "Will save: %s · %s"), next.Value, routes.KindName(next.Kind)), false
		}
		ui.Show(func() bool { w, _ := note(); return w != "" }, func() {
			ui.Text(func() string { w, _ := note(); return w }).Style(style.FontSize(textMeta), style.TextColor(func() style.Color {
				if _, bad := note(); bad {
					return p.signal
				}
				return p.ink2
			}))
		})
	})
}

// ruleInput is where a rule is added to service s: its kind and what it
// matches, or for 应用 the apps; what it would add, or why it can't.
func (u *UI) ruleInput(p *pal, s routes.Service) {
	st := &u.routes
	typed := func() bool { return strings.TrimSpace(st.rule.Get()) != "" }
	parsed := func() (routes.UserRule, error) {
		r, err := routes.ParseRule(st.kind.Get(), st.rule.Get(), s.Group)
		if !s.Mine {
			r.Service = s.ID
		}
		r.Resolve = r.Resolve || st.resolve.Get() && routes.Resolvable(r.Kind)
		return r, err
	}
	apps := func() bool { return st.kind.Get() == routes.KindApp }
	ready := func() bool {
		if apps() {
			return len(st.apps.Get()) > 0
		}
		_, err := parsed()
		return typed() && err == nil
	}
	clear := func() {
		st.ruleErr.Set("")
		st.conflict.Set(nil)
		st.added.Set("")
	}
	add := func() {
		if !ui.Untrack(ready) {
			return
		}
		if ui.Untrack(apps) {
			u.addApps(s)
			return
		}
		r := ui.Untrack(func() routes.UserRule { r, _ := parsed(); return r })
		st.ruleErr.Set("")
		st.conflict.Set(nil)
		if from, ok := routes.FindRule(u.builtNow(), r.Mihomo()); ok {
			if from.ID == s.ID {
				st.ruleErr.Set(i18n.T("这条规则已经在这个服务里了", "That rule is already in this service"))
			} else {
				st.conflict.Set(&ruleConflict{r, from})
			}
			return
		}
		u.setRule(r, false)
		st.rule.Set("")
		st.added.Set(routes.ShadowKey(s.ID, r.Mihomo()))
		u.focusRuleField()
	}
	// [kind | what] [添加]: the kind a label in the field, chosen there; for
	// 应用 the field is a dropdown of the apps, several at once.
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(4, 0, 0, 0)).Children(func() {
		box := ui.Row().Key("rule-box").Style(style.Align(style.Stretch), style.Height(ctlH(controlH)), style.Grow(1), style.Basis(0), style.MinWidth(0), style.Radius(p.r(ctlR)), controlEdge(p), style.Overflow(style.Clip))
		fieldState(box, p)
		box.Children(func() {
			kindLabel(p, st.kind, clear)
			ui.Show(apps, func() { u.appsField(p, box) }, func() {
				hint := func() string {
					switch st.kind.Get() {
					case routes.KindGeo:
						return i18n.T("youtube、netflix 或 google@cn", "youtube, netflix or google@cn")
					case routes.KindGeoIP:
						return i18n.T("CN、private 或 telegram", "CN, private or telegram")
					case routes.KindPort:
						return i18n.T("22、6881-6889 或 udp 3478-3481", "22, 6881-6889 or udp 3478-3481")
					}
					return i18n.T("*.netflix.com、openai.com 或 10.0.0.0/8", "*.netflix.com, openai.com or 10.0.0.0/8")
				}
				ui.TextInput(st.rule).Placeholder(hint).OnSubmit(add).
					Key("rule").Ref(&st.ruleEl).Label(i18n.T("新规则", "New rule")).
					Style(style.Padding(0, 9), style.Background(p.card), style.FontSize(ctlFont), style.Font(actMono), style.Grow(1), style.Basis(0), style.MinWidth(0), style.BorderWidth(0)).FocusRing(false).
					OnChange(clear)
			})
		})
		b := button(p, i18n.T("添加", "Add"), ctlPlain, ctlM).Key("add")
		b.Style(ui.LiveOpacity(func() float32 {
			if ready() {
				return 1
			}
			return .45
		})).OnClick(add)
	})
	ui.Show(func() bool {
		if routes.Resolvable(st.kind.Get()) {
			return true
		}
		r, err := parsed()
		return typed() && err == nil && routes.Resolvable(r.Kind)
	}, func() {
		ui.Column().Key("resolve").Style(style.Gap(2)).Children(func() {
			ui.Checkbox(st.resolve, resolveWord()).Key("resolve-box").Style(style.FontSize(textMeta))
			ui.Show(func() bool { r, _ := parsed(); return r.Resolve }, func() {
				ui.Text(resolveNote()).Style(style.FontSize(textMeta), style.TextColor(p.faint))
			})
		})
	})
	// What it would add, or why not: one line, in the signal color for bad
	// news.
	note := func() (string, bool) {
		r, err := parsed()
		kind := st.kind.Get()
		picked := st.apps.Get()
		switch {
		case st.ruleErr.Get() != "":
			return st.ruleErr.Get(), true
		case u.addedWord() != "" && !typed():
			return u.addedWord(), true
		case kind == routes.KindApp && u.shownSettings().FindProcess == "off":
			return i18n.T("「进程匹配」已在设置里关闭，按应用的规则不会生效。", "Process matching is off in Settings, so a rule for an app won't match."), true
		case kind == routes.KindApp && u.tick.Get().AppsUnknown:
			return appsUnknownNote(), true
		case apps() && len(picked) > 0:
			return fmt.Sprintf(i18n.T("添加后：%s · 应用", "Will add: %s · App"), strings.Join(picked, i18n.T("、", ", "))), false
		case apps() && st.picker.none():
			return i18n.T("在下拉的搜索框里写应用或进程的名字，或粘贴活动里「进程」一栏的路径。它的连接走这个路由组，上面路由组认得的网站除外：要它的全部连接都走这里，把这个路由组拖到最上面。只管这台电脑上的应用。", "In the dropdown's search box, type the app's or the program's name, or paste the path from Activity's Process row. Its connections go by this group, but for the sites a group above knows: for all of them to, drag this group to the top. Only apps on this computer."), false
		case apps():
			return i18n.T("在下拉里选一个或几个正在运行的应用，或在它的搜索框里写应用、进程的名字，也可以粘贴活动里「进程」一栏的路径。它的连接走这个路由组，上面路由组认得的网站除外：要它的全部连接都走这里，把这个路由组拖到最上面。只管这台电脑上的应用。", "Pick one or more running apps in the dropdown, or type the app's or the program's name in its search box, or paste the path from Activity's Process row. Its connections go by this group, but for the sites a group above knows: for all of them to, drag this group to the top. Only apps on this computer."), false
		case !typed() && (kind == routes.KindGeo || kind == routes.KindGeoIP):
			return geoKindNote(kind), false
		case !typed() && kind == routes.KindPort:
			return portKindNote(), false
		case !typed():
			return i18n.T("粘贴链接也可以，会自动提取域名；mihomo 的规则写法也认，如 GEOSITE,youtube。", "A pasted link works too: the domain is taken from it. So does a rule as mihomo writes it, as GEOSITE,youtube."), false
		case err != nil:
			return err.Error(), true
		}
		added := fmt.Sprintf(i18n.T("添加后：%s · %s", "Will add: %s · %s"), routes.Rule{Kind: r.Kind, Value: r.Value}.Shown(), routes.KindName(r.Kind))
		if r.Resolve {
			added += " · " + resolveWord()
		}
		return added, false
	}
	ui.Text(func() string { w, _ := note(); return w }).Style(style.FontSize(textMeta), style.TextColor(func() style.Color {
		w, bad := note()
		switch {
		case bad:
			return p.signal
		case strings.HasPrefix(w, i18n.T("添加后", "Will add")):
			return p.ink2
		}
		return p.faint
	}))
	// What a rule for the first app with a note leaves out, or takes in.
	ui.DynamicOn(func() string {
		if !apps() {
			return ""
		}
		for _, a := range st.apps.Get() {
			if routes.AppNote(a) != "" {
				return a
			}
		}
		return ""
	}, func(a string) {
		if a != "" {
			u.appNoteView(p, a)
		}
	})
	ui.DynamicOn(st.conflict.Get, func(cf *ruleConflict) {
		if cf == nil {
			return
		}
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(7, 10), style.Radius(p.r(radiusBox)), style.Background(p.hair2)).Children(func() {
			path := u.routeNow(cf.from.Group).Name + " / " + routes.ServiceTitle(cf.from)
			ui.Textf(i18n.T("%s 已经在 %s 里，一条规则只能属于一个服务。", "%s is already in %s; a rule belongs to one service."), cf.rule.Describe(), path).
				Style(style.FontSize(textMeta), style.TextColor(p.ink), style.Grow(1), style.Basis(0), style.MinWidth(0))
			btn(p, i18n.T("移过来", "Move it here")).Key("move-here").OnClick(func() {
				u.setRule(cf.rule, false)
				st.rule.Set("")
				st.conflict.Set(nil)
				st.added.Set(routes.ShadowKey(s.ID, cf.rule.Mihomo()))
				u.focusRuleField()
			})
			btn(p, i18n.T("取消", "Cancel")).Key("cancel-move").OnClick(func() { st.conflict.Set(nil) })
		})
	})
}

// focusRuleField gives the new rule's field the focus again, a rule just
// added, where a field may take the focus unasked.
func (u *UI) focusRuleField() {
	if el := u.routes.ruleEl; focusUnasked() && el != (ui.Element{}) {
		el.Focus()
	}
}

// unlistedWord says a rule's GeoSite or GeoIP list is not in the data now.
func unlistedWord() string {
	return i18n.T("数据里没有这个列表，未生效", "Not in the data: not in use")
}

// geoKindNote says what a rule of a GeoSite or GeoIP list is, before one
// is typed.
func geoKindNote(kind string) string {
	if kind == routes.KindGeoIP {
		return i18n.T("写 GeoIP 列表的名字，列表里的地址都走这个路由组。列表来自「设置 › GeoData」。", "Type a GeoIP list's name: the addresses in it go by this group. The lists come from Settings › GeoData.")
	}
	return i18n.T("写 GeoSite 列表的名字，列表里的域名都走这个路由组。列表来自「设置 › GeoData」。", "Type a GeoSite list's name: the domains in it go by this group. The lists come from Settings › GeoData.")
}

// portKindNote says what a rule for ports is, before one is typed.
func portKindNote() string {
	return i18n.T("写端口、范围，或用逗号隔开的几个；前面加 tcp 或 udp 只管一种，不加两种都管。去这些端口的连接，不管连哪个网站，都走这个路由组（上面路由组认得的网站除外）。53、80、443 所有网站都用，不能写。", "Type a port, a range, or several split by commas; put tcp or udp before them for that one alone, or neither for both. Connections to these ports go by this group whatever site they're to (but for the sites a group above knows). 53, 80 and 443 can't be used: every site uses them.")
}

// appExample is a program's name as this system writes one.
func appExample() string {
	switch runtime.GOOS {
	case "windows":
		return "Telegram.exe"
	case "darwin":
		return "Telegram.app"
	}
	return "telegram-desktop"
}

// groupDelete is 删除分组 at the end of the open group's title. It asks in
// a dialog (groupDeleteDialog) before anything goes.
func (u *UI) groupDelete(p *pal, all []routes.Route, r routes.Route) {
	dangerBtn(p, i18n.T("删除分组", "Delete group"), false).Key("delete-group").Style(style.NoShrink(true)).OnClick(func() { u.askDeleteGroup(r.ID) })
	u.groupDeleteDialog(p)
}

// askDeleteGroup opens 删除分组's dialog for group rid.
func (u *UI) askDeleteGroup(rid string) {
	st := &u.routes
	st.delOf.Set(rid)
	st.delDrop.Set(false)
	st.delPack.Set(true) // a group pack goes with its group unless the user says not
	st.delTo.Set(routes.Default)
	st.delOpen.Set(true)
}

// groupDeleteDialog is 删除分组's question: who gets the group's services,
// whether what the user made in it goes too, and the press that deletes.
// It is made as it opens, for the group delOf names then.
func (u *UI) groupDeleteDialog(p *pal) {
	st := &u.routes
	ui.Watch(st.delOpen.Get, func(open, _ bool) {
		if !open {
			st.delOf.Set("")
		}
	})
	ui.Dialog(st.delOpen, func(panel ui.Element) {
		panel.Key("del-dialog")
		all := u.builtNow()
		r, ok := groupOf(all, st.delOf.Peek())
		if !ok {
			return
		}
		var ids, names []string
		for _, g := range all {
			if g.ID != r.ID {
				ids, names = append(ids, g.ID), append(names, routes.Title(g))
			}
		}
		rules, services := routes.Own(r, u.settingsNow().Rules)
		// What is handed on: the group's services, less those that go with
		// the group pack and, with drop, those the user made.
		hands := func(drop, pack bool) bool {
			return slices.ContainsFunc(r.Services, func(s routes.Service) bool {
				switch pk, _, part := routes.PackPart(s.ID); {
				case part && pk == r.Pack:
					return !pack
				case s.Mine:
					return !drop && (r.Pack == "" || len(s.Rules) > 0)
				case part || s.Builtin:
					return true
				}
				return !drop
			})
		}
		drop := func() bool { return st.delDrop.Get() && rules+services > 0 }
		withPack := func() bool { return r.Pack != "" && st.delPack.Get() }
		dialogBox(panel, p, 400, func() {
			dialogTitle(p, fmt.Sprintf(i18n.T("删除「%s」？", "Delete “%s”?"), routes.Title(r)))
			text := i18n.T("分组的服务和规则会交给另一个分组，流量从那里出去。", "The group's services and rules go to another group, and their traffic leaves from there.")
			if len(r.Services) == 0 {
				text = i18n.T("这个分组里没有服务，删除不影响现在的流量。", "This group has no services; deleting it doesn't change current traffic.")
			}
			if r.Pack != "" {
				text = i18n.T("删除后 90 天内可以恢复，节点策略和设置一起回来。", "It can be restored for 90 days, with its node strategy and settings.")
			}
			dialogText(p, text)
			if all, away := u.settingsNow().Routing.PackParts(r.Pack, r.ID); r.Pack != "" {
				say := fmt.Sprintf(i18n.T("连同分组包一起删除（%d 个服务）", "Also delete the group pack (%d services)"), all)
				if away > 0 {
					say = fmt.Sprintf(i18n.T("连同分组包一起删除（%d 个服务，其中 %d 个在别的分组里）", "Also delete the group pack (%d services, %d of them in other groups)"), all, away)
				}
				ui.Checkbox(st.delPack, say).Key("del-pack")
				ui.Show(withPack, func() {
					packNote(p, i18n.T("导入时从其他服务拿来的规则还给它们。", "The rules it took from other services when imported go back to them."), false)
				}, func() {
					packNote(p, i18n.T("包里的服务留下，交给另一个分组，照旧更新。", "The pack's services stay, go to another group, and keep updating."), false)
				})
			}
			if len(r.Services) > 0 {
				ui.Show(func() bool { return hands(drop(), withPack()) }, func() {
					ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("服务交给", "Hand services to")).Style(style.FontSize(textBody), style.TextColor(p.mute), style.NoWrap(true))
						sel := selectBtn(p, func() string { return names[max(0, slices.Index(ids, st.delTo.Get()))] }, ctlM, false).Key("del-to")
						sel.Label(i18n.T("服务交给", "Hand services to")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
						sel.Menu(func(m *ui.Menu) {
							for i, id := range ids {
								m.Item(names[i]).Radio(id == st.delTo.Peek()).OnClick(func() { st.delTo.Set(id) })
							}
						})
					})
				})
			}
			if rules+services > 0 {
				ui.Checkbox(st.delDrop, routes.OwnLabel(rules, services)).Key("drop")
			}
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("del-cancel").OnClick(func() { st.delOpen.Set(false) })
				button(p, i18n.T("删除", "Delete"), ctlDangerArmed, ctlM).Key("del-yes").OnClick(func() {
					st.delOpen.Set(false)
					to, dropped, pack := st.delTo.Peek(), ui.Untrack(drop), ui.Untrack(withPack)
					var gone []string
					u.changeRouting(func(s *settings.Settings) {
						ok := false
						if pack {
							s.Rules, _ = s.Routing.RemovePackParts(s.Rules, r.Pack)
						}
						if dropped {
							s.Rules, gone, ok = s.Routing.DropGroup(s.Rules, r.ID, to)
						} else {
							ok = s.Routing.DeleteGroup(s.Rules, r.ID, to)
						}
						if ok {
							delete(s.RouteTargets, r.ID)
						}
					}, func() {
						u.app.dropGone(gone...) // once the core no longer reads them
					})
					u.selectGroup(to)
				})
			})
		})
	})
}

// itemDel is what itemDeleteDialog asks about: service svc, or, without
// one, rule (text as its row shows it) in the service called in.
type itemDel struct {
	svc      string
	rule     routes.UserRule
	text, in string
}

// askDelete opens itemDeleteDialog for d.
func (u *UI) askDelete(d itemDel) {
	u.routes.itemDel.Set(d)
	u.routes.itemOpen.Set(true)
}

// itemDeleteDialog asks before a service or a rule of the user's goes,
// naming it and what goes with it. It is made as it opens.
func (u *UI) itemDeleteDialog(p *pal) {
	st := &u.routes
	ui.Dialog(st.itemOpen, func(panel ui.Element) {
		panel.Key("item-del")
		d := st.itemDel.Peek()
		var title, body, yes string
		var del func()
		if d.svc != "" {
			s, ok := serviceOf(u.builtNow(), d.svc)
			if !ok {
				return
			}
			n := 0
			for _, r := range u.settingsNow().Rules {
				if r.Service == s.ID {
					n++
				}
			}
			if s.Source != "" {
				n = u.snapNow().RuleSets[s.ID].Count
			}
			title = fmt.Sprintf(i18n.T("删除服务「%s」？", "Delete service “%s”?"), routes.ServiceTitle(s))
			body = i18n.T("这个服务里没有规则，删除不影响现在的流量。", "This service has no rules; deleting it doesn't change current traffic.")
			if n > 0 {
				body = fmt.Sprintf(i18n.T("它的 %d 条规则会一起删除，匹配它们的连接改按其他规则走。", "Its %d rules go with it; what they matched follows the other rules."), n)
			}
			yes = i18n.T("删除服务", "Delete service")
			if s.Pack != "" {
				title = fmt.Sprintf(i18n.T("删除服务包「%s」？", "Delete service pack “%s”?"), routes.ServiceTitle(s))
				body = i18n.T("服务包的文件、规则和规则集一起删除，匹配它们的连接改按其他规则走。导入时从其他服务拿来的规则还给它们。", "The pack's file, rules and rule sets go; what they matched follows the other rules. The rules it took from other services when imported go back to them.")
				yes = i18n.T("删除服务包", "Delete service pack")
			}
			if packPart(s) {
				title = fmt.Sprintf(i18n.T("删除分组包「%s」？", "Delete group pack “%s”?"), u.snapNow().Packs[s.Pack].Name)
				body = i18n.T("分组和包里的所有服务一起删除，从其他服务拿来的规则还给它们。你自己加的规则和服务交给「其他流量」。删除后 90 天内可以恢复。", "The group and every service of the pack go, and the rules it took from other services go back to them. Rules and services of your own go to Other. It can be restored for 90 days.")
				yes = i18n.T("删除分组包", "Delete group pack")
			}
			del = func() {
				if s.Pack != "" {
					u.popService()
					go func() {
						if err := u.app.removePack(s.ID); err != nil {
							u.toast(err.Error())
						}
					}()
					return
				}
				u.popService()
				var after func()
				if s.Source != "" {
					after = func() { u.app.ruleSets.Delete(s.ID) } // once the core no longer reads it
				}
				u.changeRouting(func(st *settings.Settings) { st.Rules = st.Routing.RemoveService(st.Rules, s.ID) }, after)
			}
		} else {
			title = fmt.Sprintf(i18n.T("删除「%s」里的这条规则？", "Delete this rule of “%s”?"), d.in)
			body = i18n.T("删除后，匹配它的连接改按其他规则走。", "What it matched follows the other rules.")
			yes = i18n.T("删除规则", "Delete rule")
			del = func() { u.setRule(d.rule, true) }
		}
		dialogBox(panel, p, 400, func() {
			dialogTitle(p, title)
			if d.svc == "" {
				// All of it, wrapped: two rules can begin alike.
				ui.Text(d.text).Style(style.Font(actMono), style.FontSize(textBody), style.TextColor(p.ink))
			}
			dialogText(p, body)
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("item-cancel").OnClick(func() { st.itemOpen.Set(false) })
				button(p, yes, ctlDangerArmed, ctlM).Key("item-yes").OnClick(func() {
					st.itemOpen.Set(false)
					del()
				})
			})
		})
	})
}

// pullService moves service id of another group into group rid, and opens it.
func (u *UI) pullService(rid, id string) {
	st := &u.routes
	u.changeRouting(func(s *settings.Settings) { s.Routing.MoveService(s.Rules, id, rid) }, nil)
	st.svc.Set(id)
	st.reveal.Set(id)
	u.clearRuleDraft()
}

// newService adds a service to group rid, and opens it.
func (u *UI) newService(rid string) {
	st := &u.routes
	base := i18n.T("新服务", "New service")
	s := u.settingsNow().Clone()
	id := s.Routing.AddService(s.Rules, rid, base)
	u.changeRouting(func(s *settings.Settings) { s.Routing.AddService(s.Rules, rid, base) }, nil)
	st.svc.Set(id)
	st.reveal.Set(id) // it is listed last, often out of view
	u.clearRuleDraft()
}
