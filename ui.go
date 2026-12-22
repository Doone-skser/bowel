package main

// The native interface: one window of MyGo's `ui`, drawn on the GPU. Its
// view runs once; what it shows follows the signals and stores here: the
// app pushes a new snapshot and tick with setSnapshot and setTick, which
// the views read in bindings (u.snap.Get().Get, u.snap.Select). Actions run on
// goroutines through u.do, which turns errors into toasts.
//
// Design: docs/product-ia.md (§4–5.1) and prototype/index.html (v8).

import (
	"embed"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/geo"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/skinpack"
)

type UI struct {
	// sample is the design page's: its components are live, but there is
	// no app to carry out what they ask (do).
	sample bool
	// quitOpen: the dialog saying what quitting will break is up.
	quitOpen *ui.Signal[bool]
	// stateOpen: the light's popover, with every issue whole, is up;
	// stateHad, that the last frame had an issue or the update to list.
	stateOpen *ui.Signal[bool]
	// remoteOrder is the list a remote moves a row of (ui_remote.go).
	remoteOrder *ui.Signal[*remoteOrder]
	// remoteRail is whether a remote is on the navigation rail.
	remoteRail *ui.Signal[bool]
	stateHad   bool
	// lockAsk is the route group whose exit lock, the first one, waits for
	// the dialog saying what it does; "" when none does.
	lockAsk *ui.Signal[string]
	// panelCopied is when the panel last copied the terminal proxy command.
	panelCopied time.Time
	app         *App
	win         *mygo.Window
	// closes counts the windows ⌘W or Escape put away (hideWindow, closeWin), for the
	// tests, which have none.
	closes int
	// snap is the app's last snapshot, tick its last second of traffic:
	// read them in bindings (Get, Select) to follow them, Peek in handlers.
	snap *ui.Store[Snapshot]
	tick *ui.Store[Tick]
	// over is the settings as the settings show them while a change is
	// being saved, nil when they are the snapshot's (shownSettings);
	// overSeq counts the changes, so that only the last one's end clears it.
	over    *ui.Signal[*settings.Settings]
	overSeq int
	// snapSeq counts the snapshots taken (setSnapshot), for what is
	// worked out from one to be kept until the next.
	snapSeq int
	// tickLast is the last tick setTick was given, and tickSame how many
	// in a row were the same; read and written on the monitor's goroutine.
	tickLast Tick
	tickSame int

	page  *ui.Signal[string] // home, activity, providers, routes
	shell string             // last shell drawn in window: main, rail, phone, tv, setup
	// drop is a backup dropped on the window, waiting for its password.
	drop dropState
	// link is a bowel:// link waiting to be confirmed (ui_link.go).
	link linkAsk
	pack packAsk // a service pack asked about (ui_pack_import.go)
	// nearLink is a Bowel's code the camera opened Bowel with, waiting
	// to be confirmed (ui_link_nearby.go).
	nearLink nearbyLinkAsk
	toasts   *ui.Signal[[]string]
	// views is what each window shows that shows a test's result, and seen
	// what the app was told of each (watch, ui_viewing.go).
	views map[*ui.Context]*viewSet
	seen  map[string]viewing

	home   homeUI
	drawer drawerUI // 总控's node drawer (ui_node_drawer.go)
	hero   heroUI   // the hero, the map and the 流量 and 接管 cells' own (ui_hero.go)
	routes routesUI
	act    activityUI
	prov   providersUI
	setup  setupUI
	set    settingsUI
	clog   changelogUI
	panel  panelUI
	gw     gatewayUI
	near   nearbyUI
	phone  phoneUI     // the window at a phone's width (ui_phone_shell.go)
	demo   atomic.Bool // the debug driver shows the demo state (debug.go)
}

func newUI(a *App) *UI {
	u := &UI{
		app:         a,
		page:        ui.NewSignal("home"),
		home:        newHomeUI(),
		drawer:      newDrawerUI(),
		drop:        newDropState(),
		hero:        newHeroUI(),
		act:         newActivityUI(),
		phone:       newPhoneUI(),
		quitOpen:    ui.NewSignal(false),
		stateOpen:   ui.NewSignal(false),
		remoteOrder: ui.NewSignal[*remoteOrder](nil),
		remoteRail:  ui.NewSignal(false),
		lockAsk:     ui.NewSignal(""),
		snap:        ui.NewStore(Snapshot{}),
		tick:        ui.NewStore(Tick{}),
		over:        ui.NewSignal[*settings.Settings](nil),
		toasts:      ui.NewSignalFunc([]string(nil), nil),
		set:         newSettingsUI(),
		setup:       newSetupUI(),
		clog:        newChangelogUI(),
		gw:          newGatewayUI(),
		near:        newNearbyUI(),
		link:        newLinkAsk(),
		pack:        newPackAsk(),
		nearLink:    newNearbyLinkAsk(),
		prov:        newProvidersUI(a),
	}
	u.routes = newRoutesUI(u)
	return u
}

func (u *UI) setSnapshot(s Snapshot) {
	if u.demo.Load() {
		return // the debug driver shows the demo state
	}
	if u.win == nil {
		u.snap.Set(s)
		u.snapSeq++
		return
	}
	u.win.Update(func() { u.snap.Set(s); u.snapSeq++; u.settingsRedraw() })
}

// editSnap changes the snapshot in place, as a test sets up the state it
// shows; the views follow it as they follow setSnapshot.
func (u *UI) editSnap(fn func(s *Snapshot)) { u.snap.Update(fn) }

// shownSettings is the settings the windows show: the snapshot's, or the
// change being saved (over). Read in a binding, it follows both.
func (u *UI) shownSettings() settings.Settings {
	if o := u.over.Get(); o != nil {
		return *o
	}
	return u.snap.Get().Settings
}

// tickIdle is how many ticks the same in a row leave the window as it is:
// the 90 seconds of history are then all that tick, and another one draws
// nothing new.
const tickIdle = 90

func (u *UI) setTick(t Tick) {
	if u.demo.Load() {
		return
	}
	if u.win == nil {
		u.tick.Set(t)
		return
	}
	// When idle, the page is not drawn anew every second for nothing
	// (setTick runs on the monitor's one goroutine).
	if reflect.DeepEqual(t, u.tickLast) {
		u.tickSame++
	} else {
		u.tickLast, u.tickSame = t, 0
	}
	if u.tickSame >= tickIdle {
		return
	}
	u.win.Update(func() { u.tick.Set(t); u.home.pushTick(t) })
}

// changeRouting changes the settings, route groups as setOpt changes an
// option: at once in what the windows show (over), and then in the app.
// after runs off the main thread once the change is saved and applied.
func (u *UI) changeRouting(fn func(*settings.Settings), after func()) {
	next := u.shownSettings().Clone()
	fn(&next)
	u.over.Set(&next)
	u.overSeq++
	if u.app == nil { // a test's UI, with no app behind it
		return
	}
	seq := u.overSeq
	go func() {
		err := u.app.updateSettings(fn)
		if err == nil && after != nil {
			after()
		}
		saved := u.app.settings.Get()
		u.win.Update(func() {
			u.snap.Update(func(s *Snapshot) { s.Settings = saved })
			if u.overSeq == seq {
				u.over.Set(nil)
			}
			if err != nil {
				u.toasts.Update(func(m []string) []string { return append(m, err.Error()) })
			}
		})
	}()
}

// dialogW is how wide a dialog's content is, w on a desktop; on a phone no
// wider than the screen less the dialog's margins, so that it stays on it.
// It follows the window's width.
func dialogW(w float32) func() float32 {
	return func() float32 {
		if !onPhone() {
			return w
		}
		return max(200, min(w, ui.Current().Size().Get().Width-2*phoneX-48))
	}
}

// do runs an action off the main thread; a failure becomes a toast.
func (u *UI) do(fn func() error) {
	if u.sample { // nothing behind it to do it
		return
	}
	go func() {
		if err := fn(); err != nil {
			u.toast(err.Error())
		}
	}()
}

func (u *UI) toast(msg string) {
	if u.win == nil {
		return
	}
	u.win.Update(func() { u.toasts.Update(func(m []string) []string { return append(m, msg) }) })
}

