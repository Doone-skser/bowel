package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oboo/moho/internal/i18n"
)

// providersUIFixture is the window on the providers page, once the files
// it goes through are ported.
func providersUIFixture(t *testing.T) *UI {
	u := fixtureUI()
	provFixture(u)
	return u
}

// provFixture sets up the providers u shows: one expiring in 48 days, one
// in 5, one disabled that couldn't download.
func provFixture(u *UI) {
	u.page.Set("providers")
	u.editSnap(func(s *Snapshot) {
		s.Providers[0].Usage.Expire = time.Now().Add(48 * 24 * time.Hour).Unix()
		s.Providers[1].Usage.Expire = time.Now().Add(5 * 24 * time.Hour).Unix()
		s.Providers[3].Error = "订阅下载失败：403 Forbidden"
		s.Providers[3].Enabled = false
	})
}

// provParts makes the providers' parts build makes, over snapUI's
// snapshot set up as provFixture does, without the window around them.
func provParts(t *testing.T, w, h float32, build func(u *UI, p *pal)) (*UI, *ui.Tester) {
	t.Helper()
	u := snapUI()
	provFixture(u)
	return u, provPartsOf(u, w, h, build)
}

// provPartsOf is provParts over u as the test set it up.
func provPartsOf(u *UI, w, h float32, build func(u *UI, p *pal)) *ui.Tester {
	tt := ui.NewTester(func() {
		p := palette()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { build(u, p) })
	}, w, h)
	tt.Advance(time.Second)
	return tt
}

