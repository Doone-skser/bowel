package main

// 主控, the home tab at a phone's width: the desktop's board (ui_home.go),
// its cells one under another — the map, 路由组, 谁在用 and 刚刚 side by
// side, the controls at the bottom by the thumb. A press on a cell grows it
// in place as the desktop's do: the board's tracks change, the others are
// squeezed into strips that say what they hold and open in their turn, and
// the views cross over each at its final size. In 路由组 open, a group
// shows under the strip of groups, in place of the list: no page is pushed.
//
// The board is the phone's own: each cell a box made once, placed by
// phoneBoardN from the cell open and the board's size, and moved there by
// its transition; what it shows (its view on the board, its strip, or
// open) is made anew as that changes.

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

func init() {
	// A group's page, pushed from the board or from 路由组 open: the
	// settings' detail of it (ui_phone_routes.go), its policy and rules.
	phonePage("/home/group/{id}", func(u *UI, p *pal, r *ui.Route) {
		id, err := url.PathUnescape(r.Param("id"))
		if err != nil {
			id = r.Param("id")
		}
		r.Title(func() string { return u.routesPhoneTitle(id) })
		if u.home.sub.Peek() != id {
			u.openGroup(id) // once, as the page is made for the group
		}
		ui.Column().Key("group:"+id).Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() { u.routesPhoneDetail(p, id) })
	})
}

// phoneOpenCell opens a board cell in place; for the routes cell with
// sub, on group sub, as the desktop's openHeroGroup opens its cell.
func (u *UI) phoneOpenCell(id, sub string) {
	u.phoneExpand(id)
	if id == "routes" && sub != "" {
		u.phoneSetGroup(sub)
		u.phone.groupDirect.Set(true)
	}
}

// phoneExpand opens cell id on the board, as a press on it does.
func (u *UI) phoneExpand(id string) {
	u.phoneGiveTabBack()
	h := &u.home
	h.query.Set("")
	h.region.Set("")
	u.phoneSetGroup("")
	u.phone.row.Set("")
	u.phone.dragging.Set(false)
	u.phone.groupDirect.Set(false)
	u.phone.nodePickOpen.Set(false)
	u.phoneSetCell(id)
}

// phoneFold puts the open cell back in its place.
func (u *UI) phoneFold() {
	u.phoneGiveTabBack()
	u.phoneSetGroup("")
	u.phone.row.Set("")
	u.phone.dragging.Set(false)
	u.phone.nodePickOpen.Set(false)
	u.phoneSetCell("")
}

// phoneSetCell opens cell id on the board, "" for none.
func (u *UI) phoneSetCell(id string) { u.home.x.Set(id) }

// phoneSetGroup shows group id in 路由组 open, "" for the list, as a
// press in the list does (openGroup).
func (u *UI) phoneSetGroup(id string) {
	if id == "" {
		u.home.sub.Set("")
	} else {
		u.openGroup(id)
	}
}

// phoneGroupInPlace takes a push of a group's page from 路由组 open on
// the home as showing it there, under the strip of groups; it reports
// whether it did.
func (u *UI) phoneGroupInPlace(path string) bool {
	id, ok := strings.CutPrefix(path, "/home/group/")
	if !ok || u.page.Peek() != "home" || u.home.x.Peek() != "routes" || ui.Untrack(u.phone.router.CanGoBack) || !ui.Untrack(onPhone) {
		return false
	}
	if rid, err := url.PathUnescape(id); err == nil {
		id = rid
	}
	u.phoneSetGroup(id)
	return true
}

// phoneCellIDs are the board's cells, top to bottom.
var phoneCellIDs = []string{"map", "routes", "apps", "events", "hero"}

func phoneCellName(id string) string {
	switch id {
	case "map":
		return i18n.T("地图与流量", "Map & traffic")
	case "routes":
		return i18n.T("路由组", "Route groups")
	case "apps":
		return i18n.T("谁在用", "Who's using it")
	case "events":
		return i18n.T("刚刚", "Just now")
	}
	return i18n.T("模式与接管", "Mode & takeover")
}

// phoneHeroH is the controls' cell on a phone: the group, the exit, the
// mode and the takeover's switch. In a phone-wide window on a computer the
// way shows under the switch (phoneWayRow), phoneHeroWayH more.
const (
	phoneHeroH    = 244
	phoneHeroWayH = 36
)

// phoneHeroHeight is the controls' cell's height here.
func phoneHeroHeight() float32 {
	if onMobile {
		return phoneHeroH
	}
	return phoneHeroH + phoneHeroWayH
}

// A cell's head on the board (its kicker), and a group's line in 路由组:
// the board is laid out by them, so that each cell is as tall as what it
// shows and no band of nothing is left under a list.
const (
	phoneHeadH  = 40
	phoneGroupH = 38
	// phoneMapMin is the least the map gives way to the groups. On a short
	// board it gives way below it, so that 路由组 keeps a line: at
	// 390×680 the map is 118 on a phone, 82 in a phone-wide window on a
	// computer (phoneBoardN).
	phoneMapMin = 120
)

// phoneRoutesH is 路由组's height on the board for n groups, with the
// room left for the map and it: its head, as many lines as fit with the
// map at least mapMin tall, and a margin under the last.
func phoneRoutesH(n int, room float32) float32 {
	fit := int((room - phoneMapMin - phoneHeadH - space2) / phoneGroupH)
	n = max(1, min(n, fit))
	return phoneHeadH + float32(n)*phoneGroupH + space2
}

// phoneStripH is a squeezed cell's height: a line, as the desktop's strips.
const phoneStripH = 52

// phoneBoard places the cells on a board w×h, 1 DIP between them. With
// none open: the controls at the bottom as tall as they need, 谁在用 and
// 刚刚 side by side over them, and the map and the groups sharing the rest.
// With routes open: it fills the whole board, collapsing the other cells so
// the groups list and node picker get the full height. With another cell
// open: it takes what the others leave, squeezed into strips in their
// order, 谁在用 and 刚刚 still side by side unless one is open.
func phoneBoard(w, h float32, open string) map[string]ui.Rect {
	return phoneBoardN(w, h, open, 6)
}

