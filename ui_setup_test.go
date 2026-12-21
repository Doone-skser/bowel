package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
)

// setupFixture is a window opened with nothing: no sources, no nodes.
func setupFixture(t *testing.T) *UI {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		s.Providers, s.Nodes = nil, nil
		s.Takeover.On = false
	})
	u.setup.on.Set(true)
	return u
}

// setupSources gives u's snapshot the fixture's first source and nodes.
func setupSources(u *UI) {
	full := fixture()
	u.editSnap(func(s *Snapshot) { s.Providers, s.Nodes = slices.Clone(full.Providers[:1]), full.Nodes })
}

func TestSetupFirstStep(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := setupFixture(t)
		u.prov.focus = true
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(2 * time.Second)
		suffix := map[bool]string{false: "", true: "-dark"}[dark]
		shot(t, tt, "setup-add"+suffix)
		for _, s := range []string{"欢迎使用 Bowel", "为开发者，一通到底", "扫码", "选择文件…", "添加", "稍后再添加", "设置"} {
			if !tt.HasText(s) {
				t.Errorf("first step lacks %q: %q", s, tt.Texts())
			}
		}
		// The tabs and the state wait until there is something to show.
		for _, s := range []string{"总控", "日志", "未接管"} {
			if tt.HasText(s) {
				t.Errorf("first step shows %q", s)
			}
		}
		if !tt.Focused("添加提供商") {
			t.Errorf("the input does not have the focus")
		}
	}
}

// TestSetupKeyboardKeepsTheFootClear: on a phone with the keyboard up and a
// long paste in, the step scrolls over the foot: nothing of it is drawn
// on 稍后再添加, and 添加 can be scrolled to.
func TestSetupKeyboardKeepsTheFootClear(t *testing.T) {
	u := setupFixture(t)
	u.prov.focus = true
	tt := ui.NewTester(u.view, 402, 874)
	tt.SetInsets(62, 0, 336, 0)
	tt.Advance(2 * time.Second)
	u.prov.input.Set(strings.Repeat("ss://YWVzLTEyOC1nY206dGVzdA==@192.0.2.1:8388#HK\n", 8))
	tt.Advance(2 * time.Second)
	tt.Scroll(ui.Point{X: 200, Y: 160}, 0, 2000)
	tt.Advance(time.Second)
	foot, ok := tt.Find("稍后再添加")
	add, ok2 := tt.Find("添加")
	if !ok || !ok2 {
		t.Fatalf("no foot or no 添加: %q", tt.Texts())
	}
	if add.Y+add.H > foot.Y {
		t.Errorf("添加 at %v runs into the foot at %v", add, foot)
	}
}

// TestSetupTitleFollowsTheWidth: the headline takes a phone's size when
// the window comes to a phone's width after it was built, as an iPhone's
// does once it is sized: one line, not the desktop's two.
func TestSetupTitleFollowsTheWidth(t *testing.T) {
	u := setupFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	tt.Resize(390, 844)
	tt.Advance(time.Second)
	r, ok := tt.Find("为开发者，一通到底")
	if !ok {
		t.Fatalf("no headline: %q", tt.Texts())
	}
	if r.H > 60 {
		t.Errorf("headline at %v: still the desktop's size at a phone's width", r)
	}
}

func TestSetupTellsWhatItWillAdd(t *testing.T) {
	u := setupFixture(t)
	u.prov.detect = func(string) (string, error) { return "subscription", nil }
	u.prov.focus = true
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(2 * time.Second)
	tt.Type("https://sub.example.com/x")
	tt.Advance(time.Second)
	shot(t, tt, "setup-typed")
	if !tt.HasText("将添加为") || !tt.HasText("订阅") {
		t.Errorf("no detection under the card: %q", tt.Texts())
	}
	// A failure stays under the card until the text changes.
	u.setup.err.Set(setupErr{"订阅下载失败：403 Forbidden", strings.TrimSpace(u.prov.input.Peek())})
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "setup-error")
	if !tt.HasText("订阅下载失败：403 Forbidden") {
		t.Errorf("no failure under the card: %q", tt.Texts())
	}
	tt.Type("y")
	tt.Advance(time.Second)
	if tt.HasText("订阅下载失败：403 Forbidden") {
		t.Errorf("the failure outlived its text")
	}
}

