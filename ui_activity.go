package main

// 活动: three sources side by side, each a word of the page's head —
// 连接, every connection Bowel carries; 日志, the core's log; and 设备, who
// uses the gateway, where there can be one. The connections have a filter
// (ui_activity_filter.go), the result's title with its 断开, and a
// virtualized table whose rows open into their detail. While the page
// shows and is not paused, a poller fetches the connections and the log
// once a second and applies them on the main thread.
//
// Design: prototype/activity.html; docs/product-ia.md §5.1.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

const (
	actMaxLogs = 2000
	actArmFor  = 3 * time.Second
	actMono    = "SF Mono, Menlo, monospace"
)

// The page's sources, each a tab.
const (
	actTabConns = "conns"
	actTabLogs  = "logs"
	actTabDevs  = "devices"
)

// Statuses in the order of the status control; the zero value is active.
var actStatuses = []string{"active", "closed", "failed", "blocked", "all"}

// Log levels in the order of the level control; the zero value is all.
var actLevels = []struct{ id, zh, en, tag string }{
	{"", "全部", "All", ""}, {"debug", "调试", "Debug", "DBG"}, {"info", "信息", "Info", "INFO"}, {"warning", "警告", "Warning", "WARN"}, {"error", "错误", "Error", "ERR"},
}

// activityUI is the page's state: what it shows and how, in signals the
// views follow (newActivityUI makes them), and the data the poller brings.
type activityUI struct {
	// tab is the source shown: actTabConns, actTabLogs or actTabDevs.
	tab *ui.Signal[string]

	// Devices: the query, the filter (all, online, offline) and the one
	// whose comings and goings show.
	devQ     *ui.Signal[string]
	devSt    *ui.Signal[int]
	devOpen  *ui.Signal[string]
	devConds *ui.Signal[[]actCond]

	// Connections: the words typed in the filter, its conditions, and
	// the status they are seen in.
	q      *ui.Signal[string]
	conds  *ui.Signal[[]actCond]
	status *ui.Signal[int]    // index in actStatuses
	sort   *ui.Signal[string] // rate, down, up, dur, app, host, rule or exit ("" is rate)
	asc    *ui.Signal[bool]
	open   *ui.Signal[string] // the connection whose detail shows

	// 断开筛选结果 waits for a second click: armed is the filter it was
	// armed for (sig), "" while it is not; disarm stops the timer that
	// puts it back after actArmFor.
	armed  *ui.Signal[string]
	disarm func()

	// The filter's popover: whether it shows, the field it is about ("" is
	// the list of fields), whether it hangs from that field's chip (else
	// from ＋ 筛选), the search among the values, and 不是 for a condition
	// not made yet.
	pop      *ui.Signal[bool]
	popField *ui.Signal[string]
	popPill  *ui.Signal[bool]
	popQ     *ui.Signal[string]
	popNeg   *ui.Signal[bool]

	// Logs. errSeen is the last line seen on the logs: the errors after it
	// are new, and the head says so.
	level    *ui.Signal[int] // index in actLevels
	logQ     *ui.Signal[string]
	logConds *ui.Signal[[]actCond]
	errSeen  *ui.Signal[int64]

	paused *ui.Signal[bool]

	// The phone's layout (ui_activity_phone.go): whether the page was made
	// at a phone's width, and its sheets: a connection's detail (open
	// names it), a line of the log (logOpen names it), the address tester.
	phone               bool
	connSheet, logSheet *ui.Signal[bool]
	testSheet           *ui.Signal[bool]
	// searching says the dock's search has the focus; qGen is bumped by
	// its 取消, to drop it.
	searching *ui.Signal[bool]
	qGen      *ui.Signal[int]
	logOpen   *ui.Signal[int64]
	// shownConn and shownLog are what the sheets showed last: they stay
	// in them while they go.
	shownConn Conn
	shownLog  LogLine

	// Data, written only on the main thread. lastSeq is the last line of
	// the log taken.
	conns   *ui.Signal[[]Conn]
	logs    *ui.Signal[[]LogLine]
	lastSeq int64
	polling bool

	// rows are the connections the filter keeps, sorted (actFiltered), for
	// as long as the page shows.
	rows *ui.Memo[[]Conn]
	// hold keeps the rows' order while the pointer is over them or one
	// is open (holdOrder): a table sorted by rate would otherwise move a
	// row away from under the click about to land on it. held is the
	// order they had, and heldSort the filters and the order it was for.
	hold     *ui.Signal[bool]
	held     []Conn
	heldSort string
	// heldBack is whether the hold has kept the rows from the order
	// they sort to now: the result's line says so (actOrderHeld).
	heldBack bool
}

// newActivityUI is the page as it opens: the active connections, by rate.
func newActivityUI() activityUI {
	return activityUI{
		tab:  ui.NewSignal(actTabConns),
		devQ: ui.NewSignal(""), devSt: ui.NewSignal(0), devOpen: ui.NewSignal(""), devConds: newConds(),
		q: ui.NewSignal(""), conds: newConds(), status: ui.NewSignal(0), sort: ui.NewSignal(""), asc: ui.NewSignal(false), open: ui.NewSignal(""),
		armed: ui.NewSignal(""),
		pop:   ui.NewSignal(false), popField: ui.NewSignal(""), popPill: ui.NewSignal(false), popQ: ui.NewSignal(""), popNeg: ui.NewSignal(false),
		level: ui.NewSignal(0), logQ: ui.NewSignal(""), logConds: newConds(), errSeen: ui.NewSignal[int64](0),
		paused:    ui.NewSignal(false),
		connSheet: ui.NewSignal(false), logSheet: ui.NewSignal(false), testSheet: ui.NewSignal(false),
		searching: ui.NewSignal(false), qGen: ui.NewSignal(0), logOpen: ui.NewSignal[int64](0),
		conns: ui.NewSignalFunc([]Conn(nil), nil),
		logs:  ui.NewSignalFunc([]LogLine(nil), nil),
		hold:  ui.NewSignal(false),
	}
}

// filterApp opens the page on one app's connections.
func (a *activityUI) filterApp(app string) { a.showConnsOf("app", app) }

// showLogs opens the page on its logs.
func (a *activityUI) showLogs() { a.tab.Set(actTabLogs) }

// showDevices opens the page on the devices that use the gateway.
func (a *activityUI) showDevices() { a.tab.Set(actTabDevs) }

// logTab and devTab say which source shows: the logs, the devices.
func (a *activityUI) logTab() bool { return a.tab.Get() == actTabLogs }
func (a *activityUI) devTab() bool { return a.tab.Get() == actTabDevs }

// ---- Data ----

// apply takes a fetch: the connections as they are, and the log lines
// after the last one seen.
func (a *activityUI) apply(conns []Conn, logs []LogLine) {
	a.conns.Set(conns)
	old := a.logs.Peek()
	var add []LogLine
	for _, l := range logs {
		if l.Seq > a.lastSeq {
			add = append(add, l)
			a.lastSeq = l.Seq
		}
	}
	if len(add) == 0 {
		return
	}
	// A new slice: the one before may be what a list shows.
	all := make([]LogLine, 0, min(len(old)+len(add), actMaxLogs))
	if n := len(old) + len(add) - actMaxLogs; n > 0 {
		if n >= len(old) {
			add, old = add[n-len(old):], nil
		} else {
			old = old[n:]
		}
	}
	a.logs.Set(append(append(all, old...), add...))
}

// poll starts the poller unless one runs: while the page shows, the
// window is visible and the page is not paused, it fetches the
// connections and the new log lines once a second.
func (a *activityUI) poll(u *UI) {
	if a.polling || a.paused.Peek() || u.app == nil || u.win == nil {
		return
	}
	a.polling = true
	win := u.win
	conns := u.app.connections
	if u.demo.Load() {
		conns = func() []Conn { return demoConns(time.Now()) }
	}
	go a.pollWith(func(after int64) ([]Conn, []LogLine) { return conns(), u.app.logs(after) },
		func(fn func()) { win.Update(fn) },
		func() bool { return u.page.Peek() == "activity" && !a.paused.Peek() && win.IsVisible() },
		time.Second)
}

// pollWith is the poller's loop: fetch off the main thread, then on it
// (through update) apply what came if the page still wants it, or stop.
func (a *activityUI) pollWith(fetch func(after int64) ([]Conn, []LogLine), update func(func()), wanted func() bool, every time.Duration) {
	after := int64(-1) // read on the main thread before the first fetch
	for {
		if after < 0 {
			ch := make(chan int64, 1)
			update(func() { ch <- a.lastSeq })
			after = <-ch
		}
		conns, logs := fetch(after)
		if len(logs) > 0 {
			after = max(after, logs[len(logs)-1].Seq)
		}
		more := make(chan bool, 1)
		update(func() {
			if !wanted() {
				a.polling = false
				more <- false
				return
			}
			a.apply(conns, logs)
			more <- true
		})
		if !<-more {
			return
		}
		time.Sleep(every)
	}
}

