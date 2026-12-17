package main

// A provider's nodes: a table to filter by keywords, state and region, to
// sort by a column and to group, and a tick on each node for whether the
// route groups may use it. A node taken out of use stays in the table,
// unticked, to be brought back.

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// The states of a node, as the table's filter names them.
const (
	stGood     = "good"     // answers, and quickly
	stSlow     = "slow"     // answers slowly, or fails now and then
	stBad      = "bad"      // fails
	stUntested = "untested" // not tested yet
	stOff      = "off"      // taken out of use: not tested
)

var provStates = []string{stGood, stSlow, stBad, stUntested, stOff}

func provStateWord(st string) string {
	switch st {
	case stGood:
		return i18n.T("可用", "Up")
	case stSlow:
		return i18n.T("慢或不稳", "Slow or unsteady")
	case stBad:
		return i18n.T("不通", "Down")
	case stUntested:
		return i18n.T("未测速", "Not tested")
	}
	return i18n.T("不使用", "Not in use")
}

func provStateColor(p *pal, st string) s.Color {
	switch st {
	case stGood:
		return p.good
	case stSlow:
		return p.warn
	case stBad:
		return p.signal
	case stUntested:
		return p.hair
	}
	return s.Transparent
}

// provSlowMs is the delay from which a node is slow.
const provSlowMs = 200

// provOn is node n with its tests of route's main target; "" the default.
// A node not tested there is untested, not its default delays.
func provOn(n NodeView, route string) NodeView {
	if route == "" || route == routes.Default {
		return n
	}
	if _, ok := n.Routes[route]; !ok {
		n.Delay, n.Tested, n.Refused, n.Error, n.History = 0, false, false, "", nil
		return n
	}
	return n.On(route)
}

func provFails(n NodeView) int {
	f := 0
	for _, d := range n.History {
		if d <= 0 {
			f++
		}
	}
	return f
}

// provState is node n's state, n as provOn gives it.
func provState(n NodeView, hidden bool) string {
	switch {
	case hidden:
		return stOff
	case !n.Tested:
		return stUntested
	case n.Delay <= 0:
		return stBad
	case n.Delay >= provSlowMs || provFails(n) >= 3:
		return stSlow
	}
	return stGood
}

// provCount is how many nodes are in each state.
type provCount struct{ good, slow, bad, untested, off int }

func (n provCount) total() int { return n.good + n.slow + n.bad + n.untested }

func (n *provCount) add(st string) {
	switch st {
	case stGood:
		n.good++
	case stSlow:
		n.slow++
	case stBad:
		n.bad++
	case stUntested:
		n.untested++
	default:
		n.off++
	}
}

func (n provCount) of(st string) int {
	return map[string]int{stGood: n.good, stSlow: n.slow, stBad: n.bad, stUntested: n.untested, stOff: n.off}[st]
}

// provCounts are the states of nodes on route tid, and of the hidden ones.
func provCounts(nodes []NodeView, tid string, hidden []string) provCount {
	var n provCount
	for _, node := range nodes {
		n.add(provState(provOn(node, tid), false))
	}
	n.off += len(hidden)
	return n
}

// provNode is a row of the table.
type provNode struct {
	n      NodeView // with the delays of the target shown
	hidden bool
	st     string
	cc     string // its country's code, "" unknown
	used   int    // how many routes use it now
}

// ticks says whether the row can be taken out of use: a composite node is
// the one its provider has, which 删除 takes, and a node of the config's own
// proxy-providers isn't bowel's to leave out.
func (r provNode) ticks() bool { return !r.n.Composite && !r.n.FromConfig }

func provCC(n NodeView) string { return countryCode(nodeFlag(n)) }

// provRowsOf are provider pv's nodes and those taken out of use, as rows.
// It follows the route tested and the routes, read in a memo.
func (u *UI) provRowsOf(pv ProviderView, nodes []NodeView) []provNode {
	tid := u.prov.tid.Get()
	use := map[string]int{}
	for _, r := range u.snap.Get().Routes {
		if r.Node != "" {
			use[r.Node]++
		}
	}
	rows := make([]provNode, 0, len(nodes)+len(pv.Hidden))
	for _, n := range nodes {
		n = provOn(n, tid)
		rows = append(rows, provNode{n: n, st: provState(n, false), cc: provCC(n), used: use[n.Name]})
	}
	for _, name := range pv.Hidden {
		rows = append(rows, provNode{n: NodeView{Name: provNodeName(pv.ID, name), Display: name, Provider: pv.ID}, hidden: true, st: stOff})
	}
	return rows
}

// provKeywords are the table's keywords: comma separated, any matching.
func provKeywords(q string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool { return r == ',' || r == '，' || r == '、' }) {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func provMatches(r provNode, ws []string) bool {
	if len(ws) == 0 {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{r.n.Display, r.n.Type, placeName(r.n), provRegionName(r.cc)}, " "))
	if r.hidden {
		hay = strings.ToLower(r.n.Display)
	}
	for _, w := range ws {
		if strings.Contains(hay, w) {
			return true
		}
	}
	return false
}

