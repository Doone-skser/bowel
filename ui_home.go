package main

// 今日: one board of cells. Clicking a cell grows it in place while the
// others are squeezed into summaries that fit their new size (never
// truncated). Every view of a cell is laid out at the size the cell will
// have when the morph ends, so nothing reflows on the way; the view's
// clip reveals it, and views come and go like drawers (Enter and Exit).
// Shared pieces (the cell's title, the exit's name, an app's) carry a
// Match, and fly from where they showed in the view going to where the
// view coming puts them.

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// homeUI is the board's state: what the views follow is in signals, set
// in handlers; the rest is kept by the handlers and the views that own it.
type homeUI struct {
	x      *ui.Signal[string] // the expanded cell, "" for none
	sub    *ui.Signal[string] // the group the routes cell shows, "" for the first
	dtab   *ui.Signal[string] // the group's tab: "" its strategy, "rules" its rules
	region *ui.Signal[string] // node picker filter: "", a country, or "?"
	query  *ui.Signal[string]
	// The open group's header folds its title away while its body is
	// scrolled down, and back as it is scrolled up (headFolds): dsc is
	// the body's scroll, as it last built, dscWas the one read the frame
	// before, dscY where it was at the last move read, and titleH the
	// title's height, unfolded, as last laid out, which it folds from.
	dsc, dscWas *ui.ScrollState
	dscY        float32
	dfold       bool
	titleH      float32
	// sortBy is the column the node picker's nodes are ordered by: "" the
	// route's main target (fastest first), "name", "ping", "down" or
	// "source" (the providers' order, then each provider's own node order).
	sortBy *ui.Signal[string]
	// nodeHold is whether the pointer is on the node picker's list, and
	// nodeHeld its nodes as last listed, by name: held, the nodes keep
	// their order as delays come in (holdOrder), and sort again once it
	// leaves. heldFor is the route and order they were sorted for.
	nodeHold *ui.Signal[bool]
	nodeHeld []string
	heldFor  string
	// picking is the route whose 自动最快 range is being picked by hand:
	// its node list then has every node the regions and sources allow,
	// and a click ticks one instead of fixing on it.
	picking *ui.Signal[string]
	// pickOrder is the picking list's order of nodes, kept from when the
	// picking began: ticking a node, and the results that come back while
	// it is ticked, change the numbers and not where a row is (#376).
	// pickFor is the route it belongs to, and pickSortBy is the order it
	// was frozen with.
	pickOrder  []string
	pickFor    string
	pickSortBy string
	// The 地区 row: the common regions being chosen.
	regionsEdit *ui.Signal[bool]
	// 测速's menu in the node list: delay or downloads.
	testOpen bool
	// The test sites dialog of the route being looked at.
	targetsOpen *ui.Signal[bool]
	targetsNew  *ui.Signal[string]
	targetsErr  *ui.Signal[string]
	// The download test's dialog: open while it asks, with what it would
	// test.
	bwOpen *ui.Signal[bool]
	bwPlan bandwidthPlan
	tools  toolsUI // the developer tools' preview before a write, and the tests' results
	// devOpen: 开发者配置's rows are unfolded on the board.
	devOpen *ui.Signal[bool]
	// paused holds 刚刚's events as they were when it was paused; nil while
	// they run.
	paused *ui.Signal[[]Event]
	// colScroll is the one column's scroll (columnBoard), as a tablet held
	// upright has it; colY where it was as a cell opened, which the open
	// board is laid at, so the cells fly from where they showed and back.
	colScroll *ui.ScrollState
	colY      *ui.Signal[float32]
	// board is the board's layout as its size and open cell have it; nil
	// until the board is made.
	board *ui.Memo[boardLayout]
	// listFrom is the board's width of 路由组 as it opens, which its
	// list narrows from; 0 once it has.
	listFrom float32
	// listIn is how far what 路由组's list has that the board's lacks
	// has come in, 0 to 1 (slideIn).
	listIn float32
	hist   *ui.Signal[[]Tick] // the last 90 seconds
	plain  *ui.Signal[bool]   // a large window keeps the small one's board
	// focus is the group 总控's right side shows alone, "" for all of
	// them (ui_control.go).
	focus *ui.Signal[string]
	// evAll: the open 最近事件 lists every connection rather than what
	// matters.
	evAll *ui.Signal[int]
	// The expanded map's cards: the view they came in for, till they have
	// faded after it.
	cardsAt time.Time

	pinch homePinch // the touchpad pinch going on (ui_pinch.go)
}

func newHomeUI() homeUI {
	return homeUI{
		x: ui.NewSignal(""), sub: ui.NewSignal(""), dtab: ui.NewSignal(""),
		region: ui.NewSignal(""), query: ui.NewSignal(""), sortBy: ui.NewSignal(""),
		nodeHold: ui.NewSignal(false), picking: ui.NewSignal(""), regionsEdit: ui.NewSignal(false),
		targetsOpen: ui.NewSignal(false), targetsNew: ui.NewSignal(""), targetsErr: ui.NewSignal(""),
		bwOpen: ui.NewSignal(false), devOpen: ui.NewSignal(false),
		paused: ui.NewSignalFunc[[]Event](nil, nil),
		plain:  ui.NewSignal(false),
		hist:   ui.NewSignalFunc[[]Tick](nil, nil),
		focus:  ui.NewSignal(""), evAll: ui.NewSignal(0),
		colScroll: ui.NewScrollState(), colY: ui.NewSignal[float32](0),
	}
}

// open opens cell x on group sub ("" for its first), with the node
// picker's search and region cleared; in one column, over the page where
// it is scrolled to.
func (h *homeUI) open(x, sub string) {
	if h.layout().column && h.x.Peek() == "" {
		h.colY.Set(h.colScroll.Y())
	}
	h.x.Set(x)
	h.sub.Set(sub)
	h.query.Set("")
	h.region.Set("")
}

// fold puts the open cell back, as × does.
func (h *homeUI) fold() {
	h.x.Set("")
	h.sub.Set("")
}

// layout is the board's layout as it stands, read once.
func (h *homeUI) layout() boardLayout {
	if h.board == nil {
		return boardLayout{}
	}
	return h.board.Peek()
}

func (h *homeUI) pushTick(t Tick) {
	h.hist.Update(func(hist []Tick) []Tick {
		// A new slice each time: the one a reader holds stays as it was.
		hist = hist[max(0, len(hist)-89):len(hist):len(hist)]
		return append(hist, t)
	})
}

// moved says whether any second of the history carried traffic.
func (h *homeUI) moved() bool {
	for _, t := range h.hist.Get() {
		if t.Down > 0 || t.Up > 0 {
			return true
		}
	}
	return false
}

// Matches: identities shared between a cell's views.
type exitMatch struct{ route string }
type modeMatch struct{}
type entryMatch struct{ id string }
type modeWordMatch struct{ mode string }
type routeNameMatch struct{ route string }
type swatchMatch struct{ route string }
type speedMatch struct{}
type appMatch struct{ app string }
type heroStateMatch struct{}
type heroSwitchMatch struct{}
type logoMatch struct{}
type delayMatch struct{ route string }
type rateMatch struct{ app string }
type eventMatch struct{ key string }
type kickMatch struct{ cell string }
type boxMatch struct{ key string }

// fly is the transition of a piece shared between views, m its Match: it
// comes from where the piece of the same Match showed, fading in over it
// as that fades out, scaled rather than laid out again on the way, so a
// name keeps its line as it grows from a strip's to the open cell's.
func fly(m any) style.Attr {
	return ui.Animate(&ui.Transition{Animation: motion, Match: m, Fly: true, ScaleContent: true})
}

// stay is fly for a piece of a squeezed cell's view: it eases from where
// the piece of the same Match showed, but under its cell's clip, so that
// what moves as a neighbor opens never paints over that neighbor.
func stay(m any) style.Attr {
	return ui.Animate(&ui.Transition{Animation: motion, Match: m, ScaleContent: true})
}

// stayed builds a piece with stay.
func stayed(m any, build func() ui.Element) ui.Element {
	return build().Style(stay(m))
}

// foldOut is how long a view takes to fold away.
const foldOut = 200 * time.Millisecond

var morphText = ui.ContentTransition{Morph: true}

// scrollShares fills sc, a scroll, with body. The shared pieces in it fly
// from where they show, scrolled, so there is nothing more to it; kept
// for the views that mark their scrolls.
func scrollShares(sc ui.Element, body func()) ui.Element {
	return sc.Children(body)
}

// withShareScroll builds body, for a scroll that tracks st already: see
// scrollShares.
func withShareScroll(st *ui.ScrollState, body func()) {
	body()
}

// share builds a piece of key, shared between the views of the cell, in
// place; m is its Match, with which it flies between them.
func (u *UI) share(m any, key string, build func() ui.Element) ui.Element {
	return build().Style(fly(m))
}

// shareMark is share for a group's color mark: it changes size rather
// than scaling, as a box does, so that the compact view's bar down the
// side and the rows' square swatch turn into each other.
func (u *UI) shareMark(rid string, build func() ui.Element) ui.Element {
	return build().Style(ui.Animate(&ui.Transition{Animation: motion, Match: swatchMatch{rid}, Fly: true}))
}

// shareBox is share for a row's box, the piece that fills it: it takes
// the old box's size and eases to the new one's rather than scaling, so
// that a row's line travels and stretches as one piece, as the
// prototype's card ghosts do, while the row's words fly with share.
func (u *UI) shareBox(key string, build func() ui.Element) {
	build().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
		ui.Animate(&ui.Transition{Animation: motion, Match: boxMatch{key}, Fly: true})).IgnoreInput(true).AccessHidden(true)
}

// rowLine is a route row's box: its line under it.
func rowLine(p *pal) func() ui.Element {
	return func() ui.Element {
		return ui.Box().Style(style.BorderColor(p.hair2), ruleB(p))
	}
}

// ---- Layout ----

type cell struct {
	id   string
	rows []int // rows 1–4
	cols []int // columns 1–3
}

// The board, in the order it is read: top left the switch, whether it
// takes over and where traffic leaves (主控), beside the map; under it how
// it takes over, the proxy's ways (开发者配置), beside the route groups;
// along the bottom the traffic and who is using it.
//
//	[主控][map ][map ]
//	[主控][map ][map ]
//	[代理][分组][分组]
//	[代理][分组][分组]
//	[代理][流量][连接]
var cells = []cell{
	{"hero", []int{1, 2}, []int{1}}, {"map", []int{1, 2}, []int{2, 3}},
	{"takeover", []int{3, 4, 5}, []int{1}}, {"routes", []int{3, 4}, []int{2, 3}},
	{"traffic", []int{5}, []int{2}}, {"apps", []int{5}, []int{3}},
}

const mapCellAt = 1 // the map's place in cells

const sqRow, sqCol = 78, 190

// shortBoard is the height under which the board is a short one: a phone
// on its side, or a tablet's window as short (never the desktop's, whose
// window is 660 high at least). Its tracks, shortCols and shortRows, give
// the hero room
// and squeeze who is using it and what just happened into strips along the
// bottom (normalView), as an open cell squeezes the others.
const shortBoard = 480

// Across the board's five rows, of 600: the hero over 230, 路由组 over
// 240 (tall enough to list every group in a scroll, not squeezed into a
// strip) and the strip along the bottom 130.
var shortCols, shortRows = []float32{460, 300, 300}, []float32{150, 80, 190, 50, 130}

// columnBoard is the width under which the board, tall enough not to be
// a short one, is one column that scrolls: a tablet held upright, beside
// the rail (the phone's own home is under phoneWidth; the desktop's window
// is 960 wide at least). Two columns there left 主控's lines cut short and
// a third of the page empty under 开发者配置.
const columnBoard = 700

// columnOrder is the column's order: 主控, the map, 开发者配置, 路由组,
// 流量 and 连接.
var columnOrder = []string{"hero", "map", "takeover", "routes", "traffic", "apps"}

// columnBoxes are the cells one under the other in a board w wide, each as
// tall as it needs (路由组 every group), and the column's height.
func (u *UI) columnBoxes(w float32) (map[string]ui.Rect, float32) {
	groups := len(u.snap.Get().Routes) + 1 // and 开发者网络's
	takeH := float32(284)
	if len(u.snap.Get().Sources) > 0 {
		takeH += 48 // 下载源's row
	}
	hs := map[string]float32{
		"hero": 340, "map": max(260, w*.5), "takeover": takeH,
		"routes":  16 + 18 + 30 + routeRowH*float32(groups) + 12,
		"traffic": 210, "apps": 250,
	}
	out := map[string]ui.Rect{}
	var y float32
	for _, id := range columnOrder {
		out[id] = ui.Rect{Y: y, W: w, H: hs[id]}
		y += hs[id] + 1
	}
	return out, y - 1
}

// boardH is the board's height in the tracks' units.
const boardH = 686

// nCols, nRows are the board's tracks.
const nCols, nRows = 3, 5

// tracks are the board's column widths and row heights (relative) for the
// state: normal, or a cell expanded. The open cell's rows share what the
// squeezed rows, strips, leave. The map is twice the traffic's height.
func (u *UI) tracks(x string) (cols, rows []float32) {
	// 主控 and the map (rows 1–2) are two fifths of the board's height;
	// under them 开发者配置 (3–5), 路由组 (3–4), and 流量 with 连接.
	cols, rows = []float32{400, 330, 330}, []float32{180, 94, 134, 138, 140}
	for _, c := range cells {
		if c.id != x {
			continue
		}
		big := (boardH - float32(nRows-len(c.rows))*sqRow) / float32(len(c.rows))
		for i := range rows {
			rows[i] = sqRow
			if slices.Contains(c.rows, i+1) {
				rows[i] = big
			}
		}
		// 主控 open picks a node from a list: it takes half of two of the
		// 接管 cell's squeezed rows too.
		if x == "hero" {
			rows[2], rows[3] = sqRow/2, sqRow/2
			rows[0] += sqRow / 2
			rows[1] += sqRow / 2
		}
		// Its columns share what the squeezed ones leave.
		wide := (1060 - float32(nCols-len(c.cols))*sqCol) / float32(len(c.cols))
		for i := range cols {
			cols[i] = sqCol
			if slices.Contains(c.cols, i+1) {
				cols[i] = wide
			}
		}
	}
	return cols, rows
}

// boxes turns tracks into cell rectangles for a board of w×h (1 DIP gaps).
func boxes(cols, rows []float32, w, h float32) map[string]ui.Rect {
	// sizes scales a to total less its gaps; at are where they start.
	sizes := func(a []float32, total float32) (out, at []float32) {
		var sum float32
		for _, v := range a {
			sum += v
		}
		gaps := float32(len(a) - 1)
		var x float32
		for _, v := range a {
			out = append(out, (total-gaps)*v/sum)
			at = append(at, x)
			x += out[len(out)-1] + 1
		}
		return out, at
	}
	cw, x := sizes(cols, w)
	rh, y := sizes(rows, h)
	out := map[string]ui.Rect{}
	for _, c := range cells {
		r := ui.Rect{X: x[c.cols[0]-1], Y: y[c.rows[0]-1]}
		for _, col := range c.cols {
			r.W += cw[col-1]
		}
		for _, row := range c.rows {
			r.H += rh[row-1]
		}
		r.W += float32(len(c.cols) - 1)
		r.H += float32(len(c.rows) - 1)
		out[c.id] = r
	}
	return out
}

// foldTakeover moves the line between 主控 and 模式与接管 down to y,
// giving 主控 what 模式与接管 gives up.
func foldTakeover(b map[string]ui.Rect, y float32) {
	hero, tk := b["hero"], b["takeover"]
	d := y - tk.Y
	if d <= 0 {
		return
	}
	hero.H += d
	tk.Y, tk.H = y, tk.H-d
	b["hero"], b["takeover"] = hero, tk
}

