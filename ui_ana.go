package main

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// anaCell is 分析: the map of where traffic goes, with how much of it goes
// now over it. Expanded, the map takes the top of the cell and the
// traffic under it: the last 90 seconds, then what a range of time carried
// by route, by exit and by site. The map's pane is one element in every
// view, so it grows and shrinks with the cell rather than being drawn anew.
// v and box are the cell's as the board built it; it builds the cell
// again when they change.
func (u *UI) anaCell(p *pal, v string, box ui.Rect) ui.Element {
	if !ui.Untrack(onPhone) {
		return ui.Column().Key("ana").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Key("map-pane").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { u.mapCell(p, v, box) })
		})
	}
	// A phone's board keeps the map and 明细 together in this cell.
	if v == "expanded" {
		return u.anaPhone(p, box)
	}
	return ui.Column().Key("ana").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Folding back from the phone's page, a pane of its own: it
		// shrinks from the height it had there (phonePaneH).
		h, _ := u.phonePaneH(v, box.H)
		ui.Box().Key("map-pane").Style(s.NoShrink(true), s.Height(h.Get)).Children(func() { u.mapCell(p, v, box) })
	})
}

// anaPhone is the expanded 分析 at a phone's width: one page that
// scrolls, the map over the traffic and 明细, each a column of its own.
//
// It opens as the desktop's does: the map grows from the height it had on
// the board, laid out at its final size, and 明细 fades in under it a
// moment later.
func (u *UI) anaPhone(p *pal, box ui.Rect) ui.Element {
	mh := min(max(box.H*.42, 220), 340)
	return ui.ScrollView().Key("ana").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Children(func() {
			h, fresh := u.phonePaneH("expanded", mh)
			ui.Box().Key("map-pane").Style(s.NoShrink(true), s.Overflow(s.Clip), s.Height(h.Get)).
				Children(func() { u.mapCell(p, "expanded", ui.Rect{X: box.X, Y: box.Y, W: box.W, H: mh}) })
			ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(p.hair))
			// Last in the column, so its fade covers nothing after it; a
			// new view's fades in, the same view made again stays.
			open := motion
			open.Delay = 110 * time.Millisecond
			var from float32 = 1
			if fresh {
				from = 0
			}
			q := animateIn(from, 1, open)
			ui.Column().Key("ana-detail").Style(s.NoShrink(true), s.Padding(14, anaPhonePad, 22, anaPhonePad), ui.LiveOpacity(q)).Children(func() {
				u.speedDetail(p)
				u.anaDetail(p, box.W-2*anaPhonePad)
			})
		})
	})
}

// phonePaneH is the height of the map's pane at a phone's width, moving to
// target, and whether the pane is a new view's. The pane is a new element
// when the view changes (the board's column, the expanded page's scroll),
// so it starts from the height the last view's pane had rather than at
// its target.
func (u *UI) phonePaneH(v string, target float32) (h *ui.Animated, fresh bool) {
	a := &u.hero.ana
	fresh = a.paneView != v
	from := target
	if fresh && a.paneH > 0 {
		from = a.paneH
	}
	a.paneView = v
	h = animateIn(from, target, motion)
	ui.Effect(func() { a.paneH = h.Get() })
	return h, fresh
}

// anaPhonePad is the phone's margin of 明细.
const anaPhonePad = 16

// anaState is what the expanded 分析 remembers: the range chosen, and what
// the app last said a range carried.
type anaState struct {
	rng   *ui.Signal[int] // an index of anaRanges
	spent *ui.Signal[Spent]
	// At a phone's width (phonePaneH): the view the map's pane was last
	// made for, and its height, as it moves.
	paneView string
	paneH    float32
}

func newAnaState() anaState {
	return anaState{rng: ui.NewSignal(0), spent: ui.NewSignalFunc(Spent{}, func(a, b Spent) bool { return reflect.DeepEqual(a, b) })}
}

var anaRanges = []time.Duration{time.Minute, 10 * time.Minute, time.Hour, 24 * time.Hour}

func anaRangeLabels() []string {
	return []string{i18n.T("1 分钟", "1 min"), i18n.T("10 分钟", "10 min"), i18n.T("1 小时", "1 hour"), i18n.T("24 小时", "24 hours")}
}

// anaHosts is how many sites 流量最多的网站 lists.
const anaHosts = 8

