package main

// The exit map: an arc from 你 to the exit of each route, thicker for
// more traffic, with comets coming back along it as it downloads (mapFlow).
// The view fits whatever
// places are known (you may be anywhere), wrapping longitudes around you
// so that arcs take the short way. Arc ends, widths and opacities ease to
// their targets, so switching a node slides its arc to the new city.

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/geo"
	"github.com/oboo/moho/internal/i18n"
)

// youTrace, if set, sees where you are drawn on the map in each frame, and
// where its land's dots are laid out from (one is there); for tests.
var youTrace func(x, y, landX, landY float32)

// turnsTrace, if set, sees by how much each turn of the world the map
// draws you, the routes and the places on is moved, in each frame; for
// tests.
var turnsTrace func(shifts []float32)

// mapTrace, if set, sees the map's box and the names written on it in
// each frame, with their marks; for tests.
var mapTrace func(r ui.Rect, names []mapName)

// legendTrace, if set, sees the rows of the map's legend as laid out.
var legendTrace func(rows []ui.Rect)

// cardTrace, if set, sees a route card's node name and delay as laid out.
var cardTrace func(route string, name, delay ui.Rect)

type mapName struct {
	text        string
	mark, label ui.Rect
}

func bg() context.Context { return context.Background() }

type mapPoint struct {
	x, y  float32 // 0–1 within the map
	label string
	known bool
}

// projection fits places into a unit square, equirectangular, with the
// longitudes unwrapped around the user's.
type projection struct {
	lon0, lon1, lat0, lat1 float64
	aspect                 float64 // of the area it is fitted to, w/h
	span                   float32 // the share of the width it may use, from the left
}

func (pr projection) spanOr1() float32 {
	if pr.span <= 0 {
		return 1
	}
	return pr.span
}

func (pr projection) at(lat, lon float64) (float32, float32) {
	x := (lon - pr.lon0) / (pr.lon1 - pr.lon0) * float64(pr.spanOr1())
	y := (pr.lat1 - lat) / (pr.lat1 - pr.lat0)
	return float32(x), float32(y)
}

func unwrap(lon, around float64) float64 {
	for lon-around > 180 {
		lon -= 360
	}
	for lon-around < -180 {
		lon += 360
	}
	return lon
}

// maxLonSpan is the most of the world, in degrees of longitude, a map
// shows across.
const maxLonSpan = 300

func fit(places []*Place, around float64, aspect float64) projection {
	lon0, lon1, lat0, lat1 := 1e9, -1e9, 1e9, -1e9
	for _, pl := range places {
		lon := unwrap(pl.Lon, around)
		lon0, lon1 = math.Min(lon0, lon), math.Max(lon1, lon)
		lat0, lat1 = math.Min(lat0, pl.Lat), math.Max(lat1, pl.Lat)
	}
	if lon0 > lon1 { // nothing known: East Asia
		lon0, lon1, lat0, lat1 = 96, 150, -4, 46
	}
	// At least 40°×24°, padded, and shaped like the area.
	cx, cy := (lon0+lon1)/2, (lat0+lat1)/2
	w, h := math.Max(lon1-lon0, 40)*1.3, math.Max(lat1-lat0, 24)*1.45
	k := math.Cos(cy * math.Pi / 180) // a degree of longitude is shorter away from the equator
	if w*k/h < aspect {
		w = h * aspect / k
	} else {
		h = w * k / aspect
	}
	// A strip wider than a turn of the world would show it twice over: it
	// shows a band of it instead, at most 300° across.
	if w > maxLonSpan {
		w = maxLonSpan
		h = w * k / aspect
	}
	// Never beyond the poles: a tall, narrow area shows more ocean, not 120°N.
	h = math.Min(h, 150)
	cy = math.Max(-75+h/2, math.Min(80-h/2, cy))
	return projection{lon0: cx - w/2, lon1: cx + w/2, lat0: cy - h/2 - h*.04, lat1: cy + h/2 - h*.04, aspect: aspect}
}

// land is landGrid decoded: whether the cell at row (from 90°N) and col
// (from 180°W) is land.
var land = func() func(row, col int) bool {
	b, err := base64.StdEncoding.DecodeString(landGrid)
	if err != nil {
		panic(err)
	}
	cols, rows := 360/landStep, 180/landStep
	return func(row, col int) bool {
		if row < 0 || row >= rows {
			return false
		}
		i := row*cols + ((col%cols)+cols)%cols
		return b[i/8]>>(i%8)&1 != 0
	}
}()

// mapFlow is the comets on a route's arc, which come from its exit to you:
// more of them the faster it downloads, each quicker the shorter its
// node's delay, and none while nothing comes. They are moved a frame at a
// time, so that a new rate or delay never makes one jump.
type mapFlow struct {
	at    time.Time // the frame they were last moved in
	due   float32   // the next comet, which sets out at 1
	along []float32 // how far each has come, 0–1, the first out first
}

// flowLeast is the least download rate, in bytes a second, that shows:
// below it are keep-alives.
const flowLeast = 1 << 10

// flowDensity is how many comets are on an arc at once, on average, at a
// download rate: one at about 25 KB/s, and .8 more each time it is ten
// times as fast, up to most.
func flowDensity(rate int64, most float32) float32 {
	if rate < flowLeast {
		return 0
	}
	n := 1 + .8*float32(math.Log10(float64(rate)/25e3))
	return min(max(n, .6), most)
}

// flowPeriod is how long a comet takes along an arc whose node answers in
// delay ms, 0 where that is not known.
func flowPeriod(delay int) time.Duration {
	if delay <= 0 {
		return 3400 * time.Millisecond
	}
	return time.Duration(max(1700, min(1400+9*delay, 5200))) * time.Millisecond
}

// newMapFlow is a flow as if it had been going at density for a while, the
// first comet off by a part of the way between two.
func newMapFlow(density, off float32) *mapFlow {
	f := &mapFlow{due: 1}
	if density > 0 {
		f.due = frac(off)
		for t := f.due / density; t < 1; t += 1 / density {
			f.along = append(f.along, t)
		}
		slices.Reverse(f.along)
	}
	return f
}

// step moves the comets to now.
func (f *mapFlow) step(now time.Time, density float32, period time.Duration) {
	dt := now.Sub(f.at)
	first := f.at.IsZero()
	f.at = now
	if first || dt <= 0 || dt > 250*time.Millisecond { // a map not shown for a while goes on from there
		return
	}
	d := float32(dt) / float32(period)
	for i := range f.along {
		f.along[i] += d
	}
	f.along = slices.DeleteFunc(f.along, func(t float32) bool { return t >= 1 })
	if density <= 0 {
		f.due = 1 // the next sets out as soon as something comes
		return
	}
	if f.due += d * density; f.due >= 1 {
		f.due = frac(f.due)
		f.along = append(f.along, 0)
	}
}

// landDots calls dot at every pitch DIPs of area, a part of the map shown
// in r or beyond it, where there is land: the
// same density however far the map is zoomed, a sketch of where the
// places are, not a chart of the coasts. One dot is at (ax, ay), where a
// place on the map is drawn, so that they move with it as the map pans;
// as it zooms, the dots stay put around that place rather than slide past
// it, as a lattice anchored far away (at 0°, 0°) would.
func landDots(pr projection, r, area ui.Rect, pitch, ax0, ay0 float32, dot func(x, y float32)) {
	pxLon := float64(r.W*pr.spanOr1()) / (pr.lon1 - pr.lon0)
	pxLat := float64(r.H) / (pr.lat1 - pr.lat0)
	p := float64(pitch)
	ax, ay := float64(ax0), float64(ay0)
	x0 := ax + math.Ceil((float64(area.X)-ax)/p)*p
	y0 := ay + math.Ceil((float64(area.Y)-ay)/p)*p
	for y := y0; y < float64(area.Y+area.H); y += p {
		lat := pr.lat1 - (y-float64(r.Y))/pxLat
		if lat <= -90 || lat >= 90 {
			continue
		}
		row := int((90 - lat) / landStep)
		for x := x0; x < float64(area.X+area.W); x += p {
			lon := pr.lon0 + (x-float64(r.X))/pxLon
			if land(row, int(math.Floor((lon+180)/landStep))) {
				dot(float32(x), float32(y))
			}
		}
	}
}

// mapView is how the expanded map is panned and zoomed from where it fits
// the places: zoom times as large (0 for 1), its center moved by dlon and
// dlat degrees.
type mapView struct {
	zoom       float64
	dlon, dlat float64
}

// mapPress is a press on the expanded map, which a drag pans.
type mapPress struct {
	x, y    float32 // where it went down
	dragged bool
}

// view is pr panned and zoomed by v.
func (pr projection) view(v mapView) projection {
	z := v.zoom
	if z == 0 {
		z = 1
	}
	cx, cy := (pr.lon0+pr.lon1)/2+v.dlon, (pr.lat0+pr.lat1)/2+v.dlat
	w, h := (pr.lon1-pr.lon0)/z, (pr.lat1-pr.lat0)/z
	pr.lon0, pr.lon1, pr.lat0, pr.lat1 = cx-w/2, cx+w/2, cy-h/2, cy+h/2
	return pr
}

// pan moves the view of fit, shown in a box w×h DIPs, by dx, dy DIPs.
func (v *mapView) pan(fit projection, w, h, dx, dy float32) {
	pr := fit.view(*v)
	v.dlon -= float64(dx/(w*fit.spanOr1())) * (pr.lon1 - pr.lon0)
	v.dlat += float64(dy/h) * (pr.lat1 - pr.lat0)
	v.clamp(fit)
}

