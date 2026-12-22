package main

// The phone's node rows: a source's nodes (provPhoneNode) and a route
// group's (pickNode). Both are the same two lines, so that what one looks
// for is read straight down the list:
//
//	flag  name  [in use]                   259 ms
//	place [by name]  protocol   ▁▃▅▇        65 ms
//
// Every part has a place of its own whether or not a node has it ("—"),
// and every row is as high as the next. What the two numbers are is said
// once, over them, where it stays as the rows scroll (phoneNodeHead).

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// The rows' sizes: the name and the delay large, the rest small, and the
// lines as high whatever face a name falls back to.
const (
	phoneNodeBig   = phoneTextBody
	phoneNodeSmall = phoneTextLabel
	phoneNodeLine1 = 22
	phoneNodeLine2 = 18
	phoneNodeGap   = 2
	phoneNodePad   = 7
)

// phoneHistW is the recent tests' width: phoneHistN bars and the gaps
// between them. phoneNodeTextW is the least the place, its tag and the
// protocol keep beside them: where they would have less, the bars go.
const (
	phoneHistN     = 12
	phoneHistBar   = 3
	phoneHistSpace = 2
	phoneHistW     = phoneHistN*(phoneHistBar+phoneHistSpace) - phoneHistSpace
	phoneHistH     = 12
	phoneNodeTextW = 128
	phoneNodeNameW = 136 // under this only the name and the place show
	phoneNodeMarkW = 170 // and under this "In use" would cut most names
)

// phoneNodeCols is what the rows of one list lay out by: the same for all
// of them, worked out from the list's width and not from a node.
type phoneNodeCols struct {
	num  float32 // the two numbers' column
	down float32 // the download speed's, 0 without one
	hist bool    // whether the recent tests have room
	dot  bool    // no room for "In use" in words
	slim bool    // no room but for the name and the place: the rest goes short
	fold bool    // an order's ↑ and ↓ left the name their room (phonePickMoves)
}

// phoneNodeColsFor are the columns of rows whose lines have room to fill,
// with a download speed on them or not.
func phoneNodeColsFor(p *pal, room float32, downloads bool) phoneNodeCols {
	c := ui.Current() // whose face the rows are set in
	wide := func(size float32, weight int, words ...string) float32 {
		w := float32(0)
		for _, s := range words {
			w = max(w, c.ShapeText(s, p.face(style.Of(style.FontSize(p.measureSize(size)), style.FontWeight(weight), style.FontFeatures("tnum"))), 0).Width)
		}
		return float32(int(w) + 2)
	}
	// A failure is said in a word, longer in some languages than a number.
	fail := wide(phoneNodeSmall, 700, p.cap(failWord(false)), p.cap(failWord(true)))
	if p.console {
		fail += 10 // failTag's padding
	}
	cols := phoneNodeCols{num: max(wide(phoneNodeBig, 600, "8888 ms"), fail, wide(phoneNodeSmall, 600, phoneViaWord(), phonePingWord()))}
	room -= cols.num + space2
	cols.dot = room < p.measureSize(phoneNodeMarkW)
	cols.slim = room < p.measureSize(phoneNodeNameW)
	if downloads {
		cols.down = wide(phoneNodeSmall, 400, "888 Mbps", "8.8 Gbps")
		room -= cols.down + space2
	}
	cols.hist = room-phoneHistW-space2 >= p.measureSize(phoneNodeTextW)
	return cols
}

// phoneNodeH is a row's height, its rule included.
func phoneNodeH(p *pal) float32 {
	return p.measureSize(phoneNodeLine1) + phoneNodeGap + p.measureSize(phoneNodeLine2) + 2*phoneNodePad
}

func phoneViaWord() string  { return i18n.T("经节点", "Via node") }
func phonePingWord() string { return i18n.T("直连 Ping", "Direct ping") }

