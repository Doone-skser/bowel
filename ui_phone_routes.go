package main

// 手机上的路由组：设置 → 路由组推进来的列表（/settings/routes），一行一个
// 路由组，点了推进它的详情（/settings/routes/{id}，就是桌面右边那一栏）。
// 按住每行左边的手柄拖动排顺序，和桌面一样；底部「调整顺序」打开后每行
// 出现 ↑ ↓，按一下移一格，给读屏和键盘用。桌面宽度下不画这里的东西。设计稿：prototype/mobile-v2.html 的
// subContent('routes')。

import (
	"cmp"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

func init() {
	phonePage("/settings/routes", func(u *UI, p *pal, r *ui.Route) {
		r.Title(i18n.T("路由组", "Route groups"))
		u.routesPhoneList(p)
	})
	phonePage("/settings/routes/{id}", func(u *UI, p *pal, r *ui.Route) {
		id, err := url.PathUnescape(r.Param("id"))
		if err != nil {
			id = r.Param("id")
		}
		r.Title(func() string { return u.routesPhoneTitle(id) })
		// Each time it shows, back from a page over it too: its group is
		// the one open, as it changes only when another was.
		ui.Watch(func() bool { return u.phoneShown(r) }, func(shown, _ bool) {
			if shown && u.home.sub.Peek() != id {
				u.openGroup(id)
			}
		})
		u.routesPhoneDetail(p, id)
	})
}

// routesPhoneOpen 打开路由组 rid 的详情页。
func (u *UI) routesPhoneOpen(rid string) {
	u.home.sub.Set("") // as openRoutes: the group opens afresh
	u.openGroup(rid)
	u.phonePush("/home/group/" + url.PathEscape(rid)) // the shell's page of it (ui_phone_home.go)
}

// routesPhoneList 是路由组的列表：从上往下匹配的说明，开发者网络，一行一个
// 路由组（颜色、名字、出口、延迟），其他流量在最后；底部是调整顺序和新建。
// 调整顺序是这一页自己的：再推进来时不在调整。
func (u *UI) routesPhoneList(p *pal) {
	sorting := ui.NewSignal(false)
	imported := func() bool { return u.snap.Get().Imported != nil }
	sortingNow := func() bool { return sorting.Get() && !imported() }
	rest := func() []RouteView {
		rest, _, _ := u.matchOrder()
		return rest
	}
	ui.Column().Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
		ui.ScrollView().Key("phone-routes").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(0, 0, space4, 0)).Children(func() {
			ui.Column().Style(style.Padding(0, phoneX)).Children(func() { u.routesTop(p, false) })
			ui.Text(func() string {
				switch {
				case imported():
					return i18n.T("用的是这份配置自己的路由组，从上往下匹配。", "This config's own route groups are in use, tried top down.")
				case sortingNow():
					return i18n.T("按 ↑ ↓ 调整顺序，改动马上生效。其他流量总在最后。", "Press ↑ ↓ to reorder; changes apply at once. Other traffic is always last.")
				}
				return i18n.T("从上到下匹配：第一个有规则能认出这个连接的路由组决定它走哪里。", "Tried from the top down: the first group with a rule that knows a connection decides where it goes.")
			}).Style(style.FontSize(phoneTextMeta), style.LineHeight(leadText), style.TextColor(p.mute), style.Padding(space2, phoneX, space2, phoneX))
			ui.Show(func() bool { return !imported() && !sortingNow() }, func() {
				ui.Column().Style(style.Padding(0, space2)).Children(func() { u.devItem(p) })
			})
			ui.For(rest, func(r RouteView) string { return r.ID }, func(r RouteView) {
				rid := r.ID
				ui.Column().Children(func() {
					ui.Show(func() bool { rs := rest(); return len(rs) > 0 && rs[0].ID != rid }, func() { phoneRule(p) })
					ui.DynamicOn(func() bool { return routes.Movable(rid) && !imported() }, func(movable bool) {
						var drag any
						if movable {
							drag = groupDrag(rid)
						}
						phoneSorts(p, "sorts:"+rid, drag, func(b ui.Element) func() { return u.sortsGroup(p, b, rid) }, func() {
							if !sorting.Peek() {
								u.routesPhoneOpen(rid)
							}
						}, func() { u.routesPhoneRow(p, rid, sortingNow) })
					})
				})
			})
			ui.DynamicOn(func() string {
				_, other, has := u.matchOrder()
				if !has {
					return ""
				}
				return other.ID
			}, func(other string) {
				if other == "" {
					return
				}
				ui.Column().Style(style.Padding(space2, 0, 0, 0)).Children(func() {
					u.restLine(p, false)
				})
				u.routesPhoneRow(p, other, func() bool { return false })
			})
			ui.Show(func() bool { return !sortingNow() }, func() { u.restoreGroupsPhone(p) })
			inner := func() []GroupView {
				if sortingNow() {
					return nil
				}
				return u.innerGroups()
			}
			ui.Show(func() bool { return len(inner()) > 0 }, func() {
				phoneSec(p, i18n.T("只被其他组使用的组", "Groups only other groups use"))
			})
			ui.For(inner, func(g GroupView) string { return g.Name }, func(g GroupView) {
				name := g.Name
				ui.Column().Children(func() {
					ui.Show(func() bool { gs := inner(); return len(gs) > 0 && gs[0].Name != name }, func() { phoneRule(p) })
					u.routesPhoneInnerRow(p, name)
				})
			})
		})
		ui.Show(func() bool { return !imported() }, func() {
			ui.Row().Key("dock").Style(style.NoShrink(true), style.Gap(space2), style.Padding(space2, phoneX, space2, phoneX), style.BorderColor(p.hair2), style.Background(p.paper), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.DynamicOn(sorting.Get, func(sort bool) {
					label := i18n.T("调整顺序", "Reorder")
					if sort {
						label = i18n.T("完成", "Done")
					}
					phoneBtn(p, label, sort).Key("sort").OnClick(func() { sorting.Set(!sorting.Peek()) })
					ui.Spacer()
					if !sort {
						phoneBtn(p, i18n.T("＋ 新建路由组", "＋ New route group"), false).Key("new-group").OnClick(func() {
							u.newGroupHere()
							u.phonePush("/home/group/" + url.PathEscape(u.home.sub.Peek()))
						})
					}
				})
			})
		})
	})
}