// zoomAt zooms the view by s, keeping the place at (x, y) where it is.
func (v *mapView) zoomAt(fit projection, w, h, x, y float32, s float64) {
	pr := fit.view(*v)
	fx, fy := float64(x/(w*fit.spanOr1())), float64(y/h)
	lon, lat := pr.lon0+fx*(pr.lon1-pr.lon0), pr.lat1-fy*(pr.lat1-pr.lat0)
	z := v.zoom
	if z == 0 {
		z = 1
	}
	fw, fh := fit.lon1-fit.lon0, fit.lat1-fit.lat0
	// From the whole world (in height or width) to a city or so.
	z = max(fh/170, fw/360, min(z*s, fw/8))
	v.zoom = z
	w2, h2 := fw/z, fh/z
	v.dlon = lon - fx*w2 + w2/2 - (fit.lon0+fit.lon1)/2
	v.dlat = lat + fy*h2 - h2/2 - (fit.lat0+fit.lat1)/2
	v.clamp(fit)
}

// clamp keeps the view off the poles, and its center within half a turn
// of where it fits the places.
func (v *mapView) clamp(fit projection) {
	pr := fit.view(*v)
	h, cy := pr.lat1-pr.lat0, (pr.lat0+pr.lat1)/2
	lo, hi := -90+h/2, 90-h/2
	if lo > hi {
		lo, hi = 0, 0
	}
	v.dlat += max(lo, min(hi, cy)) - cy
	// The world goes round: a view panned a turn or more is the same
	// view, and its center stays within half a turn of the places.
	v.dlon = math.Remainder(v.dlon, 360)
}

// mapInput pans the expanded map as the pointer drags it or two fingers
// scroll it, and zooms it as they pinch or a mouse wheel turns; a click
// that doesn't drag folds it up. fitted is where the map fits the places
// now.
func (u *UI) mapInput(e ui.Element, fitted func() projection, box ui.Rect) {
	h := &u.hero
	dragging := ui.NewSignal(false)
	e.Style(style.Cursor(func() style.CursorShape {
		if dragging.Get() {
			return style.CursorGrabbing
		}
		return style.CursorGrab
	}))
	// change moves the view, which the map then follows at once.
	change := func(fn func(v *mapView)) {
		v := h.mapView.Peek()
		fn(&v)
		h.mapMoved = true
		h.mapView.Set(v)
	}
	e.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				h.mapPress = &mapPress{x: ev.X, y: ev.Y}
			}
		case ui.PointerMove:
			pr := h.mapPress
			if pr == nil || ev.Button != 0 {
				return
			}
			dx, dy := ev.X-pr.x, ev.Y-pr.y
			if !pr.dragged && dx*dx+dy*dy < 16 {
				return
			}
			pr.dragged = true
			dragging.Set(true)
			change(func(v *mapView) { v.pan(fitted(), box.W, box.H, dx, dy) })
			pr.x, pr.y = ev.X, ev.Y
		case ui.PointerRelease, ui.PointerCancel:
			pr := h.mapPress
			h.mapPress = nil
			dragging.Set(false)
			if pr != nil && !pr.dragged && ev.Kind == ui.PointerRelease {
				u.home.fold()
			}
		}
	})
	e.OnScroll(func(ev ui.ScrollEvent) bool {
		change(func(v *mapView) {
			if ev.Precise && ev.Mods&ui.Ctrl == 0 {
				v.pan(fitted(), box.W, box.H, -ev.DX, -ev.DY)
			} else {
				v.zoomAt(fitted(), box.W, box.H, ev.X, ev.Y, math.Exp(float64(-ev.DY)*.004))
			}
		})
		return true
	})
	e.OnPinch(func(ev ui.Pinch) {
		change(func(v *mapView) { v.zoomAt(fitted(), box.W, box.H, ev.X, ev.Y, float64(ev.Scale)) })
	})
}

// mapPitch is how far apart the land dots are, in DIPs.
const mapPitch = 7

// mapArc is a route's arc on the map, as the snapshot has it.
type mapArc struct {
	route string
	delay int // ms, 0 where it is not known
	node  NodeView
	place *Place
	share float64
	live  bool
	// dim: another group is shown alone (homeUI.focus).
	dim bool
	// Groups that leave at one place share a line to it: end is the place's
	// key, sum all their shares, and rank the group's among them, the
	// busiest first (0), which the line is in the color of. The others show
	// as the dots that go along it.
	end  string
	sum  float64
	rank int
}

// mapFlows is how many groups' dots go along one line, the busiest.
const mapFlows = 3

// mapEnd is the key of the place node n's line ends at: nodes not located
// end together.
func mapEnd(n NodeView) string {
	if n.Where.Place == nil {
		return ""
	}
	return n.Where.Place.Country + "/" + n.Where.Place.City
}

// shareEnds works out what the arcs to each place share.
func shareEnds(arcs []mapArc) {
	ends := map[string][]int{}
	for i := range arcs {
		a := &arcs[i]
		a.end = mapEnd(a.node)
		ends[a.end] = append(ends[a.end], i)
	}
	for _, at := range ends {
		slices.SortStableFunc(at, func(i, j int) int {
			if arcs[i].dim != arcs[j].dim { // the one shown alone
				if arcs[j].dim {
					return -1
				}
				return 1
			}
			if arcs[i].live != arcs[j].live {
				if arcs[i].live {
					return -1
				}
				return 1
			}
			return cmp.Compare(arcs[j].share, arcs[i].share)
		})
		sum := 0.0
		for _, i := range at {
			if arcs[i].live {
				sum += arcs[i].share
			}
		}
		for rank, i := range at {
			arcs[i].sum, arcs[i].rank = min(sum, 1), rank
		}
	}
}

// mapLineW is how thick the line of a share of the traffic is: a hairline
// still, 1.2 to 4 DIPs.
func mapLineW(share float64) float32 { return 1.2 + float32(share)*2.8 }

// mapExit is a node on the expanded map's list, with the groups that
// leave through it.
type mapExit struct {
	node   string
	end    string
	routes []string
}

// mapExits are the nodes of arcs, each once.
func mapExits(arcs []mapArc) []mapExit {
	var out []mapExit
	for _, a := range arcs {
		i := slices.IndexFunc(out, func(e mapExit) bool { return e.node == a.node.Name })
		if i < 0 {
			i = len(out)
			out = append(out, mapExit{node: a.node.Name, end: a.end})
		}
		out[i].routes = append(out[i].routes, a.route)
	}
	return out
}

// mapArcs are the arcs of the routes that leave through a node.
func (u *UI) mapArcs(phone bool) []mapArc {
	var arcs []mapArc
	one := u.focused()
	for _, r := range u.snap.Get().Routes {
		if r.Direct {
			continue
		}
		n, ok := u.node(r.Node)
		if !ok {
			continue
		}
		if sn := u.snap.Get(); u.hasRoutesTab() && sn.Mode != "rule" && !u.active(r.ID) {
			continue // 总控 marks only where traffic goes
		}
		n = n.On(r.ID)
		delay := 0
		if n.Tested && n.Delay > 0 {
			delay = n.Delay
		}
		arcs = append(arcs, mapArc{route: r.ID, delay: delay, node: n, place: n.Where.Place, share: r.Share, live: u.active(r.ID) || phone && u.inMode(r.ID), dim: one != "" && one != r.ID})
	}
	shareEnds(arcs)
	return arcs
}

// mapModel is what the map draws, worked out from the snapshot: the
// places, the arcs to them, and the view that fits them. Where they are
// drawn eases to it as the map paints (paintEase).
type mapModel struct {
	you         *Place
	arcs        []mapArc
	around      float64
	span        float32
	fitted      projection // where the places fit
	target      projection // fitted, panned and zoomed
	on, flowing bool
	exit        NodeView
	exitOK      bool
}

// fitMap works out where the map shows the places for a view v in box.
func fitMap(places []*Place, around float64, v string, box ui.Rect, legendW float32) (projection, float32) {
	// Expanded, the route cards take the right 300 DIPs: fit the places left of them.
	span := float32(1)
	if v == "expanded" && box.W > 600 {
		span = (box.W - 300) / box.W
	} else if lw := legendW; v != "expanded" && lw > 0 && box.W > 3*lw {
		// The legend takes the right of the map: fit the places left of it.
		span = (box.W - lw - 28) / box.W
	}
	aspect := float64(box.W * span / max(box.H, 1))
	fitted := fit(places, around, aspect)
	fitted.span = span
	// The stats take the top 44 DIPs of a cell's map, and the legend's
	// last line the bottom 24: a short one zooms out until the places, and
	// their labels, sit between them.
	if v != "expanded" && box.W >= 300 && box.H >= 170 {
		fitted = fitBetween(fitted, places, box, 44, 24)
	}
	return fitted, span
}

// fitBetween zooms fitted, the view of places in box, out until they sit
// below its top DIPs and above its bottom ones.
func fitBetween(fitted projection, places []*Place, box ui.Rect, top, bottom float32) projection {
	if len(places) > 0 {
		north, south := places[0].Lat, places[0].Lat
		for _, pl := range places {
			north, south = math.Max(north, pl.Lat), math.Min(south, pl.Lat)
		}
		g := float64(top / box.H)
		if lat1 := (north - g*fitted.lat0) / (1 - g); lat1 > fitted.lat1 {
			grow := (fitted.lon1 - fitted.lon0) * ((lat1-fitted.lat0)/(fitted.lat1-fitted.lat0) - 1) / 2
			fitted.lat1 = lat1
			fitted.lon0, fitted.lon1 = fitted.lon0-grow, fitted.lon1+grow
		}
		g = float64(bottom / box.H)
		if lat0 := (south - g*fitted.lat1) / (1 - g); lat0 < fitted.lat0 {
			grow := (fitted.lon1 - fitted.lon0) * ((fitted.lat1-lat0)/(fitted.lat1-fitted.lat0) - 1) / 2
			fitted.lat0 = lat0
			fitted.lon0, fitted.lon1 = fitted.lon0-grow, fitted.lon1+grow
		}
	}
	return fitted
}

