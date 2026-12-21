package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"runtime"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// The menu bar (L0 of docs/product-ia.md): a template icon, bright when
// Moho has taken over and faint when it has not; nothing beside it, unless
// the user asks for the rates there (Settings.TraySpeed): then they stand
// beside the icon as text, where the platform has text beside an icon
// (macOS, and the Linux panels that show an indicator's label), and in the
// icon's tooltip on Windows, which has none. On macOS they can stand on two
// lines instead (Settings.TraySpeedTwoLines), drawn in the icon
// (tray_rates.go). A click opens the panel
// (ui_panel.go) under the icon; a right click, or a Control-click, the
// menu, which takes over, switches the node and the mode without opening
// the window; a double click the window, as many Windows apps do.

// traySpeedEvery is how often the rates beside the icon are read while
// nothing else shows them.
const traySpeedEvery = 2 * time.Second

func (a *App) setupTray() {
	// MonospacedTitle: the rates beside the icon are always as many
	// characters (trayText), and only in a monospaced font are a "K", an
	// "M" and a "." as wide as each other (#175).
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "moho", Icon: trayIcon(false, trayWhite(runtime.GOOS, taskbarLight())), IconIsTemplate: true, MonospacedTitle: true, ToolTip: trayName})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.mu.Lock()
	a.tray = tray
	a.mu.Unlock()
	if runtime.GOOS == "linux" {
		// AppIndicator shows the menu itself: it stays set, and
		// refreshTray keeps it current. A left click is the icon's
		// activation, which opens the window, as there is no panel here;
		// without a listener the host gets UnknownMethod (#112). GNOME's
		// AppIndicator extension then opens the menu on a single click
		// only after the double click time, and activates on a double one.
		tray.SetMenu(a.trayMenu(a.snapshot()))
		tray.OnClick(a.showWindow)
	} else {
		// No menu set, so that clicks reach OnClick; the menu is set for
		// its popup only.
		// A double click opens the window, as many Windows apps do. Its
		// first click has opened the panel already: waiting the double
		// click time before opening it would make every click that late.
		var clicks trayClicks
		tray.OnClick(func() {
			if !clicks.double(time.Now(), doubleClickTime()) {
				a.togglePanel()
				return
			}
			if u := a.uiRef(); u != nil {
				u.panelClose()
			}
			a.showWindow()
		})
		tray.OnRightClick(func() {
			if u := a.uiRef(); u != nil {
				u.panelClose()
			}
			tray.SetMenu(a.trayMenu(a.snapshot()))
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
	}
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	a.refreshTray(a.snapshot())
}

// togglePanel opens the panel under the icon, or closes it. On the main
// thread, as tray callbacks run.
func (a *App) togglePanel() {
	a.mu.Lock()
	tray := a.tray
	a.mu.Unlock()
	u := a.interfaceUp() // the panel reads the interface's state: its window stays hidden
	if tray == nil || u == nil {
		a.showWindow()
		return
	}
	if fl := u.panel.win.Load(); fl != nil {
		fl.Close()
		return
	}
	fl := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:         tray,
		Placement:    mygo.PlacementBottom,
		Gap:          4,
		Width:        panelWidth,
		Height:       480,
		FitContent:   true,
		MinWidth:     panelWidth,
		MaxWidth:     panelWidth,
		MaxHeight:    820,
		Focusable:    true, // a click elsewhere closes it
		Shadow:       true,
		CornerRadius: 12,
		Content:      ui.View(u.panelView),
	})
	u.panel.win.Store(fl)
	if u.app != nil {
		u.app.mon.Wake() // the panel shows rates: at once, and every second
	}
	fl.OnClosed(func() { u.panel.win.CompareAndSwap(fl, nil) })
}

// trayOn is the icon last drawn: bright (taken over) or faint; and the
// text last set beside it and in its tooltip.
var trayOn = struct {
	sync.Mutex
	set, on    bool
	white      bool      // the ink it was drawn in
	lines      [2]string // the rates drawn in it (trayLines), if any
	title, tip string
	// nodes: the Linux menu last set offers the nodes.
	nodes bool
}{tip: trayName}