// routeRowFace is what a group's row in the list shows, its row made
// again as it changes.
type routeRowFace struct {
	name, line, delay     string
	exitWord, flag        string
	locked, chevron       bool
	canPick, busy, failed bool
	col, lineCol          style.Color
	exitCol, delayCol     style.Color
	// sorting: ↑ and ↓ in place of the delay, to move it before up or
	// after down ("" where it can't).
	sorting  bool
	up, down string
}

// routeRowFace is group rid's row as the snapshot has it; while sorting,
// with its ↑ and ↓.
func (u *UI) routeRowFace(p *pal, rid string, sorting bool) routeRowFace {
	r := u.route(rid)
	_, lockSays := lockNow(r)
	imported := u.imported()
	var q routes.Policy
	if !imported {
		q = u.policy(rid)
	}
	nodeName := r.Node
	direct := r.Direct
	if !imported && u.over.Get() != nil {
		direct = q.Direct
		if !direct && !u.following(rid) && q.Mode == routes.ModeFixed && q.Fixed != "" {
			nodeName = q.Fixed
		}
	}
	n, ok := u.node(nodeName)
	n = n.On(rid)
	hasNode := ok && !direct && r.Broken == ""
	down := lockSays != "" || r.Broken != "" || hasNode && n.Tested && n.Delay <= 0
	f := routeRowFace{name: r.Name, locked: r.Locked, col: p.routeColor(rid), lineCol: p.mute, exitCol: p.ink, sorting: sorting}
	if down {
		f.col = p.signal
	}
	word := u.exitWord(r)
	if r.Broken != "" && !direct || lockSays != "" {
		f.lineCol = p.signal
	}
	if hasNode {
		word = n.Display
	}
	f.line = word
	if rid != routes.Default {
		f.line += " · " + fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), r.Rules)
	}
	if sorting {
		order := u.shownSettings().Routing.GroupOrder()
		at := slices.Index(order, rid)
		if movable := routes.Movable(rid); movable && at >= 0 {
			if at > 0 && routes.Movable(order[at-1]) {
				f.up = order[at-1]
			}
			if at < len(order)-1 && routes.Movable(order[at+1]) {
				f.down = order[at+1]
			}
		}
		return f
	}
	if imported {
		if g, gok := u.importedGroup(r); gok && g.Selectable {
			f.canPick = true
			f.line = groupKindWord(g.Kind)
			if g.Rules > 0 {
				f.line += " · " + fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), g.Rules)
			}
			f.lineCol = p.mute
			f.busy = u.pending("group:"+g.Name) || u.pending("node:"+rid)
			if hasNode {
				u.see(n.Name, r.Main.URL)
				f.exitWord, f.flag = n.Display, nodeFlag(n)
				f.delay, f.delayCol = fmtDelay(n), delayColor(p, n.Delay, n.Tested)
				f.failed = p.timedOut(n.Delay, n.Tested)
			} else {
				f.exitWord = u.groupNowWord(g)
				f.exitCol = p.ink2
			}
			return f
		}
	} else if routes.ChoosesExit(rid) {
		f.canPick = true
		f.busy = u.pending("node:" + rid)
		strat := modeName(q.Mode)
		switch {
		case direct:
			strat = i18n.T("直接连接", "Direct")
		case u.following(rid):
			strat = followWord()
		}
		if rid != routes.Default {
			f.line = fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), r.Rules) + " · " + strat
		} else {
			f.line = strat
		}
		f.lineCol = p.mute
		switch {
		case direct:
			f.exitWord, f.exitCol = i18n.T("直接连接", "Direct"), p.ink2
		case hasNode:
			u.see(n.Name, r.Main.URL)
			f.exitWord, f.flag = n.Display, nodeFlag(n)
			f.delay, f.delayCol = fmtDelay(n), delayColor(p, n.Delay, n.Tested)
			f.failed = p.timedOut(n.Delay, n.Tested)
		default:
			f.exitWord = word
			if r.Broken != "" && !direct || lockSays != "" {
				f.exitCol = p.signal
			} else {
				f.exitCol = p.ink2
			}
		}
		return f
	}
	f.delay, f.delayCol, f.chevron = "—", p.mute, true
	if hasNode {
		u.see(n.Name, r.Main.URL)
		f.delay, f.delayCol = fmtDelay(n), delayColor(p, n.Delay, n.Tested)
	}
	return f
}