// provShown are the rows the filters let through, sorted and grouped. It
// follows the filters, the sort and the grouping, read in a memo.
func (u *UI) provShown(rows []provNode) []provNode {
	pr := &u.prov
	ws := provKeywords(pr.q.Get())
	states, regions, group := pr.states.Get(), pr.regions.Get(), pr.group.Get()
	var out []provNode
	for _, r := range rows {
		if (len(states) == 0 || states[r.st]) && (len(regions) == 0 || regions[r.cc]) && provMatches(r, ws) {
			out = append(out, r)
		}
	}
	if cmp, dir := provSorts[pr.sortCol.Get()], pr.sortDir.Get(); cmp != nil {
		slices.SortStableFunc(out, func(a, b provNode) int { return cmp(a, b) * dir })
	}
	if group != "" {
		at := map[string]int{}
		for _, r := range out {
			if k := provGroupKey(group, r); !has(at, k) {
				at[k] = len(at)
			}
		}
		order := func(k string) int {
			if group == "ms" {
				return int(k[0])
			}
			if k == "~off" {
				return 1 << 20
			}
			return at[k]
		}
		slices.SortStableFunc(out, func(a, b provNode) int {
			return order(provGroupKey(group, a)) - order(provGroupKey(group, b))
		})
	}
	return out
}

func has(m map[string]int, k string) bool { _, ok := m[k]; return ok }

// provRank orders delays: answered fastest first, then failed, untested,
// out of use.
func provRank(r provNode) int {
	switch r.st {
	case stOff:
		return 1 << 22
	case stUntested:
		return 1 << 21
	case stBad:
		return 1 << 20
	}
	return r.n.Delay
}

var provSorts = map[string]func(a, b provNode) int{
	"name":  func(a, b provNode) int { return strings.Compare(a.n.Display, b.n.Display) },
	"place": func(a, b provNode) int { return strings.Compare(placeName(a.n), placeName(b.n)) },
	"proto": func(a, b provNode) int { return strings.Compare(a.n.Type, b.n.Type) },
	"hist":  func(a, b provNode) int { return provFails(a.n) - provFails(b.n) },
	"ping": func(a, b provNode) int {
		pa, pb := a.n.Ping, b.n.Ping
		if pa <= 0 {
			pa = 1 << 20
		}
		if pb <= 0 {
			pb = 1 << 20
		}
		return pa - pb
	},
	"delay": func(a, b provNode) int { return provRank(a) - provRank(b) },
	"use":   func(a, b provNode) int { return b.used - a.used },
}

// provGroupKey is the group row r falls in; out of use is a group of its
// own, last.
func provGroupKey(group string, r provNode) string {
	if r.hidden {
		if group == "ms" {
			return "f~off"
		}
		return "~off"
	}
	switch group {
	case "place":
		return r.cc
	case "proto":
		return r.n.Type
	case "ms":
		switch {
		case r.st == stUntested:
			return "e"
		case r.st == stBad:
			return "d"
		case r.n.Delay < 100:
			return "a"
		case r.n.Delay < provSlowMs:
			return "b"
		}
		return "c"
	}
	return ""
}

func provGroupWord(group, key string) string {
	if strings.HasSuffix(key, "~off") {
		return provStateWord(stOff)
	}
	switch group {
	case "place":
		return provRegionName(key)
	case "ms":
		return map[string]string{
			"a": i18n.T("100 ms 以内", "Under 100 ms"),
			"b": "100–199 ms",
			"c": i18n.T("200 ms 以上", "200 ms and over"),
			"d": provStateWord(stBad),
			"e": provStateWord(stUntested),
		}[key]
	}
	if key == "" {
		return "—"
	}
	return key
}

var provGroupVals = []string{"", "place", "proto", "ms"}

func provGroupWords() []string {
	return []string{i18n.T("不分组", "No groups"), i18n.T("按出口位置", "By exit location"), i18n.T("按协议", "By protocol"), i18n.T("按延迟", "By delay")}
}

// msToggle ticks or unticks x in a multi-select where nothing picked
// means everything: unticking one from "all" keeps the rest, and ticking
// the last one back means no filter again.
func msToggle(set map[string]bool, x string, all []string) map[string]bool {
	next := map[string]bool{}
	for _, k := range all {
		if len(set) == 0 || set[k] {
			next[k] = true
		}
	}
	if next[x] {
		delete(next, x)
	} else {
		next[x] = true
	}
	if len(next) == len(all) {
		return nil
	}
	return next
}

// The table's columns: their widths, or how they grow.
var (
	provColW    = []float32{18, 0, 0, 92, 76, 52, 72, 0}
	provColGrow = []float32{0, 2, 1.1, 0, 0, 0, 0, 1}
	// provColMin is the least a column that grows keeps: the node's name
	// leads, so a narrow window cuts the place and the routes first.
	provColMin = []float32{0, 110, 0, 0, 0, 0, 0, 0}
)