// phoneBoardN is phoneBoard with groups lines in 路由组.
func phoneBoardN(w, h float32, open string, groups int) map[string]ui.Rect {
	const gap = 1
	out := map[string]ui.Rect{}
	half := (w - gap) / 2
	if open == "" {
		heroH, pairH := phoneHeroHeight(), float32(100)
		rest := h - heroH - pairH - 3*gap
		// Short, the groups keep a line before the map keeps its least.
		mapH := min(max(phoneMapMin, rest-phoneRoutesH(groups, rest)), rest-phoneRoutesH(1, 0))
		y := float32(0)
		out["map"] = ui.Rect{W: w, H: mapH}
		y += mapH + gap
		out["routes"] = ui.Rect{Y: y, W: w, H: max(0, rest-mapH)}
		y += rest - mapH + gap
		out["apps"] = ui.Rect{Y: y, W: half, H: pairH}
		out["events"] = ui.Rect{X: half + gap, Y: y, W: w - half - gap, H: pairH}
		y += pairH + gap
		out["hero"] = ui.Rect{Y: y, W: w, H: h - y}
		return out
	}
	if open == "routes" {
		out["map"] = ui.Rect{W: w}
		out["routes"] = ui.Rect{W: w, H: h}
		out["apps"] = ui.Rect{Y: h, W: half}
		out["events"] = ui.Rect{X: half + gap, Y: h, W: w - half - gap}
		out["hero"] = ui.Rect{Y: h, W: w}
		return out
	}
	rows := [][]string{{"map"}, {"routes"}, {"apps", "events"}, {"hero"}}
	if open == "apps" || open == "events" {
		rows = [][]string{{"map"}, {"routes"}, {"apps"}, {"events"}, {"hero"}}
	}
	big := h - float32(len(rows)-1)*(phoneStripH+gap)
	y := float32(0)
	for _, r := range rows {
		rh := float32(phoneStripH)
		if slices.Contains(r, open) {
			rh = big
		}
		if len(r) == 2 {
			out[r[0]] = ui.Rect{Y: y, W: half, H: rh}
			out[r[1]] = ui.Rect{X: half + gap, Y: y, W: w - half - gap, H: rh}
		} else {
			out[r[0]] = ui.Rect{Y: y, W: w, H: rh}
		}
		y += rh + gap
	}
	return out
}

// phoneBoardSize is the board's size: that of the room it has (in, its
// Size), the window less the tabs before that is laid out, and at least
// 540 tall: short (the keyboard up, a small screen), it scrolls rather
// than squeezing the cells. The room is not the scroll's: on iOS that one
// goes on up under the status bar, and a board as tall as it ends as far
// below the tabs.
func phoneBoardSize(in ui.Reader[ui.Size]) (float32, float32) {
	c := ui.Current()
	view := in.Get()
	w, h := view.Width, view.Height
	if w <= 0 {
		w = c.Size().Get().Width
	}
	if h <= 0 {
		h = c.Size().Get().Height - phoneTabBarH
	}
	return w, max(h, 540)
}

// phoneBoardGroups is how many lines 路由组 has on the board: 开发者网络
// counts only while it is shown, with something connected.
func (u *UI) phoneBoardGroups() int {
	n := len(u.phoneGroupsShown())
	if u.tick.Get().Active > 0 && u.devNetsShown() {
		n++
	}
	return n
}

// homePhone is the home tab: the board, its cells at the phone's places,
// the sheets of the state and of the group over it.
func (u *UI) homePhone(p *pal) {
	room := ui.Column().Key("home-room").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Align(style.Stretch))
	roomSize := room.Size()
	size := ui.NewMemo(func() ui.Size {
		w, h := phoneBoardSize(roomSize)
		return ui.Size{Width: w, Height: h}
	})
	groups := ui.NewMemo(u.phoneBoardGroups)
	// at is where cell id is on the board with open open.
	at := func(id, open string) ui.Rect {
		s := size.Get()
		return phoneBoardN(s.Width, s.Height, open, groups.Get())[id]
	}
	// The lines between the cells are the board showing through the gaps,
	// or, twisted, drawn over them as on the desktop's board (boardCells).
	twisted := func() bool { return u.shownSettings().Borders == "twisted" }
	board := func() {
		board := ui.Box().Key("phone-board").Style(style.NoShrink(true), style.Background(func() style.Color {
			if twisted() {
				return p.paper
			}
			return p.hair2
		}), style.BorderColor(p.hair2), style.BorderWidth(1, 0, 0, 0),
			style.Width(func() float32 { return size.Get().Width }), style.Height(func() float32 { return size.Get().Height }))
		board.Children(func() {
			for _, id := range phoneCellIDs { // the cells are fixed
				u.phoneCell(p, id, at)
			}
			ui.Show(twisted, func() {
				for _, id := range phoneCellIDs {
					box := func() ui.Rect { return at(id, u.home.x.Get()) }
					twistedLines("line-"+id, box, func() boardEdges {
						b, s := ui.Untrack(box), ui.Untrack(size.Get)
						if b.W <= 0 || b.H <= 0 { // gone under the open cell: no line
							return boardEdges{true, true, true, true}
						}
						return edgesOf(b, s.Width, s.Height)
					}, p.hair2.Over(p.paper))
				}
			})
		})
	}
	room.Children(func() {
		ui.ScrollView().Key("home-phone").Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(board)
	})
	u.phoneStateSheet(p)
	u.phoneHeroSheet(p)
	u.phoneAddRuleSheet(p)
}

// phoneCellView is what a cell shows, and at what size: "normal" on the
// board, "strip" or "mini" squeezed across the board or half of it, "open".
type phoneCellView struct {
	v    string
	w, h float32
}

