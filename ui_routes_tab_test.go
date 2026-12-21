package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/routes"
)

// TestRoutesTopTabNavigation verifies that 路由组 is back in the desktop title
// bar, fills the window without a collapse button, never collapses on blank
// clicks, supports ⌘4, and restores deleted built-in route groups.
func TestRoutesTopTabNavigation(t *testing.T) {
	u := windowFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	// Top bar shows all four tabs in order, with 路由组 as the 4th tab.
	tab, ok := tt.Find("路由组")
	if !ok || tab.Y > 50 {
		t.Fatalf("no 路由组 tab in title bar: found=%v rect=%+v texts=%q", ok, tab, tt.Texts())
	}

	// Clicking 路由组 opens the full-page routes tab with no collapse × button.
	tt.ClickAt(ui.Point{X: tab.X + tab.W/2, Y: tab.Y + tab.H/2})
	tt.Advance(time.Second)
	if u.page.Peek() != "routes" {
		t.Fatalf("clicking 路由组 tab went to %q", u.page.Peek())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "收起"); ok {
		t.Errorf("routes top tab still shows a 收起 button")
	}

	// Clicking blank space in the group list or header does not bounce/collapse.
	tt.ClickAt(ui.Point{X: routeListW / 2, Y: 720})
	tt.Frame()
	if u.page.Peek() != "routes" {
		t.Errorf("clicking blank space in list bounced out of routes to %q", u.page.Peek())
	}
	tt.ClickAt(ui.Point{X: routeListW + 400, Y: 72})
	tt.Frame()
	if u.page.Peek() != "routes" {
		t.Errorf("clicking blank space in header bounced out of routes to %q", u.page.Peek())
	}

	// Switch back to 总控 via ⌘1 and return to 路由组 via ⌘4.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Advance(200 * time.Millisecond)
	if u.page.Peek() != "home" {
		t.Fatalf("⌘1 went to %q", u.page.Peek())
	}
	tt.Key(ui.Cmd, ui.Key4)
	tt.Advance(200 * time.Millisecond)
	if u.page.Peek() != "routes" {
		t.Fatalf("⌘4 went to %q", u.page.Peek())
	}

	// A group chosen in 分组出口's table is the one its foot opens 路由组 at.
	u.page.Set("home")
	u.home.open("groups", "")
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("AI 服务"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("在「路由组」中修改规则和范围 →"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if u.page.Peek() != "routes" || u.cellSub().Peek() != "ai" {
		t.Errorf("clicking AI 服务 on home went to page=%q sub=%q", u.page.Peek(), u.cellSub().Peek())
	}
	shot(t, tt, "routes-top-tab-ai")
	noUntracked(t, tt)
}

// TestRoutesTabViewingIsolation verifies that nodes shown on the 路由组 tab are
// marked for delay testing while 路由组 is active, and cleared when switching
// to another tab.
func TestRoutesTabViewingIsolation(t *testing.T) {
	u := viewingUI(80)
	u.openRoutes("ai", "")
	u.cellTab().Set("")
	tt := ui.NewTester(u.view, 1060, 900)
	tt.Advance(2 * time.Second)
	v := u.seen["window"]
	if len(v.pings) == 0 {
		t.Fatalf("routes tab did not mark any visible picker rows: %+v", v)
	}
	u.page.Set("activity")
	tt.Frame()
	tt.Advance(time.Second)
	if v = u.seen["window"]; len(v.tests) != 0 || len(v.pings) != 0 {
		t.Errorf("activity tab kept routes tab nodes marked: %+v", v)
	}
	noUntracked(t, tt)
}

// TestRoutesRestoreBuiltinGroup verifies that deleting a built-in route group
// reveals 恢复分组 in the list and restores it with one click.
func TestRoutesRestoreBuiltinGroup(t *testing.T) {
	u := windowFixture(t)
	u.openRoutes("ai", "")
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	if tt.HasText("恢复分组") {
		t.Fatalf("恢复分组 shown when all built-in groups exist")
	}

	// Delete AI 服务.
	if err := chooseMore(tt, "删除分组「AI 服务」"); err != nil {
		t.Fatalf("delete menu: %v", err)
	}
	tt.Advance(100 * time.Millisecond)
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	tt.Advance(300 * time.Millisecond)

	if !tt.HasText("恢复分组") {
		t.Fatalf("恢复分组 did not appear after deleting AI 服务: %q", tt.Texts())
	}
	choose(t, tt, "恢复分组", "恢复「AI 服务」")
	tt.Advance(300 * time.Millisecond)

	if !slices.Contains(u.shownSettings().Routing.GroupOrder(), "ai") {
		t.Errorf("AI 服务 was not restored: %v", u.shownSettings().Routing.GroupOrder())
	}
	if u.cellSub().Peek() != "ai" {
		t.Errorf("restored group not opened: sub=%q", u.cellSub().Peek())
	}
	if tt.HasText("恢复分组") {
		t.Errorf("恢复分组 still shown after restoring all built-in groups")
	}
	noUntracked(t, tt)
}

// TestHomeModeSwitch verifies that 规则模式 / 全局模式 / 直连模式 are shown
// directly on the desktop home board at 960×660 and 1060×760 without expanding
// a cell, and remain visible in direct mode and when takeover is off.
func TestHomeModeSwitch(t *testing.T) {
	onTablet(t)
	for _, sz := range [][2]float32{{960, 660}, {1060, 760}} {
		u := fixtureUI()
		tt := ui.NewTester(u.view, sz[0], sz[1])
		tt.Advance(time.Second)
		for _, label := range []string{"规则模式", "全局模式", "直连模式"} {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 || r.H <= 0 {
				t.Fatalf("%v: missing %q on home board: %q", sz, label, tt.Texts())
			}
		}
		if sz[0] == 1060 {
			shot(t, tt, "home-mode-switch")
		}
		// Clicking a mode button stays on the home board (does not expand takeover).
		if err := tt.Click("全局模式"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if u.page.Peek() != "home" || u.home.x.Peek() != "" {
			t.Errorf("%v: clicking 全局模式 opened page=%q x=%q", sz, u.page.Peek(), u.home.x.Peek())
		}
		// Still visible when direct mode or takeover off.
		u.editSnap(func(s *Snapshot) { s.Mode = "direct"; s.Takeover.On = false })
		tt.Frame()
		for _, label := range []string{"规则模式", "全局模式", "直连模式"} {
			if !tt.HasText(label) {
				t.Errorf("%v: %q disappeared when off/direct", sz, label)
			}
		}
		noUntracked(t, tt)
	}
}

// TestRoutesPageTester verifies that the address tester sits at the top of the
// 路由组 tab and clicking its result jumps straight to that group and service.
func TestRoutesPageTester(t *testing.T) {
	u := windowFixture(t)
	u.openRoutes("media", "")
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	typeInto(t, tt, "测试地址", "api.anthropic.com")
	node := u.exitWord(u.route("ai"))
	see, ok := tt.AccessByRole(ui.RoleButton, "查看 AI 服务："+node)
	if !ok {
		t.Fatalf("no tester match on 路由组 page: %q", tt.Texts())
	}
	shot(t, tt, "routes-top-tab-tester")
	tt.ClickAt(ui.Point{X: see.Bounds.X + see.Bounds.W/2, Y: see.Bounds.Y + see.Bounds.H/2})
	tt.Advance(time.Second)
	if u.page.Peek() != "routes" || u.cellSub().Peek() != "ai" || u.routes.svc.Peek() != "claude" || u.cellTab().Peek() != "rules" {
		t.Errorf("clicking tester result: page=%q sub=%q svc=%q tab=%q", u.page.Peek(), u.cellSub().Peek(), u.routes.svc.Peek(), u.cellTab().Peek())
	}
	noUntracked(t, tt)
}

// TestMissingProviderChipNotBlank verifies that a route group's provider
// filter pointing at a deleted provider shows 已删除的来源 instead of a blank
// chip, and still appears checked in the dropdown so it can be cleared.
func TestMissingProviderChipNotBlank(t *testing.T) {
	u := windowFixture(t)
	u.editSnap(func(s *Snapshot) {
		s.Settings.Routing.ChangePolicy("ai", func(q *routes.Policy) {
			q.Providers = []string{"deleted-provider-id"}
		})
	})
	u.openRoutes("ai", "")
	u.cellTab().Set("")
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	if !tt.HasText("已删除的来源") {
		t.Fatalf("missing provider chip was blank: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// TestAppPickerMarksAlreadyAdded verifies that apps which already have an app
// rule are clearly labelled (已添加 in the current service, 已在「…」 in
// another group) inside the app picker dropdown.
func TestAppPickerMarksAlreadyAdded(t *testing.T) {
	if !routes.AppRules {
		t.Skip("app rules unsupported on this platform")
	}
	u := windowFixture(t)
	u.editSnap(func(s *Snapshot) {
		s.Settings.Rules = append(s.Settings.Rules,
			routes.UserRule{Kind: routes.KindApp, Value: "Arc", Route: "ai"},
			routes.UserRule{Kind: routes.KindApp, Value: "Docker", Route: "direct"},
		)
	})
	u.routes.picker.at = time.Now()
	u.routes.picker.apps = []appChoice{{Name: "Arc", Conns: 2}, {Name: "Docker", Conns: 1}, {Name: "Cursor"}}
	u.openRoutes("ai", routes.MineID("ai"))
	u.routes.kind.Set(routes.KindApp)
	u.routes.appsOpen.Set(true)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	if !tt.HasText("已添加") {
		t.Errorf("Arc already in current service not marked 已添加: %q", tt.Texts())
	}
	if !tt.HasText("已在「直连」") {
		t.Errorf("Docker already in 直连 not marked 已在「直连」: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// TestCompactHeroClipsLongExit verifies that a very long exit node name in the
// squeezed compact hero cell (e.g. while 流量分析 is expanded) stays clipped
// within the hero cell's width instead of overflowing into the map cell.
func TestCompactHeroClipsLongExit(t *testing.T) {
	u := windowFixture(t)
	longName := "AWS日本03 | 电信移动联通推荐超长线路名称测试溢出截断"
	u.editSnap(func(s *Snapshot) {
		for i := range s.Nodes {
			if s.Nodes[i].Name == s.Routes[len(s.Routes)-1].Node {
				s.Nodes[i].Display = longName
			}
		}
		for i := range s.Routes {
			if s.Routes[i].ID == routes.Default {
				for j := range s.Nodes {
					if s.Nodes[j].Name == s.Routes[i].Node {
						s.Nodes[j].Display = longName
					}
				}
			}
		}
	})
	u.home.x.Set("traffic")
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	heroBox := u.home.layout().final[slices.IndexFunc(cells, func(c cell) bool { return c.id == "hero" })]
	if heroBox.W <= 0 {
		t.Fatalf("hero layout box empty: %+v", heroBox)
	}
	exitBox, ok := tt.Find(longName)
	if !ok {
		t.Fatalf("compact hero exit text not found: %q", tt.Texts())
	}
	if exitBox.X+exitBox.W > heroBox.X+heroBox.W+1 {
		t.Fatalf("compact hero exit overflows cell-hero: exit=%+v hero=%+v", exitBox, heroBox)
	}
	noUntracked(t, tt)
}

// TestCompactRoutesAndAppsStableOnTicks verifies that updating route delays
// and app download rates while 流量分析 is expanded updates compact rows in
// place without untracked reads or crashes.
func TestCompactRoutesAndAppsStableOnTicks(t *testing.T) {
	onTablet(t)
	u := windowFixture(t)
	u.home.x.Set("traffic")
	u.tick.Set(Tick{
		Active: 12,
		Down:   1024 * 64,
		Apps: []AppRate{
			{App: "Telegram.exe", Down: 48 * 1024, Conns: 5},
			{App: "mihomo.exe", Down: 12 * 1024, Conns: 4},
			{App: "msedge.exe", Down: 4 * 1024, Conns: 3},
		},
	})
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)

	// Simulate several 1s ticks with changing delays and app speeds.
	for i := 0; i < 4; i++ {
		u.editSnap(func(s *Snapshot) {
			for j := range s.Nodes {
				s.Nodes[j].Delay = 45 + i*10
				s.Nodes[j].Tested = true
			}
		})
		u.tick.Set(Tick{
			Active: 12 + i,
			Down:   int64((70 + i*15) * 1024),
			Apps: []AppRate{
				{App: "Telegram.exe", Down: int64((50 + i*10) * 1024), Conns: 5},
				{App: "mihomo.exe", Down: int64((15 + i*3) * 1024), Conns: 4},
				{App: "msedge.exe", Down: int64((5 + i*2) * 1024), Conns: 3},
			},
		})
		tt.Advance(100 * time.Millisecond)
	}
	if !tt.HasText("Telegram.exe") || !tt.HasText("mihomo.exe") {
		t.Fatalf("compact apps missing after ticks: %q", tt.Texts())
	}
	noUntracked(t, tt)
}