func abs32(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

// variant is the summary a squeezed cell shows, chosen from its size.
func variant(r ui.Rect) string {
	switch {
	case r.H < 120 && r.W < 260:
		return "mini"
	case r.H < 120:
		return "strip"
	case r.W < 260:
		return "column"
	}
	return "wide"
}

// nCells is how many cells a board has at most: 总控's. cells is shorter,
// and the ids past its end are "".
const nCells = 8

// boardLayout is the board as its size and the open cell lay it out:
// final where each cell goes, normal where it is with none open, both in
// the order of cells.
type boardLayout struct {
	final, normal [nCells]ui.Rect
	w, h          float32 // the board's size
	contentH      float32 // the column's height, as tall as the board at least
	// short: the board is a short one (shortBoard), whose route groups
	// scroll rather than fold into a row of how many more.
	short bool
	// column: the board is one column that scrolls (columnBoard), as a
	// tablet held upright has it.
	column bool
	// heroH is 主控's height in the grid, 开发者配置 unfolded: folded, it
	// is taller, and what it shows keeps this height, at its top.
	heroH float32
	// ids are the cells, in the order of final and normal. control: they
	// are 总控's (ui_control.go), the desktop's.
	ids     [nCells]string
	control bool
	// wide: 总控 as a large window has it (ui_wide.go).
	wide bool
}

// layBoard lays the board out at w×hh with cell x open ("" for none); in
// one column, x opens over the page at colY, where it was scrolled to,
// the page's size, the others staying as they are under it.
func (u *UI) layBoard(w, hh float32, x string, colY float32) boardLayout {
	if u.hasRoutesTab() {
		l := layControl(w, hh, x, colY, u.shownSettings().LargeText)
		if u.wideBoard(w, hh) {
			l.layWide(len(u.snap.Get().Routes), x, u.shownSettings().LargeText)
		}
		return l
	}
	l := boardLayout{w: w, h: hh, contentH: hh, short: hh < shortBoard}
	for i, cl := range cells {
		l.ids[i] = cl.id
	}
	cols, rows := u.tracks(x)
	ncols, nrows := u.tracks("")
	if l.short {
		if x == "" {
			cols, rows = shortCols, shortRows
		}
		ncols, nrows = shortCols, shortRows
	}
	// 开发者配置 folded, 模式与接管 is the board's last row beside 流量,
	// under the line over 流量, and 主控 has the rows above it; with another
	// cell open the line between them stays where it was. Unfolded or
	// 模式与接管 open, the grid.
	final := boxes(cols, rows, w, hh)
	normal := boxes(ncols, nrows, w, hh)
	if !l.short && !u.home.devOpen.Get() {
		foldTakeover(normal, normal["traffic"].Y)
		if x != "takeover" {
			foldTakeover(final, normal["takeover"].Y)
		}
	}
	l.column = w > 0 && w < columnBoard && hh >= shortBoard
	if !l.column {
		// 主控 lays out what it shows as the grid has it, folded or not.
		// One column has no grid: 主控 there is as tall as what it shows.
		l.heroH = boxes(ncols, nrows, w, hh)["hero"].H
	}
	if l.column {
		col, colH := u.columnBoxes(w)
		normal, final, l.contentH = col, col, max(colH, hh)
		if x != "" {
			final = maps.Clone(col)
			final[x] = ui.Rect{Y: colY, W: w, H: hh}
		}
	}
	for i, cl := range cells {
		l.final[i], l.normal[i] = final[cl.id], normal[cl.id]
	}
	return l
}

// ---- The board ----

func (u *UI) homePage(p *pal) {
	c := ui.Current()
	h := &u.home
	// A cell left open by another window's board (a tablet's, a phone's)
	// and not on this one shows none of them open.
	ui.Watch(h.x.Get, func(x, _ string) {
		if x == "" || h.board == nil {
			return
		}
		if l := h.layout(); !slices.Contains(l.ids[:], x) || l.control && !controlOpens(x) {
			c.Post(h.fold)
		}
	})
	// Opened in a small window that was then made large, where it is whole.
	ui.Watch(func() bool { return wideWhole(h.x.Get()) && h.board != nil && h.board.Get().wide }, func(whole, _ bool) {
		if whole {
			c.Post(h.fold)
		}
	})
	// 当前出口 open with no other group left to show, as in the global mode,
	// is put back.
	ui.Watch(func() bool { return h.x.Get() == "hero" && h.board != nil && h.layout().control && !u.exitOpens() }, func(gone, _ bool) {
		if gone {
			c.Post(h.fold)
		}
	})
	// Escape folds the open cell; only while one is open, so with the
	// board whole it puts the window away (view). The routes cell shows its
	// list and a group side by side, so it has no step back of its own.
	// While a rule is being edited in it, Escape is the editing's.
	// On a service's page in 分组规则, Escape goes back to the list first.
	ui.DynamicOn(func() bool { return u.onPage("home") && (h.x.Get() != "" || h.sub.Get() != "" || u.focused() != "") }, func(open bool) {
		if !open {
			return
		}
		escAway(func() {
			switch {
			case u.routes.editing.Peek() != "":
			case h.x.Peek() == "routes" && h.dtab.Peek() == "rules" && u.routes.svc.Peek() != "":
				u.popService()
			case h.x.Peek() == "" && h.focus.Peek() != "":
				h.focus.Set("")
			default:
				h.fold()
			}
		})
	})
	// The lines between the cells are the board showing through the gaps,
	// or, twisted, drawn over them.
	twisted := func() bool { return u.shownSettings().Borders == "twisted" }
	board := ui.Box().Style(style.Grow(1), style.Overflow(style.Clip), style.Background(func() style.Color {
		if twisted() {
			return p.paper
		}
		return p.hair
	}))
	// The board's size is the last frame's. A board that had no last frame
	// (the window just opened, or the page was just come back to) is the
	// window under the title bar: a size made up here would show the board
	// through the cells' end for a frame and then move every cell to its
	// place, which reads as a blank strip and a bounce.
	size, bar := board.Size(), c.TitleBar()
	lay := ui.NewMemo(func() boardLayout {
		s := size.Get()
		if s.Width <= 0 { // as titleBarHeight, which needs the window it runs in
			s = c.Size().Get()
			s.Height -= max(bar.Get().Height, 50)
		}
		return u.layBoard(s.Width, s.Height, h.x.Get(), h.colY.Get())
	})
	h.board = lay
	column := func() bool { return lay.Get().column }
	// Turned into one column, the page starts at its top; while a cell is
	// open over it, the page stays where it was.
	ui.Watch(column, func(on, was bool) {
		if on && !was {
			h.colScroll.ScrollTo(0, 0)
		}
	})
	ui.Effect(func() {
		if column() && h.x.Get() != "" {
			h.colScroll.ScrollTo(0, h.colY.Get())
		}
	})
	board.Children(func() {
		ui.Show(column, func() {
			ui.ScrollView().Key("column").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).TrackScroll(h.colScroll).Children(func() {
				ui.Box().Key("column-in").Style(style.Width(func() float32 { return lay.Get().w }), style.Height(func() float32 { return lay.Get().contentH })).
					Children(func() { u.boardCells(p, lay, twisted) })
			})
		}, func() { u.boardCells(p, lay, twisted) })
		// The gateway's automatic step, which its switch in the hero, on
		// the board or open, asks in.
		if gatewaySupported() {
			u.gwAutoDialog(p)
		}
	})
	if u.shell == "main" {
		u.mapHeadView(func() ui.Rect { return lay.Get().final[mapCellAt] }, func() bool { return u.mapUnderBar(lay.Get()) })
	}
}

// mapUnderBar says whether the map's cell is right under the title bar,
// which it then goes on behind.
func (u *UI) mapUnderBar(l boardLayout) bool {
	b := l.final[mapCellAt]
	return u.shell == "main" && !l.column && b.Y < .5 && b.H > 0
}

// boardCells are the cells, and over them, twisted, the lines and then
// the walls, as they are drawn on the cells' edges.
func (u *UI) boardCells(p *pal, lay *ui.Memo[boardLayout], twisted func() bool) {
	l := lay.Peek()
	ids := l.ids[:]
	if n := slices.Index(ids, ""); n >= 0 {
		ids = ids[:n]
	}
	for i, id := range ids {
		u.cell(p, i, id, lay)
	}
	ui.Show(twisted, func() {
		for i, id := range ids {
			u.line(p, i, id, lay)
		}
		for i, id := range ids {
			u.wall(p, i, id, lay)
		}
	})
}

// The views of a cell open top-down in place, as the old one folds up
// like a drawer at its own size, fading out quickly and as a whole before
// the shared pieces flying out of it are far.
var (
	viewOpen   = ui.Animation{Duration: motion.Duration, Ease: motion.Ease, Delay: 50 * time.Millisecond}
	viewMotion = ui.Animate(&ui.Transition{Animation: viewOpen, ClipInset: true, Opacity: true, Pose: true,
		ExitDuration: foldOut, ExitEase: ui.EaseIn, ExitDelay: -1})
	viewFold = style.Of(style.ClipInset(style.Inset{Bottom: 100, Percent: true}), style.Y(-6), style.Opacity(0))
)

func (u *UI) cell(p *pal, i int, id string, lay *ui.Memo[boardLayout]) {
	h := &u.home
	box := func() ui.Rect { return lay.Get().final[i] }
	open := func() bool { return h.x.Get() == id }
	view := func() string {
		switch x := h.x.Get(); {
		case x == id:
			return "expanded"
		case lay.Get().wide && lay.Get().stays(i): // the open one took none of its room
			return "normal"
		case x != "" && (!lay.Get().column || lay.Get().control): // in the column, the open one covers the others
			return "compact"
		}
		return "normal"
	}
	paper := p.paper
	e := ui.ButtonBase().Key(id).Group().Style(style.Position(style.Absolute),
		style.Left(func() float32 { return box().X }), style.Top(func() float32 { return box().Y }),
		style.Width(func() float32 { return box().W }), style.Height(func() float32 { return box().H }),
		style.Overflow(style.Clip), style.Background(paper), style.Hover(style.Background(paper.Mix(p.ink, .035))),
		// Open, the cell is a place, not a button.
		style.When(open, style.Background(p.sheet), style.Hover(style.Background(p.sheet)), style.Cursor(style.CursorDefault)),
		// In the column, the open one is over the others.
		style.ZIndex(func() int {
			if open() && lay.Get().column {
				return 1
			}
			return 0
		}),
		ui.Animate(&ui.Transition{Animation: motion, Colors: true, Position: true, Size: true})).
		FocusRingOffset(-3) // inside: the board clips what goes past a cell, and Tab's ring on a cell showed nowhere
	// All it has is in sight already, in a large window: nothing to open.
	whole := func() bool { l := lay.Get(); return l.wide && wideWhole(id) && l.stays(i) }
	e.Style(style.When(whole, style.Hover(style.Background(paper)), style.Cursor(style.CursorDefault)))
	e.OnClick(func() {
		switch {
		case ui.Untrack(whole):
		case h.x.Peek() != id:
			u.openCell(id)
		case id != "routes":
			// Open, a press where nothing in it answers puts it back. The
			// routes cell shows its list and a group side by side.
			h.fold()
		}
	})
	// Open, the cell is a place, not a button: what is in it must reach
	// assistive technology, which a button's insides don't.
	holds := lay.Peek().control && controlHolds(id) // what is chosen there is chosen there, not open
	ui.Effect(func() {
		if open() || holds {
			e.Role(ui.RoleRegion)
		} else {
			e.Role(ui.RoleButton)
		}
	})
	u.pinchCell(e, id)
	u.remoteCell(e, id)
	if id == "map" {
		// Open, it stays on the paper, which the title bar it goes on
		// behind has too. Under the pointer, that part lights with it.
		e.Style(style.When(open, style.Background(p.paper), style.Hover(style.Background(p.paper))))
		hot := ui.NewSignal(false)
		e.OnHover(hot.Set)
		lit := ui.NewAnimated(0, motion)
		ui.Watch(func() bool { return hot.Get() && !open() }, func(on, _ bool) {
			if on {
				lit.Set(1)
			} else {
				lit.Set(0)
			}
		})
		ui.Effect(func() {
			u.hero.head.hot = lit.Get()
			u.hero.head.repaint()
		})
	}
	e.Children(func() {
		if p.draws("cell") {
			face := ui.Box().Key("face").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).IgnoreInput(true).AccessHidden(true).
				Draw(func(pt *ui.Painter, r ui.Rect) { drawFace(pt, r, p, "cell", ui.Untrack(open), id) })
			repaintOn(face, open)
		}
		if id == "map" {
			// The map stays one view that grows; its pieces fly as the
			// others' do. It is made again for a new size, which it is
			// fitted to (mapCell).
			type at struct {
				v    string
				w, h float32
			}
			ui.DynamicOn(func() at { b := box(); return at{view(), b.W, b.H} }, func(a at) { u.anaCell(p, a.v, ui.Untrack(box)) })
			return
		}
		was := ""
		ui.DynamicOn(view, func(v string) {
			// 路由组 opening keeps its list on the screen: the list narrows
			// from the right to its column (routesExpanded) rather than the
			// board's list folding up and the new one opening top-down.
			if id == "routes" && v == "expanded" && was == "normal" {
				h.listFrom = lay.Peek().normal[i].W
			}
			was = v
			u.cellView(p, i, id, v, lay)
		})
	})
}

// cellView is view v of cell i: laid out at the size the cell will have
// when its morph ends, so nothing reflows on the way. It opens top-down
// in place, and folds up as the next one opens.
func (u *UI) cellView(p *pal, i int, id, v string, lay *ui.Memo[boardLayout]) {
	h := &u.home
	box := func() ui.Rect {
		if v == "normal" {
			return lay.Get().normal[i]
		}
		return lay.Get().final[i]
	}
	in := ui.Column().Key(v).Style(style.Position(style.Absolute), style.Left(0), style.Top(0),
		style.Width(func() float32 { return box().W }), style.Height(func() float32 { return box().H }), viewMotion)
	switch {
	case id == "routes" && v == "expanded":
		in.Style(style.Exit(viewFold)) // it narrows from the board's list: nothing to open
	case id == "routes" && v == "normal":
		in.Style(style.Enter(viewFold), style.When(func() bool { return h.x.Get() != "routes" }, style.Exit(viewFold)))
	default:
		in.Style(style.Enter(viewFold), style.Exit(viewFold))
	}
	in.Children(func() {
		// Made again only as the cell's size at rest changes, as the
		// window's does.
		size := func() ui.Rect { b := box(); return ui.Rect{W: round(b.W), H: round(b.H)} }
		ui.DynamicOn(size, func(b ui.Rect) { u.viewOf(p, id, v, b) })
	})
}

// The focused cell's wall: its edge, drawn as the logo's line, thick and
// bending. Inside the line is the cell; outside, its neighbors. Edges on the
// board's border are drawn a little inside, so that the line shows whole.
const (
	wallWidth = 2   // the line, DIPs
	wallSwing = 2.6 // how far it bends to either side of the edge
	wallWave  = 46  // DIPs from one bulge to the next, about
	wallRound = 12  // the corners' radius
	wallInk   = .5  // how strong the line is, of the ink
	wallReach = wallSwing + wallWidth/2 + 1.5
)

// wallTwist is how a wall twists in, once its cell's view has begun to
// come; it untwists at once.
var wallTwist = ui.Animation{Duration: 640 * time.Millisecond, Ease: motion.Ease, Delay: 110 * time.Millisecond}

// wall draws the wall of cell i, id: it twists in as the cell takes the
// focus and untwists as it gives it up, its bulges rolling along the edge
// as they swell or settle.
func (u *UI) wall(p *pal, i int, id string, lay *ui.Memo[boardLayout]) {
	h := &u.home
	m := float32(wallReach)
	box := func() ui.Rect { return lay.Get().final[i] }
	on := func() float32 {
		if h.x.Get() == id {
			return 1
		}
		return 0
	}
	twist := ui.NewAnimated(ui.Untrack(on), wallTwist)
	ui.Watch(on, func(v, _ float32) {
		a := wallTwist
		if v == 0 {
			a.Delay = 0
		}
		twist.Animate(v, a)
	})
	e := ui.Box().Key("wall-"+id).Style(style.Position(style.Absolute),
		style.Left(func() float32 { return box().X - m }), style.Top(func() float32 { return box().Y - m }),
		style.Width(func() float32 { return box().W + 2*m }), style.Height(func() float32 { return box().H + 2*m }),
		ui.Animate(&ui.Transition{Animation: motion, Position: true, Size: true})).
		IgnoreInput(true).AccessHidden(true)
	ui.Effect(func() {
		twist.Get()
		e.Repaint()
	})
	wp := &wallPaths{}
	e.Draw(func(pt *ui.Painter, r ui.Rect) {
		k := ui.Untrack(twist.Get)
		if k <= 0 {
			return
		}
		// Which sides are on the board's border, from the box at rest.
		l := ui.Untrack(lay.Get)
		b := l.final[i]
		left, top, right, bottom := b.X < .5, b.Y < .5, b.X+b.W > l.w-.5, b.Y+b.H > l.contentH-.5
		cell := ui.Rect{X: r.X + m, Y: r.Y + m, W: r.W - 2*m, H: r.H - 2*m}
		base := cell
		if left {
			base.X, base.W = base.X+m, base.W-m
		}
		if top {
			base.Y, base.H = base.Y+m, base.H-m
		}
		if right {
			base.W -= m
		}
		if bottom {
			base.H -= m
		}
		if key := [5]float32{base.X, base.Y, base.W, base.H, k}; key != wp.key || cell != wp.cell {
			wp.key, wp.cell = key, cell
			wp.build(cell, base, wallSwing*k, float64(1-k)*2.5*math.Pi)
		}
		// Side by side, so that each shape is a strip along an edge, not as
		// large as the cell: the shapes are rasterized anew as they change.
		// The line is opaque once k >= 0.5, so drawing it as a polyline keeps
		// it off the shared mask atlas on the GPU.
		ink := p.sheet.Mix(p.ink, wallInk).Alpha(min(1, 2*k))
		inside := p.sheet
		if id == "map" {
			inside = p.paper // the open map's ground (cell)
		}
		for i := range 4 {
			pt.FillPath(&wp.out[i], p.paper.Alpha(k))
			pt.FillPath(&wp.in[i], inside.Alpha(k))
		}
		w := wallWidth * (.5 + .5*k)
		for i := range 4 {
			if ink.A == 255 {
				pt.StrokePolyline(wp.pts[i], w, ink)
			} else {
				pt.StrokePath(&wp.wall[i], w, ink)
			}
		}
	})
}

// wallPaths are a wall's paths by side (top, right, bottom, left), kept
// while it stays put: the board is drawn often, a wall seldom changes.
type wallPaths struct {
	key           [5]float32
	cell          ui.Rect
	wall, out, in [4]ui.Path
	pts           [4][][2]float32
}

// build makes the wall round cell, bending about base: the line; the paper
// outside it, over the gap past the cell's edge and its line; and the sheet
// inside it, where it bulges past the cell's edge.
func (wp *wallPaths) build(cell, base ui.Rect, swing float32, roll float64) {
	line, cuts := wobblyFrame(base, wallRound, swing, wallWave, roll)
	n := len(line)
	if n == 0 {
		for i := range 4 {
			wp.wall[i].Reset()
			wp.out[i].Reset()
			wp.in[i].Reset()
			wp.pts[i] = wp.pts[i][:0]
		}
		return
	}
	reach := float32(lineReach)
	// The outer corners, clockwise from the top left's.
	outer := [4][2]float32{
		{cell.X - reach, cell.Y - reach}, {cell.X + cell.W + reach, cell.Y - reach},
		{cell.X + cell.W + reach, cell.Y + cell.H + reach}, {cell.X - reach, cell.Y + cell.H + reach},
	}
	// past puts q on the cell's edge on side i unless it is past it.
	past := func(i int, q [2]float32) ([2]float32, bool) {
		switch i {
		case 0:
			return [2]float32{q[0], min(q[1], cell.Y)}, q[1] < cell.Y
		case 1:
			return [2]float32{max(q[0], cell.X+cell.W), q[1]}, q[0] > cell.X+cell.W
		case 2:
			return [2]float32{q[0], max(q[1], cell.Y+cell.H)}, q[1] > cell.Y+cell.H
		}
		return [2]float32{min(q[0], cell.X), q[1]}, q[0] < cell.X
	}
	for i := range 4 {
		// Side i runs from the middle of the corner before it to that of
		// the corner after.
		from, to := cuts[(i+3)%4], cuts[i]
		if to < from {
			to += n
		}
		side := make([][2]float32, 0, to-from+1)
		for j := from; j <= to; j++ {
			side = append(side, line[j%n])
		}
		w := wp.wall[i].Reset()
		w.MoveTo(side[0][0], side[0][1])
		for j := 1; j < len(side)-1; j++ {
			w.QuadTo(side[j][0], side[j][1], (side[j][0]+side[j+1][0])/2, (side[j][1]+side[j+1][1])/2)
		}
		w.LineTo(side[len(side)-1][0], side[len(side)-1][1])
		wp.pts[i] = smoothPolyline(side, wp.pts[i][:0])
		// Outside: between the line, its bulges in, and the outer edge.
		o := wp.out[i].Reset()
		o.MoveTo(side[0][0], side[0][1])
		for _, q := range side[1:] {
			o.LineTo(q[0], q[1])
		}
		o.LineTo(outer[(i+1)%4][0], outer[(i+1)%4][1]).LineTo(outer[i][0], outer[i][1]).Close()
		// Inside, past the cell's edge: between its bulges out and the edge.
		in := wp.in[i].Reset()
		bulges := false
		for j, q := range side {
			e, out := past(i, q)
			bulges = bulges || out
			if j == 0 {
				in.MoveTo(e[0], e[1])
			} else {
				in.LineTo(e[0], e[1])
			}
		}
		if !bulges {
			in.Reset()
			continue
		}
		last, _ := past(i, side[len(side)-1])
		first, _ := past(i, side[0])
		// Back along the edge.
		if i%2 == 0 {
			in.LineTo(last[0], cellEdge(cell, i)).LineTo(first[0], cellEdge(cell, i))
		} else {
			in.LineTo(cellEdge(cell, i), last[1]).LineTo(cellEdge(cell, i), first[1])
		}
		in.Close()
	}
}