// phoneNodeHead is the line over the rows that names their numbers, each
// where the rows have it. lead is what it has at the left, and tail the
// width of what the rows have after the numbers. What is pressed on it is
// not the row it hides, which a press it doesn't take would go on to.
func phoneNodeHead(p *pal, cols phoneNodeCols, tail float32, lead func()) ui.Element {
	word := func(s string, weight int, col style.Color) ui.Element {
		return ui.Text(s).Style(style.FontSize(phoneNodeSmall), style.FontWeight(weight), style.TextColor(col), style.NoWrap(true), style.TextAlign(style.End))
	}
	return tableHeadRule(ui.Row().Style(style.MinHeight(phoneTap), style.Gap(space2), style.Align(style.Center)), p).OnPointer(func(ui.PointerEvent) {}).Role(ui.RoleNone).Children(func() {
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center)).Children(lead)
		ui.Column().Style(style.NoShrink(true), style.Align(style.End)).Children(func() {
			word(phoneViaWord(), 600, p.ink)
			ui.Row().Style(style.Gap(space2)).Children(func() {
				if cols.down > 0 {
					word(i18n.T("下载", "Down"), 400, p.mute)
				}
				word(phonePingWord(), 400, p.mute).Style(style.Width(cols.num))
			})
		})
		if tail > 0 {
			ui.Box().Style(style.Width(tail), style.NoShrink(true))
		}
	})
}

// phoneNode is a node as the rows show it.
type phoneNode struct {
	n     NodeView
	cols  phoneNodeCols
	flag  bool
	off   bool               // taken out of use
	why   string             // in place of the second line's words: why it can't be used
	on    bool               // in use now
	used  func() bool        // or whether it is, followed
	from  string             // the source it is from, "" when that goes without saying
	name  func(e ui.Element) // what else the name does
	words bool               // no test, and no UDP, are said in words (pickRow)
	test  bool               // a test runs
	down  bool               // a download test runs
}

