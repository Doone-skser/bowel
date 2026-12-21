package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/settings"
)

// asIOS has what follows run as on an iPhone or an iPad: a phone's system,
// and iOS's. What is seeded from the system once (the system proxy, the
// focus a field takes unasked, the settings' rows) is set as there.
func asIOS(t *testing.T) {
	t.Helper()
	mobile, ios, proxy, focus, rows := onMobile, onIOS, noSystemProxy, unaskedFocus, mobileRows
	onMobile, onIOS, noSystemProxy, unaskedFocus, mobileRows = true, true, true, false, true
	t.Cleanup(func() { onMobile, onIOS, noSystemProxy, unaskedFocus, mobileRows = mobile, ios, proxy, focus, rows })
}

// A phone's system is Android or iOS, and no computer's.
func TestMobileOS(t *testing.T) {
	for goos, want := range map[string]bool{"android": true, "ios": true, "darwin": false, "linux": false, "windows": false} {
		if got := mobileOS(goos); got != want {
			t.Errorf("mobileOS(%q) = %v, want %v", goos, got, want)
		}
	}
}

// Taking over with no way picked yet is TUN, the VPN, on a phone's system,
// which has no system proxy to set; the system proxy on a computer.
func TestFirstWayIsTheVPNOnAPhone(t *testing.T) {
	s := settings.Settings{}
	firstWay(&s)
	if !s.SystemProxy || s.Tun {
		t.Errorf("a computer's first way: %+v, want the system proxy", s)
	}
	asIOS(t)
	s = settings.Settings{}
	firstWay(&s)
	if s.SystemProxy || !s.Tun {
		t.Errorf("an iPhone's first way: systemProxy %v tun %v, want TUN alone", s.SystemProxy, s.Tun)
	}
	// A way picked already stays.
	s = settings.Settings{Tun: true}
	firstWay(&s)
	if s.SystemProxy || !s.Tun {
		t.Errorf("a way picked before changed: %+v", s)
	}
}

// The first run on an iPhone offers the VPN alone, as the Flutter app's
// 允许并接管 did: there is no system proxy to recommend.
func TestIOSSetupOffersTheVPNAlone(t *testing.T) {
	asIOS(t)
	u := setupFixture(t)
	tt := ui.NewTester(u.view, phoneW, phoneH)
	tt.Advance(2 * time.Second)
	setupSources(u)
	tt.Frame()
	tt.Advance(2 * time.Second)
	if !tt.HasText("个节点已就绪") {
		t.Fatalf("not at the second step: %q", tt.Texts())
	}
	if !tt.HasText("开启 Bowel") || !hasTextPart(tt, "所有应用都会通过 Bowel 上网") {
		t.Errorf("the second step does not offer the VPN: %q", tt.Texts())
	}
	for _, s := range []string{"系统代理", "开启后，浏览器和大多数应用会通过 Bowel 上网。"} {
		if tt.HasText(s) {
			t.Errorf("the second step offers %q on an iPhone", s)
		}
	}
	noUntracked(t, tt)
}

// 主控 on an iPhone: 接管 alone, its switch the VPN, with no system proxy
// to pick and no row saying the way is TUN; open, 接管 says the VPN, and
// asks as iOS does.
func TestIOSHomeWayIsTheVPN(t *testing.T) {
	asIOS(t)
	u, tt := phoneFixture(t)
	if hasTextPart(tt, "系统代理") {
		t.Errorf("主控 offers the system proxy on an iPhone: %q", tt.Texts())
	}
	for _, s := range []string{"方式", "TUN"} {
		if tt.HasText(s) {
			t.Errorf("主控 still has the way's row (%q): %q", s, tt.Texts())
		}
	}
	noUntracked(t, tt)

	part := phonePart(func(p *pal) { u.takeoverTable(p) })
	if hasTextPart(part, "系统代理") {
		t.Errorf("接管's table has the system proxy on an iPhone: %q", part.Texts())
	}
	if !part.HasText("VPN") {
		t.Errorf("接管's table lacks the VPN: %q", part.Texts())
	}
	if hasTextPart(part, "安卓") || hasTextPart(part, "Android") {
		t.Errorf("接管's table speaks of Android on an iPhone: %q", part.Texts())
	}
}