// close marks connections closed at once and asks the core to close them.
func (a *activityUI) close(u *UI, ids []string) {
	if len(ids) == 0 {
		return
	}
	now := time.Now()
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	conns := slices.Clone(a.conns.Peek())
	for i := range conns {
		if set[conns[i].ID] && conns[i].Status == "active" {
			conns[i].Status, conns[i].End, conns[i].DownRate, conns[i].UpRate = "closed", now, 0, 0
		}
	}
	a.conns.Set(conns)
	if u.app != nil {
		u.do(func() error { return u.app.closeConns(ids) })
	}
}

// ---- Querying ----

func (a *activityUI) statusID() string {
	return actStatuses[min(max(a.status.Get(), 0), len(actStatuses)-1)]
}

func (a *activityUI) count(status string) int {
	n := 0
	for _, c := range a.conns.Get() {
		if status == "all" || c.Status == status {
			n++
		}
	}
	return n
}

// actNode is the name a connection's exit goes by, 直连 when direct.
func actNode(c Conn) string {
	if c.Status == "blocked" {
		return whyWord(c.Why) // it left by nothing
	}
	if c.Node == "" {
		return i18n.T("直连", "Direct")
	}
	return c.Node
}

// actMatch says whether a connection matches the query: words of the form
// app:, route: (id or name), node:, host:, src: (a device's name or
// address, or 本机) or net: match that field, others any.
func (u *UI) actMatch(c Conn, q string, devs map[string]string) bool {
	if strings.TrimSpace(q) == "" {
		return true
	}
	rname := strings.ToLower(u.route(c.Route).Name)
	node := strings.ToLower(actNode(c))
	host := strings.ToLower(c.Host)
	dev, isDev := devs[c.Source]
	src := strings.ToLower(dev + " " + c.Source)
	if !isDev {
		src = strings.ToLower(i18n.T("本机", "This computer") + " local")
	}
	for _, t := range strings.Fields(strings.ToLower(q)) {
		k, v, ok := strings.Cut(t, ":")
		if !ok {
			k, v = "", t
		}
		var hit bool
		switch k {
		case "app":
			hit = strings.Contains(strings.ToLower(c.App), v)
		case "route":
			hit = strings.Contains(rname, v) || strings.Contains(strings.ToLower(c.Route), v)
		case "node":
			hit = strings.Contains(node, v)
		case "host":
			hit = strings.Contains(host, v)
		case "src", "dev":
			hit = strings.Contains(src, v)
		case "net":
			hit = strings.EqualFold(c.Network, v)
		default:
			hay := strings.ToLower(strings.Join([]string{c.App, c.Host, c.IP, c.Rule, c.Payload, rname, node, dev}, " "))
			hit = strings.Contains(hay, t)
		}
		if !hit {
			return false
		}
	}
	return true
}

// actFiltered is the connections the query and the filters keep, sorted;
// while hold is on, in the order they had, the new ones under them.
func (u *UI) actFiltered() []Conn {
	a := &u.act
	sorted := a.sig() + "\x00" + a.sort.Get() + "\x00" + strconv.FormatBool(a.asc.Get())
	rows := u.actFilter(uiNow())
	a.heldBack = false
	if a.hold.Get() && sorted == a.heldSort {
		// Only the numbers changed: the rows stay where they are, new
		// ones under them, until the pointer leaves.
		held := holdOrder(rows, a.held, func(c Conn) string { return c.ID })
		a.heldBack = !slices.EqualFunc(rows, held, func(x, y Conn) bool { return x.ID == y.ID })
		rows = held
	}
	a.held, a.heldSort = rows, sorted
	return rows
}

// actOrderHeld is whether the rows are held out of the order they sort
// to now, followed: they would have moved but for the pointer or an
// open detail.
func (u *UI) actOrderHeld() bool {
	u.actRows()
	return u.act.heldBack
}

// actRows is actFiltered, followed: the page's memo while it shows.
func (u *UI) actRows() []Conn {
	if m := u.act.rows; m != nil {
		return m.Get()
	}
	return u.actFiltered()
}

func (u *UI) actFilter(now time.Time) []Conn {
	a := &u.act
	return u.actFilterBy(a.q.Get(), a.conds.Get(), a.statusID(), a.sort.Get(), a.asc.Get(), now)
}

// actFilterBy is the connections words q, conditions conds and status st
// keep, sorted by by.
func (u *UI) actFilterBy(q string, conds []actCond, st, by string, asc bool, now time.Time) []Conn {
	a := &u.act
	devs := u.actDevNames()
	var out []Conn
	for _, c := range a.conns.Get() {
		switch {
		case st != "all" && c.Status != st:
		case !condsMatch(conds, c, devs):
		case !u.actMatch(c, q, devs):
		default:
			out = append(out, c)
		}
	}
	if words := u.actWords(by, devs); words != nil {
		// What a column of words shows, without case; a row that shows
		// nothing there goes last either way.
		w := make(map[string]string, len(out))
		for _, c := range out {
			w[c.ID] = strings.ToLower(words(c))
		}
		sort.SliceStable(out, func(i, j int) bool {
			wi, wj := w[out[i].ID], w[out[j].ID]
			switch {
			case (wi == "") != (wj == ""):
				return wj == ""
			case wi != wj:
				return wi < wj == asc
			}
			return out[i].Start.After(out[j].Start) // newest first among equals
		})
		return out
	}
	key := func(c Conn) float64 {
		switch by {
		case "down":
			return float64(c.Down)
		case "up":
			return float64(c.Up)
		case "dur":
			return float64(actDuration(c, now))
		}
		return float64(c.DownRate + c.UpRate)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ki, kj := key(out[i]), key(out[j])
		if ki != kj {
			return ki < kj == asc
		}
		return out[i].Start.After(out[j].Start) // newest first among equals
	})
	return out
}

// actWords is the text a column of words sorts its rows by, as the row
// shows it, or nil for a column of numbers.
func (u *UI) actWords(key string, devs map[string]string) func(Conn) string {
	switch key {
	case "app":
		return func(c Conn) string { return actSource(c, devs) }
	case "host":
		return actTarget
	case "rule":
		return u.actRuleWord
	case "exit":
		return func(c Conn) string { return u.actRouteName(c) + " · " + actNode(c) }
	}
	return nil
}

// sig names the filter, so an armed 断开 disarms when it changes.
func (a *activityUI) sig() string {
	return strings.Join([]string{a.q.Get(), a.statusID(), condsSig(a.conds.Get())}, "\x00")
}

// actSource is who opened a connection: the device through the gateway,
// or the app on this computer.
func actSource(c Conn, devs map[string]string) string {
	if d, ok := devs[c.Source]; ok {
		return d
	}
	return c.App
}

func actDuration(c Conn, now time.Time) time.Duration {
	if c.Start.IsZero() {
		return 0
	}
	end := now
	if !c.End.IsZero() {
		end = c.End
	}
	return max(0, end.Sub(c.Start))
}

func actFmtDur(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	case s < 86400:
		return fmt.Sprintf("%dh %02dm", s/3600, s/60%60)
	}
	return fmt.Sprintf("%dd %dh", s/86400, s/3600%24)
}

func actTarget(c Conn) string {
	h := c.Host
	if h == "" {
		h = c.IP
	}
	return fmt.Sprintf("%s:%d", h, c.Port)
}

// actShortErr is the last part of an error, as "i/o timeout" of
// "dial tcp 1.2.3.4:443: i/o timeout", for a row; the detail has it all.
func actShortErr(e string) string {
	if e == "" {
		return i18n.T("连接失败", "Connection failed")
	}
	if i := strings.LastIndex(e, ": "); i >= 0 && i+2 < len(e) {
		return e[i+2:]
	}
	return e
}

func actRule(c Conn) string {
	if c.Payload == "" {
		return c.Rule
	}
	return c.Rule + "(" + c.Payload + ")"
}

// actRuleWord is actRule with a rule set under the name people gave it.
func (u *UI) actRuleWord(c Conn) string {
	return ruleWord(c, u.shownSettings().Routing.Services)
}

// ruleWord is actRule with a rule set of services under the name people
// gave it.
func ruleWord(c Conn, services []routes.ServiceConf) string {
	if c.Rule == "RuleSet" {
		for _, s := range services {
			if s.Source != "" && c.Payload == routes.RuleSetProvider(s.ID) {
				return c.Rule + "(" + s.Name + ")"
			}
		}
	}
	return actRule(c)
}

func (u *UI) actRouteName(c Conn) string {
	if n := u.route(c.Route).Name; n != "" {
		return n
	}
	if c.Route != "" {
		return c.Route
	}
	return i18n.T("未知路由", "Unknown route")
}

// ---- The page ----

// actRowsFor makes the connections the filter keeps, which the table and
// the bar over it show, for the page being built.
func (u *UI) actRowsFor() {
	a := &u.act
	// This page's: a page made anew (the window's tree with a language)
	// sets its own before the old one's cleanup runs, which leaves it.
	rows := ui.NewMemoFunc(u.actFiltered, nil)
	a.rows = rows
	ui.OnCleanup(func() {
		if a.rows == rows {
			a.rows = nil
		}
	})
}