// phoneNodeCells are a row's two lines. The numbers are named for a screen
// reader, which doesn't see the head over them.
func phoneNodeCells(p *pal, it phoneNode) {
	n, cols := it.n, it.cols
	// soft is small text cut short where there's no room for it; with
	// grow it has the room the rest of its line leaves.
	soft := func(s string, col style.Color, grow float32) ui.Element {
		basis := style.Basis(style.Auto)
		if grow > 0 {
			basis = style.Basis(0)
		}
		return ui.Text(s).Style(style.FontSize(phoneNodeSmall), style.TextColor(col), style.MaxLines(1), style.Ellipsis("…"), style.Grow(grow), basis, style.MinWidth(0))
	}
	number := func(s string, size float32, weight int, col style.Color) ui.Element {
		return ui.Text(s).Style(style.FontSize(size), style.FontWeight(weight), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true), style.TextAlign(style.End), style.Width(cols.num), style.NoShrink(true))
	}
	bare := it.off || it.why != "" // no node behind it: nothing was measured
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.Gap(phoneNodeGap)).Children(func() {
		ui.Row().Style(style.Height(p.measureSize(phoneNodeLine1)), style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			if it.flag {
				flagBadge(p, nodeFlag(n), 14)
			}
			name := ui.Text(n.Display).Style(style.FontSize(phoneNodeBig), style.FontWeight(600), style.TextColor(p.ink), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			if it.off {
				name.Style(style.FontWeight(500), style.TextColor(p.mute))
			}
			it.name(name)
			// Its state stands by the name, in words: no line of its own,
			// nor a color alone.
			on := func() {
				if word := i18n.T("在用", "In use"); cols.dot {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(radiusPill), style.NoShrink(true), style.Background(p.ink)).Label(word)
				} else {
					tag(p, word, p.ink)
				}
			}
			switch {
			case it.off:
				tag(p, i18n.T("不使用", "Not in use"), p.mute)
			case it.on:
				on()
			case it.used != nil:
				ui.Show(it.used, on)
			}
			ui.Spacer()
			via, col := fmtDelay(n), delayColor(p, n.Delay, n.Tested)
			switch {
			case bare:
				via, col = "—", p.mute
			case n.Tested && n.Delay <= 0:
				ui.Row().Style(style.Width(cols.num), style.NoShrink(true), style.Justify(style.End)).Children(func() {
					failedDelay(p, n, phoneNodeSmall).Label(phoneViaWord() + " " + via)
				})
				return
			case it.words && !n.Tested:
				number(untestedWord(), phoneNodeSmall, 400, p.mute).Label(phoneViaWord() + " " + untestedWord())
				return
			}
			number(via, phoneNodeBig, 600, col).Label(phoneViaWord() + " " + via)
		})
		ui.Row().Style(style.Height(p.measureSize(phoneNodeLine2)), style.Gap(space2), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			// The place, and how sure it is; then the protocol and the
			// source, which have the room left and give way first.
			rest := strings.TrimSpace(protoShort(n.Type) + "\u2002" + it.from)
			switch {
			case it.why != "":
				rest = it.why
			case it.off:
				rest = "—"
			case n.MissingDialer != "":
				soft(fmt.Sprintf(i18n.T("经 %s", "via %s"), n.MissingDialer), p.signal, 0)
				rest = placeName(n) + "\u2002" + rest
			case it.words: // whose it is comes first: the list has every provider's
				rest = it.from + "\u2002" + protoShort(n.Type)
				if !n.UDP { // which is said beside it, and leaves room for no more
					rest = it.from
				} else if n.Where.Place != nil && !strings.Contains(n.Display, placeName(n)) {
					rest += "\u2002" + placeName(n)
				}
			default:
				soft(placeName(n), p.ink2, 0)
				// Measured is as it should be, and goes without saying; a
				// place not known says so itself.
				if n.Where.Place != nil && n.Where.Source != "probe" {
					locTag(p, n.Where.Source)
				}
			}
			if cols.slim && !bare {
				rest = ""
			}
			if it.words && cols.slim && !bare {
				rest = it.from
			}
			soft(rest, p.mute, 1)
			if it.words && !n.UDP && !bare {
				soft(noUDPWord(), p.warn, 0).Style(style.NoShrink(true))
			}
			if cols.hist {
				phoneHistory(p, n.History, it.test)
			}
			if cols.down > 0 {
				col := p.ink2
				if n.Download == nil || n.Download.Failed {
					col = p.mute
				}
				if n.Download == nil && it.down {
					col = p.mute.Alpha(.5)
				}
				cellNum(fmtMbps(n.Download), phoneNodeSmall, col).Style(style.Width(cols.down), style.NoShrink(true))
			}
			// A composite node's would be one of its nodes' alone.
			ping := fmtMs(n.Ping, !bare && !n.Composite && n.Ping > 0)
			number(ping, phoneNodeSmall, 400, p.mute).Label(phonePingWord() + " " + ping)
		})
	})
}

// phoneHistory is a node's last tests as bars, the latest at the right:
// the taller the faster, on one scale for every node, so that rows compare.
// One that failed has no bar but a dot on the line, and one not made yet a
// faint stroke. While a test runs a plain bar stands in their place.
func phoneHistory(p *pal, hist []int, testing bool) {
	hist = hist[max(0, len(hist)-phoneHistN):]
	box := ui.Box().Style(style.Width(phoneHistW), style.Height(phoneHistH), style.NoShrink(true))
	if len(hist) > 0 {
		box.Label(provHistWord(hist))
	} else {
		box.AccessHidden(true)
	}
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		if testing {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 5, W: r.W, H: 5}, p.mute.Alpha(.2), p.r(2.5))
			return
		}
		none := phoneHistN - len(hist)
		for i := range phoneHistN {
			h, col := float32(1), p.hair
			if i >= none {
				if d := hist[i-none]; d > 0 {
					h, col = phoneHistBarH(d), delayColor(p, d, true).Alpha(.8)
				} else {
					h, col = phoneHistBar, p.signal
				}
			}
			pt.Fill(ui.Rect{X: r.X + float32(i)*(phoneHistBar+phoneHistSpace), Y: r.Y + r.H - h, W: phoneHistBar, H: h}, col, min(1, h/2))
		}
	})
}