// cellEdge is where side i of cell is: its y for the top and bottom, its x
// for the right and left.
func cellEdge(cell ui.Rect, i int) float32 {
	switch i {
	case 0:
		return cell.Y
	case 1:
		return cell.X + cell.W
	case 2:
		return cell.Y + cell.H
	}
	return cell.X
}

// wobblyFrame is the rounded rectangle r, corners rad, its line swung swing
// to either side of the edge about every wave DIPs, as points eight a wave,
// clockwise from the top's left end; cuts are the indexes of the middles of
// the corners, clockwise from the top right's. The bulges go round a whole
// number of times, so the line meets itself smoothly; a slower second wave
// makes them unequal, as a drawn line's are. roll moves them along the
// edge, in radians of a wave.
func wobblyFrame(r ui.Rect, rad, swing, wave float32, roll float64) (pts [][2]float32, cuts [4]int) {
	rad = min(rad, r.W/2, r.H/2)
	if rad < 0 {
		return nil, cuts
	}
	sw, sh := float64(r.W-2*rad), float64(r.H-2*rad)
	R := float64(rad)
	arc := math.Pi / 2 * R
	total := 2*(sw+sh) + 4*arc
	if total <= 0 {
		return nil, cuts
	}
	k := math.Max(3, math.Round(total/float64(wave)))
	x0, y0 := float64(r.X), float64(r.Y)
	// at is the point s along the edge and the outward normal there.
	at := func(s float64) (x, y, nx, ny float64) {
		corner := func(cx, cy, from float64) (float64, float64, float64, float64) {
			a := from + s/R
			return cx + R*math.Cos(a), cy + R*math.Sin(a), math.Cos(a), math.Sin(a)
		}
		if s < sw {
			return x0 + R + s, y0, 0, -1
		}
		if s -= sw; s < arc {
			return corner(x0+R+sw, y0+R, -math.Pi/2)
		}
		if s -= arc; s < sh {
			return x0 + 2*R + sw, y0 + R + s, 1, 0
		}
		if s -= sh; s < arc {
			return corner(x0+R+sw, y0+R+sh, 0)
		}
		if s -= arc; s < sw {
			return x0 + R + sw - s, y0 + 2*R + sh, 0, 1
		}
		if s -= sw; s < arc {
			return corner(x0+R, y0+R+sh, math.Pi/2)
		}
		if s -= arc; s < sh {
			return x0, y0 + R + sh - s, -1, 0
		}
		s -= sh
		return corner(x0+R, y0+R, math.Pi)
	}
	n := int(k) * 8
	pts = make([][2]float32, n)
	for i := range pts {
		s := total * float64(i) / float64(n)
		x, y, nx, ny := at(s)
		t := 2 * math.Pi * s / total
		d := float64(swing) * (.8*math.Sin(k*t+roll) + .2*math.Sin(math.Round(k/3)*t+1-roll/2))
		pts[i] = [2]float32{float32(x + nx*d), float32(y + ny*d)}
	}
	for i, s := range [4]float64{sw + arc/2, sw + sh + arc*1.5, 2*sw + sh + arc*2.5, 2*sw + 2*sh + arc*3.5} {
		cuts[i] = int(math.Round(s/total*float64(n))) % n
	}
	return pts, cuts
}

// The twisted lines between the cells: thin, bending less, their bulges
// fixed to the board so that they stay put as the cells move.
const (
	lineSwing = 1.4
	lineReach = lineSwing + 2 // how far past a cell's edge its line goes
)

// line draws the twisted lines of cell i, id: its right and bottom edges,
// unless they are the board's, so that each line between two cells is
// drawn once.
func (u *UI) line(p *pal, i int, id string, lay *ui.Memo[boardLayout]) {
	twistedLines("line-"+id, func() ui.Rect { return lay.Get().final[i] }, func() boardEdges {
		l := ui.Untrack(lay.Get)
		return edgesOf(l.final[i], l.w, l.contentH)
	}, p.hair.Over(p.paper)) // opaque, so that lines crossing don't darken
}

// boardEdges are which sides of a cell are on the board's border.
type boardEdges struct{ left, top, right, bottom bool }

// edgesOf is which sides of cell b are on the border of a board w×h.
func edgesOf(b ui.Rect, w, h float32) boardEdges {
	return boardEdges{b.X < .5, b.Y < .5, b.X+b.W > w-.5, b.Y+b.H > h-.5}
}

// twistedLines draws, over the cell at box, its twisted right and bottom
// lines, unless edges (from the box at rest) puts them on the board's
// border; col is opaque. The desktop's board and the phone's draw them.
func twistedLines(key string, box func() ui.Rect, edges func() boardEdges, col style.Color) {
	m := float32(lineReach)
	lp := &linePaths{}
	ui.Box().Key(key).Style(style.Position(style.Absolute),
		style.Left(func() float32 { return box().X - m }), style.Top(func() float32 { return box().Y - m }),
		style.Width(func() float32 { return box().W + 2*m }), style.Height(func() float32 { return box().H + 2*m }),
		ui.Animate(&ui.Transition{Animation: motion, Position: true, Size: true})).
		IgnoreInput(true).AccessHidden(true).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			e := edges()
			left, top, right, bottom := e.left, e.top, e.right, e.bottom
			if right && bottom {
				return
			}
			cell := ui.Rect{X: r.X + m, Y: r.Y + m, W: r.W - 2*m, H: r.H - 2*m}
			if cell != lp.cell || lp.rightEdge != !right || lp.bottomEdge != !bottom {
				lp.cell, lp.rightEdge, lp.bottomEdge = cell, !right, !bottom
				lp.right, lp.bottom = lp.right[:0], lp.bottom[:0]
				// The gaps' middles round the cell. A line ends where it meets
				// the line across it, which bends about the gap too: both lines
				// pass there, so they join. At the board's border it runs off.
				lx, ty := cell.X-.5, cell.Y-.5
				rx, by := cell.X+cell.W+.5, cell.Y+cell.H+.5
				meet := func(x, y float32) [2]float32 { return [2]float32{x + lineBend(y), y + lineBend(x)} }
				off := func(x, y float32, down bool) [2]float32 {
					if down {
						return [2]float32{x + lineBend(y), y}
					}
					return [2]float32{x, y + lineBend(x)}
				}
				if !right {
					from, to := meet(rx, ty), meet(rx, by)
					if top {
						from = off(rx, cell.Y-m, true)
					}
					if bottom {
						to = off(rx, cell.Y+cell.H+m, true)
					}
					lp.right = wavyPolyline(lp.right, rx, from, to, true)
				}
				if !bottom {
					from, to := meet(lx, by), meet(rx, by)
					if left {
						from = off(cell.X-m, by, false)
					}
					if right {
						to = off(cell.X+cell.W+m, by, false)
					}
					lp.bottom = wavyPolyline(lp.bottom, by, from, to, false)
				}
			}
			// Drawn separately as opaque polylines instead of one L-shaped
			// path spanning W×H, so the GPU draws them directly with zero
			// mask-atlas allocation and software rasterization keeps thin bounds.
			// In pieces of 64 points, about 180 DIPs, each sharing the last
			// one's end: on the CPU a long line redrawn every frame as its
			// cell moves (主控's, tall with 开发者配置 folded) leaves the mask
			// atlas no room.
			for _, pts := range [2][][2]float32{lp.right, lp.bottom} {
				for i := 0; i+1 < len(pts); i += 64 {
					pt.StrokePolyline(pts[i:min(i+65, len(pts))], 1, col)
				}
			}
		})
}

// linePaths are a cell's twisted lines, kept while it stays put.
type linePaths struct {
	cell       ui.Rect
	rightEdge  bool
	bottomEdge bool
	right      [][2]float32
	bottom     [][2]float32
}

// lineBend is how far a twisted line at t along the board's x (or y) bends
// from its gap: the bulges are the board's, not the line's, so that a line
// moved along keeps them where they were, and lines that cross meet.
func lineBend(t float32) float32 {
	u := 2 * math.Pi * float64(t) / wallWave
	return lineSwing * float32(.8*math.Sin(u)+.2*math.Sin(u/3+1))
}

// wavyPolyline appends to dst the twisted line of the gap at gap along the
// board's y (or, down, its x), from a to b: across the board, or down it.
func wavyPolyline(dst [][2]float32, gap float32, a, b [2]float32, down bool) [][2]float32 {
	along := func(q [2]float32) float32 {
		if down {
			return q[1]
		}
		return q[0]
	}
	at := func(t float32) [2]float32 {
		if down {
			return [2]float32{gap + lineBend(t), t}
		}
		return [2]float32{t, gap + lineBend(t)}
	}
	step := float32(wallWave) / 16
	ta, tb := along(a), along(b)
	dst = append(dst, a)
	for t := float32(math.Floor(float64(ta/step))+1) * step; t < tb-step/4; t += step {
		dst = append(dst, at(t))
	}
	return append(dst, b)
}

// smoothPolyline samples the quadratic midpoint spline through pts into dst
// (two chords per quad) so StrokePolyline matches the smoothed Path curve.
func smoothPolyline(pts [][2]float32, dst [][2]float32) [][2]float32 {
	if len(pts) < 2 {
		return append(dst, pts...)
	}
	p0 := pts[0]
	dst = append(dst, p0)
	for i := 1; i < len(pts)-1; i++ {
		c := pts[i]
		p2 := [2]float32{(c[0] + pts[i+1][0]) / 2, (c[1] + pts[i+1][1]) / 2}
		// Midpoint of quadratic Bezier (p0, c, p2) at t=0.5.
		dst = append(dst, [2]float32{0.25*p0[0] + 0.5*c[0] + 0.25*p2[0], 0.25*p0[1] + 0.5*c[1] + 0.25*p2[1]}, p2)
		p0 = p2
	}
	return append(dst, pts[len(pts)-1])
}

// viewOf is view v of cell id, at box's size.
func (u *UI) viewOf(p *pal, id, v string, box ui.Rect) {
	if u.home.layout().control {
		u.controlView(p, id, v, box)
		return
	}
	switch v {
	case "normal":
		u.normalView(p, id, box)
	case "compact":
		u.compactView(p, id, variant(box))
	default:
		u.expandedView(p, id, box.W)
	}
}

func (u *UI) normalView(p *pal, id string, box ui.Rect) {
	if ui.Untrack(onPhone) { // a phone's own board (ui_phone_home.go)
		u.phoneCellNormal(p, id, box)
		return
	}
	// On a short board (shortRows), a cell too short for its view shows
	// its strip, as squeezed.
	if box.H < 120 && id != "hero" {
		u.compactView(p, id, variant(box))
		return
	}
	switch id {
	case "hero":
		u.heroNormal(p, box)
	case "routes":
		u.routesNormal(p, box.W, box.H)
	case "apps":
		u.appsNormal(p, box)
	case "traffic":
		u.trafficNormal(p, box)
	case "takeover":
		if u.home.layout().short {
			// A phone on its side: its rows scroll, as 路由组's do,
			// rather than the last showing half.
			ui.ScrollView().Key("takeover-scroll").Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() { u.takeoverNormal(p) })
			return
		}
		u.takeoverNormal(p)
	}
}

func (u *UI) expandedView(p *pal, id string, w float32) {
	if ui.Untrack(onPhone) {
		u.phoneCellExpanded(p, id, w)
		return
	}
	switch id {
	case "hero":
		u.heroExpanded(p, w)
	case "routes":
		u.routesExpanded(p, w)
	case "apps":
		u.appsExpanded(p)
	case "traffic":
		u.trafficExpanded(p, w)
	case "takeover":
		u.takeoverExpanded(p)
	}
}

// pad is the padding of a normal view.
func pad(top float32) ui.Element {
	return ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(top, paneX, 18, paneX))
}

// cellKicker is the cell's title in one of its views: one piece for all
// of them, which flies from view to view with the cell (cell "" for a
// title that stays where it is).
func cellKicker(p *pal, cell, text string) ui.Element {
	k := kicker(p, text).ContentTransition(morphText)
	if cell != "" {
		k.Style(fly(kickMatch{cell}))
	}
	return k
}

// foldBtn puts an open cell back: × at the right end of its head, in every
// cell, where the mark that opens it (boardKicker) is not.
func foldBtn(p *pal, fn func()) ui.Element {
	return remoteSkips(iconBtn(p, "×", 18, i18n.T("收起", "Collapse"))).OnClick(fn)
}

// boardKicker is a cell's title on the board, with the mark of what a press
// on the cell does: it opens in place, or, away, goes to the tab that has
// all of it. The mark darkens as the pointer comes over the cell.
func boardKicker(p *pal, cell, text string, away bool) {
	ui.Row().Style(style.Gap(space1), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		cellKicker(p, cell, text)
		g := openIcon
		if away {
			g = awayIcon
		}
		ui.Icon(g).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(p.faint)).AccessHidden(true)
	})
}

// detailHead is the header of an expanded view: its label, a title, controls, and ×.
func (u *UI) detailHead(p *pal, cell, label string, title func(), right func()) {
	// The label has a line of its own, so the controls and × center on the
	// title rather than on label and title together, which left them
	// floating between the two.
	ui.Column().Style(style.Gap(space1), style.Padding(space4, paneX, space3, paneX), style.BorderColor(p.hair), ruleB(p)).Children(func() {
		cellKicker(p, cell, label)
		ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1)).Children(title)
			if right != nil {
				right()
			}
			foldBtn(p, u.home.fold).Style(style.Margin(-4, -8, -4, 0))
		})
	})
}

func detailTitle(p *pal, s string) ui.Element {
	return disp(ui.Text(s), p).Style(style.FontSize(textTitle), style.FontWeight(600), style.TextColor(p.ink))
}

// ---- Compact summaries ----

// compact is a squeezed cell: a label, the value, and only what fits.
// value and list are made again as what they read changes.
func (u *UI) compact(p *pal, v, cell, label string, value func(size float32), sub string, list func()) {
	u.compactWith(p, v, cell, label, nil, value, nil, func() string { return sub }, list)
}

// compactWith is compact with beside, drawn after the kicker, and trail,
// at the end of the value's line: the hero's state and its switch, which
// stay as the value changes. sub is a binding. value and list manage
// their own reactivity so shared-element transitions do not detach and
// fly on every tick.
func (u *UI) compactWith(p *pal, v, cell, label string, beside func(), value func(size float32), trail func(), sub func() string, list func()) {
	col := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(space3, space4), style.Gap(space1), style.Overflow(style.Clip))
	if cell == "routes" {
		// 路由组's rows, longer than the cell, end at its padding: a row
		// cut there shows no sliver of its color on the cell's bottom
		// edge. The other cells' lists keep their whole last line.
		col.Style(style.ClipInset(style.Inset{Bottom: 12}))
	}
	col.Children(func() {
		var k ui.Element
		// The hero is named by the logo's line, as on the board; in a
		// narrow column what is beside the name gets a line of its own.
		own := v == "column" && beside != nil
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			if cell == "hero" {
				k = u.heroLogo(p, 13)
			} else {
				k = cellKicker(p, cell, label).Style(style.NoShrink(true))
			}
			if beside != nil && !own {
				beside()
			}
			// Narrow, the switch goes up beside the logo: the value
			// keeps the whole line, and one line, as in every view,
			// so that it travels between them without rewrapping.
			if own && trail != nil {
				ui.Spacer()
				ui.Row().Style(style.NoShrink(true)).Children(trail)
			}
		})
		if own {
			ui.Row().Style(style.MinWidth(0)).Children(beside)
		}
		if v == "strip" {
			k.Style(style.Margin(4, 0, 0, 0))
		}
		size := float32(17)
		if v == "wide" {
			size = 24
		}
		shown := func() bool { return sub != nil && sub() != "" }
		ui.Row().Style(style.Gap(10), style.Align(style.Baseline), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
			value(size)
			if v == "strip" {
				ui.Show(shown, func() {
					ui.Text(sub).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
				})
			}
			if trail != nil && !own {
				ui.Spacer()
				ui.Row().Style(style.AlignSelf(style.Center), style.NoShrink(true)).Children(trail)
			}
		})
		if v != "column" && v != "wide" {
			return
		}
		ui.Show(shown, func() {
			ui.Text(sub).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(2), style.Ellipsis("…"))
		})
		if list != nil {
			ui.Column().Style(style.Gap(8), style.Margin(8, 0, 0, 0), style.MinWidth(0)).Children(list)
		}
	})
}

func (u *UI) compactView(p *pal, id, v string) {
	if ui.Untrack(onPhone) {
		u.phoneStrip(p, id, v)
		return
	}
	switch id {
	case "hero":
		u.heroCompact(p, v)
	case "routes":
		u.routesCompact(p, v)
	case "apps":
		u.appsCompact(p, v)
	case "traffic":
		u.trafficCompact(p, v)
	case "takeover":
		u.takeoverCompact(p, v)
	}
}

// heroCompact is 主控 squeezed: where traffic leaves, and how.
func (u *UI) heroCompact(p *pal, v string) {
	// The state beside BOWEL and the switch stay in every view but the
	// smallest, so that they move with the cell as the exit does.
	var beside, trail func()
	if v != "mini" {
		beside = func() { u.heroState(p) }
		trail = func() { u.heroSwitch(p) }
	}
	sub := func() string {
		sub := ""
		if names := u.entryNames(); len(names) > 0 {
			sub = modeWord(u.snap.Get().Mode) + " · " + strings.Join(names, " + ")
		}
		if ex, _, ok := u.heroExitNode(u.heroRoute()); ok {
			sub = strings.TrimPrefix(sub+" · "+fmt.Sprintf("%s · %s", fmtDelay(ex), placeName(ex)), " · ")
		}
		return sub
	}
	type heroCompactState struct {
		val, flag     string
		hasFlag, busy bool
	}
	state := ui.NewMemo(func() heroCompactState {
		s := u.snap.Get()
		rid := u.heroRoute()
		ex, ok := u.heroExit(rid)
		val, flag, hasFlag := i18n.T("未接管", "Not taken over"), "", false
		switch {
		case !s.Takeover.On:
		case ok:
			val, flag, hasFlag = ex.Display, nodeFlag(ex), true
		case s.Mode == "direct":
			val = i18n.T("直接连接", "Direct")
		case len(s.Nodes) == 0:
			val = i18n.T("还没有节点", "No nodes yet")
		case rid != routes.Default:
			val = u.exitWord(u.route(rid))
		}
		return heroCompactState{val: val, flag: flag, hasFlag: hasFlag, busy: u.pending("node:" + rid)}
	})
	u.compactWith(p, v, "hero", "BOWEL", beside, func(size float32) {
		// Keep u.share outside DynamicOn so delay/snapshot ticks update
		// the text in place instead of launching spurious flights, and
		// shrink to the cell width so long node names never overflow.
		u.share(exitMatch{"default"}, "exit", func() ui.Element {
			return ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.MaxWidth(style.Fill), style.Overflow(style.Clip)).Children(func() {
				type look struct {
					hasFlag bool
					flag    string
					busy    bool
				}
				ui.DynamicOn(func() look {
					st := state.Get()
					return look{hasFlag: st.hasFlag, flag: st.flag, busy: st.busy}
				}, func(l look) {
					text := func() ui.Element {
						t := disp(ui.Text(func() string { return state.Get().val }), p).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(-.8*size/heroBig), style.TextColor(p.ink), style.NoWrap(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).ContentTransition(morphText).
							Tooltip(func() string { return state.Get().val })
						return shimmer(t, l.busy, p)
					}
					if l.hasFlag {
						ui.Row().Style(style.Gap(round(size*.34)), style.Align(style.Baseline), style.Shrink(1), style.MinWidth(0)).Children(func() {
							flagBadge(p, l.flag, round(size*.8))
							text()
						})
						return
					}
					text()
				})
			})
		})
	}, trail, sub, func() {
		type meta struct {
			ok   bool
			prov string
			mode string
		}
		ui.DynamicOn(func() meta {
			rid := u.heroRoute()
			ex, _, ok := u.heroExitNode(rid)
			if !ok {
				return meta{}
			}
			mode := i18n.T("手动选择", "Manual")
			if u.route(rid).Auto {
				mode = i18n.T("自动选最快", "Auto-pick fastest")
			}
			return meta{ok: true, prov: u.providerName(ex.Provider), mode: mode}
		}, func(m meta) {
			if !m.ok {
				return
			}
			ui.Text(i18n.T("来自 ", "From ")+m.prov).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.MaxLines(1), style.Ellipsis("…"))
			ui.Text(m.mode).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
		})
	})
}