// phoneCell is cell id's box on the board, at its place with the cell
// open: it moves there on motion, turned back on its way from where it
// shows, and its view crosses over as it changes.
func (u *UI) phoneCell(p *pal, id string, at func(id, open string) ui.Rect) {
	open := u.home.x
	place := func() ui.Rect { return at(id, open.Get()) }
	view := func() phoneCellView {
		o := open.Get()
		r := place()
		switch {
		case o == "":
			return phoneCellView{"normal", r.W, r.H}
		case o == id:
			// Only the map draws at a fixed height. Rebuilding the other
			// cells as the keyboard rises would drop the field's focus.
			if id == "map" {
				return phoneCellView{"open", r.W, r.H}
			}
			return phoneCellView{"open", r.W, 0}
		case r.H <= 0:
			return phoneCellView{"gone", 0, 0}
		case r.W < at("map", o).W*.75:
			return phoneCellView{"mini", 0, 0}
		}
		return phoneCellView{"strip", 0, 0}
	}
	shut := func() bool { return open.Get() != id }
	gone := func() bool { return place().H <= 0 }
	box := ui.ButtonBase().Key("cell:"+id).Style(style.Position(style.Absolute), style.Overflow(style.Clip), style.Background(p.paper),
		style.Left(func() float32 { return place().X }), style.Top(func() float32 { return place().Y }),
		style.Width(func() float32 { return place().W }), style.Height(func() float32 { return place().H }),
		ui.Animate(&ui.Transition{Animation: motion, Position: true, Size: true})).
		Label(phoneCellName(id)).
		IgnoreInput(gone).AccessHidden(gone).
		OnClick(func() {
			switch {
			case ui.Untrack(shut):
				u.phoneExpand(id)
			case id == "map" || id == "apps" || id == "hero":
				// Open, a press where nothing in it answers puts it back,
				// as the desktop's.
				u.phoneFold()
			}
		})
	// Open, the cell is a place, not a button: what is in it must reach
	// assistive technology and take presses, which a button's insides, or
	// a disabled one's, don't.
	ui.Effect(func() {
		if shut() {
			box.Role(ui.RoleButton)
		} else {
			box.Role(ui.RoleRegion)
		}
	})
	box.Children(func() {
		ui.DynamicOn(view, func(cv phoneCellView) {
			// The view going fades out quickly; the one coming opens as it
			// goes, each at its final size.
			ui.Column().Key(cv.v).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
				style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)),
				ui.Animate(&ui.Transition{Animation: leaveFade, Opacity: true})).Children(func() {
				switch cv.v {
				case "gone":
				case "normal":
					u.phoneCellNormal(p, id, ui.Rect{W: cv.w, H: cv.h})
				case "open":
					if id == "map" { // the map and 明细, one page (anaPhone)
						u.anaCell(p, "expanded", ui.Rect{W: cv.w, H: cv.h})
						return
					}
					u.phoneCellExpanded(p, id, cv.w)
				default:
					u.phoneStrip(p, id, cv.v)
				}
			})
		})
	})
}

// phoneCellNormal is what cell id shows on the board, at r's size.
func (u *UI) phoneCellNormal(p *pal, id string, r ui.Rect) {
	switch id {
	case "map":
		u.anaCell(p, "normal", ui.Rect{W: r.W, H: r.H})
	case "routes":
		u.phoneRoutesNormal(p, r)
	case "apps":
		u.phoneAppsNormal(p)
	case "events":
		u.phoneEventsNormal(p)
	default:
		u.phoneHeroNormal(p, r.W)
	}
}

// phoneSpeedTrace, if set, sees where the map strip's speed is drawn.
var phoneSpeedTrace func(r ui.Rect)

// phoneMapSpeed is how fast traffic comes in now, on the phone's map strip
// (a phone has no 流量 cell): ↓ and the rate, small, on a patch of the
// map's ground, in the corner of the w×h strip that covers least of avoid
// (you, the exits and their likely names, in the strip's DIPs). Top left
// wins a tie. It returns where it is placed, for the names on the map to
// keep off.
func (u *UI) phoneMapSpeed(p *pal, w, h float32, ground style.Color, avoid []ui.Rect) ui.Rect {
	const mx, my = 12, 8
	// About "↓ 12.3 MB/s" at 12 DIPs, with its patch.
	sw, sh := float32(96), float32(20)
	best, least := ui.Rect{}, float32(-1)
	for _, k := range []struct{ right, bottom bool }{{}, {right: true}, {bottom: true}, {true, true}} {
		at := ui.Rect{X: mx, Y: my, W: sw, H: sh}
		if k.right {
			at.X = w - mx - sw
		}
		if k.bottom {
			at.Y = h - my - sh
		}
		cost := float32(0)
		for _, a := range avoid {
			cost += overlap(at, a)
		}
		if least < 0 || cost < least-1 {
			best, least = at, cost
		}
	}
	ui.Box().Key("map-speed").Style(style.Position(style.Absolute), style.Left(best.X), style.Top(best.Y), style.Padding(1, 4), style.Radius(p.r(radiusTag)), style.Background(ground.Alpha(.86))).IgnoreInput(true).
		Children(func() {
			ui.Text(func() string { return "↓ " + fmtRate(u.tick.Get().Down) }).Style(style.FontSize(phoneTextLabel), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink), style.NoWrap(true))
		})
	return best
}

// phoneCellHead is a cell's label on the board, as the desktop's kicker,
// and what is beside it.
func phoneCellHead(p *pal, label string, beside func()) {
	ui.Row().Style(style.Height(phoneHeadH), style.Padding(14, phoneX, 0, phoneX), style.Gap(space2), style.Align(style.Start)).Children(func() {
		cellKicker(p, "", label).Style(style.NoShrink(true))
		if beside != nil {
			beside()
		}
	})
}

// phoneRoutesNormal is 路由组 on the board: as many groups as fit in r's
// height, one line each, and how many there are. 开发者网络 takes a line
// only while something is connected: idle, the line goes to a group.
func (u *UI) phoneRoutesNormal(p *pal, r ui.Rect) {
	// A memo, so that the lines are made again only as it turns, not at
	// every tick.
	connected := ui.NewMemo(func() bool { return u.tick.Get().Active > 0 })
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		phoneCellHead(p, i18n.T("路由组", "Route groups"), func() {
			ui.Text(func() string { return fmt.Sprintf(i18n.T("%d 组", "%d groups"), u.phoneBoardGroups()) }).Style(style.FontSize(phoneTextLabel), style.TextColor(p.faint))
			ui.Spacer()
			u.phoneAddRuleButton(p)
		})
		fit := int((r.H - phoneHeadH) / phoneGroupH)
		ui.Dynamic(func() {
			i := 0
			if connected.Get() && u.devNetsShown() && fit > 0 {
				word := i18n.T("直接连接", "Direct")
				if ts := u.snap.Get().Dev.Env.Tailscale; ts.Installed {
					word = "Tailscale " + meshWord(u.shownSettings(), ts)
				}
				phoneGroupLine(p, p.faint, i18n.T("开发者网络", "Developer networks"), func() {
					ui.Text(word).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				}).Key("dev")
				i++
			}
			for _, rv := range u.phoneGroupsShown() {
				if i >= fit {
					break
				}
				i++
				line := phoneGroupLine(p, p.routeColor(rv.ID), rv.Name, func() { u.phoneGroupExit(p, rv, true) }).Key("g:" + rv.ID)
				if !u.inMode(rv.ID) {
					line.Style(ui.LiveOpacity(.4))
				}
			}
		})
	})
}

// phoneGroupLine is a group on the board: its color, its name, and after
// them its exit (trail).
func phoneGroupLine(p *pal, col style.Color, name string, trail func()) ui.Element {
	return ui.Row().Style(style.Height(phoneGroupH), style.Padding(0, phoneX), style.Gap(space3), style.Align(style.Center)).Children(func() {
		swatch(col, 10)
		ui.Text(name).Style(style.FontSize(phoneTextBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.MaxWidth(170))
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(space2), style.Justify(style.End), style.Align(style.Center)).Children(trail)
	})
}