// phoneHistBarH is the height of the bar of a test that took ms: whole up
// to 50 ms, and down to what still reads as a bar at 800.
func phoneHistBarH(ms int) float32 {
	return min(phoneHistH, max(phoneHistBar+2, phoneHistH*(1-float32(ms-50)/1300)))
}

// phoneUsedBy are the names of the route groups that use node now.
func (u *UI) phoneUsedBy(node string) string {
	var names []string
	for _, r := range u.snap.Peek().Routes {
		if r.Node != "" && r.Node == node {
			names = append(names, r.Name)
		}
	}
	return strings.Join(names, i18n.T("、", ", "))
}

// phonePickRows are the node picker's rows on a phone: list's, with what
// they lay out by, from the window's width less what stands beside their
// lines.
func (u *UI) phonePickRows(p *pal, list *ui.Memo[pickList]) func() []pickRow {
	c := ui.Current()
	return phonePickRowsIn(p, list, func() float32 { return c.Size().Get().Width })
}

// phonePickRowsIn is phonePickRows in a list width wide.
func phonePickRowsIn(p *pal, list *ui.Memo[pickList], width func() float32) func() []pickRow {
	rows := ui.NewMemoFunc(func() []pickRow {
		out := slices.Clone(list.Get().rows)
		w := width()
		var cols phoneNodeCols
		for i := range out {
			switch it := &out[i]; it.kind {
			case "cols": // over the rows, which are all alike
				room := w - 2*nodeRowX - phonePickTail(*it)
				if it.byOrder {
					room -= 14 + nodeGap // its place
				}
				cols = phoneNodeColsFor(p, room, it.downloads)
				if it.byOrder && cols.slim {
					cols = phoneNodeColsFor(p, room+nodeActW-pickActW(true), it.downloads)
					cols.fold = true
				}
				it.cols = cols
			case "node":
				it.cols = cols
			}
		}
		return out
	}, func(a, b []pickRow) bool { return reflect.DeepEqual(a, b) })
	return rows.Get
}

// phonePickTail is the width of what a row of the picker has after its
// numbers, the gaps before it included: the tick while picking, and the
// actions in 顺序备用.
func phonePickTail(it pickRow) float32 {
	w := float32(0)
	if it.picking {
		w += nodeMarkW + nodeGap
	}
	if it.byOrder {
		w += pickActW(it.cols.fold) + nodeGap
	}
	return w
}

// pickActW is the width of the actions in 顺序备用: ↑ ↓ ×, or folded × alone.
func pickActW(fold bool) float32 {
	if fold {
		return 26
	}
	return nodeActW
}

// phonePickMoves makes sheet, which moves a node in group rid's order where
// its row has no room for ↑ and ↓, and returns what opens it for a node.
// The focus goes back to the row's grip as the row moves.
func (u *UI) phonePickMoves(p *pal, rid, sheet string) func(node string) {
	open, of := phoneSheetOpen(sheet), ui.NewSignal("")
	ui.DynamicOn(of.Get, func(node string) {
		if node == "" {
			return
		}
		title := display(node)
		if n, ok := u.nodeNow(node); ok {
			title = n.Display
		}
		move := func(by int) func() {
			return func() {
				u.draftPolicy(rid, func(q *routes.Policy) { q.ShiftOrder(node, by) })
				u.focusOrder(rid, node, "grip")
			}
		}
		phoneActions(p, open, title, "", func() []phoneAction {
			order := u.policy(rid).Order
			at := slices.Index(order, node)
			return []phoneAction{
				{label: i18n.T("上移", "Move up"), off: at <= 0, run: move(-1)},
				{label: i18n.T("下移", "Move down"), off: at < 0 || at == len(order)-1, run: move(1)},
			}
		})
	})
	return func(node string) {
		of.Set(node)
		open.Set(true)
	}
}