// mapCell is the map in a cell of view v, box as the board built it; the
// board builds it again when they change. What it shows follows the
// snapshot: the arcs and places as the map paints, the cards and the
// legend as lists.
func (u *UI) mapCell(p *pal, v string, box ui.Rect) {
	c := ui.Current()
	h := &u.hero
	phone := ui.Untrack(onPhone)
	expanded := v == "expanded"
	if !expanded {
		// Only the open map moves: one that isn't is where it fits, and
		// opens again there.
		ui.Watch(func() bool { return h.mapView.Get() != (mapView{}) }, func(moved, _ bool) {
			if moved {
				h.mapView.Set(mapView{})
			}
		})
	}
	small := box.W < 300 || box.H < 170
	// On a phone's board the map is a strip at the top, with the speed in
	// a corner (phoneMapSpeed). Short as it is, it names every place, not
	// only the exit in use: each name, and 你's, goes where it is clear of
	// the others, the speed and the strip's edge, and one with no clear
	// side is left out, the exit's first, then 你's, then the others'.
	strip := phone && v == "normal"
	bare := small && !strip // marks with no names, but the exit's
	// What the map is drawn on, open or not, and the night over it.
	ground := p.paper
	control := u.home.layout().control
	shade := &mapShade{}
	// plate lays a name on a patch of that ground as it is at (x, y), so
	// the land's dots and the lines do not run through its letters.
	plate := func(s ui.Span, x, y float32) ui.Span {
		s.Style = style.Of(s.Style, style.Background(shade.over(ground, x, y).Alpha(.86)), style.Radius(p.r(radiusTag)), style.Padding(1, 3))
		return s
	}
	// Under the title bar, the map goes on behind it (mapHeadView).
	bar := c.TitleBar()
	frame := func(r ui.Rect) mapFrame {
		f := mapFrame{Rect: r, left: box.X < .5}
		if h := u.home.board; !phone && h != nil && u.mapUnderBar(h.Peek()) {
			f.above = max(bar.Peek().Height, 50)
		}
		return f
	}

	arcs := ui.NewMemoFunc(func() []mapArc { return u.mapArcs(phone) }, func(a, b []mapArc) bool { return reflect.DeepEqual(a, b) })
	e := ui.Box().Key("map").Style(style.Width(style.Fill), style.Height(style.Fill))
	var landEl, staticEl, motionEl ui.Element
	e.Children(func() {
		fill := style.Of(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(style.Fill), style.Height(style.Fill))
		landEl = ui.Box().Key("map-land").Style(fill).IgnoreInput(true).AccessHidden(true)
		staticEl = ui.Box().Key("map-arcs").Style(fill).IgnoreInput(true).AccessHidden(true)
		motionEl = ui.Box().Key("map-motion").Style(fill).IgnoreInput(true).AccessHidden(true)
	})
	repaintAll := func() {
		landEl.Repaint()
		staticEl.Repaint()
		motionEl.Repaint()
		h.head.repaint()
	}

	// The model, worked out again as the snapshot, the view or the legend
	// changes; the eased values head for it, and the map paints again.
	var m mapModel
	ui.Effect(func() {
		s := u.snap.Get()
		// On a phone, not taken over, the routes and their exits show as
		// they are, not grayed (only the state line says it is off);
		// nothing moves along them, as nothing goes.
		m = mapModel{arcs: arcs.Get(), flowing: s.Takeover.On, around: 120}
		m.on = m.flowing || phone
		var places []*Place
		if s.You != nil && s.You.Place != nil {
			m.you = s.You.Place
			places = append(places, m.you)
			m.around = m.you.Lon
		}
		for _, a := range m.arcs {
			u.see(a.node.Name, s.route(a.route).Main.URL)
			if a.place != nil {
				places = append(places, a.place)
			}
		}
		var legendW float32
		if !expanded && !control { // 总控's legend is along the bottom
			legendW = h.legendW.Get()
		}
		if control && !expanded {
			// Between the caption and the legend.
			m.fitted, m.span = fitBetween(fit(places, m.around, float64(box.W/max(box.H, 1))), places, box, 46, 34), 1
			m.fitted.span = 1
		} else {
			m.fitted, m.span = fitMap(places, m.around, v, box, legendW)
		}
		m.target = m.fitted
		if expanded {
			m.target = m.fitted.view(h.mapView.Get())
		}
		m.exit, m.exitOK = u.exitNode()
		if control {
			if n, ok := u.node(u.route(u.heroRoute()).Node); ok && !u.route(u.heroRoute()).Direct {
				m.exit, m.exitOK = n, true
			}
		}
		h.mapFocus.Get()
		ui.Untrack(func() bool { u.easeMap(v, m); return true })
		repaintAll()
	})
	if expanded {
		u.mapInput(e, func() projection { return m.fitted }, box)
	}
	// The skin's map surface and comets hold still where the window is not in
	// use, the home tab is hidden behind another tab, or a phone subpage
	// covers the tabs.
	active := c.WindowActive()
	shown := func() bool {
		if !active.Get() || !u.onPage("home") {
			return false
		}
		if phone && u.phone.router != nil && u.phone.router.Path() != "/" {
			return false
		}
		return true
	}
	ui.Watch(shown, func(bool, bool) { repaintAll() })
	// The night moves on.
	nightAt := func() time.Time { return uiNow().Truncate(mapNightStep) }
	ui.Watch(func() int64 { agoTick.Get(); return nightAt().Unix() }, func(_, _ int64) {
		if shown() {
			repaintAll()
		}
	})
	// With nothing coming in, the comets' frames stop; they start again as
	// something does.
	ui.Watch(func() bool {
		by := u.tick.Get().ByRoute
		return slices.ContainsFunc(arcs.Get(), func(a mapArc) bool { return by[a.route] >= flowLeast })
	}, func(bool, bool) {
		motionEl.Repaint()
		h.head.repaint()
	})

	// What is laid out over the map, which the names on it keep off: the
	// stats, the speed on a phone's strip, the cards and the legend.
	var stats, note ui.Element
	var speed ui.Rect
	cards := map[string]*mapCardEls{} // by node
	legend := map[string]ui.Element{}
	var legendList ui.Element

	type drawn struct {
		x, y   float32
		col    style.Color
		label  string
		ms     string // the delay beside the name, on 总控
		known  bool
		head   bool
		dim    float32 // how faint its place is, 0–1
		route  string
		wv, av float32 // the width and alpha as painted now
		draw   float32 // how much of the arc is drawn, 0–1
		off    float32 // where its first comet is
		delay  int
		rank   int // among those to the same place (mapArc)
	}
	type mapGeom struct {
		at      time.Time
		r       ui.Rect
		pr      projection
		yx, yy  float32
		ds      []drawn
		anchorX float32
		anchorY float32
		grid    float32
		home    float32
		copies  []float32
		pitch   float32
		easing  bool
		valid   bool
	}
	type cometTrack struct {
		route  string
		x1, y1 float32
		along  func(f float32) (float32, float32)
		length float32
		cw     float32
		col    style.Color
		off    float32
		delay  int
	}
	type highLine struct {
		a, b [2]float32
		w    float32
		col  style.Color
		part float32 // how much of col over the ground
	}
	type motionCache struct {
		tracks []cometTrack
		yous   [][2]float32
		col    style.Color
		// What the arcs have above the map, behind the title bar: their
		// lines there, and whether a comet's arc goes there.
		high  []highLine
		rises bool
	}
	var geom mapGeom
	var mc motionCache

	// evalGeom computes the eased map projection, arcs, and world turns once
	// per frame so landEl and staticEl share the same frame snapshot.
	evalGeom := func(pt *ui.Painter, r ui.Rect) *mapGeom {
		now := pt.Now()
		if geom.valid && geom.at.Equal(now) && geom.r == r {
			return &geom
		}
		ease := func(key string) float32 { return h.eases[key].at(pt) }
		easing := false
		for _, pe := range h.eases {
			easing = easing || pe.moving(pt)
		}
		pr := m.target
		pr.lon0, pr.lon1 = float64(ease("lon0")), float64(ease("lon1"))
		pr.lat0, pr.lat1 = float64(ease("lat0")), float64(ease("lat1"))
		place := func(key string) (float32, float32) {
			return pr.at(float64(ease("lat"+key)), float64(ease("lon"+key)))
		}
		yx, yy := place("you")
		ds := geom.ds[:0]
		for i, a := range m.arcs {
			label, known := i18n.T("定位中…", "Locating…"), false
			if a.node.Where.Source != "locating" {
				label = i18n.T("位置未知", "Unknown location")
			}
			if a.place != nil {
				label, known = geo.Display(a.place.City), true
			}
			tx, ty := place(a.route)
			ms := ""
			if control && known && a.node.Tested && a.node.Delay > 0 {
				ms = fmt.Sprintf("%d ms", a.node.Delay)
			}
			ds = append(ds, drawn{
				ms: ms, dim: ease(v + "/f" + a.route),
				draw: ease("d" + a.route), off: float32(i) * .37, delay: a.delay, rank: a.rank,
				x: tx, y: ty,
				wv: ease(v + "/w" + a.route), av: ease(v + "/a" + a.route),
				col: p.routeColor(a.route), label: label, known: known, route: a.route,
				head: m.exitOK && a.place != nil && m.exit.Where.Place != nil && m.exit.Where.Place.City == a.place.City,
			})
		}
		anchorX, anchorY := pr.at(0, 0)
		if m.you != nil {
			anchorX, anchorY = yx, yy
		}
		home, copies, pitch := float32(0), append(geom.copies[:0], 0), float32(mapPitch)
		if world := r.W * pr.spanOr1() * float32(360/(pr.lon1-pr.lon0)); world > 0 && !math.IsInf(float64(world), 0) {
			pitch = world / max(1, round(world/mapPitch))
			lo, hi := yx, yx
			for _, d := range ds {
				lo, hi = min(lo, d.x), max(hi, d.x)
			}
			const room = 180
			lo, hi = r.X+lo*r.W-room, r.X+hi*r.W+room
			copies = copies[:0]
			for k := math.Floor(float64((r.X - hi) / world)); len(copies) < 4; k++ {
				s := float32(k) * world
				if lo+s > r.X+r.W {
					break
				}
				if hi+s >= r.X {
					copies = append(copies, s)
				}
			}
			if len(copies) == 0 {
				copies = append(copies, 0)
			}
			home = copies[0]
			for _, s := range copies {
				if abs32(s) < abs32(home) {
					home = s
				}
			}
			if control && !expanded {
				// 总控's strip is wide enough for the world twice over, but
				// you and the exits are named once.
				copies = append(copies[:0], home)
			}
		}
		geom = mapGeom{
			at: now, r: r, pr: pr, yx: yx, yy: yy, ds: ds,
			anchorX: anchorX, anchorY: anchorY, grid: ease("grid"),
			home: home, copies: copies, pitch: pitch, easing: easing, valid: true,
		}
		return &geom
	}

	// Land dots and the skin's map surface live on their own child element so
	// comet frames never repaint thousands of dots.
	paintLand := func(pt *ui.Painter, f mapFrame, area ui.Rect) {
		r := f.Rect
		g := evalGeom(pt, r)
		if g.easing {
			pt.AnimationFrame()
		}
		shade.update(f, g.pr, nightAt(), ground, p.ink, min(1, .25+g.grid*1.25))
		shade.paint(pt)
		const d = 2
		q := pt.Scale()
		lx, ly := r.X+g.anchorX*r.W+g.home, r.Y+g.anchorY*r.H
		look := landLook{frame: f, pr: g.pr, shade: shade, dark: darkGround(ground), dot: toContrast(p.ink, ground, 1+float64(g.grid))}
		// They fade out around the stats and the legend, which they would
		// otherwise run through, and what is on the title bar.
		for _, e := range []ui.Element{stats, legendList} {
			if e.Valid() {
				look.quiet = append(look.quiet, e.LayoutBounds())
			}
		}
		if f.above > 0 {
			look.quiet = append(look.quiet, h.head.barRects()...)
		}
		for _, s := range g.copies {
			look.glows = append(look.glows, mapGlow{r.X + g.yx*r.W + s, r.Y + g.yy*r.H, 75, p.ink})
			for _, e := range g.ds {
				if e.known && e.av > .1 {
					look.glows = append(look.glows, mapGlow{r.X + e.x*r.W + s, r.Y + e.y*r.H, 52, e.col})
				}
			}
		}
		// A dot across the edge of the area shows in both parts.
		area.Y, area.H = area.Y-d, area.H+2*d
		landDots(g.pr, r, area, g.pitch, lx, ly, func(x, y float32) {
			dot := look.at(x, y)
			if dot.A == 0 {
				return
			}
			x, y = round((x-d/2)*q)/q, round((y-d/2)*q)/q
			pt.Fill(ui.Rect{X: x, Y: y, W: d, H: d}, dot, d/2)
		})
	}
	landEl.Draw(func(pt *ui.Painter, r ui.Rect) {
		if tvNoMap() {
			return // a TV shows the numbers, not the map (ui_tv_plain.go)
		}
		paintLand(pt, frame(r), r)
		if !small {
			mapSurface(pt, r, p, !ui.Untrack(shown))
		}
	})
	// Behind the title bar. all is that part and the cell.
	under := func(all ui.Rect) (mapFrame, bool) {
		k := max(bar.Peek().Height, 50)
		f := frame(ui.Rect{X: all.X, Y: all.Y + k, W: all.W, H: all.H - k})
		return f, f.above > 0 && !tvNoMap()
	}
	// seen is how much of an arc shows there at (x, y).
	seen := func(f mapFrame, quiet []ui.Rect, x, y float32) float32 { return f.rise(y) * clearOf(quiet, x, y) }
	h.head.land = func(pt *ui.Painter, all ui.Rect) {
		f, ok := under(all)
		if !ok {
			return
		}
		if k := h.head.hot; k > 0 { // the cell's light, running out upwards
			tint := p.ink.Alpha(.035 * k)
			pt.FillGradient(f.head(), ui.LinearGradient{From: tint.Alpha(0), To: tint, Angle: 180}, 0)
		}
		paintLand(pt, f, f.head())
		quiet := h.head.barRects()
		for _, l := range mc.high {
			if k := seen(f, quiet, l.b[0], l.b[1]); k > .01 {
				pt.StrokePolyline([][2]float32{l.a, l.b}, l.w, shade.over(ground, l.b[0], l.b[1]).Mix(l.col, l.part*k))
			}
		}
	}

	// Static arcs, marks, and city labels paint only when the model, view,
	// eases, or overlays change — never on comet frames.
	staticEl.Draw(func(pt *ui.Painter, r ui.Rect) {
		if tvNoMap() {
			return
		}
		g := evalGeom(pt, r)
		if g.easing {
			pt.AnimationFrame()
		}
		flowing, on := m.flowing, m.on
		lx, ly := r.X+g.anchorX*r.W+g.home, r.Y+g.anchorY*r.H

		// The stats and the legend, or the cards, as last laid out.
		var keepOff []ui.Rect
		if stats.Valid() {
			st := stats.LayoutBounds()
			if statsTrace != nil {
				statsTrace(st)
			}
			keepOff = append(keepOff, st)
		}
		if strip {
			// The speed's place is the strip's; the rest is the window's.
			sp := ui.Rect{X: r.X + speed.X, Y: r.Y + speed.Y, W: speed.W, H: speed.H}
			if phoneSpeedTrace != nil {
				phoneSpeedTrace(sp)
			}
			keepOff = append(keepOff, sp)
		}
		for node, c := range cards {
			keepOff = append(keepOff, c.card.LayoutBounds())
			if cardTrace != nil && c.name.Valid() && c.delay.Valid() {
				for _, a := range m.arcs {
					if a.node.Name == node {
						cardTrace(a.route, c.name.LayoutBounds(), c.delay.LayoutBounds())
					}
				}
			}
		}
		var rows []ui.Rect
		for _, a := range m.arcs { // in the legend's order
			if row, ok := legend[a.route]; ok {
				rows = append(rows, row.LayoutBounds())
			}
		}
		keepOff = append(keepOff, rows...)
		if legendTrace != nil && len(legend) > 0 {
			legendTrace(rows)
		}
		if note.Valid() {
			keepOff = append(keepOff, note.LayoutBounds())
		}
		if turnsTrace != nil {
			turnsTrace(g.copies)
		}

		col := p.ink
		if !on {
			col = p.faint
		}
		hadTracks := len(mc.tracks) > 0
		mc.tracks = mc.tracks[:0]
		mc.yous = mc.yous[:0]
		mc.high = mc.high[:0]
		rose := mc.rises
		mc.rises = false
		mc.col = col

		for _, turn := range g.copies {
			shift := turn
			at := func(x, y float32) (float32, float32) { return r.X + x*r.W + shift, r.Y + y*r.H }
			ox, oy := at(g.yx, g.yy)
			mc.yous = append(mc.yous, [2]float32{ox, oy})
			curve := func(d drawn) (float32, float32, float32, float32, float32, float32) {
				tx, ty := at(d.x, d.y)
				mx, my := (ox+tx)/2, (oy+ty)/2
				dx, dy := tx-ox, ty-oy
				l := float32(math.Hypot(float64(dx), float64(dy)))
				cy := my - l*.28
				if control {
					// A long way's arc stays on the map: its highest point
					// is halfway between its ends' middle and cy.
					cy = max(cy, min(my, 2*(r.Y+12)-my))
				}
				return ox, oy, mx - dy*.22, cy, tx, ty
			}
			var lines [][2]float32 // points along the arcs, 5 DIPs or so apart
			for _, d := range g.ds {
				if d.av < .01 || d.draw < .01 {
					continue
				}
				x0, y0, cx, cy, x1, y1 := curve(d)
				w := max(d.wv, .5)
				if !d.known {
					if d.rank > 0 {
						continue
					}
					var path ui.Path
					path.MoveTo(x0, y0).QuadTo(cx, cy, x1, y1).Cap(ui.RoundCap)
					if d.draw < 1 {
						path.Trim(0, d.draw)
					}
					path.Dash(0, 3, 5)
					pt.StrokePath(&path, w, d.col.Alpha(d.av))
					continue
				}
				// Fainter where it leaves you, full at the exit: short
				// opaque lines, each a shade on from the last (blended
				// with the ground), which GPU renderers (Windows D3D11,
				// macOS Metal, Android GL) draw with no masks, and are
				// short enough to show no corners.
				along, length := alongQuad(x0, y0, cx, cy, x1, y1)
				steps := max(8, min(160, int(math.Ceil(float64(length*d.draw/5)))))
				if d.rank > 0 {
					steps = 0 // one line for all that end there, the busiest one's
				}
				for i := 0; i < steps; i++ {
					t0, t1 := d.draw*float32(i)/float32(steps), d.draw*float32(i+1)/float32(steps)
					ax, ay := along(t0)
					bx, by := along(t1)
					part := d.av * (.3 + .5*(t0+t1)/2)
					pt.StrokePolyline([][2]float32{{ax, ay}, {bx, by}}, w, shade.over(ground, bx, by).Mix(d.col, part))
					if min(ay, by) < r.Y+w {
						mc.high = append(mc.high, highLine{[2]float32{ax, ay}, [2]float32{bx, by}, w, d.col, part})
						mc.rises = true
					}
					lines = append(lines, [2]float32{bx, by})
				}
				if d.rank < mapFlows && d.av >= .5 && flowing && d.draw >= .99 {
					mc.tracks = append(mc.tracks, cometTrack{
						route: d.route, x1: x1, y1: y1, along: along, length: length,
						cw: max(w*.9, 2), col: d.col, off: d.off, delay: d.delay,
					})
				}
			}
			// The places, a mark each. Exits that end on one spot share it and
			// its name: one known only by its country is drawn at its main
			// city (美国 at 洛杉矶), and those not located yet wait together.
			var marks []*mapMark
			seen := map[string]*mapMark{}
			for _, d := range g.ds {
				if d.av < .05 {
					continue
				}
				if m := seen[d.label]; m != nil {
					// Its place is as strong as the strongest group's there.
					m.dim, m.head = min(m.dim, d.dim), m.head || d.head
					m.share(d.col)
					continue
				}
				tx, ty := at(d.x, d.y)
				if i := slices.IndexFunc(marks, func(m *mapMark) bool {
					return m.known == d.known && abs32(m.x-tx) < 4 && abs32(m.y-ty) < 4
				}); i >= 0 {
					marks[i].label += " · " + d.label
					marks[i].head = marks[i].head || d.head
					marks[i].share(d.col)
					marks[i].dim, marks[i].ms = min(marks[i].dim, d.dim), ""
					seen[d.label] = marks[i]
					continue
				}
				marks = append(marks, &mapMark{x: tx, y: ty, label: d.label, ms: d.ms, dim: d.dim, known: d.known, head: d.head, col: d.col})
				seen[d.label] = marks[len(marks)-1]
			}
			// Each name goes beside its mark, on the first side of right, left,
			// below and above where it stays on the map and off the other marks
			// and names, you, the caption and the legend, or else where it
			// covers least, clear of the arcs if it can be; the exit in use
			// first.
			you := p.cap(i18n.T("你", "You"))
			if at := u.youPlace(); control && at != "" && !bare && !slices.ContainsFunc(marks, func(m *mapMark) bool { return m.known }) {
				you += " · " + at // traffic leaves here: the place it is seen from
			}
			youName := plate(ui.Span{Text: you, Style: style.Of(style.Font(p.labelFace()), style.FontSize(textBody), style.FontWeight(600), style.TextColor(col))}, ox, oy)
			yw, yh := cachedSpanSize(pt, p.labelFace(), textBody, 600, true, youName)
			youDot, youBox := ui.Rect{X: ox - 8, Y: oy - 8, W: 16, H: 16}, ui.Rect{} // placed below
			taken := append(slices.Clone(keepOff), youDot, youBox)
			for _, m := range marks {
				taken = append(taken, m.box(p))
			}
			slices.SortStableFunc(marks, func(a, b *mapMark) int {
				switch {
				case a.head == b.head:
					return 0
				case a.head:
					return -1
				}
				return 1
			})
			onMap := ui.Rect{X: r.X + 6, Y: r.Y, W: r.W - 12, H: r.H}
			if strip {
				onMap = ui.Rect{X: r.X + 6, Y: r.Y + 4, W: r.W - 12, H: r.H - 8}
			}
			// pick is the first of sides clear of the map's edge and what is
			// taken, and of the arcs, or else the one that covers least, and
			// what it covers but for the arcs, whose lines its patch breaks.
			pick := func(sides []ui.Rect) (ui.Rect, float32) {
				best, least, covers := sides[0], float32(-1), float32(0)
				for _, s := range sides {
					cost := float32(0)
					if s.X < onMap.X || s.Y < onMap.Y || s.X+s.W > onMap.X+onMap.W || s.Y+s.H > onMap.Y+onMap.H {
						cost = 4 * (s.W*s.H - overlap(s, onMap)) // off the map is worse than over something
					}
					for _, o := range taken {
						cost += overlap(s, o)
					}
					all := cost
					for _, l := range lines {
						if outside(s, l[0], l[1]) < 1 {
							all += 16
						}
					}
					if least < 0 || all < least {
						best, least, covers = s, all, cost
					}
					if all < 1 { // clear, but for a hair
						break
					}
				}
				return best, covers
			}
			// 你's name goes above right of you, or on the first other side
			// that is clear: first of all, but on the strip after the
			// exit's, before the others'.
			youPlaced := false
			placeYou := func() {
				youPlaced = true
				b, cost := pick([]ui.Rect{
					{X: ox + 9, Y: oy - 22, W: yw, H: yh}, {X: ox + 9, Y: oy - yh/2, W: yw, H: yh},
					{X: ox - 9 - yw, Y: oy - yh/2, W: yw, H: yh}, {X: ox - 9 - yw, Y: oy - 22, W: yw, H: yh},
					{X: ox - yw/2, Y: oy + 9, W: yw, H: yh}, {X: ox - yw/2, Y: oy - 9 - yh, W: yw, H: yh},
				})
				if cost < 1 || !strip && shift == g.home {
					youBox = b
					taken[len(keepOff)+1] = b
				}
			}
			if !strip {
				placeYou()
			}
			var traced []mapName
			for _, m := range marks {
				if !youPlaced && !m.head {
					placeYou()
				}
				tx, ty := m.x, m.y
				// place puts a name w×h DIPs gap DIPs beside the mark, or below
				// or above it, and says where; on the strip, nowhere (an
				// empty rect) where no side is clear.
				place := func(gap, w, h float32) ui.Rect {
					half := m.box(p).W / 2
					best, cost := pick([]ui.Rect{
						{X: tx + gap, Y: ty - h/2, W: w, H: h}, {X: tx - gap - w, Y: ty - h/2, W: w, H: h},
						{X: tx - w/2, Y: ty + half + 3, W: w, H: h}, {X: tx - w/2, Y: ty - half - 3 - h, W: w, H: h},
					})
					// The world over again names only what has room: at the map's
					// edge or under the cards, a piece of a name says nothing.
					if (strip || shift != g.home) && cost >= 1 {
						return ui.Rect{}
					}
					taken = append(taken, best)
					traced = append(traced, mapName{m.label, m.box(p), best})
					return best
				}
				if !m.known {
					var ring ui.Path
					ring.Circle(tx, ty, 9).Dash(0, 2, 3)
					pt.StrokePath(&ring, 1.5, p.warn)
					if !bare {
						span := plate(ui.Span{Text: m.label, Style: style.Of(style.Font(p.font), style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.warn))}, tx, ty)
						lw, lh := cachedSpanSize(pt, p.font, 12, 700, true, span)
						if b := place(14, lw, lh); b.W > 0 {
							pt.RichText(b.X, b.Y, 0, span)
						}
					}
					continue
				}
				if p.marker != "" {
					label := m.label
					if m.ms != "" {
						label += " " + m.ms
					}
					skinMarker(pt, p, shade.over(ground, tx, ty), tx, ty, label, m.head, bare, m.dim, place)
					continue
				}
				ink := p.ink.Mix(ground, m.dim*.75)
				rad := float32(4)
				if m.head {
					rad = 6
				}
				fillCircle(pt, tx, ty, rad, p.paper)
				w := float32(1.5)
				if m.head {
					w = 2.5
				}
				ring := p.ink // of several routes
				if !m.shared {
					ring = m.col
				}
				ring = ring.Mix(ground, m.dim*.75)
				strokeCircle(pt, tx, ty, rad, w, ring)
				if !bare || m.head {
					size, weight := float32(textMeta), 600
					if m.head {
						size, weight = textBody, 700
					}
					span := plate(ui.Span{Text: m.label, Style: style.Of(style.Font(p.font), style.FontSize(size), style.FontWeight(style.Weight(weight)), style.TextColor(ink))}, tx, ty)
					lw, lh := cachedSpanSize(pt, p.font, size, weight, true, span)
					var ms ui.Span
					var msW, msH float32
					if m.ms != "" {
						ms = plate(ui.Span{Text: m.ms, Style: style.Of(style.Font(p.font), style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute.Mix(ground, m.dim*.75)))}, tx, ty)
						msW, msH = cachedSpanSize(pt, p.font, 11, 400, true, ms)
					}
					if b := place(10, lw+msW, lh); b.W > 0 {
						pt.RichText(b.X, b.Y, 0, span)
						if msW > 0 {
							pt.RichText(b.X+lw, b.Y+(lh-msH)/2, 0, ms)
						}
					}
				}
			}
			if !youPlaced {
				placeYou()
			}
			// You.
			if youTrace != nil && shift == g.home {
				youTrace(ox, oy, lx, ly)
			}
			if mapTrace != nil && shift == g.home {
				mapTrace(r, append(traced, mapName{"你", youDot, youBox}))
			}
			if p.marker != "" {
				// A skin with marks of its own has no round dots.
				pt.Fill(ui.Rect{X: ox - 3, Y: oy - 3, W: 6, H: 6}, col, 0)
			} else {
				fillCircle(pt, ox, oy, 5, col)
			}
			if !flowing && !small {
				// Off: a quiet ring around you, no perpetual timer waking the display.
				strokeCircle(pt, ox, oy, 10, 1, col.Alpha(.22))
			}
			if youBox.W > 0 {
				pt.RichText(youBox.X, youBox.Y, 0, youName)
			}
		}
		if hadTracks != (len(mc.tracks) > 0) {
			motionEl.Repaint()
		}
		if rose != mc.rises {
			h.head.repaint()
		}
	})

	// Motion layer: only comets and the live pulse around you, drawn with
	// GPU SDF fills/borders and 2-point polylines so zero masks enter the
	// shared glyph/mask atlas.
	// comets paints them, each as much as part says shows where it is, and
	// says whether any is on its way.
	comets := func(pt *ui.Painter, part func(x, y float32) float32) bool {
		now := pt.Now()
		if tvPlain() {
			now = time.UnixMilli(0) // a TV's map holds still (ui_tv_plain.go)
		}
		if h.flows == nil {
			h.flows = map[string]*mapFlow{}
		}
		rates := ui.Untrack(u.tick.Get).ByRoute
		moving := false
		const pieces = 6
		for _, tr := range mc.tracks {
			// From the mark's edge to yours, the comets a little apart.
			from := min(8/max(tr.length, 1), .3)
			way := 1 - 2*from
			most := max(1, min(4, tr.length*way/28))
			if phone {
				most = min(most, 2)
			}
			density := flowDensity(rates[tr.route], most)
			f := h.flows[tr.route]
			if f == nil {
				f = newMapFlow(density, tr.off)
				h.flows[tr.route] = f
			}
			f.step(now, density, flowPeriod(tr.delay)) // once a frame, however many turns draw it
			moving = moving || density > 0 || len(f.along) > 0
			trail := min(.2, 64/max(tr.length, 1))
			for _, t := range f.along {
				s := t - .55*float32(math.Sin(2*math.Pi*float64(t)))/(2*math.Pi)
				fade := max(0, min(1, s/.08, (1-s)/.1))
				at := func(s float32) (float32, float32) { return tr.along(1 - from - s*way) }
				for j := 0; j < pieces; j++ {
					f0 := s - trail*float32(pieces-j)/pieces
					f1 := s - trail*float32(pieces-j-1)/pieces
					if f1 <= 0 {
						continue
					}
					ax, ay := at(max(f0, 0))
					bx, by := at(f1)
					q := float32(j+1) / pieces
					pt.StrokePolyline([][2]float32{{ax, ay}, {bx, by}}, tr.cw*(.45+.55*q), tr.col.Alpha(fade*q*q*part(bx, by)))
				}
				hx, hy := at(s)
				hr := tr.cw/2 + 1.2
				fade *= part(hx, hy)
				fillCircle(pt, hx, hy, hr+3, tr.col.Alpha(.18*fade))
				fillCircle(pt, hx, hy, hr, tr.col.Alpha(fade))
				fillCircle(pt, hx, hy, max(hr*.45, .9), style.RGBA(255, 255, 255, .95*fade))
				if t < .3 { // the exit, as one sets out
					u := t / .3
					strokeCircle(pt, tr.x1, tr.y1, 5+11*u, 1.2*(1-u)+.3, tr.col.Alpha(.45*(1-u)*(1-u)*part(tr.x1, tr.y1)))
				}
			}
		}
		return moving
	}
	whole := func(float32, float32) float32 { return 1 }
	motionEl.Draw(func(pt *ui.Painter, r ui.Rect) {
		if tvNoMap() || !m.flowing {
			return
		}
		moving := comets(pt, whole)
		now := pt.Now()
		if tvPlain() {
			now = time.UnixMilli(0)
		}
		pulse := float32(math.Mod(float64(now.UnixMilli())/60, 14))
		for _, y := range mc.yous {
			strokeCircle(pt, y[0], y[1], 8+pulse, 1, mc.col.Alpha(max(0, .3-pulse/46)))
		}
		if mapTrace != nil || youTrace != nil || turnsTrace != nil || statsTrace != nil || legendTrace != nil || cardTrace != nil || phoneSpeedTrace != nil {
			staticEl.Repaint()
		}
		if tvPlain() || !ui.Untrack(shown) {
			return
		}
		switch {
		case moving && phone:
			pt.AnimationFrameRate(30) // a phone's battery: smooth enough
		case moving:
			pt.AnimationFrameRate(60)
		case !small:
			pt.AnimationFrameRate(20) // the pulse, a step every 50 ms
		}
	})

	h.head.motion = func(pt *ui.Painter, all ui.Rect) {
		f, ok := under(all)
		if !ok || !m.flowing || !mc.rises {
			return
		}
		quiet := h.head.barRects()
		if comets(pt, func(x, y float32) float32 { return seen(f, quiet, x, y) }) && ui.Untrack(shown) {
			pt.AnimationFrameRate(60)
		}
	}

	// Open, × at the top right, where every cell has it.
	if expanded && !phone {
		foldBtn(p, u.home.fold).Key("map-close").Style(style.Position(style.Absolute), style.Right(paneX-8), style.Top(space4))
	}
	// The stats at the top right.
	statsH := func() float32 { return 0 }
	if control && box.W >= 180 && box.H >= 110 {
		stats = u.mapCaption(p, box, ground)
		statsH = func() float32 { return 20 }
	} else if !control && !small && box.W >= 420 {
		stats = u.mapStats(p, expanded && !phone)
		sh := stats.Size()
		statsH = func() float32 { return sh.Get().Height }
		// The land keeps clear of them.
		ui.Watch(sh.Get, func(_, _ ui.Size) {
			landEl.Repaint()
			h.head.repaint()
		})
	}
	if strip {
		// The speed keeps to a corner clear of you, the exits, and the
		// names of you and the exit in use, where they are likely to go:
		// where they head for, made again as that changes.
		ui.DynamicOn(func() any {
			near := func(x, y, r float32) ui.Rect { return ui.Rect{X: x*box.W - r, Y: y*box.H - r, W: 2 * r, H: 2 * r} }
			pr := m.target
			yx, yy := float32(.5), float32(.55)
			if m.you != nil {
				yx, yy = pr.at(m.you.Lat, unwrap(m.you.Lon, m.around))
			}
			avoid := []ui.Rect{near(yx, yy, 10), {X: yx*box.W + 6, Y: yy*box.H - 24, W: 30, H: 22}}
			for _, a := range arcs.Get() {
				tx, ty := float32(.64), float32(.8)
				if a.place != nil {
					tx, ty = pr.at(a.place.Lat, unwrap(a.place.Lon, m.around))
				}
				avoid = append(avoid, near(tx, ty, 10))
				if m.exitOK && a.place != nil && m.exit.Where.Place != nil && m.exit.Where.Place.City == a.place.City {
					label := geo.Display(a.place.City)
					avoid = append(avoid, ui.Rect{X: tx*box.W + 8, Y: ty*box.H - 11, W: 14*float32(len([]rune(label))) + 8, H: 22})
				}
			}
			return avoid
		}, func(avoid any) {
			speed = u.phoneMapSpeed(p, box.W, box.H, ground, avoid.([]ui.Rect))
		})
	}
	routes := func() []string {
		var ids []string
		for _, a := range arcs.Get() {
			ids = append(ids, a.route)
		}
		return ids
	}
	arc := func(rid string) mapArc {
		for _, a := range arcs.Get() {
			if a.route == rid {
				return a
			}
		}
		return mapArc{route: rid}
	}
	// The routes' cards, in the expanded map: they come in one after
	// another from the right as it opens, and fade as it shuts. At a
	// phone's width the cards would cover the map: the groups list on the
	// home says the same, each row leading to its group.
	if expanded && box.W >= phoneWidth {
		top := func() float32 { return max(50, 16+statsH()+14) }
		ui.ScrollView().Key("map-routes").Style(style.Position(style.Absolute), style.Right(18), style.Top(top), style.MaxHeight(func() float32 { return max(0, box.H-top()-18) }), style.Width(270), style.Gap(8),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: cardsOut}, Opacity: true, ExitDelay: -1}), style.Exit(style.Opacity(0))).Children(func() {
			exits := ui.NewMemoFunc(func() []mapExit { return mapExits(arcs.Get()) }, func(a, b []mapExit) bool { return reflect.DeepEqual(a, b) })
			ui.For(exits, func(e mapExit) string { return e.node }, func(e mapExit) {
				in := cardIn
				in.Delay = cardsAfter + time.Duration(max(0, slices.IndexFunc(exits.Peek(), func(o mapExit) bool { return o.node == e.node })))*cardStagger
				u.mapExitCard(p, e, arc, in, cards)
			})
		})
		ui.OnCleanup(func() { h.mapFocus.Set(mapNoFocus) })
		note = ui.Text(i18n.T("线越粗，今天的流量越多；光点越密，现在下载越快", "The thicker a line, the more traffic today; the denser its dots, the faster the download now")).
			Style(style.Position(style.Absolute), style.Left(paneX), style.Bottom(space3), style.MaxWidth(max(120, box.W-270-18-2*paneX)), style.FontSize(textLabel), style.TextColor(p.mute), style.MaxLines(2), style.Padding(1, 3), style.Margin(0, 0, 0, -3), style.Radius(p.r(radiusTag)), style.Background(ground.Alpha(.86))).IgnoreInput(true)
	}
	// The legend is the board's: with another cell open, the routes say
	// their colors there themselves.
	if control && !expanded && !small && box.W >= 420 {
		ui.Show(func() bool { return u.snap.Get().Takeover.On }, func() {
			ui.Row().Key("map-legend").Style(style.Position(style.Absolute), style.Left(paneX), style.Right(paneX), style.Bottom(12), style.Gap(14), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				live := func() []string {
					return slices.DeleteFunc(routes(), func(rid string) bool { return !arc(rid).live })
				}
				word := func(rid string) string {
					if rid == "default" && u.snap.Get().Mode != "rule" {
						return u.flowWho()
					}
					return u.route(rid).Name
				}
				// As many as the line takes, and how many more there are.
				fits := func() (shown []string, more int) {
					all := live()
					left := box.W - 2*paneX
					for i, rid := range all {
						w := 14 + 6 + ui.ShapeText(word(rid), style.Of(style.FontSize(p.measureSize(textLabel))), 0).Width + 14
						rest := float32(0)
						if i < len(all)-1 {
							rest = 40 // for +N
						}
						if left < w+rest-14 {
							return all[:i], len(all) - i
						}
						left -= w
					}
					return all, 0
				}
				ui.For(func() []string { shown, _ := fits(); return shown }, func(rid string) string { return rid }, func(rid string) {
					row := ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Opacity(func() float32 {
						if arc(rid).dim {
							return .35
						}
						return 1
					})).Children(func() {
						ui.Box().Style(style.Width(14), style.Height(2), style.Radius(p.r(radiusMark)), style.Background(p.routeColor(rid)))
						ui.Text(func() string { return word(rid) }).Style(style.FontSize(textLabel), style.TextColor(p.ink2), style.NoWrap(true))
					})
					legend[rid] = row
					ui.OnCleanup(func() { delete(legend, rid) })
				})
				ui.DynamicOn(func() int { _, more := fits(); return more }, func(more int) {
					if more > 0 {
						ui.Textf("+%d", more).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
					}
				})
			})
		})
	} else if !control && !expanded && !small {
		ui.Show(func() bool { return u.home.x.Get() == "" && (u.snap.Get().Takeover.On || phone) }, func() {
			l := ui.ScrollView().Key("map-legend").Style(style.Position(style.Absolute), style.Right(20), style.Bottom(14), style.MaxHeight(func() float32 { return max(0, box.H-14-statsH()-16-8) }), style.Gap(3), style.Align(style.End)).Children(func() {
				ui.For(routes, func(rid string) string { return rid }, func(rid string) {
					row := ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Opacity(func() float32 {
						if arc(rid).live {
							return 1
						}
						return .35
					})).Children(func() {
						ui.Text(func() string { return u.route(rid).Name }).Style(style.FontSize(textLabel), style.TextColor(p.ink2))
						// As thick as the line its own share would make.
						ui.Box().Style(style.Width(14), style.Height(func() float32 { return mapLineW(arc(rid).share) }), style.Radius(p.r(radiusMark)), style.Background(p.routeColor(rid)))
					})
					legend[rid] = row
					ui.OnCleanup(func() { delete(legend, rid) })
				})
			})
			// The places fit left of it (fitMap).
			legendList = l
			ui.OnCleanup(func() { legendList = ui.Element{} })
			lw := l.Size()
			ui.Watch(func() float32 { return lw.Get().Width }, func(w, _ float32) { h.legendW.Set(w) })
			ui.OnCleanup(func() { h.legendW.Set(0) })
		})
	}
}

