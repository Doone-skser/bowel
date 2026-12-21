package main

// The routes cell expanded: the route groups in the order they match, as a
// narrow list on the left, and the open group's detail beside it, with its
// strategy and its rules on two tabs. prototype/home-v11.html draws it
// (expandedView("routes"), narrowRows, detailHTML, cfgHTML, rulesHTML).

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// routeListW is the width of the list of groups beside the open group.
const routeListW = sideListW

// routeNarrowH is a group's row in that list.
const routeNarrowH = 54

// matchOrder is the route groups in the order they are tried, the one for
// what none of them matched (其他流量) apart: it is always tried last. Read
// in a binding, it follows the snapshot and the settings.
func (u *UI) matchOrder() (rest []RouteView, other RouteView, hasOther bool) {
	snap := u.snap.Get()
	for _, r := range snap.Routes {
		if r.ID == routes.Default {
			other, hasOther = r, true
			continue
		}
		rest = append(rest, r)
	}
	if snap.Imported == nil {
		// The groups of the settings as shown: one just made is listed
		// before the core has it, and one deleted is gone at once.
		s := u.shownSettings()
		built := routes.Build(s.Routing, s.Rules)
		known := func(id string) bool {
			return slices.ContainsFunc(built, func(g routes.Route) bool { return g.ID == id })
		}
		rest = slices.DeleteFunc(rest, func(r RouteView) bool { return !known(r.ID) })
		for _, g := range built {
			if g.ID != routes.Default && !slices.ContainsFunc(rest, func(r RouteView) bool { return r.ID == g.ID }) {
				rest = append(rest, RouteView{ID: g.ID, Name: routes.Title(g)})
			}
		}
		// In the order of the settings as shown, so that a group moved is
		// in its new place at once.
		order := s.Routing.GroupOrder()
		slices.SortStableFunc(rest, func(a, b RouteView) int {
			return cmp.Compare(slices.Index(order, a.ID), slices.Index(order, b.ID))
		})
	}
	return rest, other, hasOther
}

// listedIDs is matchOrder's groups by id, 其他流量 apart.
func (u *UI) listedIDs() []string {
	rest, _, _ := u.matchOrder()
	ids := make([]string, len(rest))
	for i, r := range rest {
		ids[i] = r.ID
	}
	return remoteSorted(u, "groups", ids, func(id string) string { return id })
}

// listedRoute is group rid as the list shows it: the snapshot's, or, made
// before the core has it, the settings' (matchOrder).
func (u *UI) listedRoute(rid string) RouteView {
	if r := u.route(rid); r.ID != "" {
		return r
	}
	rest, _, _ := u.matchOrder()
	for _, r := range rest {
		if r.ID == rid {
			return r
		}
	}
	return RouteView{}
}

// openGroup shows group rid's detail in the expanded routes cell.
func (u *UI) openGroup(rid string) {
	if u.cellSub().Peek() == rid {
		return
	}
	st := &u.routes
	u.cellSub().Set(rid)
	u.clearNodeFilter()
	st.group.Set(rid)
	st.svc.Set("")
	st.reveal.Set("")
	st.nameOf.Set("")
	st.nameErr.Set("")
	u.clearRuleDraft()
	u.closeRuleSetImport()
}

// shownGroup is the group the expanded cell shows: the one asked for, else
// the first, so the detail is never empty; cellSub stays as it was until
// a group is chosen. Read in a binding, it follows them.
func (u *UI) shownGroup() string {
	sel := u.cellSub().Get()
	if _, ok := innerGroup(u.innerGroups(), sel); ok {
		return sel // a group of the imported config that only other groups use
	}
	rest, other, hasOther := u.matchOrder()
	list := rest
	if hasOther {
		list = append(slices.Clone(rest), other)
	}
	if slices.ContainsFunc(list, func(r RouteView) bool { return r.ID == sel }) {
		return sel
	}
	if len(list) > 0 {
		return list[0].ID
	}
	return ""
}

// routesPage is the top-level 路由组 tab on desktop: the route groups in match
// order beside the open group's detail, filling the window under the title bar.
func (u *UI) routesPage(p *pal) {
	c := ui.Current()
	// On a service's page in 分组规则, Escape goes back to the service list;
	// while editing a rule inline, Escape stays with the edit. Otherwise Escape
	// falls through to the window's shortcut.
	ui.DynamicOn(func() bool {
		return u.onPage("routes") && (u.routes.editing.Get() != "" || u.cellTab().Get() == "rules" && u.routes.svc.Get() != "")
	}, func(take bool) {
		if !take {
			return
		}
		escAway(func() {
			if u.routes.editing.Peek() != "" {
				return
			}
			if u.cellTab().Peek() == "rules" && u.routes.svc.Peek() != "" {
				u.popService()
			}
		})
	})
	page := pageFrame(ui.Column().Key("routes-page"), p)
	size := page.Size()
	page.Children(func() {
		u.rulesPaused(p)
		// The page's bar, as 提供商's: what to look up, then what to add.
		ui.Show(func() bool { return !u.imported() }, func() {
			pageBar(p, "routes-bar", func() {
				u.testerBar(p, true)
				onGround(button(p, i18n.T("＋ 新建路由组", "＋ New group"), ctlPlain, barCtl(p)), p).Key("new-group").Style(style.NoShrink(true)).OnClick(u.newGroupHere)
			})
		})
		w := func() float32 {
			if pw := size.Get().Width; pw > 0 {
				return round(pw)
			}
			return round(c.Size().Get().Width)
		}
		ui.DynamicOn(w, func(pw float32) {
			u.routesPane(p, pw, true)
		})
	})
}

// rulesPaused says, while the mode isn't the rules', that what is
// configured here waits, and leads back to it.
func (u *UI) rulesPaused(p *pal) {
	ui.DynamicOn(func() string { return u.snap.Get().Mode }, func(mode string) {
		say := ""
		switch mode {
		case "global":
			say = i18n.T("当前是全局模式，规则暂停：所有流量使用「其他流量」的节点。修改会保存，切换到规则模式后生效", "Global mode: rules are paused and all traffic uses Other's node. Changes are kept and apply in rule mode")
		case "direct":
			say = i18n.T("当前是直连模式，规则暂停：所有流量直接连接。修改会保存，切换到规则模式后生效", "Direct mode: rules are paused and all traffic connects directly. Changes are kept and apply in rule mode")
		default:
			return
		}
		ui.Row().Key("rules-paused").Style(style.NoShrink(true), style.Gap(12), style.Padding(8, paneX), style.Align(style.Center),
			style.Background(p.warn.Alpha(.1)), ruleB(p), style.BorderColor(p.hair)).Children(func() {
			ui.Text(say).Style(style.FontSize(textMeta), style.TextColor(p.ink), style.MaxLines(2), style.Grow(1), style.Basis(0), style.MinWidth(0))
			btn(p, i18n.T("切换到规则模式", "Switch to rule mode")).Key("to-rule").Style(style.NoShrink(true)).OnClick(func() { u.setMode("rule") })
		})
	})
}

// seeInControl ends the open group's detail: the drawer its node is
// changed in, as on 总控, and 总控, showing only it.
func (u *UI) seeInControl(p *pal, rid string) {
	ui.Row().Key("detail-foot").Style(style.NoShrink(true), style.Padding(9, paneX), style.Gap(18), style.Justify(style.End), ruleT(p), style.BorderColor(p.hair)).Children(func() {
		ui.Show(func() bool { return u.flowPicks("rule", rid) }, func() {
			link(p, i18n.T("更换节点", "Change node"), func() { u.openDrawer(rid) })
		})
		link(p, i18n.T("在总控中查看 →", "See it in Control →"), func() { u.watchRoute(rid) })
	})
}

func (u *UI) routesExpanded(p *pal, w float32) {
	if ui.Untrack(onPhone) { // one column: the list, a group's detail a page pushed (ui_phone_routes.go)
		u.routesPhoneList(p)
		return
	}
	u.routesPane(p, w, false)
}

