package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/routes"
)

// actUI is the window on the activity page over the fixture's traffic,
// once the window's files are ported.
func actUI(t *testing.T) *UI {
	t.Helper()
	u := fixtureUI()
	u.page.Set("activity")
	u.act.apply(actFixtureConns(), actFixtureLogs())
	return u
}

// actData is the page's state over the fixture's traffic, with no window,
// for the tests of what it keeps and of its parts.
func actData() *UI {
	u := snapUI()
	u.act.apply(actFixtureConns(), actFixtureLogs())
	return u
}

// A rule of addresses that resolves, above the rule that takes the name,
// may take it first: the tester says it depends on the lookup.
func TestActivityResolveBefore(t *testing.T) {
	u := actUI(t)
	u.routes.test.Set("www.example.com")
	u.editSnap(func(s *Snapshot) {
		s.Mode = "rule"
		s.Settings.Rules = []routes.UserRule{
			{Kind: routes.KindIP, Value: "93.184.0.0/16", Route: "ai", Resolve: true},
			{Kind: routes.KindSuffix, Value: "example.com", Route: "direct"},
		}
	})
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("取决于解析结果") {
		t.Error("a resolving rule above: missing 取决于解析结果")
	}
}

func TestActivityUnmatchedAddress(t *testing.T) {
	u := actUI(t)
	u.routes.test.Set("aaaaa.com")
	u.editSnap(func(s *Snapshot) { s.Routes[0].Name = "我的出口" })
	tt := ui.NewTester(u.view, 1060, 760)
	for _, tc := range []struct {
		mode   string
		direct bool
		want   string
	}{
		{"rule", false, "兜底：我的出口"},
		{"rule", true, "兜底：直接连接"},
		{"direct", true, "直接连接"},
		{"global", false, "🇭🇰 香港 03 IPLC"},
	} {
		u.editSnap(func(s *Snapshot) { s.Mode, s.Routes[0].Direct = tc.mode, tc.direct })
		tt.Frame()
		tt.Advance(time.Second)
		if !tt.HasText(tc.want) {
			t.Errorf("mode %s, direct %v: missing %q", tc.mode, tc.direct, tc.want)
		}
	}
}

func TestActivityList(t *testing.T) {
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	shot(t, tt, "activity")
	for _, want := range []string{"个活跃连接", "活跃 13", "已关闭 5", "失败 2", "全部 20", "registry-1.docker.io", "＋ 筛选", "全部断开", "连接", "日志"} {
		if !hasTextPart(tt, want) {
			t.Errorf("activity lacks %q: %q", want, tt.Texts())
		}
	}
	if !tt.HasText("13") {
		t.Errorf("the title lacks 13: %q", tt.Texts())
	}
	// Only active rows by default.
	if hasTextPart(tt, "github.com") {
		t.Errorf("closed github.com shows under 活跃")
	}
	// Sorted by rate, highest first: googlevideo above docker above youtube.
	order := []string{"rr3---sn-i3b7kn.googlevideo.com", "registry-1.docker.io", "www.youtube.com"}
	if !above(tt, order...) {
		t.Errorf("rows not sorted by rate: %v", ys(tt, order...))
	}
	// Ascending after a click on 速率.
	if err := clickHead(tt, "速率"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // the rows glide to their new places
	if !u.act.asc.Peek() || !above(tt, "www.youtube.com", "registry-1.docker.io") {
		t.Errorf("速率 did not reverse: asc %v %v", u.act.asc.Peek(), ys(tt, order...))
	}
	// By duration: Slack's two hours first.
	if err := tt.Click("时长"); err != nil {
		t.Fatal(err)
	}
	rows := u.actFiltered()
	if u.act.sort.Peek() != "dur" || rows[0].App != "Slack" {
		t.Errorf("时长 sort: %q first is %s", u.act.sort.Peek(), rows[0].App)
	}
	// All, then failed.
	if err := tt.Click("全部 20"); err != nil {
		t.Fatal(err)
	}
	if !hasTextPart(tt, "github.com") || !tt.HasText("断开其中 13 个活跃") {
		t.Errorf("全部 lacks a closed connection")
	}
	if err := tt.Click("失败 2"); err != nil {
		t.Fatal(err)
	}
	if n := len(u.actFiltered()); n != 2 || !hasTextPart(tt, "i/o timeout") {
		t.Errorf("失败: %d rows, %q", n, tt.Texts())
	}
	shot(t, tt, "activity-failed")
	noUntracked(t, tt)
}

// TestActivitySortWords: 应用, 目标, 命中规则 and 路由 · 出口 sort the rows
// by what they show, A to Z on the first click and Z to A on the next,
// with a row that shows nothing there last both ways (#288).
func TestActivitySortWords(t *testing.T) {
	u := actUI(t)
	conns := actFixtureConns()
	conns[1].App = "" // www.youtube.com, from an app the core can't tell
	u.act.apply(conns, nil)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	sorted := func(head, key string, asc bool) {
		t.Helper()
		rows := u.actFiltered()
		if u.act.sort.Peek() != key || u.act.asc.Peek() != asc || len(rows) < 2 {
			t.Fatalf("%s: sort %q asc %v, %d rows", head, u.act.sort.Peek(), u.act.asc.Peek(), len(rows))
		}
		words := u.actWords(key, u.actDevNames())
		for i := 1; i < len(rows); i++ {
			x, y := strings.ToLower(words(rows[i-1])), strings.ToLower(words(rows[i]))
			if y != "" && (x == "" || asc && x > y || !asc && x < y) {
				t.Errorf("%s (asc %v): %q before %q", head, asc, x, y)
			}
		}
	}
	// first and last are rows A to Z puts first and last: Arc … Zoom, an IP
	// before the hosts, DOMAIN-SUFFIX … MATCH, AI 服务 … 直连.
	for _, c := range []struct{ head, key, first, last string }{
		{actColTitle(actCols[1]), "app", "rr3---sn-i3b7kn.googlevideo.com", "zoom.us"},
		{"目标", "host", "149.154.167.51", "zoom.us"},
		{"命中规则", "rule", "api.anthropic.com", "wss-primary.slack.com"},
		{"路由 · 出口", "exit", "api.anthropic.com", "szshort.weixin.qq.com"},
	} {
		if err := clickHead(tt, c.head); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		sorted(c.head, c.key, true)
		if !tt.HasText(c.head) {
			t.Errorf("%s: the head is gone: %q", c.head, tt.Texts())
		}
		if !above(tt, c.first, c.last) {
			t.Errorf("%s: %s not above %s: %v", c.head, c.first, c.last, ys(tt, c.first, c.last))
		}
		if c.key == "app" {
			shot(t, tt, "activity-sort-app")
			if rows := u.actFiltered(); rows[len(rows)-1].App != "" {
				t.Errorf("应用 A to Z: the row with no app is not last but %s", rows[len(rows)-1].App)
			}
		}
		if err := clickHead(tt, c.head); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		sorted(c.head, c.key, false)
		if c.key == "app" {
			if rows := u.actFiltered(); rows[0].App != "Zoom" || rows[len(rows)-1].App != "" {
				t.Errorf("应用 Z to A: %s first, %q last", rows[0].App, rows[len(rows)-1].App)
			}
		}
	}
	noUntracked(t, tt)
}

// clickHead clicks the table's column head that says s, rather than the
// filter above it named the same (应用).
func clickHead(tt *ui.Tester, s string) error {
	var head ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == s && a.Bounds.Y >= head.Bounds.Y {
			head = a
		}
	}
	if head.Name == "" {
		return fmt.Errorf("no column head %q: %q", s, tt.Texts())
	}
	b := head.Bounds
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	return nil
}