// routesPhoneRow 是列表里的一个路由组；sorting 时右边是 ↑ ↓（够不着的
// 那头变灰）；能选出口的组右边是出口按钮，点它直接弹节点选择，点左边进
// 详情；其余整行点进详情。
func (u *UI) routesPhoneRow(p *pal, rid string, sorting func() bool) {
	ui.DynamicOn(func() routeRowFace { return u.routeRowFace(p, rid, sorting()) }, func(f routeRowFace) {
		if f.canPick {
			ui.Row().Key("route-row:"+rid).Style(style.Width(style.Fill), style.MinHeight(60), style.Align(style.Center), style.Padding(0, phoneX, 0, 0)).Children(func() {
				left := ui.ButtonBase().Key("route:"+rid).Style(style.Direction(style.Horizontal), style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(60),
					style.Padding(space2, space2, space2, phoneX), style.Gap(space3), style.Align(style.Center),
					style.Pressed(style.Background(p.hair2))).
					Label(f.name).OnClick(func() { u.routesPhoneOpen(rid) })
				left.Children(func() {
					swatch(f.col, 10).Style(style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							ui.Text(f.name).Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
							if f.locked {
								lockMark(p, func() RouteView { return u.route(rid) }, 12)
							}
							ui.Text("›").Style(style.FontSize(phoneTextBody), style.TextColor(p.faint), style.NoShrink(true))
						})
						ui.Text(f.line).Style(style.FontSize(phoneTextMeta), style.TextColor(f.lineCol), style.SingleLine(true), style.Ellipsis("…"))
					})
				})
				u.routesPhoneExitBtn(p, "exit:"+rid, f.name, f.exitWord, f.flag, f.delay, f.exitCol, f.delayCol, f.failed, f.busy, func() {
					u.phoneOpenNodePick(rid)
				})
			})
			return
		}
		b := phoneRow(p).Key("route:" + rid).Style(style.Width(style.Fill)).Label(f.name)
		if f.sorting {
			b.Style(style.Padding(space1, space2, space1, phoneX))
		} else {
			// No graying by mode here: the list is where groups are set
			// up, whatever the mode or takeover is now.
			b.OnClick(func() { u.routesPhoneOpen(rid) })
		}
		b.Children(func() {
			swatch(f.col, 10).Style(style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					ui.Text(f.name).Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
					if f.locked {
						lockMark(p, func() RouteView { return u.route(rid) }, 12)
					}
				})
				ui.Text(f.line).Style(style.FontSize(phoneTextMeta), style.TextColor(f.lineCol), style.SingleLine(true), style.Ellipsis("…"))
			})
			if f.sorting {
				u.routesPhoneMove(p, "up:"+rid, "↑", i18n.T("上移", "Move up"), f.up != "", func() { u.routesPhoneMoveTo(rid, f.up) })
				u.routesPhoneMove(p, "down:"+rid, "↓", i18n.T("下移", "Move down"), f.down != "", func() { u.routesPhoneMoveTo(rid, f.down) })
				return
			}
			ui.Text(f.delay).Style(style.FontSize(phoneTextNote), style.FontFeatures("tnum"), style.TextColor(f.delayCol), style.NoWrap(true), style.NoShrink(true))
			phoneChevron(p.faint, false)
		})
	})
}

// routesPhoneInnerRow is an imported config's inner group in routesPhoneList;
// when selectable, its right-side exit pill opens the quick node picker.
func (u *UI) routesPhoneInnerRow(p *pal, name string) {
	type innerFace struct {
		col        style.Color
		kind, word string
		flag       string
		selectable bool
		busy       bool
	}
	ui.DynamicOn(func() innerFace {
		gv, _ := innerGroup(u.innerGroups(), name)
		col := p.hair
		if gv.Route != "" {
			col = p.routeColor(gv.Route)
		}
		f := innerFace{
			col:        col,
			kind:       groupKindWord(gv.Kind),
			word:       u.groupNowWord(gv),
			selectable: gv.Selectable,
			busy:       u.pending("group:" + name),
		}
		if n, ok := u.node(gv.Exit); ok {
			f.flag = nodeFlag(n)
		}
		return f
	}, func(f innerFace) {
		if f.selectable {
			ui.Row().Key("inner-row:"+name).Style(style.Width(style.Fill), style.MinHeight(60), style.Align(style.Center), style.Padding(0, phoneX, 0, 0)).Children(func() {
				left := ui.ButtonBase().Key("inner:"+name).Style(style.Direction(style.Horizontal), style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(60),
					style.Padding(space2, space2, space2, phoneX), style.Gap(space3), style.Align(style.Center),
					style.Pressed(style.Background(p.hair2))).
					Label(name).OnClick(func() { u.routesPhoneOpen("g:" + name) })
				left.Children(func() {
					swatch(f.col, 10).Style(style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							ui.Text(name).Style(style.FontSize(phoneTextRow), style.FontWeight(500), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
							ui.Text("›").Style(style.FontSize(phoneTextBody), style.TextColor(p.faint), style.NoShrink(true))
						})
						ui.Text(f.kind).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
					})
				})
				u.routesPhoneExitBtn(p, "inner-exit:"+name, name, f.word, f.flag, "", p.ink, p.mute, false, f.busy, func() {
					u.phoneOpenNodePick("g:" + name)
				})
			})
			return
		}
		phoneRow(p).Key("inner:" + name).Style(style.Width(style.Fill)).Label(name).OnClick(func() { u.routesPhoneOpen("g:" + name) }).Children(func() {
			swatch(f.col, 10).Style(style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(name).Style(style.FontSize(phoneTextRow), style.FontWeight(500), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"))
				ui.Text(f.kind+" · "+f.word).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
			})
			phoneChevron(p.faint, false)
		})
	})
}