func (u *UI) routesPane(p *pal, w float32, inPage bool) {
	st := &u.routes
	sel := ui.NewMemo(u.shownGroup)
	var lw *ui.Animated
	var din *ui.Animated
	if !inPage {
		// Just opened from the board: as wide as the cell was, then narrowing
		// to its column while the detail comes in beside it.
		from := u.home.listFrom
		opening := from > routeListW
		u.home.listFrom = 0
		// Done before the rows' copies land, so that they don't chase it.
		narrow := motion
		narrow.Duration = 400 * time.Millisecond
		// What the list has that the board's rows lack waits until the cell is
		// nearly in place and the rows' pieces nearly landed, then comes in
		// from the side it sits on (slideIn): shown at once, it rides up from
		// the bottom with the growing cell.
		in := motion
		in.Delay = 60 * time.Millisecond
		var start float32 = 1 // where what comes in starts: in place, unless opening
		var lwFrom float32 = routeListW
		if opening {
			start, lwFrom = 0, from
		}
		lw = animateIn(lwFrom, routeListW, narrow)
		st.listIn = animateIn(start, 1, listExtra)
		din = animateIn(start, 1, in)
	}
	slide := func(e ui.Element, from float32) ui.Element {
		if inPage {
			return e
		}
		return u.slideIn(e, from)
	}
	strip := inPage && ui.Untrack(sideStrip)
	pagePanes(strip).Children(func() {
		var xl ui.Element
		if strip {
			u.routesStrip(p, sel.Get)
		} else if inPage {
			xl = sideList(ui.Column().Key("xlist"), p).Role(ui.RoleGroup).Label(i18n.T("路由组", "Route groups"))
		} else {
			// The list is the cell's own paper: a press on it where nothing
			// answers, its head or the space under the groups, puts the cell
			// back, as a press on the hero's head does.
			xl = ui.ButtonBase().Key("xlist").Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Width(lw.Get), style.NoShrink(true), style.Background(p.paper),
				ruleR(p), style.BorderColor(p.hair2), style.Cursor(style.CursorDefault)).
				Role(ui.RoleGroup).Label(i18n.T("路由组", "Route groups")).OnClick(u.closeCell)
		}
		if !strip {
			remoteRegion(xl, ui.FocusRegion{Direct: true, Flow: true})
			xl.Children(func() {
				// The title and, at its end, ＋ 新建路由组. Under a config's
				// routing there are no groups to make, and the order is its own.
				// Laid out at the column's width all the way: while the list
				// narrows, only its edge moves, and nothing in it reflows. The
				// title keeps its line, so the English beside it is short enough
				// for the column: beside ＋ New route group the title wrapped.
				head := pageSideHead(p, func() {
					if inPage {
						kicker(p, i18n.T("路由组", "Route groups")).Style(style.NoWrap(true), style.NoShrink(true))
					} else {
						cellKicker(p, "routes", i18n.T("路由组", "Route groups")).Style(style.NoWrap(true), style.NoShrink(true))
					}
					ui.DynamicOn(u.imported, func(imported bool) {
						if !imported { // how the order works, on the ⓘ
							slide(infoTip(p, "order-info", i18n.T("从上到下匹配：第一个有规则能认出这个连接的路由组决定它走哪里，规则写得多具体都不改变这个顺序。拖动可以调整顺序。", "Tried from the top down: the first group with a rule that knows a connection decides where it goes, however specific a rule below is. Drag to reorder.")).Style(style.Margin(0, 0, 0, -2)), fromLeft)
						}
						ui.Spacer()
						switch {
						case !imported && inPage:
							// ＋ 新建路由组 is in the page's bar.
						case !imported:
							slide(quietBtn(p, i18n.T("＋ 新建路由组", "＋ New")).Key("new-group").Style(style.NoShrink(true)).OnClick(u.newGroupHere), fromRight)
						default:
							slide(ui.Text(i18n.T("从上往下匹配", "Tried top down")).Style(style.FontSize(textLabel), style.TextColor(p.faint), style.NoWrap(true), style.Margin(0, 8, 0, 0)), fromRight)
						}
					})
				})
				if !inPage {
					head.Style(style.Width(routeListW))
				}
				rows := ui.ScrollView().Key("nrows").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Width(routeListW-1))
				if inPage && flat(p) {
					listCard(rows, p).Style(style.Width(routeListW))
				}
				scrollShares(rows, func() {
					ui.For(u.listedIDs, func(id string) string { return id }, func(rid string) { u.narrowRow(p, rid, sel.Get, inPage) })
					ui.Show(func() bool { _, _, has := u.matchOrder(); return has }, func() {
						u.restLine(p, inPage)
						u.narrowRow(p, routes.Default, sel.Get, inPage)
					})
					// Deleted built-in route groups (AI 服务, 流媒体, 开发) can be
					// brought back from here; nothing shows while all are present.
					u.restoreGroups(p, func(b ui.Element) {
						b.Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
					}, func(btn func()) {
						ui.Row().Key("restore-row").Style(style.Padding(space3, space4, space3, paneX), style.BorderColor(p.hair), ruleT(p)).Children(btn)
					})
					// The imported config's groups that only other groups use,
					// made anew as they or the one open change.
					inner := func() string { return fmt.Sprintf("%s\x00%+v", sel.Get(), u.innerGroups()) }
					ui.DynamicOn(inner, func(string) {
						groups := ui.Untrack(u.innerGroups)
						if len(groups) == 0 {
							return
						}
						open := sel.Peek()
						slide(ui.Text(u.innerWord()).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Padding(space3, space4, space1, paneX), style.BorderColor(p.hair), style.BorderWidth(1, 0, 0, 0)), fromLeft)
						slide(ui.Column().Style(style.Gap(2), style.Padding(0, 8, 8, 8)), fromLeft).Children(func() {
							for _, g := range groups {
								u.importedItem(p, g, "g:"+g.Name == open)
							}
						})
					})
				})
			})
		}
		var d ui.Element
		if inPage {
			d = pagePane(ui.Column().Key("detail").Style(style.Grow(1), style.Basis(0), style.MinWidth(0)), p)
		} else {
			// The detail at its own width all the way, pushed out at the right
			// while the list narrows, and coming in as it does.
			d = ui.Column().Key("detail").Style(style.Width(max(0, w-routeListW)), style.NoShrink(true), style.Background(p.sheet),
				ui.LiveOpacity(func() float32 { return min(1, din.Get()*1.4) }))
		}
		remoteRegion(d, ui.FocusRegion{Direct: true, Flow: true})
		st.detail = d
		d.Children(func() {
			u.routesTop(p, inPage)
			// Made anew for another group, or for an inner group as it
			// changes.
			type shown struct {
				sel, inner string
				imported   bool
			}
			ui.DynamicOn(func() shown {
				id := sel.Get()
				k := shown{sel: id, imported: u.imported()}
				if g, ok := innerGroup(u.innerGroups(), id); ok {
					k.inner = fmt.Sprintf("%+v", g)
				}
				return k
			}, func(k shown) {
				if g, ok := innerGroup(ui.Untrack(u.innerGroups), k.sel); ok {
					topPad := float32(pageHeadTop)
					if !inPage {
						topPad = 0
						ui.Row().Style(style.NoShrink(true), style.Padding(8, paneX, 0, paneX)).Children(func() {
							ui.Spacer()
							detailClose(p, "collapse", u).Style(style.Margin(0, -8, 0, 0))
						})
					}
					ui.ScrollView().Key("inner:"+g.Name).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(topPad, paneX, 18, paneX)).Children(func() { u.importedGroupDetail(p, g) })
					return
				}
				if k.sel != "" {
					u.routeDetailIn(p, k.sel, max(0, w-routeListW), inPage)
				}
			})
		})
	})
}

// routesStrip is the list as the strip under the open group: the groups in
// match order, 其他流量 after a break, then what restores the deleted ones
// and the groups only an imported config's others use.
func (u *UI) routesStrip(p *pal, sel func() string) {
	pageStrip(ui.Column().Key("xlist").Role(ui.RoleGroup).Label(i18n.T("路由组", "Route groups")), p, func() {
		ui.For(u.listedIDs, func(id string) string { return id }, func(rid string) { u.routeCard(p, rid, sel) })
		ui.Show(func() bool { _, _, has := u.matchOrder(); return has }, func() {
			stripBreak(p)
			u.routeCard(p, routes.Default, sel)
		})
		u.restoreGroups(p, nil, func(btn func()) { btn() })
		ui.DynamicOn(func() string { return fmt.Sprintf("%s\x00%+v", sel(), u.innerGroups()) }, func(string) {
			groups := ui.Untrack(u.innerGroups)
			if len(groups) == 0 {
				return
			}
			stripBreak(p)
			for _, g := range groups {
				name := "g:" + g.Name
				stripCard(p, name, func() bool { return sel() == name }, nil, func() {
					swatch(p.hair, sideMarkW).Style(style.NoShrink(true))
				}, func() { stripName(p, g.Name) }, func() {
					ui.Text(func() string { return groupKindWord(g.Kind) + " · " + u.groupNowWord(g) }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.MinWidth(0))
				}).Label(g.Name).OnClick(func() { u.openGroup(name) })
			}
		})
	}, nil)
}

// routeCard is group rid in the strip: its color and name, then what it is
// set to do.
func (u *UI) routeCard(p *pal, rid string, sel func() string) {
	name := func() string { return u.listedRoute(rid).Name }
	var shift func(int)
	if routes.Movable(rid) && !u.importedNow() {
		shift = func(by int) { u.shiftGroup(rid, by) }
	}
	stripCard(p, rid, func() bool { return sel() == rid }, shift, func() {
		swatch(p.routeColor(rid), sideMarkW).Style(style.NoShrink(true))
	}, func() {
		stripName(p, name)
		ui.Show(func() bool { return u.listedRoute(rid).Locked }, func() { lockMark(p, func() RouteView { return u.listedRoute(rid) }, 11) })
		u.draftMark(p, rid)
	}, func() { u.narrowRange(p, rid) }).Label(name).Style(style.Opacity(func() float32 {
		if u.inMode(rid) {
			return 1
		}
		return .35
	})).OnClick(func() { u.openGroup(rid) })
}

// restoreGroups is the button that brings back deleted groups (AI 服务,
// 流媒体, 开发, a group pack's), in what wrap makes for it; nothing while all are there.
// Each item says when its group was deleted and what comes back with it.
func (u *UI) restoreGroups(p *pal, look func(ui.Element), wrap func(btn func())) {
	ui.DynamicOn(func() string { return restoreKey(u.restoreChoicesNow()) }, func(key string) {
		if key == "" {
			return
		}
		cs := ui.Untrack(u.restoreChoicesNow)
		wrap(func() {
			b := btnChevron(p, i18n.T("恢复分组", "Restore groups"), false).Key("restore-groups")
			if look != nil {
				look(b)
			}
			b.Menu(func(m *ui.Menu) {
				for _, c := range cs {
					m.Item(c.label).Subtitle(c.sub).OnClick(func() {
						if u.restoreGroup(c) {
							u.openGroup(c.id)
						}
					})
				}
			})
		})
	})
}

// quietBtn is a button that is only its label until the pointer is on it.
func quietBtn(p *pal, label string) ui.Element {
	b := ui.ButtonBase().Label(label)
	col := ctlFrame(b, p, ctlQuiet, ctlS)
	b.Style(style.Padding(0, 8))
	return b.Children(func() { ctlWord(p, label, col, 500).Style(ctlQuietWord(p)) })
}

// newGroupHere makes a route group and opens it on its rules, its name
// ready to type over, as 路由组's ＋ does.
func (u *UI) newGroupHere() {
	base := i18n.T("新路由组", "New group")
	s := u.settingsNow().Clone()
	id := s.Routing.AddGroup(s.Rules, base)
	u.changeRouting(func(s *settings.Settings) { s.Routing.AddGroup(s.Rules, base) }, nil)
	u.openGroup(id)
	u.cellTab().Set("rules")
	u.routes.focusName = true
}

// restLine introduces 其他流量: what is left once the groups above missed.
// Its share of the traffic is in its row.
func (u *UI) restLine(p *pal, inPage bool) {
	left := float32(paneX)
	if ui.Untrack(onPhone) {
		left = space4 // as the phone's rows
	}
	text := i18n.T("以上规则都没命中的走这里", "What none of the rules above matched")
	if im := ui.Untrack(u.snap.Get).Below; im != nil {
		text = fmt.Sprintf(i18n.T("以上规则都没命中的，按「%s」的规则走", "What none of the rules above matched goes by %s's"), im.Name)
	}
	e := sideSection(p, text, left)
	if !inPage {
		u.slideIn(e, fromLeft)
	}
}

// listExtra is how what only 路由组's list has comes in: after the
// cell's growth has done most of its way (motion is quick at first).
var listExtra = ui.Animation{Duration: 320 * time.Millisecond, Ease: ui.EaseOut, Delay: 220 * time.Millisecond}

const fromLeft, fromRight = -18, 18

// slideIn brings e, a piece of the list the board's rows lack, in from
// the side it sits on, from (DIPs) away, as the list opens.
func (u *UI) slideIn(e ui.Element, from float32) ui.Element {
	q := u.routes.listIn
	if q == nil || q.Peek() >= 1 {
		return e
	}
	return e.Style(ui.LiveOpacity(q), ui.LivePose(func() style.Transform { return style.Transform{X: from * (1 - q.Get())} }))
}