func provCols(u *UI, cells ...func()) {
	tight := ui.Untrack(u.provTight)
	for i, cell := range cells {
		if tight && (i == 3 || i == 5) { // the protocol and the ping
			continue
		}
		e := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0))
		if provColW[i] > 0 {
			e.Style(s.Width(provColW[i]), s.Shrink(0))
		} else {
			e.Style(s.Grow(provColGrow[i]), s.Basis(0), s.MinWidth(provColMin[i]))
		}
		if i == 5 || i == 6 {
			e.Style(s.Justify(s.End))
		}
		e.Children(cell)
	}
}

// provTableItem is a line of the table: a group's head (head, with its
// members), or a node.
type provTableItem struct {
	head    bool
	group   string // the grouping, "" none
	key     string // the group's key, of the head and of a node in it
	members []provNode
	r       provNode
}

func (it provTableItem) id() string {
	if it.head {
		return "g:" + it.key
	}
	return it.r.n.Name
}

// provTableItems are the lines shown rows make, grouped by group with the
// groups shut folded.
func provTableItems(shown []provNode, group string, shut map[string]bool) []provTableItem {
	var out []provTableItem
	last := "\x00"
	for i, r := range shown {
		k := ""
		if group != "" {
			if k = provGroupKey(group, r); k != last {
				last = k
				var members []provNode
				for _, o := range shown[i:] {
					if provGroupKey(group, o) == k {
						members = append(members, o)
					}
				}
				out = append(out, provTableItem{head: true, group: group, key: k, members: members})
			}
			if shut[group+":"+k] {
				continue
			}
		}
		out = append(out, provTableItem{group: group, key: k, r: r})
	}
	return out
}

// provTableOf is what the table shows of the source cur: its rows, and those
// the filters let through, sorted, in lines.
type provTableOf struct {
	rows, shown *ui.Memo[[]provNode]
	items       *ui.Memo[[]provTableItem]
}