// routesPhoneExitBtn is the tappable exit cell on a group's row in
// routesPhoneList: at least phoneTap (44 DIP) tall, capped so the group's
// name keeps room on narrow screens.
func (u *UI) routesPhoneExitBtn(p *pal, key, groupName, exitWord, flag, delay string, exitCol, delayCol style.Color, failed, busy bool, onClick func()) {
	b := ui.ButtonBase().Key(key).Style(style.Direction(style.Horizontal), style.MinHeight(phoneTap), style.MaxWidth(176), style.NoShrink(true),
		style.Padding(6, 10, 6, 10), style.Gap(6), style.Align(style.Center),
		style.Radius(p.r(radiusCard)), style.Background(p.hair2), style.BorderWidth(1), style.BorderColor(p.hair),
		style.Pressed(style.Background(p.hair))).
		Label(fmt.Sprintf(i18n.T("换「%s」的节点", "Change %s's node"), groupName)).
		OnClick(onClick)
	b.Children(func() {
		ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Row().Style(style.Gap(4), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				if flag != "" {
					flagBadge(p, flag, 12)
				}
				shimmer(ui.Text(exitWord).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.TextColor(exitCol), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)), busy, p)
			})
			if delay != "" {
				if failed {
					failTag(p, delay, 10.5)
				} else {
					ui.Text(delay).Style(style.FontSize(phoneTextLabel), style.FontFeatures("tnum"), style.TextColor(delayCol), style.NoWrap(true))
				}
			}
		})
		chevron(p.mute, false)
	})
}

// phoneOpenNodePick opens the quick node picker sheet for target (a route
// group id, or "g:<name>" for an imported inner group).
func (u *UI) phoneOpenNodePick(target string) {
	u.phone.nodePickGroup.Set(target)
	u.phone.nodePickOpen.Set(true)
}

// phonePickNode switches route group rid to node ("" for 自动最快),
// bringing a group that went direct back to using a node too.
func (u *UI) phonePickNode(rid, node string) {
	if u.policyNow(rid).Direct {
		u.changeRouting(func(s *settings.Settings) {
			s.Routing.ChangePolicy(rid, func(q *routes.Policy) { q.Direct = false })
			s.Routing.PickNode(rid, node)
		}, func() { u.app.closeRoute(rid) })
		return
	}
	if u.app == nil {
		u.changeRouting(func(s *settings.Settings) { s.Routing.PickNode(rid, node) }, nil)
		return
	}
	u.do(func() error { return u.app.selectNode(rid, node) })
}

// phoneQuickNodeRow is one row in phoneRouteNodeSheet's virtualized list.
type phoneQuickNodeRow struct {
	kind     string // "auto", "node", "member", "empty"
	key      string
	name     string // node or member name passed to selectNode/selectMember
	label    string
	sub      string
	flag     string
	delay    string
	delayMs  int
	tested   bool
	timedOut bool
	chosen   bool // pinned fixed node, Auto active, or selected imported member
	current  bool // currently in use under Auto / Order / Follow
	url      string
}