// spentNow is what the chosen range carried; ok is false while nothing is
// known for that range. Read in a binding, it follows both.
func (u *UI) spentNow() (Spent, bool) {
	a := &u.hero.ana
	sp := a.spent.Get()
	return sp, sp.Range == anaRanges[a.rng.Get()]
}

// askSpent asks the app what the chosen range carried: now, every second
// while the component making it lasts, and as the range changes.
func (u *UI) askSpent() {
	if u.app == nil {
		return
	}
	a := &u.hero.ana
	ask := func() { a.spent.Set(u.app.spent(anaRanges[a.rng.Peek()], anaHosts)) }
	every(time.Second, ask)
	ui.Watch(a.rng.Get, func(int, int) { ask() })
}

// speedDetail is the top of the open 流量: how fast now, and the
// last 90 seconds by route.
func (u *UI) speedDetail(p *pal) {
	ui.Column().Key("speed-detail").Children(func() {
		u.speed(p, textPage, true).Style(s.Margin(0, 0, 10, 0))
		u.sharedBars(p, 110)
		ui.Text(func() string {
			if u.hasRoutesTab() && u.snap.Get().Mode != "rule" {
				return i18n.T("最近 90 秒", "Last 90 seconds")
			}
			return i18n.T("最近 90 秒 · 按路由着色", "Last 90 seconds · Colored by route")
		}).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.Margin(6, 0, 0, 0))
	})
}

// anaDetail is 明细: today and this month, the range, and what the range
// carried by route, by exit and by site. w is the room it has.
func (u *UI) anaDetail(p *pal, w float32) {
	a := &u.hero.ana
	u.askSpent()
	phone := ui.Untrack(onPhone)
	totals := func(f string) func() string {
		return func() string {
			t := u.tick.Get()
			return fmt.Sprintf(f, fmtBytes(t.TodayDown), fmtBytes(t.TodayUp), fmtBytes(t.MonthDown))
		}
	}
	// The ledger lives in memory: a range longer than the app has been
	// counting says where it starts.
	since := func() string {
		if sp, ok := u.spentNow(); ok && sp.Since.After(time.Now().Add(-sp.Range+time.Minute)) {
			return fmt.Sprintf(i18n.T("从 %s 开始计", "Counted from %s"), sp.Since.Format("15:04"))
		}
		return ""
	}
	rng := func() ui.Element {
		return actSeg(p, a.rng, anaRangeLabels())
	}
	if phone {
		// The words over the range: on a phone they don't fit side by side.
		ui.Column().Key("ana-head").Style(s.Gap(8), s.Margin(18, 0, 0, 0), s.NoShrink(true)).Children(func() {
			kicker(p, i18n.T("明细", "Details"))
			ui.Text(totals(i18n.T("今日 ↓ %s ↑ %s · 本月 ↓ %s", "Today ↓ %s ↑ %s · This month ↓ %s"))).
				Style(s.FontSize(textBody), s.FontFeatures("tnum"), s.TextColor(p.ink2))
			ui.Show(func() bool { return since() != "" }, func() {
				ui.Text(since).Style(s.FontSize(textMeta), s.TextColor(p.mute))
			})
			rng().Style(s.AlignSelf(s.Start))
		})
	} else {
		ui.Row().Key("ana-head").Style(s.Gap(12), s.Margin(18, 0, 0, 0), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Baseline), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				p.wordOf(totals(i18n.T("明细 · 今日 ↓ %s ↑ %s · 本月 ↓ %s", "Details · Today ↓ %s ↑ %s · This month ↓ %s"))).
					Style(s.FontSize(textLabel), s.FontWeight(600), s.LetterSpacing(trackKicker), s.TextColor(p.mute), s.Shrink(1), s.MinWidth(0))
				ui.Show(func() bool { return since() != "" }, func() {
					ui.Text(since).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true)).
						Tooltip(i18n.T("Bowel 启动后才开始按时间记录流量", "Bowel records traffic by time only since it started"))
				})
			})
			rng().Style(s.NoShrink(true))
		})
	}
	// Side by side they share the width; stacked, each is as tall as it
	// is (a zero basis would fold them over each other in the scroll).
	wide := w >= 720 && !phone
	table := func(key string) ui.Element {
		e := ui.Column().Key(key)
		if wide {
			e.Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		} else if phone {
			e.Style(s.Shrink(0))
		}
		return e
	}
	byRoute := func() {
		table("ana-routes").Children(func() {
			kicker(p, i18n.T("按分组", "By group"))
			u.anaRoutes(p)
		})
	}
	byPlace := func() {
		table("ana-places").Children(func() {
			kicker(p, i18n.T("按出口", "By exit"))
			u.anaPlaces(p)
		})
	}
	if wide {
		ui.Row().Key("ana-grid").Style(s.Gap(26), s.Margin(14, 0, 0, 0), s.Align(s.Start)).Children(func() { byRoute(); byPlace() })
	} else {
		grid := ui.Column().Key("ana-grid").Style(s.Gap(18), s.Margin(14, 0, 0, 0))
		if phone {
			grid.Style(s.Shrink(0))
		}
		grid.Children(func() { byRoute(); byPlace() })
	}
	hosts := ui.Column().Key("ana-hosts").Style(s.Margin(20, 0, 0, 0))
	if phone {
		hosts.Style(s.Shrink(0))
	}
	hosts.Children(func() {
		kicker(p, i18n.T("流量最多的网站", "Busiest sites"))
		u.anaHostRows(p)
	})
}