// proxiedRoutes are the route groups that leave by a node, other traffic
// aside.
func (u *UI) proxiedRoutes() []RouteView {
	var out []RouteView
	for _, r := range u.snap.Get().Routes {
		if r.ID != routes.Default && !r.Direct {
			out = append(out, r)
		}
	}
	return out
}

// routesCompact is 路由组 squeezed.
func (u *UI) routesCompact(p *pal, v string) {
	label := i18n.T("路由组", "Route groups")
	if v == "strip" {
		u.compact(p, v, "routes", label, func(float32) {
			ui.Dynamic(func() {
				ui.Row().Style(style.Gap(14)).Children(func() {
					for _, r := range u.proxiedRoutes() {
						name := "—"
						if n, ok := u.node(r.Node); ok {
							name = n.Display
						}
						ui.Row().Style(style.Gap(5)).Children(func() {
							swatch(p.routeColor(r.ID), 8)
							ui.Text(r.Name+" → "+name).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.NoWrap(true))
						})
					}
				})
			})
		}, "", nil)
		return
	}
	// Taller: today's traffic as one bar in the groups' colors, then
	// each group on its exit as a row with its color down the side,
	// 其他流量 last, where the rest goes.
	u.compact(p, v, "routes", label, func(float32) {
		bar := ui.Box().Key("share-bar").Style(style.Height(6), style.Grow(1), style.AlignSelf(style.Center), style.Radius(p.r(radiusPill)), style.Background(p.hair2)).
			Tooltip(i18n.T("今日流量按分组", "Today's traffic by group")).Draw(func(pt *ui.Painter, b ui.Rect) {
			rs := u.snap.Peek().Routes
			var total float32
			for _, r := range rs {
				total += float32(r.Share)
			}
			if total <= 0 {
				return
			}
			x := b.X
			for _, r := range rs {
				w := b.W * float32(r.Share) / total
				if w >= 1 {
					pt.Fill(ui.Rect{X: x, Y: b.Y, W: max(1, w-1.5), H: b.H}, p.routeColor(r.ID), 0)
				}
				x += w
			}
		})
		ui.Effect(func() {
			_ = u.snap.Get().Routes
			bar.Repaint()
		})
	}, "", func() {
		ui.Column().Key("rows").Children(func() { u.compactRouteRows(p) })
	})
}

// appsCompact is 连接 squeezed: the busiest app, then the next two and
// what just happened.
func (u *UI) appsCompact(p *pal, v string) {
	sub := func() string {
		t := u.tick.Get()
		sub := fmt.Sprintf(i18n.T("共 %d 个连接", "%d connections"), t.Active)
		if len(t.Apps) > 0 {
			sub = fmtRate(t.Apps[0].Down) + " · " + sub
		}
		return sub
	}
	topName := func() string {
		if apps := u.tick.Get().Apps; len(apps) > 0 {
			return apps[0].App
		}
		return "—"
	}
	restApps := func() []AppRate {
		apps := u.tick.Get().Apps
		if len(apps) <= 1 {
			return nil
		}
		return apps[1:min(len(apps), 3)]
	}
	topEvs := func() []keyedEvent {
		evs := keyEvents(u.events())
		return evs[:min(len(evs), 3)]
	}
	u.compactWith(p, v, "apps", connsWord(), nil, func(size float32) {
		ui.DynamicOn(topName, func(top string) {
			u.share(appMatch{top}, "app:"+top, func() ui.Element {
				return disp(ui.Text(top), p).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			})
		})
	}, nil, sub, func() {
		u.appRows(restApps, func(app string, a func() AppRate) {
			ui.Row().Key(app).Style(style.Gap(8), style.MinWidth(0)).Children(func() {
				u.share(appMatch{app}, "app:"+app, func() ui.Element {
					return ui.Text(app).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.NoWrap(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				})
				u.share(rateMatch{app}, "rate:"+app, func() ui.Element {
					return ui.Text(func() string { return fmtRate(a().Down) }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.FontFeatures("tnum"), style.NoWrap(true), style.NoShrink(true))
				})
			})
		})
		ui.For(topEvs, func(ev keyedEvent) string { return ev.key }, func(ev keyedEvent) {
			u.eventText(p, ev.Event, ev.key, textMeta, p.mute)
		})
	})
}

// ---- Hero: the exit ----

// exitNode is the node the default route uses now, if traffic goes
// through one. It is to be shown: the window tests its delay while the
// element being made lasts.
func (u *UI) exitNode() (NodeView, bool) {
	return u.heroExit(routes.Default)
}

// heroRoute is the route group the hero shows: the one chosen for it
// (settings.HeroRoute), or the default route while none is or the one
// chosen is gone or can no longer leave by a node.
func (u *UI) heroRoute() string {
	if u.hasRoutesTab() { // 总控 shows the group pressed in its list
		return cmp.Or(u.focused(), routes.Default)
	}
	var ids []string
	for _, r := range u.heroChoices() {
		ids = append(ids, r.ID)
	}
	return u.shownSettings().Hero(ids)
}

// heroChoices are the route groups the hero can show, the default route
// first: those whose exit can be chosen, as the route list opens them.
func (u *UI) heroChoices() []RouteView {
	s := u.snap.Get()
	var def, rest []RouteView
	for _, r := range s.Routes {
		switch {
		case r.Direct && (!routes.ChoosesExit(r.ID) || s.byConfig(r.ID)):
			// 直连, 拦截: nothing to watch or change
		case r.ID == routes.Default:
			def = append(def, r)
		default:
			rest = append(rest, r)
		}
	}
	if s.Imported == nil { // as the route list orders them
		order := u.shownSettings().Routing.GroupOrder()
		slices.SortStableFunc(rest, func(a, b RouteView) int {
			return cmp.Compare(slices.Index(order, a.ID), slices.Index(order, b.ID))
		})
	}
	return append(def, rest...)
}

// heroExit is the node route rid uses now, if its traffic goes through
// one (heroExitNode), to be shown: the window tests its delay while the
// element being made lasts. Call it where elements are made, not in a
// binding.
func (u *UI) heroExit(rid string) (NodeView, bool) {
	n, url, ok := u.heroExitNode(rid)
	if ok {
		u.see(n.Name, url)
	}
	return n, ok
}

// heroExitNode is the node route rid uses now, if its traffic goes
// through one, and the address its delay is tested on: for the default
// route the core's exit, which covers a chain's end; for another, its node
// in use. It reads, and is fit for a binding.
func (u *UI) heroExitNode(rid string) (NodeView, string, bool) {
	s := u.snap.Get()
	if rid == routes.Default {
		if !s.Takeover.On || s.Mode == "direct" || s.Exit == nil {
			return NodeView{}, "", false
		}
		n, ok := u.node(s.Exit.Node)
		return n, u.route(routes.Default).Main.URL, ok
	}
	r := u.route(rid)
	if !s.Takeover.On || r.Direct || s.Mode == "direct" && !r.Locked {
		return NodeView{}, "", false
	}
	n, ok := u.node(r.Node)
	if !ok {
		return NodeView{}, "", false
	}
	return n.On(rid), r.Main.URL, true
}

// heroLabel is the hero's title: what its route is.
func (u *UI) heroLabel(rid string) string {
	if rid == routes.Default {
		return i18n.T("其他流量的出口", "Exit for other traffic")
	}
	return fmt.Sprintf(i18n.T("%s 的出口", "Exit for %s"), u.route(rid).Name)
}

// setHeroRoute shows route group rid on the hero, from now on.
func (u *UI) setHeroRoute(rid string) {
	if rid == routes.Default {
		rid = ""
	}
	u.changeRouting(func(s *settings.Settings) { s.HeroRoute = rid }, nil)
}

// The sizes of the hero's headline: from heroBig to heroSmall, and in a
// short cell from heroShort to heroLeast.
const heroBig, heroSmall, heroShort, heroLeast = 46, 30, 36, 22

// heroSize is the largest size, from big down to small, at which
// the hero's headline fits on one line in room DIPs (with its flag when
// flag): a long node name such as "Origin-Hysteria2-443" otherwise breaks
// at its hyphens and runs past the cell. one is false when it doesn't fit
// even at small. Before the room is known (0), the headline is big.
func (p *pal) heroSize(s string, room float32, flag bool, big, small float32) (size float32, one bool) {
	if room <= 0 {
		return big, true
	}
	for size = big; size >= small; size -= 2 {
		r := room
		if flag { // as flagged lays it out
			r -= round(round(size*.62)*4/3) + round(size*.36)
		}
		w := ui.ShapeText(s, style.Of(style.FontSize(p.measureSize(size)), style.FontWeight(600)), 0).Width
		w -= .8 * size / heroBig * float32(len([]rune(s))) // its letter spacing
		if w <= r {
			return size, true
		}
	}
	return small, false
}

func stabilityBars(p *pal, hist []int, w, h float32) ui.Element {
	return stabilityBarsIn(p, p.ink.Alpha(.7), hist, w, h)
}

// stabilityDots is a node's recent tests as dots, oldest first, each in
// its delay's color, a failure in the signal's; none tested, nothing.
const stabilityDot, stabilityGap = 5, 3

// stabilityDotsW is how wide stabilityDots draws hist.
func stabilityDotsW(hist []int) float32 {
	return float32(max(len(hist), 1))*(stabilityDot+stabilityGap) - stabilityGap
}

func stabilityDots(p *pal, hist []int) ui.Element {
	const d, gap = stabilityDot, stabilityGap
	return ui.Box().Style(style.Width(stabilityDotsW(hist)), style.Height(d), style.NoShrink(true)).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		for i, ms := range hist {
			col := p.signal
			if ms > 0 {
				col = delayColor(p, ms, true)
			}
			pt.Fill(ui.Rect{X: r.X + float32(i)*(d+gap), Y: r.Y, W: d, H: d}, col, d/2)
		}
	})
}

// protoShort is a node's protocol as people write it in short: HY2 for
// Hysteria2, SS for Shadowsocks; the core's own name for the rest.
func protoShort(t string) string {
	switch strings.ToLower(t) {
	case "shadowsocks":
		return "SS"
	case "shadowsocksr":
		return "SSR"
	case "vmess":
		return "VMess"
	case "vless":
		return "VLESS"
	case "hysteria2":
		return "HY2"
	case "hysteria":
		return "HY"
	case "tuic":
		return "TUIC"
	case "wireguard":
		return "WG"
	case "socks5":
		return "SOCKS5"
	case "http":
		return "HTTP"
	case "ssh":
		return "SSH"
	}
	return t
}

func stabilityBarsIn(p *pal, ink style.Color, hist []int, w, h float32) ui.Element {
	n := len(hist)
	return ui.Box().Style(style.Width(float32(max(n, 1))*(w+3)), style.Height(h)).Draw(func(pt *ui.Painter, r ui.Rect) {
		for i, d := range hist {
			bh := h
			col := p.signal
			if d > 0 {
				bh = max(3, h-float32(d)/7)
				col = ink
			}
			x := r.X + float32(i)*(w+3)
			pt.Fill(ui.Rect{X: x, Y: r.Y + h - bh, W: w, H: bh}, col, 0)
		}
	})
}

// searchGlyph is a small magnifying glass, the mark of a search field.
func searchGlyph(col style.Color) {
	ui.Box().Style(style.Width(12), style.Height(12), style.NoShrink(true)).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		var ring ui.Path
		ring.Circle(r.X+5, r.Y+5, 4)
		pt.StrokePath(&ring, 1.3, col)
		var handle ui.Path
		handle.MoveTo(r.X+8, r.Y+8).LineTo(r.X+11.5, r.Y+11.5).Cap(ui.RoundCap)
		pt.StrokePath(&handle, 1.3, col)
	})
}

// The filter row's measures: its padding, the gap before 测速, and what
// the search keeps at least twice of.
const (
	regionBarPad  = paneX
	regionBarGap  = space2
	regionSearchW = 180
)

// pickList is the node picker's rows, and the nodes its filters let
// through (the range in 自动最快, the region otherwise, and the search),
// which a download test takes its nodes from.
type pickList struct {
	rows  []pickRow
	shown []string
}

// pickRow is a row of the node picker: its head (lead, the filters, the
// notes), the columns' names, a heading, a node, or the line saying none
// match. A row holds all it shows, so that it is made again only as that
// changes; the head holds nothing, and stays.
type pickRow struct {
	kind string // "head", "cols", "heading", "node" or "empty"; an entry's "auto" and "autos"
	text string // a heading's

	n     NodeView
	place int  // its place in the order, from 1; 0 if not in it
	gone  bool // in the order, or picked, no longer among the nodes
	// on: the node the route is on; picked: ticked into the range while
	// picking; adding: a node 顺序备用 can add; sw: being switched to.
	on, picked, adding, sw bool
	// where is what the row says under the name: the place when the name
	// lacks it, then the protocol and source.
	showPlace bool
	more      string
	from      string // its provider's name, when there are several
	// words: a node with no test says so rather than "—", and one without
	// UDP says that (a composite node's entry, ui_composite_entry.go).
	words bool

	// The list's, which every row lays out by.
	byOrder, downloads, picking, except, fixed bool
	testing, downloading                       bool
	order                                      []string // 顺序备用's
	sortBy, mainName, url                      string
	cols                                       phoneNodeCols // a phone's
}

func pickKey(r pickRow) string {
	switch r.kind {
	case "node", "auto":
		return r.n.Name
	case "heading":
		return "\x01" + r.text
	}
	return "\x00" + r.kind
}

// nodeRegions are the regions the nodes are in, for the picker's region
// filter: all, each country, and unknown.
func (u *UI) nodeRegions() []nodeRegion {
	countries := map[string]string{}
	var order []string
	for _, n := range u.snap.Get().Nodes {
		if pl := n.Where.Place; pl != nil {
			if _, seen := countries[pl.Country]; !seen {
				countries[pl.Country] = pl.Flag
				order = append(order, pl.Country)
			}
		}
	}
	sort.Strings(order)
	regions := []nodeRegion{{"", "-", i18n.T("全部", "All")}}
	for _, cc := range order {
		regions = append(regions, nodeRegion{cc, countries[cc], cc})
	}
	return append(regions, nodeRegion{"?", "", i18n.T("未知", "Unknown")})
}

// goneNodes are the picks of q the core no longer lists, when it lists
// any: a pick is kept by name, so it comes back if its node does.
func (u *UI) goneNodes(q routes.Policy) []string {
	var gone []string
	if len(u.snap.Get().Nodes) > 0 {
		for _, name := range q.Nodes {
			if _, ok := u.node(name); !ok {
				gone = append(gone, name)
			}
		}
	}
	return gone
}

// nodePicker is the nodes route rid can leave by. What sits above them
// (lead, then the strategy's range, the regions, the notes and the test
// sites) is the list's first row, so it scrolls away with the nodes and
// leaves them the sheet: only the sheet's own header stays.
func (u *UI) nodePicker(p *pal, rid string, w float32, lead func(), seePage string) {
	h := &u.home
	phone := u.shell == "phone"
	ui.DynamicOn(func() bool { return u.snap.Get().byConfig(rid) }, func(imported bool) {
		if imported {
			u.groupPicker(p, u.snap.Peek().route(rid))
			return
		}
		u.targetsDialog(p, rid)
		u.bandwidthDialog(p, rid)
		list := ui.NewMemoFunc(func() pickList { return u.pickList(rid) }, func(a, b pickList) bool { return reflect.DeepEqual(a, b) })
		rows := func() []pickRow { return list.Get().rows }
		sorts := "pick-sort:" + seePage + ":" + rid
		var arrange func(node string)
		if phone {
			rows = u.phonePickRows(p, list)
			u.phonePickSorts(p, sorts, list)
			arrange = u.phonePickMoves(p, rid, "pick-move:"+seePage+":"+rid)
		}
		// With nothing to list, the same list holds the head and a line
		// saying so: a different container would move the search field,
		// which would lose the focus mid-word. The columns' names are a row
		// of their own, which stays at the top as the nodes scroll under it.
		lst := ui.List(rows, pickKey, func(it pickRow, _ ui.ListRow) {
			switch it.kind {
			case "head":
				ui.Column().Key("\x00head").Children(func() { u.pickHead(p, rid, lead, list, seePage) })
			case "cols":
				if phone {
					u.phonePickHead(p, sorts, it)
					return
				}
				u.pickCols(p, it)
			case "empty":
				ui.Text(i18n.T("没有符合条件的节点", "No nodes match")).Key("\x00empty").Style(style.FontSize(textBody), style.TextColor(p.mute), style.Padding(30, paneX))
			case "heading":
				ui.Text(it.text).Key(it.text).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.mute), style.Padding(12, nodeX(), 6, nodeX()))
			default:
				u.pickNode(p, rid, it, seePage, phone, arrange)
			}
		}).Header(func(it pickRow) bool { return it.kind == "cols" })
		if phone {
			lst.EstimatedRowHeight(phoneNodeH(p))
		}
		// Under the pointer, the nodes hold their order (pickList).
		u.detailScroll(lst.Key("nodes").Style(style.Grow(1)).OnHover(h.nodeHold.Set))
	})
}