// phoneRouteNodeSheet is the quick node picker opened from a group's row in
// routesPhoneList: mounted once in phoneView, searchable when long, and
// picking a node applies it and closes the sheet without entering the group.
func (u *UI) phoneRouteNodeSheet(p *pal) {
	c := ui.Current()
	open := u.phone.nodePickOpen
	target := u.phone.nodePickGroup
	query := ui.NewSignal("")

	// Resolve target into either an imported group or a regular route group.
	resolve := func(t string) (title string, imp GroupView, isImp, exists bool) {
		if t == "" {
			return "", GroupView{}, false, false
		}
		if g, ok := innerGroup(u.innerGroups(), t); ok {
			return g.Name, g, true, g.Selectable
		}
		r := u.route(t)
		if r.ID == "" {
			return "", GroupView{}, false, false
		}
		if u.imported() {
			if g, ok := u.importedGroup(r); ok {
				return r.Name, g, true, g.Selectable
			}
			return "", GroupView{}, false, false
		}
		if !routes.ChoosesExit(t) {
			return "", GroupView{}, false, false
		}
		return r.Name, GroupView{}, false, true
	}

	// Close if the target group disappears while open.
	ui.Watch(func() bool {
		if !open.Get() {
			return false
		}
		_, _, _, ok := resolve(target.Get())
		return !ok
	}, func(gone, _ bool) {
		if gone {
			open.Set(false)
		}
	})

	// Reset search each time the sheet opens.
	ui.Watch(open.Get, func(o, _ bool) {
		if o {
			query.Set("")
		}
	})

	rowCount := func(t string) int {
		_, g, isImp, ok := resolve(t)
		if !ok {
			return 0
		}
		if isImp {
			return len(g.Members)
		}
		return 1 + len(u.snap.Get().Nodes)
	}

	at, was := float32(0), false
	detent := func() float32 {
		o := open.Get()
		if o && !was || at == 0 {
			at = ui.Untrack(func() float32 {
				sz, safe := c.Size().Get(), c.SafeArea().Get()
				n := rowCount(target.Peek())
				need := float32(n) * (phoneRowH + 4)
				if n > 6 {
					need += 52 // search field
				}
				d := phoneSheetDetent(p, sz, safe, i18n.T("切换节点", "Switch node"), "", need)
				if n > 6 {
					d = max(d, min(phoneSheetMax(sz.Height, safe.Top), .55))
				}
				return d
			})
		}
		was = o
		return at
	}

	ui.DynamicOn(detent, func(d float32) {
		mobile.Sheet(open, mobile.SheetOptions{Detents: []float32{d}, Background: p.sheet, Label: i18n.T("切换节点", "Switch node")}, func() {
			ui.Column().Key("quick-node-sheet").Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
				// Pinned header: group title + direct link to full strategy & rules.
				ui.Row().Style(style.Padding(4, phoneX, space2, phoneX), style.Gap(space2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					p.wordOf(func() string {
						title, _, _, ok := resolve(target.Get())
						if !ok {
							return i18n.T("切换节点", "Switch node")
						}
						return fmt.Sprintf(i18n.T("换「%s」的节点", "Change %s's node"), title)
					}).Style(style.FontSize(phoneTextHead), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Basis(0), style.MinWidth(0))
					ui.ButtonBase().Key("quick-detail").Style(style.MinHeight(phoneTap), style.Padding(0, space2), style.Margin(-8, -space2, -8, 0), style.Align(style.Center), style.Justify(style.Center), style.Radius(p.r(radiusBox)), style.NoShrink(true),
						style.Pressed(style.Background(p.hair2))).
						Label(i18n.T("策略与规则", "Strategy & rules")).
						OnClick(func() {
							t := target.Peek()
							open.Set(false)
							if t != "" {
								u.routesPhoneOpen(t)
							}
						}).Children(func() {
						ui.Text(i18n.T("策略与规则", "Strategy & rules")+" ›").Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.TextColor(p.accLine()), style.NoWrap(true))
					})
				})

				// Pinned search bar when there are more than 6 choices.
				ui.Show(func() bool { return rowCount(target.Get()) > 6 }, func() {
					ui.Row().Key("quick-search-wrap").Style(style.Padding(0, phoneX, space2, phoneX), style.NoShrink(true)).Children(func() {
						bar := ui.Row().Key("quick-search").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(ctlM), style.Padding(2, 4, 2, 10), style.Gap(6), style.Align(style.Center),
							style.Radius(p.r(ctlR)), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair))
						bar.Children(func() {
							searchGlyph(p.faint)
							ui.TextInputBase(query).Placeholder(i18n.T("搜索节点", "Search nodes")).
								OnKey(func(e ui.KeyEvent) bool {
									if e.Key != ui.KeyEscape || query.Peek() == "" {
										return false
									}
									query.Set("")
									return true
								}).Key("quick-q").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(4, 4), style.FontSize(phoneTextNote), style.TextColor(p.ink)).
								FocusRing(false).Label(i18n.T("搜索节点", "Search nodes"))
							ui.Show(func() bool { return query.Get() != "" }, func() {
								ui.ButtonBase().Key("quick-q-clear").Style(style.MinWidth(32), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
									Label(i18n.T("清除搜索", "Clear the search")).OnClick(func() { query.Set("") }).Children(func() {
									ui.Text("×").Style(style.FontSize(phoneTextBody), style.TextColor(p.mute))
								})
							})
						})
						fieldState(bar, p)
					})
				})

				// Virtualized list of choices.
				rows := ui.NewMemoFunc(func() []phoneQuickNodeRow {
					t := target.Get()
					_, g, isImp, ok := resolve(t)
					if !ok {
						return nil
					}
					qstr := strings.ToLower(strings.TrimSpace(query.Get()))
					if isImp {
						var out []phoneQuickNodeRow
						times := map[string]int{}
						for _, m := range g.Members {
							times[m.Name]++
							n, isNode := u.node(m.Node)
							lbl := display(m.Name)
							flag := ""
							if isNode {
								lbl = n.Display
								flag = nodeFlag(n)
							}
							if qstr != "" && !strings.Contains(strings.ToLower(lbl), qstr) && !strings.Contains(strings.ToLower(m.Name), qstr) {
								continue
							}
							sub := ""
							if m.Group {
								sub = i18n.T("路由组", "Route group")
							}
							out = append(out, phoneQuickNodeRow{
								kind:     "member",
								key:      fmt.Sprintf("m:%s#%d", m.Name, times[m.Name]),
								name:     m.Name,
								label:    lbl,
								sub:      sub,
								flag:     flag,
								delay:    fmtMs(m.Delay, m.Tested),
								delayMs:  m.Delay,
								tested:   m.Tested,
								timedOut: p.timedOut(m.Delay, m.Tested),
								chosen:   g.Now == m.Name,
							})
						}
						if len(out) == 0 {
							return []phoneQuickNodeRow{{kind: "empty", key: "\x00empty"}}
						}
						return out
					}

					s := u.snap.Get()
					r := s.route(t)
					pol := u.policy(t)
					isDirect := pol.Direct
					isFollow := u.following(t)
					isAuto := !isDirect && !isFollow && pol.Mode == routes.ModeAuto
					isFixed := !isDirect && !isFollow && pol.Mode == routes.ModeFixed
					curNode := r.Node
					if u.over.Get() != nil && isFixed && pol.Fixed != "" {
						curNode = pol.Fixed
					}

					var out []phoneQuickNodeRow
					if qstr == "" {
						autoSub := i18n.T("最快 + 故障转移", "Fastest + failover")
						if isAuto && r.Broken == "" {
							if n, nok := u.node(curNode); nok {
								autoSub = fmt.Sprintf(i18n.T("当前：%s", "Now: %s"), n.Display)
							}
						}
						out = append(out, phoneQuickNodeRow{
							kind:   "auto",
							key:    "\x00auto",
							label:  i18n.T("自动最快", "Fastest"),
							sub:    autoSub,
							chosen: isAuto,
						})
					}

					var nodes []NodeView
					for _, n := range s.Nodes {
						nn := n.On(t)
						if qstr != "" && !strings.Contains(strings.ToLower(nn.Display), qstr) && !strings.Contains(strings.ToLower(placeName(nn)), qstr) {
							continue
						}
						nodes = append(nodes, nn)
					}
					nodeRank := func(n NodeView) int {
						switch {
						case n.Tested && n.Delay > 0:
							return 0
						case !n.Tested:
							return 1
						}
						return 2
					}
					slices.SortStableFunc(nodes, func(a, b NodeView) int {
						if c := cmp.Compare(nodeRank(a), nodeRank(b)); c != 0 {
							return c
						}
						return cmp.Compare(a.Delay, b.Delay)
					})
					multiProv := len(s.Providers) > 1
					for _, n := range nodes {
						var parts []string
						if pl := placeName(n); pl != "" && !strings.Contains(n.Display, pl) {
							parts = append(parts, pl)
						}
						if pt := protoShort(n.Type); pt != "" {
							parts = append(parts, pt)
						}
						if multiProv {
							if pn := u.providerName(n.Provider); pn != "" {
								parts = append(parts, pn)
							}
						}
						active := curNode == n.Name && (r.Broken == "" || u.over.Get() != nil) && !isDirect
						out = append(out, phoneQuickNodeRow{
							kind:     "node",
							key:      "n:" + n.Name,
							name:     n.Name,
							label:    n.Display,
							sub:      strings.Join(parts, " · "),
							flag:     nodeFlag(n),
							delay:    fmtDelay(n),
							delayMs:  n.Delay,
							tested:   n.Tested,
							timedOut: p.timedOut(n.Delay, n.Tested),
							chosen:   isFixed && active,
							current:  !isFixed && active,
							url:      r.Main.URL,
						})
					}
					if len(out) == 0 {
						return []phoneQuickNodeRow{{kind: "empty", key: "\x00empty"}}
					}
					return out
				}, func(a, b []phoneQuickNodeRow) bool { return reflect.DeepEqual(a, b) })

				ui.List(rows, func(it phoneQuickNodeRow) string { return it.key }, func(it phoneQuickNodeRow, _ ui.ListRow) {
					switch it.kind {
					case "empty":
						ui.Text(i18n.T("没有符合条件的节点", "No nodes match")).Key("\x00empty").Style(style.FontSize(phoneTextNote), style.TextColor(p.mute), style.Padding(space4, phoneX))
					case "auto":
						phoneRow(p).Key(it.key).Style(style.Width(style.Fill), style.BorderColor(p.hair2), style.BorderWidth(0, 0, 1, 0)).
							Role(ui.RoleRadio).Checked(it.chosen).Label(it.label).
							OnClick(func() {
								t := target.Peek()
								open.Set(false)
								if t != "" && !it.chosen {
									u.phonePickNode(t, "")
								}
							}).Children(func() {
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
								ui.Text(it.label).Style(style.FontSize(phoneTextBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"))
								ui.Text(it.sub).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
							})
							ui.Row().Style(style.Width(18), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
								if it.chosen {
									ui.Text("✓").Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.accLine()))
								}
							})
						})
					case "member":
						phoneRow(p).Key(it.key).Style(style.Width(style.Fill), style.BorderColor(p.hair2), style.BorderWidth(0, 0, 1, 0)).
							Role(ui.RoleRadio).Checked(it.chosen).Label(it.label).
							OnClick(func() {
								t := target.Peek()
								open.Set(false)
								if t == "" || it.chosen || u.app == nil {
									return
								}
								type resolved struct {
									g         GroupView
									isImp, ok bool
								}
								res := ui.Untrack(func() resolved {
									_, g, isImp, ok := resolve(t)
									return resolved{g, isImp, ok}
								})
								if res.ok && res.isImp {
									u.do(func() error { return u.app.selectMember(res.g.Name, it.name) })
								}
							}).Children(func() {
							if it.flag != "" {
								flagBadge(p, it.flag, 14)
							}
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
								fw := style.Weight(500)
								if it.chosen {
									fw = 600
								}
								ui.Text(it.label).Style(style.FontSize(phoneTextBody), style.FontWeight(fw), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"))
								if it.sub != "" {
									ui.Text(it.sub).Style(style.FontSize(phoneTextLabel), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
								}
							})
							if it.timedOut {
								failTag(p, it.delay, phoneTextLabel)
							} else if it.delay != "" {
								ui.Text(it.delay).Style(style.FontSize(phoneTextMeta), style.FontFeatures("tnum"), style.TextColor(delayColor(p, it.delayMs, it.tested)), style.NoWrap(true), style.NoShrink(true))
							}
							ui.Row().Style(style.Width(18), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
								if it.chosen {
									ui.Text("✓").Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.accLine()))
								}
							})
						})
					default: // "node"
						u.see(it.name, it.url)
						phoneRow(p).Key(it.key).Style(style.Width(style.Fill), style.BorderColor(p.hair2), style.BorderWidth(0, 0, 1, 0)).
							Role(ui.RoleRadio).Checked(it.chosen).Label(it.label).
							OnClick(func() {
								t := target.Peek()
								open.Set(false)
								if t != "" && !it.chosen {
									u.phonePickNode(t, it.name)
								}
							}).Children(func() {
							flagBadge(p, it.flag, 14)
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
								fw := style.Weight(500)
								if it.chosen || it.current {
									fw = 600
								}
								ui.Text(it.label).Style(style.FontSize(phoneTextBody), style.FontWeight(fw), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"))
								if it.sub != "" {
									ui.Text(it.sub).Style(style.FontSize(phoneTextLabel), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
								}
							})
							if it.timedOut {
								failTag(p, it.delay, phoneTextLabel)
							} else {
								ui.Text(it.delay).Style(style.FontSize(phoneTextMeta), style.FontFeatures("tnum"), style.TextColor(delayColor(p, it.delayMs, it.tested)), style.NoWrap(true), style.NoShrink(true))
							}
							ui.Row().Style(style.Width(18), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
								switch {
								case it.chosen:
									ui.Text("✓").Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.accLine()))
								case it.current:
									ui.Box().Style(style.Width(6), style.Height(6), style.Radius(radiusPill), style.Background(p.ink))
								}
							})
						})
					}
				}).EstimatedRowHeight(phoneRowH).RowStyle(style.Radius(0)).Key("quick-nodes").Style(style.Grow(1), style.Basis(0), style.MinHeight(0))
			})
		})
	})
}