func provSame[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

func (u *UI) provTableOf(cur *ui.Memo[ProviderView]) provTableOf {
	pr := &u.prov
	nodes := ui.NewMemoFunc(func() []NodeView { return u.provNodesOf(cur.Get().ID) }, provSame)
	rows := ui.NewMemoFunc(func() []provNode { return u.provRowsOf(cur.Get(), nodes.Get()) }, provSame)
	shown := ui.NewMemoFunc(func() []provNode { return u.provShown(rows.Get()) }, provSame)
	items := ui.NewMemoFunc(func() []provTableItem { return provTableItems(shown.Get(), pr.group.Get(), pr.shut.Get()) }, provSame)
	return provTableOf{rows, shown, items}
}

// provFilterMulti are the states' and the regions' multi-selects over rows:
// each option with how many of the rows the other filters let through
// have it.
func (u *UI) provFilterMulti(p *pal, rows *ui.Memo[[]provNode]) {
	pr := &u.prov
	counted := func() (counts provCount, regions map[string]int, order []string) {
		ws := provKeywords(pr.q.Get())
		sel := pr.regions.Get()
		regions = map[string]int{}
		for _, r := range rows.Get() {
			if (len(sel) == 0 || sel[r.cc]) && provMatches(r, ws) {
				counts.add(r.st)
			}
			if !r.hidden {
				if _, ok := regions[r.cc]; !ok {
					order = append(order, r.cc)
				}
				regions[r.cc]++
			}
		}
		slices.SortStableFunc(order, func(a, b string) int { return regions[b] - regions[a] })
		return
	}
	stOpts := func() []provOpt {
		counts, _, _ := counted()
		var out []provOpt
		for _, st := range provStates {
			if st == stUntested && counts.untested == 0 && !pr.states.Get()[st] {
				continue
			}
			out = append(out, provOpt{key: st, word: provStateWord(st), count: counts.of(st), mark: func() { provDot(p, st) }})
		}
		return out
	}
	total := func() int { counts, _, _ := counted(); return counts.total() + counts.off }
	u.provMulti(p, "states", i18n.T("全部状态", "All states"), total, pr.stOpen, pr.states, stOpts)
	ui.Show(func() bool { _, _, order := counted(); return len(order) > 1 }, func() {
		rgOpts := func() []provOpt {
			_, regions, order := counted()
			var out []provOpt
			for _, cc := range order {
				out = append(out, provOpt{key: cc, word: regionMenuLabel(cc), count: regions[cc], mark: func() { flagBadge(p, provFlagOf(cc), 14) }})
			}
			return out
		}
		u.provMulti(p, "regions", i18n.T("全部地区", "All regions"), func() int { return -1 }, pr.regOpen, pr.regions, rgOpts)
	})
}

// provTable is the filters, the head and the rows.
func (u *UI) provTable(p *pal, cur *ui.Memo[ProviderView]) {
	pr := &u.prov
	tab := u.provTableOf(cur)

	// The filters, and the grouping, on one line.
	hangs(ui.Row(), p, true, true).Key("filters").Style(s.Gap(8), s.Padding(space3, paneX, space2, paneX), s.Align(s.Center)).Children(func() {
		ctlField(ui.TextInput(pr.q).Placeholder(i18n.T("关键字，多个用逗号分开", "Keywords, separated by commas")).Key("q").
			Label(i18n.T("筛选节点", "Filter nodes")), p, ctlM).Style(s.Width(210), s.Shrink(1), s.MinWidth(120)).
			OnShortcut(0, ui.KeyEscape, func() { pr.q.Set("") })
		u.provFilterMulti(p, tab.rows)
		ui.Show(func() bool { return len(pr.states.Get()) > 0 || len(pr.regions.Get()) > 0 || pr.q.Get() != "" }, func() {
			link(p, i18n.T("清除", "Clear"), func() {
				pr.states.Set(nil)
				pr.regions.Set(nil)
				pr.q.Set("")
			})
		})
		ui.Spacer()
		if !ui.Untrack(u.provTight) {
			ui.Text(i18n.T("分组方式", "Group by")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.NoWrap(true))
		}
		u.provGroupSelect(p)
	})

	side := float32(paneX)
	if flat(p) { // the ticks on the page's line
		side -= 6
	}
	// The head: a tick for all, and columns to sort by.
	type sorted struct {
		col   string
		up    bool
		delay string
	}
	tableHeadRule(ui.Row().Key("head").Style(s.Gap(12), s.Margin(0, side), s.Padding(tableHeadTop, 4, tableHeadBottom, 4)), p).Children(func() {
		ui.DynamicOn(func() sorted {
			delay := i18n.T("延迟", "Delay")
			if tid := pr.tid.Get(); tid != "" {
				delay = u.route(tid).Name
			}
			return sorted{pr.sortCol.Get(), pr.sortDir.Get() > 0, delay}
		}, func(st sorted) {
			head := func(col, label string, end bool) func() {
				return func() {
					on := st.col == col
					// A click orders by the column, a second reverses it, a
					// third goes back to the source's order.
					tableSortHead(p, "h:"+col, label, on, st.up, true, end, func() { u.provSortBy(col) }).Style(s.Grow(1))
				}
			}
			provCols(u,
				func() { u.provManyCheck(p, "all", tab.shown.Get) },
				head("name", i18n.T("节点", "Node"), false), head("place", i18n.T("出口位置", "Exit location"), false), head("proto", i18n.T("协议", "Protocol"), false),
				head("hist", i18n.T("最近 12 次", "Last 12"), false), head("ping", "Ping", true), head("delay", st.delay, true), head("use", i18n.T("正在用", "In use by"), false))
		})
	})

	listItems := ui.NewMemoFunc(func() []provListRow {
		return provListRows(cur.Get(), len(tab.rows.Get()), len(tab.shown.Get()), tab.items.Get())
	}, nil)
	ui.List(listItems, func(r provListRow) string { return r.id }, func(r provListRow, _ ui.ListRow) {
		switch r.kind {
		case 1:
			ui.Text(r.msg).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.Padding(10, 4))
		case 2:
			ui.Row().Key("more").Style(s.Gap(12), s.Padding(7, 4), s.BorderColor(p.hair2), ruleB(p)).Children(func() {
				ui.Box().Style(s.Width(18))
				ui.Textf(i18n.T("还有 %d 个节点…", "%d more nodes…"), r.more).Style(s.FontSize(textMeta), s.TextColor(p.mute))
			})
		case 3:
			ui.Textf(i18n.T("慢或不稳：延迟 %d ms 以上，或最近 12 次里失败 3 次以上。取消勾选的节点不再使用：路由组不会选它，订阅更新后仍保持，也不再测速。", "Slow or unsteady: %d ms or more, or 3 failures in the last 12. An unticked node is not in use: route groups don't pick it, it stays so when the subscription updates, and it isn't tested."), provSlowMs).Key("note").
				Style(s.FontSize(textMeta), s.LineHeight(leadText), s.TextColor(p.mute), s.Padding(10, 4, 0, 4))
		default:
			if r.it.head {
				u.provGroupRow(p, r.it.group, r.it.key, r.it.members)
				return
			}
			u.provNodeRow(p, r.it.r, r.it.group)
		}
	}).EstimatedRowHeight(32).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(0, side, 18, side)).Key("rows")
}

// provListRow is a row of the nodes' list, on the desktop and on a phone:
// a node or a group's head (item), what the list says in place of rows
// (msg), how many nodes the snapshot leaves out (more), or the note under
// them.
type provListRow struct {
	id   string
	kind uint8 // 0=item, 1=msg, 2=more, 3=note
	it   provTableItem
	msg  string
	more int
	cols phoneNodeCols // a phone's
}

// provListRows are the list's rows for pv: rows nodes, shown of them
// through the filters, as items.
func provListRows(pv ProviderView, rows, shown int, items []provTableItem) []provListRow {
	out := make([]provListRow, 0, len(items)+3)
	if msg := provTableMsg(pv, rows, shown); msg != "" {
		out = append(out, provListRow{id: "msg", kind: 1, msg: msg})
	}
	for _, it := range items {
		out = append(out, provListRow{id: it.id(), kind: 0, it: it})
	}
	if more := provTableMore(pv, rows, shown); more > 0 {
		out = append(out, provListRow{id: "more", kind: 2, more: more})
	}
	if rows > 0 {
		out = append(out, provListRow{id: "note", kind: 3})
	}
	return out
}