func (u *UI) pending(key string) bool {
	for _, p := range u.snap.Get().Pending {
		if p == key {
			return true
		}
	}
	return false
}

// ---- Palette and type ----

// pal is the editorial palette: paper and ink (in the dark, a warm
// graphite, not a blue-black), one signal color, and the
// route colors, which appear only on the map and as small marks.
type pal struct {
	largeText                  bool
	paper, paper2, card, sheet style.Color
	ink, ink2, mute, faint     style.Color
	hair, hair2, hover         style.Color
	signal, good, warn         style.Color
	route                      map[string]style.Color
	// accent fills what is chosen and what to press, the theme color of
	// the settings; onAccent is text on it. accentLine is the accent where
	// it must read on paper, as a line or a word: ink when it is too pale.
	// accentOf is the setting they were made from.
	accent, onAccent, accentLine style.Color
	accentOf                     string
	// dark is the dark palette's: the presets have a color for each.
	dark bool
	// The skin's (skins.go): font is the face of text, display of big
	// type; round scales corners, 0 square; glow, when not clear, haloes
	// big type and what is filled with the accent.
	font, display string
	round         float32
	glow          style.Color
	// What a skin may also change, each as every skin had it when left
	// zero. pick is how what is chosen shows: "" filled or raised,
	// "bracket" a dashed box with corner brackets and no fill, "block"
	// filled, with the current exit's name on a block of the accent. tags
	// is how a small tag is drawn: "" tinted, "solid", "outline". caps sets
	// short Latin labels in capitals, and label is their face, "" for
	// font. marker is how the map marks an exit: "" a ring, "box" a
	// bracket box, "cross" a crosshair with a boxed name. console is a
	// terminal's manners: a square switch, the sidebar's icons in gray,
	// a primary button that can't be pressed as an outline, no halo
	// around what is filled, and a failure as a solid tag.
	pick, tags, marker string
	caps, console      bool
	label              string
	// pack is the skin's pack, which draws over the window, the map and
	// some controls (skin_pack.go); nil draws nothing.
	pack *skinpack.Pack
	// active is whether the window is drawn active (windowPal); nil is
	// always, as the menu bar's panel, which keeps its accent.
	active ui.Reader[bool]
}

// lightPal and darkPal are the default skin's palettes, 纸墨's.
var lightPal, darkPal = func() (pal, pal) {
	k := skinByID("paper")
	return *k.light, *k.dark
}()

// themeAccent is the theme color the windows draw with: the settings'
// Accent, which each window's view sets (useAccent) before it draws.
var themeAccent = settings.Defaults.Accent

// useAccent makes a the theme color of what is drawn next; "" is the
// default's.
func useAccent(a string) {
	if a == "" {
		a = settings.Defaults.Accent
	}
	themeAccent = a
}

// windowPal is p for a window that fades when it loses the user's input,
// as AppKit fades an inactive window's selection: there the accent, what
// is chosen and what to press, goes a quiet gray with ink on it, and the
// accent's lines and selected text go muted. The colors that fade are
// p.acc, p.onAcc and p.accLine, bindings that follow the window; the
// toolkit's own controls fade to the theme's InactiveAccent. The menu
// bar's panel and the QR hint, never the active window, keep the accent.
func windowPal(p *pal) *pal {
	q := *p
	q.active = ui.Current().WindowActive()
	q.largeText = ui.Untrack(ui.Current().Theme).TextScale > 1
	return &q
}

// drawnActive says whether p's window is drawn active, followed in a
// binding.
func (p *pal) drawnActive() bool { return p.active == nil || p.active.Get() }

// acc is the accent as a fill, faded to a quiet gray while the window is
// not drawn active: give it to a style attribute, as s.Background(p.acc()).
func (p *pal) acc() func() style.Color {
	return func() style.Color {
		if p.drawnActive() {
			return p.accent
		}
		return p.paper.Mix(p.ink, inactiveMix(p))
	}
}

// onAcc is text on acc: onAccent, or ink on the gray.
func (p *pal) onAcc() func() style.Color {
	return func() style.Color {
		if p.drawnActive() {
			return p.onAccent
		}
		return p.ink
	}
}

// accLine is accentLine, muted while the window is not drawn active.
func (p *pal) accLine() func() style.Color {
	return func() style.Color {
		if p.drawnActive() {
			return p.accentLine
		}
		return p.mute
	}
}

// inactiveMix is how much ink the inactive gray takes over the paper: a
// touch more in the dark, where the same share reads fainter.
func inactiveMix(p *pal) float32 {
	if p.dark {
		return .2
	}
	return .14
}

// palette is the skin's palette (themeSkin) for the window's appearance
// as it is now; the root view makes the tree anew when it changes (look).
func palette() *pal {
	c := ui.Current()
	// Once on purpose: the looks that callers redraw on carry the theme.
	p := skinByID(themeSkin).pal(ui.Untrack(func() bool { return c.Theme().Dark }))
	if p.accentOf != themeAccent {
		p.setAccent(themeAccent)
	}
	return p
}

// accentPresets are the theme colors the settings offer as swatches, with
// their names; "ink" is none, the interface in black and white. hex is
// what the settings keep; light and dark are the colors drawn on each
// paper, "" for hex itself: a lime that glows on graphite is all but
// white on paper, and an indigo that reads on paper sinks into graphite.
var accentPresets = []struct{ hex, light, dark, zh, en string }{
	{"#DDFB4C", "#7A9E00", "", "青柠", "Lime"},
	{"#4B3BF5", "", "#7B6DFF", "靛蓝", "Indigo"},
	{"#FF6A3D", "#E8552A", "", "珊瑚", "Coral"},
	{"#14B8A6", "#0E9F8F", "", "青绿", "Teal"},
	{"#FF5FA2", "#E54888", "", "桃红", "Pink"},
	{"ink", "", "", "墨色", "Ink"},
}

// accentHex is the color theme color a draws as on the dark paper or the
// light: a preset's own for it, or a itself, as a color typed in is.
func accentHex(a string, dark bool) string {
	for _, pr := range accentPresets {
		if !strings.EqualFold(pr.hex, a) {
			continue
		}
		if dark && pr.dark != "" {
			return pr.dark
		}
		if !dark && pr.light != "" {
			return pr.light
		}
	}
	return a
}

// setAccent makes p's accent colors from a theme color (settings.Accent).
func (p *pal) setAccent(a string) {
	p.accentOf = a
	if a == "ink" || !settings.ValidAccent(a) {
		p.accent, p.onAccent, p.accentLine = p.ink, p.paper, p.ink
		return
	}
	p.accent = style.Hex(accentHex(a, p.dark))
	p.onAccent = inkOn(p.accent, p.ink)
	p.accentLine = p.accent
	if contrast(p.accent, p.paper) < 2.2 {
		p.accentLine = p.ink
	}
}

// accentTheme puts p's accent in t: the fills of switches, selections and
// primary buttons, and the focus ring.
func accentTheme(t *ui.Theme, p *pal) {
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.Mix(p.onAccent, .1), p.accent.Mix(p.onAccent, .2)
	// Not the toolkit's own fade: the panel, never active, keeps the
	// accent, and the windows fade theirs to a gray made for ink on it
	// (windowPal), where a pale accent's dark text would fade with it.
	t.InactiveAccent = p.accent
	t.Focus = p.accentLine.Alpha(.55)
	// The toolkit's grays are cool ones, off on a warm paper.
	t.SurfaceHover, t.SurfacePressed = p.hover.Over(p.paper), p.paper.Mix(p.ink, .09)
	t.Selection = p.accentLine.Alpha(.25)
}