// phoneAppsNormal is 谁在用 on the board: how many connections, and the
// app with the most.
func (u *UI) phoneAppsNormal(p *pal) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		phoneCellHead(p, i18n.T("谁在用", "Who's using it"), nil)
		ui.Column().Style(style.Padding(0, phoneX), style.Gap(space1)).Children(func() {
			ui.RichText(func() {
				ui.Text(func() string { return fmt.Sprint(u.tick.Get().Active) }).Style(style.FontSize(phoneTextTitle), style.FontWeight(600), style.TextColor(p.ink))
				ui.Text(i18n.T(" 个连接", " connections")).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute))
			}).Style(style.FontFeatures("tnum"), style.NoWrap(true), style.LineHeight(1))
			ui.Text(func() string {
				if apps := u.tick.Get().Apps; len(apps) > 0 {
					return apps[0].App + " · " + fmtRate(apps[0].Down)
				}
				return i18n.T("现在没人在用", "Nobody right now")
			}).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
		})
	})
}

// phoneEventsNormal is 刚刚 on the board: the last two things.
func (u *UI) phoneEventsNormal(p *pal) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		phoneCellHead(p, i18n.T("刚刚", "Just now"), nil)
		ui.Column().Style(style.Padding(0, phoneX), style.Gap(space1)).Children(func() {
			ui.Dynamic(func() {
				evs := u.events()
				if len(evs) == 0 {
					ui.Text(i18n.T("没有经过 Bowel 的流量", "No traffic through Bowel")).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.MaxLines(2))
					return
				}
				for i, ev := range evs[:min(2, len(evs))] {
					col := p.ink2
					if ev.Failed {
						col = p.signal
					}
					// No time on a half-width cell: the host is what's read,
					// and with the time before it it was cut to a dozen
					// letters. The open cell has the times.
					ui.Text(ev.Text).Key(i).Style(style.FontSize(phoneTextMeta), style.TextColor(col), style.SingleLine(true), style.Ellipsis("…")).Tooltip(ev.Time.Format("15:04:05") + " " + ev.Text)
				}
			})
		})
	})
}

// phoneHero is what the phone's controls show of group rid's exit.
type phoneHero struct {
	rid, headline string
	ex            NodeView
	ok, bad, busy bool
}

// phoneHeroNow is what the controls show now, followed in a binding.
func (u *UI) phoneHeroNow() phoneHero {
	rid := u.phoneHeroRoute()
	headline, ex, ok, bad := u.heroHeadline(rid, true)
	return phoneHero{rid, headline, ex, ok, bad, u.pending("node:" + rid)}
}

// phoneHeroColor is the exit's color: the signal's when it fails, quieter
// when there is none.
func phoneHeroColor(p *pal, h phoneHero) style.Color {
	switch {
	case h.bad:
		return p.signal
	case !h.ok:
		return p.ink2
	}
	return p.ink
}

// phoneHeroNormal is the controls on the board, by the thumb: the group
// whose exit it shows, the exit and its delay, the mode, and the switch.
func (u *UI) phoneHeroNormal(p *pal, w float32) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Padding(0, phoneX, space1, phoneX)).Children(func() {
			// Whose exit, and on its right what is wrong: the exit below is
			// the cell's one big thing.
			ui.Row().Style(style.Gap(space2), style.Align(style.Center)).Children(func() {
				u.phoneHeroGroup(p)
				ui.Spacer()
				u.phoneIssueChip(p)
			})
			// The exit: its name, large, on a line of its own; under it its
			// delay and, on the right, 换节点 naming the group, the one press
			// that changes the node.
			ui.Row().Style(style.MinHeight(76), style.Padding(space1, 0, space2, 0), style.Gap(space3), style.Align(style.Center)).Children(func() {
				ui.Dynamic(func() {
					h := u.phoneHeroNow()
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
						text := func() {
							shimmer(disp(ui.Text(h.headline), p).Style(style.FontSize(phoneExitSize), style.FontWeight(600), style.LetterSpacing(trackBig), style.TextColor(phoneHeroColor(p, h)), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)), h.busy, p)
						}
						var name ui.Element
						if h.ok {
							name = flagged(p, h.ex, phoneExitSize, text).Style(style.Shrink(1), style.MinWidth(0))
						} else {
							name = ui.Row().Style(style.Shrink(1), style.MinWidth(0)).Children(text)
						}
						// The name is where a first press goes to change the
						// node, so it does what 换节点 does.
						if swap, _, _ := u.phoneSwap(h.rid); swap {
							name.OnClick(func() { u.phoneOpenCell("routes", h.rid) })
						}
						ui.Row().Style(style.Gap(space3), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							if h.ok && h.ex.Tested {
								if h.ex.Delay <= 0 {
									failedDelay(p, h.ex, 14)
								} else {
									ui.RichText(func() {
										ui.Text(fmt.Sprint(h.ex.Delay)).Style(style.FontSize(phoneTextHead), style.FontWeight(600), style.TextColor(delayColor(p, h.ex.Delay, h.ex.Tested)))
										ui.Text(" ms").Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute))
									}).Style(style.FontFeatures("tnum"), style.NoWrap(true))
								}
							}
							ui.Spacer()
							u.phoneSwapPill(p, h.rid)
						})
					})
				})
			})
			u.phoneModeLine(p, w)
		})
		u.phoneMasterRow(p)
		u.phoneWayRow(p)
	})
}

// phoneExitSize is the exit's name on the phone's controls: the cell's
// one big thing.
const phoneExitSize = 32

var phoneModeIDs = [3]string{"rule", "global", "direct"}

// phoneModeFull is a mode's full label in the phone home's one-tap mode
// switch, matching the desktop's modeLine (ui_ways.go).
func phoneModeFull(m string) string {
	switch m {
	case "rule":
		return i18n.T("规则模式", "Rule")
	case "global":
		return i18n.T("全局模式", "Global")
	case "direct":
		return i18n.T("直连模式", "Direct")
	}
	return panelModeWord(m)
}

type phoneModeChoice struct {
	labels   [3]string
	fontSize float32
	showIcon bool
}