// provTableMsg is what the table says in place of rows of pv: why it has
// none (rows), or that none matches (shown); "" when it has some.
func provTableMsg(pv ProviderView, rows, shown int) string {
	switch {
	case rows == 0 && !pv.Enabled:
		return i18n.T("已停用：启用后它的节点会出现在这里。", "Disabled: enable it and its nodes show up here.")
	case rows == 0 && pv.Error != "":
		return i18n.T("没有拿到节点：", "Couldn't get nodes: ") + pv.Error
	case rows == 0:
		return i18n.T("这个来源还没有节点。", "This source has no nodes yet.")
	case shown == 0:
		return i18n.T("没有符合条件的节点。", "No node matches.")
	}
	return ""
}

// provTableMore is how many nodes pv has that the snapshot leaves out, to
// say under its rows; 0 for none to say.
func provTableMore(pv ProviderView, rows, shown int) int {
	nodes := rows - len(pv.Hidden)
	if more := pv.Nodes - nodes; more > 0 && nodes > 0 && shown > 0 {
		return more
	}
	return 0
}

// provSortBy is a press on column col's head: it orders the rows by the
// column, a second press reverses it, a third goes back to the source's
// order.
func (u *UI) provSortBy(col string) {
	pr := &u.prov
	switch {
	case pr.sortCol.Peek() != col:
		pr.sortCol.Set(col)
		pr.sortDir.Set(1)
	case pr.sortDir.Peek() > 0:
		pr.sortDir.Set(-1)
	default:
		pr.sortCol.Set("")
		pr.sortDir.Set(0)
	}
}

// provFlagOf is the flag emoji of country cc.
func provFlagOf(cc string) string {
	if len(cc) != 2 {
		return ""
	}
	return string([]rune{rune(cc[0]-'A') + 0x1F1E6, rune(cc[1]-'A') + 0x1F1E6})
}

// provDot is a state's mark: a dot of its color, a ring for not in use.
func provDot(p *pal, st string) ui.Element {
	d := ui.Box().Style(s.Width(7), s.Height(7), s.Radius(p.r(radiusTag)), s.NoShrink(true))
	if st == stOff {
		return d.Style(s.BorderWidth(1.5), s.BorderColor(p.faint))
	}
	return d.Style(s.Background(provStateColor(p, st)))
}

// provOpt is an option of a multi-select.
type provOpt struct {
	key, word string
	count     int
	mark      func()
}

// provMulti is a multi-select: a button naming what is picked, opening a
// list to tick. Nothing picked means all, every box ticked. total, how
// many there are in all (-1 for none to say), and opts follow what they
// read.
func (u *UI) provMulti(p *pal, key, allWord string, total func() int, open *ui.Signal[bool], sel *ui.Signal[map[string]bool], opts func() []provOpt) {
	picked := func() []provOpt {
		var out []provOpt
		set := sel.Get()
		for _, o := range opts() {
			if set[o.key] {
				out = append(out, o)
			}
		}
		return out
	}
	some := func() bool { return len(sel.Get()) > 0 }
	phone := ui.Untrack(onPhone)
	b := ui.ButtonBase().Key(key).Label(allWord).Expanded(open.Get)
	ctlFrame(b, p, ctlPlain, ctlM)
	b.Style(s.Shrink(1), s.MinWidth(0), s.PaddingRight(ctlPadX(ctlM)-2))
	fs := float32(ctlFont)
	if phone { // a finger's height, as the page's other controls (provPhoneH)
		b.Style(s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0, 12), s.NoShrink(true))
		edge := func() style.Color {
			if some() || open.Get() {
				return p.ink
			}
			return p.hair
		}
		ew := func() float32 {
			if some() {
				return 1.5
			}
			return 1
		}
		ui.Watch(func() [2]bool { return [2]bool{some(), open.Get()} }, func(_, _ [2]bool) { b.Repaint() })
		b.Draw(func(pt *ui.Painter, r ui.Rect) {
			f := ui.Rect{X: r.X, Y: r.Y + (r.H-provChipH)/2, W: r.W, H: provChipH}
			rad := min(p.r(9999), provChipH/2)
			pt.Fill(f, p.card, rad)
			pt.Border(f, ui.Untrack(edge), ui.Untrack(ew), rad)
		})
		b.Style(s.Height(ctlTouch))
		fs = 14
	} else {
		b.Style(s.When(open.Get, s.BorderColor(p.mute)), s.When(some, s.BorderWidth(1.5), s.BorderColor(p.ink)))
	}
	var sheet *ui.Signal[bool] // on a phone, the sheet's
	if phone {
		sheet = phoneSheetOpen("multi:" + key)
	}
	b.OnClick(func() {
		if sheet != nil {
			sheet.Set(true)
			return
		}
		open.Set(!open.Peek())
	}).Children(func() {
		ui.Dynamic(func() {
			picked := picked()
			if len(picked) == 0 {
				ui.Text(allWord).Style(s.FontSize(fs), s.TextColor(p.ink), s.NoWrap(true))
				if n := total(); n >= 0 {
					ui.Text(fmt.Sprint(n)).Style(s.FontSize(fs), s.FontFeatures("tnum"), s.TextColor(p.mute), s.NoWrap(true))
				}
				return
			}
			words := make([]string, len(picked))
			for i, o := range picked {
				if i < 4 {
					o.mark()
				}
				words[i] = o.word
				if key == "regions" {
					words[i] = provRegionName(o.key)
				}
			}
			ui.Text(strings.Join(words, i18n.T("、", ", "))).Style(s.FontSize(fs), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MaxWidth(170))
		})
		chevron(p.mute, open.Get)
	})
	if phone { // a sheet of boxes to tick, applied on 确定
		provMultiSheet(p, key, sheet, sel, opts)
		return
	}
	w := float32(230)
	if key == "regions" { // the longest, AE · United Arab Emirates, whole in a monospaced skin
		w = 320
	}
	ui.PopoverBase(b, open, func(panel ui.Element) {
		popFrame(panel, p)
		panel.Key(key+"-pop").Style(s.Padding(4), s.Width(w))
		ui.ScrollView().Key(key + "-opts").Style(s.MaxHeight(320)).Children(func() {
			ui.Dynamic(func() {
				opts, set := opts(), sel.Get()
				all := make([]string, len(opts))
				for i, o := range opts {
					all[i] = o.key
				}
				for _, o := range opts {
					k := o.key
					ui.ButtonBase().Key("o:"+k).Style(s.Direction(s.Horizontal), s.Gap(9), s.Align(s.Center), s.Padding(6, 8), s.Radius(p.r(radiusInner)), s.Hover(s.Background(p.hover))).Label(o.word).
						OnClick(func() { sel.Set(msToggle(sel.Peek(), k, all)) }).Children(func() {
						provCheckMark(p, len(set) == 0 || set[k], false)
						o.mark()
						ui.Text(o.word).Style(s.FontSize(textBody), s.TextColor(p.ink), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
						ui.Text(fmt.Sprint(o.count)).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.NoWrap(true))
					})
				}
			})
		})
		ui.Row().Style(s.Gap(8), s.Padding(8, 8, 4, 8), s.Margin(4, 0, 0, 0), s.Align(s.Center), s.BorderColor(p.hair2), ruleT(p)).Children(func() {
			link(p, i18n.T("全选", "Select all"), func() { sel.Set(nil) })
			ui.Spacer()
			btn(p, i18n.T("完成", "Done")).Key(key + "-done").OnClick(func() { open.Set(false) })
		})
	}, ui.Placement{Side: ui.SideBottom, Offset: 4})
}