// inkOn is the text drawn on a fill of color fill, in a skin whose own
// text is ink. Pure black or white on a bright color reads as a sticker
// laid on it, and a color halfway between them takes neither well; so the
// text is the fill's own hue, darkened (or, on a dark fill, lightened)
// until it reads:
//
//   - dark or light: whichever of black and white reads better on it;
//   - dark, and the skin's ink is a colored dark that reads (riso's blue
//     ink): that ink, so a control does not hold two darks side by side;
//   - dark otherwise: the fill's hue at a little of its chroma, its
//     lightness lowered until it reads at 7:1, or at 85% of black's
//     contrast where black itself reads at less (never under 4.5:1);
//   - light: near white, with a trace of the fill's hue, or plain white
//     where that trace would take it under 4.5:1.
func inkOn(fill, ink style.Color) style.Color {
	black, white := contrast(style.Hex("#000000"), fill), contrast(style.Hex("#ffffff"), fill)
	_, fc, fh := oklchOf(fill)
	if white > black {
		// The trace of hue costs a little contrast: where that takes it
		// under 4.5:1, plain white.
		if t := style.Oklch(.985, min(fc*.15, .025), fh).SRGB(); contrast(t, fill) >= 4.5 {
			return t
		}
		return style.Hex("#ffffff")
	}
	if il, ic, _ := oklchOf(ink); il < .45 && ic >= .03 && contrast(ink, fill) >= 4.45 {
		return ink
	}
	want := min(7, max(4.5, black*.85))
	c := float32(min(fc*.45, .08))
	for l := float32(.40); l > .10; l -= .005 {
		if t := style.Oklch(l, c, fh).SRGB(); contrast(t, fill) >= want {
			return t
		}
	}
	return style.Oklch(.10, c, fh).SRGB()
}

// oklchOf is c in OKLCH: lightness 0 to 1, chroma and hue in degrees.
func oklchOf(c style.Color) (l, ch, h float32) {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= .04045 {
			return s / 12.92
		}
		return math.Pow((s+.055)/1.055, 2.4)
	}
	r, g, b := lin(c.R), lin(c.G), lin(c.B)
	lc := math.Cbrt(.4122214708*r + .5363325363*g + .0514459929*b)
	mc := math.Cbrt(.2119034982*r + .6806995451*g + .1073969566*b)
	sc := math.Cbrt(.0883024619*r + .2817188376*g + .6299787005*b)
	L := .2104542553*lc + .7936177850*mc - .0040720468*sc
	A := 1.9779984951*lc - 2.4285922050*mc + .4505937099*sc
	B := .0259040371*lc + .7827717662*mc - .8086757660*sc
	H := math.Mod(math.Atan2(B, A)*180/math.Pi+360, 360)
	return float32(L), float32(math.Hypot(A, B)), float32(H)
}

// toContrast is c at the opacity over bg that sets it want:1 apart from
// bg, or opaque where it is no farther even so: a texture as loud in
// every skin, though one skin's ink stands 12:1 from its paper and
// another's 18:1.
func toContrast(c, bg style.Color, want float64) style.Color {
	if contrast(c, bg) <= want {
		return c
	}
	lo, hi := float32(0), float32(1)
	for range 12 {
		mid := (lo + hi) / 2
		if contrast(c.Alpha(mid).Over(bg), bg) < want {
			lo = mid
		} else {
			hi = mid
		}
	}
	return c.Alpha(hi)
}

// contrast is WCAG's contrast ratio of two opaque colors, 1 to 21.
func contrast(a, b style.Color) float64 {
	lum := func(c style.Color) float64 {
		ch := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= .04045 {
				return s / 12.92
			}
			return math.Pow((s+.055)/1.055, 2.4)
		}
		return .2126*ch(c.R) + .7152*ch(c.G) + .0722*ch(c.B)
	}
	l1, l2 := lum(a), lum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + .05) / (l2 + .05)
}

func (p *pal) routeColor(id string) style.Color {
	if id == routes.Reject {
		return p.signal
	}
	if col, ok := p.route[id]; ok {
		return col
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(id, "g")); err == nil { // a group the user made
		return customRouteColors[(n-1)%len(customRouteColors)]
	}
	return p.mute
}

// customRouteColors mark the groups the user made, in turn.
var customRouteColors = []style.Color{style.Hex("#d9722b"), style.Hex("#3f9d4e"), style.Hex("#b0902a"), style.Hex("#c44fc0"), style.Hex("#4f7f9d"), style.Hex("#a0694a")}

// sans is the face of all text, headlines included: Raise Sans, bundled on
// Windows and Linux (registerFonts), PingFang on a Mac, and the system's for
// what they lack or when it did not load.
const sans = "Raise Sans, PingFang SC, system-ui"

// animateIn is a value at from that heads to to as a says once it is made:
// a view's body writes no signal, so the start is posted.
func animateIn(from, to float32, a ui.Animation) *ui.Animated {
	x := ui.NewAnimated(from, a)
	if from != to {
		ui.Current().Post(func() { x.Set(to) })
	}
	return x
}

// ---- The window ----

// look is what the window's palette is made from. The window's tree is
// made anew when it changes, which is seldom (a skin, a theme color, the
// system's appearance): the colors the views read from the palette are
// then fixed for the tree that uses them, and only what changes with the
// state is bound.
type look struct {
	skin, accent string
	still, dark  bool
}

// lookIn is the look of the window whose theme is theme, followed where
// it is read in a binding. It takes the window's theme rather than reading
// ui.Current: a change
// to the snapshot made outside the window (a test's editSnap) runs the
// bindings that read it there.
func (u *UI) lookIn(theme func() *ui.Theme) look {
	s := u.shownSettings()
	return look{s.Skin, s.Accent, s.SkinStill, theme().Dark}
}

// use makes l the look of what is drawn next (useLook).
func (l look) use() {
	useAccent(l.accent)
	themeSkin, themeStill = l.skin, l.still
}

func (u *UI) view() {
	c := ui.Current()
	u.watch("window")
	u.showToasts()
	u.shortcuts()
	u.escapes(onMobile)
	keepAgo()
	// Made anew with the language too, as the settings window is: most of
	// its words are made once (the tabs, 设置, 路由组…).
	ui.DynamicOn(func() setLook { return u.setLookIn(c.Theme) }, func(lk setLook) {
		lk.use()
		if tvNative() {
			useTVText(lk.large) // in place of the desktop's scale
			u.tvKeepFocus()
		}
		applyTheme(lk.large && !tvNative())
		p := tvLook(windowPal(palette())) // a TV's, read from afar (ui_tv_skins.go)
		// The caret in ink: the accent may be too pale for a line on paper.
		c.Root().Style(style.CaretColor(p.ink))
		u.window(p)
	})
}