// pickList works out the node picker's rows for route rid.
func (u *UI) pickList(rid string) pickList {
	h := &u.home
	s := u.snap.Get()
	r := s.route(rid)
	q := u.policy(rid)
	query := strings.ToLower(strings.TrimSpace(h.query.Get()))
	region := h.region.Get()
	sortBy := h.sortBy.Get()
	picking := q.Mode == routes.ModeAuto && h.picking.Get() == rid
	hold := !picking && h.nodeHold.Get()
	testing := u.pending("test:" + rid)
	downloading := u.pending(bandwidthKey(rid))
	// listed is the range the list of 自动最快 shows: while picking, every
	// node the regions and sources allow.
	listed := q
	if picking {
		listed = withoutPicks(q)
	}
	queried := func(n NodeView) bool {
		return query == "" || strings.Contains(strings.ToLower(n.Display), query)
	}
	inTab := func(n NodeView) bool {
		return !(region == "?" && n.Where.Place != nil || region != "" && region != "?" && (n.Where.Place == nil || n.Where.Place.Country != region))
	}
	// A row is a node, or (in 顺序备用) one of the list's two headings.
	type pick struct {
		n     NodeView
		place int    // its place in the order, from 1; 0 if not in it
		head  string // a heading instead of a node
		gone  bool   // in the order, no longer among the nodes
	}
	var list []pick
	var shown []string
	for _, n := range s.Nodes {
		switch {
		case !queried(n):
		case q.Mode == routes.ModeAuto && !nodeInScope(listed, n):
		case q.Mode != routes.ModeAuto && !inTab(n):
		case q.Mode == routes.ModeOrder && slices.Contains(q.Order, n.Name):
			// Listed in the order above, which the region doesn't filter:
			// the region and the search say what a download test takes.
			shown = append(shown, n.Name)
		default:
			list = append(list, pick{n: n.On(rid)})
			shown = append(shown, n.Name)
		}
	}
	if picking {
		at := h.pickOrderOf(rid, sortBy, func() []NodeView {
			var all []NodeView
			for _, n := range s.Nodes {
				if nodeInScope(listed, n) { // withoutPicks(q) while picking
					all = append(all, n.On(rid))
				}
			}
			return all
		})
		// A node the order doesn't have (a provider brought it since) goes
		// below the rest, which are ranked as they were.
		place := func(p pick) int {
			if i, ok := at[p.n.Name]; ok {
				return i
			}
			return len(at)
		}
		sort.SliceStable(list, func(i, j int) bool { return place(list[i]) < place(list[j]) })
		var head []pick
		for _, name := range u.goneNodes(q) {
			head = append(head, pick{n: NodeView{Name: name, Display: display(name)}, gone: true})
		}
		list = append(head, list...)
	} else {
		sortNodes(list, func(p pick) NodeView { return p.n }, sortBy)
		// Held while the same nodes show for the same order: a search or
		// a region changing them sorts them afresh.
		held, prev := map[string]bool{}, make([]pick, len(h.nodeHeld))
		for i, name := range h.nodeHeld {
			held[name], prev[i].n.Name = true, name
		}
		same := h.heldFor == rid+"\x00"+sortBy && len(held) == len(list) &&
			!slices.ContainsFunc(list, func(p pick) bool { return !held[p.n.Name] })
		// Only a measured order (delay, Ping, speed) moves on its own; the
		// source and name orders follow the providers at once.
		measured := sortBy != "source" && sortBy != "name"
		if hold && same && measured {
			list = holdOrder(list, prev, func(p pick) string { return p.n.Name })
		}
		h.nodeHeld, h.heldFor = h.nodeHeld[:0], rid+"\x00"+sortBy
		for _, p := range list {
			h.nodeHeld = append(h.nodeHeld, p.n.Name)
		}
		if h.pickFor != "" {
			h.pickOrder, h.pickFor, h.pickSortBy = nil, "", ""
		}
	}
	if q.Mode == routes.ModeOrder {
		q.Order = remoteSorted(u, "order:"+rid, q.Order, func(name string) string { return name })
		head := []pick{{head: fmt.Sprintf(i18n.T("备用顺序 · %d", "Backup order · %d"), len(q.Order))}}
		for i, name := range q.Order {
			if n, ok := u.node(name); ok {
				head = append(head, pick{n: n.On(rid), place: i + 1})
			} else {
				head = append(head, pick{n: NodeView{Name: name, Display: display(name)}, place: i + 1, gone: true})
			}
		}
		list = append(append(head, pick{head: i18n.T("点击加入", "Click to add")}), list...)
	}
	out := pickList{rows: []pickRow{{kind: "head"}}, shown: shown}
	if len(list) == 0 {
		out.rows = append(out.rows, pickRow{kind: "empty"})
		return out
	}
	// In 顺序备用 every row has the same columns, in the order or not: its
	// place before the flag and the actions after the delays. A row leaves
	// empty the ones it doesn't use, so the two lists' flags, names, delays
	// and actions line up with each other and with the columns' names.
	all := pickRow{
		byOrder: q.Mode == routes.ModeOrder, picking: picking, except: q.ExceptNodes, fixed: q.Mode == routes.ModeFixed,
		testing: testing, downloading: downloading, sortBy: sortBy, mainName: r.Main.Name, url: r.Main.URL,
	}
	// The download column is there once a node in the list has been tested.
	all.downloads = slices.ContainsFunc(list, func(p pick) bool { return p.head == "" && p.n.Download != nil })
	if all.byOrder {
		all.order = q.Order
	}
	cols := all
	cols.kind = "cols"
	out.rows = append(out.rows, cols)
	switching := u.pending("node:" + rid)
	for _, item := range list {
		if item.head != "" {
			out.rows = append(out.rows, pickRow{kind: "heading", text: item.head})
			continue
		}
		row := all
		row.kind, row.n, row.place, row.gone = "node", item.n, item.place, item.gone
		ordered := item.place > 0
		row.adding = q.Mode == routes.ModeOrder && !ordered
		row.on = r.Node == item.n.Name && r.Broken == "" && !row.adding && !picking
		row.picked = picking && slices.Contains(q.Nodes, item.n.Name)
		row.sw = switching && row.on
		if !item.gone {
			// Only what the name and the flag do not say already: the
			// place when the name lacks it, and how it is known only
			// when that is news (measured, locating, unknown); "by
			// name" is most nodes' and would crowd out the rest.
			n := item.n
			row.showPlace = n.Where.Place == nil || !strings.Contains(n.Display, placeName(n))
			row.more = protoShort(n.Type)
			if len(s.Providers) > 1 {
				row.from = u.providerName(n.Provider)
				row.more += " · " + row.from
			}
			if row.showPlace || n.Where.Source != "name" {
				row.more = "· " + row.more
			}
		}
		out.rows = append(out.rows, row)
	}
	return out
}

// pickHead is the node picker's first row: lead, then one row, as 活动's
// filter, of a box holding what narrows the list (自动最快's range, the
// region otherwise) and the search, and 测速, as 提供商's, holding the
// delay and the download tests; under it the notes and the test sites.
func (u *UI) pickHead(p *pal, rid string, lead func(), list *ui.Memo[pickList], seePage string) {
	h := &u.home
	if lead != nil {
		lead()
	}
	hangs(ui.Row(), p, true, true).Style(style.Gap(regionBarGap), style.Padding(0, regionBarPad, space4, regionBarPad), style.BorderColor(p.hair2), style.Align(style.Start), ruleB(p)).Children(func() {
		bar := ui.Row().Key("nfbar").Style(style.Wrap(true), style.GapX(6), style.GapY(4), style.Align(style.Center), style.Padding(2, 2, 2, 10), style.MinHeight(ctlH(ctlM)), style.Radius(p.r(ctlR)), controlEdge(p), style.Grow(1), style.Basis(0), style.MinWidth(0))
		// The chips are made again as the range, the regions or picking
		// change; the search after them is not, so a subscription's update
		// does not take its focus mid-word. ＋ 筛选 offers the fields the
		// chips were last made with.
		scope := func() string { return fmt.Sprint(u.policy(rid), u.nodeRegions(), u.cellPicking().Get() == rid) }
		bar.Children(func() {
			var fields []scopeField
			ui.DynamicOn(scope, func(string) {
				q := ui.Untrack(func() routes.Policy { return u.policy(rid) })
				if q.Mode != routes.ModeAuto {
					fields = u.regionChip(p, ui.Untrack(u.nodeRegions))
				} else {
					fields = u.scopeChips(p, rid, q)
				}
			})
			searchGlyph(p.faint)
			ui.TextInputBase(h.query).Placeholder(i18n.T("搜索节点", "Search nodes")).
				OnKey(func(e ui.KeyEvent) bool {
					if e.Key != ui.KeyEscape || h.query.Peek() == "" {
						return false
					}
					h.query.Set("")
					return true
				}).Key("q").Style(style.Grow(1), style.Basis(0), style.MinWidth(regionSearchW/2), style.Padding(4, 4), style.FontSize(ctlFont), style.TextColor(p.ink)).
				FocusRing(false).Label(i18n.T("搜索节点", "Search nodes"))
			ui.Show(func() bool { return h.query.Get() != "" }, func() {
				ui.ButtonBase().Key("q-clear").Style(style.Padding(0, 6), style.AlignSelf(style.Stretch), style.Align(style.Center), style.NoShrink(true)).Group().
					Label(i18n.T("清除搜索", "Clear the search")).OnClick(func() { h.query.Set("") }).Children(func() {
					ui.Text("×").Style(style.FontSize(textBody), style.TextColor(p.mute))
				})
			})
			scopeAdd(p, func() []scopeField { return fields })
		})
		fieldState(bar, p)
		type test struct{ testing, downloading, by bool }
		ui.DynamicOn(func() test {
			return test{u.pending("test:" + rid), u.pending(bandwidthKey(rid)), u.policy(rid).ByDownload() && !u.route(rid).Direct}
		}, func(t test) {
			u.routeTestBtn(p, rid, t.testing, t.downloading, t.by, func() []string { return list.Peek().shown })
		})
	})
	ui.Dynamic(func() {
		if q := u.policy(rid); q.Mode == routes.ModeAuto && h.regionsEdit.Get() {
			u.commonRegionsRow(p, q)
		}
	})
	ui.Dynamic(func() { u.pickNotes(p, rid) })
	ui.Dynamic(func() { u.siteStrip(p, u.route(rid), u.pending("test:"+rid), seePage) })
}

// pickNotes are the lines under the node picker's filters: what the
// strategy does with them, and what is wrong.
func (u *UI) pickNotes(p *pal, rid string) {
	h := &u.home
	s := u.snap.Get()
	r := s.route(rid)
	q := u.policy(rid)
	query := strings.ToLower(strings.TrimSpace(h.query.Get()))
	picking := q.Mode == routes.ModeAuto && h.picking.Get() == rid
	listed := q
	if picking {
		listed = withoutPicks(q)
	}
	note := func(text string, bad bool) {
		col := p.mute
		if bad {
			col = p.signal
		}
		ui.Text(text).Style(style.FontSize(textMeta), style.TextColor(col), style.Padding(space3, paneX, 0, paneX))
	}
	switch q.Mode {
	case routes.ModeAuto:
		switch {
		case picking && q.ExceptNodes:
			note(i18n.T("排除划掉的节点，其余节点仍按地区和来源筛选。订阅更新后按名字保留。", "Crossed-out nodes are excluded. The remaining nodes still follow the region and source filters. Picks are kept by name when a subscription updates."), false)
		case picking:
			note(i18n.T("勾选的节点就是范围，自动最快只在它们之间选；一个都不勾就是地区和来源里的全部。订阅更新后按名字保留。", "The ticked nodes are the range, and the fastest is picked among them; none ticked is every node the regions and sources allow. Picks are kept by name when a subscription updates."), false)
		case r.Broken == "all":
			note(lockedOutSay(), true)
		case r.Broken != "":
			note(i18n.T("这个范围里没有可用节点，放宽地区、来源或勾选的节点。范围不会被悄悄放宽。", "No usable node in this range: widen the regions, sources or picked nodes. A range is never widened on its own."), true)
		case q.ByDownload():
			note(u.downloadSay(r, q), false)
		}
		if query != "" {
			// The search's hits the range leaves out, which the list
			// doesn't show: what it leaves them out by (#377).
			var found []NodeView
			for _, n := range s.Nodes {
				if strings.Contains(strings.ToLower(n.Display), query) && scopeMiss(listed, n) != "" {
					found = append(found, n)
				}
			}
			if say := foundOutSay(listed, found); say != "" {
				note(say, false)
			}
		} else if !picking {
			if say := outOfRangeSay(q, s.Nodes); say != "" {
				note(say, false)
			}
		}
		if gone := u.goneNodes(q); len(gone) > 0 && !picking {
			if q.ExceptNodes {
				note(fmt.Sprintf(i18n.T("有 %d 个排除项已不在订阅里，节点回来时仍会排除。可以在「节点 → 挑选」里移除这些记录。", "%d excluded nodes are no longer in their subscription. They will still be excluded if they return. Remove their entries under Nodes → Pick."), len(gone)), false)
			} else {
				note(fmt.Sprintf(i18n.T("勾选的节点里有 %d 个已不在订阅里，会被跳过；在「节点 → 挑选」里能看到并去掉。", "%d of the picked nodes are no longer in their subscription and are skipped; Nodes → Pick shows them, to untick."), len(gone)), false)
			}
		}
	case routes.ModeOrder:
		if r.Broken != "" {
			note(i18n.T("排好的节点都不通。加入能用的节点，或换一种策略。", "None of these nodes work. Add one that does, or change strategy."), true)
		} else {
			word := i18n.T("一直用排在最前的；不通就用下一个，恢复后回到第 1 位（◆ 为当前）。", "Uses the first in line, the next if it's down, and returns to No. 1 when it recovers (◆ is current).")
			if u.shell == "phone" { // whose rows say 在用
				word = i18n.T("一直用排在最前的；不通就用下一个，恢复后回到第 1 位。", "Uses the first in line, the next if it's down, and returns to No. 1 when it recovers.")
			}
			note(word, false)
		}
	default:
		if r.Broken != "" {
			note(fmt.Sprintf(i18n.T("%s 不通。固定节点不会自动切换，换一个能用的。", "%s is down. A fixed node doesn't switch by itself: pick one that works."), u.nodeDisplay(q.Fixed)), true)
		}
	}
	if r.Locked && r.Broken != "" && r.Broken != "all" {
		note(lockedOutSay(), true) // the lock is what refuses, not only a node that is down
	}
	if downloadsAlike(s.Nodes) {
		note(i18n.T("测出来的下载速度都差不多：瓶颈可能在本地网络，换节点帮助不大。", "The download speeds came out about the same: the limit is likely your own connection, and another node won't help much."), false)
	}
}

// pickCols is the columns' names, over the columns at the rows' end. A
// column's name orders the nodes by it when clicked; the one they are
// ordered by is in ink, with an arrow: up for a name, A to Z, down for a
// delay, fastest first. A phone has a head of its own (phonePickHead).
func (u *UI) pickCols(p *pal, it pickRow) {
	// The head's background, the detail's sheet, hides the rows it pins over.
	ground := p.sheet
	if ui.Untrack(func() bool { return u.onPage("home") }) && u.home.layout().wide { // under 当前出口, on the board
		ground = p.paper
	}
	pickColsOn(p, it, ground, u.home.setNodeSort)
}

// pickColsOn is pickCols on ground, a press on a name calling sortBy.
func pickColsOn(p *pal, it pickRow, ground style.Color, sortBy func(key string)) {
	tableHeadRule(ui.Row().Key("\x00cols").Style(style.Gap(nodeGap), style.Padding(7, nodeX(), 5, nodeX()), style.Align(style.Center), style.Background(ground)), p).Children(func() {
		columnHead := func(key, s, tip string, start bool) {
			b := tableSortHead(p, "sort"+key, s, it.sortBy == key, start, start, !start, func() { sortBy(key) }).Style(style.NoShrink(true))
			if !start {
				b.Style(style.Width(nodeColW))
			}
			b.Tooltip(tip + i18n.T("。点击按它排序", ". Click to sort by it"))
		}
		if it.byOrder {
			ui.Box().Style(style.Width(14), style.NoShrink(true))
		}
		columnHead("name", i18n.T("名称", "Name"), i18n.T("按节点名称", "By the node's name"), true)
		columnHead("source", i18n.T("来源顺序", "Source order"), i18n.T("按来源顺序", "By source order"), true)
		ui.Spacer()
		columnHead("ping", "Ping", i18n.T("从这台电脑 ping 节点服务器的耗时，不经过节点；服务器不回应时显示 —", "Time for the node's server to answer a ping from this computer, not going through the node. — if it doesn't answer"), false)
		main := it.mainName
		if main == "" {
			main = "URL"
		}
		columnHead("", main, fmt.Sprintf(i18n.T("经节点请求 %s 的耗时，自动选择也按它", "Time to request %s through the node, which Auto also goes by"), it.url), false)
		if it.downloads {
			columnHead("down", i18n.T("下载", "Down"), i18n.T("经节点下载测速文件的速度，点「测下载」时才测", "How fast the test file came down through the node, tested when you click Downloads"), false)
		}
		ui.Box().Style(style.Width(nodeMarkW), style.NoShrink(true))
		if it.byOrder {
			ui.Box().Style(style.Width(nodeActW), style.NoShrink(true))
		}
	})
}