// narrowRow is group rid in the list: the grip to drag it by, its color,
// name and exit, and its delay over its rules and share. On a TV, whose
// remote cannot drag it, ↑ and ↓ beside it (tvMoves). sel is the group
// open.
func (u *UI) narrowRow(p *pal, rid string, sel func() string, inPage bool) {
	if !tvNative() || !routes.Movable(rid) || u.importedNow() {
		u.narrowEntry(p, rid, sel, inPage)
		return
	}
	ui.Row().Key("tv:"+rid).Style(style.Gap(4), style.Padding(0, 8, 0, 0), style.Align(style.Center)).Children(func() {
		u.narrowEntry(p, rid, sel, inPage).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		// A phone's ↑ and ↓ (routesPhoneRow): 其他流量 stays last.
		// Made for the order and for the group's name, which each is
		// called by.
		type moves struct{ order, name string }
		now := func() moves {
			return moves{strings.Join(u.shownSettings().Routing.GroupOrder(), "\x00"), u.listedRoute(rid).Name}
		}
		ui.DynamicOn(now, func(m moves) {
			order := u.settingsNow().Routing.GroupOrder()
			at := slices.Index(order, rid)
			var up, down func()
			if at > 0 && routes.Movable(order[at-1]) {
				up = func() { u.routesPhoneMoveTo(rid, order[at-1]) }
			}
			if at >= 0 && at < len(order)-1 && routes.Movable(order[at+1]) {
				down = func() { u.routesPhoneMoveTo(rid, order[at+1]) }
			}
			u.tvMoves(p, "group:"+rid, m.name, up, down)
		})
	})
}

// narrowEntry is narrowRow's own: the row, dragged to reorder. What it
// shows follows the group.
func (u *UI) narrowEntry(p *pal, rid string, sel func() string, inPage bool) ui.Element {
	r := func() RouteView { return u.listedRoute(rid) }
	on := func() bool { return sel() == rid }
	b := sideRow(p, rid).Style(style.Opacity(func() float32 {
		if u.inMode(rid) {
			return 1
		}
		return .35
	})).Label(func() string { return r().Name })
	sideRowOn(b, on, p)
	movable := routes.Movable(rid) && !u.importedNow()
	mark := func() {}
	if movable {
		mark = u.sortsGroup(p, b, rid)
		u.remoteMoves(b, "groups", rid, ui.Untrack(r).Name, func() []string {
			return slices.DeleteFunc(slices.Clone(u.listedIDs()), func(id string) bool { return !routes.Movable(id) })
		}, func(to string) { u.routesPhoneMoveTo(rid, to) })
	}
	slide := func(e ui.Element, from float32) ui.Element {
		if inPage {
			return e
		}
		return u.slideIn(e, from)
	}
	remoteFollows(b, func() { u.openGroup(rid) }).FocusStart(on)
	open := func() {
		u.openGroup(rid)
		if remoteUI() {
			ui.Current().EnterFocusRegion(u.routes.detail)
		}
	}
	b.OnClick(open).Children(func() {
		if !inPage {
			u.shareBox("card:"+rid, func() ui.Element { return ui.Box() })
		}
		mark()
		swatchEl := func() ui.Element { return swatch(p.routeColor(rid), 9).Style(style.NoShrink(true)) }
		if inPage {
			swatchEl()
		} else {
			u.shareMark(rid, swatchEl)
		}
		if movable && gripsNow() {
			slide(u.groupGrip(p, b, rid, sideGripW).OnClick(open), fromLeft)
		}
		ui.Column().Style(style.Gap(3), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				name := func() string { return r().Name }
				nameEl := func() ui.Element {
					return ui.Text(name).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(name)
				}
				if inPage {
					nameEl()
				} else {
					u.share(routeNameMatch{rid}, "route:"+rid, nameEl)
				}
				ui.Show(func() bool { return r().Locked }, func() { lockMark(p, r, 11) })
				u.draftMark(p, rid)
			})
			// 其他流量's too: the board's row has its own, apart from the
			// hero's exit, which is the same node.
			if inPage {
				u.narrowRange(p, rid)
			} else {
				u.share(routeExitMatch(rid), "exit:"+rid, func() ui.Element { return u.narrowExit(p, rid) })
			}
		})
		if inPage {
			ui.Text(func() string {
				if rid == routes.Default || flat(p) && sideStrip() {
					return "" // three to a line have no room for it: the group's tab says it
				}
				return fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), r().Rules)
			}).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
			return
		}
		ui.Column().Style(style.Width(sideNumberW), style.NoShrink(true), style.Gap(3), style.Align(style.End)).Children(func() { u.narrowDelay(p, rid) })
	})
	return b
}

// rangeWord is what group r is set to do: its strategy, and how many nodes
// it chooses among. What it uses now is 总控's to show.
func (u *UI) rangeWord(r RouteView) string {
	word := u.policyLong(r)
	if r.Reject || u.snap.Get().byConfig(r.ID) || !routes.ChoosesExit(r.ID) {
		return word
	}
	q := u.policy(r.ID)
	n := 0
	switch u.policyType(r.ID) {
	case routes.ModeFixed:
		if nd, ok := u.node(q.Fixed); ok {
			return word + " · " + nd.Display
		}
		return word
	case routes.ModeOrder:
		n = len(q.Order)
	case "follow", "direct":
		return word
	default:
		for _, nd := range u.snap.Get().Nodes {
			if nodeInScope(q, nd) {
				n++
			}
		}
	}
	return word + " · " + fmt.Sprintf(i18n.T("%d 个节点", "%d nodes"), n)
}

// narrowRange is rangeWord in group rid's row on 路由组's page, or that
// nothing gets out by the group.
func (u *UI) narrowRange(p *pal, rid string) {
	bad := func() bool {
		rv := u.route(rid)
		_, lockSays := lockNow(rv)
		return rv.Broken != "" && !rv.Direct || lockSays != ""
	}
	text := func() string {
		if bad() {
			return u.exitWord(u.route(rid))
		}
		return u.rangeWord(u.listedRoute(rid))
	}
	ui.Text(text).Style(style.FontSize(textMeta), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(func() style.Color {
		if bad() {
			return p.signal
		}
		return p.mute
	})).Tooltip(text)
}

// narrowExit is where group rid leaves in its row: the node, with its
// flag, shimmering while it is being switched to; made anew as that
// changes.
func (u *UI) narrowExit(p *pal, rid string) ui.Element {
	return u.exitName(p, rid, p.mute, textMeta, 400)
}

// exitName is narrowExit in color ink, size and weight.
func (u *UI) exitName(p *pal, rid string, ink style.Color, size float32, weight int) ui.Element {
	type exit struct {
		word, node string
		bad, busy  bool
	}
	box := ui.Row().Style(style.Shrink(1), style.MinWidth(0))
	return box.Children(func() {
		ui.DynamicOn(func() exit {
			rv := u.route(rid)
			_, lockSays := lockNow(rv)
			e := exit{word: u.exitWord(rv), bad: rv.Broken != "" && !rv.Direct || lockSays != "", busy: u.pending("node:" + rid)}
			if n, ok := u.node(rv.Node); ok && !rv.Direct && rv.Broken == "" {
				e.word, e.node = n.Display, n.Name
			}
			return e
		}, func(e exit) {
			col := ink
			if e.bad {
				col = p.signal
			}
			text := func() {
				shimmer(ui.Text(e.word).Style(style.FontSize(size), style.FontWeight(style.Weight(weight)), style.TextColor(col), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).ContentTransition(morphText), e.busy, p)
			}
			if n, ok := u.nodeNow(e.node); e.node != "" && ok {
				flagged(p, n.On(rid), size, text).Style(style.Shrink(1), style.MinWidth(0))
				return
			}
			text()
		})
	})
}

// narrowDelay is group rid's delay in its row, over its rules and share
// of the traffic; made anew as they change.
func (u *UI) narrowDelay(p *pal, rid string) {
	type delay struct {
		word, node    string
		delay         int
		tested, flies bool
		rules, share  int
	}
	ui.DynamicOn(func() delay {
		rv := u.route(rid)
		d := delay{word: "—", rules: rv.Rules, share: int(rv.Share*100 + .5)}
		if n, ok := u.node(rv.Node); ok && !rv.Direct && rv.Broken == "" {
			n = n.On(rid)
			d.word, d.node, d.delay, d.tested = fmtDelay(n), n.Name, int(n.Delay), n.Tested
			// The board's delay flies here, as its node's name does.
			d.flies = n.Tested && !p.timedOut(n.Delay, n.Tested)
		}
		return d
	}, func(d delay) {
		col := p.mute
		if d.node != "" {
			u.seeOn("home", d.node, u.routeNow(rid).Main.URL)
			n, _ := u.nodeNow(d.node)
			n = n.On(rid)
			col = delayColor(p, n.Delay, n.Tested)
		}
		text := func() ui.Element {
			return ui.Text(d.word).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true))
		}
		if d.flies {
			u.share(delayMatch{rid}, "delay:"+rid, text)
		} else {
			u.slideIn(text(), fromRight)
		}
		line := fmt.Sprintf("%d%%", d.share)
		if rid != routes.Default {
			line = fmt.Sprintf(i18n.T("%d 条 · %d%%", "%d · %d%%"), d.rules, d.share)
		}
		u.slideIn(ui.Text(line).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true)), fromRight).Tooltip(fmt.Sprintf(i18n.T("%d 条规则 · 约占今日 %d%% 的流量", "%d rules · about %d%% of today's traffic"), d.rules, d.share))
	})
}

// routeDetail is the open group: where it is in the order, its name, what
// it covers and its lock, then its strategy or its rules. rest is unused,
// kept for the phone's callers; w is the detail's width. It is made for
// one group, and follows it.
func (u *UI) routeDetail(p *pal, rid string, rest []RouteView, w float32) {
	u.routeDetailIn(p, rid, w, false)
}

func (u *UI) routeDetailIn(p *pal, rid string, w float32, inPage bool) {
	// Around the header and the body: what is scrolled over either folds the
	// title before the body scrolls (headFolds).
	var fold headFold
	ui.Column().Key("detail").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Align(style.Stretch)).
		OnScroll(func(ev ui.ScrollEvent) bool { return fold.wheel != nil && fold.wheel(ev) }).
		OnPan(func(ev ui.PanEvent) float32 {
			if fold.pan == nil {
				return 0
			}
			return fold.pan(ev)
		}).
		Children(func() { fold = u.routeDetailBody(p, rid, w, inPage) })
}