// mapNoFocus is mapFocus with no card pointed at; "" is a place, that of
// the nodes not located.
const mapNoFocus = "-"

// mapExitCard is a node traffic leaves through, on the expanded map: where
// it is, how fast, its part of the traffic, and the groups that take it,
// each leading to its page. Pointed at, the lines to other places fade.
func (u *UI) mapExitCard(p *pal, e mapExit, arc func(string) mapArc, in ui.Animation, cards map[string]*mapCardEls) {
	h := &u.hero
	live := func() bool {
		return slices.ContainsFunc(e.routes, func(rid string) bool { return arc(rid).live })
	}
	first := func() mapArc { return arc(e.routes[0]) }
	// A long node name ends in … within the card, the delay keeps its line
	// at the right, and the card's tooltip has the whole name.
	b := ui.ButtonBase().Key(e.node).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(space1), style.Padding(space2, 10), style.NoShrink(true), style.Radius(p.r(radiusBox)), style.Background(p.sheet.Alpha(.92)), style.BorderWidth(1), style.BorderColor(p.hair),
		ui.Animate(&ui.Transition{Animation: in, Opacity: true, Pose: true}), style.Enter(style.Opacity(0), style.X(18)),
		style.Opacity(func() float32 {
			if live() {
				return 1
			}
			return .4
		})).
		Tooltip(func() string { return first().node.Display }).
		OnClick(func() { u.openExit(e.routes[0]) }).
		OnHover(func(over bool) {
			if over {
				h.mapFocus.Set(e.end)
			} else if h.mapFocus.Peek() == e.end {
				h.mapFocus.Set(mapNoFocus)
			}
		})
	els := &mapCardEls{card: b}
	cards[e.node] = els
	ui.OnCleanup(func() { delete(cards, e.node) })
	b.Children(func() {
		ui.DynamicOn(func() any { return first().node }, func(k any) {
			n := k.(NodeView)
			ui.Row().Style(style.Gap(space2), style.Align(style.Center)).Children(func() {
				flagged(p, n, 14, func() {
					els.name = ui.Text(n.Display).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				}).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
				if p.timedOut(n.Delay, n.Tested) {
					els.delay = failTag(p, fmtDelay(n), 11)
				} else {
					els.delay = ui.Text(fmtDelay(n)).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(delayColor(p, n.Delay, n.Tested)), style.NoWrap(true), style.NoShrink(true))
				}
			})
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				place := ui.Text(placeName(n)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				if net := exitNet(n.Where); net != "" {
					place.Tooltip(net)
				}
				locTag(p, n.Where.Source)
				ui.Spacer()
				ui.Text(func() string {
					sum := 0.0
					for _, rid := range e.routes {
						sum += arc(rid).share
					}
					return fmt.Sprintf("%d%%", int(min(sum, 1)*100+.5))
				}).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true)).
					Tooltip(i18n.T("约占今日流量", "About this much of today's traffic"))
			})
		})
		ui.Row().Style(style.Wrap(true), style.GapX(space3), style.GapY(2)).Children(func() {
			for _, rid := range e.routes {
				g := ui.ButtonBase().Key("g:"+rid).Group().Style(style.Direction(style.Horizontal), style.Gap(5), style.Align(style.Center), style.MaxWidth(style.Fill)).
					Label(func() string { return u.route(rid).Name }).OnClick(func() { u.openExit(rid) })
				g.Children(func() {
					swatch(p.routeColor(rid), 8).Style(style.NoShrink(true))
					ui.Text(func() string { return u.route(rid).Name }).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.GroupHover(style.TextColor(p.ink), style.Underline(true)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
			}
		})
	})
}

