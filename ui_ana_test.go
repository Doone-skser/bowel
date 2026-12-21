package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func fixtureSpent(d time.Duration) Spent {
	return Spent{
		Range: d, Since: time.Now().Add(-d),
		ByRoute: map[string]int64{"media": 812 << 20, "default": 230 << 20, "ai": 41 << 20, "dev": 18 << 20, "direct": 66 << 20},
		Blocked: 37, Failed: 2,
		Hosts: []HostSpent{
			{Host: "rr3---sn-a5mekn6s.googlevideo.com", App: "Arc", Route: "media", Bytes: 640 << 20},
			{Host: "api.openai.com", App: "ChatGPT", Route: "ai", Bytes: 38 << 20},
			{Host: "github.com", App: "git", Route: "dev", Bytes: 17 << 20},
			{Host: "mirrors.example.cn", App: "brew", Route: "direct", Bytes: 9 << 20},
			{Host: "198.51.100.7", App: "未知", Bytes: 2 << 20},
		},
	}
}

// The open 流量 lays out 明细 under the 90-second chart: the range,
// the routes with their bytes (拦截 its count), the exits, the busiest
// sites. A range the app has said nothing of shows no numbers.
func TestAnaDetail(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := fixtureUI()
		u.tick.Update(func(t *Tick) { t.Failed = 2 })
		u.hero.ana.spent.Set(fixtureSpent(time.Minute))
		u.home.x.Set("traffic")
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(2 * time.Second)
		suffix := map[bool]string{false: "", true: "-dark"}[dark]
		shot(t, tt, "ana-detail"+suffix)
		// Over 流量's detail, in the one row the cell has.
		tt.Scroll(ui.Point{X: 600, Y: 480}, 0, 230)
		tt.Advance(time.Second)
		shot(t, tt, "ana-detail-tables"+suffix)
		tt.Scroll(ui.Point{X: 600, Y: 480}, 0, -60)
		tt.Advance(time.Second)
		for _, s := range []string{"最近 90 秒 · 按路由着色", "按分组", "按出口", "流量最多的网站", "1 分钟", "24 小时",
			"拦截 37 次", "812 MB", "api.openai.com", "ChatGPT · AI 服务", "香港"} {
			if !tt.HasText(s) {
				t.Errorf("no %q in %q", s, tt.Texts())
			}
		}
		if dark {
			continue
		}
		if err := tt.Click("24 小时"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if u.hero.ana.rng.Peek() != 3 || tt.HasText("api.openai.com") || !tt.HasText("这段时间没有记录到流量") {
			t.Errorf("24 hours, not yet asked for, shows %q", tt.Texts())
		}
		// The app's answer counts from when it started.
		sp := fixtureSpent(24 * time.Hour)
		// An hour ago: inside the 24 hours whatever day the test runs.
		sp.Since = time.Now().Add(-time.Hour).Truncate(time.Minute)
		u.hero.ana.spent.Set(sp)
		tt.Frame()
		tt.Advance(time.Second)
		if !tt.HasText("从 " + sp.Since.Format("15:04") + " 开始计") {
			t.Errorf("no start of the counting in %q", tt.Texts())
		}
		shot(t, tt, "ana-detail-24h")
		tt.Scroll(ui.Point{X: 600, Y: 480}, 0, 2000)
		tt.Advance(time.Second)
		shot(t, tt, "ana-detail-24h-scrolled")
		// A row opens its route, scrolled to where all of it shows (its
		// box as assistive technology has it, clipped by the scroll).
		shown := func() bool {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton && strings.Contains(a.Name, "拦截 37 次") {
					return a.Bounds.H >= 29
				}
			}
			return false
		}
		for i := 0; i < 40 && !shown(); i++ {
			tt.Scroll(ui.Point{X: 600, Y: 600}, 0, -40)
			tt.Advance(300 * time.Millisecond)
		}
		if err := tt.Click("拦截 37 次"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if u.page.Peek() != "routes" || u.home.sub.Peek() != "reject" {
			t.Errorf("the 拦截 row opened %q %q", u.page.Peek(), u.home.sub.Peek())
		}
		noUntracked(t, tt)
	}
}