// anaRow is a line of 明细's tables.
func anaRow(p *pal, key string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center), s.BorderColor(p.hair2), ruleT(p), s.Hover(s.Background(p.hover)))
	if ui.Untrack(onPhone) {
		return b.Style(s.MinHeight(48)) // a finger's row, as tall as its lines
	}
	return b.Style(s.Height(30))
}

func anaNote(p *pal, text string) {
	ui.Row().Style(s.Height(30), s.Align(s.Center), s.BorderColor(p.hair2), s.Margin(6, 0, 0, 0), ruleT(p)).Children(func() {
		ui.Text(text).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	})
}

// delayKey is what of a node anaDelay shows.
type delayKey struct {
	ok, tested, refused bool
	delay               int
}

// anaDelay is a node's delay at the end of a row, following node; "—"
// without a node.
func anaDelay(p *pal, node func() (NodeView, bool)) {
	ui.DynamicOn(func() delayKey {
		n, ok := node()
		return delayKey{ok, n.Tested, n.Refused, n.Delay}
	}, func(k delayKey) {
		n := NodeView{Delay: k.delay, Tested: k.tested, Refused: k.refused}
		switch {
		case !k.ok:
			ui.Text("—").Style(s.FontSize(textBody), s.TextColor(p.mute), s.MinWidth(48), s.TextAlign(s.End), s.NoShrink(true))
		case p.timedOut(n.Delay, n.Tested):
			failTag(p, fmtDelay(n), 11)
		default:
			ui.Text(fmtDelay(n)).Style(s.FontSize(textBody), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(delayColor(p, n.Delay, n.Tested)), s.MinWidth(48), s.TextAlign(s.End), s.NoWrap(true), s.NoShrink(true))
		}
	})
}

// routeNode is the node of route r, unless it goes direct.
func (u *UI) routeNode(rid string) func() (NodeView, bool) {
	return func() (NodeView, bool) {
		r := u.route(rid)
		n, ok := u.node(r.Node)
		return n, ok && !r.Direct
	}
}

// spentPeak is the most a row of 按分组 carried in the range, at least 1.
func (u *UI) spentPeak() int64 {
	sp, _ := u.spentNow()
	peak := max(1, sp.Unsorted)
	for _, v := range sp.ByRoute {
		peak = max(peak, v)
	}
	return peak
}

// spentWord is what route r carried in the range: its bytes, or for 拦截
// how many dials it refused.
func (u *UI) spentWord(r RouteView) func() string {
	return func() string {
		sp, _ := u.spentNow()
		if r.Reject {
			return fmt.Sprintf(i18n.T("拦截 %d 次", "Blocked %d×"), sp.Blocked)
		}
		return fmtBytes(sp.ByRoute[r.ID])
	}
}

// spentBar is the bar of what route r carried against the busiest.
func (u *UI) spentBar(p *pal, r RouteView) {
	ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(24), s.Height(4), s.Radius(p.r(radiusMark)), s.Background(p.hair2)).Children(func() {
		ui.Box().Style(s.Height(s.Fill), s.Radius(p.r(radiusMark)), s.Background(p.routeColor(r.ID)), s.Width(func() s.Length {
			if r.Reject {
				return s.Percent(0)
			}
			sp, _ := u.spentNow()
			return s.Percent(float32(sp.ByRoute[r.ID]) / float32(u.spentPeak()) * 100)
		}))
	})
}