func (u *UI) routeDetailBody(p *pal, rid string, w float32, inPage bool) headFold {
	st := &u.routes
	r := func() RouteView { return u.route(rid) }
	imported := u.importedNow()
	all := u.builtNow()
	group, found := routes.Route{}, false
	if !imported {
		group, found = groupOf(all, rid)
	}
	// The title folds away while the body is scrolled down, leaving the
	// tabs, and comes back as it is scrolled up; × goes with it to the
	// tabs' end.
	var title ui.Reader[ui.Size] // the title row's size, once it is made
	full := func() float32 {
		if title == nil {
			return 0
		}
		return title.Get().Height
	}
	held := func() bool { return st.nameErr.Get() != "" && st.nameOf.Get() == rid }
	fold := u.headFolds(held, full)
	f, folded := fold.f, fold.folded
	if found {
		u.groupDeleteDialog(p)
	}
	u.itemDeleteDialog(p)
	top := float32(space3)
	if inPage {
		top = pageHeadTop
	}
	var head ui.Element
	if inPage || remoteUI() {
		head = ui.Column().Key("head").Style(style.Align(style.Stretch), style.Justify(style.Start), style.NoShrink(true),
			style.Padding(func() style.Edges { return style.Pad(top-(top-space1)*f.Get(), paneX, 0, paneX) }), ruleB(p), style.BorderColor(p.hair)).Role(ui.RoleGroup)
	} else {
		// Its head is the cell's paper too: a press on it where nothing
		// answers puts the cell back, as on the list's head. Folded, the tabs
		// come up near the top too: space1 over them, not space3 and their own
		// space1.
		head = ui.ButtonBase().Key("head").Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.NoShrink(true), style.Cursor(style.CursorDefault),
			style.Padding(func() style.Edges { return style.Pad(top-(top-space1)*f.Get(), paneX, 0, paneX) }), ruleB(p), style.BorderColor(p.hair)).Role(ui.RoleGroup).
			OnClick(u.closeCell)
	}
	head.Children(func() {
		// Clipped as it folds; out into the padding as far as × hangs, so
		// that the clip leaves × whole.
		folding := func() bool { return f.Get() > 0 && full() > 0 }
		out, in := float32(8), float32(0)
		if inPage && flat(p) { // as wide as the cards
			out, in = paneX, paneX
		}
		wrap := ui.Column().Key("title-fold").Style(style.Overflow(style.Clip), style.Margin(0, -out, 0, -in), style.Padding(0, out, 0, in),
			style.MaxHeight(func() float32 {
				if !folding() {
					return 1e6 // as tall as the title
				}
				return full() * (1 - f.Get())
			}),
			ui.LiveOpacity(func() float32 { q := 1 - f.Get(); return q * q })).AccessHidden(folded)
		wrap.Children(func() {
			// A phone's layout or a desktop's, chosen as the detail is made.
			phone := ui.Untrack(onPhone)
			in := ui.Column().Key("title-in").Style(style.Gap(space1), style.NoShrink(true))
			if inPage {
				in.Style(style.Gap(space3))
			}
			title = in.Size()
			in.Children(func() {
				row := hangs(ui.Row(), p, false, true).Key("title").Style(style.Gap(10), style.Align(style.Center), style.NoShrink(true))
				if inPage {
					pageTitle(row)
				}
				if phone { // what the group covers and its lock go under the name
					row.Style(style.Wrap(true), style.GapY(6))
				}
				row.Children(func() { u.detailTitle(p, rid, all, group, found, imported, w, f, inPage) })
				if !phone {
					u.exitCard(p, rid, inPage)
				}
				ui.Show(func() bool { return found && !phone && held() }, func() {
					ui.Text(st.nameErr.Get).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.Padding(4, 0, 0, 22))
				})
			})
		})
		ui.Row().Key("tabs").Style(style.Gap(space5), style.Align(style.End), style.MinHeight(ctlS+6), style.Margin(func() style.Edges { return style.Pad(space3*(1-f.Get()), 0, 0, 0) })).Children(func() {
			count := func() string {
				switch {
				case imported:
					if g, ok := u.importedGroup(r()); ok {
						return fmt.Sprint(g.Rules)
					}
				case rid != routes.Default:
					return fmt.Sprint(r().Rules)
				}
				return ""
			}
			u.detailTab(p, "", i18n.T("出口", "Exit"), nil)
			u.detailTab(p, "rules", i18n.T("规则", "Rules"), count)
			if ui.Untrack(onPhone) {
				return
			}
			ui.Spacer()
			u.draftActions(p, rid)
			if !inPage {
				ui.Show(func() bool { return f.Get() > 0 }, func() {
					detailClose(p, "collapse-tabs", u).Style(style.AlignSelf(style.Center), style.Margin(0, -8, 0, 0), ui.LiveOpacity(f))
				})
			}
		})
	})
	// The tabs are group rid's whether the snapshot holds it yet or not (a
	// group just made is in the settings shown first), and are made again
	// when it starts or stops refusing.
	seePage := "home"
	if inPage {
		seePage = "routes"
	}
	type tabOf struct {
		tab    string
		reject bool
	}
	ui.DynamicOn(func() tabOf { return tabOf{u.cellTab().Get(), u.route(rid).Reject} }, func(k tabOf) {
		rv := u.routeNow(rid)
		rv.ID = rid
		p := p
		if inPage && flat(p) { // what hides rows under it has its card's tone
			on := *p
			on.sheet = cardGround(p)
			p = &on
		}
		tab := func() {
			if k.tab == "rules" {
				u.groupRulesTab(p, rv, group, found)
				return
			}
			u.groupPolicyTabOn(p, rv, w, seePage)
		}
		if inPage && flat(p) {
			padCard(ui.Column().Key("tab").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Margin(space2, 0, 0, 0)), p).Children(tab)
			return
		}
		tab()
	})
	if inPage {
		u.seeInControl(p, rid)
	}
	return fold
}

// exitCard is where the open group's traffic goes now, under its name: the
// node, how it was chosen and where it is, and the numbers the list has of
// the group, said in full. In the board's cell, which is low, it is a line.
func (u *UI) exitCard(p *pal, rid string, inPage bool) {
	node := func() (NodeView, bool) {
		rv := u.route(rid)
		n, ok := u.node(rv.Node)
		return n.On(rid), ok && !rv.Direct && rv.Broken == ""
	}
	about := func() string {
		n, ok := node()
		if !ok {
			return "" // refused or direct: the tab under it says what that is
		}
		var parts []string
		if !u.snap.Get().byConfig(rid) && routes.ChoosesExit(rid) {
			// Direct is chosen, and not in effect yet: the node still is.
			if key := u.policyType(rid); key != "direct" {
				for _, t := range policyTypes(rid) {
					if t[0] == key {
						parts = append(parts, t[1])
					}
				}
			}
		}
		if n.Where.Place != nil {
			parts = append(parts, placeName(n))
		}
		return strings.Join(append(parts, n.Type), " · ")
	}
	if !inPage {
		ui.Row().Key("exit-line").Style(style.Gap(space2), style.Align(style.Center), style.MinWidth(0), style.Padding(0, 0, 0, 22), style.MinHeight(18)).Children(func() {
			u.narrowExit(p, rid)
			ui.Show(func() bool { _, ok := node(); return ok }, func() {
				ui.Text(func() string { n, _ := node(); return fmtDelay(n) }).Style(style.FontSize(textMeta), style.FontWeight(600), style.FontFeatures("tnum"),
					style.TextColor(func() style.Color { n, _ := node(); return delayColor(p, n.Delay, n.Tested) }), style.NoWrap(true), style.NoShrink(true))
				ui.Text(about).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
		})
		return
	}
	card := cardFrame(ui.Row().Key("exit-card").Style(style.Gap(space5), style.Align(style.Center), style.Padding(space3, space4), style.MinHeight(62)), p)
	if flat(p) { // as wide as the page's other cards
		card.Style(style.Margin(0, -paneX), style.Padding(space3, paneX))
	}
	card.Children(func() {
		ui.Column().Style(style.Gap(space1), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			u.exitName(p, rid, p.ink, textRow, 600)
			ui.Show(func() bool { return about() != "" }, func() {
				ui.Text(about).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.MinWidth(0)).Tooltip(about)
			})
		})
		stat := func(name string, get func() string, col func() style.Color) {
			ui.Show(func() bool { return get() != "" }, func() {
				ui.Column().Style(style.Gap(space1), style.Align(style.End), style.NoShrink(true), style.MinWidth(52)).Children(func() {
					ui.Text(name).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true))
					ui.Text(get).Style(style.FontSize(textRow), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true))
				})
			})
		}
		stat(i18n.T("延迟", "Delay"), func() string {
			if n, ok := node(); ok {
				return fmtDelay(n)
			}
			return ""
		}, func() style.Color { n, _ := node(); return delayColor(p, n.Delay, n.Tested) })
		stat(i18n.T("今日占比", "Today"), func() string {
			if rv := u.route(rid); !rv.Reject {
				return fmt.Sprintf("%d%%", int(rv.Share*100+.5))
			}
			return ""
		}, fixedColor(p.ink))
	})
}

// detailTitle is the open group's title row: its name, its lock, what it
// covers, and what can be done to it or the service open, × at its end.
// f is how far the title is folded away.
func (u *UI) detailTitle(p *pal, rid string, all []routes.Route, group routes.Route, found, imported bool, w float32, f *ui.Animated, inPage bool) {
	st := &u.routes
	r := func() RouteView { return u.route(rid) }
	switch {
	case ui.Untrack(onPhone):
		// The page's head says the name already: here only 重命名, which
		// edits it in a sheet.
		if found && !routes.Fixed(group.ID) {
			u.groupRenamePhone(p, all, group)
		}
	case found:
		swatch(p.routeColor(rid), 12).Style(style.NoShrink(true))
		// As wide as the name, so what it covers follows it.
		face := p.face(style.Of(style.FontSize(p.measureSize(textTitle)), style.FontWeight(600)))
		width := func() float32 {
			name := st.name.Get()
			if st.nameOf.Get() != rid {
				g, _ := groupOf(u.built(), rid)
				name = routes.Title(g)
			}
			return min(ui.ShapeText(name, face, 0).Width+12, max(120, w*.55))
		}
		u.groupName(p, all, group, 21).Style(style.Width(width), style.NoShrink(true))
	default:
		swatch(p.routeColor(rid), 12).Style(style.NoShrink(true))
		ui.Text(func() string { return r().Name }).Style(style.FontSize(textTitle), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	}
	// The lock, put on in 更多, still shows by the name, and says so when it
	// can't hold.
	locked := func() bool { return !imported && u.shownSettings().Routing.Locked(rid) || r().Locked }
	if inPage && !imported && routes.Lockable(rid) {
		u.lockToggle(p, rid)
		locked = func() bool { return false }
	}
	ui.Show(locked, func() {
		ui.Row().Key("locked").Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			lockMark(p, r, 12)
			says := func() string { w, _ := lockNow(r()); return w }
			ui.Text(func() string {
				if w := says(); w != "" {
					return w
				}
				return i18n.T("已锁定出口", "Exit locked")
			}).Style(style.FontSize(textMeta), style.FontWeight(600), style.NoWrap(true), style.TextColor(func() style.Color {
				if says() != "" {
					return p.signal
				}
				return p.mute
			}))
		})
	})
	// What the group covers is its rules tab; the examples a summary lists
	// (OpenAI · Claude · …) aren't repeated here.
	sub := func() string {
		rv := r()
		var parts []string
		if rv.Mine > 0 {
			parts = append(parts, fmt.Sprintf(i18n.T("含你加的 %d 条", "%d of them yours"), rv.Mine))
		}
		if rv.Share > 0 && !rv.Reject && !inPage { // on the page the card has it
			parts = append(parts, fmt.Sprintf(i18n.T("约占今日 %d%%", "about %d%% today"), int(rv.Share*100+.5)))
		}
		return strings.Join(parts, " · ")
	}
	ui.Text(sub).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0)).Tooltip(sub)
	// Group-level actions (出口锁定, 删除分组) live on the group's header;
	// service-level actions live on the service's own header bar (servicePage).
	u.groupMore(p, rid, found, !inPage)
	if !inPage && !ui.Untrack(onPhone) { // a phone's page has its back instead
		ui.Show(func() bool { return f.Get() < 1 }, func() {
			detailClose(p, "collapse", u).Style(style.Margin(0, -8, 0, 0))
		})
	}
}