// Narrow, the two tables stack and nothing runs off the window.
func TestAnaDetailNarrow(t *testing.T) {
	u := fixtureUI()
	u.hero.ana.spent.Set(fixtureSpent(time.Minute))
	u.home.x.Set("traffic")
	tt := ui.NewTester(u.view, 760, 900)
	tt.Advance(2 * time.Second)
	shot(t, tt, "ana-detail-narrow")
	r, ok := tt.Find("按出口")
	g, ok2 := tt.Find("按分组")
	if !ok || !ok2 || r.Y <= g.Y {
		t.Errorf("按出口 %+v not under 按分组 %+v", r, g)
	}
	noUntracked(t, tt)
}

// The stats at the map's top right keep clear of the caption, the speed
// and the legend, in each skin and size.
func TestMapStatsKeepClear(t *testing.T) {
	onTablet(t)
	for _, skin := range []string{"paper", "machine", "samaritan"} {
		for _, size := range [][2]float32{{1060, 760}, {1280, 800}, {1646, 1077}} {
			u, dark := skinned(fixtureUI(), skin)
			u.tick.Update(func(t *Tick) { t.Failed = 3 })
			// The map paints as what it shows changes: the traces keep
			// its last.
			var st ui.Rect
			var rows []ui.Rect
			statsTrace = func(r ui.Rect) { st = r }
			legendTrace = func(r []ui.Rect) { rows = slices.Clone(r) }
			tt := ui.NewTesterWith(u.view, size[0], size[1], ui.TesterOptions{Dark: dark})
			tt.Advance(2 * time.Second)
			statsTrace, legendTrace = nil, nil
			if st.W == 0 {
				t.Fatalf("%s %v: no stats", skin, size)
			}
			for _, l := range rows {
				if meets(st, l) {
					t.Errorf("%s %v: stats %+v meet the legend's %+v", skin, size, st, l)
				}
			}
			for _, a := range tt.AccessAll() {
				if (strings.HasPrefix(a.Name, "↓ ") || strings.HasPrefix(a.Name, "今日")) && meets(a.Bounds, st) {
					t.Errorf("%s %v: %s %+v under the stats %+v", skin, size, a.Name, a.Bounds, st)
				}
			}
			if !tt.HasText("平均延迟") || !tt.HasText("3") {
				t.Errorf("%s %v: %q", skin, size, tt.Texts())
			}
			noUntracked(t, tt)
		}
	}
}

// What no group is known for has a row of its own, only while there is
// some, and the sites say why they are none.
func TestAnaUnsorted(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := fixtureUI()
		sp := fixtureSpent(time.Minute)
		u.hero.ana.spent.Set(sp)
		u.home.x.Set("traffic")
		tt := ui.NewTesterWith(u.view, 1060, 1100, ui.TesterOptions{Dark: dark})
		tt.Advance(2 * time.Second)
		if tt.HasText("未归类") {
			t.Errorf("未归类 with nothing unsorted: %q", tt.Texts())
		}
		sp.Unsorted = 333 << 20
		u.hero.ana.spent.Set(sp)
		u.tick.Update(func(t *Tick) { t.Down += 900000 })
		tt.Frame()
		tt.Advance(time.Second)
		if !tt.HasText("未归类") || !tt.HasText("333 MB") {
			t.Errorf("no 未归类 in %q", tt.Texts())
		}
		shot(t, tt, "ana-unsorted"+map[bool]string{true: "-dark"}[dark])
		sp.Hosts = nil
		u.hero.ana.spent.Set(sp)
		tt.Frame()
		tt.Advance(time.Second)
		if !tt.HasText("这段时间的连接都很快结束，分不出是哪些网站") {
			t.Errorf("no reason for no sites in %q", tt.Texts())
		}
		noUntracked(t, tt)
	}
}

// A second's bar is as tall as its speed: what no group is known for is in
// it, and what the groups carried is as it was.
func TestBarsHoldUnsorted(t *testing.T) {
	u := fixtureUI()
	p := palOf("paper", false)
	by := map[string]int64{"ai": 100, "media": 200}
	order, _, got := u.barColors(p, Tick{Down: 1000, ByRoute: by})
	var sum int64
	for _, id := range order {
		sum += got[id]
	}
	if sum != 1000 || got["ai"] != 100 || got["media"] != 200 || len(by) != 2 {
		t.Errorf("bars of %v are %v, %d in all", by, got, sum)
	}
}