// routesPhoneMove 是排序时的 ↑ 或 ↓：44×44；on 为 false 时变灰、按不动。
func (u *UI) routesPhoneMove(p *pal, key, mark, label string, on bool, move func()) {
	b := ui.ButtonBase().Key(key).Style(style.Width(phoneTap), style.Height(phoneTap), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.Radius(p.r(radiusCard)), style.BorderWidth(1), style.BorderColor(p.hair)).Label(label).Disabled(!on)
	col := p.ink
	if on {
		b.Style(style.Pressed(style.Background(p.hair2)))
	} else {
		col = p.faint
		b.Style(style.BorderColor(p.hair2))
	}
	b.OnClick(func() {
		if on {
			move()
		}
	}).Children(func() {
		ui.Text(mark).Style(style.FontSize(phoneTextHead), style.FontWeight(600), style.TextColor(col))
	})
}

// routesPhoneMoveTo 把路由组 id 移到 to 的位置，如桌面拖过去放下。
func (u *UI) routesPhoneMoveTo(id, to string) {
	u.changeRouting(func(s *settings.Settings) { s.Routing.MoveGroup(id, to) }, nil)
}

// routesPhoneTitle is the title of group rid's page. Read in a binding, it
// follows the snapshot and the name being typed.
func (u *UI) routesPhoneTitle(rid string) string {
	if g, ok := innerGroup(u.innerGroups(), rid); ok {
		return g.Name
	}
	if st := &u.routes; st.nameOf.Get() == rid && st.nameErr.Get() == "" && st.name.Get() != "" {
		return st.name.Get() // as it is being renamed, before the core says it back
	}
	if rv := u.route(rid); rv.ID != "" {
		return rv.Name
	}
	return i18n.T("路由组", "Route group")
}