// routeRate is what route rid carries now.
func (u *UI) routeRate(rid string) func() string {
	return func() string { return "↓ " + fmtRate(u.tick.Get().ByRoute[rid]) }
}

// anaRoutes is 按分组: each route's bytes in the range against the
// busiest's, what it carries now, and its node's delay; 拦截 counts what
// it refused instead. A row opens the route.
func (u *UI) anaRoutes(p *pal) {
	phone := ui.Untrack(onPhone)
	ui.Column().Style(s.Margin(6, 0, 0, 0)).Children(func() {
		ui.For(func() []RouteView { return u.snap.Get().Routes }, func(r RouteView) string { return r.ID }, func(r RouteView) {
			rid := r.ID
			b := anaRow(p, "ana-r-"+rid).OnClick(func() { u.openRoutes(rid, "") })
			if !r.Reject {
				b.Tooltip(func() string {
					return fmt.Sprintf(i18n.T("约占今日 %d%% · 此刻 ↓ %s", "About %d%% of today · Now ↓ %s"), int(r.Share*100+.5), fmtRate(u.tick.Get().ByRoute[rid]))
				})
			}
			if phone {
				// Two lines: the name and what it carried; under them the
				// bar, what it carries now and its node's delay.
				b.Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(6), s.Padding(8, 0), s.Justify(s.Center))
				b.Children(func() { u.anaRoutePhone(p, r) })
				return
			}
			b.Children(func() {
				swatch(p.routeColor(rid), 8).Style(s.NoShrink(true))
				cellClip(ui.Text(r.Name).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.Width(76), s.NoShrink(true)), r.Name)
				u.spentBar(p, r)
				ui.Text(u.spentWord(r)).Style(s.FontSize(textBody), s.FontFeatures("tnum"), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
				if r.Reject {
					ui.Box().Style(s.Width(76), s.NoShrink(true)) // no rate: its count stays in the bytes' column
				} else {
					ui.Text(u.routeRate(rid)).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.NoWrap(true), s.TextAlign(s.End), s.Width(76), s.NoShrink(true)) // as cellNum, following the rate
				}
				anaDelay(p, u.routeNode(rid))
			})
		})
		ui.Show(func() bool { sp, ok := u.spentNow(); return ok && sp.Unsorted > 0 }, func() { u.anaUnsorted(p, phone) })
	})
}

func unsortedWord() string { return i18n.T("未归类", "Unsorted") }

// anaUnsorted is the last row of 按分组: what went through connections too
// short to tell whose they were, so that the rows add up to the total.
func (u *UI) anaUnsorted(p *pal, phone bool) {
	tip := i18n.T("很快结束的连接只计入总量，分不出是哪个分组和网站", "Connections that end quickly count only in the total: their group and site are not known")
	bytes := func() string { sp, _ := u.spentNow(); return fmtBytes(sp.Unsorted) }
	bar := func() {
		ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(24), s.Height(4), s.Radius(p.r(radiusMark)), s.Background(p.hair2)).Children(func() {
			ui.Box().Style(s.Height(s.Fill), s.Radius(p.r(radiusMark)), s.Background(p.faint), s.Width(func() s.Length {
				sp, _ := u.spentNow()
				return s.Percent(float32(sp.Unsorted) / float32(u.spentPeak()) * 100)
			}))
		})
	}
	if phone {
		// No tooltip to ask for: the words are under the name.
		ui.Column().Key("ana-r-unsorted").Style(s.Gap(6), s.Padding(8, 0), s.MinHeight(48), s.Justify(s.Center), s.BorderColor(p.hair2), ruleT(p)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				swatch(p.faint, 8).Style(s.NoShrink(true))
				ui.Text(unsortedWord()).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
				ui.Text(bytes).Style(s.FontSize(textRow), s.FontFeatures("tnum"), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
			})
			ui.Text(tip).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(0, 0, 0, 18))
		})
		return
	}
	ui.Row().Key("ana-r-unsorted").Style(s.Gap(10), s.Height(30), s.Align(s.Center), s.BorderColor(p.hair2), ruleT(p)).Tooltip(tip).Children(func() {
		swatch(p.faint, 8).Style(s.NoShrink(true))
		cellClip(ui.Text(unsortedWord()).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.Width(76), s.NoShrink(true)), unsortedWord())
		bar()
		ui.Text(bytes).Style(s.FontSize(textBody), s.FontFeatures("tnum"), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
		ui.Box().Style(s.Width(76), s.NoShrink(true)) // no rate of its own
		ui.Box().Style(s.Width(48), s.NoShrink(true)) // and no node to delay it
	})
}