// serviceToggle is 停用 or 启用 of the service whose page shows, in the
// service's header bar, for a service that can be turned off.
func (u *UI) serviceToggle(p *pal, s routes.Service) {
	// One of the user's own can be off too: a group pack's service they had
	// moved and turned off is theirs once the pack drops it.
	if !s.Builtin && s.Source == "" && s.Pack == "" && !s.Off {
		return
	}
	label := i18n.T("停用", "Turn off")
	if s.Off || s.Aside {
		label = i18n.T("启用", "Turn on")
	}
	btn(p, label).Key("svc-toggle").Style(style.NoShrink(true)).OnClick(func() {
		u.changeRouting(func(st *settings.Settings) { st.Routing.ToggleService(s.ID) }, nil)
	})
}

// groupMore is 更多 at the end of the open group's title: the group's own
// actions (出口锁定 and 删除分组), separate from a service's actions. locks:
// the lock is here, not a button of its own.
func (u *UI) groupMore(p *pal, rid string, found, locks bool) {
	canLock := func() bool { return locks && !u.imported() && routes.Lockable(rid) && !u.policy(rid).Direct }
	canDel := found && !routes.Fixed(rid)
	ui.Show(func() bool { return canLock() || canDel }, func() {
		b := btnChevron(p, i18n.T("更多", "More"), false).Key("more")
		b.Menu(func(m *ui.Menu) {
			m.MaxWidth(300)
			all := u.builtNow()
			group, _ := groupOf(all, rid)
			lock := canLock()
			if lock {
				on := u.settingsNow().Routing.Locked(rid)
				tip := lockSay()
				if w, say := lockNow(u.routeNow(rid)); on && w != "" {
					tip = say
				}
				m.Item(i18n.T("出口锁定", "Exit lock")).Checked(on).Tooltip(tip).OnClick(func() { u.setLocked(rid, !on) })
			}
			if canDel {
				m.Item(fmt.Sprintf(i18n.T("删除分组「%s」", "Delete group “%s”"), routes.Title(group))).Danger().OnClick(func() { u.askDeleteGroup(rid) })
			}
		})
	})
}

// serviceMore is 更多 on a service's own header bar: moving it to another
// group, giving it a group of its own, resetting or deleting it.
func (u *UI) serviceMore(p *pal, s routes.Service) {
	if s.Mine {
		return
	}
	st := &u.routes
	b := btnChevron(p, i18n.T("更多", "More"), false).Key("svc-more").Label(i18n.T("服务更多", "Service actions"))
	b.Menu(func(m *ui.Menu) {
		m.MaxWidth(300)
		all := u.builtNow()
		group, _ := groupOf(all, s.Group)
		m.Submenu(i18n.T("移动到", "Move to"), func(m *ui.Menu) {
			gl, gids := groupChoices(all, "")
			for i, id := range gids {
				if id == s.Group {
					continue
				}
				m.Item(gl[i]).OnClick(func() {
					u.changeRouting(func(st *settings.Settings) { st.Routing.MoveService(st.Rules, s.ID, id) }, nil)
					u.selectGroup(id)
					st.svc.Set(s.ID)
					st.reveal.Set(s.ID)
				})
			}
		})
		n := 0
		for _, o := range group.Services {
			if !o.Mine {
				n++
			}
		}
		if !group.Direct && n >= 2 {
			m.Item(i18n.T("单独成组", "Own group")).OnClick(func() {
				next := u.settingsNow().Clone()
				id := next.Routing.SplitService(next.Rules, s.ID)
				u.changeRouting(func(st *settings.Settings) { st.Routing.SplitService(st.Rules, s.ID) }, nil)
				u.selectGroup(id)
				st.svc.Set(s.ID)
			})
		}
		if s.Builtin && s.Changed {
			m.Item(i18n.T("恢复默认", "Reset")).OnClick(func() {
				u.changeRouting(func(st *settings.Settings) { st.Rules = st.Routing.RemoveService(st.Rules, s.ID) }, nil)
			})
		}
		switch {
		case packPart(s): // its own rules can be switched off; it goes with the pack
			m.Item(fmt.Sprintf(i18n.T("删除分组包「%s」", "Delete group pack “%s”"), u.snapNow().Packs[s.Pack].Name)).Danger().OnClick(func() { u.askDelete(itemDel{svc: s.ID}) })
		case s.Pack != "":
			m.Item(fmt.Sprintf(i18n.T("删除服务包「%s」", "Delete service pack “%s”"), routes.ServiceTitle(s))).Danger().OnClick(func() { u.askDelete(itemDel{svc: s.ID}) })
		case !s.Builtin:
			m.Item(fmt.Sprintf(i18n.T("删除服务「%s」", "Delete service “%s”"), routes.ServiceTitle(s))).Danger().OnClick(func() { u.askDelete(itemDel{svc: s.ID}) })
		}
	})
}

// detailClose is the open group's ×, which puts the cell back.
func detailClose(p *pal, key string, u *UI) ui.Element {
	return foldBtn(p, u.closeCell).Key(key)
}

// detailScroll has e, the open group's body scroll, report how far it
// is scrolled, by which the group's header folds its title (headFolds).
func (u *UI) detailScroll(e ui.Element) ui.Element {
	e, _ = u.detailScrollState(e)
	return e
}

// detailScrollState is detailScroll, with the scroll it reports. The
// header follows the one made last, once it is laid out.
func (u *UI) detailScrollState(e ui.Element) (ui.Element, *ui.ScrollState) {
	sc := ui.NewScrollState()
	ui.Current().Post(func() { u.routes.dsc.Set(sc) })
	return e.TrackScroll(sc), sc
}

// headFold is the open group's title folding away: f how far, 0 to 1,
// folded whether it counts as gone, and wheel and pan what takes of the
// scrolling over the detail, a wheel's or a touchpad's and a finger's.
type headFold struct {
	f      *ui.Animated
	folded *ui.Signal[bool]
	wheel  func(ui.ScrollEvent) bool
	pan    func(ui.PanEvent) float32
}

// headFolds folds the open group's title as its body is scrolled. Scrolling down folds it first, as far as it is
// scrolled, while the body stays where it is under the tabs, and only then
// scrolls the body; up, it comes back first. Left halfway it goes on the way it went, or back if it had
// hardly begun. A wheel's notch folds it whole.
//
// The scroll bar and the keyboard scroll the body itself: there it
// folds once the body went down, until it goes up or back to its top.
//
// A body with too little to scroll keeps it, as one that, with the title
// folded, would fit. held keeps the title, as while its name is refused;
// full is the title's height, unfolded.
func (u *UI) headFolds(held func() bool, full func() float32) headFold {
	const (
		top    = 4   // DIPs from the top that count as the top
		move   = 2   // a smaller move goes either way, as a wheel's last tick
		enough = .15 // of the way: less goes back
		rest   = 120 * time.Millisecond
	)
	f := ui.NewAnimated(0, motion)
	folded := ui.NewSignal(false)
	fold := func(on bool) {
		folded.Set(on)
		to := float32(0)
		if on {
			to = 1
		}
		if f.Target() != to {
			f.Set(to)
		}
	}
	ui.Watch(f.Settled, func(still, _ bool) {
		if still {
			folded.Set(f.Peek() >= 1)
		}
	})
	type at struct {
		sc      *ui.ScrollState
		y, maxY float32
		held    bool
	}
	var was *ui.ScrollState
	var lastY float32
	ui.Watch(func() at {
		a := at{sc: u.routes.dsc.Get(), held: held()}
		if a.sc != nil {
			a.y, a.maxY = a.sc.Y(), a.sc.MaxY()
		}
		return a
	}, func(a, _ at) {
		if a.sc == nil || a.sc != was || a.held {
			// Another body (a tab, a group, a service's page): from its top.
			was, lastY = a.sc, a.y
			fold(false)
			return
		}
		switch y := a.y; {
		case y <= top:
			if lastY > top {
				fold(false)
			}
		case y > lastY+move && (folded.Peek() || a.maxY > full()+top):
			fold(true)
		case y < lastY-move && y < a.maxY-1:
			// Up, not the scroll held to a body grown by the fold.
			fold(false)
		}
		if a.y <= top || abs32(a.y-lastY) > move {
			lastY = a.y
		}
	})
	// can is whether dy folds it further, or brings it back further.
	can := func(dy float32) bool {
		sc, h := u.routes.dsc.Peek(), ui.Untrack(full)
		if sc == nil || h <= 0 || ui.Untrack(held) {
			return false
		}
		if now := f.Peek(); dy > 0 {
			return now < 1 && (now > 0 || ui.Untrack(sc.MaxY) > h+top)
		} else {
			return dy < 0 && now > 0
		}
	}
	down := false // the way it went last
	// by folds it by up to dy, and returns how much that took.
	by := func(dy float32) float32 {
		if !can(dy) {
			return 0
		}
		h, now := ui.Untrack(full), f.Peek()
		to := min(max(now+dy/h, 0), 1)
		down = dy > 0
		f.Jump(to)
		folded.Set(to >= 1)
		if to == 0 || to == 1 {
			return (to - now) * h
		}
		return dy
	}
	// settle has it go the rest of the way in wait, unless it is moved on
	// before.
	settle := func(wait time.Duration) {
		now := f.Peek()
		if now <= 0 || now >= 1 {
			return
		}
		a := motion
		a.Delay = wait
		if down && now > enough || !down && now > 1-enough {
			f.Animate(1, a)
		} else {
			f.Animate(0, a)
		}
	}
	wheel := func(ev ui.ScrollEvent) bool {
		if ev.Mods != 0 || abs32(ev.DX) > abs32(ev.DY) || !can(ev.DY) {
			return false
		}
		if !ev.Precise {
			to := float32(0)
			if ev.DY > 0 {
				to = 1
			}
			if f.Target() == to && abs32(to-f.Peek()) < .1 {
				return false // all but there: the next notch is the body's
			}
			down = ev.DY > 0
			fold(down)
			return true
		}
		if left := ev.DY - by(ev.DY); left != 0 {
			// Past the title's end: the body goes the rest.
			sc := u.routes.dsc.Peek()
			sc.ScrollTo(ui.Untrack(sc.X), ui.Untrack(sc.Y)+left)
		}
		settle(rest)
		return true
	}
	pan := func(ev ui.PanEvent) float32 {
		took := by(ev.DY)
		switch { // a finger still down may go on
		case ev.End:
			settle(0)
		case ev.Momentum && took != 0:
			settle(rest)
		}
		return took
	}
	return headFold{f, folded, wheel, pan}
}