// window is the window's tree in p's palette.
func (u *UI) window(p *pal) {
	c := ui.Current()
	if remoteUI() { // before its parts are made, which it goes among
		c.SetSpatialFocus(true)
		// The system's menus show the focus their own way.
		c.SetMenuPresentation(ui.PopoverMenus)
	}
	size := c.Size()
	u.zoomsWide(size)
	carryRoutes := func(sh string) {
		u.shell = sh
		// Leaving a shell with a 路由组 tab (the desktop's title bar, a
		// tablet's rail) for a phone's or a TV's: carry 路由组 over into 代理's routes
		// expansion so the user stays on their group.
		if !routesShell(sh) && sh != "setup" && u.page.Peek() == "routes" {
			u.page.Set("home")
			u.home.x.Set("routes")
		}
		// And back: the group open in 代理 is 路由组's page here.
		if routesShell(sh) && u.home.x.Peek() == "routes" {
			u.home.x.Set("")
			u.page.Set("routes")
		}
	}
	ui.Watch(func() string { return u.shellIn(size) }, func(sh, _ string) { carryRoutes(sh) })
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.paper)).Children(func() {
		ui.DynamicOn(func() string { return u.shellIn(size) }, func(sh string) {
			u.shell = sh
			if !routesShell(sh) && sh != "setup" && u.page.Peek() == "routes" {
				c.Post(func() { carryRoutes(sh) })
			}
			if tvRemote.Load() {
				// A remote's arrows move the focus by where things are, on
				// the first run's page too, which has no rail to turn it on.
				c.SetSpatialFocus(true)
			}
			switch sh {
			case "phone":
				// A phone's width: one column, tabs at the bottom (ui_phone_shell.go).
				u.phoneView(p)
			case "tv":
				u.tvView(p) // a TV's own window, for a remote (ui_tv_shell.go)
			case "main", "tablet", "rail":
				// Android's or a TV's, 600 wide or more: the pages down the
				// left, on the navigation rail (ui_phone_rail.go), in place of
				// the title bar's tabs, light and settings button.
				rail := sh != "main"
				// A tablet held upright has them along the bottom instead; the
				// pages stay as they are while it turns.
				under := func() bool { s := size.Get(); return railUnder(s.Width, s.Height) }
				ui.Row().Key("main-row").Style(style.Grow(1), style.When(under, style.Direction(style.Vertical))).Children(func() {
					if rail {
						ui.Show(func() bool { return !under() }, func() { u.navRail(p, false) })
					}
					u.mainPages(p, rail)
					if rail {
						ui.Show(func() bool { return under() && phoneTabBarShown() }, func() { u.navRail(p, true) })
					}
				})
			}
		})
		// After the main column: leaving, it fades off what it covered.
		ui.Show(u.setup.on.Get, func() {
			ui.Box().Key("setup").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Background(p.paper), setupLeaves).Children(func() { u.setupPage(p) })
		})
		// At a phone's width the shell lays it over its pages, clear of the
		// tabs (phoneView).
		ui.Show(func() bool { return u.shellIn(size) != "phone" }, func() {
			ui.Box().Key("window-deco").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(func() float32 {
				if s := size.Get(); railUnder(s.Width, s.Height) && u.shellIn(size) == "tablet" && phoneTabBarShown() {
					return phoneTabBarH // a tablet's, along the bottom
				}
				return 0
			})).IgnoreInput(true).AccessHidden(true).Children(func() {
				ui.DynamicOn(func() bool { sh := u.shellIn(size); return sh == "tablet" || sh == "rail" }, func(rail bool) {
					if rail {
						skinDeco(p, railPlace)
					} else {
						skinDeco(p, "window")
					}
				})
			})
		})
		u.quitDialog(p)
		u.nodeDrawer(p)
		u.groupURLDialog(p)
		u.lockDialog(p)
		u.dropDialog(p)
		u.linkDialog(p)
		u.packDialog(p)
		u.nearbyLinkDialog(p)
		ui.Show(tvNative, func() {
			u.tvNearbyAsk(p) // for a remote (ui_tv_nearby.go)
		}, func() {
			u.nearbyDialog(p)
		})
		if onAndroid || onTV {
			u.tvFrame(p) // a phone's dialog for a TV's links (ui_tv.go)
		}
		u.remoteHint(p)
	})
}

// shellIn is which window the pages of the window of size are in: "setup" for the
// first setup, "phone" at a phone's width, "tv" a TV's own (tvOwnUI), "tablet"
// the desktop's pages beside the navigation rail, which TVs show too, "rail" the same on a phone on
// its side, with its own home, or "main" under the title bar. It
// takes the window's size rather than reading ui.Current, as lookIn does.
func (u *UI) shellIn(size ui.Reader[ui.Size]) string {
	w, h := size.Get().Width, size.Get().Height
	switch {
	case u.setup.on.Get():
		return "setup"
	case phoneAt(w):
		return "phone"
	case tvNative():
		return "tv"
	case tabletAt(w, h):
		return "tablet"
	case railAt(w):
		return "rail"
	}
	return "main"
}

// routesShell says whether shell sh has 路由组 as a place of its own, and
// with it 总控 for a home.
func routesShell(sh string) bool { return sh == "main" || sh == "tablet" }

// hasRoutesTab reports whether 路由组 is a top-level tab in the window's
// shell (the desktop's title bar, a tablet's and a TV's rail). Phones open
// route groups inside 代理 instead.
func (u *UI) hasRoutesTab() bool {
	if u.shell != "" && u.shell != "setup" {
		return routesShell(u.shell)
	}
	return !onMobile && !onTV && !railTest
}

// showToasts shows the toasts u.toast adds, as they come.
func (u *UI) showToasts() {
	c := ui.Current()
	ui.Watch(func() int { return len(u.toasts.Get()) }, func(n, _ int) {
		if n == 0 {
			return
		}
		for _, m := range u.toasts.Peek() {
			c.Toast(m)
		}
		u.toasts.Set(nil)
	})
	ui.Watch(u.drawer.undo.Get, func(x, _ *undoPolicy) {
		if x != nil {
			c.AddToast(ui.Toast{ID: "policy", Title: x.say, Action: i18n.T("撤销", "Undo"), OnAction: x.fn, Timeout: 8 * time.Second})
		}
	})
}

// shortcuts are the window's keys: ⌘W puts it away, ⌘, opens the
// settings, ⌘1–4 the pages, and ⌘V outside a text field, on another page,
// with a link or node list on the clipboard, opens Provider with it in
// the add bar. Provider's own page handles ⌘V itself.
func (u *UI) shortcuts() {
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyW, u.hideWindow)
	ui.Shortcut(ui.Cmd, ui.KeyComma, u.openSettings)
	page := func(fn func()) func() {
		return func() {
			if !u.setup.on.Peek() {
				fn()
			}
		}
	}
	if mygo.IsDev() { // the large window's board beside the one before it
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyB, page(func() { u.home.fold(); u.home.plain.Set(!u.home.plain.Peek()) }))
	}
	ui.Shortcut(ui.Cmd, ui.Key1, page(func() { u.page.Set("home") }))
	ui.Shortcut(ui.Cmd, ui.Key2, page(func() { u.page.Set("activity") }))
	ui.Shortcut(ui.Cmd, ui.Key3, page(func() { u.page.Set("providers") }))
	ui.Shortcut(ui.Cmd, ui.Key4, page(func() {
		if u.hasRoutesTab() {
			u.page.Set("routes")
			return
		}
		u.openRoutes("", "")
	}))
	ui.Shortcut(ui.Cmd, ui.KeyV, page(func() {
		if u.page.Peek() == "providers" || c.FocusTakesText() {
			return
		}
		if s := strings.TrimSpace(c.Clipboard().Text()); strings.Contains(s, "://") || strings.Contains(s, "proxies:") {
			u.page.Set("providers")
			u.provFill(s)
		}
	}))
}

// escapes declares what Escape does with nothing left to step back from:
// it puts the window away, as its × does. Declared before the pages,
// whose steps back come first, and not in the first setup; in a text
// field it takes the focus out first, as it would lose what was typed.
func (u *UI) escapes(phone bool) {
	c := ui.Current()
	size := c.Size()
	ui.DynamicOn(func() string {
		switch sh := u.shellIn(size); {
		case sh == "setup":
		case sh == "phone":
			// On a phone a pushed page owns Back and its gesture, Android's
			// preview and iOS's swipe, which follow no finger while Escape
			// has something to close. The shell's Escape shortcut is only a
			// fallback at the tab root.
			if phone && u.phone.router.CanGoBack() {
				return ""
			}
			if u.phoneTakesBack() {
				return "phone"
			}
		case sh == "tv":
			if u.tvTakesBack() { // on 主页 the system's: the app goes away
				return "tv"
			}
		case remoteUI():
			// Back goes to the rail first, which the toolkit does; from
			// there to 代理, and there it is the system's.
			if u.remoteRail.Get() && u.page.Get() != "home" {
				return "tablet"
			}
		case !onMobile:
			// (A phone's window, hidden, would come back empty.)
			return "hide"
		case u.page.Get() != "home":
			// A tablet's back: a search cleared, then to 代理; there it is
			// the system's.
			return "tablet"
		}
		return ""
	}, func(k string) {
		away := map[string]func(){"phone": u.phoneEscape, "tv": u.tvBack, "hide": u.hideWindow, "tablet": u.tabletBack}[k]
		if away == nil {
			return
		}
		escAway(func() {
			if c.FocusTakesText() {
				// The field had nothing of its own to do with Escape (a
				// search clears first): it gives the focus up, as the
				// toolkit has it do where no Escape is declared, and the
				// next Escape is the window's.
				c.Root().Focus(ui.FocusOptions{PreventScroll: true})
				return
			}
			away()
		})
	})
}