// provGroupSelect is 分组: none, by exit location, protocol or delay.
func (u *UI) provGroupSelect(p *pal) {
	selectMenu(p, u.prov.group, provGroupVals, provGroupWords()).Key("group").Label(i18n.T("分组方式", "Group by"))
}

// provCheckMark draws a tick box: on, mixed (some of many), or off.
func provCheckMark(p *pal, on, mixed bool) ui.Element {
	return ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true)).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		rad := p.r(4)
		if !on && !mixed {
			pt.Border(r, p.faint, 1.5, rad)
			return
		}
		pt.Fill(r, p.ink, rad)
		if mixed && !on {
			pt.Line(r.X+3.5, r.Y+r.H/2, r.X+r.W-3.5, r.Y+r.H/2, 1.8, p.paper)
			return
		}
		var tick ui.Path
		tick.MoveTo(r.X+3.5, r.Y+7.2).LineTo(r.X+6, r.Y+9.6).LineTo(r.X+10.6, r.Y+4.6).Cap(ui.RoundCap)
		pt.StrokePath(&tick, 1.8, p.paper)
	})
}

// provManyCheck is the tick of many rows: on when all are in use, mixed
// when some are. Pressed, it takes all out of use, or brings all back.
// rows follows what it reads.
func (u *UI) provManyCheck(p *pal, key string, rows func() []provNode) {
	type state struct{ all, some, none bool }
	ui.DynamicOn(func() state {
		rs := rows()
		on := 0
		for _, r := range rs {
			if !r.hidden {
				on++
			}
		}
		return state{on == len(rs) && on > 0, on > 0, !slices.ContainsFunc(rs, provNode.ticks)}
	}, func(st state) {
		label := i18n.T("这些都不再使用", "Take these out of use")
		if !st.all {
			label = i18n.T("这些都恢复使用", "Bring these back into use")
		}
		b := ui.ButtonBase().Key("ck:"+key).Style(s.Width(18), s.Height(18), s.Justify(s.Center), s.Align(s.Center)).Label(label).Tooltip(label)
		b.OnClick(func() {
			var names []string
			for _, r := range ui.Untrack(rows) {
				if r.hidden != st.all && r.ticks() {
					names = append(names, r.n.Name)
				}
			}
			u.provHideMany(names, st.all)
		}).Children(func() { provCheckMark(p, st.all, st.some) })
		if st.none {
			b.Disabled(true)
		}
	})
}