// detailTab is one of the detail's two tabs, underlined while chosen.
// count, if given, follows the group.
func (u *UI) detailTab(p *pal, key, label string, count func() string) {
	on := func() bool { return u.cellTab().Get() == key }
	b := ui.ButtonBase().Key("tab:"+key).Group().Style(style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Baseline), style.Padding(4, 0, 6, 0),
		style.BorderColor(style.RGBA(0, 0, 0, 0)), style.BorderWidth(0, 0, 2, 0), style.When(on, style.BorderColor(p.ink))).Label(label)
	b.FocusStart(on)
	b.OnClick(func() {
		if u.cellTab().Peek() == key && key == "rules" { // the chosen tab again: back to its list
			u.popService()
		}
		u.cellTab().Set(key)
	}).Children(func() {
		p.word(label).Style(style.FontSize(textBody), style.FontWeight(500), style.TextColor(p.mute), style.NoWrap(true),
			style.When(on, style.TextColor(p.ink), style.FontWeight(600)))
		if count != nil {
			ui.Show(func() bool { return count() != "" }, func() {
				ui.Text(count).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true))
			})
		}
	})
}

// lockPill is the exit lock of the detail's header: chosen while the group
// is locked, the first lock said before it is put on (setLocked).
func (u *UI) lockPill(p *pal, rid string) {
	on := func() bool { return u.shownSettings().Routing.Locked(rid) }
	says := func() (string, string) {
		if w, say := lockNow(u.route(rid)); on() && w != "" { // refusing, or not holding: said, not only hinted
			return w, say
		}
		return "", ""
	}
	word := func() string {
		if w, _ := says(); w != "" {
			return w
		}
		if on() {
			return i18n.T("已锁定出口", "Exit locked")
		}
		return i18n.T("出口锁定", "Exit lock")
	}
	col := func() style.Color {
		switch w, _ := says(); {
		case w != "":
			return p.signal
		case on():
			return p.ink
		}
		return p.ink2
	}
	tip := func() string {
		if _, say := says(); say != "" {
			return say
		}
		return lockSay()
	}
	// The size and corners of 删除分组 beside it (btn): one row, one kind of button.
	b := ui.ButtonBase().Key("lock").Label(i18n.T("出口锁定", "Exit lock")).Tooltip(tip).Role(ui.RoleCheckBox).Checked(on)
	ctlFrame(b, p, ctlPlain, ctlS)
	b.Style(style.Gap(5), style.When(on, style.Background(p.ink.Alpha(.07))), style.BorderColor(func() style.Color {
		if on() {
			return col()
		}
		return p.hair
	}))
	b.OnClick(func() { u.setLocked(rid, !ui.Untrack(on)) }).Children(func() {
		ui.Icon(lockIcon).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(col))
		ctlWord(p, word, col, 600)
	})
}

// policyTypes are the strategies group rid can take, as one choice: the
// node strategies, the default route's way (but for the default route
// itself), then no node at all. Refusing is not among them: only 拦截
// refuses, and it has no choice.
func policyTypes(rid string) [][2]string {
	out := [][2]string{
		{routes.ModeAuto, i18n.T("自动最快", "Fastest")},
		{routes.ModeFixed, i18n.T("选定节点", "Chosen node")},
		{routes.ModeOrder, i18n.T("顺序选择", "In order")},
	}
	if routes.CanFollow(rid) {
		out = append(out, [2]string{"follow", followWord()})
	}
	return append(out, [2]string{"direct", i18n.T("直接连接", "Direct")})
}

// policyType is group rid's choice among policyTypes. Read in a binding,
// it follows the group's policy and its lock.
func (u *UI) policyType(rid string) string {
	q := u.policy(rid)
	switch {
	case q.Direct:
		return "direct"
	case u.following(rid):
		return "follow"
	}
	return q.Mode
}

// following says whether group rid leaves by the default route's way now
// (routes.Route.Follows), as the settings shown say.
func (u *UI) following(rid string) bool {
	q := u.policy(rid)
	return q.Follow && !q.Direct && routes.CanFollow(rid) && !u.shownSettings().Routing.Locked(rid)
}

// policySay is what strategy key does, in a line: under its name in the
// menu, and beside it once chosen.
func policySay(key string) string {
	switch key {
	case routes.ModeAuto:
		return i18n.T("用延迟最低的节点，变慢或不通时自动换", "Uses the fastest node, and changes when it slows down or fails")
	case routes.ModeFixed:
		return i18n.T("一直用你选的节点，不通时也不换", "Stays on the node you choose, even when it fails")
	case routes.ModeOrder:
		return i18n.T("按你排的顺序，用第一个能连上的", "Uses the first node in your order that answers")
	case "follow":
		return i18n.T("和「其他流量」走同一个出口", "Leaves the way Other does")
	case "direct":
		return i18n.T("用本机网络，不经过节点", "Uses this machine's network, through no node")
	}
	return ""
}

// policyPick chooses group rid's strategy, direct among them: a menu, not
// segments, as each option changes everything under it and needs a line to
// say what it does. It follows the group's policy and its lock.
func (u *UI) policyPick(p *pal, rid string) {
	types := policyTypes(rid)
	cur := func() string { return u.policyType(rid) }
	locked := func() bool { return u.shownSettings().Routing.Locked(rid) }
	// A locked group never goes direct or follows: its lock comes off first.
	barred := func(key string) bool { return (key == "direct" || key == "follow") && cur() != key && locked() }
	lockedSay := i18n.T("已锁定出口，先关掉出口锁定", "The exit is locked; turn the lock off first")
	name := func() string {
		c := cur()
		for _, t := range types {
			if t[0] == c {
				return t[1]
			}
		}
		return ""
	}
	if ui.Untrack(onPhone) {
		title := i18n.T("节点策略", "Strategy")
		labels := make([]string, len(types))
		for i, t := range types {
			labels[i] = t[1]
		}
		ui.Row().Key("policy").Style(style.Gap(space2), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(phoneTextBody), style.FontWeight(500), style.TextColor(p.ink), style.NoWrap(true), style.Grow(1))
			phoneChoice(p, "policy-pick:"+rid, title, labels, func() int {
				return slices.IndexFunc(types, func(t [2]string) bool { return t[0] == cur() })
			}, func(i int) {
				if ui.Untrack(func() bool { return barred(types[i][0]) }) {
					u.setToast(lockedSay)
					return
				}
				u.setPolicyType(rid, types[i][0])
			})
		})
		return
	}
	hangs(ui.Row(), p, true, false).Key("policy").Style(style.Gap(space3), style.Align(style.Center)).Children(func() {
		b := selectBtn(p, name, ctlM, false).Key("policy-menu").Style(style.NoShrink(true), style.MinWidth(112))
		b.Menu(func(m *ui.Menu) {
			now := ui.Untrack(cur)
			for _, t := range types {
				key := t[0]
				if key == "follow" || key == "direct" && !routes.CanFollow(rid) {
					m.Separator() // below it, the ways that choose no node here
				}
				it := m.Item(t[1]).Subtitle(policySay(key)).Radio(key == now)
				if ui.Untrack(func() bool { return barred(key) }) {
					it.Disabled(true).Tooltip(lockedSay)
				}
				it.OnClick(func() { u.setPolicyType(rid, key) })
			}
		})
		ui.Text(func() string { return policySay(cur()) }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.Basis(0), style.MinWidth(0))
	})
}

// setPolicyType gives group rid the strategy key: a node strategy, which
// brings a group that goes direct or follows back to its own node,
// "follow" or "direct".
func (u *UI) setPolicyType(rid, key string) {
	q := u.policyNow(rid)
	follows := ui.Untrack(func() bool { return u.following(rid) })
	switch {
	case key == "direct":
		if !q.Direct {
			u.setExitDirect(rid, true)
		}
	case key == "follow":
		if !follows {
			u.setFollow(rid)
		}
	case !q.Direct && !follows:
		u.setStrategy(rid, key)
	case q.Mode == key: // back to the node strategy it kept
		u.setExitDirect(rid, false)
	default:
		cur := u.routeNow(rid).Node
		u.clearNodeFilter()
		if key != routes.ModeOrder {
			u.undraftMode(rid) // another strategy than the one its draft switches to
		}
		u.changeRouting(func(s *settings.Settings) {
			s.Routing.ChangePolicy(rid, func(q *routes.Policy) { q.Direct, q.Follow = false, false })
			s.Routing.SetStrategy(rid, key, cur)
		}, func() { u.app.closeRoute(rid) })
	}
}

// quicSay is what 拦下 QUIC does, in a line.
func quicSay() string {
	return i18n.T("这个路由组的 QUIC（UDP 443）改用 TCP 走节点；部分语音、实时功能可能受影响", "This group's QUIC (UDP 443) falls back to TCP through the node; some voice and real-time features may be affected")
}

// quicApplies says whether 拦下 QUIC means anything for group rid as the
// settings shown have it (routes.Route.BlocksQUIC): while it goes by a
// node, its own or the default route's. Going direct, or following a
// default route that goes direct, it is hidden and kept. 直连 and 拦截
// have no strategy tab to show it in, and an imported config's groups
// another one (groupPolicyTabOn).
func (u *UI) quicApplies(rid string) bool {
	if !routes.ChoosesExit(rid) || u.policy(rid).Direct {
		return false
	}
	return !u.following(rid) || !u.policy(routes.Default).Direct
}

