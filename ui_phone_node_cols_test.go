package main

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/routes"
)

// phoneNameRoom is the least a node's name has on a phone's line: about
// a dozen letters at its size, the region and a word after it (TG #1217:
// "[] DE…" said neither).
const phoneNameRoom = 100

const (
	rowLong   = "日本 03 家宽 长名字 IPv6 解锁流媒体 备用线路"
	rowNoPing = "韩国 01"
	rowDown   = "美国 01"
	rowOff    = "停用 99"
	rowChain  = "新加坡 组合"
	rowUsed   = "日本 02"
	rowByName = "美国 02"
	rowLost   = "专线 07"
	rowNew    = "新节点"
)

// phoneRowsUI has a source with a node of every kind a phone's row tells
// apart, no two with the same number.
func phoneRowsUI(t *testing.T, large bool) *UI {
	t.Helper()
	clear(phoneSheets)
	u := fixtureUI()
	place := func(cc, city, flag string) *Place { return &Place{Country: cc, City: city, Flag: flag} }
	node := func(name, typ string, delay, ping int, p *Place, src string, hist ...int) NodeView {
		return NodeView{Name: name + "‹a", Display: name, Provider: "a", Type: typ, Delay: delay, Tested: true, Ping: ping, History: hist, Where: Located{Place: p, Source: src}}
	}
	jp, us := place("JP", "东京", "🇯🇵"), place("US", "圣何塞", "🇺🇸")
	nodes := []NodeView{
		node(rowUsed, "Hysteria2", 89, 222, jp, "probe", 240, 0, 230, 92, 90, 88, 89),
		node(rowLong, "Shadowsocks", 172, 193, jp, "probe", 260, 255, 150, 520, 0, 172),
		node(rowNoPing, "Hysteria2", 127, 0, place("KR", "首尔", "🇰🇷"), "probe", 120, 0, 125),
		node(rowDown, "Hysteria2", 0, 191, us, "probe", 210, 0, 0, 0),
		node(rowByName, "Trojan", 1281, 1333, place("US", "洛杉矶", "🇺🇸"), "name", 0, 900, 1100, 1281),
		node(rowChain, "VLESS", 143, 0, place("SG", "新加坡", "🇸🇬"), "probe", 140, 141),
		node(rowLost, "VLESS", 212, 58, nil, "unknown"),
		node(rowNew, "Hysteria2", 0, 0, nil, "locating"),
	}
	nodes[5].Composite = true
	nodes[7].Tested = false
	u.editSnap(func(s *Snapshot) {
		s.Settings.LargeText = large
		s.Nodes = nodes
		s.Providers = s.Providers[:1]
		s.Providers[0].Nodes, s.Providers[0].Hidden = len(nodes), []string{rowOff}
		for i := range s.Routes {
			if s.Routes[i].Node != "" {
				s.Routes[i].Node = nodes[0].Name
			}
		}
		s.Exit = &Exit{Node: nodes[0].Name}
		s.Settings.Routing.ChangePolicy("ai", func(q *routes.Policy) {
			q.Mode = routes.ModeOrder
			for _, n := range nodes {
				q.Order = append(q.Order, n.Name)
			}
		})
	})
	return u
}

// phoneRowsPage opens one of the phone's lists of nodes: a source's, or a
// route group's in 自动最快 or 顺序选择.
func phoneRowsPage(t *testing.T, page string, w, h float32, large bool) (*UI, *ui.Tester, *ui.Context) {
	t.Helper()
	u := phoneRowsUI(t, large)
	if page == "provider" {
		u.page.Set("providers")
	}
	var window *ui.Context
	tt := ui.NewTester(func() {
		window = ui.Current()
		u.view()
	}, w, h)
	tt.SetInsets(32, 0, 16, 0)
	phoneSettle(tt)
	switch page {
	case "provider":
		if err := tt.Click("服务商 A"); err != nil {
			t.Fatal(err)
		}
	case "auto":
		u.phoneOpenCell("routes", "media")
	case "order":
		u.phoneOpenCell("routes", "ai")
	}
	u.cellTab().Set("")
	phoneSettle(tt)
	return u, tt, window
}