// phoneModeFit chooses labels, integer phone font size, and icon visibility
// for the three mode segments in a segment segW DIPs wide so that narrow
// screens (360dp) and long languages (Japanese) stay single-line and unclipped.
func phoneModeFit(p *pal, segW float32) phoneModeChoice {
	full := [3]string{phoneModeFull("rule"), phoneModeFull("global"), phoneModeFull("direct")}
	short := [3]string{panelModeWord("rule"), panelModeWord("global"), panelModeWord("direct")}
	if segW <= 0 {
		return phoneModeChoice{labels: full, fontSize: phoneTextMeta, showIcon: true}
	}
	const (
		padAndMargin = 16 // 6dp padding per side + 4dp platform weight margin
		iconRoom     = 16 // 12dp icon + 4dp gap
	)
	fits := func(labels [3]string, size float32, withIcon bool) bool {
		avail := segW - padAndMargin
		if withIcon {
			avail -= iconRoom
		}
		if avail <= 0 {
			return false
		}
		face := []style.Attr{style.FontSize(size), style.FontWeight(600)}
		if f := p.labelFace(); f != "" {
			face = append(face, style.Font(f))
		}
		if p.caps {
			face = append(face, style.LetterSpacing(trackLabel))
		}
		attr := style.Of(face...)
		for _, s := range labels {
			if ui.ShapeText(p.cap(s), attr, 0).Width > avail {
				return false
			}
		}
		return true
	}
	for _, c := range []phoneModeChoice{
		{full, 13, true},
		{full, 12, true},
		{short, 13, true},
		{short, 12, true},
		{short, 11, true},
		{short, 12, false},
		{short, 11, false},
		{short, 10, false},
	} {
		if fits(c.labels, c.fontSize, c.showIcon) {
			return c
		}
	}
	return phoneModeChoice{labels: short, fontSize: 10, showIcon: false}
}

// phoneModeLine is the one-tap three-way mode switch on the phone home
// controls: rule, global, and direct side by side, current highlighted, each a
// ctlTouch-tall radio target that switches mode directly without a sheet.
func (u *UI) phoneModeLine(p *pal, w float32) {
	if w <= 0 {
		w = ui.Untrack(func() float32 { return ui.Current().Size().Get().Width })
	}
	segW := (w - 2*phoneX - 2*ctlSegPad) / 3
	fit := phoneModeFit(p, segW)
	cur := func() string { return u.snap.Get().Mode }
	// A block on the track: on a dark paper the card is all but the track's
	// color, so the chosen one is lifted toward the ink (as segItem / phoneSeg).
	lift := p.card
	if p.dark {
		lift = p.paper.Mix(p.ink, .16)
	}
	const (
		trackH = 36                           // visual track height
		insetY = float32(ctlTouch-trackH) / 2 // 4 DIPs above and below track
		pillY  = insetY + ctlSegPad           // 6 DIPs -> 32 DIP visual pill
	)
	ui.Box().Key("phone-mode").Role(ui.RoleRadioGroup).Label(i18n.T("模式", "Mode")).
		Style(style.Width(style.Fill), style.Height(ctlTouch), style.NoShrink(true)).Children(func() {
		ui.Box().Key("track").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(insetY), style.Bottom(insetY),
			style.Radius(p.r(radiusCard)), style.Background(p.hair2)).IgnoreInput(true).AccessHidden(true)
		ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0),
			style.Padding(0, ctlSegPad), style.Gap(0), style.Align(style.Center)).Children(func() {
			for i, id := range phoneModeIDs {
				label := fit.labels[i]
				on := func() bool { return cur() == id }
				busy := func() bool { return on() && u.pending("mode") }
				down := ui.NewSignal(false)
				b := ui.ButtonBase().Key("mode-"+id).
					Style(style.Direction(style.Horizontal), style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(ctlTouch),
						style.Align(style.Center), style.Justify(style.Center)).
					Role(ui.RoleRadio).Checked(on).Label(panelModeName(id)).
					OnPress(down.Set).
					OnClick(func() {
						if !ui.Untrack(on) && !ui.Untrack(func() bool { return u.pending("mode") }) && u.app != nil {
							u.do(func() error { return u.app.setMode(id) })
						}
					})
				b.Children(func() {
					pill := ui.Box().Key("pill").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(pillY), style.Bottom(pillY),
						style.Radius(p.r(radiusBox))).IgnoreInput(true).AccessHidden(true)
					if p.brackets() {
						pill.Style(style.When(func() bool { return !on() && down.Get() }, style.Background(p.hair)))
						picked(pill, p, on)
					} else {
						pill.Style(
							style.When(on, style.Background(lift)),
							style.When(func() bool { return !on() && down.Get() }, style.Background(p.hair)),
						)
					}
					// Placed as the pill is so the icon and label always draw over it.
					ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0),
						style.Gap(4), style.Padding(0, 4), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						if fit.showIcon {
							ui.Icon(modeIcons[id]).Style(style.Width(12), style.Height(12), style.NoShrink(true),
								style.TextColor(func() style.Color {
									if on() {
										return p.ink
									}
									return p.mute
								})).AccessHidden(true)
						}
						ui.DynamicOn(busy, func(isBusy bool) {
							shimmer(p.word(label).Style(style.FontSize(fit.fontSize), style.FontWeight(500), style.TextColor(p.ink2), style.NoWrap(true),
								style.When(on, style.FontWeight(600), style.TextColor(p.ink))), isBusy, p)
						})
					})
				})
			}
		})
	})
}

// phoneHeroRoute is the group whose exit the phone's controls show and
// change. In the global mode every flow leaves by 其他流量's exit (the
// core's GLOBAL is that group), so it is that one, whatever was chosen;
// otherwise the one chosen, 其他流量 unless another was.
func (u *UI) phoneHeroRoute() string {
	if u.snap.Get().Mode == "global" {
		return routes.Default
	}
	return u.heroRoute()
}

// phoneExit is the node group rid leaves by, taken over or not: what a
// phone's controls show while off, as they would be on.
func (u *UI) phoneExit(rid string) (NodeView, bool) {
	r := u.route(rid)
	if r.Direct || u.snap.Get().Mode == "direct" && !r.Locked {
		return NodeView{}, false
	}
	n, ok := u.node(r.Node)
	if !ok {
		return NodeView{}, false
	}
	u.see(n.Name, r.Main.URL)
	return n.On(rid), true
}

// phoneHeroPicks is whether the group the controls show may be changed:
// in the rule mode only, and only with more than one to choose from.
func (u *UI) phoneHeroPicks() bool {
	return u.snap.Get().Mode == "rule" && len(u.heroChoices()) > 1
}

// phoneHeroLabel is the line over the exit: whose exit it is; in the
// global mode it says that all traffic leaves here and can't be changed.
func (u *UI) phoneHeroLabel() string {
	switch u.snap.Get().Mode {
	case "global":
		return i18n.T("全局模式 · 所有流量走这里", "Global mode · all traffic leaves here")
	case "direct":
		return i18n.T("直连模式 · 所有流量不经过节点", "Direct mode · no traffic goes by a node")
	}
	return u.heroLabel(u.phoneHeroRoute())
}

