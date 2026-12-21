package main

// 总控 in a large window, a full screen's. Who makes the window that large
// wants larger words and more of them, so everything is drawn larger
// (zoomsWide), and what a small window opens a cell for stands open: the
// nodes under 当前出口, and 分组出口 as its whole table. A group pressed
// there has its nodes beside it.

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oboo/moho/internal/i18n"
)

// wideW and wideH are the least board laid out so, wideLargeH with large text.
const wideW, wideH, wideLargeH = 1320, 730, 800

// wideZooms are how much larger a large window draws, the largest first that
// leaves wideRoomW×wideRoomH to lay out in.
var wideZooms = []float32{1.5, 1.35, 1.2, 1.1}

const wideRoomW, wideRoomH = 1330, 790

// wideLargeRoom is how much more room that is with large text, whose words
// are larger already.
const wideLargeRoom = 1.08

// wideFits is whether this app's window can have the wide board at all: a
// desktop's.
func (u *UI) wideFits() bool {
	return !onMobile && !onTV && !tabletTest && !railTest && !u.home.plain.Get()
}

func (u *UI) wideBoard(w, h float32) bool {
	least := float32(wideH)
	if u.shownSettings().LargeText {
		least = wideLargeH
	}
	return w >= wideW && h >= least && u.wideFits()
}

// wideZoom is how much larger a window w×h is drawn.
func wideZoom(w, h float32, large bool) float32 {
	if large {
		w, h = w/wideLargeRoom, h/wideLargeRoom
	}
	for _, z := range wideZooms {
		if w/z >= wideRoomW && h/z >= wideRoomH {
			return z
		}
	}
	return 1
}

// zoomsWide zooms the window as its size, size in the content's DIPs, says.
func (u *UI) zoomsWide(size ui.Reader[ui.Size]) {
	c := ui.Current()
	if onMobile || onTV || tabletTest || railTest {
		return
	}
	ui.Effect(func() {
		s, z := size.Get(), ui.Untrack(c.Zoom)
		to := float32(1)
		if u.wideFits() {
			// Rounded: the window's own size, whatever it is zoomed by.
			to = wideZoom(round(s.Width*z), round(s.Height*z), u.shownSettings().LargeText)
		}
		if to != z {
			c.SetZoom(to)
		}
	})
}

// wideWhole says whether the wide board shows all that cell id has.
func wideWhole(id string) bool { return id == "hero" || id == "groups" }

// layWide makes l the wide board, for n groups:
//
//	[出口][模式][接管][线路]
//	[节点][分组            ]
//	[    ][流量][应用][事件]
//
// A cell x open grows where it is: 分组 gives its height, down to a strip,
// and the two beside x their width. 出口 and the other row stay as they are.
func (l *boardLayout) layWide(n int, x string, large bool) {
	top, least := float32(176), float32(225)                     // the first row, and what the last keeps
	strip, side, head := float32(78), float32(200), float32(102) // 分组's height and a neighbor's width beside an open cell; 分组 without its rows
	if large {
		top, least, strip, side, head = 208, 240, 92, 230, 118
	}
	w, h := l.w, l.h
	left := min(round(w*.29), 440)
	rest := w - left - 1
	table := min(head+float32(40*max(n, 3)), h-top-least-2)
	lay := func(x string) map[string]ui.Rect {
		out := map[string]ui.Rect{"hero": {W: left, H: h}}
		first, groups := top, table
		row := func(y, rh float32, ids [3]string, a, b float32) {
			ws := [3]float32{round(rest * a), round(rest * b)}
			if at := slices.Index(ids[:], x); at >= 0 {
				ws = [3]float32{side, side, side}
				ws[at] = rest - 2*side - 2
			}
			ws[2] = rest - ws[0] - ws[1] - 2
			cx := left + 1
			for i, id := range ids {
				out[id] = ui.Rect{X: cx, Y: y, W: ws[i], H: rh}
				cx += ws[i] + 1
			}
		}
		over, under := [3]string{"mode", "takeover", "map"}, [3]string{"traffic", "apps", "events"}
		switch {
		case slices.Contains(over[:], x):
			first, groups = top+table-strip, strip
		case slices.Contains(under[:], x):
			groups = strip
		}
		row(0, first, over, .25, .29)
		out["groups"] = ui.Rect{X: left + 1, Y: first + 1, W: rest, H: groups}
		y := first + groups + 2
		row(y, h-y, under, .345, .325)
		return out
	}
	normal, final := lay(""), lay(x)
	l.wide = true
	for i, id := range l.ids {
		l.normal[i], l.final[i] = normal[id], final[id]
	}
}

// stays says whether cell i has the room it has with none open.
func (l boardLayout) stays(i int) bool { return l.final[i] == l.normal[i] }

// exitWide is 当前出口 with the nodes it can be changed to under it.
func (u *UI) exitWide(p *pal, box ui.Rect) {
	head := float32(250)
	if p.largeText {
		head = 284
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Box().Key("exit").Style(style.Width(style.Fill), style.Height(head), style.NoShrink(true)).Children(func() {
			u.exitNormal(p, ui.Rect{W: box.W, H: head})
		})
		type look struct {
			rid   string
			picks bool
		}
		ui.DynamicOn(func() look { r := u.heroRoute(); return look{r, u.flowPicks(u.snap.Get().Mode, r)} }, func(l look) {
			if !l.picks {
				return
			}
			ui.Column().Key("nodes-of:"+l.rid).Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
				u.nodePicker(p, l.rid, box.W, nil, "home")
			})
		})
	})
}