// pickNode is a node's row in the node picker. On a phone its name, place
// and numbers are the two lines every phone list of nodes has
// (phoneNodeCells), between the same place in the order and actions; with
// no room there for ↑ and ↓, the row and its grip call arrange instead.
func (u *UI) pickNode(p *pal, rid string, it pickRow, seePage string, phone bool, arrange func(node string)) {
	n := it.n
	fold := it.cols.fold
	if !it.gone {
		u.seeOn(seePage, n.Name, it.url)
		u.seePingOn(seePage, n.Name)
	}
	ordered := it.place > 0
	ink := p.ink
	row := pickRowBtn(p, n.Name, it.on, it.byOrder, phone)
	row.OnClick(func() {
		switch {
		case it.picking:
			name := n.Name
			u.draftPolicy(rid, func(q *routes.Policy) { q.Nodes = toggled(q.Nodes, name) })
		case ordered:
			if fold {
				arrange(n.Name)
			}
		case it.adding:
			u.draftPolicy(rid, func(q *routes.Policy) { q.Order = append(slices.Clone(q.Order), n.Name) })
		case !it.on || !it.fixed:
			u.do(func() error { return u.app.selectNode(rid, n.Name) })
		}
	})
	dropMark := func() {}
	if ordered {
		// Its click does nothing its grip doesn't, and its ↑ ↓ × must reach
		// assistive technology, which a button's insides don't: a group,
		// not a button.
		row.Role(ui.RoleGroup)
		dropMark = u.sortsOrder(p, row, rid, n.Name, it.order)
		if remoteUI() {
			row.Label(n.Display) // the focus stops on it
		}
		u.remoteMoves(row, "order:"+rid, n.Name, n.Display, func() []string { return it.order }, func(to string) {
			u.draftPolicy(rid, func(q *routes.Policy) { q.MoveOrder(n.Name, to) })
		})
	}
	if phone {
		row.Style(style.Height(phoneNodeH(p)), style.Padding(0, nodeRowX))
	}
	row.Children(func() {
		if it.on && phone {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(2), style.Background(p.ink))
		}
		if ordered {
			dropMark()
			g := u.orderGrip(p, row, rid, n.Name)
			if fold {
				g.Role(ui.RoleButton).Label(i18n.T("调整顺序", "Reorder") + ", " + n.Display).AccessHidden(false).Focusable().OnClick(func() { arrange(n.Name) })
				u.takesOrderFocus(g, rid, n.Name, "grip")
			}
		}
		if it.byOrder {
			place := ""
			if ordered {
				place = fmt.Sprint(it.place)
			}
			ui.Text(place).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Width(14), style.NoShrink(true)).
				IgnoreInput(phone) // it lies on the grip
		}
		if phone {
			phonePickCells(p, it)
		} else {
			pickCells(p, it)
		}
		if !it.byOrder {
			return
		}
		ui.Row().Style(style.Width(pickActW(fold)), style.NoShrink(true), style.Gap(nodeActGap), style.Justify(style.End), style.Align(style.Center)).Children(func() {
			if it.adding {
				// ＋ stands where the rows above have ×, as wide as that button.
				ui.Row().Style(style.Width(32), style.Height(20), style.NoShrink(true), style.Margin(0, -6, 0, 0), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					ui.Text("＋").Style(style.FontSize(textMeta), style.TextColor(ink))
				})
				return
			}
			at := it.place - 1
			name := n.Name
			// ↑ and ↓ move the row without a pointer; the focus stays
			// on the row as it moves (shiftOrder).
			move := func(what, glyph, label string, by int, there bool) {
				if !there {
					ui.Box().Style(style.Width(26), style.NoShrink(true))
					return
				}
				b := iconBtn(p, glyph, 13, label).Style(style.Margin(-6, -6, -6, 0))
				u.takesOrderFocus(b, rid, name, what)
				b.OnClick(func() { u.shiftOrder(rid, name, by) })
			}
			if !fold && !remoteUI() {
				move("up", "↑", i18n.T("上移", "Move up"), -1, at > 0)
				move("down", "↓", i18n.T("下移", "Move down"), 1, at < len(it.order)-1)
			}
			iconBtn(p, "×", 15, i18n.T("移除", "Remove")).Style(style.Margin(-6, -6, -6, 0)).OnClick(func() {
				u.draftPolicy(rid, func(q *routes.Policy) {
					q.Order = slices.DeleteFunc(slices.Clone(q.Order), func(s string) bool { return s == name })
				})
			})
		})
	})
}

// pickRowBtn is a row of the node picker as a button, key its key: on is
// whether it is the current one, grip whether a handle leads it.
func pickRowBtn(p *pal, key string, on, grip, phone bool) ui.Element {
	row := ui.ButtonBase().Key(key).Style(style.Padding(8, nodeX()), style.Gap(nodeGap), style.Direction(style.Horizontal), style.Align(style.Center), style.BorderColor(p.hair2), ruleB(p))
	// The current node is marked quietly: a faint wash, not an inverted row
	// that outshines the whole sheet. On a desktop a row is a block in from
	// the sheet's edges, with no line under it.
	if !phone {
		in := float32(space3)
		if grip {
			in = space1 // the handle stands before its place
		}
		row.Style(style.Margin(0, space3, 0, in), style.Padding(8, nodeX()-space3, 8, nodeX()-in), style.Radius(p.r(radiusInner)), style.BorderWidth(0))
	}
	return tableRowFill(row, p, on)
}

// goneWord says why a row's node can't be used: it is no longer listed.
func goneWord(it pickRow) string {
	if it.picked && it.except {
		return i18n.T("已不存在的节点", "Node no longer exists")
	}
	return i18n.T("节点已不存在，会被跳过", "This node is gone and will be skipped")
}

// pickCells are a node's name, place and numbers on a row of the picker's
// table, and the mark of the one chosen.
func pickCells(p *pal, it pickRow) {
	n, ink, sub := it.n, p.ink, p.mute
	// The name and its line give way to the delay: a long name ends
	// in "…" (its tooltip has it whole) instead of pushing the delay
	// past the sheet's edge. The flag leads the name on its line
	// rather than taking a column of its own, so the name has room.
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			flagBadge(p, nodeFlag(n), 12)
			name := ui.Text(n.Display).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(ink), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0),
				style.Strikethrough(it.picked && it.except)).Tooltip(n.Display)
			shimmer(name, it.sw, p)
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			if it.gone {
				ui.Text(goneWord(it)).Style(style.FontSize(textLabel), style.TextColor(sub), style.NoWrap(true))
				return
			}
			if it.showPlace {
				ui.Text(placeName(n)).Style(style.FontSize(textLabel), style.TextColor(sub), style.NoWrap(true), style.NoShrink(true))
			}
			if n.Where.Source != "name" {
				locTag(p, n.Where.Source)
			}
			ui.Text(it.more).Style(style.FontSize(textLabel), style.TextColor(sub), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			if it.words && !n.UDP {
				ui.Text(noUDPWord()).Style(style.FontSize(textLabel), style.TextColor(p.warn), style.NoWrap(true), style.NoShrink(true))
			}
		})
	})
	// Ping, with the recent tests as dots under it: one column, not
	// two, so the name keeps the room.
	dots := float32(nodeColW)
	if !it.testing { // as many as there are, clear of the line before them
		dots = max(dots, stabilityDotsW(n.History))
	}
	ui.Column().Style(style.Width(dots), style.NoShrink(true), style.Gap(4), style.Align(style.End)).Children(func() {
		ui.Text(fmtMs(n.Ping, n.Ping > 0)).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.Width(nodeColW), style.NoWrap(true), style.TextAlign(style.End), style.TextColor(delayColor(p, n.Ping, n.Ping > 0)))
		if it.testing {
			ui.Box().Style(style.Width(36), style.Height(5), style.Radius(p.r(radiusPill)), style.Background(sub.Alpha(.2)))
		} else {
			stabilityDots(p, n.History)
		}
	})
	if p.timedOut(n.Delay, n.Tested) {
		ui.Row().Style(style.Width(nodeColW), style.NoShrink(true), style.Justify(style.End), style.Align(style.Center)).Children(func() { failTag(p, fmtDelay(n), 11) })
	} else if it.words && !n.Tested {
		ui.Text(untestedWord()).Style(style.FontSize(textLabel), style.Width(nodeColW), style.NoShrink(true), style.NoWrap(true), style.TextAlign(style.End), style.TextColor(p.mute))
	} else {
		ui.Text(fmtDelay(n)).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.Width(nodeColW), style.NoShrink(true), style.NoWrap(true), style.TextAlign(style.End), style.TextColor(delayColor(p, n.Delay, n.Tested)))
	}
	if it.downloads {
		downloadCell(p, n.Download, it.downloading)
	}
	// ✓ for a node chosen (fixed, or picked into the range); a dot
	// for the one Auto or the order is on now.
	ui.Row().Style(style.Width(nodeMarkW), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
		switch {
		case it.picked && !it.except, it.on && it.fixed:
			ui.Icon(checkIcon).Style(style.Width(13), style.Height(13), style.TextColor(ink))
		case it.on:
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(radiusPill), style.Background(ink))
		}
	})
}

// nodeColW is the width of the node rows' Ping and main target columns.
// nodeActW is the width of the actions after them in 顺序备用: three icon
// buttons, ↑ ↓ ×, (each 26 wide in the row, its last 6 DIPs hanging into
// the row's padding) nodeActGap apart.
// nodeRowX is a node row's inset at either side, nodeGap the room between
// its columns and nodeMarkW the width of the ✓ at its end. On a desktop a
// row starts where the head over it does, at paneX (nodeX).
const (
	nodeRowX  = space3
	nodeGap   = space2
	nodeMarkW = 14
)

// nodeX is a node row's inset as it is made.
func nodeX() float32 {
	if ui.Untrack(onPhone) {
		return nodeRowX
	}
	return paneX
}

const (
	nodeColW   = 56
	nodeActGap = 10
	nodeActW   = 3*26 + 2*nodeActGap
)

// siteStrip shows how long the route's other test sites take through the
// node it uses, and opens the dialog that changes them.
func (u *UI) siteStrip(p *pal, r RouteView, testing bool, seePage string) {
	if len(r.Sites) == 0 { // the sites are set in 测速's menu
		return
	}
	ui.Row().Style(style.Gap(space3), style.Padding(space3, paneX), style.BorderColor(p.hair2), style.Align(style.Center), ruleB(p)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.GapX(space5), style.GapY(4), style.Align(style.Center), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.Text(i18n.T("经当前节点", "Through this node")).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true)).
				Tooltip(i18n.T("经当前节点请求各站点的耗时，不是下载速度", "Time to request each site through this node, not its download speed"))
			_, node := u.node(r.Node)
			for _, s := range r.Sites {
				if node {
					u.seeOn(seePage, r.Node, s.URL)
				}
				ui.Row().Key(s.URL).Style(style.Gap(6), style.Align(style.Baseline), style.NoShrink(true)).Tooltip(s.URL).Children(func() {
					ui.Text(s.Name).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(p.ink2), style.MaxWidth(150), style.MaxLines(1), style.Ellipsis("…"))
					if testing {
						ui.Box().Style(style.Width(36), style.Height(10), style.Radius(p.r(radiusTag)), style.Background(p.mute.Alpha(.2)))
						return
					}
					if p.timedOut(s.Delay, s.Tested) {
						failTag(p, fmtSite(s), 11)
						return
					}
					ui.Text(fmtSite(s)).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.NoWrap(true), style.TextColor(siteColor(p, s.Delay, s.Tested)))
				})
			}
		})
	})
}

// targetsDialog changes what route rid is tested against. Each change
// takes effect at once; a new main target is tried first and refused if
// it fails.
func (u *UI) targetsDialog(p *pal, rid string) {
	h := &u.home
	ui.Dialog(h.targetsOpen, func(panel ui.Element) {
		panel.Key("targets-dialog")
		dialogBox(panel, p, 440, func() { u.targetsBody(p, rid, func() { h.targetsOpen.Set(false) }) })
	})
}

// targetsBody is what targetsDialog has; done ends it.
func (u *UI) targetsBody(p *pal, rid string, done func()) {
	h := &u.home
	busy := func() bool { return u.pending("targets:" + rid) }
	targets := func() []routes.Target { return u.route(rid).Targets }
	save := func(list []routes.Target) {
		h.targetsErr.Set("")
		if u.app == nil {
			return
		}
		go func() {
			err := u.app.setRouteTargets(rid, list)
			if err != nil && u.win != nil {
				u.win.Update(func() { h.targetsErr.Set(err.Error()) })
			}
		}()
	}
	add := func() {
		if strings.TrimSpace(h.targetsNew.Peek()) == "" || ui.Untrack(busy) {
			return
		}
		t, err := routes.ParseTarget(h.targetsNew.Peek())
		if err != nil {
			h.targetsErr.Set(err.Error())
			return
		}
		h.targetsNew.Set("")
		save(append(slices.Clone(ui.Untrack(targets)), t))
	}
	dialogTitle(p, func() string { return fmt.Sprintf(i18n.T("%s的测速站点", "Test sites of %s"), u.route(rid).Name) })
	ui.Text(i18n.T("第一个是主目标：节点列表的延迟和自动选择都按它。其余的只经当前节点测，用来参考。", "The first is the main target: the node list's delays and Auto go by it. The others are only tested through the current node, for reference.")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
	ui.Column().Children(func() {
		ui.Dynamic(func() {
			list := targets()
			for i, t := range list {
				ui.Row().Key(t.URL).Style(style.Gap(10), style.Padding(7, 0), style.Align(style.Center), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
					ui.Column().Style(style.Gap(1), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						ui.Text(t.Name).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.MaxLines(1), style.Ellipsis("…"))
						ui.Text(t.URL).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…")).Tooltip(t.URL)
					})
					if i == 0 {
						ui.Text(i18n.T("主目标", "Main")).Style(style.FontSize(textLabel), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true), style.NoShrink(true))
						return
					}
					btn(p, i18n.T("设为主目标", "Make main")).Style(style.NoShrink(true)).Disabled(busy).OnClick(func() {
						l := slices.Clone(list)
						l[0], l[i] = l[i], l[0]
						save(l)
					})
					btn(p, i18n.T("移除", "Remove")).Style(style.NoShrink(true)).Disabled(busy).OnClick(func() {
						save(slices.Delete(slices.Clone(list), i, i+1))
					})
				})
			}
		})
	})
	ui.Show(func() bool { return len(targets()) < routes.MaxTargets }, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			label := i18n.T("网址，比如 www.bilibili.com", "An address, like www.bbc.com")
			in := ui.TextInput(h.targetsNew).Placeholder(label).OnSubmit(add)
			ctlField(in.Key("target-new").Label(label), p, ctlM).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
			button(p, i18n.T("添加", "Add"), ctlPlain, ctlM).Disabled(func() bool { return busy() || strings.TrimSpace(h.targetsNew.Get()) == "" }).OnClick(add)
		})
	})
	ui.Show(func() bool { return h.targetsErr.Get() != "" }, func() {
		ui.Text(h.targetsErr).Style(style.FontSize(textMeta), style.TextColor(p.warn))
	})
	dialogFoot(func() {
		button(p, i18n.T("恢复默认", "Reset"), ctlPlain, ctlM).Disabled(busy).OnClick(func() { save(nil) })
		ui.Box().Style(style.Grow(1))
		ui.Show(busy, func() {
			ui.Text(i18n.T("测试中…", "Trying…")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
		})
		button(p, i18n.T("完成", "Done"), ctlPlain, ctlM).OnClick(done)
	})
}

// setNodeSort changes the picker's order explicitly. A frozen picking order
// notices the changed key as the list is worked out again; test results
// and search do not.
func (h *homeUI) setNodeSort(by string) {
	h.sortBy.Set(by)
}

// pickOrderOf is each node's place in the picking list of route rid: the
// order the nodes ranked in by sortBy when the picking began, which it
// keeps until the picking ends or the user explicitly chooses another order.
func (h *homeUI) pickOrderOf(rid, sortBy string, nodes func() []NodeView) map[string]int {
	if h.pickFor != rid || h.pickSortBy != sortBy {
		all := nodes()
		sortNodes(all, func(n NodeView) NodeView { return n }, sortBy)
		h.pickOrder, h.pickFor, h.pickSortBy = nil, rid, sortBy
		for _, n := range all {
			h.pickOrder = append(h.pickOrder, n.Name)
		}
	}
	at := make(map[string]int, len(h.pickOrder))
	for i, name := range h.pickOrder {
		at[name] = i
	}
	return at
}

// missTally counts nodes out of a range by what leaves them out, in the
// order the range's rows go: "地区 8 · 来源 3".
func missTally(q routes.Policy, nodes []NodeView) string {
	n := map[string]int{}
	for _, x := range nodes {
		n[scopeMiss(q, x)]++
	}
	var parts []string
	for _, w := range []struct{ why, say string }{
		{"region", i18n.T("地区 %d", "%d by region")},
		{"provider", i18n.T("来源 %d", "%d by source")},
		{"node", i18n.T("未勾选 %d", "%d not picked")},
		{"except", i18n.T("已排除 %d", "%d excluded")},
	} {
		if n[w.why] > 0 {
			parts = append(parts, fmt.Sprintf(w.say, n[w.why]))
		}
	}
	return strings.Join(parts, " · ")
}