// routesPhoneDetail 是一个路由组的详情：桌面右边那一栏（策略、规则两个
// 标签），整屏宽，可以直接嵌进别的页面（首页「路由组」展开态）。
// 它画的是 u.home.sub 那一组的编辑状态：嵌进去之前先 u.openGroup(rid)
// （ 换了组才调，每次都调会清掉编辑中的东西）。它按组的种类（只被
// 别的组用的、已删除的、路由组）和窗口的宽重建。
func (u *UI) routesPhoneDetail(p *pal, rid string) {
	c := ui.Current()
	type shown struct {
		kind string // "inner", "gone" or "route"
		w    float32
	}
	ui.DynamicOn(func() shown {
		if _, ok := innerGroup(u.innerGroups(), rid); ok {
			return shown{kind: "inner"}
		}
		if u.route(rid).ID == "" {
			return shown{kind: "gone"}
		}
		return shown{"route", c.Size().Get().Width}
	}, func(v shown) {
		switch v.kind {
		case "inner":
			g, _ := innerGroup(u.innerGroups(), rid)
			ui.ScrollView().Key("inner:"+g.Name).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(0, phoneX, space5, phoneX)).Children(func() { u.importedGroupDetail(p, g) })
		case "gone":
			ui.Text(i18n.T("这个路由组已经删除。", "This route group is gone.")).Style(style.FontSize(phoneTextBody), style.TextColor(p.mute), style.Padding(space4, phoneX))
		default:
			ui.Column().Key("detail").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Background(p.sheet)).Children(func() {
				u.routeDetail(p, rid, nil, v.w)
			})
		}
	})
}

// servicesHeadPhone is servicesHead on a phone: the count, then 移入服务,
// 导入规则集 and 新建服务 as buttons of one height and one size, wrapping
// as the width asks; 移入服务's choices come up in a sheet, by group. It
// follows the routing: made again when the count or the choices change.
func (u *UI) servicesHeadPhone(p *pal, rid string) {
	type pullSvc struct{ id, title string }
	type pull struct {
		group string
		svcs  []pullSvc
	}
	type head struct {
		n     int
		pulls []pull
	}
	now := ui.NewMemoFunc(func() head {
		all := u.built()
		r, _ := groupOf(all, rid)
		h := head{n: servicesListed(r)}
		for _, g := range all {
			if g.ID == rid {
				continue
			}
			var svcs []pullSvc
			for _, s := range g.Services {
				if !s.Mine {
					svcs = append(svcs, pullSvc{s.ID, routes.ServiceTitle(s)})
				}
			}
			if len(svcs) > 0 {
				h.pulls = append(h.pulls, pull{routes.Title(g), svcs})
			}
		}
		return h
	}, func(a, b head) bool {
		return a.n == b.n && slices.EqualFunc(a.pulls, b.pulls, func(x, y pull) bool { return x.group == y.group && slices.Equal(x.svcs, y.svcs) })
	})
	ui.Dynamic(func() {
		h := now.Get()
		pulls := h.pulls
		ui.Column().Style(style.Gap(8), style.Padding(4, 0, 10, 0)).Children(func() {
			ui.Textf(i18n.T("服务 · %d", "Services · %d"), h.n).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.TextColor(p.mute), style.NoWrap(true))
			if routes.Pointless(rid) { // nothing put here would change anything
				return
			}
			open := phoneSheetOpen("pull:" + rid)
			ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				b := provPhoneBtn(p, i18n.T("移入服务…", "Move here…"), true).Key("pull").Style(style.Grow(1))
				if len(pulls) == 0 {
					b.Disabled(true).Style(ui.LiveOpacity(.5))
				} else {
					b.OnClick(func() { open.Set(true) })
				}
				provPhoneBtn(p, i18n.T("＋ 导入规则集", "＋ Import rule set"), false).Key("ruleset").Style(style.Grow(1), style.Justify(style.Center)).OnClick(u.openRuleSetImport)
				provPhoneBtn(p, i18n.T("＋ 导入服务包", "＋ Import service pack"), false).Key("pack").Style(style.Grow(1), style.Justify(style.Center)).OnClick(func() { u.openPackImport(rid) })
				provPhoneBtn(p, i18n.T("＋ 新建服务", "＋ New service"), false).Key("new-svc").Style(style.Grow(1), style.Justify(style.Center)).OnClick(func() { u.newService(rid) })
			})
			phoneSheet(p, open, i18n.T("移入已有服务", "Move a service here"), i18n.T("从其他路由组移到这里", "From another route group"), func() {
				for gi, g := range pulls {
					if len(pulls) > 1 { // a heading only where there are groups to tell apart
						h := phoneSec(p, g.group)
						if gi == 0 {
							h.Style(style.Padding(4, phoneX, 4, phoneX))
						}
					}
					for i, s := range g.svcs {
						if i > 0 {
							phoneRule(p)
						}
						id, title := s.id, s.title
						phoneRow(p).Key("pull:" + id).Style(style.Width(style.Fill)).Label(title).OnClick(func() {
							open.Set(false)
							u.pullService(rid, id)
						}).Children(func() {
							ui.Text(title).Style(style.FontSize(phoneTextBody), style.FontWeight(500), style.TextColor(p.ink), style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxLines(2), style.Ellipsis("…"))
							if len(pulls) == 1 {
								ui.Text(g.group).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.NoWrap(true), style.Shrink(1), style.MaxWidth(150), style.Ellipsis("…"))
							}
						})
					}
				}
			})
		})
	})
}