func TestProviderList(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := providersUIFixture(t)
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(time.Second)
		suffix := map[bool]string{false: "", true: "-dark"}[dark]
		shot(t, tt, "providers"+suffix)
		// The list: each source with what it has left and its nodes up;
		// the first shown, its quota, actions and nodes.
		for _, s := range []string{"全部更新", "服务商 A", "服务商 B", "本地节点", "自建 · 洛杉矶 VPS", "已停用", "朋友分享的专线", "48 天", "5 天", "4/5",
			"更新于 10 分钟前", "每 12 小时", "更多", "更新", "测速", "启用",
			"出口位置", "香港 03 IPLC", "实测", "按名称", "Shadowsocks", "其他流量", "流媒体", "41 ms", "超时", "还有 37 个节点…"} {
			if !tt.HasText(s) {
				t.Errorf("page lacks %q: %q", s, tt.Texts())
			}
		}
		if u.prov.open.Peek() != "a" {
			t.Fatalf("open = %q, want the first listed", u.prov.open.Peek())
		}
		if dark {
			continue
		}

		// Another source, chosen in the list: its own head; a disabled one
		// says why it has no nodes, and its error. A node link has no
		// quota, so it claims none.
		if err := tt.Click("朋友分享的专线"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if u.prov.open.Peek() != "d" || !tt.HasText("订阅下载失败：403 Forbidden") || hasTextPart(tt, "不限流量") {
			t.Errorf("chose %q: %q", u.prov.open.Peek(), tt.Texts())
		}
		if err := tt.Click("服务商 A"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)

		// The quota opens its numbers.
		if err := tt.Click("剩余流量"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		for _, s := range []string{"/ 100 GB", "69%", "31.0 GB", "到期"} {
			if !tt.HasText(s) {
				t.Errorf("quota lacks %q: %q", s, tt.Texts())
			}
		}
		shot(t, tt, "providers-gauge")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)

		// The auto-update interval opens its options.
		// They are the system's menu, which takes Escape itself.
		openMenu(t, tt, "每 12 小时")
		if !slices.Contains(tt.Menu(), "每 24 小时") || u.prov.open.Peek() != "a" {
			t.Errorf("auto-update options did not open: open=%q %q", u.prov.open.Peek(), tt.Menu())
		}
		shot(t, tt, "providers-auto")
		tt.CloseMenu()
		tt.Advance(time.Second)

		// Pressing the name renames it, in a small input.
		if err := tt.Click("重命名"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if u.prov.renaming.Peek() != "a" || !tt.HasText("回车保存 · Esc 取消") || !tt.Focused("名称") {
			t.Errorf("rename did not start: %q", tt.Texts())
		}
		tt.Type(" 新")
		tt.Frame()
		shot(t, tt, "providers-rename")
		if u.prov.newName.Peek() != "服务商 A 新" {
			t.Errorf("typed name = %q", u.prov.newName.Peek())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		if u.prov.renaming.Peek() != "" || tt.HasText("回车保存 · Esc 取消") {
			t.Errorf("Escape did not end renaming")
		}
		if u.prov.open.Peek() != "a" {
			t.Errorf("Escape while renaming left the source")
		}

		// 更多 says where it comes from, and has 分享 and 删除; 删除 asks in
		// a dialog what it takes with it; 取消 leaves it.
		openMenu(t, tt, "更多")
		more := tt.Menu()
		for _, s := range []string{"订阅 · https://sub.example-a.com/…", "重命名", "分享", "删除"} {
			if !slices.Contains(more, s) {
				t.Errorf("更多 lacks %q: %q", s, more)
			}
		}
		if slices.ContainsFunc(more, func(s string) bool { return strings.Contains(s, "仅使用节点") }) {
			t.Errorf("a list of nodes offers a config's routing: %q", more)
		}
		// 重命名 there does what pressing the name does (#588).
		if err := tt.ChooseMenuItem("重命名"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if u.prov.renaming.Peek() != "a" || u.prov.newName.Peek() != "服务商 A" || !tt.Focused("名称") {
			t.Errorf("更多's 重命名 did not start renaming: %q %q", u.prov.renaming.Peek(), u.prov.newName.Peek())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		openMenu(t, tt, "更多")
		if err := tt.ChooseMenuItem("删除"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(time.Second)
		for _, s := range []string{"删除「服务商 A」？", "会影响", "取消"} {
			if !tt.HasText(s) {
				t.Errorf("delete dialog lacks %q: %q", s, tt.Texts())
			}
		}
		shot(t, tt, "providers-confirm")
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if u.prov.delOpen.Peek() || tt.HasText("删除「服务商 A」？") {
			t.Errorf("取消 did not close the dialog")
		}

		// Updating shimmers.
		u.editSnap(func(s *Snapshot) { s.Pending = []string{"providers", "provider:c"} })
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		if !tt.HasText("正在更新…") || !tt.HasText("正在更新…") {
			t.Errorf("pending lacks its words: %q", tt.Texts())
		}
		shot(t, tt, "providers-updating")
	}
}

// The node table: keywords (any of several), states and regions to tick,
// columns to sort by, groups to fold and tick at once.
// provHeadParts is the chosen source's quota, when it was updated, its
// interval and its actions, as its head shows them.
func provHeadParts(u *UI, p *pal) {
	cur := ui.NewMemoFunc(u.provCur, provSame[ProviderView])
	busy := ui.NewMemo(func() bool { return u.provBusy(cur.Get()) })
	ui.Dynamic(func() {
		pv, busy := cur.Get(), busy.Get()
		ui.Row().Style(style.Gap(12)).Children(func() {
			u.provGauge(p, pv)
			u.provMeta(p, pv, busy)
			u.provActions(p, pv, busy)
		})
	})
}

// TestProviderSide is the list beside a source: each with what it has
// left, and choosing one shows its own.
func TestProviderSide(t *testing.T) {
	u, tt := provParts(t, 1060, 760, func(u *UI, p *pal) {
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			u.provSide(p, false, false)
			provHeadParts(u, p)
		})
	})
	u.prov.open.Set("a")
	tt.Frame()
	for _, s := range []string{"全部更新", "服务商 A", "服务商 B", "本地节点", "自建 · 洛杉矶 VPS", "已停用", "朋友分享的专线", "48 天", "5 天"} {
		if !tt.HasText(s) {
			t.Errorf("side lacks %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("朋友分享的专线"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.prov.open.Peek() != "d" || hasTextPart(tt, "不限流量") {
		t.Errorf("chose %q: %q", u.prov.open.Peek(), tt.Texts())
	}
	noUntracked(t, tt)
}

func TestProviderSideResize(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	initial := u.prov.sideW.Peek()
	tt.Drag(ui.Point{X: initial - .5, Y: 400}, ui.Point{X: initial + 99.5, Y: 400})
	tt.Frame()
	if got := u.prov.sideW.Peek(); got != initial+100 {
		t.Fatalf("dragged width = %v, want %v", got, initial+100)
	}
	shot(t, tt, "providers-resized")
	tt.ClickCount(ui.Point{X: initial + 99.5, Y: 400}, 2)
	tt.Frame()
	if got := u.prov.sideW.Peek(); got != initial {
		t.Fatalf("double-click width = %v, want %v", got, initial)
	}
}

func TestProviderSideWidthPersistence(t *testing.T) {
	dir := t.TempDir()
	u := providersUIFixture(t)
	u.prov.widthDir = dir
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	u.prov.sideW.Set(320)
	tt.Advance(time.Second)
	if got := newProvidersUI(&App{dataDir: dir}).sideW.Peek(); got != 320 {
		t.Fatalf("restored width = %v, want 320", got)
	}
}

// TestProviderHead is a source's quota, which opens its numbers, its
// interval and 更多, which says where it comes from; and its words while
// it updates.
func TestProviderHead(t *testing.T) {
	u, tt := provParts(t, 1060, 760, provHeadParts)
	u.prov.open.Set("a")
	tt.Frame()
	for _, s := range []string{"更新于 10 分钟前", "每 12 小时", "更多", "更新", "测速"} {
		if !tt.HasText(s) {
			t.Errorf("head lacks %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("剩余流量"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	for _, s := range []string{"/ 100 GB", "69%", "31.0 GB", "到期"} {
		if !tt.HasText(s) {
			t.Errorf("quota lacks %q: %q", s, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if m := provMenu(t, tt, "每 12 小时"); !slices.Contains(m, "每 24 小时") {
		t.Errorf("auto-update options: %q", m)
	}
	more := provMenu(t, tt, "更多")
	for _, s := range []string{"订阅 · https://sub.example-a.com/…", "分享", "删除"} {
		if !slices.Contains(more, s) {
			t.Errorf("更多 lacks %q: %q", s, more)
		}
	}
	u.prov.open.Set("d")
	tt.Frame()
	if hasTextPart(tt, "不限流量") {
		t.Errorf("d: %q", tt.Texts())
	}
	u.prov.open.Set("a")
	u.editSnap(func(s *Snapshot) { s.Pending = []string{"provider:a"} })
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("正在更新…") {
		t.Errorf("pending lacks its words: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestProviderRegionLabel(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	u.prov.regions.Set(map[string]bool{"JP": true})
	tt.Advance(time.Second)
	if tt.HasText("JP · 日本") || !tt.HasText("日本") {
		t.Fatal("collapsed filter should show the name only")
	}
	if err := tt.Click("全部地区"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("JP · 日本") {
		t.Fatal("open region filter should show both code and name")
	}
}

// TestProviderRegionNameWhole: at the window's smallest, the open region
// filter shows the longest name whole beside its code and a count of
// three digits, in every skin's own face: not AE · United Arab Emi….
func TestProviderRegionNameWhole(t *testing.T) {
	defer i18n.Set("zh")
	i18n.Set("en")
	const word, count = "AE · United Arab Emirates", "120"
	for _, id := range []string{"paper", "blueprint", "phosphor", "machine"} {
		u, dark := skinned(providersUIFixture(t), id)
		u.editSnap(func(s *Snapshot) {
			for i := range s.Nodes {
				if s.Nodes[i].Display != "香港 03 IPLC" {
					continue
				}
				n := s.Nodes[i]
				n.Where = Located{Place: &Place{Country: "AE", City: "迪拜", Flag: "🇦🇪"}, Source: "probe"}
				s.Nodes[i] = n
				for k := range 119 {
					n.Name = fmt.Sprintf("ae-%d", k)
					s.Nodes = append(s.Nodes, n)
				}
				break
			}
		})
		p := palOf(id, dark)
		tt := ui.NewTesterWith(u.view, 960, 660, ui.TesterOptions{Dark: dark})
		tt.Advance(2 * time.Second)
		if err := tt.Click("All regions"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		shot(t, tt, "providers-regions-en-"+id)
		row, ok := tt.Find(word) // the option, named by its text
		n, ok2 := tt.Find(count)
		if !ok || !ok2 {
			t.Fatalf("%s: no %s with %s among %q", id, word, count, tt.Texts())
		}
		// The name has what the padding, the box, the flag and the gaps
		// after each leave before the count.
		got := n.X - 9 - (row.X + 8 + 14 + 9 + 14 + 9)
		face := style.Of(style.FontSize(12.5))
		if p.font != "" {
			face = style.Of(style.FontSize(12.5), style.Font(p.font))
		}
		if need := ui.ShapeText(word, face, 0).Width; got < need-0.5 {
			t.Errorf("%s: %s is %.1f wide, it needs %.1f: cut short", id, word, got, need)
		}
		if row.X < 0 || row.X+row.W > 960 {
			t.Errorf("%s: the filter runs off the window: %v", id, row)
		}
		tt.Close()
	}
}

func TestProviderTable(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	rows := func() (n int) {
		for _, s := range []string{"香港 03 IPLC", "香港 02", "东京 01", "东京 02", "新加坡 01"} {
			if tt.HasText(s) {
				n++
			}
		}
		return n
	}
	u.prov.q.Set("东京，新加坡")
	tt.Frame()
	tt.Advance(time.Second)
	if n := rows(); n != 3 || tt.HasText("香港 02") {
		t.Errorf("keywords 东京，新加坡 show %d rows: %q", n, tt.Texts())
	}
	u.prov.q.Set("")

	// States: all ticked at first; unticking one keeps the others.
	if err := tt.Click("全部状态"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	shot(t, tt, "providers-states")
	if err := tt.Click("不通"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if st := u.prov.states.Peek(); st[stBad] || !st[stGood] || tt.HasText("东京 02") {
		t.Errorf("unticking 不通: %v %q", st, tt.Texts())
	}
	if err := tt.Click("不通"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if st := u.prov.states.Peek(); st != nil {
		t.Errorf("ticking all back leaves a filter: %v", st)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)

	// Sorting by delay: the fastest first, then the other way, then none.
	order := func() []string {
		var ys []float32
		names := []string{"香港 03 IPLC", "香港 02", "东京 01", "新加坡 01"}
		for _, n := range names {
			r, _ := tt.Find(n)
			ys = append(ys, r.Y)
		}
		out := slices.Clone(names)
		slices.SortStableFunc(out, func(a, b string) int {
			return int(ys[slices.Index(names, a)] - ys[slices.Index(names, b)])
		})
		return out
	}
	if err := tt.Click("延迟"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if got := order(); got[0] != "香港 03 IPLC" || got[3] != "新加坡 01" {
		t.Errorf("sorted up: %v", got)
	}
	tt.Click("延迟")
	tt.Advance(time.Second)
	if got := order(); got[0] != "新加坡 01" {
		t.Errorf("sorted down: %v", got)
	}
	tt.Click("延迟")
	tt.Advance(time.Second)
	if c := u.prov.sortCol.Peek(); c != "" {
		t.Errorf("a third press keeps the sort: %q", c)
	}

	// Grouped by place, a group folds; its tick stands for its nodes.
	u.prov.group.Set("place")
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "providers-grouped")
	if !tt.HasText("日本") || !tt.HasText("2 个 · 1 可用") {
		t.Errorf("grouped: %q", tt.Texts())
	}
	if err := tt.Click("日本"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.HasText("东京 01") {
		t.Errorf("folded group shows its nodes")
	}
}

// TestProviderGroupPicked chooses each grouping from 分组's menu, as a
// person does: the choice lands while the frame builds, after the rows
// were sorted, so the table must draw the frame with one grouping
// throughout or it draws a group twice (a duplicate key, which the
// Tester panics on).
func TestProviderGroupPicked(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	want := map[string]string{"按出口位置": "place", "按协议": "proto", "按延迟": "ms", "不分组": ""}
	cur := "不分组"
	for _, w := range []string{"按出口位置", "按协议", "按延迟", "按出口位置", "不分组"} {
		choose(t, tt, cur, w)
		cur = w
		tt.Advance(time.Second)
		if g := u.prov.group.Peek(); g != want[w] {
			t.Errorf("picked %s: group = %q", w, g)
		}
	}
}
func TestProviderAddBar(t *testing.T) {
	u, tt := provParts(t, 1060, 760, func(u *UI, p *pal) {
		u.provPaste()
		u.provAddBar(p)
	})
	if tt.HasText("自动识别") {
		t.Error("the add bar explains itself: its placeholder says what goes in")
	}

	// ⌘V outside the input pastes into it.
	tt.SetClipboard("https://sub.example.org/link/abc123?clash=1\n")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Advance(time.Second)
	if in := u.prov.input.Peek(); in != "https://sub.example.org/link/abc123?clash=1" {
		t.Fatalf("paste gave %q", in)
	}
	if !tt.HasText("订阅") || !tt.HasText("· sub.example.org，回车添加") {
		t.Errorf("subscription not detected: %q", tt.Texts())
	}
	if !tt.Focused("添加提供商") {
		t.Errorf("the input does not have the focus")
	}
	shot(t, tt, "providers-add-sub")

	u.prov.input.Set("vmess://eyJhZGQiOiJoay5leGFtcGxlLmNvbSJ9\ntrojan://pw@jp.example.com:443#东京\nhysteria2://pw@us.example.com:443#洛杉矶")
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("节点链接") || !tt.HasText("· 3 个节点（vmess · trojan · hysteria2）") {
		t.Errorf("links not detected: %q", tt.Texts())
	}
	shot(t, tt, "providers-add-links")

	u.prov.input.Set("proxies:\n  - name: a\n    type: ss")
	tt.Frame()
	if !tt.HasText("本地文件") {
		t.Errorf("yaml not detected: %q", tt.Texts())
	}
	u.prov.input.Set("hello")
	tt.Frame()
	if !tt.HasText("无法识别：请粘贴订阅链接、节点链接或 Clash 配置") {
		t.Errorf("junk not refused: %q", tt.Texts())
	}

	// A detector set by the test is used.
	u.prov.detect = func(string) (string, error) { return "file", nil }
	u.prov.input.Set("anything")
	tt.Frame()
	if !tt.HasText("本地文件") {
		t.Errorf("detector not used: %q", tt.Texts())
	}

	// Adding while pending shimmers.
	u.editSnap(func(s *Snapshot) { s.Pending = []string{"add"} })
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("添加中…") {
		t.Errorf("adding lacks its word: %q", tt.Texts())
	}
	shot(t, tt, "providers-adding")
	noUntracked(t, tt)
}

func TestProviderEmpty(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := fixtureUI()
		u.page.Set("providers")
		u.editSnap(func(s *Snapshot) { s.Providers = nil })
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(time.Second)
		for _, s := range []string{"还没有节点来源", "订阅", "节点链接", "本地文件", "trojan://password@hk.example.com:443#香港 01"} {
			if !tt.HasText(s) {
				t.Errorf("empty state lacks %q: %q", s, tt.Texts())
			}
		}
		if tt.HasText("全部更新") {
			t.Errorf("empty state offers 全部更新")
		}
		if !tt.Focused("添加提供商") {
			t.Errorf("the input does not have the focus")
		}
		shot(t, tt, "providers-empty"+map[bool]string{false: "", true: "-dark"}[dark])
	}
}

// Rows come and go with the snapshot.
func TestProviderRowsAnimate(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	gone := u.snap.Peek().Providers[1]
	u.editSnap(func(s *Snapshot) { s.Providers = append(s.Providers[:1:1], s.Providers[2:]...) })
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	shot(t, tt, "providers-row-leaving")
	tt.Advance(time.Second)
	if hasExact(tt, "服务商 B") {
		t.Errorf("removed row stays: %q", tt.Texts())
	}
	u.editSnap(func(s *Snapshot) { s.Providers = append(s.Providers, gone) })
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("服务商 B") {
		t.Errorf("added row missing")
	}
}

// A subscription whose nodes are untested says so, instead of a row of
// stubs; and the row fits in English.
func TestProviderRowUntestedEn(t *testing.T) {
	i18n.Set("en")
	defer i18n.Set("zh")
	u := providersUIFixture(t)
	u.editSnap(func(s *Snapshot) {
		for i := range s.Nodes {
			if s.Nodes[i].Provider == "a" {
				s.Nodes[i].Tested, s.Nodes[i].Delay = false, 0
			}
		}
	})
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: true})
	tt.Advance(time.Second)
	shot(t, tt, "providers-en-untested")
	for _, s := range []string{"Not tested", "Auto-update", "Every 12 h", "Update", "Enabled", "More", "Test"} {
		if !tt.HasText(s) {
			t.Errorf("page lacks %q: %q", s, tt.Texts())
		}
	}
}

// Each node has a tick for whether it is in use; a node taken out of use
// stays in the table, unticked, to be brought back (#160).
func TestProviderHiddenNodes(t *testing.T) {
	u := providersUIFixture(t)
	u.prov.open.Set("a")
	u.editSnap(func(s *Snapshot) { s.Providers[0].Hidden = []string{"日本 99 已删"} })
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	shot(t, tt, "providers-hidden")
	if !tt.HasText("日本 99 已删") {
		t.Errorf("the node out of use is not listed: %q", tt.Texts())
	}
	if err := tt.Click("不再使用：路由组不会选它，订阅更新后仍保持"); err != nil {
		t.Errorf("no tick to take a node out of use: %v", err)
	}
	if err := tt.Click("恢复使用"); err != nil {
		t.Error(err)
	}
	u.prov.states.Set(map[string]bool{stOff: true})
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("日本 99 已删") || tt.HasText("香港 02") {
		t.Errorf("不使用 alone: %q", tt.Texts())
	}
	u.prov.states.Set(nil)
	u.editSnap(func(s *Snapshot) { s.Providers[0].Hidden = nil })
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("日本 99 已删") {
		t.Error("the node brought back is still listed out of use")
	}
}

// The nodes of a config's own proxy-providers are listed, with no tick: it
// isn't bowel's to take them out of use (#615).
func TestProviderConfigNodes(t *testing.T) {
	tick := "不再使用：路由组不会选它，订阅更新后仍保持"
	for _, phone := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			u := snapUI()
			provFixture(u)
			u.prov.open.Set("a")
			u.editSnap(func(s *Snapshot) {
				for i := range s.Nodes {
					s.Nodes[i].FromConfig = all && s.Nodes[i].Provider == "a"
				}
			})
			cur := func() ProviderView { return u.providerView("a") }
			tt := provPartsOf(u, 1060, 760, func(u *UI, p *pal) {
				if memo := ui.NewMemoFunc(cur, provSame); phone {
					u.provPhoneNodes(p, memo)
				} else {
					u.provTable(p, memo)
				}
			})
			if !tt.HasText("香港 03 IPLC") {
				t.Errorf("phone %v, all %v: the nodes are not listed: %q", phone, all, tt.Texts())
			}
			if err := tt.Click(tick); (err != nil) != all {
				t.Errorf("phone %v, all %v: a node's tick: %v", phone, all, err)
			}
		}
	}
}

// 测速 opens what to test on: the routes' main targets. While the test
// runs it is 停止; a disabled source has none.
func TestProviderRowTest(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	openMenu(t, tt, "测速")
	for _, s := range []string{"检测连通性", "AI 服务可用性", "流媒体可用性", "开发可用性", "测 42 个节点"} {
		if !slices.Contains(tt.Menu(), s) {
			t.Errorf("targets lack %q: %q", s, tt.Menu())
		}
	}
	if slices.Contains(tt.Menu(), "直连可用性") {
		t.Errorf("a direct route is offered")
	}
	shot(t, tt, "providers-test-targets")
	if err := tt.ChooseMenuItem("AI 服务可用性"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if u.prov.tid.Peek() != "ai" || tt.Menu() != nil || !tt.HasText("AI 服务") {
		t.Errorf("after choosing AI: tid=%q menu=%q", u.prov.tid.Peek(), tt.Menu())
	}
	u.editSnap(func(s *Snapshot) { s.Pending = append(s.Pending, "test-provider:a") })
	tt.Frame()
	tt.Advance(time.Second)
	if !hasExact(tt, "停止") || hasExact(tt, "测速") {
		t.Errorf("a source being tested doesn't say so: %q", tt.Texts())
	}
	shot(t, tt, "providers-testing")
	u.prov.open.Set("d")
	u.editSnap(func(s *Snapshot) { s.Providers[3].Enabled = false })
	tt.Frame()
	tt.Advance(time.Second)
	if hasExact(tt, "测速") || hasExact(tt, "停止") {
		t.Errorf("a disabled source offers 测速")
	}
}

// TestProviderUsedByFits: a node many routes use lists as many as its
// column has room for and a +N for the rest, which names them all, so a
// narrow window doesn't put the names past the table (issue 265).
func TestProviderUsedByFits(t *testing.T) {
	for _, tc := range []struct {
		w     int
		large bool
	}{{960, false}, {1600, false}, {960, true}, {1600, true}} {
		w := tc.w
		u := providersUIFixture(t)
		var names []string
		u.editSnap(func(s *Snapshot) {
			s.Settings.LargeText = tc.large
			node := s.Nodes[0]
			s.Nodes[0].Ping = 777
			for i := range s.Routes {
				if r := &s.Routes[i]; !r.Direct {
					r.Node = node.Name
					names = append(names, r.Name)
				}
			}
		})
		u.prov.open.Set("a")
		tt := ui.NewTester(u.view, float32(w), 760)
		defer tt.Close()
		tt.Advance(time.Second)
		tt.Frame()
		id := fmt.Sprintf("providers-used-by-%v", w)
		if tc.large {
			id += "-large"
		}
		shot(t, tt, id)
		ping, ok := tt.Find("777 ms")
		if !ok {
			t.Fatalf("%v: no Ping 777 ms: %q", w, tt.Texts())
		}
		_ = ping
		right := float32(w - 26 - 4) // the table's right edge
		shown := 0
		for _, n := range names {
			r, ok := tt.Find(n)
			if !ok || r.Y > ping.Y+ping.H || r.Y+r.H < ping.Y {
				continue
			}
			shown++
			if r.X+r.W > right {
				t.Errorf("%v: %s ends at %v, past the table at %v", w, n, r.X+r.W, right)
			}
		}
		rest := len(names) - shown
		more, ok := tt.Find(fmt.Sprintf("+%d", rest))
		switch {
		case rest == 0 && w == 960:
			t.Errorf("%v: all %d routes shown, none collapsed", w, len(names))
		case rest > 0 && w == 1600 && !tc.large:
			t.Errorf("%v: only %d of %d routes shown", w, shown, len(names))
		case rest > 0 && !ok:
			t.Errorf("%v: %d routes shown, no +%d: %q", w, shown, rest, tt.Texts())
		case rest > 0 && more.X+more.W > right:
			t.Errorf("%v: +%d ends at %v, past the table at %v", w, rest, more.X+more.W, right)
		}
		if rest == 0 {
			continue
		}
		// Pointing at the +N names every route that uses the node.
		tt.MoveTo(ui.Point{X: more.X + more.W/2, Y: more.Y + more.H/2})
		tt.Advance(2 * time.Second)
		shot(t, tt, id+"-tip")
		if all := strings.Join(names, "、"); !tt.HasText(all) {
			t.Errorf("%v: pointing at +%d doesn't show %q: %q", w, rest, all, tt.Texts())
		}
	}
}

// TestProviderRowsDrag (#272): a provider dragged by its left edge onto
// another takes its place, at once in the list; dragged by its middle, it
// stays (a finger there scrolls the list); a click still chooses one.
func TestProviderRowsDrag(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	ids := func() []string {
		var out []string
		for _, pv := range u.snap.Peek().Providers {
			out = append(out, pv.ID)
		}
		return out
	}
	was := ids()
	if len(was) < 3 {
		t.Fatalf("the fixture has %d providers", len(was))
	}
	open := u.prov.open.Peek()
	dragOnto(t, tt, "服务商 B", "服务商 A")
	tt.Advance(time.Second)
	if !slices.Equal(ids(), was) {
		t.Fatalf("dragging the middle of one reordered: %v, was %v", ids(), was)
	}
	dragByGrip(t, tt, "服务商 B", "服务商 A")
	tt.Advance(time.Second)
	moved := ids()
	if moved[0] != was[1] || moved[1] != was[0] {
		t.Errorf("after dragging the second onto the first: %v, was %v", moved, was)
	}
	if got := u.prov.open.Peek(); got != open {
		t.Errorf("a drag chose %q", got)
	}
	a, _ := tt.Find("服务商 A")
	b, _ := tt.Find("服务商 B")
	if b.Y >= a.Y {
		t.Error("the moved one isn't listed first")
	}
	shot(t, tt, "providers-dragged")
}

// hasExact says whether a text on screen is s, not one that has s in it.
func hasExact(tt *ui.Tester, s string) bool {
	return slices.Contains(tt.Texts(), s)
}