// outOfRangeSay is how many nodes range q leaves out and by what, "" for
// none: only a count, as a list of them would be tested on the group's
// target, where they mostly fail (#282, #377).
func outOfRangeSay(q routes.Policy, nodes []NodeView) string {
	var out []NodeView
	for _, n := range nodes {
		if scopeMiss(q, n) != "" {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return fmt.Sprintf(i18n.T("范围外还有 %d 个节点：%s", "%d more nodes are out of range: %s"), len(out), missTally(q, out))
}

// foundOutSay is what the search found that range q leaves out, "" for
// nothing: one node by name, more by count.
func foundOutSay(q routes.Policy, found []NodeView) string {
	switch len(found) {
	case 0:
		return ""
	case 1:
		why := map[string]string{
			"region":   i18n.T("地区", "its region"),
			"provider": i18n.T("来源", "its source"),
			"node":     i18n.T("没有勾选", "not picked"),
			"except":   i18n.T("已排除", "excluded"),
		}[scopeMiss(q, found[0])]
		return fmt.Sprintf(i18n.T("「%s」不在范围内：%s", "%s is out of range: %s"), found[0].Display, why)
	}
	return fmt.Sprintf(i18n.T("搜到的节点里有 %d 个不在范围内：%s", "%d of the nodes found are out of range: %s"), len(found), missTally(q, found))
}

// rankOf orders the node lists: fastest first, then the failed, then the
// untested last. A row that shows is tested (keepMeasured), and its result
// must not bring another untested row into view: a failure ranked below the
// untested ones did, and the list, row by row, tested every node it has
// while it never stopped moving (#282).
// sortNodes orders items by the node picker's column by: "" the delay to
// the main target, "ping", "down" (fastest first), "name" or "source".
// "source" leaves the providers' original order alone. Nodes with no measure
// go last, and ties keep their order.
func sortNodes[T any](items []T, node func(T) NodeView, by string) {
	if by == "source" {
		return
	}
	const none = 1 << 30
	key := func(n NodeView) float64 {
		switch by {
		case "ping":
			if n.Ping <= 0 {
				return none
			}
			return float64(n.Ping)
		case "down":
			if n.Download == nil || n.Download.Failed || n.Download.Mbps <= 0 {
				return none
			}
			return -n.Download.Mbps
		}
		return float64(rankOf(n))
	}
	if by == "name" {
		slices.SortStableFunc(items, func(a, b T) int { return naturalCompare(node(a).Display, node(b).Display) })
		return
	}
	slices.SortStableFunc(items, func(a, b T) int {
		ka, kb := key(node(a)), key(node(b))
		switch {
		case ka < kb:
			return -1
		case ka > kb:
			return 1
		}
		return 0
	})
}

// naturalCompare compares names as people read them: letters without case,
// and a run of digits by its number, so 香港 2 comes before 香港 10.
func naturalCompare(a, b string) int {
	ar, br := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	digit := func(r rune) bool { return r >= '0' && r <= '9' }
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if digit(ar[i]) && digit(br[j]) {
			si, sj := i, j
			for i < len(ar) && digit(ar[i]) {
				i++
			}
			for j < len(br) && digit(br[j]) {
				j++
			}
			na := strings.TrimLeft(string(ar[si:i]), "0")
			nb := strings.TrimLeft(string(br[sj:j]), "0")
			if len(na) != len(nb) {
				return cmp.Compare(len(na), len(nb))
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			continue
		}
		if ar[i] != br[j] {
			return cmp.Compare(ar[i], br[j])
		}
		i, j = i+1, j+1
	}
	return cmp.Compare(len(ar)-i, len(br)-j)
}

func rankOf(n NodeView) int {
	switch {
	case !n.Tested:
		return 1 << 21
	case n.Delay <= 0:
		return 1 << 20
	}
	return n.Delay
}

// ---- Mode ----

// modeWord is a mode's name.
func modeWord(m string) string {
	switch m {
	case "rule":
		return i18n.T("规则", "Rule")
	case "global":
		return i18n.T("全局", "Global")
	case "direct":
		return i18n.T("直连", "Direct")
	}
	return m
}

// modeNoteNow is modeNote for the routing in use.
func (u *UI) modeNoteNow(m string) string {
	if m == "rule" && u.snap.Get().Imported != nil {
		return i18n.T("按这份配置的规则分流", "Split by this config's rules")
	}
	return modeNote(m)
}

// modeNote is what a mode does, in a few words.
func modeNote(m string) string {
	switch m {
	case "rule":
		return i18n.T("按规则分到 5 条路由", "Split into 5 routes by rule")
	case "global":
		return i18n.T("所有流量走当前出口", "All traffic takes the current exit")
	case "direct":
		return i18n.T("不经过任何节点", "Through no node")
	}
	return ""
}

// section is a row of an expanded view: a title on the left, the
// content, and a control on the right.
func section(p *pal, title, sub string, content func(), control func()) {
	ui.Row().Style(style.Gap(18), style.Padding(14, 0), style.BorderColor(p.hair2), style.Align(style.Start), ruleB(p)).Children(func() {
		ui.Column().Style(style.Width(180), style.Gap(3)).Children(func() {
			dialogTitle(p, title)
			if sub != "" {
				ui.Text(sub).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			}
		})
		ui.Column().Style(style.Grow(1)).Children(content)
		if control != nil {
			control()
		}
	})
}

// ---- Takeover ----

func (u *UI) entryNames() []string {
	var names []string
	if t := u.snap.Get().Takeover; t.On {
		if t.System.Wanted {
			names = append(names, i18n.T("系统代理", "System proxy"))
		}
		if t.Tun.Wanted {
			names = append(names, "TUN")
		}
		if t.Gateway.Wanted {
			names = append(names, i18n.T("网关", "Gateway"))
		}
	}
	return names
}

// lockWord is the exit lock's line under the entries where a group is
// locked and the lock holds by the system proxy alone or not at all:
// which groups it refuses while takeover is off, what stands in for a
// TUN that is lost, or why it can't hold. It follows the snapshot.
func (u *UI) lockWord(p *pal) {
	ui.Dynamic(func() {
		s := u.snap.Get()
		l := s.Takeover.Lock
		if l == nil {
			return
		}
		var names []string
		for _, r := range s.Routes {
			if r.Locked {
				names = append(names, r.Name)
			}
		}
		// Takeover is off, so there is no TUN: only what follows the system
		// proxy reaches bowel to be refused. The line says by what it holds,
		// before the names, which may be cut; the tooltip says what that leaves out.
		text, col := i18n.T("出口锁定 · 经系统代理拦下 ", "Exit lock · refusing via the system proxy: ")+strings.Join(names, i18n.T("、", ", ")), p.ink2
		tip := proxyOnlySay()
		if l.Detail != "" {
			text, tip = l.Detail, l.Detail
		}
		if l.Status == "error" {
			col = p.signal
		}
		ui.Box().Style(style.Height(1), style.BorderStyle(style.Dashed), style.BorderColor(p.hair), style.BorderWidth(1, 0, 0, 0))
		ui.Row().Key("lock-word").Style(style.Gap(6), style.Padding(6, 0), style.Align(style.Center)).Children(func() {
			ui.Icon(lockIcon).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(col))
			ui.Text(text).Style(style.FontSize(textMeta), style.TextColor(col), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(tip)
		})
	})
}

// ---- Routes ----

// The names on the board share one column, so the nodes beside them line
// up: it is as wide as the longest name, from the 58 it had when names
// were short to a share of the cell, past which a name ends in "…".
const (
	routeNameMin   = 58
	routeNameShare = .35
)

// routeNameColumn is the names' column for names this wide, in a cell
// whose rows are avail wide.
func routeNameColumn(widths []float32, avail float32) float32 {
	w := float32(routeNameMin)
	for _, x := range widths {
		w = max(w, float32(math.Ceil(float64(x))))
	}
	return min(w, max(routeNameMin, float32(math.Floor(float64(avail*routeNameShare)))))
}

// routeRowH is a route's row on the board.
const routeRowH = 34

// devNetsShown is whether the board lists 开发者网络: the developer
// networks route anything. It compiles every route (overlayOf): call it
// in a memo, which works it out again only as the snapshot or the
// settings shown change.
func (u *UI) devNetsShown() bool {
	return u.snap.Get().Imported == nil && !overlayOf(u.shownSettings(), u.snap.Get().Dev.Env).Empty()
}

// routeRowItem is a row of 路由组 on the board, as it shows: a group, the
// developer networks' (kind "dev"), or the groups with no room (kind
// "more"). The rows are made again only as theirs change.
type routeRowItem struct {
	kind  string // "route", "dev" or "more"
	rid   string
	name  string
	nameW float32 // the names' column
	// policy is how the group chooses, in a word (policyShort), on 总控.
	policy string
	cut    bool // the name ends in "…"
	// opens: a click opens the group, not only the list.
	opens, dim, locked, anyLocked bool
	node                          NodeView // its node, if it leaves by one
	hasNode, busy                 bool
	url                           string // where its node's delay is tested
	exit, delay                   string
	delayShared                   bool // a delay tested and come back, shared with the list's
	// more's: the groups' ids and how many of them are down.
	hidden []string
	down   int
}

// routeNameStyle is how a group's name is laid out on the board, in the
// toolkit's face; routeNameFace, in p's.
var routeNameStyle = style.Of(style.FontSize(textBody), style.FontWeight(600))

func routeNameFace(p *pal) style.Attr { return p.face(routeNameStyle) }

func (u *UI) routesNormal(p *pal, w, h float32) {
	short := u.home.layout().short
	pad(16).Children(func() {
		boardKicker(p, "routes", i18n.T("路由组", "Route groups"), u.hasRoutesTab())
		var list ui.Element
		if short {
			// A phone on its side: too short for more than a row or two,
			// so every group is there, a scroll away.
			list = ui.ScrollView().Key("routes-normal")
		} else {
			list = ui.Column().Key("routes-normal").Style(style.Overflow(style.ClipY))
		}
		list.Style(style.Grow(1), style.MinHeight(0), style.Margin(6, 0, 0, 0)).Children(func() {
			// The window's width, read here: the rows are worked out again as
			// the snapshot changes, wherever that is written from.
			win := ui.Current().Size()
			phone := func() bool { ww := win.Get().Width; return ww > 0 && ww < phoneWidth }
			ui.ForStore(func() []routeRowItem { return u.routeRows(p, w, h, short, phone()) }, func(r routeRowItem) string { return r.kind + ":" + r.rid }, func(rs *ui.Store[routeRowItem]) {
				switch rs.Peek().kind {
				case "dev":
					u.devRow(p, rs)
				case "more":
					u.routesMore(p, rs)
				default:
					u.routeRow(p, rs)
				}
			})
		})
	})
}

// routeRows are the board's rows of 路由组 in a cell w×h.
func (u *UI) routeRows(p *pal, w, h float32, short, phone bool) []routeRowItem {
	s := u.snap.Get()
	var shown []RouteView
	var other *RouteView
	for _, r := range s.Routes {
		if r.ID == routes.Default {
			other = &r
			continue
		}
		shown = append(shown, r)
	}
	// The developer networks first, as in the list they open: before
	// every group, and kept direct.
	// Only a phone's board has the row; the desktop lists them in 路由组.
	dev := phone && u.devNetsShown()
	if s.Imported == nil { // in the order they match
		order := u.shownSettings().Routing.GroupOrder()
		slices.SortStableFunc(shown, func(a, b RouteView) int {
			return cmp.Compare(slices.Index(order, a.ID), slices.Index(order, b.ID))
		})
	}
	// As many rows as fit, 其他流量 last whatever: it is where the rest
	// goes. What doesn't fit is one row more that says how many.
	room := int((h - 16 - 18 - 30) / routeRowH)
	if dev {
		room--
	}
	var hidden []RouteView
	total := len(shown)
	if other != nil {
		total++
	}
	if h > 0 && total > room && !short {
		keep := max(1, room-2)
		if other == nil {
			keep = max(1, room-1)
		}
		if keep < len(shown) {
			shown, hidden = shown[:keep], shown[keep:]
		}
	}
	if other != nil {
		shown = append(shown, *other)
	}
	// Measured in the skin's face, which may be wider than the toolkit's: a
	// column as wide as the toolkit's cut Streaming to Stream….
	face := routeNameFace(p)
	if p.largeText {
		face = style.Of(face, style.FontSize(p.measureSize(textBody)))
	}
	var widths []float32
	for _, r := range shown {
		widths = append(widths, ui.ShapeText(r.Name, face, 0).Width)
	}
	devName := i18n.T("开发者网络", "Developer networks")
	all := widths
	if dev {
		all = append(slices.Clone(widths), ui.ShapeText(devName, face, 0).Width)
	}
	nameW := routeNameColumn(all, w-32)
	anyLocked := u.anyLocked()
	var out []routeRowItem
	if dev {
		word := i18n.T("直接连接", "Direct")
		if ts := s.Dev.Env.Tailscale; ts.Installed {
			word = "Tailscale " + meshWord(u.shownSettings(), ts)
		}
		out = append(out, routeRowItem{kind: "dev", rid: "devnets", name: devName, nameW: nameW, anyLocked: anyLocked, exit: word})
	}
	for i, r := range shown {
		rid := r.ID
		it := routeRowItem{kind: "route", rid: rid, name: r.Name, nameW: nameW, cut: widths[i] > nameW,
			opens:  !r.Direct || routes.ChoosesExit(rid) && !s.byConfig(rid),
			policy: u.policyShort(r), dim: !u.inMode(rid), locked: r.Locked, anyLocked: anyLocked, busy: u.pending("node:" + rid)}
		it.exit, it.delay = i18n.T("直接连接", "Direct"), i18n.T("国内 · 局域网", "Domestic · LAN")
		if r.Reject {
			it.exit, it.delay = noNodeWord(r), ""
		}
		n, ok := u.node(r.Node)
		if ok && !r.Direct {
			it.node, it.hasNode = n.On(rid), true
			it.exit, it.delay = it.node.Display, fmtDelay(it.node)
			it.delayShared = it.node.Tested && !p.timedOut(it.node.Delay, it.node.Tested)
		} else if r.Direct && routes.ChoosesExit(rid) && !s.byConfig(rid) {
			it.delay = "—" // direct by choice, whatever it holds
		} else if !r.Direct && r.Locked {
			it.exit, it.delay = u.exitWord(r), "" // refused, where another group goes direct
		}
		if it.hasNode {
			// The row shows no history: a test coming back makes it again
			// only as its delay changes.
			it.node.History, it.url = nil, r.Main.URL
		}
		out = append(out, it)
	}
	if len(hidden) > 0 {
		more := routeRowItem{kind: "more", rid: "more"}
		for _, r := range hidden {
			more.hidden = append(more.hidden, r.ID)
			if _, say := lockNow(r); say != "" {
				more.down++
			} else if n, ok := u.node(r.Node); ok && !r.Direct && n.Tested && n.Delay <= 0 {
				more.down++
			}
		}
		out = append(out, more)
	}
	return out
}

// devRow is the developer networks' row on the board: kept direct, before
// every group; it opens the list, where they are at the top.
func (u *UI) devRow(p *pal, rs *ui.Store[routeRowItem]) {
	b := ui.ButtonBase().Key("devnets").Style(style.Direction(style.Horizontal), style.Gap(10), style.Height(routeRowH), style.NoShrink(true), style.Align(style.Center)).
		OnClick(func() { u.openRoutes("", "") })
	b.Children(func() {
		u.shareBox("card:devnets", rowLine(p))
		u.shareMark("devnets", func() ui.Element { return swatch(p.faint, 8).Style(style.NoShrink(true)) })
		u.share(routeNameMatch{"devnets"}, "route:devnets", func() ui.Element {
			return ui.Text(func() string { return rs.Get().name }).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.Width(func() float32 { return rs.Get().nameW }), style.NoShrink(true), style.SingleLine(true))
		})
		ui.Show(func() bool { return rs.Get().anyLocked }, func() {
			ui.Box().Style(style.Width(11), style.Height(11), style.NoShrink(true), style.Margin(0, 0, 0, -4))
		})
		ui.Text(func() string { return rs.Get().exit }).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
	})
}

// routesMore is the row for the groups the board has no room for: their
// colors, how many, how many are down, and the way to all of them.
func (u *UI) routesMore(p *pal, rs *ui.Store[routeRowItem]) {
	b := ui.ButtonBase().Key("routes-more").Style(style.Direction(style.Horizontal), style.Gap(8), style.Height(routeRowH), style.Align(style.Center)).Group().
		OnClick(func() { u.openRoutes("", "") })
	b.Children(func() {
		ui.Dynamic(func() {
			r := rs.Get()
			ui.Row().Style(style.Gap(3), style.NoShrink(true)).Children(func() {
				for _, rid := range r.hidden {
					swatch(p.routeColor(rid), 7)
				}
			})
			ui.Textf(i18n.T("+%d 个路由组", "+%d more groups"), len(r.hidden)).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true))
			if r.down > 0 {
				ui.Textf(i18n.T("· %d 条不通", "· %d down"), r.down).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.NoWrap(true))
			}
		})
		ui.Spacer()
		more := i18n.T("展开 →", "Open →")
		if u.hasRoutesTab() {
			more = i18n.T("路由组 →", "Routes →")
		}
		ui.Text(more).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
	})
}

func (u *UI) routeRow(p *pal, rs *ui.Store[routeRowItem]) {
	rid := rs.Peek().rid
	b := ui.ButtonBase().Key(rid).Style(style.Direction(style.Horizontal), style.Gap(10), style.Height(routeRowH), style.NoShrink(true), style.Align(style.Center),
		ui.LiveOpacity(func() float32 {
			if rs.Get().dim {
				return .35
			}
			return 1
		})).
		OnClick(func() {
			if u.hasRoutesTab() {
				u.openRoutes(rid, "")
				return
			}
			sub := ""
			if rs.Peek().opens {
				sub = rid
			}
			u.home.open("routes", sub)
		})
	b.Children(func() {
		u.shareBox("card:"+rid, rowLine(p))
		u.shareMark(rid, func() ui.Element { return swatch(p.routeColor(rid), 8).Style(style.NoShrink(true)) })
		u.share(routeNameMatch{rid}, "route:"+rid, func() ui.Element {
			return ui.Text(func() string { return rs.Get().name }).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.Width(func() float32 { return rs.Get().nameW }), style.NoShrink(true), style.SingleLine(true)).
				Tooltip(func() string {
					r := rs.Get()
					if r.cut {
						return r.name
					}
					return ""
				})
		})
		// The lock's slot, on every row once one is locked, so that the
		// exits stay in a column.
		type lockSlot struct{ locked, any bool }
		ui.DynamicOn(func() lockSlot { r := rs.Get(); return lockSlot{r.locked, r.anyLocked} }, func(ls lockSlot) {
			if ls.locked {
				lockMark(p, func() RouteView { return u.route(rid) }, 11).Style(style.Margin(0, 0, 0, -4))
			} else if ls.any {
				ui.Box().Style(style.Width(11), style.Height(11), style.NoShrink(true), style.Margin(0, 0, 0, -4))
			}
		})
		type seenTarget struct{ name, url string }
		ui.DynamicOn(func() seenTarget {
			r := rs.Get()
			if !r.hasNode {
				return seenTarget{}
			}
			return seenTarget{r.node.Name, r.url}
		}, func(t seenTarget) {
			if t.name != "" {
				u.see(t.name, t.url)
			}
		})
		type exitKey struct {
			hasNode, busy bool
			nodeName      string
			flag          string
		}
		u.share(routeExitMatch(rid), "exit:"+rid, func() ui.Element {
			return ui.Row().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() exitKey {
					r := rs.Get()
					return exitKey{r.hasNode, r.busy, r.node.Name, nodeFlag(r.node)}
				}, func(k exitKey) {
					text := func() ui.Element {
						return shimmer(ui.Text(func() string { return rs.Get().exit }).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).
							ContentTransition(morphText), k.busy, p)
					}
					if k.hasNode {
						flagged(p, rs.Peek().node, 14, func() { text() }).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
						return
					}
					text()
				})
			})
		})
		delay := ui.Text(func() string { return rs.Get().delay }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
		if rs.Peek().delayShared {
			delay.Style(fly(delayMatch{rid}))
		}
	})
}

// ---- Speed ----

// speed is how fast now, shared by every view of 流量, which all make it
// here, so that it only changes size between them: the download, size big,
// and, with up, the upload.
func (u *UI) speed(p *pal, size float32, up bool) ui.Element {
	return u.share(speedMatch{}, "speed", func() ui.Element { return speedLine(p, u.tick.Get, size, up) })
}

// speedLine is the rates t gives now: down, size big, then, with showUp,
// up.
func speedLine(p *pal, t func() Tick, size float32, showUp bool) ui.Element {
	k := size / textPage
	unit := max(10, 11.5*k)
	rate := func(b func() int64, i int) func() string {
		return func() string {
			v, unit := splitRate(b())
			return [2]string{v, unit}[i]
		}
	}
	down := func() int64 { return t().Down }
	up := func() int64 { return t().Up }
	return ui.Row().Style(style.Gap(20), style.Align(style.Baseline)).Children(func() {
		ui.Row().Style(style.Align(style.Baseline), style.Gap(3), style.NoShrink(true)).Children(func() {
			dv := rate(down, 0)
			disp(ui.Text(func() string { return "↓ " + dv() }), p).Style(style.FontSize(size), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink), style.NoWrap(true))
			ui.Text(rate(down, 1)).Style(style.FontSize(unit), style.TextColor(p.mute), style.NoWrap(true))
		})
		if !showUp {
			return // the download alone: the upload is the open 流量's
		}
		ui.Row().Style(style.Align(style.Baseline), style.Gap(3), style.NoShrink(true)).Children(func() {
			uv := rate(up, 0)
			ui.Text(func() string { return "↑ " + uv() }).Style(style.FontSize(15*k), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.NoWrap(true))
			ui.Text(rate(up, 1)).Style(style.FontSize(unit), style.TextColor(p.mute), style.NoWrap(true))
		})
	})
}