func (u *UI) activityPage(p *pal) {
	c := ui.Current()
	a := &u.act
	// The poller runs while the page shows, live, in a window in use;
	// it stops itself when they are not, and starts again here.
	active := c.WindowActive()
	ui.Watch(func() bool { return u.onPage("activity") && !a.paused.Get() && active.Get() }, func(on, _ bool) {
		if on {
			a.poll(u)
		}
	})
	// The errors on the screen are seen.
	ui.Watch(func() int64 {
		if !u.onPage("activity") || !a.logTab() {
			return -1
		}
		a.logs.Get()
		return a.lastSeq
	}, func(seq, _ int64) {
		if seq >= 0 {
			a.errSeen.Set(seq)
		}
	})
	u.actRowsFor()
	ui.DynamicOn(onPhone, func(phone bool) {
		a.phone = phone
		if phone {
			u.actPhonePage(p) // ui_activity_phone.go
			return
		}
		u.actDeskPage(p)
	})
}

// actDeskPage is the page at a desktop's width.
func (u *UI) actDeskPage(p *pal) {
	a := &u.act
	// Escape closes an open connection's detail; with none open it puts
	// the window away (view). An open popover of the filter closes first.
	ui.DynamicOn(func() bool {
		return u.onPage("activity") && a.tab.Get() == actTabConns && a.open.Get() != "" && !a.pop.Get()
	}, func(on bool) {
		if on {
			escAway(func() { a.open.Set("") })
		}
	})
	ui.DynamicOn(func() bool {
		return u.onPage("activity") && a.tab.Get() == actTabLogs && a.logOpen.Get() != 0 && !a.pop.Get()
	}, func(on bool) {
		if on {
			escAway(func() { a.logOpen.Set(0) })
		}
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		u.actHead(p)
		ui.Show(func() bool { return u.tick.Get().AppsUnknown }, func() {
			ui.Text(appsUnknownNote()).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.Padding(10, paneX, 0, paneX))
		})
		ui.DynamicOn(a.tab.Get, func(tab string) {
			switch tab {
			case actTabDevs:
				u.actDevBar(p)
				remoteBlock(nil, func() { u.actDevList(p) })
			case actTabLogs:
				u.actLogBar(p)
				remoteBlock(nil, func() { u.actLogList(p) })
			default:
				u.actFilterBar(p)
				remoteBlock(func() bool {
					open := u.act.open.Peek() != ""
					u.act.open.Set("")
					return open
				}, func() { ui.DynamicOn(actNarrow, func(bool) { u.actTable(p) }) })
			}
		})
	})
}

// newErrors is how many error lines came since the logs were last on the
// screen.
func (a *activityUI) newErrors() int {
	logs, seen := a.logs.Get(), a.errSeen.Get()
	n := 0
	for i := len(logs) - 1; i >= 0 && logs[i].Seq > seen; i-- {
		if actLevel(logs[i].Level) == "error" {
			n++
		}
	}
	return n
}

// showErrors opens the logs on their errors.
func (a *activityUI) showErrors() {
	a.tab.Set(actTabLogs)
	a.logQ.Set("")
	a.logConds.Set(nil)
	a.level.Set(slices.IndexFunc(actLevels, func(l struct{ id, zh, en, tag string }) bool { return l.id == "error" }))
}

// actOnline is how many devices are online now.
func (u *UI) actOnline() int {
	n := 0
	for _, d := range u.snap.Get().Devices {
		if d.Online {
			n++
		}
	}
	return n
}

// actHead is the page's head: the three sources, each a word, side by
// side; and on the right the traffic, the errors not yet seen, and 实时.
func (u *UI) actHead(p *pal) {
	a := &u.act
	type lens struct {
		tab, key, label string
		count           func() string
	}
	lenses := []lens{{actTabConns, "conns", i18n.T("连接", "Connections"), nil}, {actTabLogs, "corelog", i18n.T("日志", "Log"), nil}}
	// 设备 comes and goes with the gateway: last, so the others hold still.
	if gatewaySupported() {
		lenses = append(lenses, lens{actTabDevs, "devices", i18n.T("设备", "Devices"), func() string {
			return fmt.Sprintf("%d / %d", u.actOnline(), len(u.snap.Get().Devices))
		}})
	}
	remoteRegion(ui.Row(), ui.FocusRegion{}).Style(style.Gap(28), style.Padding(14, paneX, 0, paneX), style.Align(style.End), style.BorderColor(p.hair), ruleB(p)).Children(func() {
		for _, l := range lenses {
			sel := func() bool { return a.tab.Get() == l.tab }
			b := ui.ButtonBase().Key(l.key).Group().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Baseline), style.Padding(0, 0, 10, 0), style.Margin(0, 0, -1, 0),
				style.BorderColor(style.Transparent), style.BorderWidth(0, 0, 2, 0), style.When(sel, style.BorderColor(p.ink))).
				Label(l.label).OnClick(func() { a.tab.Set(l.tab); a.pop.Set(false) })
			b.Children(func() {
				word := style.Of(style.FontSize(textPage), style.FontWeight(600), style.LetterSpacing(trackBig), style.NoWrap(true))
				// Chosen it is in ink, and glows where the skin does; the
				// others are quiet.
				ui.Show(sel, func() {
					dispIn(ui.Text(l.label), p, p.ink).Style(word, style.TextColor(p.ink))
				}, func() {
					dispIn(ui.Text(l.label), p, p.mute).Style(word, style.TextColor(p.mute))
				})
				if l.count != nil {
					ui.Text(l.count).Style(style.FontSize(textBody), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true))
				}
			})
		}
		ui.Spacer()
		ui.Row().Style(style.Gap(14), style.Padding(0, 0, 12, 0), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
			ui.Show(a.devTab, func() {
				ui.Text(func() string { return fmt.Sprintf(i18n.T("%d 台设备在线", "%d devices online"), u.actOnline()) }).
					Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true), style.NoShrink(true))
			})
			ui.Text(u.actTraffic).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			ui.Show(func() bool { return a.newErrors() > 0 && !a.logTab() }, func() {
				label := func() string { return fmt.Sprintf(i18n.T("%d 条错误日志", "%d error logs"), a.newErrors()) }
				e := ui.ButtonBase().Key("errors").Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Label(label).
					Tooltip(i18n.T("打开日志，只看错误", "Open the log, errors only")).OnClick(a.showErrors)
				e.Children(func() {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(p.r(radiusPill)), style.Background(p.signal))
					ui.Text(label).Style(style.FontSize(textMeta), style.FontWeight(600), style.Underline(true), style.TextColor(p.signal), style.NoWrap(true))
				})
			})
			u.actLive(p)
		})
	})
}

// actTraffic is the traffic now and today, in a line.
func (u *UI) actTraffic() string {
	t := u.tick.Get()
	return fmt.Sprintf(i18n.T("↓ %s · ↑ %s · 今日 %s", "↓ %s · ↑ %s · Today %s"), fmtRate(t.Down), fmtRate(t.Up), fmtBytes(t.TodayDown+t.TodayUp))
}

// actLive is the 实时 / 已暂停 mark and the button that toggles it.
func (u *UI) actLive(p *pal) {
	a := &u.act
	// Neither gives way: the traffic beside them does, cut short (a
	// window as narrow as a phone on its side).
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusTag)), style.Background(func() style.Color {
			if a.paused.Get() {
				return p.faint
			}
			return p.good
		}))
		ui.Text(func() string {
			if a.paused.Get() {
				return i18n.T("已暂停", "Paused")
			}
			return i18n.T("实时", "Live")
		}).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.NoWrap(true))
	})
	label := func() string {
		if a.paused.Get() {
			return i18n.T("▶ 继续", "▶ Resume")
		}
		return i18n.T("❙❙ 暂停", "❙❙ Pause")
	}
	b := ui.ButtonBase().Key("pause").Label(label)
	col := ctlFrame(b, p, ctlPlain, ctlS)
	b.Style(style.NoShrink(true)).OnClick(func() { a.paused.Set(!a.paused.Peek()) }).Children(func() { ctlWord(p, label, col, 500) })
}

// actSeg is the prototype's .seg: a track of labels, the one sel chooses
// raised. labels are words, or a function of them that may change (their
// counts); there are as many segments as it has when the control is made.
func actSeg[L []string | func() []string](p *pal, sel *ui.Signal[int], labels L) ui.Element {
	get, ok := any(labels).(func() []string)
	if !ok {
		fixed := any(labels).([]string)
		get = func() []string { return fixed }
	}
	seg := ui.SegmentedBase(sel)
	n := len(ui.Untrack(get))
	track := segTrack(seg.Group, p, ctlS)
	if flat(p) { // its last word on the page's line
		track.Style(style.MarginRight(-ctlSegPad - space3))
	}
	track.Children(func() {
		for i := range n {
			s := seg.Segment()
			word := segItem(s, p, func() bool { return sel.Get() == i })
			label := func() string {
				if l := get(); i < len(l) {
					return l[i]
				}
				return ""
			}
			s.Label(label).Children(func() { ctlWord(p, label, p.ink2, 500).Style(word) })
		}
	})
	return seg.Group
}