// mapCardEls are a card of the expanded map and the parts of it the
// names on the map, and the tests, look at.
type mapCardEls struct{ card, name, delay ui.Element }

// fillCircle draws a filled circle at (cx, cy) with radius r as a GPU
// rounded rectangle, avoiding path-mask rasterization and atlas pressure.
func fillCircle(pt *ui.Painter, cx, cy, r float32, c style.Color) {
	if r <= 0 {
		return
	}
	pt.Fill(ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}, c, r)
}

// strokeCircle draws a circle outline centered at (cx, cy) with radius r and
// stroke width w as a GPU rounded border, keeping zero masks in the atlas.
func strokeCircle(pt *ui.Painter, cx, cy, r, w float32, c style.Color) {
	if r <= 0 || w <= 0 {
		return
	}
	or := r + w/2
	pt.Border(ui.Rect{X: cx - or, Y: cy - or, W: 2 * or, H: 2 * or}, c, w, or)
}

type spanSizeKey struct {
	themeFont string
	themeSize float32
	font      string
	size      float32
	weight    int
	padded    bool
	text      string
}

var (
	spanSizeMu    sync.RWMutex
	spanSizeCache = map[spanSizeKey][2]float32{}
)

// cachedSpanSize caches spanSize results across map repaints and resizes.
func cachedSpanSize(pt *ui.Painter, font string, size float32, weight int, padded bool, s ui.Span) (float32, float32) {
	t := pt.Theme()
	k := spanSizeKey{themeFont: t.Font, themeSize: t.FontSize, font: font, size: size, weight: weight, padded: padded, text: s.Text}
	spanSizeMu.RLock()
	sz, ok := spanSizeCache[k]
	spanSizeMu.RUnlock()
	if ok {
		return sz[0], sz[1]
	}
	w, h := spanSize(pt, s)
	spanSizeMu.Lock()
	if len(spanSizeCache) >= 512 {
		clear(spanSizeCache)
	}
	spanSizeCache[k] = [2]float32{w, h}
	spanSizeMu.Unlock()
	return w, h
}