// anaRoutePhone is a row of 按分组 on a phone, in two lines.
func (u *UI) anaRoutePhone(p *pal, r RouteView) {
	rid := r.ID
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		swatch(p.routeColor(rid), 8).Style(s.NoShrink(true))
		ui.Text(r.Name).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
		ui.Text(u.spentWord(r)).Style(s.FontSize(textRow), s.FontFeatures("tnum"), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
	})
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(0, 0, 0, 18)).Children(func() {
		u.spentBar(p, r)
		if !r.Reject {
			ui.Text(u.routeRate(rid)).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
		}
		anaDelay(p, u.routeNode(rid))
	})
}

// exitPlace is a place traffic leaves through now, with the routes that
// leave there; the busiest route's node speaks for it.
type exitPlace struct {
	key    string
	node   NodeView
	routes []RouteView
	share  float64
}

// exitPlaces are the places the live routes leave through, busiest first:
// by city where it is known, else by node.
func (u *UI) exitPlaces() []exitPlace {
	var out []exitPlace
	at := map[string]int{}
	for _, r := range u.snap.Get().Routes {
		if r.Direct || !u.active(r.ID) {
			continue
		}
		n, ok := u.node(r.Node)
		if !ok {
			continue
		}
		k := "node:" + n.Name
		if n.Where.Place != nil {
			k = n.Where.Place.Country + "/" + n.Where.Place.City
		}
		i, seen := at[k]
		if !seen {
			i = len(out)
			at[k] = i
			out = append(out, exitPlace{key: k, node: n})
		}
		e := &out[i]
		if len(e.routes) == 0 || r.Share > e.share {
			e.node = n
		}
		e.routes = append(e.routes, r)
		e.share = max(e.share, r.Share)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].share > out[j].share })
	return out
}

// anaPlaces is 按出口: each place, the routes that use it, its node's last
// tests and its delay. A row is made again when its place changes.
func (u *UI) anaPlaces(p *pal) {
	ui.Show(func() bool { return len(u.exitPlaces()) == 0 }, func() {
		anaNote(p, i18n.T("没有经过节点的流量", "No traffic goes through a node"))
	}, func() {
		ui.Column().Style(s.Margin(6, 0, 0, 0)).Children(func() {
			ui.For(u.exitPlaces, func(e exitPlace) string { return e.key }, func(e exitPlace) {
				names := make([]string, len(e.routes))
				top := e.routes[0]
				for i, r := range e.routes {
					names[i] = r.Name
					if r.Share > top.Share {
						top = r
					}
				}
				anaRow(p, "ana-p-"+e.key).OnClick(func() { u.openRoutes(top.ID, "") }).Tooltip(e.node.Display).Children(func() {
					flagBadge(p, nodeFlag(e.node), 14)
					cellClip(ui.Text(placeName(e.node)).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.MaxWidth(110), s.NoShrink(true)), placeName(e.node))
					joined := strings.Join(names, i18n.T("、", ", "))
					cellClip(ui.Text(joined).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)), joined)
					if hist := e.node.History; len(hist) > 0 {
						hist = hist[max(0, len(hist)-10):]
						stabilityBars(p, hist, 3, 12).Style(s.NoShrink(true)).Tooltip(fmt.Sprintf(i18n.T("最近 %d 次测速", "Last %d tests"), len(hist)))
					}
					anaDelay(p, func() (NodeView, bool) { return e.node, true })
				})
			})
		})
	})
}