// phoneHeroGroup is the line over the exit (phoneHeroLabel), which a
// press changes when another group may be shown.
func (u *UI) phoneHeroGroup(p *pal) {
	// Its label is a kicker, as the other cells' heads, on the same line
	// from the top (phoneCellHead).
	head := ui.ButtonBase().Key("hero-route").Style(style.Direction(style.Horizontal), style.Gap(6), style.MinHeight(phoneHeadH), style.Align(style.Center), style.AlignSelf(style.Start), style.Padding(0, space2), style.Margin(0, -space2), style.Radius(p.r(radiusBox)), style.Shrink(1), style.MinWidth(0),
		style.When(u.phoneHeroPicks, style.Pressed(style.Background(p.hair2)))).
		Label(func() string {
			if u.phoneHeroPicks() {
				return u.phoneHeroLabel() + " · " + i18n.T("换一个路由组显示", "Show another route group")
			}
			return u.phoneHeroLabel()
		}).
		OnClick(func() {
			if ui.Untrack(u.phoneHeroPicks) {
				u.phone.heroPick.Set(true)
			}
		})
	head.Children(func() {
		ui.Dynamic(func() {
			kicker(p, u.phoneHeroLabel()).Style(style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
		ui.Show(u.phoneHeroPicks, func() { chevron(p.mute, false) })
	})
}

// phoneSwapButton changes the exit of the group shown: none in the direct
// mode, where no exit is used; for a group other than 其他流量 it names
// the group, so that it isn't taken for the one most traffic uses.
func (u *UI) phoneSwapButton(p *pal, rid string) {
	ui.Dynamic(func() {
		swap, label, name := u.phoneSwap(rid)
		if !swap {
			return
		}
		phoneBtnSmall(p, label).Label(fmt.Sprintf(i18n.T("换「%s」的节点", "Change %s's node"), name)).
			OnClick(func() { u.phoneOpenCell("routes", rid) })
	})
}

// phoneSwapPill is 换节点 under the exit on the controls: it says in words
// whose node it changes, a long group name cut short so that it stays on
// the delay's line; its label has the whole name. Its touch reaches over
// the gaps above and below it, so the line is no taller than the delay
// and the switches under it stay on the first screen.
func (u *UI) phoneSwapPill(p *pal, rid string) {
	ui.Dynamic(func() {
		swap, _, name := u.phoneSwap(rid)
		if !swap {
			return
		}
		phoneBtnSmall(p, fmt.Sprintf(i18n.T("换「%s」的节点", "Change %s's node"), phoneShort(name, 8))).Key("pick-node").Style(style.Margin(-8, 0, -8, 0)).
			Label(fmt.Sprintf(i18n.T("换「%s」的节点", "Change %s's node"), name)).
			OnClick(func() { u.phoneOpenCell("routes", rid) })
	})
}

// phoneShort is s cut to n characters, the last of them "…", if longer.
func phoneShort(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// phoneSwap is whether the exit of group rid may be changed from the
// controls, the words that say so, and the group's name.
func (u *UI) phoneSwap(rid string) (bool, string, string) {
	if u.snap.Get().Mode == "direct" {
		return false, "", ""
	}
	r := u.route(rid)
	if r.Direct && (!routes.ChoosesExit(rid) || u.snap.Get().byConfig(rid)) {
		return false, "", ""
	}
	label := i18n.T("换节点", "Change node")
	if rid != routes.Default {
		label = fmt.Sprintf(i18n.T("换「%s」", "Change %s"), r.Name)
		if n := len([]rune(r.Name)); n > 5 {
			label = i18n.T("换此组节点", "Change its node")
		}
	}
	return true, label, r.Name
}

// phoneTakeoverOn is a switch's signal following the takeover: the
// snapshot sets it, and the user's change of it is sent to the app.
func (u *UI) phoneTakeoverOn() *ui.Signal[bool] {
	on := ui.NewSignal(u.snap.Peek().Takeover.On)
	ui.Watch(func() bool { return u.snap.Get().Takeover.On }, func(v, _ bool) { on.Set(v) })
	return on
}

// phoneSetTakeover asks the app to take over, or to stop.
func (u *UI) phoneSetTakeover(on bool) {
	if u.app != nil && !u.pending("takeover") {
		u.do(func() error { return u.app.setTakeover(on) })
	}
}

// phoneSwitchW×phoneSwitchH is every switch on a phone, a thumb's: the
// home's, the providers' and the settings' rows alike.
const (
	phoneSwitchW = 51
	phoneSwitchH = 31
)

// phoneMasterRow is the switch that takes over, a row of its own: the whole
// row turns it.
func (u *UI) phoneMasterRow(p *pal) {
	busy := func() bool { return u.pending("takeover") }
	on := u.phoneTakeoverOn()
	label := i18n.T("接管", "Take over")
	row := phoneRow(p).Key("master").Label(label).Role(ui.RoleSwitch).Checked(on).Disabled(busy).
		OnClick(func() { u.phoneSetTakeover(!on.Peek()) })
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(space2), style.Align(style.Center)).Children(func() {
				p.word(label).Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.ink))
				state := ui.NewMemo(func() phoneTakeover { return u.phoneTakeoverState(p) })
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(p.r(radiusTag)), style.NoShrink(true), style.Background(func() style.Color { return state.Get().dot }))
				ui.DynamicOn(func() bool { return state.Get().moving }, func(moving bool) {
					shimmer(ui.Text(func() string { return state.Get().word }).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.NoWrap(true), style.TextColor(func() style.Color { return state.Get().col })), moving, p)
				})
			})
			ui.DynamicOn(busy, func(b bool) {
				shimmer(ui.Text(func() string {
					if on.Get() {
						return i18n.T("流量经过 Bowel 分流", "Traffic goes through Bowel")
					}
					return i18n.T("所有应用直接上网", "Apps go online directly")
				}).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute)), b, p)
			})
		})
		toggle(p, on).Label(label).Disabled(busy).Style(style.NoShrink(true)).OnChange(func() { u.phoneSetTakeover(on.Peek()) })
	})
}

// phoneWayRow is how 接管 takes over, under its switch, in a phone-wide
// window on a computer, as on the desktop's board (wayLine): the two ways
// are there to pick. On Android and iOS the way is always TUN, which 接管's
// switch turns, so a row saying so only took the thumb's room.
func (u *UI) phoneWayRow(p *pal) {
	if onMobile {
		return
	}
	ui.Column().Key("way-row").Style(style.Padding(0, phoneX, space2, phoneX)).Children(func() { u.wayLine(p) })
}