// trayName is the tooltip when it tells no rates.
const trayName = "Bowel"

func (a *App) refreshTray(s Snapshot) {
	a.mu.Lock()
	tray := a.tray
	a.mu.Unlock()
	if tray == nil {
		return
	}
	_, _, lines := a.trayRates()
	trayDraw(tray, s.Takeover.On, trayWhite(runtime.GOOS, taskbarLight()), lines)
	if runtime.GOOS == "linux" {
		a.setTrayMenu(tray, s)
	}
	a.traySpeed(tray)
	// The window's Update set the snapshot; the redraw queues after it.
	if u := a.uiRef(); u != nil {
		u.panelRedraw()
	}
}

// trayTick redraws the open panel's speeds, and those beside the icon if
// the user has them there.
func (a *App) trayTick() {
	a.mu.Lock()
	tray := a.tray
	a.mu.Unlock()
	if tray != nil {
		a.traySpeed(tray)
		// The taskbar follows the Windows mode, which the user can switch
		// while bowel runs: redraw the icon in the ink it now needs.
		if runtime.GOOS == "windows" {
			trayOn.Lock()
			on, set, lines := trayOn.on, trayOn.set, trayOn.lines
			trayOn.Unlock()
			if set {
				trayDraw(tray, on, trayWhite(runtime.GOOS, taskbarLight()), lines)
			}
		}
		// The Linux menu is built from the snapshot, which traffic does not
		// change: rebuild it when traffic through the port comes or goes
		// while not taken over, as that is what offers the nodes.
		if runtime.GOOS == "linux" {
			s := a.snapshot()
			trayOn.Lock()
			stale := trayOn.nodes != trayNodes(s.Takeover.On, a.tick())
			trayOn.Unlock()
			if stale {
				a.setTrayMenu(tray, s)
			}
		}
	}
	if u := a.uiRef(); u != nil {
		u.panelRedraw()
	}
}

// setTrayMenu sets the Linux menu for s, and notes whether it offers the
// nodes.
func (a *App) setTrayMenu(tray *mygo.Tray, s Snapshot) {
	trayOn.Lock()
	trayOn.nodes = trayNodes(s.Takeover.On, a.tick())
	trayOn.Unlock()
	tray.SetMenu(a.trayMenu(s))
}

// trayRates is what tells the rates now: the text beside the icon, the
// tooltip, and the two lines drawn in the icon in place of that text.
func (a *App) trayRates() (title, tip string, lines [2]string) {
	st := a.settings.Get()
	t := a.tick()
	show := st.TraySpeed && (a.takeoverOn(st) || trafficNow(t))
	title, tip = trayText(runtime.GOOS, show, t)
	if lines = trayLines(runtime.GOOS, show && st.TraySpeedTwoLines, t); lines != ([2]string{}) {
		title = ""
	}
	return title, tip, lines
}

// traySpeed sets the rates beside the icon, in it, and in its tooltip, or
// takes them away; the tray hears of it only when they change.
func (a *App) traySpeed(tray *mygo.Tray) {
	title, tip, lines := a.trayRates()
	trayOn.Lock()
	newTitle, newTip := title != trayOn.title, tip != trayOn.tip
	trayOn.title, trayOn.tip = title, tip
	on, white, set := trayOn.on, trayOn.white, trayOn.set
	trayOn.Unlock()
	if set {
		trayDraw(tray, on, white, lines)
	}
	if newTitle {
		tray.SetTitle(title)
	}
	if newTip {
		tray.SetToolTip(tip)
	}
}

// trafficNow says whether t has traffic in it: a connection, or bytes
// moving. Not taken over, the tray tells its rates only then.
func trafficNow(t Tick) bool { return t.Active > 0 || t.Down > 0 || t.Up > 0 }