// tabletBack is Escape on a tablet's page other than 代理.
func (u *UI) tabletBack() {
	if u.page.Peek() == "settings" && u.set.query.Peek() != "" {
		u.set.query.Set("")
		return
	}
	u.page.Set("home")
}

// onPage reports whether pg is the active page; "home" is the fallback for "".
func (u *UI) onPage(pg string) bool {
	cur := u.page.Get()
	if pg == "home" {
		return cur != "activity" && cur != "providers" && cur != "routes" && cur != "settings"
	}
	return cur == pg
}

// mainPages is the window's column of pages, under the title bar or, with
// the navigation rail (rail), beside it.
func (u *UI) mainPages(p *pal, rail bool) {
	c := ui.Current()
	u.setViewPage(c, ui.Untrack(u.page.Get))
	ui.Watch(u.page.Get, func(pg, _ string) { u.setViewPage(c, pg) })
	// Beside the rail or over it, a page ends above what the skin sets
	// along the bottom, as a phone's does on its tabs.
	foot := style.Padding(func() style.Edges {
		if rail {
			return style.Edges{Bottom: railFoot(p)}
		}
		return style.Edges{}
	})
	ui.Column().Key("main").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Height(style.Fill),
		// Over the rail along the bottom, the width is the window's and the
		// height what the rail leaves.
		style.When(func() bool { return rail && railUnderNow() }, style.Width(style.Fill), style.Height(style.Auto))).Children(func() {
		if !rail {
			u.titleBar(p)
		}
		// Pages switch at once: a tab is a place, not a story. Keep desktop
		// tabs alive lazily once visited so switching between them does not
		// destroy and rebuild the page tree.
		ui.Box().Style(style.Grow(1)).Children(func() {
			tab := func(pg string, body func()) {
				seen := ui.NewSignal(ui.Untrack(func() bool { return u.onPage(pg) }))
				ui.Watch(func() bool { return u.onPage(pg) }, func(on, _ bool) {
					if on && !seen.Peek() {
						seen.Set(true)
					}
				})
				ui.Show(seen.Get, func() {
					ui.Column().Key(pg).
						Hidden(func() bool { return !u.onPage(pg) }).
						Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), foot).
						Children(body)
				})
			}
			tab("home", func() { u.homePage(p) })
			tab("activity", func() { u.activityPage(p) })
			tab("providers", func() { u.providersPage(p) })
			tab("routes", func() { u.routesPage(p) })
			// Only Android's, as wide as a tablet: there the settings are a
			// page of the window (openSettings).
			ui.Show(func() bool { return u.onPage("settings") }, func() {
				ui.Column().Key("settings").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), foot).Children(func() {
					u.settingsPage(p)
				})
			})
		})
	})
}

// hideWindow puts the main window away: bowel stays in the tray.
func (u *UI) hideWindow() {
	u.closes++
	if u.win != nil {
		u.win.Hide()
	}
}

// closeWin closes a settings or What's new window, if it is open.
func (u *UI) closeWin(w *atomic.Pointer[mygo.Window]) {
	u.closes++
	if win := w.Load(); win != nil {
		win.Close()
	}
}

// escAway declares Escape as a window's way out for as long as the
// component calling it lasts: away runs on a press, not on the repeats of
// one held down, which would carry a step back on through the window it
// was in.
func escAway(away func()) {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !c.ShortcutRepeated() {
			away()
		}
	})
}

// titleBarHeight is how tall titleBar is; the pages have the rest of the
// window. It follows the title bar where it is read in a binding.
func titleBarHeight() float32 { return max(ui.Current().TitleBar().Get().Height, 50) }

// stateName is a state in the interface's language.
func stateName(s State) string {
	switch s {
	case StateOK:
		return i18n.T("正常", "OK")
	case StateDegraded:
		return i18n.T("部分可用", "Partly working")
	case StateError:
		return i18n.T("异常", "Error")
	}
	return i18n.T("未接管", "Off")
}

// stateWord is the light's word: for a partly working state, what is wrong
// (Issue.Short), since 部分可用 alone doesn't say.
func stateWord(s State, is *Issue) string {
	if s == StateDegraded && is != nil && is.Short != "" {
		return is.Short
	}
	return stateName(s)
}

func (u *UI) stateColor(p *pal) style.Color {
	switch u.snap.Get().State {
	case StateOK:
		return p.good
	case StateDegraded:
		return p.warn
	case StateError:
		return p.signal
	}
	return p.faint
}

// stateItem is one thing the light's popover lists: an issue the app
// judged, or the update. Each says what it is and has its own actions.
type stateItem struct {
	key   string
	level string // error, warn, info: its dot
	// short is what the pill says when the item heads the list.
	short  string
	text   string
	detail string
	issue  *Issue      // its actions are issueButtons'
	up     *updateLine // its actions are the update's
}

// stateItems are the issues, most important first, then the update.
func (u *UI) stateItems() []stateItem {
	var out []stateItem
	if u.snap.Get().State != StateOff {
		for i, is := range append([]*Issue{u.snap.Get().Issue}, u.snap.Get().More...) {
			if is == nil {
				continue
			}
			lv := "warn"
			if is.Level == "error" {
				lv = "error"
			}
			out = append(out, stateItem{key: fmt.Sprint("issue-", i), level: lv, short: is.Text, text: is.Text, detail: is.Detail, issue: is})
		}
	}
	if l := u.updateLine(); l != nil {
		lv := "info"
		if l.dot == "signal" {
			lv = "error"
		}
		out = append(out, stateItem{key: "update", level: lv, short: l.short, text: l.text, detail: l.detail, up: l})
	}
	return out
}

// updating is the update running after its button was pressed: the pill
// shows its progress in place of anything else.
func (u *UI) updating() (*updateLine, bool) {
	up := u.snap.Get().Update
	if up == nil || (up.Status != updateDownloading && up.Status != updateRestarting) {
		return nil, false
	}
	return u.updateLine(), true
}

// pillText is what the pill says while updating.
func pillProgress(up *UpdateView) string {
	switch {
	case up.Status == updateRestarting:
		return i18n.T("正在重启…", "Restarting…")
	case up.Percent >= 100:
		return i18n.T("正在安装…", "Installing…")
	}
	return fmt.Sprintf(i18n.T("正在更新 %d%%", "Updating %d%%"), up.Percent)
}

// firstAction is the label of the item's first action, which the pill
// names after the item.
func (it stateItem) firstAction() string {
	if it.issue != nil {
		return it.issue.Label
	}
	if it.up != nil && len(it.up.actions) > 0 {
		return it.up.actions[0].label
	}
	return ""
}

func (it stateItem) dotColor(p *pal) style.Color {
	switch it.level {
	case "error":
		return p.signal
	case "info":
		return p.accent
	}
	return p.warn
}

// calmLine is how things stand when nothing is wrong: how many exits the
// route groups go out by, their average delay, and the connections open.
func (u *UI) calmLine() string {
	seen := map[string]bool{}
	sum, tested := 0, 0
	for _, r := range u.snap.Get().Routes {
		if r.Direct || r.Node == "" || seen[r.Node] {
			continue
		}
		seen[r.Node] = true
		if n, ok := u.node(r.Node); ok {
			if n = n.On(r.ID); n.Tested && n.Delay > 0 {
				sum += n.Delay
				tested++
			}
		}
	}
	avg := "—"
	if tested > 0 {
		avg = fmt.Sprint(sum / tested)
	}
	return fmt.Sprintf(i18n.T("%d 个出口 · 平均 %s ms · %d 个连接", "%d exits · %s ms on average · %d connections"), len(seen), avg, u.tick.Get().Active)
}

func (u *UI) providerWarn() bool {
	for _, pv := range u.snap.Get().Providers {
		if pv.Warn != "" || pv.Error != "" {
			return true
		}
	}
	return false
}

func (u *UI) issueAction(action string) {
	u.stateOpen.Set(false)
	switch action {
	case "retake":
		u.do(u.app.retake)
	case "tun-update":
		u.do(u.app.updateTun)
	case "take-dns":
		u.do(u.app.takeDNSNow)
	case authorizeNet:
		u.do(u.app.authorizeNetsetup)
	case "activity":
		// An issue's details are in the core's log.
		u.act.showLogs()
		u.page.Set("activity")
	case "providers":
		u.page.Set("providers")
	default:
		if id, ok := strings.CutPrefix(action, "fix:"); ok {
			u.fixRoute(id)
		}
		u.openSite(action)
	}
}