// An iPad, or an iPhone on its side: the pages beside the rail, as on an
// Android tablet, not under a computer's title bar; and 设置 is a page of
// the one window, not a window of its own.
func TestIOSTabletHasTheRail(t *testing.T) {
	asIOS(t)
	u := fixtureUI()
	var size ui.Reader[ui.Size]
	tt := ui.NewTester(func() { size = ui.Current().Size(); u.view() }, 1024, 768)
	actPhoneSettle(tt)
	if got := ui.Untrack(func() string { return u.shellIn(size) }); got != "tablet" {
		t.Fatalf("an iPad's shell is %q, want tablet", got)
	}
	for _, pg := range railTabs(true) {
		if _, ok := tt.AccessByRole(ui.RoleTab, pg.zh); !ok {
			t.Errorf("no rail item %q", pg.id)
		}
	}
	u.page.Set("home")
	actPhoneSettle(tt)
	u.openSettings()
	actPhoneSettle(tt)
	if u.page.Peek() != "settings" {
		t.Errorf("设置 did not open as the window's page: page %q", u.page.Peek())
	}
	if u.set.win.Load() != nil {
		t.Errorf("设置 opened a window of its own on an iPad")
	}
	noUntracked(t, tt)
}

// On iOS the rows that cannot work there are not shown, as on Android: no
// open at login, starting hidden or global shortcut, no system proxy
// beside TUN, no device name (the tunnel's utun is the system's); and no
// menu bar's or notification's speed, which iOS has neither of. MCP is
// not a section: nothing on an iPhone can reach its socket.
func TestSettingsIOSRows(t *testing.T) {
	asIOS(t)
	gone := map[string][]string{
		"general": {"开机启动", "静默启动", "全局快捷键", "轻量模式", "在菜单栏显示网速", "在通知栏显示网速", "菜单栏"},
		"tun":     {"同时开系统代理", "网卡名"},
		// The tunnel downloads no rule data by itself (tunnelConfig).
		"geo": {"自动更新", "更新间隔"},
	}
	u := snapUI()
	u.editSnap(func(s *Snapshot) { s.OpenAtLogin = true }) // 静默启动 would show under it
	tt := ui.NewTesterWith(u.settingsView, 760, 2000, ui.TesterOptions{})
	tt.Advance(time.Second)
	for _, sec := range settingsSections {
		if gone[sec.id] == nil {
			continue
		}
		if err := sideClick(tt, sec.name()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		for _, w := range gone[sec.id] {
			if tt.HasText(w) {
				t.Errorf("%s shows %q on iOS", sec.id, w)
			}
		}
		if sec.id == "general" && !tt.HasText("语言") {
			t.Errorf("通用 lacks 语言: %q", tt.Texts())
		}
	}
	// 入站 is the core's ports and who may use them: the tunnel has none.
	for _, c := range []struct {
		name        string
		mobile, ios bool
		mcp, in     bool
	}{{"a computer", false, false, true, true}, {"Android", true, false, false, true}, {"iOS", true, true, false, false}} {
		secs := platformSections(settingsSections, c.mobile, c.ios)
		if got := slicesHasID(secs, "mcp"); got != c.mcp {
			t.Errorf("%s: MCP a section %v, want %v", c.name, got, c.mcp)
		}
		if got := slicesHasID(secs, "inbound"); got != c.in {
			t.Errorf("%s: 入站 a section %v, want %v", c.name, got, c.in)
		}
	}
}

func slicesHasID(secs []settingsSection, id string) bool {
	for _, s := range secs {
		if s.id == id {
			return true
		}
	}
	return false
}

// On iOS the app serves no MCP and no command line (nothing else on the
// device can reach a socket of its), and makes no tray nor global
// shortcut: none starts.
func TestIOSStartsNoDesktopServices(t *testing.T) {
	asIOS(t)
	mcpStop, cliStop = nil, nil
	a := &App{dataDir: t.TempDir()}
	a.startMCP()
	a.startCLI()
	if mcpStop != nil || cliStop != nil {
		t.Errorf("served on iOS: mcp %v, cli %v", mcpStop != nil, cliStop != nil)
	}
	if desktopServices() {
		t.Errorf("desktopServices on iOS")
	}
}

// What was written for a Mac says the phone on iOS, as on Android: 外观's
// 跟随电脑的设置 was the computer's on an iPhone.
func TestIOSSaysThePhone(t *testing.T) {
	if got := phoneSays("这台电脑的名字"); got != "这台电脑的名字" {
		t.Errorf("a computer says %q", got)
	}
	asIOS(t)
	if got := phoneSays("浅色、深色，或跟随电脑的设置"); got != "浅色、深色，或跟随手机的设置" {
		t.Errorf("an iPhone says %q", got)
	}
}

// A field takes the focus unasked on a computer alone: on a phone's system
// the focus brings the keyboard up over the page.
func TestPhoneFieldsWaitForATap(t *testing.T) {
	for goos, want := range map[string]bool{"android": false, "ios": false, "darwin": true, "linux": true, "windows": true} {
		if got := unaskedFocusOn(goos); got != want {
			t.Errorf("unaskedFocusOn(%q) = %v, want %v", goos, got, want)
		}
	}
}

// 扫码 on iOS: the camera reads the code itself (mygo's camera plugin), in
// the camera's dialog; what is not a subscription or nodes keeps it
// looking, and the first that is fills the add bar and closes it, the
// camera stopped. No screen to scan: a phone has no other display.
func TestIOSScansWithItsCamera(t *testing.T) {
	asIOS(t)
	var code func(string)
	made, stopped := 0, 0
	saved := phoneCamera
	t.Cleanup(func() { phoneCamera = saved })
	phoneCamera = func(_ *mygo.Window, onCode func(string)) (func(), func(), error) {
		made++
		code = onCode
		return func() { ui.Text("camera-picture") }, func() { stopped++ }, nil
	}
	u := fixtureUI()
	u.page.Set("providers")
	tt := ui.NewTester(u.view, phoneW, phoneH)
	phoneSettle(tt)
	for _, a := range u.provPhoneScanActs() {
		if a.label == "扫描屏幕上的二维码" {
			t.Errorf("an iPhone offers to scan the screen")
		}
	}
	u.provCameraOpen()
	phoneSettle(tt)
	if made != 1 || !tt.HasText("camera-picture") {
		t.Fatalf("the camera's dialog: made %d, texts %q", made, tt.Texts())
	}
	code("just some words")
	phoneSettle(tt)
	if !u.prov.camOpen.Peek() || u.prov.camErr.Peek() == "" {
		t.Errorf("a code that is no source: open %v, said %q", u.prov.camOpen.Peek(), u.prov.camErr.Peek())
	}
	const link = "https://example.com/sub?token=a"
	code(link)
	phoneSettle(tt)
	if u.prov.camOpen.Peek() || u.prov.input.Peek() != link {
		t.Errorf("a subscription's code: open %v, add bar %q", u.prov.camOpen.Peek(), u.prov.input.Peek())
	}
	if stopped != 1 {
		t.Errorf("the camera was stopped %d times, want once", stopped)
	}
	noUntracked(t, tt)
}

// On iOS the core is in the tunnel and opens no port (tunnelConfig), so
// nothing offers one: no local port among 接管's ways, no 允许局域网连接 on
// the board, a phone's or a tablet's.
func TestIOSOffersNoPort(t *testing.T) {
	if !corePorts() {
		t.Fatalf("a computer has no ports")
	}
	asIOS(t)
	if corePorts() {
		t.Errorf("iOS has the core's ports")
	}
	u := fixtureUI()
	part := phonePart(func(p *pal) { u.takeoverTable(p) })
	for _, s := range []string{"本地端口", "混合端口", "局域网"} {
		if slices.Contains(part.Texts(), s) {
			t.Errorf("接管's table says %q on iOS: %q", s, part.Texts())
		}
	}
	apps := phonePart(func(p *pal) { u.phoneAppsExpanded(p) })
	if hasTextPart(apps, "允许局域网连接") {
		t.Errorf("谁在用 offers 允许局域网连接 on iOS: %q", apps.Texts())
	}
	tt := ui.NewTester(u.view, 1024, 768)
	actPhoneSettle(tt)
	if slices.Contains(tt.Texts(), "局域网") || tt.HasText("允许局域网连接") {
		t.Errorf("an iPad's board has 局域网: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// 断线后自动接管 is a row of TUN's settings on iOS, as it was a row of the
// Flutter app's settings: its switch is the setting the tunnel is started
// with. No other system has it.
func TestIOSOnDemandRow(t *testing.T) {
	row := func() (*UI, *ui.Tester) {
		u := snapUI()
		tt := ui.NewTesterWith(u.settingsView, 760, 2000, ui.TesterOptions{})
		tt.Advance(time.Second)
		if err := sideClick(tt, "TUN"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		return u, tt
	}
	if _, tt := row(); tt.HasText("断线后自动接管") {
		t.Errorf("a computer has 断线后自动接管")
	}
	asIOS(t)
	u, tt := row()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "断线后自动接管")
	if !ok || sw.Checked {
		t.Fatalf("the switch: %+v, %v: %q", sw, ok, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Frame()
	if !u.shownSettings().VPNOnDemand {
		t.Errorf("the switch did not turn the setting on")
	}
	noUntracked(t, tt)
}

// TestSetupHintKeepsItsWordsOnALine: at an iPhone's width the line under
// the first run's field said 将添加为 on two lines and 订阅 a character a
// line, the long description taking their room; the words are one line
// each and the description is cut.
func TestSetupHintKeepsItsWordsOnALine(t *testing.T) {
	asIOS(t)
	u := setupFixture(t)
	u.prov.detect = func(string) (string, error) { return "subscription", nil }
	// A phone's field waits for a tap (TestPhoneFieldsWaitForATap): the
	// text is set as a paste would.
	u.prov.input.Set("https://127.0.0.1:18081/a-long-subscription-path/with/more/of/it?token=abcdef")
	tt := ui.NewTester(u.view, 390, 844)
	tt.Advance(2 * time.Second)
	shot(t, tt, "setup-typed-iphone")
	will, ok1 := tt.Find("将添加为")
	kind, ok2 := tt.Find("订阅")
	if !ok1 || !ok2 {
		t.Fatalf("no detection under the card: %q", tt.Texts())
	}
	if will.H > 1.6*kind.H || kind.W < kind.H {
		t.Errorf("将添加为 at %v, 订阅 at %v: broken over lines", will, kind)
	}
	if will.W < 2*will.H {
		t.Errorf("将添加为 at %v: squeezed", will)
	}
}

// TestPhoneTitleHasAnEdgeOnceScrolled: 设置's list, scrolled, had the row at
// its top cut where the big title ends with nothing between them, so the
// title seemed to lie over half a row. A line comes under the title as the
// list leaves its top, in 设置 and in 提供商, whose shape is the same; at
// the top there is none.
func TestPhoneTitleHasAnEdgeOnceScrolled(t *testing.T) {
	for page, title := range map[string]string{"settings": "设置", "providers": "提供商"} {
		t.Run(page, func(t *testing.T) {
			u := fixtureUI()
			u.editSnap(func(s *Snapshot) {
				for i := range 30 {
					s.Providers = append(s.Providers, ProviderView{ID: fmt.Sprintf("many%d", i), Name: fmt.Sprintf("来源 %d", i), Kind: "subscription", Enabled: true, Nodes: 1})
				}
			})
			u.page.Set(page)
			tt := ui.NewTester(u.view, phoneW, phoneH)
			tt.Advance(time.Second)
			head, ok := tt.Find(title)
			if !ok {
				t.Fatalf("no title: %q", tt.Texts())
			}
			// Between the title's words and the list, at the window's left
			// edge, where no row draws.
			edge := func() bool {
				img := tt.Image()
				s := float32(img.Bounds().Dx()) / phoneW
				paper := img.RGBAAt(int(2*s), int((head.Y+head.H/2)*s))
				for y := int((head.Y + head.H - 4) * s); y <= int((head.Y+head.H+3)*s); y++ {
					if img.RGBAAt(int(2*s), y) != paper {
						return true
					}
				}
				return false
			}
			if edge() {
				t.Errorf("a line under the title with the list at its top")
			}
			tt.Scroll(ui.Point{X: phoneW / 2, Y: head.Y + head.H + 200}, 0, 120)
			tt.Advance(time.Second)
			if again, _ := tt.Find(title); again != head {
				t.Fatalf("the title moved with the list: %v, was %v", again, head)
			}
			shot(t, tt, "phone-"+page+"-scrolled")
			if !edge() {
				t.Errorf("the list is scrolled and nothing parts it from the title")
			}
		})
	}
}