// phoneNumbers are a row's two numbers as they show, "" for none.
func phoneNumbers(n NodeView) (via, ping string) {
	if n.Tested {
		via = fmtDelay(n)
	}
	if n.Ping > 0 {
		ping = fmtMs(n.Ping, true)
	}
	return via, ping
}

// TG #1308: on a phone every node's row is as high as the next, and its
// two numbers stand in one column, right-aligned, whatever the node has:
// a long name, no Ping, a test that failed, out of use, composite, in use,
// located by its name. At text a quarter larger too, where the rows grow
// together.
func TestPhoneNodeRowsAlike(t *testing.T) {
	for _, page := range []string{"provider", "auto", "order"} {
		for _, w := range []float32{320, 360, 412} {
			for _, large := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s-%v-%v", page, w, large), func(t *testing.T) {
					u, tt, window := phoneRowsPage(t, page, w, 2400, large)
					phoneShots(t, tt, fmt.Sprintf("rows-%s-%v-%v", page, w, large))
					scale := float32(1)
					if large {
						scale = largeTextScale
					}
					type row struct {
						n    NodeView
						name ui.Rect
					}
					var rows []row
					for _, n := range u.snap.Peek().Nodes {
						r, ok := tt.Find(n.Display)
						if !ok {
							t.Fatalf("no row of %q: %q", n.Display, tt.Texts())
						}
						rows = append(rows, row{n, r})
					}
					if page == "provider" {
						r, ok := tt.Find(rowOff)
						if !ok {
							t.Fatalf("no row of %q: %q", rowOff, tt.Texts())
						}
						rows = append(rows, row{NodeView{Display: rowOff}, r})
					}
					slices.SortFunc(rows, func(a, b row) int { return int(a.name.Y - b.name.Y) })
					img := tt.Image()
					// drawnTo is where what is drawn in r ends, at the right.
					drawnTo := func(r ui.Rect) float32 {
						s := float32(img.Bounds().Dx()) / w
						bg := img.At(int(r.X*s), int(r.Y*s))
						for x := int((r.X+r.W)*s) - 1; x > int(r.X*s); x-- {
							for y := int(r.Y * s); y < int((r.Y+r.H)*s); y++ {
								if img.At(x, y) != bg {
									return float32(x+1) / s
								}
							}
						}
						return r.X
					}
					high := rows[1].name.Y - rows[0].name.Y
					right := float32(0)
					for i, r := range rows {
						if i > 0 {
							if got := r.name.Y - rows[i-1].name.Y; abs32(got-high) > .5 {
								t.Errorf("the row of %q is %v high, the first %v", rows[i-1].n.Display, got, high)
							}
						}
						via, ping := phoneNumbers(r.n)
						for _, num := range []string{via, ping} {
							if num == "" {
								continue
							}
							b, ok := tt.Find(num)
							if !ok {
								t.Errorf("%q has no %s", r.n.Display, num)
								continue
							}
							if right == 0 {
								right = b.X + b.W
							}
							if abs32(b.X+b.W-right) > .5 {
								t.Errorf("%q's %s ends at %v, the column at %v", r.n.Display, num, b.X+b.W, right)
							}
							if end := drawnTo(b); right-end > 4 {
								t.Errorf("%q's %s is drawn to %v, the column ends at %v", r.n.Display, num, end, right)
							}
							if b.X < 0 || b.X+b.W > w {
								t.Errorf("%q's %s runs off the screen: %v", r.n.Display, num, b)
							}
							if !b.Intersect(r.name).Empty() {
								t.Errorf("%q's %s lies over its name: %v, %v", r.n.Display, num, b, r.name)
							}
							size := float32(phoneNodeSmall)
							if num == via && r.n.Delay > 0 {
								size = phoneNodeBig
							}
							if need := window.ShapeText(num, style.Of(style.FontSize(size*scale), style.FontFeatures("tnum")), 0).Width; b.W < need-.5 {
								t.Errorf("%q's %s is %v wide, it needs %v: cut short", r.n.Display, num, b.W, need)
							}
						}
						if via != "" && ping != "" {
							a, _ := tt.Find(via)
							b, _ := tt.Find(ping)
							if !a.Intersect(b).Empty() || b.Y < a.Y {
								t.Errorf("%q: Ping %v isn't under the delay %v", r.n.Display, b, a)
							}
						}
					}
					// What isn't known keeps its place, a failure and a node
					// out of use are said in words, and measured goes without
					// saying.
					for s, want := range map[string]bool{"直连 Ping —": true, "超时": true, "在用": true, "按名称": true, "位置未知": true, "定位中": true, "不使用": page == "provider", "实测": false} {
						if tt.HasExactText(s) != want {
							t.Errorf("%q shows: %v, want %v: %q", s, !want, want, tt.Texts())
						}
					}
					city, ok := tt.Find("洛杉矶")
					by, ok2 := tt.Find("按名称")
					if !ok || !ok2 || !city.Intersect(by).Empty() {
						t.Errorf("按名称 lies over the place: %v, %v", by, city)
					}
					noUntracked(t, tt)
				})
			}
		}
	}
}