// openSite opens the website a "site:<url>" action names, and says whether
// action was one. The URL came from a subscription, so it is checked again
// here, where it is handed to the system.
func (u *UI) openSite(action string) bool {
	s, ok := strings.CutPrefix(action, "site:")
	if !ok {
		return false
	}
	if s = provider.SiteURL(s); s != "" {
		u.do(func() error { return openURL(s) })
	}
	return true
}

// projectURL is bowel's repository: its source, issues and releases.
const projectURL = "https://github.com/21stware/bowel"

// docsURL is the user guide at bowel.dev: the Chinese one for either
// Chinese, the English one otherwise.
func docsURL() string {
	if strings.HasPrefix(i18n.Lang(), "zh") {
		return "https://bowel.dev/docs/"
	}
	return "https://bowel.dev/en/docs/"
}

// openWeb is openURL, which tests swap out so as not to open a browser.
var openWeb = openURL

// browse opens one of bowel's own websites in the default browser.
func (u *UI) browse(url string) { u.do(func() error { return openWeb(url) }) }

// fixRoute opens where a broken group's strategy can be changed: the
// node drawer, or, where there is none or 路由组 shows, the group on its
// strategy there.
func (u *UI) fixRoute(id string) {
	if u.page.Peek() != "routes" {
		u.home.dtab.Set("")
		u.openExit(id)
		return
	}
	u.openRoutes(id, "")
	u.home.dtab.Set("")
}

// ---- Shared parts ----

// kicker is the small spaced label above a section.
func kicker(p *pal, s string) ui.Element {
	return p.word(s).Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackKicker), style.TextColor(p.mute))
}

// pageHead is the head of a list page (活动, 提供商): kicker, big count
// and a muted line beside it, with the page's own controls on the right.
// One function, so switching between the pages doesn't shift the head.
// morph animates the count as it changes; leave it off for counts that
// tick every second.
func pageHead(p *pal, kick, title, sub string, morph bool, right func()) {
	ui.Row().Style(style.Gap(18), style.Padding(18, 26, 12, 26), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Gap(4), style.Grow(1)).Children(func() {
			kicker(p, kick)
			ui.Row().Style(style.Gap(12), style.Align(style.Baseline)).Children(func() {
				t := disp(ui.Text(title), p).Style(style.FontSize(textDisplay), style.FontWeight(600), style.LetterSpacing(trackBig), style.TextColor(p.ink), style.NoWrap(true))
				if morph {
					t.ContentTransition(morphText)
				}
				ui.Text(sub).Style(style.FontSize(textBody), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true))
			})
		})
		if right != nil {
			right()
		}
	})
}

// shimmer makes a text show that what it names is being applied: a band
// of ink passes over it, as the prototype's .shimmer, for as long as the
// component lasts. Off, e is as it was.
func shimmer(e ui.Element, on bool, p *pal) ui.Element {
	if !on {
		return e
	}
	t := ui.Loop(1100*time.Millisecond, ui.Linear)
	dim := style.RGBA(0, 0, 0, .35)
	ui.Effect(func() {
		at := t.Get()
		e.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: dim, At: 0},
			{Color: dim, At: max(0, at-.25)},
			{Color: style.RGBA(0, 0, 0, 1), At: at},
			{Color: dim, At: min(1, at+.25)},
			{Color: dim, At: 1},
		}}})
	})
	return e.Style(style.TextColor(p.ink))
}

// pill is a dialog's or a card's own button, ctlM tall: the accent, or
// the hairline of every other button; with the skin's adornments.
func pill(p *pal, label string, primary bool) ui.Element {
	k := ctlPlain
	if primary {
		k = ctlPrimary
	}
	b := ui.ButtonBase().Label(label)
	col := ctlFrame(b, p, k, ctlM)
	if (p.caps || p.mono()) && latin(label) {
		// Capitals are wider, and so is a monospace: closer, the three
		// under the exit's name stay inside their cell.
		b.Style(style.Padding(0, 10))
	}
	return b.Children(func() {
		adorn(p, "round-button", p.r(ctlR))
		if primary {
			adorn(p, "primary-button", p.r(ctlR))
		}
		ctlWord(p, label, col, 600)
	})
}

// btn is a small outlined button, ctlS tall (ui_controls.go).
func btn(p *pal, label string) ui.Element {
	if optTV { // a TV's settings (ui_tv_settings.go): large enough for a room
		b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Height(48), style.Padding(0, 20), style.Align(style.Center), style.Radius(radiusPill), style.BorderWidth(1), style.BorderColor(p.hair)).Label(label)
		tvFocusRoom(b, p)
		return b.Children(func() {
			p.word(label).Style(style.FontSize(optTVScale.value), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
		})
	}
	return button(p, label, ctlPlain, ctlS)
}

// chevron is the mark of something that opens: a small drawn V, pointing
// down while it is shut and up while it is open. Both are the one shape
// mirrored, so they are the same size in the same place; the font's two
// small triangles are not (the up one is drawn smaller).
func chevron[V bool | func() bool](col style.Color, up V) ui.Element {
	get := boolOf(up)
	e := ui.Box().Style(style.Width(chevronW), style.Height(chevronH), style.NoShrink(true)).AccessHidden(true)
	if _, follows := any(up).(func() bool); follows {
		repaintOn(e, get)
	}
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		tip, ends := r.Y+r.H-chevronInset, r.Y+chevronInset
		if ui.Untrack(get) {
			tip, ends = ends, tip
		}
		var path ui.Path
		path.MoveTo(r.X+chevronInset, ends).LineTo(r.X+r.W/2, tip).LineTo(r.X+r.W-chevronInset, ends).Cap(ui.RoundCap)
		pt.StrokePath(&path, 1.3, col)
	})
}

// The chevron's box, and how far its stroke stays inside it so that the
// round ends are not cut off.
const (
	chevronW     = 9
	chevronH     = 6
	chevronInset = 1
)

// btnChevron is btn with a chevron after its label: a button that opens
// (down) or closes (up) what is under it.
func btnChevron(p *pal, label string, up bool) ui.Element {
	return selectBtn(p, label, ctlS, up)
}

// iconBtn is a bare glyph button (‹, ×) with a 32pt target, filled while
// it is pressed. Callers pull it
// into place with negative margins where the glyph has to line up.
func iconBtn(p *pal, glyph string, size float32, label string) ui.Element {
	b := ui.ButtonBase().Group().Style(style.Width(ctlM), style.Height(ctlM), style.NoShrink(true), style.Radius(p.r(ctlR+1)), style.Justify(style.Center), style.Align(style.Center),
		style.Pressed(style.Background(p.hair))).
		Label(label).Tooltip(label + " · Esc")
	touchPad(b, ctlM, ctlM)
	return b.Children(func() {
		ui.Text(glyph).Style(style.FontSize(size), style.TextColor(p.mute), style.GroupPressed(style.TextColor(p.ink)))
	})
}

// swatch is a route's color mark.
func swatch(col style.Color, size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(radiusMark), style.Background(col))
}

// ---- Formatting ----

func fmtBytes(b int64) string {
	v := float64(b)
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%d B", b)
	case v < 10:
		return fmt.Sprintf("%.2f %s", v, units[i])
	case v < 100:
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.0f %s", v, units[i])
}

func fmtRate(b int64) string { return fmtBytes(b) + "/s" }

// splitRate is "1.31" and "MB/s", for a large number beside a small unit.
func splitRate(b int64) (string, string) {
	s := fmtBytes(b)
	v, unit, _ := strings.Cut(s, " ")
	return v, unit + "/s"
}