// trayNodes says whether the tray offers the nodes: taken over, or with
// traffic through the port, which leaves through the node chosen.
func trayNodes(on bool, t Tick) bool { return on || trafficNow(t) }

// trayText is what stands beside the icon and what its tooltip says, on
// the system goos, with the rates shown or not. Windows has no text beside
// a tray icon, so the tooltip tells the rates there. On Linux the tooltip
// is also the indicator's name, which stays.
func trayText(goos string, show bool, t Tick) (title, tip string) {
	tip = trayName
	if !show {
		return "", tip
	}
	if goos == "windows" {
		return "", fmt.Sprintf("%s · ↓ %s  ↑ %s", trayName, fmtRate(t.Down), fmtRate(t.Up))
	}
	return "↓" + padRate(t.Down) + " ↑" + padRate(t.Up), tip
}

// traySpeedStacks says whether the system goos can show the rates on two
// lines: only the macOS menu bar, where they are drawn in the icon
// (trayRatesIcon). Windows tells them in a tooltip, and a Linux panel's
// label is one line of text.
func traySpeedStacks(goos string) bool { return goos == "darwin" }

// trayLines are the rates on two lines, upload over download, each as many
// characters whatever the rate; none where they are not shown, or where
// the system has no two lines (traySpeedStacks).
func trayLines(goos string, show bool, t Tick) [2]string {
	if !show || !traySpeedStacks(goos) {
		return [2]string{}
	}
	return [2]string{"↑" + padRate(t.Up), "↓" + padRate(t.Down)}
}

// padRate is fmtRateShort at a fixed number of characters, filled on the
// left with figure spaces. The tray draws its title in a monospaced font
// (setupTray), so the item keeps its width as the numbers and their units
// change, and its neighbors stay where they are.
func padRate(b int64) string {
	s := fmtRateShort(b)
	for n := utf8.RuneCountInString(s); n < 4; n++ {
		s = "\u2007" + s
	}
	return s
}

// fmtRateShort is a rate in at most four characters, for the menu bar:
// "0B", "512B", "60K", "1.3M", "999M", "2.1G".
func fmtRateShort(b int64) string {
	if b < 1000 {
		return fmt.Sprintf("%dB", max(b, 0))
	}
	v, i := float64(b), -1
	for v >= 1000 && i < 3 {
		v /= 1024
		i++
	}
	if v < 9.95 {
		return fmt.Sprintf("%.1f%c", v, "KMGT"[i])
	}
	return fmt.Sprintf("%.0f%c", v, "KMGT"[i])
}