// actSelectMaxHeight is the most a value list's options take before they
// scroll: it opens near the top of a window at least 660 tall.
const actSelectMaxHeight = 320

// ---- The table ----

type actCol struct {
	zh, en string  // the title
	sort   string  // the sort key, "" when not sortable
	w      float32 // a fixed width, or 0 to share by grow
	grow   float32
	min    float32
	end    bool // numbers: aligned right, and sorted largest first
}

// The columns that grow keep a least width small enough that every
// column fits beside a tablet's rail, 880 wide (a 960 dp screen): cut,
// their words show whole as a tooltip.
var actCols = []actCol{
	{w: 12},
	{zh: "应用", en: "App", sort: "app", w: 72}, // 来源 where there is a gateway: actColTitle
	{zh: "目标", en: "Target", sort: "host", grow: 1.45, min: 120},
	{zh: "协议", en: "Net", w: 36},
	{zh: "命中规则", en: "Rule", sort: "rule", grow: 1.2, min: 80},
	{zh: "路由 · 出口", en: "Route · Exit", sort: "exit", grow: 1.2, min: 110},
	{zh: "速率", en: "Rate", sort: "rate", w: 76, end: true},
	{zh: "下载", en: "Down", sort: "down", w: 66, end: true},
	{zh: "上传", en: "Up", sort: "up", w: 66, end: true},
	{zh: "时长", en: "Time", sort: "dur", w: 60, end: true},
	{w: 18},
}

const actGap, actPadX = 10, 4

// actNarrow is whether the table is in a tablet's window too narrow for all
// its columns (held upright): it then shows what tells a connection apart,
// and its rate. The rest is in the row's detail, a press away.
func actNarrow() bool {
	sz := ui.Current().Size().Get()
	return tabletAt(sz.Width, sz.Height) && sz.Width-railRoom()-2*paneX < actRowWidth()
}

// actWideOnly are the columns a narrow table leaves out: 协议, 命中规则,
// 下载, 上传 and 时长.
func actWideOnly(i int) bool { return i == 3 || i == 4 || i >= 7 && i <= 9 }

// actRowWidth is the least width of a row: narrower, the table scrolls sideways.
func actRowWidth() float32 {
	w := float32(2*actPadX + actGap*(len(actCols)-1))
	for _, col := range actCols {
		w += col.w + col.min
	}
	return w
}

// actCell sizes an element as column i.
func actCell(e ui.Element, i int) ui.Element {
	if actWideOnly(i) && ui.Untrack(actNarrow) {
		return e.Hidden(true)
	}
	col := actCols[i]
	if col.w > 0 {
		return e.Style(style.Width(col.w), style.NoShrink(true))
	}
	return e.Style(style.Grow(col.grow), style.Basis(0), style.MinWidth(col.min))
}

func actClip(e ui.Element) ui.Element { return e.Style(style.MaxLines(1), style.Ellipsis("…")) }

// actColTitle is a column's title: the apps' column is 来源 where devices
// can come through the gateway, for it names them too.
func actColTitle(col actCol) string {
	if col.sort == "app" && gatewaySupported() {
		return i18n.T("来源", "Source")
	}
	return i18n.T(col.zh, col.en)
}

// actIdle says the connections listed went by while nothing is taken
// over: they are the system proxy's leftovers, or a moment ago's.
func (u *UI) actIdle() bool { return !u.snap.Get().Takeover.On && len(u.act.conns.Get()) > 0 }

// actNothing says nothing was observed at all: takeover off, and no
// connection fetched.
func (u *UI) actNothing() bool { return !u.snap.Get().Takeover.On && len(u.act.conns.Get()) == 0 }

func (u *UI) actTable(p *pal) {
	c := ui.Current()
	a := &u.act
	rows := a.rows // this page's, not one a page made later sets
	ui.Show(u.actIdle, func() {
		ui.Row().Style(style.Gap(10), style.Padding(8, paneX), style.Background(p.hair2), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusTag)), style.Background(p.faint))
			ui.Text(actIdleNote()).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.Grow(1))
			btn(p, u.homeTab("去主控开启 →", "Turn on in Control →", "去总控开启 →", "Turn on in Control →")).OnClick(func() { u.page.Set("home") })
		})
	})
	head := tableHeadRule(ui.Row().Style(style.Gap(actGap), style.Margin(0, paneX), style.Padding(tableHeadTop, actPadX, tableHeadBottom, actPadX), style.Align(style.Center), style.Overflow(style.ClipX)), p)
	head.Children(func() {
		// Made again as the order changes: the column it is by, and which way.
		ui.DynamicOn(func() string { return a.sort.Get() + "\x00" + strconv.FormatBool(a.asc.Get()) }, func(string) {
			by, asc := a.sort.Peek(), a.asc.Peek()
			for i, col := range actCols {
				if col.sort == "" {
					actCell(tableHeadText(p, actColTitle(col), p.mute).Style(style.Ellipsis("…")), i)
					continue
				}
				key := col.sort
				on := by == key || by == "" && key == "rate"
				// Words sort A to Z first, numbers largest first.
				words := !col.end
				actCell(tableSortHead(p, "sort:"+key, actColTitle(col), on, asc, words, col.end, func() {
					if on {
						a.asc.Set(!a.asc.Peek())
					} else {
						a.sort.Set(key)
						a.asc.Set(words)
					}
				}), i)
			}
		})
	})
	// Before the list, which is as tall as the page is: under the table's
	// head, where the first row would be.
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		// Where the rows are wider than the page and the list scrolls
		// sideways (a tablet upright), as wide as the page, so that it is
		// centered in what is seen, not off to the right.
		size := c.Size()
		width := func() float32 {
			w := size.Get().Width
			w -= railRoom()
			if w -= 52; w > 0 && w < actRowWidth() && !actNarrow() {
				return w
			}
			return 0
		}
		ui.Column().Key("empty").Style(style.Padding(48, 0), style.Gap(6), style.Align(style.Center), style.AlignSelf(style.Center), style.Width(func() style.Length {
			if w := width(); w > 0 {
				return style.Px(w)
			}
			return style.Auto // a width of 0 is no room at all, not none set
		})).Children(func() {
			ui.Show(u.actNothing, func() {
				// Only when nothing was observed: a connection the first fetch
				// has yet to list, or traffic a moment ago, went through bowel.
				ui.Text(func() string {
					if u.trafficSeen() {
						return i18n.T("现在没有经过 Bowel 的连接", "No connections through Bowel right now")
					}
					return i18n.T("流量现在不经过 Bowel", "Traffic isn’t going through Bowel")
				}).Style(style.FontSize(textSection), style.FontWeight(600), style.TextColor(p.ink2))
				ui.Text(i18n.T("开启接管后，经过 Bowel 的连接会显示在这里。", "Turn on Takeover, and connections through Bowel show up here.")).Style(style.FontSize(textBody), style.TextColor(p.mute))
				btn(p, u.homeTab("去主控开启 →", "Turn on in Control →", "去总控开启 →", "Turn on in Control →")).Style(style.Margin(10, 0, 0, 0)).OnClick(func() { u.page.Set("home") })
			}, func() {
				ui.Text(i18n.T("没有符合条件的连接", "No matching connections")).Style(style.FontSize(textBody), style.TextColor(p.mute))
			})
		})
	})
	// Under the pointer, or with one open, the rows hold their order.
	hovered, within := ui.NewSignal(false), ui.NewSignal(false)
	ui.Watch(func() bool { return len(rows.Get()) > 0 && (hovered.Get() || a.open.Get() != "" || within.Get()) }, func(on, _ bool) { a.hold.Set(on) })
	devs := ui.NewMemoFunc(u.actDevNames, nil)
	var list *ui.ListElement[Conn, string]
	// The rows as the list makes them, without the numbers that change each
	// second, which their cells follow on their own (actCells): a row made
	// again is measured again, all of those in view at once, which takes a
	// TV a late frame each second.
	steady := ui.NewMemoFunc(func() []Conn {
		out := slices.Clone(rows.Get())
		for i := range out {
			out[i].Down, out[i].Up, out[i].DownRate, out[i].UpRate = 0, 0, 0, 0
		}
		return out
	}, nil)
	byID := ui.NewMemoFunc(func() map[string]Conn {
		out := map[string]Conn{}
		for _, cn := range rows.Get() {
			out[cn.ID] = cn
		}
		return out
	}, nil)
	// A detail belongs to its row, even offscreen. Once the row leaves
	// the filtered table, the detail must no longer hold the order.
	ui.Watch(func() bool {
		id := a.open.Get()
		if id == "" {
			return false
		}
		_, present := byID.Get()[id]
		return !present
	}, func(gone, _ bool) {
		if gone {
			a.open.Set("")
		}
	})
	// A row on its way out shows its last numbers.
	live := func(cn Conn) func() Conn {
		last := cn
		return func() Conn {
			if now, ok := byID.Get()[cn.ID]; ok {
				last = now
			}
			return last
		}
	}
	least := actRowWidth()
	if ui.Untrack(actNarrow) {
		least = 0
	}
	list = ui.List(steady, func(cn Conn) string { return cn.ID }, func(cn Conn, r ui.ListRow) { u.actRow(p, list, cn, live(cn), devs.Get) }).
		// Sorted again as the numbers change, rows glide to their places
		// rather than jump; under the pointer they hold still (hold).
		MoveAnimation(motion).RowWidth(least).
		Style(style.Grow(1), style.Padding(0, paneX, space4, paneX))
	list.ScrollWith(head)
	list.Key("conns").OnHover(hovered.Set)
	// Sorted again by rate each second, its top stays its top rather
	// than go along with the row that was there.
	list.KeepOffset(true)
	if remoteUI() {
		// A row made again as its numbers change gives the focus back a
		// moment later: the order is let go only once it has gone.
		ui.Watch(list.FocusWithin, func(on, _ bool) {
			if on {
				within.Set(true)
				return
			}
			c.After(300*time.Millisecond, func() {
				if !list.Valid() || !ui.Untrack(list.FocusWithin) {
					within.Set(false)
				}
			})
		})
	}
}