// toggle is a switch, 36×20 as the toolkit's, and on a phone 51×31 as the
// phone's switch rows (phoneSwitchMark), a thumb's; bigToggle is the one
// that takes over, beside the big word for the state, 44×26.
func toggle(p *pal, on *ui.Signal[bool]) ui.Element {
	if ui.Untrack(onPhone) {
		return switchOf(p, on, phoneSwitchW, phoneSwitchH)
	}
	if onPad() {
		return switchOf(p, on, phoneSwitchW, phoneSwitchH)
	}
	if optTV { // a TV's settings: larger, and still ringed by the remote's focus
		return switchOf(p, on, 48, 28)
	}
	return switchOf(p, on, 36, 20)
}

func bigToggle(p *pal, on *ui.Signal[bool]) ui.Element { return switchOf(p, on, 44, 26) }

// switchOf is a switch w×h DIPs: a pill whose white knob slides to the
// end on a fill of the theme color, as the toolkit's; or, in a skin with
// a terminal's manners, a square box whose square knob takes the theme
// color when on. Off, the pill is the ink at 2:1 on the paper, in every
// skin: the toolkit's off is its hairline's color, which a pale skin draws
// so faint that the white knob all but vanishes into the paper.
func switchOf(p *pal, on *ui.Signal[bool], w, h float32) ui.Element {
	sw := ui.SwitchBase(on).Style(style.Width(w), style.Height(h))
	knob := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 1
		}
		return 0
	}, motionColor)
	return switchFace(touchPad(sw, w, h), p, knob.Get, false)
}

// switchFace draws a switch on e, its knob at pos (0 off, 1 on), which it
// follows: the look of switchOf, which the phone's switch rows share
// (phoneSwitchMark). A dim switch (one that cannot be changed) draws in
// the hairlines.
func switchFace(e ui.Element, p *pal, pos func() float32, dim bool) ui.Element {
	ui.Effect(func() {
		pos()
		e.Repaint()
	})
	if p.draws("switch-track") && p.draws("switch-knob") {
		if dim {
			e.Style(style.Opacity(.45))
		}
		return e.Draw(func(pt *ui.Painter, r ui.Rect) {
			at := ui.Untrack(pos)
			drawFace(pt, r, p, "switch-track", at > .5, "")
			drawFace(pt, ui.Rect{X: r.X + at*(r.W-r.H), Y: r.Y, W: r.H, H: r.H}, p, "switch-knob", at > .5, "")
		})
	}
	if p.console {
		e.Style(style.BorderWidth(1), style.BorderColor(func() style.Color {
			if pos() > .5 && !dim {
				return p.accentLine
			}
			return p.hair
		}))
		on := p.accent
		if dim {
			on = p.hair
		}
		return e.Draw(func(pt *ui.Painter, r ui.Rect) {
			at := ui.Untrack(pos)
			in := r.H / 5
			d := r.H - 2*in
			pt.Fill(ui.Rect{X: r.X + in + at*(r.W-d-2*in), Y: r.Y + in, W: d, H: d}, p.mute.Mix(on, at), 0)
		})
	}
	off, on := toContrast(p.ink, p.paper, 2).Over(p.paper), p.accent
	if dim {
		off, on = p.hair2, p.hair
	}
	e.Style(style.Radius(radiusPill), style.Background(func() style.Color { return off.Mix(on, pos()) }))
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		at := ui.Untrack(pos)
		in := float32(2)
		d := r.H - 2*in
		knob := ui.Rect{X: r.X + in + at*(r.W-r.H), Y: r.Y + in, W: d, H: d}
		pt.Fill(knob, style.RGB(255, 255, 255), d/2)
	})
}

// failTag is a status word for a failure, 失败 or 超时, as a skin with a
// terminal's manners says it: on a solid block of the signal color. Where
// the theme color is a red too, the word alone in red reads as one more
// thing chosen. The other skins keep the word in the signal color.
func failTag(p *pal, text string, size float32) ui.Element {
	on := p.paper
	if w := style.Hex("#ffffff"); contrast(w, p.signal) > contrast(on, p.signal) {
		on = w
	}
	e := ui.Row().Style(style.Padding(1, 5), style.NoShrink(true), style.Background(p.signal))
	e.Children(func() {
		p.word(text).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(on), style.NoWrap(true))
	})
	return e
}

// failedDelay is a delay whose test failed, in words: p's failTag where
// it says so, else the word in the signal's color, never a "0 ms".
func failedDelay(p *pal, n NodeView, size float32) ui.Element {
	if p.timedOut(n.Delay, n.Tested) {
		return failTag(p, fmtDelay(n), size)
	}
	return p.word(fmtDelay(n)).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(p.signal), style.NoWrap(true))
}

// timedOut says whether a delay is one p says in a failTag: tested, and
// nothing came back.
func (p *pal) timedOut(ms int, tested bool) bool { return p.console && tested && ms <= 0 }

func fmtDelay(n NodeView) string { return fmtTest(n.Delay, n.Tested, n.Refused) }

func fmtSite(s SiteDelay) string { return fmtTest(s.Delay, s.Tested, s.Refused) }

func fmtMs(ms int, tested bool) string { return fmtTest(ms, tested, false) }

// fmtTest is a test's result in words: its delay, or how it failed.
func fmtTest(ms int, tested, refused bool) string {
	switch {
	case !tested:
		return "—"
	case ms <= 0:
		return failWord(refused)
	}
	return fmt.Sprintf("%d ms", ms)
}

// failWord is what a failed test is called: refused when the site answered
// and turned the node away, a timeout when nothing answered.
func failWord(refused bool) string {
	if refused {
		return i18n.T("被拒绝", "Refused")
	}
	return i18n.T("超时", "Timeout")
}

// delayColor is a node's delay: green up to 200 ms, yellow up to 500, red
// beyond that or when the test failed. Cross-border routes answer in the
// 100–250 ms range as a rule, so a lower green left nearly every working
// node looking like a problem; the CLI's table has always used these two
// numbers (internal/cli/render.go, delayCell).
func delayColor(p *pal, ms int, tested bool) style.Color {
	switch {
	case !tested:
		return p.mute
	case ms <= 0:
		return p.signal
	case ms < 200:
		return p.good
	case ms < 500:
		return p.warn
	}
	return p.signal
}

// siteColor is delayColor for a whole request to a site, which takes
// longer than the small test URL.
func siteColor(p *pal, ms int, tested bool) style.Color {
	switch {
	case !tested:
		return p.mute
	case ms <= 0:
		return p.signal
	case ms < 400:
		return p.good
	case ms < 900:
		return p.warn
	}
	return p.signal
}

// uiNow is the wall clock for the times the interface shows relative to
// now ("3 min ago", "expires today"); a cover render pins it (skin_cli.go).
var uiNow = time.Now

// agoTick goes up twice a minute while a window shows (keepAgo): a
// binding that says how long ago something was reads it (agoNow), and
// goes on counting on a page left open.
var agoTick = ui.NewSignal(0)

// agoNow is ago, worked out again as time passes where a binding reads it.
func agoNow(t time.Time) string {
	agoTick.Get()
	return ago(t)
}