// sharedBars is the last 90 seconds' bars, hh tall, under the map and in
// its expanded view: one box between them, which grows and moves as the
// map opens rather than one set of bars going and another coming, the
// same seconds in both.
func (u *UI) sharedBars(p *pal, hh float32) ui.Element {
	return ui.Box().Key("bars-slot").Style(style.Height(hh), style.Width(style.Fill), style.NoShrink(true)).Children(func() {
		u.shareBox("bars", func() ui.Element { return u.trafficBars(p, 90) })
	})
}

// trafficBars stacks each second's download by route, in route colors.
func (u *UI) trafficBars(p *pal, n int) ui.Element {
	h := &u.home
	e := ui.Box().Style(style.Width(style.Fill))
	ui.Effect(func() {
		h.hist.Get()
		u.snap.Get()
		u.focused()
		e.Repaint()
	})
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		hist := h.hist.Peek()
		if len(hist) > n {
			hist = hist[len(hist)-n:]
		}
		// Not taken over and nothing recorded: a flat line. What was recorded
		// is drawn either way, as an app pointed at the port makes it.
		if !u.snap.Peek().Takeover.On && !ui.Untrack(h.moved) {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.hair, 0)
			return
		}
		var peak int64 = 1
		for _, t := range hist {
			peak = max(peak, t.Down)
		}
		bw := r.W / float32(n)
		off := float32(n - len(hist))
		for i, t := range hist {
			y := r.Y + r.H
			order, col, by := u.barColors(p, t)
			for _, id := range order {
				v := by[id]
				if v <= 0 {
					continue
				}
				bh := r.H * float32(v) / float32(peak) / 1.05
				pt.Fill(ui.Rect{X: r.X + (off+float32(i))*bw + .5, Y: y - bh, W: max(bw-1.2, .5), H: bh}, col(id), 0)
				y -= bh
			}
		}
	})
}

// ---- Apps ----

// cellNarrow is whether the cell being built is too narrow for its lines'
// furniture: a tablet upright gives 连接 and 流量 under 200 DIPs each. Its
// lines then keep their words and drop what sits beside them (an app's
// host and bar, an event's time, the foot's count, the upload speed),
// rather than run over each other. 连接's own views take it as an argument.
var cellNarrow bool

// appRows are the apps the tick has, rows with a binding of each: kept as
// the rates change, so they slide as the order does.
func (u *UI) appRows(apps func() []AppRate, row func(app string, a func() AppRate)) {
	ui.ForStore(apps, func(a AppRate) string { return a.App }, func(a *ui.Store[AppRate]) {
		row(a.Peek().App, a.Get)
	})
}

// appsPeak is the busiest app's download, which the bars are relative to.
func (u *UI) appsPeak() int64 {
	var peak int64 = 1
	for _, a := range u.tick.Get().Apps {
		peak = max(peak, a.Down)
	}
	return peak
}

func (u *UI) appsNormal(p *pal, box ui.Rect) {
	narrow := box.W < 260
	peak := ui.NewMemo(u.appsPeak)
	pad(14).Children(func() {
		boardKicker(p, "apps", connsWord(), false)
		// Who is using it, the busiest two, then what just happened, as
		// many lines as there is room for.
		ui.Column().Style(style.Gap(4), style.Margin(6, 0, 0, 0), style.NoShrink(true)).Children(func() {
			ui.Show(func() bool { return len(u.tick.Get().Apps) == 0 }, func() {
				ui.Text(i18n.T("现在没有经过 Bowel 的连接", "No connections through Bowel right now")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			})
			// One when two would push the foot past the cell's padding (960×660).
			shown := homeRows(2)
			if box.H < 130 {
				shown = 1
			}
			top := func() []AppRate { a := u.tick.Get().Apps; return a[:min(len(a), shown)] }
			u.appRows(top, func(app string, a func() AppRate) {
				ui.Row().Key(app).Style(style.Gap(10), style.Align(style.Center), ui.Animate(&ui.Transition{Animation: motion, Position: true, Size: true, Colors: true, Shadow: true})).Children(func() {
					ui.Row().Style(style.Gap(6), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
						u.share(appMatch{app}, "app:"+app, func() ui.Element {
							// At most most of the room, so the host still shows.
							return ui.Text(app).Style(style.FontSize(textMeta), style.TextColor(p.ink), style.MaxLines(1), style.Ellipsis("…"), style.NoShrink(true), style.MaxWidth(110))
						})
						if !narrow {
							ui.Text(func() string { return a().Host }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
						}
					})
					if !narrow {
						appBar(p, a, peak, 56)
					}
					// Its own width at the column's end, not a box it is
					// aligned in, so that it travels as the words it is.
					ui.Row().Style(style.Width(64), style.NoShrink(true), style.Justify(style.End)).Children(func() {
						u.share(rateMatch{app}, "rate:"+app, func() ui.Element {
							return ui.Text(func() string { return fmtRate(a().Down) }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.NoWrap(true))
						})
					})
				})
			})
		})
		ui.Box().Style(style.Height(1), style.Margin(6, 0, 5, 0), style.NoShrink(true), style.BorderStyle(style.Dashed), style.BorderColor(p.hair), style.BorderWidth(1, 0, 0, 0))
		ui.Column().Style(style.Gap(5), style.Grow(1), style.MinHeight(0), style.Overflow(style.ClipY)).Children(func() {
			ui.Show(func() bool { return len(u.events()) == 0 }, func() {
				ui.Text(i18n.T("没有经过 Bowel 的流量", "No traffic through Bowel")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			})
			// Whole lines only, as many as its height leaves room for.
			n := min(6, max(1, int((box.H-125)/20)))
			u.eventLines(p, n, narrow)
		})
		u.eventsFoot(p, narrow)
	})
}

// appBar is an app's download as a bar w wide, relative to the busiest
// app's (peak), in its route's color.
func appBar(p *pal, a func() AppRate, peak *ui.Memo[int64], w float32) {
	ui.Box().Style(style.Width(w), style.Height(3), style.Radius(p.r(radiusMark)), style.Background(p.hair), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(func() style.Length { return style.Percent(float32(a().Down) / float32(peak.Get()) * 100) }), style.Height(style.Fill), style.Radius(p.r(radiusMark)),
			style.Background(func() style.Color { return p.routeColor(a().Route) }))
	})
}

// connsWord is the connections cell's name: who is using it and what
// just happened, together.
func connsWord() string { return i18n.T("连接", "Connections") }

// appsTable is the open cell's list of apps: a press leads to an app's
// connections in 活动.
func (u *UI) appsTable(p *pal, apps func() []AppRate) {
	peak := ui.NewMemo(func() int64 {
		var peak int64 = 1
		for _, a := range apps() {
			peak = max(peak, a.Down)
		}
		return peak
	})
	nameW, barW := float32(160), float32(100)
	if l := u.home.layout(); l.column && l.w < 640 { // the host keeps room to be read
		nameW, barW = 110, 56
	}
	u.appRows(apps, func(app string, a func() AppRate) {
		// The hover reaches out past the text, which keeps to the cards' edge.
		ui.ButtonBase().Key(app).Style(style.Direction(style.Horizontal), style.Gap(14), style.Padding(11, 6), style.Margin(0, -6), style.Align(style.Center), style.Radius(p.r(radiusInner)), style.BorderColor(p.hair2), ruleB(p),
			style.Hover(style.Background(p.hover))).
			OnClick(func() { u.act.filterApp(app); u.page.Set("activity") }).Children(func() {
			u.share(appMatch{app}, "app:"+app, func() ui.Element {
				return ui.Text(app).Style(style.FontSize(textRow), style.FontWeight(700), style.TextColor(p.ink), style.Width(nameW), style.NoShrink(true), style.MaxLines(1), style.Ellipsis("…")).Tooltip(app)
			})
			ui.Text(func() string { return a().Host }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
			appBar(p, func() AppRate { r := a(); r.Route = u.toldApart(r.Route); return r }, peak, barW)
			ui.Text(func() string { return fmtRate(a().Down) }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.ink), style.Width(80), style.NoShrink(true), style.NoWrap(true), style.TextAlign(style.End))
			ui.Text(func() string { return fmt.Sprintf(i18n.T("%d 连接", "%d conns"), a().Conns) }).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MinWidth(54), style.NoShrink(true), style.NoWrap(true))
			ui.Text("›").Style(style.FontSize(textBody), style.TextColor(p.mute), style.NoShrink(true))
		})
	})
}

func (u *UI) appsExpanded(p *pal) {
	u.detailHead(p, "apps", connsWord(), func() { detailTitle(p, i18n.T("应用与实时事件", "Apps and live events")) }, func() {
		btn(p, i18n.T("在活动中查看 →", "View in Activity →")).OnClick(func() { u.act.showAllConns(); u.page.Set("activity") })
	})
	ui.ScrollView().Key("apps-x").Style(style.Grow(1), style.Padding(14, paneX, 18, paneX)).Children(func() {
		kicker(p, i18n.T("谁在用", "Who's using it"))
		u.appsTable(p, func() []AppRate { return u.tick.Get().Apps })
		ui.Show(func() bool { return len(u.tick.Get().Apps) == 0 }, func() {
			ui.Text(i18n.T("现在没有经过 Bowel 的连接", "No connections through Bowel right now")).Style(style.FontSize(textBody), style.TextColor(p.mute), style.Padding(20, 0))
		})
		ui.Box().Style(style.Height(22))
		kicker(p, i18n.T("实时事件", "Live events"))
		ui.Column().Key("events-x").Style(style.Gap(7), style.Margin(8, 0, 0, 0)).Children(func() {
			u.eventLines(p, -1, false)
		})
	})
	ui.Column().Style(style.Padding(0, paneX, 14, paneX)).Children(func() { u.eventsFoot(p, false) })
}

// ---- Events ----

// keyedEvent is an event with a key of its own among those shown: its
// time and words, and how many older ones had the same, so that it keeps
// its key as newer ones come.
type keyedEvent struct {
	Event
	key string
}

func keyEvents(evs []Event) []keyedEvent {
	out := make([]keyedEvent, len(evs))
	seen := map[string]int{}
	for i := len(evs) - 1; i >= 0; i-- { // oldest first
		ev := evs[i]
		k := fmt.Sprintf("%d:%s", ev.Time.UnixNano(), ev.Text)
		out[i] = keyedEvent{ev, fmt.Sprintf("%s:%d", k, seen[k])}
		seen[k]++
	}
	return out
}

// eventLines are 刚刚's lines, the newest n (all for n < 0); a new one
// comes in from above.
func (u *UI) eventLines(p *pal, n int, narrow bool) {
	evs := func() []keyedEvent {
		e := keyEvents(u.events())
		if n >= 0 {
			e = e[:min(len(e), n)]
		}
		return e
	}
	ui.For(evs, func(ev keyedEvent) string { return ev.key }, func(ev keyedEvent) {
		u.eventLine(p, ev.Event, ev.key, narrow)
	})
}

var eventEnter = ui.Animate(&ui.Transition{Animation: motion})

// eventLine is an event's line, key its own among those shown; narrow,
// its words alone.
func (u *UI) eventLine(p *pal, ev Event, key string, narrow bool) {
	ui.Row().Key(key).Style(style.Gap(8), style.Enter(style.Y(-4)), eventEnter).Children(func() {
		if !narrow {
			ui.Text(ev.Time.Format("04:05")).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(40))
		}
		col := p.ink2
		if ev.Failed {
			col = p.signal
		}
		if narrow {
			// Its words alone, ellipsized at the cell's edge: not the shared
			// piece, which keeps its whole line to fly with.
			ui.Text(ev.Text).Style(style.FontSize(textMeta), style.TextColor(col), style.MaxLines(1), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			return
		}
		// The words are a piece of their own, which 刚刚's other views
		// have too: they travel between them.
		u.eventText(p, ev, key, textMeta, col)
		// The group as it is called now: an event's line is made once.
		where := func() string {
			where := u.route(ev.Route).Name
			if ev.Node != "" {
				where += " · " + ev.Node
			}
			if ev.Failed {
				where += i18n.T(" · 失败", " · Failed")
			}
			return where
		}
		ui.Text(where).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
	})
}

// eventText is an event's words, shared between 刚刚's views; key is its
// own among those shown (keyEvents).
func (u *UI) eventText(p *pal, ev Event, key string, size float32, col style.Color) ui.Element {
	return u.share(eventMatch{key}, "ev:"+key, func() ui.Element {
		return ui.Text(ev.Text).Style(style.FontSize(size), style.TextColor(col), style.NoWrap(true), style.NoShrink(true))
	})
}

// routeExitMatch is the Match of route rid's exit in 路由组: the default
// route's own, apart from the hero's exit, which is the same node.
func routeExitMatch(rid string) any {
	if rid == routes.Default {
		return exitMatch{"routes:" + rid}
	}
	return exitMatch{rid}
}

// colorsMove eases an element's colors as they change.
var colorsMove = ui.Animate(&ui.Transition{Animation: motion, Colors: true})

// heroLogo is the logo's line on top of the hero, shared by its views.
func (u *UI) heroLogo(p *pal, h float32) ui.Element {
	return u.share(logoMatch{}, "logo", func() ui.Element { return logoMark(p.ink2, h) }).Style(style.Margin(0, 2, 0, 0))
}

// events are 刚刚's events: those held while paused, the live ones otherwise.
func (u *UI) events() []Event {
	if p := u.home.paused.Get(); p != nil {
		return p
	}
	return u.tick.Get().Events
}

// eventsFoot is 刚刚's last line: how it stands, pause or go on, the log;
// narrow, without how it stands.
func (u *UI) eventsFoot(p *pal, narrow bool) {
	h := &u.home
	ui.Row().Key("events-foot").Style(style.Gap(12), style.Margin(6, 0, 0, 0), style.Align(style.Center)).Children(func() {
		if narrow {
			ui.Spacer()
		} else {
			st := func() string {
				t := u.tick.Get()
				st := i18n.T("实时", "Live")
				if paused := h.paused.Get(); paused != nil {
					n := 0
					var last time.Time
					if len(paused) > 0 {
						last = paused[0].Time
					}
					for _, ev := range t.Events {
						if ev.Time.After(last) {
							n++
						}
					}
					st = fmt.Sprintf(i18n.T("已暂停 · %d 条新事件", "Paused · %d new"), n)
				}
				return fmt.Sprintf(i18n.T("%d 个连接 · ", "%d connections · "), t.Active) + st
			}
			ui.Text(st).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Grow(1), style.NoWrap(true), style.Shrink(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
		}
		ui.DynamicOn(func() bool { return h.paused.Get() != nil }, func(paused bool) {
			label := i18n.T("暂停", "Pause")
			if paused {
				label = i18n.T("继续", "Resume")
			}
			link(p, label, func() {
				if h.paused.Peek() != nil {
					h.paused.Set(nil)
				} else {
					h.paused.Set(append([]Event{}, u.tick.Peek().Events...))
				}
			})
		})
		link(p, i18n.T("完整日志 →", "Full log →"), func() { u.act.showLogs(); u.page.Set("activity") })
	})
}

// rulesWord is "rule" or "rules" for n, in English; Chinese has no plural
// and its format strings leave the word out.
func rulesWord(n int) string {
	if n == 1 {
		return "rule"
	}
	return "rules"
}

// compactRouteItem is one row of 路由组's taller compact view, updated in
// place through ui.ForStore so delay and share ticks never recreate the
// row's shared elements or trigger spurious flights over neighboring cells.
type compactRouteItem struct {
	id    string
	name  string
	share float64
	last  bool
	has   bool
	node  NodeView
	word  string
}

// compactRouteRows are the groups in 路由组's taller compact view: each
// on its exit, its color down the side, its share of today and its delay.
func (u *UI) compactRouteRows(p *pal) {
	items := func() []compactRouteItem {
		rows := u.proxiedRoutes()
		for _, r := range u.snap.Get().Routes {
			if r.ID == routes.Default && !u.hasRoutesTab() { // 总控's hero has it
				rows = append(rows, r)
			}
		}
		out := make([]compactRouteItem, len(rows))
		for i, r := range rows {
			n, ok := u.node(r.Node)
			n = n.On(r.ID) // the delay of the group's own site, as in the board's row
			word := ""
			if !ok {
				word = u.exitWord(r)
			}
			out[i] = compactRouteItem{
				id:    r.ID,
				name:  r.Name,
				share: r.Share,
				last:  i == len(rows)-1,
				has:   ok,
				node:  n,
				word:  word,
			}
		}
		return out
	}
	ui.ForStore(items, func(it compactRouteItem) string { return it.id }, func(st *ui.Store[compactRouteItem]) {
		rid := st.Peek().id
		row := ui.Row().Key(rid).Style(style.Gap(10), style.Align(style.Stretch), style.Padding(8, 0))
		row.Children(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), stay(boxMatch{"card:" + rid}),
				ruleB(p), style.BorderColor(func() style.Color {
					if st.Get().last {
						return style.Transparent
					}
					return p.hair2
				})).IgnoreInput(true).AccessHidden(true)
			swatch(p.routeColor(rid), 8).Style(style.NoShrink(true), style.Margin(4, 0, 0, 0), stay(swatchMatch{rid}))
			ui.Column().Style(style.Gap(3), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						ui.Text(func() string { return st.Get().name }).Style(style.FontSize(textLabel), style.FontWeight(600), style.TextColor(p.mute), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), stay(routeNameMatch{rid}))
					})
					ui.Show(func() bool { return st.Get().share > 0 && !u.hasRoutesTab() }, func() {
						ui.Text(func() string { return fmt.Sprintf("%d%%", int(st.Get().share*100+.5)) }).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.faint), style.NoWrap(true), style.NoShrink(true))
					})
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					// The same node, name and delay as the board's row
					// has: they travel between the two lists.
					stayed(routeExitMatch(rid), func() ui.Element {
						return ui.Row().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0)).Children(func() {
							type exitKey struct {
								has  bool
								flag string
							}
							ui.DynamicOn(func() exitKey {
								it := st.Get()
								return exitKey{has: it.has, flag: nodeFlag(it.node)}
							}, func(ek exitKey) {
								if !ek.has {
									ui.Text(func() string { return st.Get().word }).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink2), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0))
									return
								}
								flagged(p, st.Peek().node, textRow, func() {
									ui.Text(func() string { return st.Get().node.Display }).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(func() string { return st.Get().node.Display })
								}).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
							})
						})
					})
					stayed(delayMatch{rid}, func() ui.Element {
						return ui.Row().Style(style.NoShrink(true), style.Align(style.Center)).Children(func() {
							ui.DynamicOn(func() uint8 {
								it := st.Get()
								switch {
								case !it.has || !it.node.Tested:
									return 0
								case p.timedOut(it.node.Delay, it.node.Tested):
									return 1
								default:
									return 2
								}
							}, func(kind uint8) {
								switch kind {
								case 1:
									failTag(p, fmtDelay(st.Peek().node), 10.5)
								case 2:
									ui.Text(func() string { return fmtDelay(st.Get().node) }).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(func() style.Color {
										n := st.Get().node
										return delayColor(p, n.Delay, n.Tested)
									}), style.NoWrap(true), style.NoShrink(true))
								}
							})
						})
					})
				})
			})
		})
	})
}