// actRow is a connection's row, and its detail while it is open. The row
// is made anew as the connection changes (List), so it shows cn as it is,
// but for its traffic and rates, which are live's.
func (u *UI) actRow(p *pal, list *ui.ListElement[Conn, string], cn Conn, live func() Conn, devs func() map[string]string) {
	a := &u.act
	id := cn.ID
	isOpen := func() bool { return a.open.Get() == id }
	ui.Column().Key(id).Children(func() {
		was := false
		ui.DynamicOn(isOpen, func(open bool) {
			row := tableRowRule(ui.ButtonBase().Key("row").Style(style.Direction(style.Horizontal), style.Gap(actGap), style.Padding(tableRowY, actPadX), style.Align(style.Center), style.Cursor(style.CursorPointer)), p).
				Label(cn.App + " " + actTarget(cn))
			tableRowOpen(row, p, open)
			if was && !open && remoteUI() {
				// Out of its detail, back on the row it was of.
				ui.Current().After(0, func() {
					if row.Valid() && a.open.Peek() == "" {
						row.Focus()
					}
				})
			}
			was = open
			row.OnClick(func() {
				if a.open.Peek() == id {
					a.open.Set("")
					return
				}
				// Its detail opens under it: a row near the bottom brings
				// the detail into view rather than open it off the edge.
				a.open.Set(id)
				if i := slices.IndexFunc(a.rows.Peek(), func(c Conn) bool { return c.ID == id }); i >= 0 && list != nil {
					list.ScrollTo(i, style.Start, motion)
				}
			})
			row.Children(func() { u.actCells(p, cn, live, devs) })
		})
		ui.Show(isOpen, func() { u.actDetail(p, cn, devs) })
	})
}

// actCells are a connection's row's cells, the numbers as live has them.
func (u *UI) actCells(p *pal, cn Conn, live func() Conn, devs func() map[string]string) {
	a := &u.act
	id := cn.ID
	ink, ink2 := p.ink, p.ink2
	if cn.Status != "active" {
		ink, ink2 = p.ink2, p.mute
	}
	dot := p.good
	switch cn.Status {
	case "closed":
		dot = p.faint
	case "failed":
		dot = p.signal
	case "blocked":
		dot = p.warn
	}
	actCell(ui.Row(), 0).Children(func() {
		ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusTag)), style.Background(dot))
	})
	dev := func() string { return devs()[cn.Source] }
	ui.DynamicOn(dev, func(d string) {
		if d == "" {
			actCell(cellClip(ui.Text(cn.App).Style(style.FontSize(textMeta), style.TextColor(ink2)), cn.App), 1)
			return
		}
		// A device through the gateway: its name, marked as one.
		actCell(ui.Row().Style(style.Gap(5), style.Align(style.Center)), 1).Children(func() {
			ui.Text("LAN").Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackLabel), style.TextColor(p.mute), style.Padding(1, 3), style.Radius(p.r(radiusTag)), style.BorderWidth(1), style.BorderColor(p.hair), style.NoShrink(true))
			cellClip(ui.Text(d).Style(style.FontSize(textMeta), style.TextColor(ink2)), d).Style(style.Shrink(1), style.MinWidth(0))
		})
	})
	host := actHost(cn)
	hostPort := fmt.Sprintf(":%d", cn.Port)
	actCell(cellClip(ui.RichText(func() {
		ui.Text(host).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(ink))
		ui.Text(hostPort).Style(style.FontSize(textLabel), style.TextColor(p.mute))
	}), host+hostPort), 2)
	actCell(ui.Text(strings.ToUpper(cn.Network)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true)), 3)
	// The rule's and the route's words follow the settings and the
	// snapshot: their cells are made again as those change.
	ui.DynamicOn(func() string { return u.actRuleWord(cn) }, func(rule string) {
		// What it matched first, then by which kind of rule.
		kind, what := rule, ""
		if i := strings.IndexByte(rule, '('); i > 0 && strings.HasSuffix(rule, ")") {
			kind, what = rule[:i], rule[i+1:len(rule)-1]+" "
		}
		actCell(cellClip(ui.RichText(func() {
			ui.Text(what).Style(style.FontSize(textMeta), style.TextColor(ink2))
			ui.Text(kind).Style(style.FontSize(textLabel), style.TextColor(p.faint))
		}), rule), 4)
	})
	ui.DynamicOn(func() string { return u.actRouteName(cn) + "\x00" + strconv.FormatBool(u.route(cn.Route).Direct) }, func(string) {
		actCell(ui.Row().Style(style.Gap(6), style.Align(style.Center)), 5).Children(func() {
			swatch(p.routeColor(cn.Route), 8).Style(style.NoShrink(true))
			spans := []ui.Span{{Text: ui.Untrack(func() string { return u.actRouteName(cn) }), Style: style.Of(style.FontSize(textMeta), style.TextColor(ink2))}}
			if actNode(cn) != "" && (cn.Node != "" || cn.Status == "blocked" || !u.snap.Peek().route(cn.Route).Direct) {
				spans = append(spans, ui.Span{Text: " · " + actNode(cn), Style: style.Of(style.FontSize(textMeta), style.TextColor(ink2))})
			}
			var whole string
			for _, sp := range spans {
				whole += sp.Text
			}
			cellClip(ui.Spans(spans), whole).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
		})
	})
	num := func(i int, s string, col style.Color) {
		actCell(cellNum(s, 12, col), i)
	}
	follow := func(i int, s func(Conn) string, col func(Conn) style.Color) {
		actCell(ui.Text(func() string { return s(live()) }).
			Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(func() style.Color { return col(live()) }), style.NoWrap(true), style.TextAlign(style.End)), i)
	}
	if end := ui.Untrack(live); cn.Status == "failed" && end.Down == 0 && end.Up == 0 {
		// Nothing went: why stands where the numbers would.
		msg := actShortErr(cn.Error)
		w := actCols[6].w + actCols[7].w + actCols[8].w + 2*actGap
		if ui.Untrack(actNarrow) {
			w = actCols[6].w
		}
		cellClip(ui.Text(msg).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.TextAlign(style.End), style.Width(w), style.NoShrink(true)), msg)
	} else {
		inInk := func(Conn) style.Color { return ink }
		// One that never got through has no traffic, rather than none yet.
		none := func(cn Conn) bool {
			return (cn.Status == "failed" || cn.Status == "blocked") && cn.Down == 0 && cn.Up == 0
		}
		if cn.Status == "active" {
			follow(6, func(cn Conn) string { return fmtRate(cn.DownRate + cn.UpRate) }, inInk)
		} else {
			num(6, "—", ink)
		}
		bytes := func(i int, n func(Conn) int64, col style.Color) {
			follow(i, func(cn Conn) string {
				if none(cn) {
					return "—"
				}
				return fmtBytes(n(cn))
			}, func(cn Conn) style.Color {
				if none(cn) {
					return p.mute
				}
				return col
			})
		}
		bytes(7, func(cn Conn) int64 { return cn.Down }, ink)
		bytes(8, func(cn Conn) int64 { return cn.Up }, p.mute)
	}
	switch {
	case cn.Status == "failed" && p.console:
		actCell(ui.Row().Style(style.Justify(style.End), style.Align(style.Center)), 9).Children(func() { failTag(p, i18n.T("失败", "Failed"), 11) })
	case cn.Status == "failed":
		num(9, i18n.T("失败", "Failed"), p.signal)
	case cn.Status == "blocked":
		num(9, i18n.T("已拦截", "Blocked"), p.warn)
	case cn.End.IsZero():
		// Counting, at each reading of the connections: an idle one is the
		// same row from one to the next, which isn't made again.
		actCell(ui.Text(func() string {
			u.act.conns.Get()
			return actFmtDur(actDuration(cn, uiNow()))
		}).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(ink2), style.NoWrap(true), style.TextAlign(style.End)), 9)
	default:
		num(9, actFmtDur(actDuration(cn, uiNow())), ink2)
	}
	actCell(ui.Row().Style(style.Justify(style.Center)), 10).Children(func() {
		if cn.Status != "active" {
			return
		}
		x := ui.ButtonBase().Key("x").Group().Style(style.Width(26), style.Height(26), style.Margin(-6, -4, -6, -4), style.Radius(p.r(radiusInner)), style.Justify(style.Center), style.Align(style.Center)).
			Label(i18n.T("断开", "Close")).Tooltip(i18n.T("断开", "Close")).OnClick(func() { a.close(u, []string{id}) })
		x.Children(func() {
			ui.Text("×").Style(style.FontSize(textRow), style.TextColor(p.mute))
		})
	})
}