// provGroupRow heads a group of group: its tick, name, how many answer,
// and the fold.
func (u *UI) provGroupRow(p *pal, group, key string, members []provNode) {
	pr := &u.prov
	fold := group + ":" + key
	shut := func() bool { return pr.shut.Get()[fold] }
	ok := 0
	for _, r := range members {
		if r.st == stGood || r.st == stSlow {
			ok++
		}
	}
	ui.Row().Key("g:"+key).Style(s.Gap(12), s.Padding(12, 4, 6, 4), s.Align(s.Center), s.BorderColor(p.hair), ruleB(p)).Children(func() {
		ui.Row().Style(s.Width(18), s.NoShrink(true)).Children(func() {
			u.provManyCheck(p, "g:"+key, func() []provNode { return members })
		})
		b := ui.ButtonBase().Key("fold").Group().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), s.Grow(1), s.Basis(0), s.MinWidth(0)).Label(provGroupWord(group, key))
		b.OnClick(func() {
			next := maps.Clone(pr.shut.Peek())
			if next == nil {
				next = map[string]bool{}
			}
			next[fold] = !next[fold]
			pr.shut.Set(next)
		}).Children(func() {
			chevron(p.mute, func() bool { return !shut() })
			if group == "place" && !strings.HasSuffix(key, "~off") {
				flagBadge(p, provFlagOf(key), 16)
			}
			ui.Text(provGroupWord(group, key)).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.NoWrap(true), s.GroupHover(s.Underline(true)))
			word := fmt.Sprintf(i18n.T("%d 个 · %d 可用", "%d · %d up"), len(members), ok)
			if strings.HasSuffix(key, "~off") {
				word = fmt.Sprint(len(members))
			}
			ui.Text(word).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.NoWrap(true))
		})
	})
}