// spanSize is the size pt paints s in, as RichText lays it out.
func spanSize(pt *ui.Painter, s ui.Span) (float32, float32) {
	var st style.Attr
	if t := pt.Theme(); t.Font != "" {
		st = style.Of(style.Font(t.Font), style.FontSize(t.FontSize))
	} else if t.FontSize > 0 {
		st = style.FontSize(t.FontSize)
	}
	l := ui.ShapeRichText([]ui.Span{s}, st, 0)
	return l.Width, l.Height
}

// easeMap sets the eased values of the map in view v going to what m
// says: where it shows, the places on it, and the arcs. The view eases
// to where it fits the places, and follows the pointer at once; so do the
// places on it, by their degrees, so that they stay on their land.
func (u *UI) easeMap(v string, m mapModel) {
	h := &u.hero
	jump := h.mapMoved
	h.mapMoved = false
	follow := func(key string, to float64) {
		pe := h.paintEase(key, float32(to))
		if jump {
			pe.jump(float32(to))
		}
	}
	t := m.target
	follow("lon0", t.lon0)
	follow("lon1", t.lon1)
	follow("lat0", t.lat0)
	follow("lat1", t.lat1)
	// A place by its degrees; one not known stays at (fx, fy) of the view.
	place := func(key string, pl *Place, fx, fy float64) {
		lat, lon := t.lat1-fy*(t.lat1-t.lat0), t.lon0+fx/float64(m.span)*(t.lon1-t.lon0)
		if pl != nil {
			lat, lon = pl.Lat, unwrap(pl.Lon, m.around)
		}
		follow("lat"+key, lat)
		follow("lon"+key, lon)
	}
	place("you", m.you, .5, .55)
	draw := float32(0)
	if m.on {
		draw = 1
	}
	for _, a := range m.arcs {
		place(a.route, a.place, .64, .8)
		w, al := float32(1), float32(.3)
		if a.live {
			w, al = mapLineW(a.sum), .9
		}
		if f := h.mapFocus.Peek(); f != mapNoFocus && f != a.end {
			al *= .22 // another place's card is pointed at
		}
		faint := float32(0)
		if a.dim {
			al, faint = .12, 1
		}
		if !m.on {
			w, al = 0, 0
		}
		h.paintEase(v+"/f"+a.route, faint)
		h.paintEase(v+"/w"+a.route, w)
		h.paintEase(v+"/a"+a.route, al)
		h.paintEase("d"+a.route, draw).curve(arcDraw, arcDrawFor)
	}
	grid := float32(.25)
	if m.on {
		grid = .6
	}
	h.paintEase("grid", grid)
}