// phoneMore is a quiet row that leads on: its words and a chevron.
func phoneMore(p *pal, label string) ui.Element {
	b := phoneRow(p).Style(style.MinHeight(phoneTap)).Label(label)
	return b.Children(func() {
		ui.Text(label).Style(style.FontSize(phoneTextNote), style.TextColor(p.ink2), style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxLines(2), style.Ellipsis("…"))
		phoneChevron(p.faint, false)
	})
}

// phoneIssueChip is what is wrong, if anything, by its color: the first
// issue and how many more; a press lists them all with their actions
// (phoneStateSheet). It sits on the controls' first line.
func (u *UI) phoneIssueChip(p *pal) {
	ui.Dynamic(func() {
		items := u.stateItems()
		if len(items) == 0 {
			return
		}
		it := items[0]
		label := it.short
		if len(items) > 1 {
			label += fmt.Sprintf(" +%d", len(items)-1)
		}
		k := ui.ButtonBase().Key("state-issue").Style(style.Direction(style.Horizontal), style.Padding(0, 10), style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).
			Label(i18n.T("查看状态", "See how things stand") + " · " + label).OnClick(func() { u.stateOpen.Set(true) })
		touchFace(k, ctlM, it.dotColor(p).Alpha(.16), style.Transparent, 0, ctlM/2)
		k.Children(func() {
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusTag)), style.Background(it.dotColor(p)), style.NoShrink(true))
			ui.Text(label).Style(style.FontSize(phoneTextLabel), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
	})
}

// phoneTakeover is how the takeover stands, beside 接管.
type phoneTakeover struct {
	word     string
	dot, col style.Color
	moving   bool
}

// phoneTakeoverState is how the takeover stands, in a word and its color,
// beside 接管: the state line the home no longer has.
func (u *UI) phoneTakeoverState(p *pal) phoneTakeover {
	s := u.snap.Get()
	busy := u.pending("takeover")
	on := s.Takeover.On
	items := u.stateItems()
	dot, col := u.stateColor(p), p.mute
	if len(items) > 0 {
		dot = items[0].dotColor(p)
	}
	// While the switch applies, the settings, and so on, already say where
	// it goes: on is starting, off is stopping.
	switch {
	case on && (busy || s.Core.State == "starting"):
		return phoneTakeover{i18n.T("正在开启", "Starting"), p.warn, p.mute, true}
	case busy:
		return phoneTakeover{i18n.T("正在关闭", "Stopping"), p.faint, p.mute, true}
	case !on:
		return phoneTakeover{stateName(StateOff), p.faint, p.mute, false}
	case s.State == StateError:
		col = p.signal
	case s.Takeover.Tun.Status == "error":
		// The home has no row of TUN's: a TUN that won't start is said
		// here, its reason in the state sheet. The core's own error, the
		// worse news, goes before it.
		return phoneTakeover{i18n.T("TUN 没有启动", "TUN didn't start"), p.warn, p.warn, false}
	}
	return phoneTakeover{stateWord(s.State, s.Issue), dot, col, false}
}

// phoneStateSheet lists every issue with its actions, or how things stand:
// the title bar's light, on the desktop. A dialog coming up puts it away.
func (u *UI) phoneStateSheet(p *pal) {
	ui.Watch(func() bool {
		return u.quitOpen.Get() || u.lockAsk.Get() != "" || u.drop.open.Get() || u.link.open.Get()
	}, func(other, _ bool) {
		if other {
			u.stateOpen.Set(false)
		}
	})
	phoneSheet(p, u.stateOpen, i18n.T("状态", "Status"), "", func() {
		ui.Column().Style(style.Padding(0, space1)).Children(func() {
			ui.Dynamic(func() {
				items := u.stateItems()
				if len(items) == 0 {
					u.stateCalm(p)
					return
				}
				for i, it := range items {
					u.stateEntry(p, it, i > 0)
				}
			})
		})
	})
}

// phoneExitCard is where traffic leaves: the group it shows, which a
// sheet changes, its exit large, the delay, and the way to its nodes.
func (u *UI) phoneExitCard(p *pal) {
	ui.Column().Key("exit-card").Style(style.Padding(space2, phoneX, space2, phoneX)).Children(func() {
		u.phoneHeroGroup(p)
		ui.Dynamic(func() {
			h := u.phoneHeroNow()
			text := func() {
				shimmer(disp(ui.Text(h.headline), p).Style(style.FontSize(phoneTextDisplay), style.FontWeight(600), style.LineHeight(leadTight), style.TextColor(phoneHeroColor(p, h)), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)), h.busy, p)
			}
			if h.ok {
				flagged(p, h.ex, 26, text)
			} else {
				ui.Row().Children(text)
			}
			ui.Row().Style(style.Gap(space2), style.Margin(space3, 0, 0, 0), style.Align(style.Center)).Children(func() {
				if h.ok && h.ex.Tested {
					if h.ex.Delay <= 0 {
						failedDelay(p, h.ex, 14)
					} else {
						ui.RichText(func() {
							ui.Text(fmt.Sprint(h.ex.Delay)).Style(style.FontSize(phoneTextDisplay), style.FontWeight(600), style.TextColor(delayColor(p, h.ex.Delay, h.ex.Tested)))
							ui.Text(" ms").Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute))
						}).Style(style.FontFeatures("tnum"))
					}
				} else if h.ok {
					ui.Text(fmtDelay(h.ex)).Style(style.FontSize(phoneTextNote), style.TextColor(p.mute))
				}
				ui.Spacer()
				u.phoneSwapButton(p, h.rid)
			})
		})
	})
}

// phoneHeroSheet chooses the group whose exit the home shows: the
// desktop's menu on the group's name. It goes when there is no choice.
func (u *UI) phoneHeroSheet(p *pal) {
	// It stays shut while there is no group to pick, asked open or not.
	ui.Watch(func() bool { return u.phone.heroPick.Get() && !u.phoneHeroPicks() }, func(none, _ bool) {
		if none {
			u.phone.heroPick.Set(false)
		}
	})
	opts := func() []phoneOpt {
		var opts []phoneOpt
		for _, r := range u.heroChoices() {
			opts = append(opts, phoneOpt{ID: r.ID, Label: r.Name, Trail: u.routeExit(r)})
		}
		return opts
	}
	phonePick(p, u.phone.heroPick, i18n.T("这里显示哪个路由组的出口", "Show the exit of"), opts, u.phoneHeroRoute, u.setHeroRoute)
}