// provNodeRow is a node: its tick, name, where it leaves, protocol, last
// tests, ping, delay and the routes using it; group is the grouping it is
// shown in, "" none.
func (u *UI) provNodeRow(p *pal, r provNode, group string) {
	n := r.n
	row := tableRowRule(ui.Row().Key(n.Name).Style(s.Gap(12), s.Padding(tableRowY, 4), s.Align(s.Center)), p)
	// What is on screen is tested by itself: the rows in view say so.
	if !r.hidden {
		ui.Show(row.InView(ui.InViewOptions{}).Get, func() {
			u.seeOn("providers", n.Name, ui.Untrack(func() string { return u.route("default").Main.URL }))
			u.seePingOn("providers", n.Name)
		})
	}
	dash := func() {
		ui.Text("—").Style(s.FontSize(textMeta), s.TextColor(p.faint))
	}
	row.Children(func() {
		provCols(u,
			func() {
				if !r.ticks() {
					return
				}
				label := i18n.T("不再使用：路由组不会选它，订阅更新后仍保持", "Take out of use: route groups won't pick it, also after the subscription updates")
				if r.hidden {
					label = i18n.T("恢复使用", "Bring back into use")
				}
				ui.ButtonBase().Key("ck").Style(s.Width(18), s.Height(18), s.Justify(s.Center), s.Align(s.Center)).Label(label).Tooltip(label).
					OnClick(func() {
						if r.hidden {
							u.provRestore(n.Name)
						} else {
							u.provHide(n.Name, n.Display)
						}
					}).Children(func() { provCheckMark(p, !r.hidden, false) })
			},
			func() {
				if group != "" {
					ui.Box().Style(s.Width(14), s.NoShrink(true)) // inside its group
				}
				if group != "place" && !r.hidden {
					flagBadge(p, nodeFlag(n), 14)
				}
				name := ui.Text(n.Display).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				cut, tip := name.Truncated(), provStateWord(r.st)
				name.Tooltip(func() string {
					if cut.Get() {
						return n.Display + " · " + tip
					}
					return tip
				})
				if r.hidden {
					name.Style(s.FontWeight(500), s.TextColor(p.mute))
				}
				if n.MissingDialer != "" {
					ui.Textf(i18n.T("经 %s", "via %s"), n.MissingDialer).Style(s.FontSize(textLabel), s.TextColor(p.signal), s.NoWrap(true), s.NoShrink(true))
				}
			},
			func() {
				if r.hidden {
					dash()
					return
				}
				place := ui.Text(placeName(n)).Style(s.FontSize(textMeta), s.TextColor(p.ink2), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				if net := exitNet(n.Where); net != "" {
					place.Tooltip(net)
				} else {
					cut := place.Truncated()
					place.Tooltip(func() string {
						if cut.Get() {
							return placeName(n)
						}
						return ""
					})
				}
				locTag(p, n.Where.Source)
			},
			func() {
				if r.hidden {
					dash()
					return
				}
				cellClip(ui.Text(n.Type).Style(s.FontSize(textMeta), s.TextColor(p.mute)), n.Type)
			},
			func() {
				if r.hidden || len(n.History) == 0 {
					dash()
					return
				}
				provHistory(p, n.History)
			},
			func() {
				switch {
				case r.hidden:
					dash()
				case n.Composite:
					ui.Text("—").Style(s.FontSize(textMeta), s.TextColor(p.faint)).Tooltip(i18n.T("复合节点不测 Ping：流量先到入口，Ping 落地测不到它走的路。看右边的延迟", "A composite node has no ping: its traffic goes to the entry first, which a ping of the landing doesn't measure. See the delay"))
				default:
					cellNum(fmtMs(n.Ping, n.Ping > 0), 12, delayColor(p, n.Ping, n.Ping > 0)).Style(s.FontWeight(600))
				}
			},
			func() {
				switch {
				case r.hidden:
					dash()
				case p.timedOut(n.Delay, n.Tested):
					failTag(p, fmtDelay(n), 11)
				default:
					cellNum(fmtDelay(n), 12, delayColor(p, n.Delay, n.Tested)).Style(s.FontWeight(600))
				}
			},
			func() {
				if r.hidden {
					dash()
					return
				}
				u.provUsedBy(p, n.Name)
			},
		)
	})
}

// provHistWord says how many of hist, a node's last tests, failed.
func provHistWord(hist []int) string {
	f := 0
	for _, d := range hist {
		if d <= 0 {
			f++
		}
	}
	if f == 0 {
		return i18n.T("最近 12 次：都成功", "Last 12: all fine")
	}
	return fmt.Sprintf(i18n.T("最近 12 次：失败 %d 次", "Last 12: %d failed"), f)
}

// provHistory is a node's last tests as bars, the latest on the right:
// taller is faster, a failure a full bar in the signal color.
func provHistory(p *pal, hist []int) {
	hist = hist[max(0, len(hist)-12):]
	top := 1
	for _, d := range hist {
		top = max(top, d)
	}
	ui.Row().Style(s.Height(14), s.Gap(2), s.Align(s.End)).Tooltip(provHistWord(hist)).Children(func() {
		for i := range 12 - len(hist) {
			ui.Box().Key(-1-i).Style(s.Width(4), s.Height(2), s.Radius(radiusMark), s.Background(p.hair2))
		}
		for i, d := range hist {
			h, col := float32(14), p.signal
			if d > 0 {
				h = max(3, 14*(1-float32(d)/(float32(top)*1.25)))
				col = delayColor(p, d, true).Alpha(.8)
			}
			ui.Box().Key(i).Style(s.Width(4), s.Height(h), s.Radius(radiusMark), s.Background(col))
		}
	})
}

// provUsedBy lists the routes that use node, as many as its column has
// room for, the rest in a +N that names them all when pointed at, so a
// narrow window doesn't push the names over the Ping column (issue 265).
func (u *UI) provUsedBy(p *pal, node string) {
	used := ui.NewMemoFunc(func() []RouteView {
		var out []RouteView
		for _, r := range u.snap.Get().Routes {
			if r.Node != "" && r.Node == node {
				out = append(out, r)
			}
		}
		return out
	}, provSame)
	ui.Show(func() bool { return len(used.Get()) == 0 }, func() {
		ui.Text("—").Style(s.FontSize(textMeta), s.TextColor(p.faint))
	}, func() {
		box := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.Clip))
		// The room is the last frame's: a window made narrower fits the
		// chips to it a frame later.
		size := box.Size()
		box.Children(func() {
			ui.Dynamic(func() {
				used := used.Get()
				shown := fitChips(size.Get().Width, len(used), func(i int) float32 {
					return 8 + 5 + ui.ShapeText(used[i].Name, p.face(s.FontSize(p.measureSize(textMeta))), 0).Width // the swatch, the gap, the name
				}, func(n int) float32 {
					return ui.ShapeText(fmt.Sprintf("+%d", n), p.face(s.Of(s.FontSize(p.measureSize(textLabel)), s.FontWeight(600))), 0).Width + 12 // its padding
				})
				for _, r := range used[:shown] {
					ui.Row().Key(r.ID).Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						swatch(p.routeColor(r.ID), 8)
						ui.Text(r.Name).Style(s.FontSize(textMeta), s.TextColor(p.ink), s.NoWrap(true))
					})
				}
				if rest := len(used) - shown; rest > 0 {
					names := make([]string, len(used))
					for i, r := range used {
						names[i] = r.Name
					}
					ui.Textf("+%d", rest).Key("more").Style(s.FontSize(textLabel), s.FontWeight(600), s.TextColor(p.ink2), s.NoWrap(true), s.NoShrink(true), s.Padding(1, 6), s.Radius(p.r(radiusPill)), s.Background(p.hair2)).
						Tooltip(strings.Join(names, i18n.T("、", ", ")))
				}
			})
		})
	})
}

// fitChips is how many of n chips, chip(i) wide and 6 apart, fit in room,
// with a more(rest) wide +N after them for the rest. It is all of them
// when they fit, or before the room is known; at least none.
func fitChips(room float32, n int, chip func(int) float32, more func(int) float32) int {
	const gap = 6
	if room <= 0 {
		return n
	}
	ws := make([]float32, n)
	total := float32(0)
	for i := range n {
		ws[i] = chip(i)
		total += ws[i]
		if i > 0 {
			total += gap
		}
	}
	if total <= room {
		return n
	}
	used := float32(0)
	for k := range n {
		next := used + ws[k]
		if k > 0 {
			next += gap
		}
		if next+gap+more(n-k-1) > room {
			return k
		}
		used = next
	}
	return n
}