// quicOpt is 拦下 QUIC of group rid: a switch, with what it does beside
// it. On a phone the whole row is the switch, as its settings' rows are.
func (u *UI) quicOpt(p *pal, rid string) {
	on := func() bool { return u.policy(rid).BlockQUIC }
	title := i18n.T("拦下 QUIC", "Block QUIC")
	if ui.Untrack(onPhone) {
		pos := ui.AnimateTo(func() float32 {
			if on() {
				return 1
			}
			return 0
		}, motionShort)
		b := ui.ButtonBase().Key("quic").Style(style.Direction(style.Horizontal), style.Width(style.Fill), style.Gap(space3), style.Align(style.Center)).
			Role(ui.RoleSwitch).Label(title).Checked(on)
		b.OnClick(func() { u.setBlockQUIC(rid, !ui.Untrack(on)) }).Children(func() {
			ui.Column().Style(style.Gap(2), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				ui.Text(title).Style(style.FontSize(phoneTextBody), style.FontWeight(500), style.TextColor(p.ink), style.NoWrap(true))
				ui.Text(quicSay()).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute))
			})
			phoneSwitchMark(p, pos.Get, false)
		})
		return
	}
	ui.Row().Key("quic").Style(style.Gap(space3), style.Align(style.Center)).Children(func() {
		appSwitch(p, on, func(v bool) { u.setBlockQUIC(rid, v) }).Key("quic-switch").Label(title).Style(style.NoShrink(true))
		ui.Column().Style(style.Gap(1), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.Text(title).Style(style.FontSize(textBody), style.FontWeight(500), style.TextColor(p.ink), style.NoWrap(true))
			ui.Text(quicSay()).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(2), style.Ellipsis("…"))
		})
	})
}

// setBlockQUIC turns 拦下 QUIC of group rid on or off, and closes its
// connections, so that QUIC already open falls back to TCP at once.
func (u *UI) setBlockQUIC(rid string, on bool) {
	u.changeRouting(func(s *settings.Settings) { s.Routing.SetBlockQUIC(rid, on) }, func() { u.app.closeRoute(rid) })
}

// detailNote is a line of the detail on a quiet fill.
func detailNote(p *pal, text string) ui.Element {
	if flat(p) { // told by its color
		return ui.Text(text).Style(style.FontSize(textBody), style.TextColor(p.mute))
	}
	return ui.Text(text).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.Padding(9, 12), style.Radius(p.r(radiusBox)), style.Background(p.hair2))
}

// groupPolicyTab is the detail's 当前分组的代理策略: the strategy, then the
// nodes it chooses among, made anew as the group goes direct or back.
func (u *UI) groupPolicyTab(p *pal, r RouteView, w float32) {
	u.groupPolicyTabOn(p, r, w, "home")
}

func (u *UI) groupPolicyTabOn(p *pal, r RouteView, w float32, seePage string) {
	rid := r.ID
	if im := u.snap.Peek().Imported; im != nil {
		// The config's kind is the strategy: its members can be changed.
		if g, ok := u.importedGroupNow(r); ok {
			ui.Column().Style(style.NoShrink(true), style.Padding(12, paneX, 0, paneX)).Children(func() {
				detailNote(p, fmt.Sprintf(i18n.T("这个分组来自导入的配置「%s」，类型是%s。策略在配置文件里改；下面可以换成员节点。", "This group is from the imported config %s, of kind %s. Its strategy is changed in the config; its members can be changed below."), im.Name, groupKindWord(g.Kind)))
			})
		}
		u.groupPicker(p, r)
		return
	}
	if im := u.snap.Peek().Below; im != nil && rid == routes.Default {
		ui.Column().Style(style.NoShrink(true), style.Padding(12, paneX, 0, paneX)).Children(func() {
			detailNote(p, fmt.Sprintf(i18n.T("你的规则都没命中的流量，按「%s」自带的规则分流。下面是它的规则也没命中时用的组，可以换成员节点；它的其他组在列表里。", "What none of your rules matched goes by the rules of %s. Below is the group for what those leave too, whose members can be changed; its other groups are in the list."), im.Name))
		})
		u.groupPicker(p, r)
		return
	}
	if !routes.ChoosesExit(rid) {
		u.detailScroll(ui.ScrollView().Key("pol:"+rid).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(14, paneX))).Children(func() {
			if r.Reject {
				detailNote(p, i18n.T("命中这里规则的连接会被拒绝，不经过节点，所以没有节点策略。", "Connections matching the rules here are refused, with no node, so there's no node strategy."))
			} else {
				detailNote(p, i18n.T("这里的流量直接连接，不经过节点，所以没有节点策略。", "Traffic here connects directly, with no node, so there's no node strategy."))
			}
		})
		return
	}
	// Going direct or the default route's way, the group chooses no node.
	direct := func() bool { return u.policy(rid).Direct || u.following(rid) }
	lead := func() {
		// The strategy, then (going by a node) its filters right under it:
		// one group, space2 apart.
		ui.Column().Key("lead").Style(style.Gap(space3), style.Padding(space4, paneX, space2, paneX)).Children(func() {
			u.policyPick(p, rid)
			ui.Show(direct, func() {
				text := func() string {
					if u.following(rid) {
						return i18n.T("这个路由组的流量和「其他流量」走同一个出口：那边换节点或改成直接连接，这里跟着变。节点策略会保留，切回后和原来一样。", "This group's traffic goes the way Other goes: when Other changes node or goes direct, so does this. Its node strategy is kept, and is as it was once you switch back.")
					}
					t := i18n.T("没命中规则的网站会用本机网络访问。当前网络打不开的网站，需要加规则送到走节点的路由组。", "Sites no rule matches use this machine's network. A site that won't open on it needs a rule sending it to a route group with a node.")
					if rid != routes.Default {
						t = i18n.T("这个路由组的流量用本机网络访问，不经过节点。节点策略会保留，换回选节点的策略后和原来一样。", "This group's traffic uses this machine's network, with no node. Its node strategy is kept, and is as it was once you switch back to a node.")
					}
					if u.snap.Get().Mode == "global" {
						t += i18n.T("现在是全局模式，所有流量仍走节点，回到规则模式后生效。", " Global mode sends everything through a node, so this applies once you're back in rule mode.")
					}
					return t
				}
				ui.Text(text).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.Padding(9, 12), style.Radius(p.r(radiusBox)), style.Background(p.hair2))
			})
			ui.Show(func() bool { return u.quicApplies(rid) }, func() { u.quicOpt(p, rid) })
		})
	}
	ui.Show(direct, func() {
		u.detailScroll(ui.ScrollView().Key("pol:"+rid).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(0, 0, space2, 0))).Children(lead)
	}, func() {
		u.nodePicker(p, rid, w, lead, seePage)
	})
	// A phone's is under the nodes, where the thumb is; a desktop's is at the
	// tabs' end (draftActions). Both stay as the nodes scroll.
	if ui.Untrack(onPhone) {
		u.draftBar(p, rid)
	}
}

// groupRulesTab is the detail's 分组规则: the group's services, each going
// on to its own page (servicePage) with a way back, as 路由组 edits them,
// or the imported config's rules, which only it changes. group is the
// group as the tab is made, found whether there is one.
func (u *UI) groupRulesTab(p *pal, r RouteView, group routes.Route, found bool) {
	st := &u.routes
	if im := u.snap.Peek().Imported; im != nil {
		u.detailScroll(ui.ScrollView().Key("rules:"+r.ID).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(14, paneX), style.Gap(8))).Children(func() {
			detailNote(p, fmt.Sprintf(i18n.T("按「%s」自带的规则分流，共 %d 条 · 只读，在配置文件里修改。", "Routed by the rules %s comes with, %d of them · read-only, changed in the config."), im.Name, im.Rules))
			if g, ok := u.importedGroupNow(r); ok {
				what := i18n.T("没有规则直接指向这里", "No rule points here directly")
				if g.Rules > 0 {
					what = fmt.Sprintf(i18n.T("其中 %d 条规则指向「%s」", "%d of them point to %s"), g.Rules, g.Name)
				}
				ui.Text(what).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Padding(0, 2))
			}
		})
		return
	}
	if !found {
		return
	}
	rid := group.ID
	// The service shown, if it is this group's.
	open := func() string {
		id := st.svc.Get()
		if g, ok := groupOf(u.built(), rid); ok && id != "" && slices.ContainsFunc(g.Services, func(s routes.Service) bool { return s.ID == id }) {
			return id
		}
		return ""
	}
	// A stack, as iOS's navigation: a service's page slides in over the
	// list from the right edge, whole, the list going a third of the way
	// off to the left under it and dimming; going back, the reverse. One
	// spring moves both, so that a page turned back on its way goes on
	// from where it shows, as fast. stacked is the page, kept while it
	// slides back off.
	pos := ui.AnimateTo(func() float32 {
		if open() != "" {
			return 1
		}
		return 0
	}, stackMove)
	stacked := ui.NewSignal(ui.Untrack(open))
	ui.Watch(open, func(id, _ string) {
		if id != "" {
			stacked.Set(id)
		}
	})
	ui.Watch(func() bool { return open() == "" && pos.Settled() }, func(back, _ bool) {
		if back {
			stacked.Set("")
		}
	})
	stack := ui.Column().Key("rules-stack:"+r.ID).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Overflow(style.Clip))
	stackSize := stack.Size()
	width := func() float32 {
		if w := stackSize.Get().Width; w > 0 {
			return w
		}
		return 560
	}
	stack.Children(func() {
		// 我添加的 keeps its place while the group shows, as in 路由组.
		mineUp := hasMine(group)
		var listSc *ui.ScrollState
		// Not there under a page fully in: it is made anew as one slides
		// off it.
		ui.Show(func() bool { return open() == "" || pos.Get() < 1 }, func() {
			l := ui.Column().Key("stack-list").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
				ui.LivePose(func() style.Transform { return style.Transform{X: -width() * stackPeek * pos.Get()} })).
				IgnoreInput(func() bool { return pos.Get() > 0 })
			l.Children(func() {
				var sc ui.Element
				sc, listSc = u.detailScrollState(ui.ScrollView().Key("rules:"+r.ID).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(12, paneX, 18, paneX)))
				sc.Children(func() { u.groupServices(p, u.builtNow(), group, mineUp) })
				// Under the page coming over it.
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
					style.Background(func() style.Color { return style.RGBA(0, 0, 0, .08*pos.Get()) })).IgnoreInput(true).AccessHidden(true)
			})
		})
		// Back on the list, the header folds by its scroll again.
		ui.Watch(open, func(id, _ string) {
			if id == "" && listSc != nil {
				st.dsc.Set(listSc)
			}
		})
		ui.DynamicOn(stacked.Get, func(id string) {
			s, ok := serviceOf(u.builtNow(), id)
			if !ok {
				return
			}
			gone := func() bool { return open() == "" }
			pg := ui.Column().Key("stack-page:"+id).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.ZIndex(1), style.Background(p.sheet),
				ui.LivePose(func() style.Transform { return style.Transform{X: width() * (1 - pos.Get())} }),
				style.When(func() bool { return pos.Get() < 1 }, style.Shadow(style.BoxShadow{X: -4, Blur: 16, Color: style.RGBA(0, 0, 0, .12)}))).
				IgnoreInput(gone).AccessHidden(gone)
			pg.Children(func() { u.servicePage(p, s) })
		})
	})
}