// keepAgo has agoTick go up while the component calling it lasts.
func keepAgo() {
	c := ui.Current()
	var cancel func()
	var tick func()
	tick = func() {
		agoTick.Set(agoTick.Peek() + 1)
		cancel = c.After(30*time.Second, tick)
	}
	cancel = c.After(30*time.Second, tick)
	ui.OnCleanup(func() { cancel() })
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := uiNow().Sub(t)
	switch {
	case d < time.Minute:
		return i18n.T("刚刚", "Just now")
	case d < time.Hour:
		return fmt.Sprintf(i18n.T("%d 分钟前", "%d min ago"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(i18n.T("%d 小时前", "%d h ago"), int(d.Hours()))
	}
	return fmt.Sprintf(i18n.T("%d 天前", "%d d ago"), int(d.Hours()/24))
}

// ---- Lookups ----

func (u *UI) node(name string) (NodeView, bool) {
	for _, n := range u.snap.Get().Nodes {
		if n.Name == name {
			return n, true
		}
	}
	return NodeView{}, false
}

func (u *UI) route(id string) RouteView { return u.snap.Get().route(id) }

// route is group id as s shows it, or the zero RouteView.
func (s Snapshot) route(id string) RouteView {
	for _, r := range s.Routes {
		if r.ID == id {
			return r
		}
	}
	return RouteView{}
}

func (u *UI) providerName(id string) string {
	for _, pv := range u.snap.Get().Providers {
		if pv.ID == id {
			return pv.Name
		}
	}
	return ""
}

// trafficSeen says whether bowel has traffic to show: a connection now, a
// recent event, a connection the Log page still lists, or bytes in the
// history the graph draws. It does not ask whether bowel has taken over:
// an application pointed at the mixed port passes traffic either way.
func (u *UI) trafficSeen() bool {
	return u.tick.Get().Active > 0 || len(u.tick.Get().Events) > 0 || len(u.act.conns.Get()) > 0 || u.home.moved()
}

// active says whether a route carries traffic in the current mode.
func (u *UI) active(id string) bool {
	return u.snap.Get().Takeover.On && u.inMode(id)
}

// inMode says whether the mode lets route id carry traffic, taken over or
// not: the lists dim only the groups the mode leaves out, so that they
// stay readable, and can be set up, before anything is taken over.
func (u *UI) inMode(id string) bool {
	switch u.snap.Get().Mode {
	case "global", "direct":
		if u.route(id).Locked { // its own node, in every mode
			return true
		}
	}
	switch u.snap.Get().Mode {
	case "global":
		return id == "default"
	case "direct":
		return id == "direct"
	}
	return true
}

// nodeFlag is the flag emoji of where n is, "" while that is not known.
func nodeFlag(n NodeView) string {
	if n.Where.Place != nil {
		return n.Where.Place.Flag
	}
	return ""
}

// flagged lays out n's flag before its name, a round badge sized to the
// name's text (size) sitting on its baseline, as a small picture in a line
// of text does.
func flagged(p *pal, n NodeView, size float32, name func()) ui.Element {
	return ui.Row().Style(style.Gap(round(size*.34)), style.Align(style.Baseline)).Children(func() {
		flagBadge(p, nodeFlag(n), round(size*.8))
		name()
	})
}

// flagBadge is the round flag of a place (its flag emoji) d DIPs across,
// drawn from assets/flags, with a hairline so that white flags show on
// paper. No flag is a dashed ring: the place isn't known. A country with
// no picture shows its letters on a plain disc.
func flagBadge(p *pal, flag string, d float32) ui.Element {
	cc := countryCode(flag)
	pic := flagSVG(cc)
	return ui.Box().Style(style.Width(d), style.Height(d), style.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		rad := r.W / 2
		switch {
		case flag == "":
			var ring ui.Path
			ring.Circle(r.X+rad, r.Y+rad, rad-.5).Dash(0, 2, 2)
			pt.StrokePath(&ring, 1, p.faint)
			return
		case pic != nil:
			pt.Image(pic, r, ui.Contain)
		default:
			pt.Fill(r, p.hair2, rad)
			span := ui.Span{Text: cc, Style: style.Of(style.FontSize(d*.4), style.FontWeight(600), style.TextColor(p.ink2))}
			l := pt.ShapeText(cc, span.Style, 0)
			tw, th := l.Width, l.Height
			pt.RichText(r.X+(r.W-tw)/2, r.Y+(r.H-th)/2, 0, span)
		}
		pt.Border(r, p.ink.Alpha(.12), .75, rad)
	})
}

//go:embed assets/flags/*.svg
var flagFiles embed.FS

var flagSVGs sync.Map // country code → *ui.SVG, nil when there is none

// flagSVG is the round flag of country cc ("HK"), parsed once; nil when
// assets/flags has none.
func flagSVG(cc string) *ui.SVG {
	if v, ok := flagSVGs.Load(cc); ok {
		return v.(*ui.SVG)
	}
	var s *ui.SVG
	if b, err := flagFiles.ReadFile("assets/flags/" + strings.ToLower(cc) + ".svg"); err == nil {
		s, _ = ui.ParseSVG(b)
	}
	flagSVGs.Store(cc, s)
	return s
}

// countryCode is the letters of a flag emoji, "HK" of 🇭🇰.
func countryCode(flag string) string {
	var b []rune
	for _, r := range flag {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			b = append(b, 'A'+r-0x1F1E6)
		}
	}
	return string(b)
}

func round(v float32) float32 { return float32(math.Round(float64(v))) }

func placeName(n NodeView) string {
	if n.Where.Place != nil {
		return geo.Display(n.Where.Place.City)
	}
	if n.Where.Source == "locating" {
		return i18n.T("定位中", "Locating")
	}
	return i18n.T("位置未知", "Unknown location")
}

// exitNet is a measured exit's IP and the network it belongs to, e.g.
// "203.0.113.7 · AS13335 Cloudflare, Inc."; "" until there is an IP.
func exitNet(l Located) string {
	if l.IP == "" {
		return ""
	}
	s := l.IP
	if l.ASN != 0 {
		s += fmt.Sprintf(" · AS%d", l.ASN)
		if l.Org != "" {
			s += " " + l.Org
		}
	}
	return s
}

// locTag is the small label saying how a place is known.
func locTag(p *pal, src string) {
	text, col := i18n.T("未知", "Unknown"), p.warn
	switch src {
	case "probe":
		text, col = i18n.T("实测", "Measured"), p.mute
	case "name":
		text, col = i18n.T("按名称", "By name"), p.mute
	case "locating":
		text, col = i18n.T("定位中", "Locating"), p.warn
	}
	tag(p, text, col)
}

// tag is a small label in col: tinted with it, or as the skin's tags
// are, a solid block of it or a hairline box.
func tag(p *pal, text string, col style.Color) ui.Element {
	// A tag never breaks: squeezed, its letters would stack one a line.
	b := ui.Box().Style(style.Padding(1, 6), style.Radius(p.r(radiusTag)), style.NoShrink(true))
	fg := col
	switch p.tags {
	case "solid":
		b.Style(style.Background(col))
		if fg = p.paper; contrast(p.ink, col) > contrast(fg, col) {
			fg = p.ink
		}
	case "outline":
		b.Style(style.BorderWidth(1), style.BorderColor(col.Alpha(.6)))
	default:
		b.Style(style.Background(col.Alpha(.12)))
	}
	b.Children(func() {
		p.word(text).Style(style.FontSize(textLabel), style.FontWeight(600), style.TextColor(fg), style.NoWrap(true))
	})
	return b
}

// cap is s as p's short labels say it: in capitals, where the skin sets
// them and every letter of s is Latin. 代理, ログ and 香港 03 have no
// capitals, and a label half in them reads worse than one left alone.
// It is for labels only: a name or a sentence is not passed through it.
func (p *pal) cap(s string) string {
	if !p.caps || !latin(s) {
		return s
	}
	return strings.ToUpper(s)
}

// latin says whether every letter of s is a Latin one.
func latin(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return false
		}
	}
	return true
}

// word is s, a short label, as p draws its labels: in their face, and in
// capitals where the skin sets them. Capitals are how it is drawn, not
// what it is called: assistive technology gets it as written.
func (p *pal) word(s string) ui.Element {
	e := p.lab(ui.Text(p.cap(s)))
	if p.cap(s) != s {
		e.Label(s)
	}
	return e
}

// wordOf is word for text that changes: get, followed.
func (p *pal) wordOf(get func() string) ui.Element {
	e := p.lab(ui.Text(func() string { return p.cap(get()) }))
	if p.caps {
		e.Label(get)
	}
	return e
}

// lab sets e, a short label, in p's label face, spaced a little where it
// is in capitals. Set a letter spacing of the label's own after it.
func (p *pal) lab(e ui.Element) ui.Element {
	if p.label != "" {
		e.Style(style.Font(p.label))
	}
	if p.caps {
		e.Style(style.LetterSpacing(trackLabel))
	}
	return e
}

// labelFace is the face of p's short labels, for what is painted, not laid
// out.
func (p *pal) labelFace() string {
	if p.label != "" {
		return p.label
	}
	return p.font
}

// brackets says whether p marks what is chosen with a box of brackets,
// in place of a fill or a ring.
func (p *pal) brackets() bool { return p.pick == "bracket" }

var _ = math.Pi