// phonePickSortKeys are the orders the picker's nodes can have, as
// sortNodes takes them, and phonePickSortWords what they are called: the
// numbers' as the head calls them.
func phonePickSortKeys(downloads bool) []string {
	keys := []string{"source", "name", "", "ping"}
	if downloads {
		keys = append(keys, "down")
	}
	return keys
}

func phonePickSortWord(key string) string {
	switch key {
	case "source":
		return i18n.T("来源顺序", "Source order")
	case "name":
		return i18n.T("名称", "Name")
	case "ping":
		return phonePingWord()
	case "down":
		return i18n.T("下载", "Down")
	}
	return phoneViaWord()
}

// phonePickSorts is sheet, which the picker's head opens, of the orders to
// choose from. It is made beside the list: the head is made again as the
// order changes, and would take it away as it closes.
func (u *UI) phonePickSorts(p *pal, sheet string, list *ui.Memo[pickList]) {
	h := &u.home
	phonePick(p, phoneSheetOpen(sheet), i18n.T("排序", "Sort"), func() []phoneOpt {
		rows := list.Get().rows
		downloads := slices.ContainsFunc(rows, func(r pickRow) bool { return r.downloads })
		var opts []phoneOpt
		for _, k := range phonePickSortKeys(downloads) {
			opts = append(opts, phoneOpt{ID: "by:" + k, Label: phonePickSortWord(k)})
		}
		return opts
	}, func() string { return "by:" + h.sortBy.Get() }, func(id string) { h.setNodeSort(strings.TrimPrefix(id, "by:")) })
}

// phonePickHead is the picker's head on a phone: the order the nodes are
// in, pressed to choose another, and the numbers' names.
func (u *UI) phonePickHead(p *pal, sheet string, it pickRow) {
	open := phoneSheetOpen(sheet)
	phonePickHeadOn(p, it, func(b ui.Element) { b.OnClick(func() { open.Set(true) }) })
}

// phonePickHeadOn is phonePickHead, what the order's button opens set by
// opens.
func phonePickHeadOn(p *pal, it pickRow, opens func(b ui.Element)) ui.Element {
	by := phonePickSortWord(it.sortBy)
	// The detail's sheet behind it hides the rows it pins over.
	return phoneNodeHead(p, it.cols, max(0, phonePickTail(it)-nodeGap), func() {
		b := ui.ButtonBase().Key("sort").Style(style.Direction(style.Horizontal), style.MinHeight(phoneTap), style.MinWidth(phoneTap), style.Shrink(1), style.Gap(4), style.Align(style.Center), style.Justify(style.Start)).
			Label(i18n.T("排序", "Sort") + ", " + by)
		opens(b)
		b.Children(func() {
			if it.cols.slim {
				sortMark(it.sortBy == "name" || it.sortBy == "source", p.ink)
			} else {
				ui.Text(i18n.T("排序", "Sort")).Style(style.FontSize(phoneNodeSmall), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
			}
			ui.Text(by).Style(style.FontSize(phoneNodeSmall), style.FontWeight(600), style.TextColor(p.ink), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			chevron(p.mute, false)
		})
	}).Key("\x00cols").Style(style.Padding(0, nodeRowX), style.Background(p.sheet))
}

// phonePickCells are a node's lines in the picker on a phone, and while a
// range is picked its tick.
func phonePickCells(p *pal, it pickRow) {
	cell := phoneNode{n: it.n, cols: it.cols, flag: true, from: it.from, words: it.words, test: it.testing, down: it.downloading,
		on: it.on,
		name: func(e ui.Element) {
			if it.picked && it.except {
				e.Style(style.Strikethrough(true))
			}
			shimmer(e.Tooltip(it.n.Display), it.sw, p)
		}}
	if it.gone {
		cell.why = goneWord(it)
	}
	phoneNodeCells(p, cell)
	if it.picking {
		ui.Row().Style(style.Width(nodeMarkW), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
			if it.picked && !it.except {
				ui.Icon(checkIcon).Style(style.Width(13), style.Height(13), style.TextColor(p.ink))
			}
		})
	}
}