// connExit is where cn leaves, in words: its node's place and kind among
// nodes, or the local network.
func connExit(nodes []NodeView, cn Conn) string {
	if cn.Node == "" {
		return i18n.T("本机网络", "Local network")
	}
	for _, n := range nodes {
		if n.Display == cn.Node || n.Name == cn.Node {
			exit := placeName(n) + " · " + n.Type
			if net := exitNet(n.Where); net != "" {
				return exit + " · " + net
			}
			return exit + " · " + i18n.T("IP 未知", "IP unknown")
		}
	}
	return cn.Node
}

// actDetail is what a connection's row opens into: the way it went, with
// what is known of each stop, why it failed if it did, and what can be
// done about it.
func (u *UI) actDetail(p *pal, cn Conn, devs func() map[string]string) {
	c := ui.Current()
	a := &u.act
	dev := ui.Untrack(devs)[cn.Source]
	host := actHost(cn)
	failed, blocked := cn.Status == "failed", cn.Status == "blocked"
	// On a phone it is a sheet's (ui_activity_phone.go).
	phone := a.phone
	// leave is what shows another list or page: a phone's sheet goes, so
	// that it is in sight.
	leave := func() {
		if phone {
			a.open.Set("")
		}
	}
	end := func() {
		dangerBtn(p, i18n.T("断开", "Close"), false).Key("close").OnClick(func() { a.close(u, []string{cn.ID}) })
	}
	actions := func() {
		if phone && cn.Status == "active" {
			end()
		}
		ui.Show(func() bool { return u.snap.Get().Imported == nil }, func() { u.actRouteBtn(p, cn) })
		btn(p, i18n.T("复制域名", "Copy domain")).Key("copy").OnClick(func() {
			c.Clipboard().SetText(host)
			u.toasts.Update(func(m []string) []string { return append(m, i18n.T("已复制 ", "Copied ")+host) })
		})
		if dev != "" {
			btn(p, i18n.T("只看这台设备", "Only this device")).Key("only-dev").OnClick(func() { a.showConnsOf("src", cn.Source); leave() })
		} else if cn.App != "" {
			btn(p, i18n.T("只看这个应用", "Only this app")).Key("only-app").OnClick(func() { a.showConnsOf("app", cn.App); leave() })
		}
		if !failed && !blocked { // theirs are in the detail
			btn(p, i18n.T("相关日志", "Related logs")).Key("related").OnClick(func() { a.relatedLogs(host); leave() })
		}
		if !phone && cn.Status == "active" { // last, away from what is harmless
			ui.Spacer()
			end()
		}
	}
	body := func() {
		u.connFlow(p, cn, dev, phone, leave)
		if failed {
			flowFail(p, cn.Error, connHint(ui.Untrack(a.conns.Get), ui.Untrack(u.snap.Get).Nodes, cn), true)
		}
		if !phone { // over the log's lines, which push it out of sight
			detailActions(actions)
		}
		if blocked {
			flowRefused(p, cn.Why)
		}
		if failed || blocked {
			u.actInlineLogs(p, host)
		}
	}
	if !phone {
		rowDetail(p, "detail", body)
		return
	}
	ui.Column().Key("detail").Style(style.Padding(4, 16, 16, 16), style.Gap(space4)).Children(func() {
		// The buttons come first, in sight as the sheet opens, on one line
		// that scrolls sideways: wrapped, the last one sat alone.
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Key("acts").Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(actions)
		})
		body()
	})
}

// relatedLogs opens the logs on the lines about host, of every level.
func (a *activityUI) relatedLogs(host string) {
	a.tab.Set(actTabLogs)
	a.logQ.Set(host)
	a.level.Set(0)
}

// actInlineLogs are the last lines of the log about host, under a failed
// connection's detail.
func (u *UI) actInlineLogs(p *pal, host string) {
	a := &u.act
	h := strings.ToLower(host)
	about := func() []LogLine {
		var lines []LogLine
		for _, l := range a.logs.Get() {
			if h != "" && strings.Contains(strings.ToLower(l.Text), h) {
				lines = append(lines, l)
			}
		}
		return lines
	}
	ui.DynamicOn(func() int { return len(about()) }, func(total int) {
		if total == 0 {
			return
		}
		lines := ui.Untrack(about)
		if len(lines) > 5 {
			lines = lines[len(lines)-5:]
		}
		ui.Column().Key("inlog").Style(style.Padding(0)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(0, 0, 4, 0)).Children(func() {
				p.word(fmt.Sprintf(i18n.T("相关日志 · %d 行", "Related logs · %d lines"), total)).Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackLabel), style.TextColor(p.mute), style.Grow(1))
				link(p, i18n.T("在日志中看全部 →", "See all in the log →"), func() { a.relatedLogs(host) })
			})
			for _, l := range lines {
				u.actLogLine(p, l)
			}
		})
	})
}

// ---- Logs ----

func (a *activityUI) filteredLogs() []LogLine {
	return a.filteredLogsBy(a.level.Get(), a.logQ.Get(), a.logConds.Get())
}

// filteredLogsBy are the lines of level (an index in actLevels) words q
// and conditions conds keep.
func (a *activityUI) filteredLogsBy(level int, q string, conds []actCond) []LogLine {
	lv := actLevels[min(max(level, 0), len(actLevels)-1)].id
	var out []LogLine
	for _, l := range a.logs.Get() {
		if (lv == "" || actLevel(l.Level) == lv) && logKept(l, q, conds) {
			out = append(out, l)
		}
	}
	return out
}

// logKept says whether the log's words q and conditions conds keep l,
// whatever its level.
func logKept(l LogLine, q string, conds []actCond) bool {
	text := strings.ToLower(l.Text)
	return actWordsMatch(text, q) && actCondsHold(conds, func(f, v string) bool { return actLogHas(f, l, text, v) })
}

// The log's fields: what kind of line it is, as its [TCP] says, and the
// apps and route groups it names.
var actLogFields = []actField{
	{"kind", "类型", "Kind", []string{"kind", "type", "类型"}},
	{"app", "应用", "App", []string{"app", "应用"}},
	{"route", "路由组", "Route", []string{"route", "group", "路由", "路由组"}},
}

// actLogOther is the kind of a line without a [TCP] or the like.
const actLogOther = "other"

// actLogKind is the kind a line's leading [TCP], [UDP] or [DNS] says.
func actLogKind(text string) string {
	if strings.HasPrefix(text, "[") {
		if i := strings.IndexByte(text, ']'); i > 1 && i <= 8 {
			return strings.ToUpper(text[1:i])
		}
	}
	return actLogOther
}

// actLogHas says whether l, whose text in lower case is text, has value v
// of field: its kind, or an app or route group it names.
func actLogHas(field string, l LogLine, text, v string) bool {
	switch field {
	case "kind":
		return actLogKind(l.Text) == v
	case "app", "route":
		return strings.Contains(text, strings.ToLower(v))
	}
	return false
}

// levelCounts are the lines the log's filter keeps at each level, and in
// all: the level control's numbers.
func (a *activityUI) levelCounts() map[string]int {
	q, conds := a.logQ.Get(), a.logConds.Get()
	m := map[string]int{}
	for _, l := range a.logs.Get() {
		if logKept(l, q, conds) {
			m[actLevel(l.Level)]++
			m[""]++
		}
	}
	return m
}

// logCount is how many lines have value v of field.
func (a *activityUI) logCount(field, v string) int {
	n := 0
	for _, l := range a.logs.Get() {
		if actLogHas(field, l, strings.ToLower(l.Text), v) {
			n++
		}
	}
	return n
}