func (a *App) trayMenu(s Snapshot) *mygo.Menu {
	head := stateWord(s.State, s.Issue)
	if s.Exit != nil && s.Mode != "direct" && s.State != StateOff {
		where := ""
		if p := s.Exit.Where.Place; p != nil {
			where = p.Flag + " "
		}
		head += " · " + where + a.display(s.Exit.Node)
	}
	items := []*mygo.MenuItem{{Label: head, Disabled: true}}
	if s.Issue != nil {
		items = append(items, &mygo.MenuItem{Label: s.Issue.Text, Disabled: true})
	}
	items = append(items,
		&mygo.MenuItem{Label: i18n.T("接管", "Takeover"), Type: mygo.MenuItemCheckbox, Checked: s.Takeover.On, Accelerator: "CmdOrCtrl+T",
			Click: func(it *mygo.MenuItem, _ *mygo.Window) { on := it.Checked; go func() { a.logErr(a.setTakeover(on)) }() }},
		&mygo.MenuItem{Label: i18n.T("系统代理", "System proxy"), Type: mygo.MenuItemCheckbox, Checked: s.Takeover.On && s.Takeover.System.Wanted,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				on := it.Checked
				go func() { a.logErr(a.setSystemProxy(on)) }()
			}},
		&mygo.MenuItem{Label: "TUN", Type: mygo.MenuItemCheckbox, Checked: s.Takeover.On && s.Takeover.Tun.Wanted,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) { on := it.Checked; go func() { a.logErr(a.setTun(on)) }() }},
		mygo.Separator(),
	)

	items = append(items, &mygo.MenuItem{
		Label:    i18n.T("提供商", "Provider"),
		Submenu:  a.providerMenu(s.Providers),
		Disabled: len(s.Providers) == 0,
	})

	// One node list, the default exit's, as the panel has; the window has the routes.
	for _, r := range s.Routes {
		if r.ID != "default" || r.Direct {
			continue
		}
		label := i18n.T("节点", "Node")
		for _, n := range s.Nodes {
			if n.Name == r.Node {
				label = fmt.Sprintf(i18n.T("节点", "Node")+"\t%s%s", flagOf(n), n.Display)
			}
		}
		sub := a.routeMenu(r, s.Nodes)
		if r.Group != "" {
			sub = groupMenu(a, r, s.config())
		}
		items = append(items, &mygo.MenuItem{Label: label, Submenu: sub,
			Disabled: len(s.Nodes) == 0 || !trayNodes(s.Takeover.On, a.tick()) || s.Mode == "direct"})
	}
	items = append(items, mygo.Separator())
	for _, m := range [][2]string{{"rule", i18n.T("规则模式", "Rule mode")}, {"global", i18n.T("全局模式", "Global mode")}, {"direct", i18n.T("直连模式", "Direct mode")}} {
		id := m[0]
		items = append(items, &mygo.MenuItem{Label: m[1], Type: mygo.MenuItemRadio, Checked: s.Mode == id,
			Click: func(*mygo.MenuItem, *mygo.Window) { go func() { a.logErr(a.setMode(id)) }() }})
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: i18n.T("打开 Bowel", "Open Bowel"), Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() }},
		&mygo.MenuItem{Label: i18n.T("设置…", "Settings…"), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) {
			if u := a.interfaceUp(); u != nil {
				u.openSettings()
			}
		}},
		&mygo.MenuItem{Role: mygo.RoleQuit, Label: i18n.T("退出 Bowel", "Quit Bowel")},
	)
	return mygo.NewMenu(items)
}

func (a *App) providerMenu(providers []ProviderView) []*mygo.MenuItem {
	items := make([]*mygo.MenuItem, 0, len(providers))
	for _, p := range providers {
		id := p.ID
		items = append(items, &mygo.MenuItem{
			Label: p.Name, Type: mygo.MenuItemCheckbox, Checked: p.Enabled,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				on := it.Checked
				go func() { a.logErr(a.setProviderEnabled(id, on)) }()
			},
		})
	}
	return items
}

// routeMenu lists automatic and the fastest nodes; the window has the rest.
func (a *App) routeMenu(r RouteView, all []NodeView) []*mygo.MenuItem {
	rid := r.ID
	items := []*mygo.MenuItem{{Label: i18n.T("自动（最快 + 故障转移）", "Auto (fastest + failover)"), Type: mygo.MenuItemRadio, Checked: r.Auto,
		Click: func(*mygo.MenuItem, *mygo.Window) { go func() { a.logErr(a.selectNode(rid, "")) }() }}, mygo.Separator()}
	nodes := make([]NodeView, len(all))
	for i, n := range all {
		nodes[i] = n.On(rid)
	}
	sort.SliceStable(nodes, func(i, j int) bool { return rank(nodes[i]) < rank(nodes[j]) })
	if len(nodes) > 15 {
		nodes = nodes[:15]
	}
	for _, n := range nodes {
		name := n.Name
		d := "—"
		if n.Tested {
			d = failWord(n.Refused)
			if n.Delay > 0 {
				d = fmt.Sprintf("%d ms", n.Delay)
			}
		}
		items = append(items, &mygo.MenuItem{Label: flagOf(n) + n.Display + "\t" + d, Type: mygo.MenuItemRadio, Checked: !r.Auto && r.Node == name,
			Click: func(*mygo.MenuItem, *mygo.Window) { go func() { a.logErr(a.selectNode(rid, name)) }() }})
	}
	if len(all) > 15 {
		items = append(items, mygo.Separator(), &mygo.MenuItem{Label: fmt.Sprintf(i18n.T("全部 %d 个节点…", "All %d nodes…"), len(all)), Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() }})
	}
	return items
}