func TestSetupAddingFlows(t *testing.T) {
	u := setupFixture(t)
	u.prov.input.Set("https://sub.example.com/x")
	u.editSnap(func(s *Snapshot) { s.Pending = []string{"add"} })
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(1500 * time.Millisecond)
	tt.Advance(300 * time.Millisecond)
	shot(t, tt, "setup-adding")
	if !tt.HasText("添加中…") {
		t.Errorf("adding lacks its word: %q", tt.Texts())
	}
}

// A source added moves on to taking over; taking over ends the first run.
func TestSetupSecondStep(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := setupFixture(t)
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(2 * time.Second)
		setupSources(u)
		tt.Frame()
		tt.Advance(2 * time.Second)
		suffix := map[bool]string{false: "", true: "-dark"}[dark]
		shot(t, tt, "setup-ready"+suffix)
		for _, s := range []string{"个节点已就绪", "来自 服务商 A", "开启 Bowel", "暂不开启，先进入主界面"} {
			if !tt.HasText(s) {
				t.Errorf("second step lacks %q: %q", s, tt.Texts())
			}
		}
		u.editSnap(func(s *Snapshot) { s.Takeover.On = true })
		tt.Frame()
		tt.Advance(2 * time.Second)
		if u.setup.on.Peek() || tt.HasText("暂不开启，先进入主界面") {
			t.Errorf("taking over did not end the first run")
		}
		if !tt.HasText("活动") {
			t.Errorf("the tabs did not come back: %q", tt.Texts())
		}
		noUntracked(t, tt)
	}
}

// A complete config added in the first run is asked about there: its routing
// would otherwise go unmentioned until someone read its row.
func TestSetupAsksAboutAConfigsRouting(t *testing.T) {
	u := setupFixture(t)
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	setupSources(u)
	tt.Frame()
	tt.Advance(2 * time.Second)
	if u.prov.useOpen.Peek() || tt.HasText("使用方式…") {
		t.Errorf("a list of nodes is asked about: %q", tt.Texts())
	}
	u.editSnap(func(s *Snapshot) { s.Providers[0].Routing = ProviderRouting{Groups: 2, Rules: 5} })
	u.provAdded(u.snap.Peek().Providers[0])
	tt.Frame()
	tt.Advance(2 * time.Second)
	shot(t, tt, "setup-ready-routing")
	for _, s := range []string{"合并", "覆盖", "仅使用节点"} {
		if !tt.HasText(s) {
			t.Errorf("second step lacks %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("这份配置带 2 个路由组、5 条规则") || !tt.HasText("使用方式…") || !tt.HasText("开启 Bowel") {
		t.Errorf("the line doesn't lead back to it: %q", tt.Texts())
	}
	u.editSnap(func(s *Snapshot) { s.Providers[0].Routing.InUse, s.Providers[0].Routing.Below = true, true })
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "setup-ready-routing-used")
	if !hasTextPart(tt, "现在：合并") || !u.setup.on.Peek() {
		t.Errorf("in use: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestSetupSkip(t *testing.T) {
	u := setupFixture(t)
	u.page.Set("providers")
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(2 * time.Second)
	if err := tt.Click("稍后再添加"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * time.Second)
	if u.setup.on.Peek() || u.page.Peek() != "home" || !tt.HasText("活动") {
		t.Errorf("skip did not open the board: on=%v page=%q", u.setup.on.Peek(), u.page.Peek())
	}
	noUntracked(t, tt)
}

// The tab shortcuts have no tabs to go to.
func TestSetupKeepsTheWindow(t *testing.T) {
	u := setupFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.Key3)
	tt.Advance(time.Second)
	if u.page.Peek() != "home" || !u.setup.on.Peek() {
		t.Errorf("⌘3 moved behind the first run: page=%q on=%v", u.page.Peek(), u.setup.on.Peek())
	}
}

// Every skin, every language and the smallest window.
func TestSetupLooks(t *testing.T) {
	defer i18n.Set("zh")
	for _, k := range skins {
		for _, lang := range i18n.Languages {
			i18n.Set(lang)
			u := setupFixture(t)
			u.editSnap(func(s *Snapshot) {
				s.Settings = settings.Defaults.Clone()
				skinPick(&s.Settings, k.id)
			})
			tt := ui.NewTesterWith(u.view, 960, 660, ui.TesterOptions{Dark: k.fixed() == "dark"})
			tt.Advance(2 * time.Second)
			shot(t, tt, "setup-"+k.id+"-"+lang)
		}
	}
}