// actLogSrc is the log's filter. Its apps and route groups are those the
// lines name.
func (u *UI) actLogSrc() *actSrc {
	a := &u.act
	s := &actSrc{
		key: "log-", q: a.logQ, conds: a.logConds, fields: actLogFields,
		count:    a.logCount,
		countFmt: func(n int) string { return fmt.Sprintf(i18n.T("%d 行", "%d lines"), n) },
		label:    i18n.T("筛选日志", "Filter the log"),
		example:  i18n.T("也可以直接在框里输入，比如 kind:dns 或 app:arc", "Or type in the bar, as kind:dns or app:arc"),
		note: func(f string) string {
			if f == "app" || f == "route" {
				return i18n.T("提到它的行", "The lines that name it")
			}
			return ""
		},
		swatch: u.actRouteSwatch("route", true),
	}
	s.options = func(field string) []actOpt {
		var out []actOpt
		named := func(v string) {
			if v != "" && !slices.ContainsFunc(out, func(o actOpt) bool { return o.v == v }) && a.logCount(field, v) > 0 {
				out = append(out, actOpt{v, v})
			}
		}
		switch field {
		case "kind":
			var kinds []string
			for _, l := range a.logs.Get() {
				if k := actLogKind(l.Text); !slices.Contains(kinds, k) {
					kinds = append(kinds, k)
				}
			}
			sort.Strings(kinds) // 其他 last
			if i := slices.Index(kinds, actLogOther); i >= 0 {
				kinds = append(slices.Delete(kinds, i, i+1), actLogOther)
			}
			for _, k := range kinds {
				label := k
				if k == actLogOther {
					label = i18n.T("其他", "Other")
				}
				out = append(out, actOpt{k, label})
			}
		case "app":
			var apps []string
			for _, c := range a.conns.Get() {
				if c.App != "" && !slices.Contains(apps, c.App) {
					apps = append(apps, c.App)
				}
			}
			sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i]) < strings.ToLower(apps[j]) })
			for _, v := range apps {
				named(v)
			}
		case "route":
			for _, r := range u.snap.Get().Routes {
				named(r.Name)
			}
		}
		return out
	}
	return s
}

// actLevel folds the names a level goes by into the four of actLevels.
func actLevel(s string) string {
	switch strings.ToLower(s) {
	case "debug", "dbg", "silent":
		return "debug"
	case "warning", "warn":
		return "warning"
	case "error", "err", "fatal":
		return "error"
	}
	return "info"
}

func (u *UI) actLogBar(p *pal) {
	a := &u.act
	s := u.actLogSrc()
	lines := ui.NewMemoFunc(a.filteredLogs, nil)
	u.actBar(p, s, nil, func() {
		actResultLine(p, s, func() int { return len(lines.Get()) }, i18n.T("行日志", "log lines"), func() {
			label := func() string {
				return fmt.Sprintf(i18n.T("导出这 %d 行", "Export these %d lines"), len(lines.Get()))
			}
			b := ui.ButtonBase().Key("export").Label(label)
			col := ctlFrame(b, p, ctlPlain, ctlS)
			b.Tooltip(i18n.T("导出现在列出的行：当前的级别和筛选都算在内", "Exports the lines listed now: the level and the filter as they are")).
				Disabled(func() bool { return len(lines.Get()) == 0 }).Style(style.NoShrink(true)).
				OnClick(func() { u.actExportLogs(lines.Peek()) }).Children(func() { ctlWord(p, label, col, 500) })
		}, func() {
			actSeg(p, a.level, func() []string {
				counts := a.levelCounts()
				labels := make([]string, len(actLevels))
				for i, l := range actLevels {
					labels[i] = i18n.T(l.zh, l.en) + " " + strconv.Itoa(counts[l.id])
				}
				return labels
			}).Key("level").Style(style.NoShrink(true))
		})
	})
}

// actExportLogs asks where, and saves lines there as text.
func (u *UI) actExportLogs(lines []LogLine) {
	go func() {
		msg, err := u.exportLogs(lines)
		if err != nil {
			msg = err.Error()
		}
		if msg != "" {
			u.toast(msg)
		}
	}()
}

// exportLogs saves lines as text where the user chooses, and is what to say
// of it: nothing when they chose nowhere.
func (u *UI) exportLogs(lines []LogLine) (string, error) {
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s %-4s %s\n", l.Time.Format("2006-01-02 15:04:05"), actLogTag(l.Level), l.Text)
	}
	path, err := u.app.exportFile(mygo.SaveDialogOptions{
		Parent: u.win, Title: i18n.T("导出日志", "Export log"),
		DefaultPath: "bowel-log-" + time.Now().Format("2006-01-02-150405") + ".log",
	}, func(path string) error { return os.WriteFile(path, []byte(b.String()), 0o644) })
	if err != nil || path == "" {
		return "", err
	}
	return logExported(path, len(lines)), nil
}

// logExported says that n lines went to path. A phone's picker does not say
// what the user called the file there.
func logExported(path string, n int) string {
	if exportsByCopy() {
		return fmt.Sprintf(i18n.T("已导出 %d 行", "Exported %d lines"), n)
	}
	return fmt.Sprintf(i18n.T("已导出 %d 行到 %s", "Exported %d lines to %s"), n, filepath.Base(path))
}

// actLogTag is a level as a line of the log shows it.
func actLogTag(level string) string {
	switch actLevel(level) {
	case "debug":
		return "DBG"
	case "warning":
		return "WARN"
	case "error":
		return "ERR"
	}
	return "INFO"
}