// A node's name keeps its room on a phone (TG #1217), with the actions of
// 顺序选择 beside it too at the usual widths.
func TestPhoneNodeNameRoom(t *testing.T) {
	for _, page := range []string{"provider", "auto", "order"} {
		for _, w := range []float32{360, 412} {
			_, tt, _ := phoneRowsPage(t, page, w, 2400, false)
			if r, ok := tt.Find(rowLong); !ok || r.W < phoneNameRoom {
				t.Errorf("%s %v: %q has %v wide, under %v", page, w, rowLong, r.W, phoneNameRoom)
			}
		}
	}
}

// The two numbers are named once, over them (TG #1214), and stay named as
// the rows scroll under.
func TestPhoneNodeHeadStays(t *testing.T) {
	for _, page := range []string{"provider", "auto"} {
		u, tt, _ := phoneRowsPage(t, page, 360, 640, false)
		u.editSnap(func(s *Snapshot) {
			for i := range 60 {
				n := s.Nodes[0]
				n.Display = fmt.Sprintf("加 %02d", i)
				n.Name = n.Display + "‹a"
				n.Delay = 300 + i
				s.Nodes = append(s.Nodes, n)
			}
		})
		u.home.sortBy.Set("source") // the sort names its order too
		phoneSettle(tt)
		for _, s := range []string{"经节点", "直连 Ping"} {
			n := 0
			for _, v := range tt.Texts() {
				if v == s {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s: %q is said %d times", page, s, n)
			}
		}
		for range 12 {
			tt.Scroll(ui.Point{X: 180, Y: 400}, 0, 200)
			tt.Frame()
		}
		phoneSettle(tt)
		phoneShots(t, tt, "head-"+page)
		via, ok := tt.Find("经节点")
		ping, ok2 := tt.Find("直连 Ping")
		if !ok || !ok2 || via.Y < 0 || via.Y > 300 || ping.Y <= via.Y {
			t.Fatalf("%s: scrolled, the names are at %v and %v", page, via, ping)
		}
		over := 0
		for i := range 60 {
			s := fmt.Sprintf("%d ms", 300+i)
			r, ok := tt.Find(s)
			if !ok || r.Y+r.H < ping.Y || r.Y > 600 {
				continue
			}
			over++
			if abs32(r.X+r.W-via.X-via.W) > .5 || abs32(r.X+r.W-ping.X-ping.W) > .5 {
				t.Errorf("%s: %s ends at %v, its name at %v and Ping's at %v", page, s, r.X+r.W, via.X+via.W, ping.X+ping.W)
			}
		}
		if over < 3 {
			t.Errorf("%s: %d rows under the names", page, over)
		}
	}
}

// The picker's head opens the orders, and one chosen orders the nodes.
func TestPhonePickerSort(t *testing.T) {
	u, tt, _ := phoneRowsPage(t, "auto", 360, 800, false)
	if err := tt.Click("排序, 经节点"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	phoneSettle(tt)
	if tt.HasExactText("下载") {
		t.Errorf("offers the download speed, which no node has")
	}
	if err := tt.Click("名称"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	phoneSettle(tt)
	if u.home.sortBy.Peek() != "name" || !tt.HasText("排序, 名称") {
		t.Errorf("sorted by %q: %q", u.home.sortBy.Peek(), tt.Texts())
	}
	noUntracked(t, tt)
}

// On a computer the node picker keeps its table: Ping is the column's
// name over it, not said on the rows.
func TestDesktopPickerKeepsColumns(t *testing.T) {
	_, tt, _, _ := draftFixture(t, 1100)
	if !tt.HasExactText("Ping") {
		t.Errorf("no Ping column: %q", tt.Texts())
	}
	if tt.HasText("直连 Ping") {
		t.Errorf("a desktop row says 直连 Ping: its column's name says it")
	}
}

// What a row has no room for, a long press says: the name whole, and the
// route groups that use the node.
func TestPhoneNodeLongPress(t *testing.T) {
	_, tt, _ := phoneRowsPage(t, "provider", 320, 900, false)
	press := func(name string) {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no row of %q: %q", name, tt.Texts())
		}
		tt.FingerDown(r.Center())
		tt.Advance(700 * time.Millisecond)
		tt.Frame()
		tt.FingerUp(r.Center())
		tt.Frame()
	}
	press(rowNoPing) // whole, and not in use
	n := 0
	for _, s := range tt.Texts() {
		if s == rowNoPing {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a long press of a row with nothing cut says its name again: %q", tt.Texts())
	}
	press(rowUsed)
	if !tt.HasText("正在用：") || !tt.HasText("流媒体") {
		t.Errorf("a long press doesn't say who uses the node: %q", tt.Texts())
	}
}

// Picking a range by hand on a phone ticks the nodes chosen, after their
// numbers, and strikes through those left out.
func TestPhoneNodePicking(t *testing.T) {
	// Tall enough that nothing scrolls: a scroll bar would be ink where
	// the tick goes.
	u, tt, _ := phoneRowsPage(t, "auto", 360, 1300, false)
	u.home.picking.Set("media")
	phoneSettle(tt)
	// ink counts the pixels of r that aren't its corner's color.
	ink := func(r ui.Rect) (n int) {
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 360
		bg := img.At(int(r.X*s), int(r.Y*s))
		for y := int(r.Y * s); y < int((r.Y+r.H)*s); y++ {
			for x := int(r.X * s); x < int((r.X+r.W)*s); x++ {
				if img.At(x, y) != bg {
					n++
				}
			}
		}
		return n
	}
	at := func(name, num string) (label, tick ui.Rect) {
		r, ok := tt.Find(name)
		v, ok2 := tt.Find(num)
		if !ok || !ok2 {
			t.Fatalf("no %q with %s: %q", name, num, tt.Texts())
		}
		return r, ui.Rect{X: v.X + v.W + 2, Y: r.Y, W: 360 - v.X - v.W - 4, H: 30}
	}
	_, tick := at(rowNoPing, "127 ms")
	if n := ink(tick); n != 0 {
		t.Errorf("a node not chosen has %d pixels where the tick goes", n)
	}
	if err := tt.Click(rowNoPing); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	if q := u.policy("media"); !slices.Equal(q.Nodes, []string{rowNoPing + "‹a"}) {
		t.Fatalf("picked %q", q.Nodes)
	}
	name, tick := at(rowNoPing, "127 ms")
	plain := ink(name)
	if ink(tick) == 0 {
		t.Errorf("no tick on the node chosen")
	}
	phoneShots(t, tt, "rows-picking")
	u.draftPolicy("media", func(q *routes.Policy) { q.ExceptNodes = true })
	phoneSettle(tt)
	name, tick = at(rowNoPing, "127 ms")
	if got := ink(name); got <= plain {
		t.Errorf("a node left out isn't struck through: %d pixels, %d before", got, plain)
	}
	if n := ink(tick); n != 0 {
		t.Errorf("a node left out has a tick")
	}
	noUntracked(t, tt)
}

// A source with no node to show has no names over nothing.
func TestPhoneNodeHeadNeedsRows(t *testing.T) {
	u, tt, _ := phoneRowsPage(t, "provider", 360, 800, false)
	u.prov.q.Set("zzz")
	phoneSettle(tt)
	if tt.HasExactText("经节点") {
		t.Errorf("names the numbers of no node: %q", tt.Texts())
	}
}

// phoneOrderUI is 顺序选择 on a phone w wide, its order three nodes of
// usual names, the first in use.
func phoneOrderUI(t *testing.T, w float32, large bool) (*UI, *ui.Tester, *ui.Context, []string) {
	t.Helper()
	u, tt, window := phoneRowsPage(t, "order", w, 1200, large)
	names := []string{"演示 日本 03 家宽 长名字 IPv6", "演示 日本 01", "演示 美国 01"}
	u.editSnap(func(s *Snapshot) {
		for i, name := range names {
			s.Nodes[i].Name, s.Nodes[i].Display = name, name
		}
		for i := range s.Routes {
			if s.Routes[i].ID == "ai" {
				s.Routes[i].Node = names[0]
			}
		}
		s.Settings.Routing.ChangePolicy("ai", func(q *routes.Policy) { q.Order = slices.Clone(names) })
	})
	phoneSettle(tt)
	return u, tt, window, names
}

// The nodes of an order are told apart by their names on the narrowest
// phone too, where ↑ and ↓ give them their room; a wider one keeps both.
func TestPhoneOrderNamesWhole(t *testing.T) {
	for _, w := range []float32{320, 360, 412} {
		_, tt, window, names := phoneOrderUI(t, w, false)
		phoneShots(t, tt, fmt.Sprintf("order-names-%v", w))
		for i, name := range names {
			least := name
			if i == 0 { // in use, and longer than any phone has room for
				if least = "演示 日本 03…"; w > 320 {
					continue
				}
			}
			need := window.ShapeText(least, style.Of(style.FontSize(phoneNodeBig), style.FontWeight(600)), 0).Width
			if r, ok := tt.Find(name); !ok || r.W < need-.5 {
				t.Errorf("%v wide: %q has %v, %q needs %v", w, name, r.W, least, need)
			}
		}
		if arrows := tt.HasText("上移") && tt.HasText("下移"); arrows != (w > 320) {
			t.Errorf("%v wide: ↑ and ↓ show: %v", w, arrows)
		}
		if !tt.HasText("移除") {
			t.Errorf("%v wide: no ×", w)
		}
		noUntracked(t, tt)
	}
}

// Where ↑ and ↓ have no room, a node is moved by its grip, dragged or
// pressed, by its row, and by the keyboard, which stays on the row moved.
func TestPhoneOrderMoves(t *testing.T) {
	u, tt, _, names := phoneOrderUI(t, 320, false)
	a, b, c := names[0], names[1], names[2]
	want := func(how string, order ...string) {
		t.Helper()
		phoneSettle(tt)
		if got := ui.Untrack(func() []string { return u.policyNow("ai").Order }); !slices.Equal(got, order) {
			t.Fatalf("%s: %q, want %q", how, got, order)
		}
	}
	mid := func(name string) float32 {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no row of %q: %q", name, tt.Texts())
		}
		return r.Y + r.H
	}
	// slide moves a finger from x, y on in steps as small as a hand's.
	slide := func(x, y, dx, dy float32, wait time.Duration) {
		t.Helper()
		tt.FingerDown(ui.Point{X: x, Y: y})
		tt.Advance(wait)
		n := max(abs32(dx), abs32(dy)) / 2
		for i := float32(1); i <= n; i++ {
			tt.FingerMove(ui.Point{X: x + dx*i/n, Y: y + dy*i/n})
		}
		tt.FingerUp(ui.Point{X: x + dx, Y: y + dy})
	}
	tap := func(name string) {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no row of %q: %q", name, tt.Texts())
		}
		tt.FingerDown(r.Center())
		tt.FingerUp(r.Center())
		phoneSettle(tt)
	}
	slide(6, mid(c), 0, mid(a)-mid(c), 0)
	want("dragged at once", c, a, b)
	slide(6, mid(c), 0, mid(b)-mid(c), 300*time.Millisecond)
	want("held, then dragged", a, b, c)
	slide(20, mid(a), 0, mid(b)-mid(a), 0)
	want("dragged by its place", b, a, c)
	slide(20, mid(a), 0, mid(b)-mid(a), 0)
	want("dragged back", a, b, c)
	if tt.HasText("上移") {
		t.Fatal("a drag opens the sheet too")
	}
	// Slid aside and lifted, it is done with: the next tap moves nothing.
	slide(6, mid(a), 30, 0, 150*time.Millisecond)
	tap(c)
	want("a tap after a slide aside", a, b, c)
	if !tt.HasText("上移") {
		t.Fatal("the tap after a slide aside does nothing")
	}
	tt.Key(0, ui.KeyEscape)
	phoneSettle(tt)

	tap(b)
	phoneShots(t, tt, "order-moves")
	if err := tt.Click("上移"); err != nil {
		t.Fatalf("a tap on the row: %v: %q", err, tt.Texts())
	}
	want("上移", b, a, c)

	// By the keyboard, and so a screen reader, whose button it is.
	grip := "调整顺序, " + b
	if _, ok := tt.AccessByRole(ui.RoleButton, grip); !ok {
		t.Fatal("a screen reader has no button to move a node")
	}
	u.focusOrder("ai", b, "grip")
	phoneSettle(tt)
	for i, order := range [][]string{{a, b, c}, {a, c, b}} {
		if !tt.Focused(grip) {
			t.Fatalf("move %d: the focus isn't on the row's grip", i)
		}
		at, _ := focusedRect(tt)
		if y := mid(b); at.Y > y || at.Y+at.H < y {
			t.Fatalf("move %d: the focus is at %v, the row at %v", i, at, y)
		}
		tt.Key(0, ui.KeyEnter)
		phoneSettle(tt)
		for n := 0; n < 20 && !tt.Focused("下移"); n++ {
			tt.Key(0, ui.KeyTab)
		}
		tt.Key(0, ui.KeyEnter)
		want("下移 by the keyboard", order...)
	}
	if !tt.Focused(grip) {
		t.Error("the focus left the row moved")
	}
	noUntracked(t, tt)
}

// A tap on the head the rows scroll under is the head's: it doesn't reach
// the row it hides.
func TestPhoneNodeHeadTakesTaps(t *testing.T) {
	for _, page := range []string{"auto", "order", "provider"} {
		u, tt, _ := phoneRowsPage(t, page, 320, 640, false)
		for range 12 {
			tt.Scroll(ui.Point{X: 180, Y: 400}, 0, 20)
			tt.Frame()
		}
		phoneSettle(tt)
		head, ok := tt.Find("直连 Ping")
		if !ok || head.Y < 0 {
			t.Fatalf("%s: no head: %q", page, tt.Texts())
		}
		// The pointer that scrolled may rest on a row whose name is cut,
		// whose whole name then shows: off it, as the taps leave it.
		tt.MoveTo(ui.Point{X: 180, Y: head.Y})
		phoneSettle(tt)
		for _, a := range tt.AccessAll() { // a row under it takes the focus, the head doesn't
			if b := a.Bounds; a.Name == "" && !a.Focusable && b.H < 60 && b.Y <= head.Y && b.Y+b.H >= head.Y+head.H && b.X <= head.X && b.X+b.W >= head.X+head.W {
				t.Errorf("%s: a screen reader stops at the head with nothing to say: %+v", page, a)
			}
		}
		texts, order := tt.Texts(), u.policyNow("ai").Order
		node := u.policyNow("media")
		for _, x := range []float32{20, 180, 230, 310} {
			if page != "provider" && x == 20 {
				continue // the sort's button
			}
			for _, y := range []float32{head.Y - 12, head.Y + 8} {
				tt.FingerDown(ui.Point{X: x, Y: y})
				tt.FingerUp(ui.Point{X: x, Y: y})
				phoneSettle(tt)
				if !slices.Equal(tt.Texts(), texts) || !slices.Equal(u.policyNow("ai").Order, order) || !reflect.DeepEqual(u.policyNow("media"), node) {
					t.Fatalf("%s: a tap on the head at %v, %v reaches the row under it: %q", page, x, y, tt.Texts())
				}
			}
		}
	}
}