// groupsWideHead is the table's title on the wide board, and, out of rule
// mode, that the groups rest.
func (u *UI) groupsWideHead(p *pal) {
	ui.Row().Style(style.Gap(10), style.Padding(14, paneX, 0, paneX), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		cellKicker(p, "groups", groupsWord())
		ui.Show(func() bool { return u.snap.Get().Mode != "rule" }, func() {
			ui.Text(i18n.T("规则暂停，切换到规则模式后生效", "Rules are paused; the groups take effect again in rule mode")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true))
		})
	})
}

// appsWide is 应用 on the wide board: each app's connections too, and under
// it how much it takes beside the busiest.
func (u *UI) appsWide(p *pal, box ui.Rect) {
	const row = 38
	n := max(2, int((box.H-78)/row))
	peak := ui.NewMemo(func() int64 {
		most := int64(1)
		for _, a := range u.shownApps() {
			most = max(most, a.Down)
		}
		return most
	})
	pad(14).Style(style.Padding(14, paneX, 14, paneX)).Children(func() {
		boardKicker(p, "apps", appsWord(), false)
		ui.Column().Style(style.Margin(6, 0, 0, 0), style.Grow(1), style.MinHeight(0), style.Overflow(style.ClipY)).Children(func() {
			ui.Show(func() bool { return len(u.shownApps()) == 0 }, func() {
				ui.Text(u.noApps()).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Padding(6, 0))
			})
			u.appRows(func() []AppRate { a := u.shownApps(); return a[:min(len(a), n)] }, func(app string, a func() AppRate) {
				ui.Column().Key(app).Style(style.Height(row), style.Gap(5), style.Justify(style.Center), style.NoShrink(true), ui.Animate(&ui.Transition{Animation: motion, Position: true})).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Baseline)).Children(func() {
						u.share(appMatch{app}, "app:"+app, func() ui.Element {
							return ui.Text(app).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(130))
						})
						ui.Text(func() string { return a().Host }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
						ui.Text(func() string { return fmt.Sprintf(i18n.T("%d 连接", "%d conns"), a().Conns) }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
						u.share(rateMatch{app}, "rate:"+app, func() ui.Element {
							return ui.Text(func() string { return fmtRate(a().Down) }).Style(style.FontSize(textMeta), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink), style.NoWrap(true), style.NoShrink(true))
						})
					})
					appBar(p, func() AppRate { r := a(); r.Route = u.toldApart(r.Route); return r }, peak, box.W-2*paneX)
				})
			})
		})
		u.watchFoot(p, func() string { return fmt.Sprintf(i18n.T("%d 个连接", "%d connections"), u.shownFlow().conns) }, fixedColor(p.mute), i18n.T("全部 →", "All →"), u.openAllConns)
	})
}

// notesWide is 最近事件 on the wide board; what they leave of the cell shows
// the connections as they come.
func (u *UI) notesWide(p *pal, box ui.Rect) {
	const row = 26
	n := max(2, int((box.H-78)/row))
	notes := n
	if n >= 7 { // some of it is the connections' whatever happened
		notes = n - 3
	}
	live := ui.NewMemo(func() int { // how many of them, under a title as tall as a row
		left := n - max(1, min(notes, len(u.shownNotes()))) - 1
		if left < 2 {
			return 0
		}
		return left
	})
	evs := func() []keyedEvent {
		all, rid := u.events(), u.focused()
		if rid != "" {
			all = slices.DeleteFunc(slices.Clone(all), func(e Event) bool { return e.Route != rid })
		}
		return keyEvents(all[:min(len(all), live.Get())])
	}
	pad(14).Style(style.Padding(14, paneX, 14, paneX)).Children(func() {
		boardKicker(p, "events", notesWord(), false)
		ui.Column().Style(style.Margin(6, 0, 0, 0), style.Grow(1), style.MinHeight(0), style.Overflow(style.ClipY)).Children(func() {
			u.noteLines(p, notes, row)
			ui.Show(func() bool { return len(evs()) > 0 }, func() {
				ui.Row().Key("live").Style(style.Height(row), style.Align(style.End), style.Padding(0, 0, 4, 0), style.NoShrink(true)).Children(func() {
					kicker(p, i18n.T("实时连接", "Live connections"))
				})
			})
			ui.For(evs, func(e keyedEvent) string { return "live:" + e.key }, func(e keyedEvent) { u.liveLine(p, e, row) })
		})
		u.watchFoot(p, u.failedSay, u.failedCol(p), i18n.T("全部连接 →", "All connections →"), u.openAllConns)
	})
}

// liveLine is a connection as it came: when, in its group's color, whose to
// where, and the group.
func (u *UI) liveLine(p *pal, e keyedEvent, h float32) {
	col, name := p.ink2, func() string { return u.route(e.Route).Name }
	if e.Failed {
		col = p.signal
	}
	ui.Row().Key("live:"+e.key).Style(style.Gap(8), style.Height(h), style.NoShrink(true), style.Align(style.Center), style.Enter(style.Y(-4)), eventEnter).Tooltip(e.Text).Children(func() {
		ui.Text(e.Time.Format("15:04")).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(p.r(radiusTag)), style.NoShrink(true), style.Background(func() style.Color { return p.routeColor(u.toldApart(e.Route)) }))
		ui.Text(e.Text).Style(style.FontSize(textMeta), style.TextColor(col), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		ui.Text(name).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
	})
}