func (u *UI) actLogList(p *pal) {
	a := &u.act
	lines := ui.NewMemoFunc(func() []logRow { return foldLogs(a.filteredLogs()) }, nil)
	ui.Show(func() bool { return len(lines.Get()) > 0 }, func() { logHead(p) })
	ui.List(lines, func(l logRow) int64 { return l.First }, func(l logRow, _ ui.ListRow) { u.logRowView(p, l) }).
		// New lines come up from below rather than jump in.
		FollowEnd().FollowAnimation(motion).
		Style(style.Grow(1), style.Padding(0, paneX, space4, paneX)).Key("logs")
	ui.Show(func() bool { return len(lines.Get()) == 0 }, func() {
		ui.Text(func() string {
			if len(a.logs.Get()) > 0 {
				return i18n.T("没有符合条件的日志", "No matching logs")
			}
			return i18n.T("还没有日志", "No logs yet")
		}).Style(style.FontSize(textBody), style.TextColor(p.mute), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
	})
}

// ---- Devices: who uses the gateway ----

// actDevices are the devices the filter and the status leave.
func (u *UI) actDevices() []DeviceView {
	a := &u.act
	return u.actDevicesBy(a.devSt.Get(), a.devQ.Get(), a.devConds.Get())
}

// actDevicesBy are the devices of status st (all, online, offline) words
// q and conditions conds keep.
func (u *UI) actDevicesBy(st int, q string, conds []actCond) []DeviceView {
	var out []DeviceView
	for _, d := range u.snap.Get().Devices {
		if (st == 1 && !d.Online) || (st == 2 && d.Online) || !devKeptBy(d, q, conds) {
			continue
		}
		out = append(out, d)
	}
	return out
}

// devKept says whether the devices' words and conditions keep d, online
// or not: the words match its name, address or MAC.
func (u *UI) devKept(d DeviceView) bool {
	return devKeptBy(d, u.act.devQ.Get(), u.act.devConds.Get())
}

func devKeptBy(d DeviceView, q string, conds []actCond) bool {
	hay := strings.ToLower(deviceTitle(d) + " " + d.IP + " " + d.MAC)
	return actWordsMatch(hay, q) && actCondsHold(conds, func(f, v string) bool { return actDevHas(f, d, v) })
}

// The devices' fields: how each came to the gateway, and where its
// traffic goes.
var actDevFields = []actField{
	{"via", "接入", "Joined", []string{"via", "join", "接入"}},
	{"route", "路由", "Route", []string{"route", "group", "路由", "路由组"}},
}

// The route values of a device that has no group of its own.
const (
	actDevRules  = "rules"
	actDevBypass = "bypass"
)

// actDevRoute is where d's traffic goes, as a value of the route field.
func actDevRoute(d DeviceView) string {
	switch {
	case d.Bypass:
		return actDevBypass
	case d.Route == "":
		return actDevRules
	}
	return d.Route
}

func actDevHas(field string, d DeviceView, v string) bool {
	switch field {
	case "via":
		return d.Via == v
	case "route":
		return actDevRoute(d) == v
	}
	return false
}

// actDevSrc is the devices' filter.
func (u *UI) actDevSrc() *actSrc {
	a := &u.act
	count := func(f, v string) int {
		n := 0
		for _, d := range u.snap.Get().Devices {
			if actDevHas(f, d, v) {
				n++
			}
		}
		return n
	}
	s := &actSrc{
		key: "dev-", q: a.devQ, conds: a.devConds, fields: actDevFields, count: count,
		countFmt: func(n int) string { return fmt.Sprintf(i18n.T("%d 台", "%d"), n) },
		label:    i18n.T("筛选设备", "Filter devices"),
		example:  i18n.T("也可以直接在框里输入名字、IP、MAC，或 via:手动", "Or type a name, IP or MAC in the bar, or via:manual"),
		note: func(f string) string {
			if f == "via" {
				return i18n.T("自动：地址由 Bowel 分配；手动：在设备上把网关指向这里", "Automatic: Bowel gave it its address; manual: pointed here on the device")
			}
			return ""
		},
	}
	routeSwatch := u.actRouteSwatch("route", false)
	s.swatch = func(p *pal, f, v string) (style.Color, bool) {
		if v == actDevRules || v == actDevBypass {
			return style.Color{}, false
		}
		return routeSwatch(p, f, v)
	}
	s.options = func(field string) []actOpt {
		var out []actOpt
		switch field {
		case "via":
			out = []actOpt{{"auto", i18n.T("自动", "Automatic")}, {"manual", i18n.T("手动", "Manual")}}
		case "route":
			out = []actOpt{{actDevRules, i18n.T("按规则分流", "By the rules")}}
			for _, d := range u.snap.Get().Devices {
				if v := actDevRoute(d); v != actDevRules && v != actDevBypass && !slices.ContainsFunc(out, func(o actOpt) bool { return o.v == v }) {
					name := d.RouteName
					if name == "" {
						name = u.route(v).Name
					}
					out = append(out, actOpt{v, name})
				}
			}
			out = append(out, actOpt{actDevBypass, i18n.T("不经过网关", "Left out of the gateway")})
		}
		return out
	}
	return s
}

// actDevCounts are how many devices the words and conditions keep, and
// how many of them are online.
func (u *UI) actDevCounts() (all, on int) {
	for _, d := range u.snap.Get().Devices {
		if u.devKept(d) {
			all++
			if d.Online {
				on++
			}
		}
	}
	return all, on
}

func (u *UI) actDevBar(p *pal) {
	a := &u.act
	s := u.actDevSrc()
	u.actBar(p, s, nil, func() {
		actResultLine(p, s, func() int { return len(u.actDevices()) }, i18n.T("台设备", "devices"), nil, func() {
			actSeg(p, a.devSt, func() []string {
				all, on := u.actDevCounts()
				return actDevCountLabels(all, on)
			}).Key("devst").Style(style.NoShrink(true))
		})
	})
}

// actDevCols are the widths of the columns after the name, which takes
// what is left: address, how it came, what it does now, traffic.
var actDevCols = [4]float32{130, 64, 190, 150}

func (u *UI) actDevList(p *pal) {
	a := &u.act
	devs := ui.NewMemoFunc(u.actDevices, nil)
	// The head stays over the rows as they scroll.
	ui.Show(func() bool { return len(devs.Get()) > 0 }, func() {
		head := func(s string, w float32, end bool) {
			t := tableHeadText(p, s, p.mute)
			if end {
				t.Style(style.TextAlign(style.End))
			}
			if w > 0 {
				t.Style(style.Width(w), style.NoShrink(true))
			} else {
				t.Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
			}
		}
		tableHeadRule(ui.Row().Key("dev-head").Style(style.Gap(12), style.Margin(0, paneX), style.Padding(tableHeadTop, 4, tableHeadBottom, 4), style.Align(style.Center)), p).Children(func() {
			ui.Box().Style(style.Width(7), style.NoShrink(true))
			head(i18n.T("设备", "Device"), 0, false)
			head(i18n.T("地址", "Address"), actDevCols[0], false)
			head(i18n.T("接入", "Via"), actDevCols[1], false)
			head(i18n.T("现在", "Now"), actDevCols[2], false)
			head(i18n.T("流量", "Traffic"), actDevCols[3], true)
			ui.Box().Style(style.Width(10), style.NoShrink(true))
		})
	})
	ui.ScrollView().Key("devices").Style(style.Grow(1), style.Padding(0, paneX, space4, paneX)).Children(func() {
		ui.Show(func() bool { return len(devs.Get()) == 0 }, func() {
			ui.Text(func() string {
				switch {
				case !u.snap.Get().Takeover.Gateway.Wanted:
					return u.homeTab("网关没有打开。在「主控」页的「接管」里打开后，经过这台电脑的设备会列在这里。", "The gateway is off. Turn it on under Takeover on the Control page, and the devices that go through this computer are listed here.",
						"网关没有打开。在「总控」页的「接管」里打开后，经过这台电脑的设备会列在这里。", "The gateway is off. Turn it on under Takeover on the Control page, and the devices that go through this computer are listed here.")
				case len(u.snap.Get().Devices) == 0:
					return i18n.T("还没有设备经过这里", "No device has come through yet")
				}
				return i18n.T("没有符合条件的设备", "No matching devices")
			}).Style(style.FontSize(textBody), style.TextColor(p.mute), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
		})
		ui.For(devs, devKey, func(d DeviceView) {
			key := devKey(d)
			isOpen := func() bool { return a.devOpen.Get() == key }
			ui.DynamicOn(isOpen, func(open bool) {
				row := tableRowRule(ui.ButtonBase().Key("dev-"+key).Style(style.Padding(tableRowY, 4)), p).OnClick(func() {
					if a.devOpen.Peek() == key {
						a.devOpen.Set("")
					} else {
						a.devOpen.Set(key)
					}
				})
				tableRowOpen(row, p, open)
				row.Children(func() {
					ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
						dot, name := p.faint, p.mute
						if d.Online {
							dot, name = p.good, p.ink
						}
						ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusPill)), style.Background(dot), style.NoShrink(true))
						title := deviceTitle(d)
						cellClip(dispIn(ui.Text(title), p, name).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(name), style.Grow(1), style.Basis(0), style.MinWidth(0)), title)
						actDevRouteTag(p, d) // ui_gateway_devices.go
						ui.Text(d.IP).Style(style.Font(actMono), style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.Width(actDevCols[0]), style.NoShrink(true), style.NoWrap(true))
						via := i18n.T("手动", "Manual")
						if d.Via == "auto" {
							via = i18n.T("自动", "Automatic")
						}
						ui.Text(via).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.Width(actDevCols[1]), style.NoShrink(true), style.NoWrap(true))
						// Gone, since when: it goes on counting (agoTick).
						now := func() string { agoTick.Get(); return deviceNow(d) }
						nowText := ui.Text(now).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Width(actDevCols[2]), style.NoShrink(true), style.MaxLines(1), style.Ellipsis("…"))
						cut := nowText.Truncated()
						nowText.Tooltip(func() string {
							if cut.Get() {
								return now()
							}
							return ""
						})
						traffic := "—"
						if d.Down+d.Up > 0 {
							traffic = "↓ " + fmtBytes(d.Down) + "  ↑ " + fmtBytes(d.Up)
						}
						cellNum(traffic, 12, p.ink2).Style(style.Width(actDevCols[3]), style.NoShrink(true))
						chevron(p.mute, open)
					})
				})
			})
			ui.Show(isOpen, func() { u.actDevEvents(p, d) })
		})
	})
}

// deviceNow is what a device does now, or since when it is gone.
func deviceNow(d DeviceView) string {
	switch {
	case d.Online && d.Conns > 0:
		return fmt.Sprintf(i18n.T("%d 个连接", "%d connections"), d.Conns)
	case d.Online:
		return i18n.T("没有连接", "No connections")
	case d.Seen.IsZero():
		return i18n.T("离线", "Offline")
	}
	return i18n.T("离线 · ", "Offline · ") + ago(d.Seen)
}

// actDevEvents is when a device came and went, newest first.
func (u *UI) actDevEvents(p *pal, d DeviceView) {
	rowDetail(p, "dev-ev-"+devKey(d), func() {
		u.actDevRoute(p, d) // ui_gateway_devices.go
		if d.MAC != "" {
			ui.Text(d.MAC).Style(style.Font(actMono), style.FontSize(textLabel), style.TextColor(p.faint), style.Margin(0, 0, 3, 0)).Selectable()
		}
		if len(d.Events) == 0 {
			ui.Text(i18n.T("还没有记录", "Nothing recorded yet")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		}
		for i, e := range d.Events {
			word, col, note := i18n.T("离线", "Offline"), p.mute, ""
			if e.Kind == "on" {
				word, col = i18n.T("上线", "Online"), p.good
				if e.Note == "first" {
					note = i18n.T("第一次经过这里", "First time through here")
				}
			}
			ui.Row().Key(i).Style(style.Gap(12)).Children(func() {
				ui.Text(e.At.Local().Format("01-02 15:04")).Style(style.Font(actMono), style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(96), style.NoShrink(true))
				ui.Text(word).Style(style.Font(actMono), style.FontSize(textMeta), style.FontWeight(600), style.TextColor(col), style.Width(52), style.NoShrink(true))
				ui.Text(note).Style(style.Font(actMono), style.FontSize(textMeta), style.TextColor(p.ink2), style.Grow(1), style.MinWidth(0))
			})
		}
		if d.IP != "" {
			detailActions(func() {
				btn(p, i18n.T("查看它的连接", "See its connections")).Key("its-conns").OnClick(func() { u.act.showConnsOf("src", d.IP) }).Style(style.Margin(space2, 0, 0, 0))
			})
		}
	})
}