// groupMenu is the members of the imported group a route is. Only the kind
// the user chooses in can be changed from here.
func groupMenu(a *App, r RouteView, im *ImportedView) []*mygo.MenuItem {
	var items []*mygo.MenuItem
	for _, g := range im.Groups {
		if g.Name != r.Group {
			continue
		}
		if !g.Selectable {
			items = append(items, &mygo.MenuItem{Label: groupKindWord(g.Kind) + i18n.T(" · 由内核自己选择", " · the core chooses by itself"), Disabled: true})
		}
		for _, m := range g.Members {
			group, member := g.Name, m.Name
			item := &mygo.MenuItem{Label: display(member), Type: mygo.MenuItemRadio, Checked: g.Now == member, Disabled: !g.Selectable}
			item.Click = func(*mygo.MenuItem, *mygo.Window) { go func() { a.logErr(a.selectMember(group, member)) }() }
			items = append(items, item)
		}
	}
	return items
}

func rank(n NodeView) int {
	if !n.Tested {
		return 1 << 20
	}
	if n.Delay == 0 {
		return 1 << 21
	}
	return n.Delay
}

func flagOf(n NodeView) string {
	if n.Where.Place != nil && n.Where.Place.Flag != "" && flagDrawn(n.Where.Place.Flag) {
		return n.Where.Place.Flag + " "
	}
	return ""
}

func (a *App) logErr(err error) {
	if err != nil {
		log.Println(err)
		a.refreshTray(a.snapshot()) // undo a checkbox the click toggled
	}
}

// trayDraw sets the icon, if it is not already the one for on in this ink
// with these rates in it; with none, it is the logo alone.
func trayDraw(tray *mygo.Tray, on, white bool, lines [2]string) {
	trayOn.Lock()
	changed := !trayOn.set || trayOn.on != on || trayOn.white != white || trayOn.lines != lines
	trayOn.set, trayOn.on, trayOn.white, trayOn.lines = true, on, white, lines
	trayOn.Unlock()
	if !changed {
		return
	}
	if lines != ([2]string{}) {
		_ = tray.SetIcon(trayRatesIcon(on, white, lines), true)
		return
	}
	_ = tray.SetIcon(trayIcon(on, white), true)
}

// trayWhite is whether the icon is drawn in white ink. macOS takes it as a
// template and recolours it for the menu bar, so it stays black there. A
// StatusNotifierItem host on Linux and the Windows notification area show
// the pixels as they are (#161): GNOME's top bar is dark in light and dark
// themes alike, as are most Linux panels, so white there; Windows follows
// the taskbar's own theme.
func trayWhite(goos string, taskbarLight bool) bool {
	switch goos {
	case "darwin":
		return false
	case "windows":
		return !taskbarLight
	default:
		return true
	}
}

// trayIcon draws the icon, 36×36 px: the logo's squiggle in one ink, black
// or white, full when on and faded when off. That is all it tells.
func trayIcon(on, white bool) []byte {
	const n = 36
	cov := make([]float64, n*n)
	// The squiggle and its stroke span 194 of the logo's 200 units; fill 34 px.
	const scale = 34.0 / (170 + logoWidth)
	const o = 18 - 100*scale
	strokeLogo(logoPoints, cov, n, n, scale, o, o, logoWidth)
	ink := 1.0
	if !on {
		ink = .4
	}
	var rgb uint8
	if white {
		rgb = 255
	}
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if c := cov[y*n+x] * ink; c > 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: rgb, G: rgb, B: rgb, A: uint8(math.Min(1, c) * 255)})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