// How an arc draws itself along its way as the map comes on.
var arcDraw = ui.CubicBezier(.45, 0, .2, 1)

const arcDrawFor = 1100 * time.Millisecond

// alongQuad returns where along the quadratic curve (x0, y0) (cx, cy)
// (x1, y1) a fraction of its length is, as Path.Trim measures it, and
// that length.
func alongQuad(x0, y0, cx, cy, x1, y1 float32) (func(f float32) (float32, float32), float32) {
	const n = 48
	var xs, ys, ls [n + 1]float32
	for i := 0; i <= n; i++ {
		t := float32(i) / n
		it := 1 - t
		xs[i] = it*it*x0 + 2*it*t*cx + t*t*x1
		ys[i] = it*it*y0 + 2*it*t*cy + t*t*y1
		if i > 0 {
			ls[i] = ls[i-1] + float32(math.Hypot(float64(xs[i]-xs[i-1]), float64(ys[i]-ys[i-1])))
		}
	}
	return func(f float32) (float32, float32) {
		// The curve itself there, not the straight line between two of its
		// points.
		at := max(0, min(f, 1)) * ls[n]
		i := 1
		for i < n && ls[i] < at {
			i++
		}
		seg := ls[i] - ls[i-1]
		k := float32(0)
		if seg > 0 {
			k = (at - ls[i-1]) / seg
		}
		t := (float32(i-1) + k) / n
		it := 1 - t
		return it*it*x0 + 2*it*t*cx + t*t*x1, it*it*y0 + 2*it*t*cy + t*t*y1
	}, ls[n]
}