// groupRenamePhone is 重命名 in a group's page on a phone: the page's head
// shows the name, and the sheet edits it as the desktop's title does, each
// keystroke kept when the name is good.
func (u *UI) groupRenamePhone(p *pal, all []routes.Route, g routes.Route) {
	st := &u.routes
	open := phoneSheetOpen("rename:" + g.ID)
	provPhoneBtn(p, i18n.T("重命名", "Rename"), false).Key("rename").OnClick(func() {
		open.Set(true)
		st.focusName = true
	})
	// Follow the keyboard without rebuilding the focused input.
	c := ui.Current()
	title := i18n.T("重命名路由组", "Rename route group")
	detents := func() []float32 {
		return []float32{phoneSheetDetent(p, c.Size().Get(), c.SafeArea().Get(), title, "", 120)}
	}
	mobile.Sheet(open, mobile.SheetOptions{DetentsFunc: detents, Background: p.sheet, Label: title}, func() {
		p.word(title).Style(style.FontSize(phoneTextHead), style.FontWeight(600), style.TextColor(p.ink), style.Padding(4, phoneX, space2, phoneX), style.NoShrink(true))
		ui.ScrollView().Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(4, phoneX, space5, phoneX), style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MinHeight(phoneTap), style.Padding(0, 8)).Children(func() {
				swatch(p.routeColor(g.ID), 12).Style(style.NoShrink(true))
				u.groupName(p, all, g, phoneTextHead).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
			})
			// What is wrong with the name typed.
			ui.Text(func() string {
				if st.nameOf.Get() == g.ID {
					return st.nameErr.Get()
				}
				return ""
			}).Style(style.FontSize(phoneTextMeta), style.TextColor(p.signal))
			ui.Row().Children(func() {
				ui.Spacer()
				phoneBtn(p, i18n.T("完成", "Done"), true).Key("rename-done").OnClick(func() { open.Set(false) })
			})
		})
	})
}

// devShown is what the developer networks' item says, made again as it
// changes.
type devShown struct {
	empty bool
	line  string
	ahead int
}

// devItem is the developer networks at the top of the list: before every
// group, and with the user's rules that go before them.
func (u *UI) devItem(p *pal) {
	ui.DynamicOn(func() devShown {
		s := u.shownSettings()
		o := u.orderOf(s, routes.Build(s.Routing, s.Rules))
		if o.dev.Empty() {
			return devShown{empty: true}
		}
		line := i18n.T("Tailscale、VPN 和开发环境 · 总在最前，不能拖动", "Tailscale, VPNs, dev setups · always first, fixed")
		if ts := u.snap.Get().Dev.Env.Tailscale; ts.Installed {
			line = "Tailscale " + meshWord(s, ts) + " · " + i18n.T("总在最前", "always first")
		}
		return devShown{line: line, ahead: len(o.ahead)}
	}, func(v devShown) {
		if v.empty {
			return
		}
		b := ui.ButtonBase().Key("devnets:").Style(style.Direction(style.Vertical), style.Gap(2), style.Padding(8, 10), style.Radius(p.r(radiusBox)), style.Align(style.Stretch),
			style.Hover(style.Background(p.hover)))
		b.Tooltip(i18n.T("在设置的「开发者网络」里查看和调整", "See and change it under Developer networks in Settings")).OnClick(u.openDevnet).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				u.shareMark("devnets", func() ui.Element { return swatch(p.faint, 9).Style(style.NoShrink(true)) })
				ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
					// The board's row's name flies here.
					u.share(routeNameMatch{"devnets"}, "route:devnets", func() ui.Element {
						return ui.Text(i18n.T("开发者网络", "Developer networks")).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					})
				})
				u.slideIn(ui.Text("›").Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.NoShrink(true)), fromRight)
			})
			u.slideIn(ui.Text(v.line).Style(style.FontSize(phoneTextLabel), style.TextColor(p.mute), style.SingleLine(true), style.Margin(0, 0, 0, 17)), fromLeft)
			if v.ahead > 0 {
				u.slideIn(ui.Textf(i18n.T("你的 %d 条规则在这些网络里，排在它前面", "%d of your rules are inside them and go before it"), v.ahead).
					Style(style.FontSize(phoneTextLabel), style.TextColor(p.ink2), style.SingleLine(true), style.Margin(0, 0, 0, 17)), fromLeft)
			}
		})
	})
}