// stackMove is how 分组规则's stack moves: a spring without bounce, as
// UIKit's push, quick to start and settling softly. 500 ms dragged: the
// last of its way read as a page still creeping in.
var stackMove = ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond}}

// stackPeek is how far the list goes off to the left under a page, of its
// width, as UIKit's parallax.
const stackPeek = .3

// pushService goes on from 分组规则's list to service id's page.
func (u *UI) pushService(id string) {
	u.routes.svc.Set(id)
	u.clearRuleDraft()
}

// popService goes back from a service's page to 分组规则's list.
func (u *UI) popService() {
	st := &u.routes
	if st.svc.Peek() == "" {
		return
	}
	st.svc.Set("")
	u.clearRuleDraft()
}

// servicePage is service s on a page of its own, gone on to from
// 分组规则's list: a way back to it, the service's name, and its editor.
func (u *UI) servicePage(p *pal, s routes.Service) {
	page := ui.Column().Key("svc:"+s.ID).Style(style.Grow(1), style.Basis(0), style.MinHeight(0))
	page.Children(func() {
		ui.Row().Key("svc-head").Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Padding(space2, paneX, space2, space4), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
			back := ui.ButtonBase().Key("back").Label(i18n.T("返回规则", "Back to group rules")).Tooltip(i18n.T("返回规则 · Esc", "Back to group rules · Esc"))
			col := ctlFrame(back, p, ctlQuiet, ctlS)
			back.Style(style.Padding(0, 10, 0, 8))
			back.OnClick(u.popService).Children(func() {
				pageChevron(ui.Untrack(col), true)
				ctlWord(p, i18n.T("规则", "Rules"), col, 500).Style(ctlQuietWord(p))
			})
			ui.Text("/").Style(style.FontSize(textMeta), style.TextColor(p.faint), style.NoShrink(true))
			sourceMark(p.mute, s, 15).Style(style.Margin(0, 0, 0, 2))
			title := func() string {
				sv, ok := serviceOf(u.built(), s.ID)
				if !ok {
					sv = s
				}
				return routes.ServiceTitle(sv)
			}
			ui.Text(title).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Spacer()
			svcKey := func() string {
				sv, ok := serviceOf(u.built(), s.ID)
				if !ok {
					return ""
				}
				return fmt.Sprintf("%s\x00%s\x00%v\x00%v\x00%v\x00%v\x00%s\x00%s\x00%s", sv.ID, sv.Name, sv.Off || sv.Aside, sv.Builtin, sv.Changed, sv.Mine, sv.Source, sv.Group, sv.Pack)
			}
			ui.DynamicOn(svcKey, func(key string) {
				if key == "" {
					return
				}
				sv, ok := serviceOf(u.builtNow(), s.ID)
				if !ok {
					return
				}
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					u.serviceToggle(p, sv)
					u.serviceMore(p, sv)
				})
			})
		})
		u.detailScroll(ui.ScrollView().Key("svc-body:"+s.ID).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(10, paneX, 18, paneX))).Children(func() {
			u.serviceEditor(p, s)
		})
	})
}

// pageChevron is the arrow of a way on to a page (a service's row) or, back,
// of the way back from it: activity's chevronRight, with a way back.
func pageChevron(col style.Color, back bool) {
	w := float32(1.3)
	if back {
		w = 1.4
	}
	ui.Box().Style(style.Width(6), style.Height(10), style.NoShrink(true)).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		near, far := r.X+1, r.X+r.W-1
		if back {
			near, far = far, near
		}
		var path ui.Path
		path.MoveTo(near, r.Y+1).LineTo(far, r.Y+r.H/2).LineTo(near, r.Y+r.H-1).Cap(ui.RoundCap)
		pt.StrokePath(&path, w, col)
	})
}

// scopePill is one of the node list's filters, a chip in its filter box
// as 活动's conditions are: what it is, muted, what is chosen, and a
// chevron opening build.
func scopePill(p *pal, key, label, value string, build func(m *ui.Menu)) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Direction(style.Horizontal), style.Gap(5), style.Padding(2, 7, 2, 8), style.Radius(p.r(radiusInner)), style.Background(p.hair2), style.BorderWidth(1), style.BorderColor(p.hair), style.Align(style.Center), style.NoShrink(true)).
		Label(label + " " + value)
	b.Children(func() {
		p.word(label).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
		p.word(value).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
		chevron(p.mute, false)
	})
	b.Menu(func(m *ui.Menu) {
		m.MaxWidth(320)
		build(m)
	})
	return b
}

// pickedWord is a dropdown's label for the picks of a list of n: 全部 for
// none, their names for one or two, how many for more.
func pickedWord(picks []string, name func(string) string, all, many string) string {
	switch {
	case len(picks) == 0:
		return all
	case len(picks) <= 2:
		names := make([]string, len(picks))
		for i, s := range picks {
			names[i] = name(s)
		}
		return strings.Join(names, i18n.T("、", ", "))
	}
	return fmt.Sprintf(many, len(picks))
}

// regionMenu is 自动最快's 地区: the regions to pick the fastest in, each
// with how many of its nodes the sources leave, the common ones first.
func (u *UI) regionMenu(p *pal, rid string, q routes.Policy) scopeField {
	inRange := func(r string) int {
		n := 0
		for _, v := range u.snap.Peek().Nodes {
			if v.Where.Place != nil && v.Where.Place.Country == r && q.FromProvider(v.Provider) {
				n++
			}
		}
		return n
	}
	label := pickedWord(q.Regions, func(s string) string { return s }, i18n.T("全部", "All"), i18n.T("%d 个", "%d"))
	return scopeField{key: "regions-menu", label: i18n.T("地区", "Where"), value: label, set: len(q.Regions) > 0,
		reset: func() { u.draftPolicy(rid, func(q *routes.Policy) { q.Regions = nil }) },
		build: func(m *ui.Menu) {
			// Read as the menu opens: the common list may have been edited
			// since the field was made.
			common, rest := regionLists(ui.Untrack(u.shownSettings).CommonRegions, q.Regions, regionCounts(u.snap.Peek().Nodes))
			m.Item(i18n.T("全部地区", "All regions")).ID("all").Radio(len(q.Regions) == 0).OnClick(func() {
				u.draftPolicy(rid, func(q *routes.Policy) { q.Regions = nil })
			})
			item := func(r string) {
				m.Item(regionMenuLabel(r)).ID("r:" + r).Checked(slices.Contains(q.Regions, r)).Trailing(fmt.Sprint(inRange(r))).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) { q.Regions = toggled(q.Regions, r) })
				})
			}
			for i, group := range [][]string{common, rest} {
				if len(group) > 0 && (i == 0 || len(common) > 0) {
					m.Separator()
				}
				for _, r := range group {
					item(r)
				}
			}
			m.Separator()
			m.Item(i18n.T("调整常用地区…", "Edit common regions…")).ID("edit").OnClick(func() {
				u.cellRegionsEdit().Set(true)
			})
		}}
}

// providerMenu is 自动最快's 来源: the providers whose nodes it picks from,
// each with how many of its nodes the regions leave.
func (u *UI) providerMenu(p *pal, rid string, q routes.Policy) scopeField {
	inRange := func(id string) int {
		n := 0
		for _, v := range u.snap.Peek().Nodes {
			if v.Provider == id && (len(q.Regions) == 0 || v.Where.Place != nil && slices.Contains(q.Regions, v.Where.Place.Country)) {
				n++
			}
		}
		return n
	}
	provLabel := func(id string) string {
		if name := ui.Untrack(func() string { return u.providerName(id) }); name != "" {
			return name
		}
		return i18n.T("已删除的来源", "Removed source")
	}
	label := pickedWord(q.Providers, provLabel, i18n.T("全部", "All"), i18n.T("%d 个", "%d"))
	if q.ExceptProviders && len(q.Providers) > 0 {
		label = fmt.Sprintf(i18n.T("除了 %s", "All but %s"), label)
	}
	return scopeField{key: "providers-menu", label: i18n.T("来源", "From"), value: label, set: len(q.Providers) > 0,
		reset: func() { u.draftPolicy(rid, func(q *routes.Policy) { q.Providers, q.ExceptProviders = nil, false }) },
		build: func(m *ui.Menu) {
			m.Item(i18n.T("全部来源", "All sources")).ID("all").Radio(len(q.Providers) == 0).OnClick(func() {
				u.draftPolicy(rid, func(q *routes.Policy) { q.Providers, q.ExceptProviders = nil, false })
			})
			m.Separator()
			listed := map[string]bool{}
			for _, pv := range u.snap.Peek().Providers {
				if !pv.Enabled {
					continue
				}
				id := pv.ID
				listed[id] = true
				m.Item(pv.Name).ID("p:" + id).Checked(slices.Contains(q.Providers, id)).Trailing(fmt.Sprint(inRange(id))).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) {
						if q.Providers = toggled(q.Providers, id); len(q.Providers) == 0 {
							q.ExceptProviders = false // 全部 again, which starts over at 只用
						}
					})
				})
			}
			for _, id := range q.Providers {
				if listed[id] {
					continue
				}
				pid := id
				m.Item(provLabel(pid)).ID("p:" + pid).Checked(true).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) {
						if q.Providers = toggled(q.Providers, pid); len(q.Providers) == 0 {
							q.ExceptProviders = false
						}
					})
				})
			}
			// What the picked ones are: the only ones used, or the ones left
			// out (a provider added later is then used too).
			if len(q.Providers) > 0 {
				m.Separator()
				m.Item(i18n.T("只用所选", "Only these")).ID("only").Radio(!q.ExceptProviders).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) { q.ExceptProviders = false })
				})
				m.Item(i18n.T("排除所选", "All but these")).ID("except").Radio(q.ExceptProviders).OnClick(func() {
					u.draftPolicy(rid, func(q *routes.Policy) { q.ExceptProviders = true })
				})
			}
		}}
}