func frac(v float32) float32 { return v - float32(math.Floor(float64(v))) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// skinMarker is an exit on the map in a skin with marks of its own, at
// tx, ty: a box of brackets, or a cross with the exit's name in a frame.
// The exit in use takes the theme color: its box and its name, or the
// block its name stands on. place puts the name, framed, gap DIPs beside
// the mark, or where it is clear.
func skinMarker(pt *ui.Painter, p *pal, ground style.Color, tx, ty float32, label string, head, small bool, dim float32, place func(gap, w, h float32) ui.Rect) {
	if dim > 0 { // another group is shown alone
		faint := *p
		faint.ink, faint.ink2, faint.accentLine = p.ink.Mix(ground, dim*.75), p.ink2.Mix(ground, dim*.75), p.accentLine.Mix(ground, dim*.75)
		p = &faint
	}
	side := float32(12)
	if head {
		side = 16
	}
	cross := p.marker == "cross"
	if cross {
		pt.Fill(ui.Rect{X: tx - 6, Y: ty - .5, W: 12, H: 1}, p.ink2, 0)
		pt.Fill(ui.Rect{X: tx - .5, Y: ty - 6, W: 1, H: 12}, p.ink2, 0)
	} else {
		box := ui.Rect{X: tx - side/2, Y: ty - side/2, W: side, H: side}
		col := p.ink
		if head {
			col = p.accentLine
		}
		pt.Fill(box, p.paper, 0)
		bracketBox(pt, box, col, false)
	}
	if small && !head {
		return
	}
	size, weight := float32(textMeta), 600
	if head {
		size, weight = textBody, 700
	}
	span := ui.Span{Text: p.cap(label), Style: style.Of(style.Font(p.labelFace()), style.FontSize(size), style.FontWeight(style.Weight(weight)), style.TextColor(p.ink))}
	var padX, padY float32
	if cross {
		padX, padY = 6, 2
	}
	lw, lh := cachedSpanSize(pt, p.labelFace(), size, weight, false, span)
	frame := place(side/2+6, lw+2*padX, lh+2*padY)
	if frame.W == 0 {
		return // no clear side for it on a phone's strip
	}
	switch {
	case cross && head:
		pt.Fill(frame, p.accent, 0)
		span.Style = style.Of(span.Style, style.TextColor(p.onAccent))
	case cross:
		pt.Fill(frame, p.sheet, 0)
		pt.Border(frame, p.hair, 1, 0)
	case head:
		span.Style = style.Of(span.Style, style.TextColor(p.accentLine))
	}
	if !cross {
		// On a patch of the map's ground, as the round marks' names are.
		pt.Fill(ui.Rect{X: frame.X - 3, Y: frame.Y - 1, W: frame.W + 6, H: frame.H + 2}, ground.Alpha(.86), p.r(3))
	}
	pt.RichText(frame.X+padX, frame.Y+padY, 0, span)
}

// mapMark is a place on the map where one or more exits end: its name,
// theirs joined, whether it is located, and whether the exit in use is
// among them.
type mapMark struct {
	x, y        float32
	label       string
	ms          string // the delay, after the name
	known, head bool
	dim         float32
	col         style.Color // its route's
	shared      bool        // routes of other colors end there too
}

// share has a route of color c end at the mark too.
func (m *mapMark) share(c style.Color) { m.shared = m.shared || c != m.col }

// outside is how far (x, y) is from b, 0 within it.
func outside(b ui.Rect, x, y float32) float32 {
	dx, dy := max(b.X-x, 0, x-b.X-b.W), max(b.Y-y, 0, y-b.Y-b.H)
	return float32(math.Hypot(float64(dx), float64(dy)))
}

// box is what the mark covers in p: a ring, a dot, a box or a cross.
func (m *mapMark) box(p *pal) ui.Rect {
	half := float32(6)
	switch {
	case !m.known:
		half = 10
	case m.head && p.marker != "cross":
		half = 8
	case p.marker == "":
		half = 5
	}
	return ui.Rect{X: m.x - half, Y: m.y - half, W: 2 * half, H: 2 * half}
}

// overlap is the area a and b share.
func overlap(a, b ui.Rect) float32 {
	return max(0, min(a.X+a.W, b.X+b.W)-max(a.X, b.X)) * max(0, min(a.Y+a.H, b.Y+b.H)-max(a.Y, b.Y))
}

// How the expanded map's cards come and go: each a little after the one
// above it, once the map has room for them, and all at once on the way out.
var cardIn = ui.Animation{Duration: 360 * time.Millisecond, Ease: ui.CubicBezier(.32, .86, .22, 1)}

const (
	cardsAfter  = 120 * time.Millisecond
	cardStagger = 40 * time.Millisecond
	cardsOut    = 140 * time.Millisecond
)

// paintEase is a value of the map eased as it paints, with the map's
// 700 ms curve unless given another: an arc's width, which follows its
// route's share of the traffic every second, or where the map shows. Eased
// as animated values, each tick would run what reads them for half a
// second; eased here, the frames on the way only paint the map again. A
// new target starts its curve from where the value is, at the first
// painting after it was set.
type paintEase struct {
	from, to float32
	at0      time.Time
	next     float32
	pending  bool
	ease     ui.Easing     // nil for mapEase
	dur      time.Duration // 0 for mapEaseFor
}

var mapEase = ui.CubicBezier(.32, .86, .22, 1)

const mapEaseFor = 700 * time.Millisecond

// paintEase returns the eased value under key, going to target.
func (h *heroUI) paintEase(key string, target float32) *paintEase {
	if h.eases == nil {
		h.eases = map[string]*paintEase{}
	}
	pe := h.eases[key]
	if pe == nil {
		pe = &paintEase{from: target, to: target}
		h.eases[key] = pe
		return pe
	}
	goal := pe.to
	if pe.pending {
		goal = pe.next
	}
	if target != goal {
		pe.next, pe.pending = target, true
	}
	return pe
}

// curve has the value eased along ease over d.
func (pe *paintEase) curve(ease ui.Easing, d time.Duration) {
	pe.ease, pe.dur = ease, d
}

// jump puts the value at v at once.
func (pe *paintEase) jump(v float32) {
	pe.from, pe.to, pe.at0, pe.pending = v, v, time.Time{}, false
}

func (pe *paintEase) value(now time.Time) float32 {
	d, ease := pe.dur, pe.ease
	if d == 0 {
		d = mapEaseFor
	}
	if ease == nil {
		ease = mapEase
	}
	t := float32(now.Sub(pe.at0)) / float32(d)
	if t >= 1 || pe.at0.IsZero() {
		return pe.to
	}
	return pe.from + (pe.to-pe.from)*ease(max(t, 0))
}

// at is the value as pt paints it.
func (pe *paintEase) at(pt *ui.Painter) float32 {
	if pe == nil {
		return 0
	}
	now := pt.Now()
	if pe.pending {
		pe.from, pe.to, pe.at0, pe.pending = pe.value(now), pe.next, now, false
		if pt.Preferences().ReduceMotion {
			pe.from = pe.to
		}
	}
	return pe.value(now)
}

// moving reports whether the value is still on its way.
func (pe *paintEase) moving(pt *ui.Painter) bool {
	d := pe.dur
	if d == 0 {
		d = mapEaseFor
	}
	return pe.pending || !pe.at0.IsZero() && pt.Now().Sub(pe.at0) < d
}