// TestActivityBlocked: what a rule refused has its own filter and says so
// where the others give a duration.
func TestActivityBlocked(t *testing.T) {
	u := actUI(t)
	now := time.Now()
	u.act.apply(append(actFixtureConns(), Conn{ID: "blocked-1", App: "Arc", Host: "ads.example.com", Port: 443, Network: "tcp", Rule: "DomainSuffix",
		Payload: "ads.example.com", Route: "reject", Chain: []string{"拦截"}, Start: now, End: now, Status: "blocked"}), actFixtureLogs())
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if hasTextPart(tt, "ads.example.com") {
		t.Errorf("a blocked connection shows under 活跃")
	}
	if err := tt.Click("已拦截 1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	shot(t, tt, "activity-blocked")
	for _, want := range []string{"ads.example.com", "DomainSuffix", "拦截", "已拦截"} {
		if !hasTextPart(tt, want) {
			t.Errorf("list lacks %q: %q", want, tt.Texts())
		}
	}
	if hasTextPart(tt, "registry-1.docker.io") {
		t.Errorf("other connections show under 已拦截")
	}
	noUntracked(t, tt)
}

func TestActivitySearch(t *testing.T) {
	u := actUI(t)
	u.act.status.Set(slices.Index(actStatuses, "all"))
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	u.act.q.Set("app:Arc")
	tt.Frame()
	rows := u.actFiltered()
	if len(rows) != 4 {
		t.Errorf("app:Arc keeps %d rows", len(rows))
	}
	for _, r := range rows {
		if r.App != "Arc" {
			t.Errorf("app:Arc keeps %s", r.App)
		}
	}
	if hasTextPart(tt, "registry-1.docker.io") || !hasTextPart(tt, "x.com") {
		t.Errorf("app:Arc shows %q", tt.Texts())
	}
	shot(t, tt, "activity-search")
	for q, want := range map[string]int{
		"route:ai":              3,
		"route:流媒体":             4,
		"node:东京":               5,
		"host:docker":           2,
		"直连":                    2,
		"anthropic":             1,
		"app:arc route:其他流量":    2,
		"youtube 142.250.66.46": 1,
		"nothing-like-this":     0,
	} {
		u.act.q.Set(q)
		if n := len(u.actFiltered()); n != want {
			t.Errorf("%q keeps %d rows, want %d", q, n, want)
		}
	}
	u.act.q.Set("nothing-like-this")
	tt.Frame()
	if !tt.HasText("没有符合条件的连接") {
		t.Errorf("no empty state: %q", tt.Texts())
	}
	// Conditions: route, network, app; OR within one, AND across them.
	u.act.q.Set("")
	u.act.conds.Set([]actCond{{Field: "route", Values: []string{"dev"}}})
	tt.Frame()
	if n := len(u.actFiltered()); n != 4 {
		t.Errorf("route dev keeps %d rows", n)
	}
	u.act.conds.Set([]actCond{{Field: "net", Values: []string{"UDP"}}})
	if n := len(u.actFiltered()); n != 3 {
		t.Errorf("UDP keeps %d rows", n)
	}
	u.act.conds.Set([]actCond{{Field: "net", Neg: true, Values: []string{"UDP"}}})
	if n := len(u.actFiltered()); n != 17 {
		t.Errorf("not UDP keeps %d rows", n)
	}
	u.act.conds.Set([]actCond{{Field: "app", Values: []string{"Arc", "Docker"}}})
	if n := len(u.actFiltered()); n != 6 {
		t.Errorf("Arc or Docker keeps %d rows", n)
	}
	u.act.conds.Set(append(u.act.conds.Peek(), actCond{Field: "route", Values: []string{"default"}}))
	if n := len(u.actFiltered()); n != 2 {
		t.Errorf("Arc or Docker, and 其他流量, keeps %d rows", n)
	}
	u.act.conds.Set(nil)
	u.act.filterApp("Docker")
	tt.Frame()
	if n := len(u.actFiltered()); n != 2 || !tt.HasText("Docker") {
		t.Errorf("filterApp(Docker) keeps %d rows", n)
	}
	noUntracked(t, tt)
}

func TestActivityDetail(t *testing.T) {
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if err := tt.Click("api.anthropic.com:443"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.act.open.Peek() != "c04" {
		t.Fatalf("open %q", u.act.open.Peek())
	}
	for _, want := range []string{"/Applications/Claude.app", "160.79.104.10 · TCP 443", "anthropic.com 和它的子域名", "洛杉矶 · Hysteria2", "复制域名", "相关日志", "断开"} {
		if !hasTextPart(tt, want) {
			t.Errorf("detail lacks %q: %q", want, tt.Texts())
		}
	}
	shot(t, tt, "activity-open")
	if err := tt.Click("复制域名"); err != nil {
		t.Fatal(err)
	}
	if u.act.open.Peek() != "c04" || !tt.HasText("复制域名") {
		t.Error("copy closed the connection detail")
	}
	if got := tt.Clipboard(); got != "api.anthropic.com" {
		t.Errorf("clipboard %q", got)
	}
	// The failed one shows its error.
	u.act.status.Set(2)
	u.act.open.Set("c07")
	tt.Frame()
	tt.Advance(time.Second)
	if !hasTextPart(tt, "dial tcp 104.244.42.1:443: i/o timeout") || !hasTextPart(tt, "超时，没有收到回应") {
		t.Errorf("failed detail lacks the error: %q", tt.Texts())
	}
	shot(t, tt, "activity-open-failed")
	// 相关日志 goes to the logs, filtered by the host.
	u.act.status.Set(0)
	u.act.open.Set("c04")
	tt.Frame()
	if err := tt.Click("相关日志"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.act.tab.Peek() != actTabLogs || u.act.logQ.Peek() != "api.anthropic.com" || len(u.act.filteredLogs()) != 1 {
		t.Errorf("相关日志: tab %v q %q, %d lines", (u.act.tab.Peek() == actTabLogs), u.act.logQ.Peek(), len(u.act.filteredLogs()))
	}
	noUntracked(t, tt)
}

// TestActivityDetailExitIP: a connection's 出口 says the IP it leaves by,
// the one the home shows, with its network; a node not measured yet
// says its IP is unknown. The phone's sheet reads the same.
func TestActivityDetailExitIP(t *testing.T) {
	u := actUI(t)
	u.editSnap(func(s *Snapshot) {
		for i := range s.Nodes {
			if s.Nodes[i].Display == "洛杉矶 VPS" {
				s.Nodes[i].Where.IP, s.Nodes[i].Where.ASN, s.Nodes[i].Where.Org = "203.0.113.7", 13335, "Cloudflare, Inc."
			}
			if s.Nodes[i].Display == "新加坡 01" {
				s.Nodes[i].Where.IP = ""
			}
		}
	})
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if err := tt.Click("api.anthropic.com:443"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !hasTextPart(tt, "203.0.113.7 · AS13335 Cloudflare, Inc.") {
		t.Errorf("detail lacks the exit IP: %q", tt.Texts())
	}
	shot(t, tt, "activity-open-exit-ip")
	u.act.open.Set("c01")
	tt.Frame()
	tt.Advance(time.Second)
	if !hasTextPart(tt, "新加坡 · Shadowsocks · IP 未知") {
		t.Errorf("detail of a node with no IP lacks IP 未知: %q", tt.Texts())
	}
	noUntracked(t, tt)

	// The phone's sheet.
	u.act.open.Set("")
	ph := ui.NewTester(u.view, 360, 780)
	actPhoneSettle(ph)
	if err := ph.Click("api.anthropic.com:443"); err != nil {
		t.Fatal(err)
	}
	actPhoneSettle(ph)
	if !u.act.connSheet.Peek() || !hasTextPart(ph, "203.0.113.7 · AS13335 Cloudflare, Inc.") {
		t.Errorf("phone sheet lacks the exit IP: %q", ph.Texts())
	}
	shot(t, ph, "activity-phone-sheet-exit-ip")
	noUntracked(t, ph)
}

func TestActivityClose(t *testing.T) {
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	// One row's ×.
	before := u.act.count("active")
	if err := tt.Click("断开"); err != nil {
		t.Fatal(err)
	}
	if u.act.count("active") != before-1 || u.act.open.Peek() != "" {
		t.Errorf("× closed %d, opened %q", before-u.act.count("active"), u.act.open.Peek())
	}
	// 断开这 N 个 waits for a second click, then closes what the filter keeps.
	u.act.q.Set("route:媒体")
	tt.Frame()
	if err := tt.Click("断开这 2 个"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("确认断开 2 个？") {
		t.Fatalf("not armed: %q", tt.Texts())
	}
	shot(t, tt, "activity-armed")
	tt.Advance(3500 * time.Millisecond)
	if !tt.HasText("断开这 2 个") {
		t.Errorf("did not disarm after 3 s: %q", tt.Texts())
	}
	tt.Click("断开这 2 个")
	if err := tt.Click("确认断开 2 个？"); err != nil {
		t.Fatal(err)
	}
	for _, c := range u.act.conns.Peek() {
		if c.Route == "media" && c.Status == "active" {
			t.Errorf("%s still active", c.Host)
		}
	}
	if u.act.count("active") != before-3 {
		t.Errorf("closed %d in all", before-u.act.count("active"))
	}
	noUntracked(t, tt)
}

func TestActivityLogs(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := actUI(t)
		u.act.showLogs()
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(time.Second)
		suffix := map[bool]string{false: "", true: "-dark"}[dark]
		shot(t, tt, "activity-logs"+suffix)
		if !hasTextPart(tt, "东京 02 健康检查超时") || !tt.HasText("WARN") || !tt.HasText("ERR") {
			t.Errorf("logs: %q", tt.Texts())
		}
		if err := tt.Click("错误 2"); err != nil {
			t.Fatal(err)
		}
		if n := len(u.act.filteredLogs()); n != 2 || hasTextPart(tt, "健康检查") {
			t.Errorf("错误 keeps %d lines", n)
		}
		u.act.level.Set(0)
		u.act.logQ.Set("dns")
		if n := len(u.act.filteredLogs()); n != 2 {
			t.Errorf("dns keeps %d lines", n)
		}
		// The log's filter is the connections': conditions as chips, and
		// the level's numbers follow it.
		u.act.logQ.Set("")
		u.act.logConds.Set([]actCond{{Field: "kind", Values: []string{"DNS"}}})
		if n := len(u.act.filteredLogs()); n != 2 || u.act.levelCounts()["debug"] != 2 || u.act.levelCounts()["info"] != 0 {
			t.Errorf("kind DNS keeps %d lines, counts %v", n, u.act.levelCounts())
		}
		u.act.logConds.Set([]actCond{{Field: "app", Values: []string{"Arc"}}, {Field: "kind", Neg: true, Values: []string{"UDP"}}})
		if n := len(u.act.filteredLogs()); n != 2 {
			t.Errorf("app Arc keeps %d lines", n)
		}
		if !slices.ContainsFunc(u.actLogSrc().suggest("kind:"), func(s actSug) bool { return s.v == "DNS" }) {
			t.Errorf("kind: offers %v", u.actLogSrc().suggest("kind:"))
		}
		u.act.logConds.Set(nil)
		tt.Frame()
		if err := tt.Click("＋ 筛选"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("类型") || !tt.HasText("路由组") {
			t.Errorf("the log's ＋ 筛选 lists %q", tt.Texts())
		}
		shot(t, tt, "activity-logs-filter"+suffix)
		u.act.pop.Set(false)
		u.act.logConds.Set([]actCond{{Field: "kind", Values: []string{"TCP"}}, {Field: "app", Neg: true, Values: []string{"Arc"}}})
		tt.Frame()
		shot(t, tt, "activity-logs-chips"+suffix)
		u.act.logConds.Set(nil)
		if dark {
			u.act.tab.Set(actTabConns)
			u.act.logQ.Set("")
			u.act.open.Set("c01")
			tt.Frame()
			tt.Advance(time.Second)
			shot(t, tt, "activity-dark")
		}
		noUntracked(t, tt)
	}
}

func TestActivityOff(t *testing.T) {
	u := actUI(t)
	u.editSnap(func(s *Snapshot) { s.Takeover.On, s.State = false, StateOff })
	// Nothing observed: no connection, no event, no history.
	u.act.conns.Set(nil)
	u.tick.Set(Tick{})
	u.home.hist.Set(nil)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "流量现在不经过 Bowel") || !tt.HasText("0") || !tt.HasText("个活跃连接") {
		t.Errorf("off lacks its note: %q", tt.Texts())
	}
	shot(t, tt, "activity-off")
	noUntracked(t, tt)
}

func TestActivityNarrow(t *testing.T) {
	u := actUI(t)
	u.act.open.Set("c01")
	tt := ui.NewTester(u.view, 960, 660)
	tt.Advance(time.Second)
	shot(t, tt, "activity-narrow")
	noUntracked(t, tt)
}

func TestActivityApplyKeepsLast(t *testing.T) {
	a := newActivityUI()
	var lines []LogLine
	for i := 1; i <= 2500; i++ {
		lines = append(lines, LogLine{Seq: int64(i), Text: "x"})
	}
	a.apply(nil, lines[:1500])
	a.apply(nil, lines[1400:]) // overlapping lines come once
	if logs := a.logs.Peek(); len(logs) != actMaxLogs || logs[0].Seq != 501 || a.lastSeq != 2500 {
		t.Errorf("%d lines from %d, last %d", len(logs), logs[0].Seq, a.lastSeq)
	}
}

func TestActivityPoller(t *testing.T) {
	var mu sync.Mutex // the main thread
	a := newActivityUI()
	wanted := true
	fetches := 0
	update := func(fn func()) { mu.Lock(); defer mu.Unlock(); fn() }
	a.polling = true
	done := make(chan struct{})
	go func() {
		a.pollWith(func(after int64) ([]Conn, []LogLine) {
			mu.Lock()
			fetches++
			n := fetches
			if n == 3 {
				wanted = false
			}
			mu.Unlock()
			return actFixtureConns()[:n], []LogLine{{Seq: after + 1, Text: "line"}}
		}, update, func() bool { return wanted }, time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the poller did not stop")
	}
	if a.polling || len(a.conns.Peek()) != 2 || len(a.logs.Peek()) != 2 || a.lastSeq != 2 {
		t.Errorf("polling %v, %d conns, %d logs, last %d", a.polling, len(a.conns.Peek()), len(a.logs.Peek()), a.lastSeq)
	}
}

// ---- Helpers ----

func ys(tt *ui.Tester, texts ...string) []float32 {
	var out []float32
	for _, s := range texts {
		r, ok := findPart(tt, s)
		if !ok {
			out = append(out, -1)
			continue
		}
		out = append(out, r.Y)
	}
	return out
}

func above(tt *ui.Tester, texts ...string) bool {
	y := ys(tt, texts...)
	for i := range y {
		if y[i] < 0 || i > 0 && y[i] <= y[i-1] {
			return false
		}
	}
	return true
}

func findPart(tt *ui.Tester, s string) (ui.Rect, bool) {
	for _, t := range tt.Texts() {
		if strings.Contains(t, s) {
			r, ok := tt.Find(t)
			return r, ok
		}
	}
	return ui.Rect{}, false
}

// Seen apps past the window's height scroll in the app's value list, as a
// Mac's many daemons do.
func TestActivityAppValuesScroll(t *testing.T) {
	u := fixtureUI()
	u.page.Set("activity")
	base := actFixtureConns()[0]
	var conns []Conn
	for i := range 60 {
		c := base
		c.ID, c.App = fmt.Sprintf("m%02d", i), fmt.Sprintf("daemon%02d", i)
		conns = append(conns, c)
	}
	u.act.apply(conns, actFixtureLogs())
	tt := ui.NewTester(u.view, 960, 660)
	tt.Advance(time.Second)
	if err := tt.Click("＋ 筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !hasTextPart(tt, "也可以直接在框里输入") {
		t.Fatalf("＋ 筛选 opened no field list: %q", tt.Texts())
	}
	// 应用's row, by the count only it shows.
	if err := tt.Click("60 个"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.act.popField.Peek() != "app" {
		t.Fatalf("opened field %q", u.act.popField.Peek())
	}
	fv, ok := tt.AccessByRole(ui.RoleButton, "daemon00")
	first := fv.Bounds
	if !ok || first.H == 0 {
		t.Fatalf("no app values: %q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2 + 40}, 0, 4000)
	tt.Advance(time.Second)
	// The value's row, not the table's row of the same app.
	v, ok := tt.AccessByRole(ui.RoleButton, "daemon59")
	last := v.Bounds
	if !ok || last.Y < 0 || last.Y+last.H > 660 {
		t.Fatalf("daemon59 at %+v (found %v), out of the window", last, ok)
	}
	tt.ClickAt(ui.Point{X: last.X + last.W/2, Y: last.Y + last.H/2})
	tt.Frame()
	if cd := u.actConnSrc().cond("app"); cd == nil || !slices.Equal(cd.Values, []string{"daemon59"}) {
		t.Errorf("chose %+v, want daemon59", cd)
	}
	if n := len(u.actFiltered()); n != 1 {
		t.Errorf("daemon59 keeps %d rows", n)
	}
	noUntracked(t, tt)
}

// The filter bar: words become a keyword or a field's value, chips show
// the conditions, Backspace in an empty bar takes the last one out.
func TestActivityFilterBar(t *testing.T) {
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	// The placeholder names the keys.
	for _, k := range []string{"app:", "route:", "node:", "net:", "host:"} {
		if !strings.Contains(actPlaceholder(false), k) {
			t.Errorf("placeholder lacks %s: %q", k, actPlaceholder(false))
		}
	}
	// A word offers itself first, then values that match it.
	sugs := u.actSuggest("arc")
	if len(sugs) < 2 || sugs[0].kind != "kw" {
		t.Fatalf("arc suggests %+v", sugs)
	}
	found := false
	for _, sg := range sugs {
		if sg.field == "app" && sg.v == "Arc" {
			found = true
		}
	}
	if !found {
		t.Errorf("arc does not offer app Arc: %+v", sugs)
	}
	// key: lists that field's values only.
	for _, sg := range u.actSuggest("net:") {
		if sg.kind != "kw" && sg.field != "net" {
			t.Errorf("net: offers %+v", sg)
		}
	}
	// A value picked from the list becomes a chip.
	u.act.showConnsOf("app", "Arc")
	u.act.status.Set(0)
	tt.Frame()
	if !tt.HasText("Arc") || !tt.HasText("筛选出") || !hasTextPart(tt, "清除筛选") {
		t.Errorf("chip or title missing: %q", tt.Texts())
	}
	shot(t, tt, "activity-filtered")
	u.actConnSrc().toggle("route", "other", u.act.popNeg)
	if len(u.act.conds.Peek()) != 2 {
		t.Fatalf("conds %+v", u.act.conds.Peek())
	}
	// Backspace in the empty bar takes the last condition out.
	if err := tt.Click("筛选连接"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if len(u.act.conds.Peek()) != 1 || u.act.conds.Peek()[0].Field != "app" {
		t.Errorf("Backspace left %+v", u.act.conds.Peek())
	}
	// Enter takes the words as a keyword; Down and Enter, the value
	// suggested below it, which becomes a condition in their place.
	u.act.conds.Set(nil)
	tt.Type("docker")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if u.act.q.Peek() != "docker" || len(u.act.conds.Peek()) != 0 {
		t.Errorf("Enter on docker: q %q conds %+v", u.act.q.Peek(), u.act.conds.Peek())
	}
	u.act.q.Set("")
	tt.Frame()
	tt.Type("docker")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if u.act.q.Peek() != "" || len(u.act.conds.Peek()) != 1 {
		t.Errorf("Down, Enter on docker: q %q conds %+v", u.act.q.Peek(), u.act.conds.Peek())
	}
	// 清除筛选 empties it.
	if err := tt.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	if u.act.filtered() {
		t.Errorf("清除筛选 left %+v %q", u.act.conds.Peek(), u.act.q.Peek())
	}
	if !tt.HasText("全部断开") {
		t.Errorf("no filter, no 全部断开: %q", tt.Texts())
	}
	// No close in a view without active connections.
	u.act.status.Set(slices.Index(actStatuses, "closed"))
	tt.Frame()
	if hasTextPart(tt, "断开") {
		t.Errorf("已关闭 offers to close: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// The head: three lenses, the error link before 实时, and the export of
// the log's view.
func TestActivityHeadAndExport(t *testing.T) {
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "条错误日志") {
		t.Fatalf("no error link: %q", tt.Texts())
	}
	if err := tt.Click("2 条错误日志"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.act.tab.Peek() != actTabLogs || actLevels[u.act.level.Peek()].id != "error" {
		t.Errorf("error link: tab %v level %d", (u.act.tab.Peek() == actTabLogs), u.act.level.Peek())
	}
	n := len(u.act.filteredLogs())
	if !tt.HasText(fmt.Sprintf("导出这 %d 行", n)) {
		t.Errorf("no export of %d lines: %q", n, tt.Texts())
	}
	if hasTextPart(tt, "条错误日志") {
		t.Errorf("errors seen, the link stays: %q", tt.Texts())
	}
	// Back to the connections through its lens.
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	if (u.act.tab.Peek() == actTabLogs) || (u.act.tab.Peek() == actTabDevs) {
		t.Errorf("连接 lens: log %v dev %v", (u.act.tab.Peek() == actTabLogs), (u.act.tab.Peek() == actTabDevs))
	}
	noUntracked(t, tt)
}

// What points to the node, and what to the target.
func TestConnHint(t *testing.T) {
	cn := Conn{ID: "x", Node: "A", Status: "failed"}
	ok := []NodeView{{Name: "A", Tested: true, Delay: 40}}
	for _, c := range []struct {
		conns []Conn
		nodes []NodeView
		want  string
	}{
		{nil, ok, ""},
		{[]Conn{cn}, ok, ""},
		{[]Conn{cn, {ID: "y", Node: "A", Status: "active", Down: 9}, {ID: "z", Node: "B", Status: "active", Down: 9}}, ok, "其他 1 个连接正常"},
		{[]Conn{cn, {ID: "y", Node: "A", Status: "failed"}}, ok, "还有 1 个连接失败"},
		{nil, []NodeView{{Name: "A", Tested: true}}, "测速也没有通过"},
	} {
		if got := connHint(c.conns, c.nodes, cn); c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.conns, got, c.want)
		}
	}
}

// A failed connection shows the log's lines about its host, and the
// detail filters to its app.
func TestActivityDetailLinks(t *testing.T) {
	u := actUI(t)
	u.act.status.Set(slices.Index(actStatuses, "failed"))
	u.act.open.Set("c07")
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	// The fixture's log has a line on x.com, c07's host.
	if !hasTextPart(tt, "相关日志 · 2 行") || !hasTextPart(tt, "i/o timeout") || !tt.HasText("在日志中看全部 →") {
		t.Errorf("failed detail lacks its log lines: %q", tt.Texts())
	}
	shot(t, tt, "activity-open-failed-logs")
	if err := tt.Click("只看这个应用"); err != nil {
		t.Fatal(err)
	}
	if cd := u.actConnSrc().cond("app"); cd == nil || len(cd.Values) != 1 {
		t.Errorf("只看这个应用 made %+v", u.act.conds.Peek())
	}
	noUntracked(t, tt)
}

// ---- Without the window ----
//
// What the page keeps and its filter bar, on their own: they run while
// the window's other files wait to be ported.

// What the words and the conditions keep: key:value or plain words, the
// conditions OR within a field and AND across fields.
func TestActivityKeeps(t *testing.T) {
	u := actData()
	u.act.status.Set(slices.Index(actStatuses, "all"))
	for q, want := range map[string]int{
		"app:Arc":               4,
		"route:ai":              3,
		"route:流媒体":             4,
		"node:东京":               5,
		"host:docker":           2,
		"直连":                    2,
		"anthropic":             1,
		"app:arc route:其他流量":    2,
		"youtube 142.250.66.46": 1,
		"nothing-like-this":     0,
	} {
		u.act.q.Set(q)
		if n := len(u.actFiltered()); n != want {
			t.Errorf("%q keeps %d rows, want %d", q, n, want)
		}
	}
	u.act.q.Set("")
	for _, c := range []struct {
		conds []actCond
		want  int
	}{
		{[]actCond{{Field: "route", Values: []string{"dev"}}}, 4},
		{[]actCond{{Field: "net", Values: []string{"UDP"}}}, 3},
		{[]actCond{{Field: "net", Neg: true, Values: []string{"UDP"}}}, 17},
		{[]actCond{{Field: "app", Values: []string{"Arc", "Docker"}}}, 6},
		{[]actCond{{Field: "app", Values: []string{"Arc", "Docker"}}, {Field: "route", Values: []string{"default"}}}, 2},
	} {
		u.act.conds.Set(c.conds)
		if n := len(u.actFiltered()); n != c.want {
			t.Errorf("%+v keeps %d rows, want %d", c.conds, n, c.want)
		}
	}
	u.act.filterApp("Docker")
	if n := len(u.actFiltered()); n != 2 {
		t.Errorf("filterApp(Docker) keeps %d rows", n)
	}
	// By status: 活跃 by default.
	u.act.clearFilter()
	for st, want := range map[string]int{"active": 13, "closed": 5, "failed": 2, "all": 20} {
		u.act.status.Set(slices.Index(actStatuses, st))
		if n := len(u.actFiltered()); n != want {
			t.Errorf("%s keeps %d rows, want %d", st, n, want)
		}
	}
}

// 应用, 目标, 命中规则 and 路由 · 出口 sort the rows by what they show, A to Z
// and Z to A, a row that shows nothing there last both ways (#288).
func TestActivitySortKeys(t *testing.T) {
	u := actData()
	conns := actFixtureConns()
	conns[1].App = "" // www.youtube.com, from an app the core can't tell
	u.act.apply(conns, nil)
	for _, c := range []struct{ key, first, last string }{
		{"app", "rr3---sn-i3b7kn.googlevideo.com", "zoom.us"},
		{"host", "149.154.167.51", "zoom.us"},
		{"rule", "api.anthropic.com", "wss-primary.slack.com"},
		{"exit", "api.anthropic.com", "szshort.weixin.qq.com"},
	} {
		for _, asc := range []bool{true, false} {
			u.act.sort.Set(c.key)
			u.act.asc.Set(asc)
			rows := u.actFiltered()
			words := u.actWords(c.key, u.actDevNames())
			for i := 1; i < len(rows); i++ {
				x, y := strings.ToLower(words(rows[i-1])), strings.ToLower(words(rows[i]))
				if y != "" && (x == "" || asc && x > y || !asc && x < y) {
					t.Errorf("%s (asc %v): %q before %q", c.key, asc, x, y)
				}
			}
			at := func(host string) int {
				return slices.IndexFunc(rows, func(r Conn) bool { return r.Host == host })
			}
			if asc && !(at(c.first) >= 0 && at(c.first) < at(c.last)) {
				t.Errorf("%s A to Z: %s at %d, %s at %d", c.key, c.first, at(c.first), c.last, at(c.last))
			}
			if c.key == "app" && rows[len(rows)-1].App != "" {
				t.Errorf("应用 (asc %v): the row with no app is not last but %s", asc, rows[len(rows)-1].App)
			}
		}
	}
}

// The log's filter is the connections': a level, words, conditions as
// chips, and the level's numbers follow it.
func TestActivityLogKeeps(t *testing.T) {
	u := actData()
	errLevel := slices.IndexFunc(actLevels, func(l struct{ id, zh, en, tag string }) bool { return l.id == "error" })
	u.act.level.Set(errLevel)
	if n := len(u.act.filteredLogs()); n != 2 {
		t.Errorf("错误 keeps %d lines", n)
	}
	u.act.level.Set(0)
	u.act.logQ.Set("dns")
	if n := len(u.act.filteredLogs()); n != 2 {
		t.Errorf("dns keeps %d lines", n)
	}
	u.act.logQ.Set("")
	u.act.logConds.Set([]actCond{{Field: "kind", Values: []string{"DNS"}}})
	if n := len(u.act.filteredLogs()); n != 2 || u.act.levelCounts()["debug"] != 2 || u.act.levelCounts()["info"] != 0 {
		t.Errorf("kind DNS keeps %d lines, counts %v", n, u.act.levelCounts())
	}
	u.act.logConds.Set([]actCond{{Field: "app", Values: []string{"Arc"}}, {Field: "kind", Neg: true, Values: []string{"UDP"}}})
	if n := len(u.act.filteredLogs()); n != 2 {
		t.Errorf("app Arc keeps %d lines", n)
	}
	if !slices.ContainsFunc(u.actLogSrc().suggest("kind:"), func(s actSug) bool { return s.v == "DNS" }) {
		t.Errorf("kind: offers %v", u.actLogSrc().suggest("kind:"))
	}
}

// What typing offers: the words themselves first, then values that have
// them; key: offers that field's values only.
func TestActivitySuggest(t *testing.T) {
	u := actData()
	for _, k := range []string{"app:", "route:", "node:", "net:", "host:"} {
		if !strings.Contains(actPlaceholder(false), k) {
			t.Errorf("placeholder lacks %s: %q", k, actPlaceholder(false))
		}
	}
	sugs := u.actSuggest("arc")
	if len(sugs) < 2 || sugs[0].kind != "kw" {
		t.Fatalf("arc suggests %+v", sugs)
	}
	if !slices.ContainsFunc(sugs, func(sg actSug) bool { return sg.field == "app" && sg.v == "Arc" }) {
		t.Errorf("arc does not offer app Arc: %+v", sugs)
	}
	for _, sg := range u.actSuggest("net:") {
		if sg.kind != "kw" && sg.field != "net" {
			t.Errorf("net: offers %+v", sg)
		}
	}
}

// A condition is a value toggled in or out; one left without values goes,
// and a new one takes 不是 from the popover, which it then clears.
func TestActivityToggle(t *testing.T) {
	u := actData()
	s := u.actConnSrc()
	s.toggle("app", "Arc", u.act.popNeg)
	s.toggle("app", "Docker", u.act.popNeg)
	if cd := s.cond("app"); cd == nil || !slices.Equal(cd.Values, []string{"Arc", "Docker"}) || cd.Neg {
		t.Fatalf("two values: %+v", cd)
	}
	before := u.act.conds.Peek()
	s.toggle("app", "Arc", u.act.popNeg)
	if !slices.Equal(before[0].Values, []string{"Arc", "Docker"}) {
		t.Errorf("a toggle changed the conditions it replaced: %+v", before)
	}
	s.toggle("app", "Docker", u.act.popNeg)
	if s.cond("app") != nil || len(u.act.conds.Peek()) != 0 {
		t.Errorf("a condition without values stays: %+v", u.act.conds.Peek())
	}
	u.act.popNeg.Set(true)
	s.toggle("net", "UDP", u.act.popNeg)
	if cd := s.cond("net"); cd == nil || !cd.Neg || u.act.popNeg.Peek() {
		t.Errorf("不是: %+v, neg left %v", cd, u.act.popNeg.Peek())
	}
	if !condsEqual([]actCond{{Field: "a", Values: []string{"x"}}}, []actCond{{Field: "a", Values: []string{"x"}}}) ||
		condsEqual([]actCond{{Field: "a", Values: []string{"x"}}}, []actCond{{Field: "a", Neg: true, Values: []string{"x"}}}) {
		t.Error("condsEqual")
	}
}

// actBarParts is the connections' filter bar and the result's line under
// it, as the page has them.
func actBarParts(u *UI) *ui.Tester {
	tt := ui.NewTester(func() {
		p := palette()
		u.actBar(p, u.actConnSrc(), nil, func() { u.actResultHead(p) })
	}, 1060, 500)
	tt.Advance(time.Second)
	return tt
}

// The filter bar: a value becomes a chip, Backspace in an empty bar takes
// the last condition out, Enter takes the words as a keyword, Down and
// Enter the value offered under them; 清除筛选 empties it.
func TestActivityFilterBarParts(t *testing.T) {
	u := actData()
	tt := actBarParts(u)
	if !tt.HasText("全部断开") || !hasTextPart(tt, "活跃 13") {
		t.Errorf("no filter, no 全部断开: %q", tt.Texts())
	}
	u.act.showConnsOf("app", "Arc")
	u.act.status.Set(0)
	tt.Advance(time.Second)
	if !tt.HasText("Arc") || !tt.HasText("筛选出") || !hasTextPart(tt, "清除筛选") {
		t.Errorf("chip or title missing: %q", tt.Texts())
	}
	shot(t, tt, "activity-filtered-bar")
	u.actConnSrc().toggle("route", "other", u.act.popNeg)
	if len(u.act.conds.Peek()) != 2 {
		t.Fatalf("conds %+v", u.act.conds.Peek())
	}
	if err := tt.Click("筛选连接"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if c := u.act.conds.Peek(); len(c) != 1 || c[0].Field != "app" {
		t.Errorf("Backspace left %+v", c)
	}
	u.act.conds.Set(nil)
	tt.Type("docker")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if u.act.q.Peek() != "docker" || len(u.act.conds.Peek()) != 0 {
		t.Errorf("Enter on docker: q %q conds %+v", u.act.q.Peek(), u.act.conds.Peek())
	}
	u.act.q.Set("")
	tt.Frame()
	tt.Type("docker")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if u.act.q.Peek() != "" || len(u.act.conds.Peek()) != 1 {
		t.Errorf("Down, Enter on docker: q %q conds %+v", u.act.q.Peek(), u.act.conds.Peek())
	}
	if err := tt.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.act.filtered() || !tt.HasText("全部断开") {
		t.Errorf("清除筛选 left %+v %q: %q", u.act.conds.Peek(), u.act.q.Peek(), tt.Texts())
	}
	// No close in a view without active connections.
	u.act.status.Set(slices.Index(actStatuses, "closed"))
	tt.Advance(time.Second)
	if hasTextPart(tt, "断开") {
		t.Errorf("已关闭 offers to close: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// 断开这 N 个 waits for a second click, then closes what the filter keeps;
// unclicked, it puts itself back after 3 s.
func TestActivityCloseArmsParts(t *testing.T) {
	u := actData()
	tt := actBarParts(u)
	before := u.act.count("active")
	u.act.q.Set("route:媒体")
	tt.Advance(time.Second)
	// Four connections of 流媒体, three of them active.
	if err := tt.Click("断开这 3 个"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("确认断开 3 个？") {
		t.Fatalf("not armed: %q", tt.Texts())
	}
	tt.Advance(3500 * time.Millisecond)
	if !tt.HasText("断开这 3 个") {
		t.Errorf("did not disarm after 3 s: %q", tt.Texts())
	}
	tt.Click("断开这 3 个")
	tt.Frame()
	if err := tt.Click("确认断开 3 个？"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, c := range u.act.conns.Peek() {
		if c.Route == "media" && c.Status == "active" {
			t.Errorf("%s still active", c.Host)
		}
	}
	if n := before - u.act.count("active"); n != 3 {
		t.Errorf("closed %d", n)
	}
	noUntracked(t, tt)
}

// ＋ 筛选 opens the fields; a field, its values; a value, a condition.
func TestActivityAddFilterParts(t *testing.T) {
	u := actData()
	tt := actBarParts(u)
	if err := tt.Click("＋ 筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !hasTextPart(tt, "也可以直接在框里输入") {
		t.Fatalf("＋ 筛选 opened no field list: %q", tt.Texts())
	}
	shot(t, tt, "activity-add-filter")
	noUntracked(t, tt)
}

// A failed connection says why where its numbers would be only if nothing
// went through it.
func TestActivityFailedRow(t *testing.T) {
	u := actUI(t)
	conns := slices.Clone(u.act.conns.Peek())[:2]
	for i := range conns {
		conns[i].Status, conns[i].Error, conns[i].End = "failed", "dial tcp 1.2.3.4:443: i/o timeout", time.Now()
		conns[i].Down, conns[i].Up, conns[i].DownRate, conns[i].UpRate = 0, 0, 0, 0
	}
	conns[1].Down = 7 << 20
	u.act.apply(conns, nil)
	u.act.status.Set(slices.Index(actStatuses, "failed"))
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Frame()
	tt.Advance(time.Second)
	if want := actShortErr(conns[0].Error); !tt.HasExactText(want) {
		t.Errorf("the one nothing went through has no %q", want)
	}
	if want := fmtBytes(conns[1].Down); !tt.HasExactText(want) {
		t.Errorf("the one that failed on the way has no %q", want)
	}
}

// When the fastest connection drops in rank, the new leader takes
// its place at the top without scrolling the table.
func TestActivityRateSortKeepsPosition(t *testing.T) {
	u := actUI(t)
	conns := make([]Conn, 102)
	for i := range conns {
		conns[i] = Conn{ID: fmt.Sprint(i), Host: fmt.Sprintf("host%d.example", i), Status: "active", DownRate: int64(102-i) * 1000}
	}
	u.act.apply(conns, nil)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	top, ok := tt.Find(conns[0].Host)
	if !ok {
		t.Fatal("missing first connection")
	}

	conns = slices.Clone(conns)
	conns[0].DownRate = 41500
	u.act.apply(conns, nil)
	tt.Advance(time.Second)
	if got := u.act.rows.Peek()[60]; got.ID != conns[0].ID || got.DownRate != 41500 {
		t.Errorf("row 60 has ID %q and rate %d", got.ID, got.DownRate)
	}
	if next, ok := tt.Find(conns[1].Host); !ok || next.Y < top.Y-1 || next.Y > top.Y+1 {
		t.Errorf("new leader at %v, want the previous top at %v", next, top)
	}
}

// TestActivityNumbersFollow: as the connections' numbers change, the rows
// stand and only the cells with the numbers are measured again.
func TestActivityNumbersFollow(t *testing.T) {
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Frame()
	tt.Advance(time.Second)
	before := tt.Stats().Made
	conns := slices.Clone(u.act.conns.Peek())
	for i := range conns {
		if conns[i].Status == "active" {
			conns[i].Down += 1 << 20
			conns[i].DownRate = conns[i].DownRate * 3 / 2
		}
	}
	top := conns[0]
	u.act.apply(conns, nil)
	tt.Frame()
	for _, want := range []string{fmtBytes(top.Down), fmtRate(top.DownRate + top.UpRate)} {
		if !tt.HasExactText(want) {
			t.Errorf("the first row has no %q of the new reading", want)
		}
	}
	if n := tt.Stats().Made - before; n > 0 {
		t.Errorf("%d elements were made again for the numbers", n)
	}
	if err := tt.Click(top.Host); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	conns = slices.Clone(conns)
	conns[0].Down += 5 << 20
	u.act.apply(conns, nil)
	tt.Frame()
	if want := fmtBytes(conns[0].Down); !tt.HasExactText(want) {
		t.Errorf("the open row has no %q", want)
	}
}

// A detail holds the order only while its connection belongs to the table.
func TestActivityDetailOrder(t *testing.T) {
	for _, action := range []string{"close", "bulk", "closed", "removed", "hover", "search", "all", "empty", "logs"} {
		t.Run(action, func(t *testing.T) {
			u := actUI(t)
			conns := []Conn{
				{ID: "0", Host: "drop.example", Status: "active", DownRate: 4000},
				{ID: "1", Host: "first.keep", Status: "active", DownRate: 3000},
				{ID: "2", Host: "second.keep", Status: "active", DownRate: 2000},
				{ID: "3", Host: "drop.other", Status: "active", DownRate: 1000},
			}
			u.act.apply(conns, nil)
			if action == "all" {
				u.act.status.Set(slices.Index(actStatuses, "all"))
			}
			tt := ui.NewTester(u.view, 1060, 760)
			tt.Advance(time.Second)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
			}
			click(conns[0].Host)
			if u.act.open.Peek() != "0" || !tt.HasText("复制域名") {
				t.Fatal("detail did not open")
			}
			away := ui.Point{X: 500, Y: 40}
			tt.MoveTo(away)
			tt.Advance(time.Second)
			if !u.act.hold.Peek() {
				t.Fatal("open detail did not hold the order")
			}

			switch action {
			case "close", "all":
				click("×")
				if u.act.conns.Peek()[0].Status != "closed" {
					t.Fatal("× did not close the expanded connection")
				}
			case "bulk":
				u.act.q.Set("drop")
				tt.Advance(time.Second)
				click("断开这 2 个")
				click("确认断开 2 个？")
				if u.act.count("active") != 2 || u.act.open.Peek() != "" {
					t.Errorf("after bulk close: active %d, open %q", u.act.count("active"), u.act.open.Peek())
				}
				u.act.q.Set("")
			case "closed":
				next := slices.Clone(conns)
				next[0].Status, next[0].End, next[0].DownRate = "closed", time.Now(), 0
				u.act.apply(next, nil)
			case "removed", "hover":
				if action == "hover" {
					box, _ := tt.Find(conns[0].Host)
					tt.MoveTo(box.Center())
				}
				u.act.apply(conns[1:], nil)
			case "search":
				u.act.q.Set("keep")
			case "empty":
				u.act.apply(nil, nil)
				tt.Advance(time.Second)
				if u.act.open.Peek() != "" {
					t.Error("empty table kept its detail")
				}
				u.act.apply(conns, nil)
			case "logs":
				click("日志")
				escape(tt)
				if u.closes != 1 || u.act.open.Peek() != "0" {
					t.Errorf("Escape in logs: closes %d, open %q", u.closes, u.act.open.Peek())
				}
				click("连接")
				if !tt.HasText("复制域名") || !u.act.hold.Peek() {
					t.Error("returning to connections lost the detail")
				}
				click("日志")
				u.act.apply(conns[1:], nil)
				click("连接")
			}
			tt.Advance(time.Second)
			if action != "all" && u.act.open.Peek() != "" {
				t.Errorf("hidden detail still open: %q", u.act.open.Peek())
			}
			if action != "hover" {
				tt.MoveTo(away)
				tt.Advance(time.Second)
			}

			// Reverse the two surviving rates without changing the filter.
			first, second := conns[1].Host, conns[2].Host
			if !above(tt, first, second) {
				t.Fatalf("initial order: %v", ys(tt, first, second))
			}
			next := slices.Clone(u.act.conns.Peek())
			for i := range next {
				if next[i].ID == "2" {
					next[i].DownRate = 5000
				}
			}
			u.act.apply(next, nil)
			tt.Advance(time.Second)
			if action == "hover" || action == "all" {
				if !u.act.hold.Peek() || !above(tt, first, second) {
					t.Errorf("order not held: %v", ys(tt, first, second))
				}
				if action == "all" {
					if u.act.open.Peek() != "0" || !tt.HasText("复制域名") {
						t.Error("closed connection lost its detail in All")
					}
					return
				}
				tt.MoveTo(away)
				tt.Advance(time.Second)
			}
			if u.act.hold.Peek() || !above(tt, second, first) {
				t.Errorf("order did not resume: hold %v, positions %v", u.act.hold.Peek(), ys(tt, second, first))
			}
			if action == "search" {
				u.act.q.Set("")
				tt.Advance(time.Second)
				if u.act.open.Peek() != "" || tt.HasText("复制域名") {
					t.Error("clearing the search reopened the detail")
				}
			}
		})
	}
}

// The result's line says the order is held only while it keeps a row
// from where it sorts to now, not for the pointer alone.
func TestActivityOrderHeldMark(t *testing.T) {
	u := actUI(t)
	conns := []Conn{
		{ID: "1", Host: "first.keep", Status: "active", DownRate: 3000},
		{ID: "2", Host: "second.keep", Status: "active", DownRate: 2000},
	}
	u.act.apply(conns, nil)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	box, _ := tt.Find("first.keep")
	tt.MoveTo(box.Center())
	tt.Advance(time.Second)
	if !u.act.hold.Peek() || tt.HasText("顺序暂不更新") {
		t.Fatalf("pointer alone: hold %v, mark %v", u.act.hold.Peek(), tt.HasText("顺序暂不更新"))
	}
	next := slices.Clone(conns)
	next[1].DownRate = 5000
	u.act.apply(next, nil)
	tt.Advance(time.Second)
	if !above(tt, "first.keep", "second.keep") || !tt.HasText("顺序暂不更新") {
		t.Fatalf("held order: positions %v, mark %v", ys(tt, "first.keep", "second.keep"), tt.HasText("顺序暂不更新"))
	}
	tt.MoveTo(ui.Point{X: 500, Y: 40})
	tt.Advance(time.Second)
	if !above(tt, "second.keep", "first.keep") || tt.HasText("顺序暂不更新") {
		t.Fatalf("released: positions %v, mark %v", ys(tt, "second.keep", "first.keep"), tt.HasText("顺序暂不更新"))
	}
}

func TestActivityDetailOffscreen(t *testing.T) {
	u := actUI(t)
	conns := demoConns(time.Now())
	conns[0].Host, conns[0].DownRate = "leader.example", 1<<24
	u.act.apply(conns, nil)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	first := conns[0]
	if err := tt.Click(actTarget(first)); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	box, ok := tt.Find(actTarget(first))
	if !ok || !tt.HasText("复制域名") {
		t.Fatal("missing expanded first row")
	}
	tt.Scroll(box.Center(), 0, 4000)
	tt.Advance(time.Second)
	tt.MoveTo(ui.Point{X: 500, Y: 40})
	tt.Advance(time.Second)
	if row, ok := tt.Find(actTarget(first)); ok && row.Y+row.H >= 0 {
		t.Fatalf("first row still in view at %v", row)
	}
	// Another connection overtakes it while the detail is out of view.
	next := slices.Clone(conns)
	next[1].DownRate = 1 << 25
	u.act.apply(next, nil)
	tt.Advance(time.Second)
	if u.act.rows.Peek()[0].ID != first.ID || u.act.open.Peek() != first.ID || !u.act.hold.Peek() {
		t.Errorf("offscreen detail: open %q, hold %v", u.act.open.Peek(), u.act.hold.Peek())
	}
}

// Escape closes an expanded log only while the Logs tab is shown.
func TestActivityLogEscapeScopedToTab(t *testing.T) {
	u := actUI(t)
	u.act.showLogs()
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	const logText = "东京 02 健康检查超时（连续第 3 次）"
	click(logText)
	open := u.act.logOpen.Peek()
	if open == 0 || !tt.HasText("复制这一行") {
		t.Fatalf("log detail did not open: logOpen %d", open)
	}

	click("连接")
	if u.act.open.Peek() != "" {
		t.Fatalf("unexpected open connection: %q", u.act.open.Peek())
	}
	// Click blank space so no text field holds focus.
	tt.ClickAt(ui.Point{X: 1040, Y: 740})
	tt.Advance(time.Second)
	escape(tt)
	if u.closes != 1 || u.act.logOpen.Peek() != open {
		t.Errorf("Escape in connections: closes %d, logOpen %d (want %d)", u.closes, u.act.logOpen.Peek(), open)
	}

	click("日志")
	if u.act.logOpen.Peek() != open || !tt.HasText("复制这一行") {
		t.Fatalf("returning to logs lost the detail: logOpen %d", u.act.logOpen.Peek())
	}
	escape(tt)
	if u.act.logOpen.Peek() != 0 || u.closes != 1 || tt.HasText("复制这一行") {
		t.Errorf("Escape in logs: closes %d, logOpen %d", u.closes, u.act.logOpen.Peek())
	}
	noUntracked(t, tt)
}