// anaHostRows is 流量最多的网站: the hosts that took the most in the range,
// with the program and the route.
func (u *UI) anaHostRows(p *pal) {
	hosts := func() []HostSpent {
		if sp, ok := u.spentNow(); ok {
			return sp.Hosts
		}
		return nil
	}
	ui.Show(func() bool { return len(hosts()) == 0 }, func() {
		ui.DynamicOn(func() bool { sp, ok := u.spentNow(); return ok && sp.Unsorted > 0 }, func(short bool) {
			if short {
				anaNote(p, i18n.T("这段时间的连接都很快结束，分不出是哪些网站", "Every connection in this range ended too quickly to tell its site"))
				return
			}
			anaNote(p, i18n.T("这段时间没有记录到流量", "No traffic recorded in this range"))
		})
	}, func() {
		ui.Column().Style(s.Margin(6, 0, 0, 0)).Children(func() {
			phone := ui.Untrack(onPhone)
			ui.For(hosts, func(h HostSpent) string { return h.Host }, func(h HostSpent) {
				col := p.faint
				where := h.App
				if h.Route != "" {
					col = p.routeColor(h.Route)
					where += " · " + ui.Untrack(func() RouteView { return u.route(h.Route) }).Name
				}
				if phone {
					// Two lines: the site and its bytes; under them who and which route.
					ui.Column().Style(s.Gap(3), s.Padding(8, 0), s.MinHeight(52), s.Justify(s.Center), s.BorderColor(p.hair2), ruleT(p)).Children(func() {
						ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
							swatch(col, 8).Style(s.NoShrink(true))
							ui.Text(h.Host).Style(s.FontSize(textRow), s.FontWeight(600), s.TextColor(p.ink), s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							ui.Text(fmtBytes(h.Bytes)).Style(s.FontSize(textRow), s.FontFeatures("tnum"), s.TextColor(p.ink), s.NoWrap(true), s.NoShrink(true))
						})
						ui.Text(where).Style(s.FontSize(textBody), s.TextColor(p.mute), s.MaxLines(1), s.Ellipsis("…"), s.Padding(0, 0, 0, 18))
					})
					return
				}
				ui.Row().Style(s.Gap(10), s.Height(30), s.Align(s.Center), s.BorderColor(p.hair2), ruleT(p)).Children(func() {
					swatch(col, 8).Style(s.NoShrink(true))
					cellClip(ui.Text(h.Host).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.Width(220), s.Shrink(1), s.MinWidth(60)), h.Host)
					cellClip(ui.Text(where).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)), where)
					cellNum(fmtBytes(h.Bytes), textBody, p.ink).Style(s.NoShrink(true))
				})
			})
		})
	})
}

// statsTrace, if set, sees where the map's stats readout was laid out.
var statsTrace func(r ui.Rect)

// mapStats is the readout at the map's top right: the live nodes' average
// delay, how many places traffic leaves through, the connections, and the
// dials that failed in the last 10 minutes.
func (u *UI) mapStats(p *pal, open bool) ui.Element {
	right := float32(20)
	if open { // beside its ×
		right = paneX + 32
	}
	avg := func() string {
		sum, n := 0, 0
		for _, e := range u.exitPlaces() {
			for _, r := range e.routes {
				if nd, ok := u.node(r.Node); ok && nd.Tested && nd.Delay > 0 {
					sum, n = sum+nd.Delay, n+1
				}
			}
		}
		if n == 0 {
			return "—"
		}
		return fmt.Sprintf("%d ms", (sum+n/2)/n)
	}
	stat := func(label string, value func() string, col func() s.Color, tip string) {
		e := ui.Column().Style(s.Gap(1), s.Align(s.End)).Children(func() {
			ui.Text(label).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.NoWrap(true))
			ui.Text(value).Style(s.FontSize(textRow), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(col), s.NoWrap(true))
		})
		if tip != "" {
			e.Tooltip(tip)
		}
	}
	ink := fixedColor(p.ink)
	return ui.Row().Key("map-stats").Style(s.Position(s.Absolute), s.Right(right), s.Top(16), s.Gap(18)).Children(func() {
		stat(i18n.T("平均延迟", "Avg delay"), avg, ink, i18n.T("正在用的节点的平均延迟", "Average delay of the nodes in use"))
		stat(i18n.T("出口", "Exits"), func() string { return itoa(len(u.exitPlaces())) }, ink, i18n.T("流量此刻从几个地方出去", "How many places traffic leaves through now"))
		stat(i18n.T("连接", "Conns"), func() string { return itoa(u.tick.Get().Active) }, ink, "")
		stat(i18n.T("失败", "Failed"), func() string { return itoa(u.tick.Get().Failed) }, func() s.Color {
			if u.tick.Get().Failed > 0 {
				return p.signal
			}
			return p.ink
		}, i18n.T("最近 10 分钟连不上的连接", "Connections that failed in the last 10 minutes"))
	})
}