// phoneGroupsShown are the groups in the order they match, 其他流量 last.
func (u *UI) phoneGroupsShown() []RouteView {
	var shown []RouteView
	var other *RouteView
	s := u.snap.Get()
	for _, r := range s.Routes {
		if r.ID == routes.Default {
			r := r
			other = &r
			continue
		}
		shown = append(shown, r)
	}
	if s.Imported == nil {
		order := u.shownSettings().Routing.GroupOrder()
		slices.SortStableFunc(shown, func(a, b RouteView) int {
			return cmp.Compare(slices.Index(order, a.ID), slices.Index(order, b.ID))
		})
	}
	if other != nil {
		shown = append(shown, *other)
	}
	return shown
}

// phoneGroupExit is a group's exit and its delay; small, on one line for
// the board. It is made as the group is: call it where that is followed.
func (u *UI) phoneGroupExit(p *pal, r RouteView, small bool) {
	rid := r.ID
	name, delay := i18n.T("直接连接", "Direct"), i18n.T("国内 · 局域网", "Domestic · LAN")
	if r.Reject {
		name, delay = noNodeWord(r), ""
	}
	n, hasNode := u.node(r.Node)
	n = n.On(rid)
	hasNode = hasNode && !r.Direct
	if hasNode {
		u.see(n.Name, r.Main.URL)
		name, delay = n.Display, fmtDelay(n)
	} else if r.Direct && routes.ChoosesExit(rid) && !u.snap.Get().byConfig(rid) {
		delay = "—"
	}
	if small {
		if !hasNode {
			name, delay = delay, ""
			if r.Reject {
				name = noNodeWord(r)
			}
		}
		exit := func() {
			shimmer(ui.Text(name).Style(style.FontSize(phoneTextMeta), style.TextColor(p.ink2), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)), u.pending("node:"+rid), p)
		}
		if hasNode {
			flagged(p, n, phoneTextMeta, exit).Style(style.Shrink(1), style.MinWidth(0))
		} else {
			exit()
		}
	}
	if hasNode && p.timedOut(n.Delay, n.Tested) {
		failTag(p, delay, 12)
	} else if delay != "" {
		col := p.mute
		if hasNode {
			col = delayColor(p, n.Delay, n.Tested)
		}
		ui.Text(delay).Style(style.FontSize(phoneTextMeta), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true), style.NoShrink(true))
	}
}

// phoneAddRuleButton is ＋ 加规则 at the head of 路由组 on the board:
// adding a rule without knowing it is in a group's 分组规则. It fills the
// head's height, out over its top padding, for a finger.
func (u *UI) phoneAddRuleButton(p *pal) {
	word := i18n.T("＋ 加规则", "＋ Add rule")
	ui.ButtonBase().Key("add-rule").Style(style.Direction(style.Horizontal), style.Height(phoneHeadH), style.Margin(-14, -space2, 0, 0), style.Padding(0, space2), style.Align(style.Center), style.NoShrink(true), style.Radius(p.r(radiusBox)),
		style.Pressed(style.Background(p.hair2))).
		Label(word).OnClick(func() { u.phone.addRule.Set(true) }).
		Children(func() {
			p.word(word).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.TextColor(p.accLine()), style.NoWrap(true))
		})
}

// phoneAddRuleSheet asks which group a rule from the home goes to, and
// opens that group's 我添加的 (phoneAddRuleTo). With a config's own
// routing in use the user's rules are paused, which it says instead, with
// where to bring them back.
func (u *UI) phoneAddRuleSheet(p *pal) {
	open := u.phone.addRule
	ui.DynamicOn(func() bool { return u.snap.Get().Imported != nil }, func(imported bool) {
		if !imported {
			phonePick(p, open, i18n.T("加到哪个路由组", "Add it to which route group"), u.phoneRuleGroups, func() string { return "" }, u.phoneAddRuleTo)
			return
		}
		phoneSheet(p, open, i18n.T("你的规则暂停中", "Your rules are paused"), "", func() {
			ui.Column().Style(style.Gap(space3), style.Padding(0, phoneX)).Children(func() {
				ui.Text(func() string {
					name := ""
					if im := u.snap.Get().Imported; im != nil {
						name = im.Name
					}
					return fmt.Sprintf(i18n.T("现在按「%s」的配置分流，你自己的规则暂停，这时加的也不会生效。到提供商把它的使用方式改成「合并」，两边的规则就都生效。", "Traffic is sorted by the config of “%s”: your own rules pause, and one added now won't apply. Change how it is used to “Merge” in Providers, and both apply."), name)
				}).Style(style.FontSize(phoneTextBody), style.LineHeight(leadText), style.TextColor(p.ink2))
				phoneBtnSmall(p, i18n.T("去提供商", "Go to Providers")).Key("to-providers").Style(style.AlignSelf(style.Start)).OnClick(func() {
					open.Set(false)
					u.phoneFold()
					u.page.Set("providers")
				})
			})
		})
	})
}

// phoneRuleGroups are the groups a rule may be added to, in the order of
// the routes list: all but 其他流量, which takes what no rule does.
func (u *UI) phoneRuleGroups() []phoneOpt {
	order := u.shownSettings().Routing.GroupOrder()
	var rs []RouteView
	for _, r := range u.snap.Get().Routes {
		if !routes.Pointless(r.ID) {
			rs = append(rs, r)
		}
	}
	slices.SortStableFunc(rs, func(a, b RouteView) int {
		return cmp.Compare(slices.Index(order, a.ID), slices.Index(order, b.ID))
	})
	opts := make([]phoneOpt, 0, len(rs))
	for _, r := range rs {
		o := phoneOpt{ID: r.ID, Label: r.Name}
		if r.Rules > 0 {
			o.Sub = fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), r.Rules)
		}
		opts = append(opts, o)
	}
	return opts
}

// phoneAddRuleTo opens group gid's 我添加的 in 路由组 open on the home,
// as openRules does on the desktop: its field first, over its rules. Back
// goes to the group's rules, then to the home (phoneEscape).
func (u *UI) phoneAddRuleTo(gid string) {
	u.phoneOpenCell("routes", gid)
	u.phone.tabBefore, u.phone.tabTaken = u.cellTab().Peek(), true
	u.cellTab().Set("rules")
	svc := routes.MineID(gid)
	u.routes.svc.Set(svc)
	u.routes.reveal.Set(svc)
}

// phoneGiveTabBack puts back the group's tab phoneAddRuleTo turned to
// 分组规则, so that 换节点 and the list open a group where they did.
func (u *UI) phoneGiveTabBack() {
	if u.phone.tabTaken {
		u.phone.tabTaken = false
		u.cellTab().Set(u.phone.tabBefore)
	}
}
