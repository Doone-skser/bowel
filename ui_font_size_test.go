package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
)

func TestDesktopFontSize(t *testing.T) {
	for _, sz := range [][4]float32{{960, 660, 760, 660}, {1440, 900, 1200, 800}} {
		u := fixtureUI()
		u.set.section.Set("look")
		var mainWindow, settingsWindow *ui.Context
		home := ui.NewTester(func() { mainWindow = ui.Current(); u.view() }, sz[0], sz[1])
		look := ui.NewTester(func() { settingsWindow = ui.Current(); u.settingsView() }, sz[2], sz[3])
		settle := func() { look.Advance(time.Second); home.Advance(time.Second) }
		box := func(tt *ui.Tester, s string, w, h float32) ui.Rect {
			t.Helper()
			r, ok := tt.Find(s)
			if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
				t.Fatalf("%v: %q outside window: %+v", sz, s, r)
			}
			return r
		}
		click := func(tt *ui.Tester, s string) {
			t.Helper()
			if err := tt.Click(s); err != nil {
				t.Fatal(err)
			}
			settle()
		}
		settle()
		var base [5]ui.Rect
		for i, label := range []string{"100%", "125%", "100%"} {
			if i > 0 {
				click(look, label)
			}
			r := [5]ui.Rect{
				box(home, "设置", sz[0], sz[1]),
				box(look, "外观", sz[2], sz[3]),
				box(look, "100%", sz[2], sz[3]),
				box(home, "策略", sz[0], sz[1]), // 换节点 is not on a large window's board
				box(home, "规则", sz[0], sz[1]),
			}
			box(look, "125%", sz[2], sz[3])
			box(look, "深色", sz[2], sz[3])
			switch i {
			case 0:
				base = r
			case 1:
				// Linux rounds line metrics to whole pixels. Check the exact scale
				// on each window and that each label actually grew.
				for _, c := range []*ui.Context{mainWindow, settingsWindow} {
					if scale := c.Theme().TextScale; scale != 1.25 {
						t.Errorf("%v: text scale %v, want 1.25", sz, scale)
					}
				}
				for k := range 3 {
					if r[k].H <= base[k].H {
						t.Errorf("%v: text %d did not grow: %v → %v", sz, k, base[k], r[k])
					}
				}
			case 2:
				if base != r {
					t.Errorf("%v: reset %v, want %v", sz, r, base)
				}
			}
			click(home, "规则")
			if u.home.x.Peek() != "" || u.page.Peek() != "home" {
				t.Fatal("rule click left the board")
			}
			click(home, "节点策略 自动最快")
			if !u.drawer.open.Peek() || !home.HasText("选定节点") {
				t.Fatal("node picker not open")
			}
			home.Key(0, ui.KeyEscape)
			settle()
		}
		noUntracked(t, home)
		noUntracked(t, look)
		home.Close()
		look.Close()
	}
}

func TestDesktopFontSizeReopen(t *testing.T) {
	a, _, _ := mcpApp(t)
	if a.settings.Get().LargeText {
		t.Fatal("default not 100%")
	}
	for _, label := range []string{"125%", "100%"} {
		old := a.settings.Get()
		u := fixtureUI()
		u.app = a
		u.editSnap(func(s *Snapshot) { s.Settings = old })
		u.set.section.Set("look")
		tt := ui.NewTester(u.settingsView, 760, 660)
		tt.Advance(time.Second)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		waitFor(t, func() bool { return a.settings.Get().LargeText == (label == "125%") && !a.busy("settings") })
		tt.Close()
		saved, err := settings.Open(a.dataDir)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Get().LargeText != (label == "125%") || !appOnly(old, saved.Get()) {
			t.Fatalf("%s did not persist as a UI-only setting", label)
		}
	}
}

func TestMobileHasNoDesktopFontSize(t *testing.T) {
	old := onMobile
	onMobile = true
	defer func() { onMobile = old }()
	u := fixtureUI()
	u.set.section.Set("look")
	tt := ui.NewTester(u.settingsView, 760, 660)
	defer tt.Close()
	if !tt.HasText("深浅色") || tt.HasText("字号") {
		t.Fatal("unexpected mobile appearance options")
	}
}

func TestLargeTextFitsBoard(t *testing.T) {
	defer i18n.Set("zh")
	for _, lang := range i18n.Languages {
		i18n.Set(lang)
		u := fixtureUI()
		u.editSnap(func(s *Snapshot) {
			s.Settings.LargeText = true
			s.Takeover.On, s.State = false, StateOff // no legend: the group is named only in 分组出口
			for i, r := range s.Routes {
				if r.ID == "ai" {
					s.Routes[i].Name = "其他规则"
				}
			}
		})
		tt := ui.NewTester(u.view, 960, 660)
		tt.Advance(time.Second)
		if r, ok := tt.Find("其他规则"); !ok || r.W < 4*12.5*1.25 {
			t.Errorf("%s: four characters clipped in %v", lang, r)
		}
		if r, ok := tt.Find(i18n.T("全部连接 →", "All connections →")); !ok || r.Y+r.H > 660 {
			t.Errorf("%s: 最近事件's foot clipped: %v", lang, r)
		}
		l := u.home.layout()
		for label, id := range map[string]string{
			i18n.T("换节点", "Change node"): "hero", i18n.T("自动最快", "Fastest"): "hero",
			i18n.T("直连", "Direct"): "mode", "TUN": "takeover", "其他规则": "groups",
		} {
			c := l.final[slices.Index(controlCells[:], id)]
			if r, ok := tt.Find(label); !ok || r.X < c.X || r.X+r.W > c.X+c.W || r.Y < 50+c.Y || r.Y+r.H > 50+c.Y+c.H {
				t.Errorf("%s: %s %v is out of %s, %v", lang, label, r, id, c)
			}
		}
		tt.Close()
	}
}

func TestLargeTextGroupName(t *testing.T) {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		s.Settings.LargeText = true
		s.Settings.Routing.RenameGroup("ai", "我的服务")
	})
	u.openRoutes("ai", "")
	tt := ui.NewTester(u.view, 960, 660)
	defer tt.Close()
	tt.Advance(time.Second)
	face := lightPal.face(style.Of(style.FontSize(21*1.25), style.FontWeight(700)))
	width := ui.ShapeText("我的服务", face, 0).Width + 10 // padding and border
	if r, ok := tt.Find("路由组名字"); !ok || r.W < width {
		t.Fatalf("name field %v for %q", r, u.routes.name.Peek())
	}
}
