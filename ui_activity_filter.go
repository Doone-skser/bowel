package main

// The connections' filter (活动 → 连接): one bar holds every condition, as a
// chip, and the words typed after them. A condition is a field, 是 or 不是,
// and one value or more, any of which matches; conditions hold together.
// The words match any field, and keep the app: route: node: host: (and
// src: net:) tokens they always took. 状态 is not a condition: it is the
// view, one at a time and each with its count, beside the result's title,
// which names what 断开 closes.
//
// Three ways in, one result: ＋ 筛选 (a field, then its values); typing,
// which offers the fields and values that hold the words, the words
// themselves first so that Enter never surprises; or "route:" and the
// like, which offer that field's values. A row's 只看这个应用 / 只看这台设备,
// a device's 查看它的连接 and the home page's apps add a condition too.
//
// Design: prototype/activity.html.

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// actCond is one condition of the filter.
type actCond struct {
	Field  string
	Neg    bool
	Values []string
}

// newConds is a signal of conditions, which wakes its readers only when
// they change: set a new slice, never one changed in place.
func newConds() *ui.Signal[[]actCond] { return ui.NewSignalFunc([]actCond(nil), condsEqual) }

func condsEqual(a, b []actCond) bool {
	return slices.EqualFunc(a, b, func(x, y actCond) bool {
		return x.Field == y.Field && x.Neg == y.Neg && slices.Equal(x.Values, y.Values)
	})
}

// actField is what a condition can be about: its words, and the keys the
// bar takes before a colon for it (the first shows in the placeholder).
type actField struct {
	id     string
	zh, en string
	keys   []string
}

var actFields = []actField{
	{"src", "来源", "Source", []string{"src", "dev", "device", "来源", "设备"}},
	{"app", "应用", "App", []string{"app", "应用"}},
	{"route", "路由组", "Route", []string{"route", "group", "路由", "路由组"}},
	{"node", "节点", "Node", []string{"node", "exit", "节点", "出口"}},
	{"net", "协议", "Network", []string{"net", "proto", "协议", "网络"}},
	{"host", "域名", "Host", []string{"host", "domain", "域名", "目标"}},
}

// actSrcLocal is the source value of this computer's own connections.
const actSrcLocal = "local"

func actFieldOf(id string) actField {
	for _, f := range actFields {
		if f.id == id {
			return f
		}
	}
	if id == actRuleField.id {
		return actRuleField
	}
	return actField{id: id, zh: id, en: id}
}

func (f actField) title() string { return i18n.T(f.zh, f.en) }

// actFieldIDs are the fields the filter offers: 来源 where there can be
// devices through the gateway.
func actFieldIDs() []string {
	var out []string
	for _, f := range actFields {
		if f.id == "src" && !gatewaySupported() {
			continue
		}
		out = append(out, f.id)
	}
	return out
}

// actOpt is a value a field can take, and what the interface calls it.
type actOpt struct{ v, label string }

// ---- The conditions ----

// filtered says whether anything narrows the connections but the status.
func (a *activityUI) filtered() bool {
	return len(a.conds.Get()) > 0 || strings.TrimSpace(a.q.Get()) != ""
}

// clearFilter takes every condition and the words out.
func (a *activityUI) clearFilter() {
	a.conds.Set(nil)
	a.q.Set("")
	a.pop.Set(false)
}

// showConnsOf opens the connections of one value of a field, in every
// status: a device's, an app's, a host's.
func (a *activityUI) showConnsOf(field, v string) {
	a.tab.Set(actTabConns)
	a.open.Set("")
	a.pop.Set(false)
	a.conds.Set([]actCond{{Field: field, Values: []string{v}}})
	a.q.Set("")
	a.status.Set(slices.Index(actStatuses, "all"))
}

// showAllConns opens every connection there is: the status 全部 and no
// filter.
func (a *activityUI) showAllConns() {
	a.tab.Set(actTabConns)
	a.open.Set("")
	a.clearFilter()
	a.status.Set(slices.Index(actStatuses, "all"))
}

// condsSig is conditions in a string, for the filter's signature.
func condsSig(conds []actCond) string {
	var b strings.Builder
	for _, c := range conds {
		fmt.Fprintf(&b, "%s|%v|%s\x01", c.Field, c.Neg, strings.Join(c.Values, "\x02"))
	}
	return b.String()
}

// actDevNames are the devices through the gateway by address, as the
// interface names them.
func (u *UI) actDevNames() map[string]string {
	devs := u.snap.Get().Devices
	if len(devs) == 0 {
		return nil
	}
	m := make(map[string]string, len(devs))
	for _, d := range devs {
		if d.IP != "" {
			m[d.IP] = deviceTitle(d)
		}
	}
	return m
}

// actHost is the host a connection went to, or its address.
func actHost(c Conn) string {
	if c.Host != "" {
		return c.Host
	}
	return c.IP
}

// actFieldValue says whether c has value v of field.
func actFieldValue(field string, c Conn, v string, devs map[string]string) bool {
	switch field {
	case "src":
		_, dev := devs[c.Source]
		if v == actSrcLocal {
			return !dev
		}
		return dev && c.Source == v
	case "app":
		return c.App == v
	case "route":
		return c.Route == v
	case "node":
		return c.Status != "blocked" && actNode(c) == v
	case "net":
		return strings.EqualFold(c.Network, v)
	case "host":
		return actHost(c) == v
	case "rule": // the phone's filter sheet only (actRuleField)
		return actRule(c) == v
	}
	return false
}

// condsMatch says whether c meets every condition of conds.
func condsMatch(conds []actCond, c Conn, devs map[string]string) bool {
	for _, cd := range conds {
		if cd.Field == "src" && !gatewaySupported() {
			continue
		}
		hit := slices.ContainsFunc(cd.Values, func(v string) bool { return actFieldValue(cd.Field, c, v, devs) })
		if hit == cd.Neg {
			return false
		}
	}
	return true
}

// actOptions are the values field can take: those the connections have
// (the routes and devices there are), and those chosen, which a chip must
// still find.
func (u *UI) actOptions(field string) []actOpt {
	a := &u.act
	var out []actOpt
	seen := map[string]bool{}
	add := func(v, label string) {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, actOpt{v, label})
		}
	}
	words := func(of func(Conn) string) {
		var vs []string
		for _, c := range a.conns.Get() {
			if v := of(c); v != "" && !seen[v] {
				seen[v] = true
				vs = append(vs, v)
			}
		}
		sort.Slice(vs, func(i, j int) bool { return strings.ToLower(vs[i]) < strings.ToLower(vs[j]) })
		for _, v := range vs {
			out = append(out, actOpt{v, v})
		}
	}
	switch field {
	case "src":
		add(actSrcLocal, i18n.T("本机", "This computer"))
		for _, d := range u.snap.Get().Devices {
			add(d.IP, deviceTitle(d))
		}
	case "app":
		words(func(c Conn) string { return c.App })
	case "route":
		for _, r := range u.snap.Get().Routes {
			add(r.ID, r.Name)
		}
	case "node":
		words(func(c Conn) string {
			if c.Status == "blocked" { // why it was refused is no exit
				return ""
			}
			return actNode(c)
		})
	case "net":
		add("TCP", "TCP")
		add("UDP", "UDP")
	case "host":
		words(actHost)
	case "rule":
		words(actRule)
	}
	if c := condIn(a.conds.Get(), field); c != nil {
		for _, v := range c.Values {
			add(v, v)
		}
	}
	return out
}

// actOptLabel is what the interface calls value v of field.
func (u *UI) actOptLabel(field, v string) string {
	for _, o := range u.actOptions(field) {
		if o.v == v {
			return o.label
		}
	}
	return v
}

// actActive is how many active connections have value v of field.
func (u *UI) actActive(field, v string, devs map[string]string) int {
	n := 0
	for _, c := range u.act.conns.Get() {
		if c.Status == "active" && actFieldValue(field, c, v, devs) {
			n++
		}
	}
	return n
}

// ---- A tab's filter ----

// actSrc is what one tab's filter works on: its words, its conditions,
// the fields they can be about and the values those take. 连接, 日志 and
// 设备 each have one; the bar, its chips and its popover are the same.
// Its functions read signals: a binding calling them follows them.
type actSrc struct {
	key     string // put before the bar's keys, "" for the connections
	q       *ui.Signal[string]
	conds   *ui.Signal[[]actCond]
	fields  []actField
	options func(field string) []actOpt
	// count is how many items have value v of field, and countFmt says
	// it in the list of values ("%d 个活跃").
	count    func(field, v string) int
	countFmt func(n int) string
	label    string // the bar's name, for assistive technology
	example  string // the last line of the list of fields
	note     func(field string) string
	swatch   func(p *pal, field, v string) (style.Color, bool)
	busiest  func(field string) bool // list field's values busiest first
}

func (s *actSrc) field(id string) actField {
	for _, f := range s.fields {
		if f.id == id {
			return f
		}
	}
	return actField{id: id, zh: id, en: id}
}

func (s *actSrc) has(id string) bool {
	return slices.ContainsFunc(s.fields, func(f actField) bool { return f.id == id })
}

// cond is field's condition, a copy, or nil.
func (s *actSrc) cond(field string) *actCond {
	if c := condIn(s.conds.Get(), field); c != nil {
		cp := *c
		return &cp
	}
	return nil
}

func condIn(conds []actCond, field string) *actCond {
	for i := range conds {
		if conds[i].Field == field {
			return &conds[i]
		}
	}
	return nil
}

// setCond makes field's condition values (是), or takes it out when there
// are none.
func (s *actSrc) setCond(field string, values ...string) {
	conds := slices.DeleteFunc(slices.Clone(s.conds.Peek()), func(c actCond) bool { return c.Field == field })
	if len(values) > 0 {
		conds = append(conds, actCond{Field: field, Values: values})
	}
	s.conds.Set(conds)
}

// setNeg makes field's condition 不是, or 是.
func (s *actSrc) setNeg(field string, neg bool) {
	conds := slices.Clone(s.conds.Peek())
	if c := condIn(conds, field); c != nil && c.Neg != neg {
		c.Neg = neg
		s.conds.Set(conds)
	}
}

// toggle puts v in field's condition or takes it out; a condition left
// without values goes. A new condition is 不是 when neg says so, which it
// then clears.
func (s *actSrc) toggle(field, v string, neg *ui.Signal[bool]) {
	conds := slices.Clone(s.conds.Peek())
	c := condIn(conds, field)
	if c == nil {
		s.conds.Set(append(conds, actCond{Field: field, Neg: neg.Peek(), Values: []string{v}}))
		neg.Set(false)
		return
	}
	if i := slices.Index(c.Values, v); i >= 0 {
		c.Values = slices.Delete(slices.Clone(c.Values), i, i+1)
	} else {
		c.Values = append(slices.Clone(c.Values), v)
	}
	if len(c.Values) == 0 {
		s.setCond(field)
		return
	}
	s.conds.Set(conds)
}

// filtered says whether the words or a condition narrow the tab.
func (s *actSrc) filtered() bool {
	return len(s.conds.Get()) > 0 || strings.TrimSpace(s.q.Get()) != ""
}

// opts are the values field can take, and those chosen, which a chip
// must still find.
func (s *actSrc) opts(field string) []actOpt {
	out := s.options(field)
	if c := s.cond(field); c != nil {
		for _, v := range c.Values {
			if !slices.ContainsFunc(out, func(o actOpt) bool { return o.v == v }) {
				out = append(out, actOpt{v, v})
			}
		}
	}
	return out
}

// optLabel is what the interface calls value v of field.
func (s *actSrc) optLabel(field, v string) string {
	for _, o := range s.opts(field) {
		if o.v == v {
			return o.label
		}
	}
	return v
}

// placeholder names the keys the bar takes.
func (s *actSrc) placeholder(chips bool) string {
	var keys []string
	for _, f := range s.fields {
		keys = append(keys, f.keys[0]+":")
	}
	if chips {
		return i18n.T("再加关键字，或 ", "More words, or ") + strings.Join(keys, " ")
	}
	return i18n.T("搜索关键字，或按字段 ", "Search, or by field ") + strings.Join(keys, " ")
}

// actWordsMatch says whether hay, in lower case, holds every word of q.
func actWordsMatch(hay, q string) bool {
	for _, t := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// actCondsHold says whether an item meets every condition of conds that
// is about one of fields; has says whether it has value v of a field.
func actCondsHold(conds []actCond, has func(field, v string) bool) bool {
	for _, cd := range conds {
		hit := slices.ContainsFunc(cd.Values, func(v string) bool { return has(cd.Field, v) })
		if hit == cd.Neg {
			return false
		}
	}
	return true
}

// mark is the swatch before value v of field, where it has one.
func (s *actSrc) mark(p *pal, field, v string) (style.Color, bool) {
	if s.swatch == nil {
		return style.Color{}, false
	}
	return s.swatch(p, field, v)
}

// actConnSrc is the connections' filter.
func (u *UI) actConnSrc() *actSrc {
	a := &u.act
	s := &actSrc{
		q: a.q, conds: a.conds, options: u.actOptions,
		count:    func(f, v string) int { return u.actActive(f, v, u.actDevNames()) },
		countFmt: func(n int) string { return fmt.Sprintf(i18n.T("%d 个活跃", "%d active"), n) },
		label:    i18n.T("筛选连接", "Filter connections"),
		example:  i18n.T("也可以直接在框里输入，比如 route:游戏 或 app:cur", "Or type in the bar, as route:game or app:cur"),
		note: func(f string) string {
			if f == "src" {
				return i18n.T("本机是这台电脑上的应用，其余是经过网关的设备", "This computer is its own apps; the rest are devices through the gateway")
			}
			return ""
		},
		busiest: func(f string) bool { return f == "route" },
	}
	s.swatch = u.actRouteSwatch("route", false)
	for _, id := range actFieldIDs() {
		s.fields = append(s.fields, actFieldOf(id))
	}
	return s
}

// actRouteSwatch marks the values of field, route groups, with their
// colour: by id, or by name when byName.
func (u *UI) actRouteSwatch(field string, byName bool) func(p *pal, f, v string) (style.Color, bool) {
	return func(p *pal, f, v string) (style.Color, bool) {
		if f != field {
			return style.Color{}, false
		}
		if byName {
			for _, r := range u.snap.Get().Routes {
				if r.Name == v {
					return p.routeColor(r.ID), true
				}
			}
			return style.Color{}, false
		}
		return p.routeColor(v), true
	}
}

// ---- What typing offers ----

// actSug is an offer under the bar: the words as they are, a field, or a
// value of one. key names it.
type actSug struct {
	kind, field, v, label, key string
}

// actSuggest is what the words in the connections' bar offer.
func (u *UI) actSuggest(q string) []actSug { return u.actConnSrc().suggest(q) }

// suggest is what the words in the bar offer.
func (s *actSrc) suggest(q string) []actSug {
	t := strings.TrimSpace(q)
	if t == "" {
		return nil
	}
	kw := actSug{kind: "kw", label: t, key: "kw"}
	val := func(f, v, label string) actSug {
		return actSug{kind: "val", field: f, v: v, label: label, key: "v:" + f + "\x00" + v}
	}
	// The last word, "route:游", offers that field's values; the words
	// stay a search of their own, first.
	words := strings.Fields(t)
	last := words[len(words)-1]
	if k, rest, ok := strings.Cut(strings.ReplaceAll(last, "：", ":"), ":"); ok {
		for _, f := range s.fields {
			if !slices.Contains(f.keys, strings.ToLower(k)) {
				continue
			}
			out := []actSug{kw}
			rest = strings.ToLower(rest)
			for _, o := range s.opts(f.id) {
				if len(out) > 9 {
					break
				}
				if rest == "" || strings.Contains(strings.ToLower(o.label), rest) {
					out = append(out, val(f.id, o.v, o.label))
				}
			}
			return out
		}
	}
	out := []actSug{kw}
	lt := strings.ToLower(last)
	for _, f := range s.fields {
		if strings.Contains(strings.ToLower(f.title()), lt) || slices.ContainsFunc(f.keys, func(k string) bool { return strings.HasPrefix(k, lt) }) {
			out = append(out, actSug{kind: "field", field: f.id, label: f.title(), key: "f:" + f.id})
		}
	}
	n := 0
	for _, f := range s.fields {
		for _, o := range s.opts(f.id) {
			if n < 8 && strings.Contains(strings.ToLower(o.label), lt) {
				out = append(out, val(f.id, o.v, o.label))
				n++
			}
		}
	}
	return out
}

// actPick takes an offer chosen: a field opens its values, a value
// becomes a condition, and the word that offered either goes.
func (u *UI) actPick(s *actSrc, sg actSug) {
	a := &u.act
	switch sg.kind {
	case "field":
		s.q.Set(actDropLast(s.q.Peek()))
		a.popField.Set(sg.field)
		a.popPill.Set(false)
		a.popQ.Set("")
		a.popNeg.Set(false)
		a.pop.Set(true)
	case "val":
		if c := condIn(s.conds.Peek(), sg.field); c == nil || !slices.Contains(c.Values, sg.v) {
			s.toggle(sg.field, sg.v, a.popNeg)
		}
		s.q.Set(actDropLast(s.q.Peek()))
	}
}

// actDropLast is q without its last word: the words that became a
// condition go.
func actDropLast(q string) string {
	w := strings.Fields(q)
	if len(w) == 0 {
		return ""
	}
	return strings.Join(w[:len(w)-1], " ")
}

// actPlaceholder names the keys the connections' bar takes.
func actPlaceholder(chips bool) string {
	s := actSrc{}
	for _, id := range actFieldIDs() {
		s.fields = append(s.fields, actFieldOf(id))
	}
	return s.placeholder(chips)
}

// ---- The bar ----

func (u *UI) actFilterBar(p *pal) {
	// The filter, and at its right where an address would go.
	u.actBar(p, u.actConnSrc(), func() { u.addressTester(p) }, func() { u.actResultHead(p) })
}

// actBar is the bar under a tab's head, the same on every tab: the
// filter, with what goes at its right; then the result's line.
func (u *UI) actBar(p *pal, s *actSrc, right, result func()) {
	remoteRegion(ui.Column(), ui.FocusRegion{}).Style(style.Padding(0, paneX), style.BorderColor(p.hair), ruleB(p)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Start), style.Margin(10, 0, 8, 0)).Children(func() {
			bar := ui.Row().Key(s.key+"fbar").Style(style.Wrap(true), style.GapX(6), style.GapY(4), style.Align(style.Center), style.Padding(2, 2, 2, 10), style.MinHeight(ctlH(ctlM)), style.Radius(p.r(ctlR)), controlEdge(p), style.Grow(1), style.Basis(0), style.MinWidth(0))
			if flat(p) { // a pill, of more lines as chips fill it
				bar.Style(style.Background(cardGround(p)), style.Radius(p.r(padPill/2)), style.MinHeight(padPill), style.Padding(2, 6, 2, space4))
			}
			bar.Children(func() {
				u.actChips(p, s)
				u.actFilterInput(p, s)
				u.actAddButton(p, s)
			})
			fieldState(bar, p)
			if right != nil {
				right()
			}
		})
		result()
	})
}

// actChips are the conditions of s's fields, a chip each, in the order
// they were made.
func (u *UI) actChips(p *pal, s *actSrc) {
	fields := func() []string {
		var out []string
		for _, cd := range s.conds.Get() {
			if s.has(cd.Field) {
				out = append(out, cd.Field)
			}
		}
		return out
	}
	ui.For(fields, func(f string) string { return f }, func(f string) { u.actChip(p, s, f) })
}

// actUnder puts a result's view under its count, where a tablet held
// upright has a filter: beside 清除筛选 and the rest there is no room for it.
func actUnder(filtered func() bool) style.Attr {
	return style.When(func() bool { return filtered() && actNarrow() }, style.Direction(style.Vertical), style.Align(style.Start), style.Gap(8))
}

// actResultLine is a tab's line under its filter: how many it keeps, in
// words, what can be done with exactly that and 清除筛选; at its right the
// view, as the connections' status.
func actResultLine(p *pal, s *actSrc, n func() int, word string, actions func(), view func()) {
	ui.Row().Style(style.Gap(14), style.Padding(0, 0, 10, 0), style.MinHeight(28), style.Align(style.Center), actUnder(s.filtered)).Children(func() {
		// On a phone its buttons go under the count rather than off the edge.
		what := ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Grow(1), style.MinWidth(0), style.When(onPhone, style.Wrap(true), style.GapY(6)))
		what.Children(func() {
			actCount(p, s.filtered, n, func() string { return word })
			if actions != nil {
				actions()
			}
			ui.Show(s.filtered, func() {
				actClearFilter(p, s.key+"clear", func() { s.q.Set(""); s.conds.Set(nil) })
			})
		})
		if view != nil {
			view()
		}
	})
}

// actCount is a result's count: 筛选出 while filtered, the number, and
// what it counts.
func actCount(p *pal, filtered func() bool, n func() int, word func() string) {
	ui.Row().Style(style.Gap(4), style.Align(style.Baseline), style.NoShrink(true)).Children(func() {
		ui.Show(filtered, func() {
			p.word(i18n.T("筛选出", "Showing")).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.NoWrap(true))
		})
		disp(ui.Text(func() string { return strconv.Itoa(n()) }), p).Style(style.FontSize(textSection), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink), style.NoWrap(true))
		p.wordOf(word).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.NoWrap(true))
	})
}

// actClearFilter is 清除筛选: quiet, in ink under the pointer.
func actClearFilter(p *pal, key string, clear func()) {
	ui.ButtonBase().Key(key).Group().Style(style.NoShrink(true)).OnClick(clear).Children(func() {
		p.word(i18n.T("清除筛选", "Clear filter")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
	})
}

// actFilterInput is where the words go: a combobox whose offers are
// suggest's. Backspace in it while empty takes the last chip out, and
// Escape clears the words, closing the offers too.
func (u *UI) actFilterInput(p *pal, s *actSrc) ui.Element {
	a := &u.act
	key := s.key + "fq"
	if a.phone { // 取消 makes a new one, which drops the focus (actPhoneDock)
		key += strconv.Itoa(a.qGen.Peek())
	}
	cb := ui.ComboboxBase(s.q)
	in := cb.Input
	in.Key(key)
	minW, size := float32(200), float32(textBody)
	if a.phone { // the bar is the phone's width, and the chips are under it
		minW, size = 0, phoneTextBody
	}
	// Where the bar is narrow (a tablet upright), the hint was cut in the
	// middle of a key: it names the first two, and an ellipsis.
	width := in.Size()
	hint := func() string {
		chips := len(s.conds.Get()) > 0
		if w := width.Get().Width; w > 0 && w < 380 && len(s.fields) > 2 {
			short := *s
			short.fields = s.fields[:2]
			return short.placeholder(chips) + " …"
		}
		return s.placeholder(chips)
	}
	if a.phone { // the field syntax is in the filter sheet's note
		hint = func() string { return i18n.T("搜索", "Search") }
	}
	in.Style(style.Grow(1), style.MinWidth(minW), style.Padding(4, 2), style.FontSize(size), style.TextColor(p.ink), style.Background(style.Transparent), style.BorderWidth(0)).
		FocusRing(false)
	in.Placeholder(hint).Label(s.label)
	// The editor takes Backspace for itself, so it is caught before it.
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 || k.Key != ui.KeyBackspace || k.Text() != "" {
			return false
		}
		if conds := s.conds.Peek(); len(conds) > 0 {
			s.conds.Set(slices.Clone(conds[:len(conds)-1]))
			return true
		}
		return false
	})
	// Escape clears the words, as the search field this replaced did, and
	// closes the offers with them; with no words it is the page's. Enter
	// with no offer highlighted keeps the words as they are, a search,
	// and closes the offers.
	in.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		switch {
		case k.Key == ui.KeyEscape && s.q.Peek() != "":
			cb.Close()
			s.q.Set("")
			return true
		case k.Key == ui.KeyEnter && cb.Open():
			if _, ok := cb.Highlighted(); !ok {
				cb.Close()
				return true
			}
		}
		return false
	})
	// Words that match no field or value are a search, which Enter or
	// nothing at all makes: no list for them, so Escape clears them.
	sugs := ui.NewMemoFunc(func() []actSug {
		sugs := s.suggest(s.q.Get())
		if !slices.ContainsFunc(sugs, func(s actSug) bool { return s.kind != "kw" }) {
			return nil
		}
		return sugs
	}, slices.Equal)
	cb.Popup(func(panel ui.Element) {
		popFrame(panel, p)
		panel.Style(style.Margin(6, 0, 0, 0), style.Padding(6))
		if !a.phone {
			panel.Style(style.MinWidth(340))
		}
		ui.ScrollView().Key("sugs").Style(style.MaxHeight(actSelectMaxHeight)).Children(func() {
			ui.For(sugs, func(sg actSug) string { return sg.key }, func(sg actSug) {
				u.actSugRow(p, s, cb, sg, sugs.Get)
			})
		})
	})
	return in.Element
}

// actSugRow is an offer of the bar's combobox, under the head of its kind
// while it is the first of it among all, the offers as they are: a row is
// kept as the words change, and the rows before it come and go. Chosen,
// the bar's text becomes what it leaves (Item's value), then actPick
// takes it.
func (u *UI) actSugRow(p *pal, s *actSrc, cb *ui.ComboboxParts, sg actSug, all func() []actSug) {
	if sg.kind != "kw" {
		first := func() bool {
			l := all()
			i := slices.IndexFunc(l, func(o actSug) bool { return o.key == sg.key })
			return i == 0 || i > 0 && l[i-1].kind != sg.kind
		}
		ui.Show(first, func() {
			head := i18n.T("筛选为", "Filter to")
			if sg.kind == "field" {
				head = i18n.T("按字段筛选", "By field")
			}
			p.word(head).Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackLabel), style.TextColor(p.mute), style.Padding(8, 8, 3, 8))
		})
	}
	// The words themselves are the first option, which the combobox
	// highlights as they are typed: Enter keeps them, a search, and Down
	// goes on to the first field or value under them.
	var item ui.Element
	if sg.kind == "kw" {
		item = u.actMenuRow(cb.Item(s.q.Peek()), p).OnClick(cb.Close)
	} else {
		item = u.actMenuRow(cb.Item(actDropLast(s.q.Peek())), p).OnClick(func() { u.actPick(s, sg) })
	}
	item.Children(func() {
		switch sg.kind {
		case "kw":
			p.word(i18n.T("关键字", "Words")).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Width(52), style.NoShrink(true))
			ui.Textf(i18n.T("搜索 “%s”", "Search “%s”"), sg.label).Style(style.FontSize(textMeta), style.TextColor(p.ink), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
			ui.Text("↵").Style(style.FontSize(textLabel), style.TextColor(p.faint))
		case "field":
			p.word(i18n.T("字段", "Field")).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Width(52), style.NoShrink(true))
			ui.Textf(i18n.T("按 %s 筛选…", "Filter by %s…"), sg.label).Style(style.FontSize(textMeta), style.TextColor(p.ink), style.Grow(1), style.MinWidth(0))
			chevronRight(p.faint)
		default:
			p.word(s.field(sg.field).title()).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Width(52), style.NoShrink(true))
			if col, ok := s.mark(p, sg.field, sg.v); ok {
				swatch(col, 8).Style(style.NoShrink(true))
			}
			p.lab(ui.Text(sg.label)).Style(style.FontSize(textMeta), style.TextColor(p.ink), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
			chosen := func() bool { cd := s.cond(sg.field); return cd != nil && slices.Contains(cd.Values, sg.v) }
			ui.Show(chosen, func() {
				ui.Text("✓").Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.good))
			}, func() {
				count := func() string {
					if n := s.count(sg.field, sg.v); n > 0 {
						return strconv.Itoa(n)
					}
					return ""
				}
				ui.Text(count).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute))
			})
		}
	})
}

// actMenuRow styles a row of a popover's list: lit under the pointer, and
// while it is the combobox's highlighted option (Checked).
func (u *UI) actMenuRow(e ui.Element, p *pal) ui.Element {
	e.Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Padding(6, 8), style.Radius(p.r(radiusInner)), style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.hover)), style.Checked(style.Background(p.hover)))
	if u.act.phone {
		e.Style(style.MinHeight(48)) // a finger's row, in the phone's filter sheet
	}
	return e
}

// chevronRight is the mark of a row that leads on.
func chevronRight(col style.Color) {
	ui.Box().Style(style.Width(6), style.Height(9), style.NoShrink(true)).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		var path ui.Path
		path.MoveTo(r.X+1, r.Y+1).LineTo(r.X+r.W-1, r.Y+r.H/2).LineTo(r.X+1, r.Y+r.H-1).Cap(ui.RoundCap)
		pt.StrokePath(&path, 1.3, col)
	})
}

// actChip is field's condition: a press edits it, × takes it out.
func (u *UI) actChip(p *pal, s *actSrc, field string) {
	a := &u.act
	f := s.field(field)
	neg := func() bool { cd := s.cond(field); return cd != nil && cd.Neg }
	labels := func() []string {
		var out []string
		if cd := s.cond(field); cd != nil {
			for _, v := range cd.Values {
				out = append(out, s.optLabel(field, v))
			}
		}
		return out
	}
	shown := func() string {
		l := labels()
		return strings.Join(l[:min(len(l), 2)], "、")
	}
	more := func() string {
		if l := labels(); len(l) > 2 {
			return fmt.Sprintf(" +%d", len(l)-2)
		}
		return ""
	}
	open := func() bool { return a.pop.Get() && a.popPill.Get() && a.popField.Get() == field }
	chip := ui.Row().Key(s.key+"chip:"+field).Style(style.Align(style.Center), style.Radius(p.r(radiusInner)), style.Background(p.hair2), style.BorderWidth(1), style.BorderColor(p.hair), style.MaxWidth(360), style.Shrink(1), style.MinWidth(0),
		style.When(open, chosenBox(p)))
	chip.Children(func() {
		b := ui.ButtonBase().Key("edit").Style(style.Direction(style.Horizontal), style.Gap(5), style.Align(style.Center), style.Padding(2, 4, 2, 8), style.Shrink(1), style.MinWidth(0)).
			Label(func() string { return f.title() + " " + shown() }).OnClick(func() {
			if ui.Untrack(open) {
				a.pop.Set(false)
				return
			}
			a.popField.Set(field)
			a.popPill.Set(true)
			a.popQ.Set("")
			a.pop.Set(true)
		})
		b.Children(func() {
			p.word(f.title()).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
			op := func() string {
				if neg() {
					return i18n.T("不是", "is not")
				}
				return i18n.T("是", "is")
			}
			p.wordOf(op).Style(style.FontSize(textLabel), style.FontWeight(500), style.TextColor(p.mute), style.NoWrap(true),
				style.When(neg, style.FontWeight(600), style.TextColor(p.signal)))
			p.lab(ui.Text(shown)).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			ui.Show(func() bool { return more() != "" }, func() {
				ui.Text(more).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
			})
		})
		x := ui.ButtonBase().Key("x").Group().Style(style.Padding(0, 7, 0, 3), style.Height(style.Fill), style.Align(style.Center)).
			Label(i18n.T("去掉这个条件", "Remove this condition")).Tooltip(i18n.T("去掉这个条件", "Remove this condition")).
			OnClick(func() {
				s.setCond(field)
				if a.popField.Peek() == field {
					a.pop.Set(false)
				}
			})
		x.Children(func() {
			ui.Text("×").Style(style.FontSize(textBody), style.TextColor(p.mute))
		})
	})
	u.actPopover(p, s, chip, open)
}

// actAddButton is ＋ 筛选, and the popover it opens: the fields, then a
// field's values.
func (u *UI) actAddButton(p *pal, s *actSrc) {
	a := &u.act
	open := func() bool { return a.pop.Get() && !a.popPill.Get() }
	label := i18n.T("＋ 筛选", "＋ Filter")
	b := ui.ButtonBase().Key(s.key + "fadd").Label(label).Expanded(open).OnClick(func() {
		if ui.Untrack(open) {
			a.pop.Set(false)
			return
		}
		a.popField.Set("")
		a.popPill.Set(false)
		a.popQ.Set("")
		a.popNeg.Set(false)
		a.pop.Set(true)
	})
	ctlFrame(b, p, ctlQuiet, ctlChipH)
	b.Style(style.Radius(p.r(ctlR-1)), style.Padding(0, 9), style.When(open, style.Background(p.hair2)))
	b.Children(func() {
		ctlWord(p, label, p.ink2, 600).Style(style.FontSize(textMeta), ctlQuietWord(p), style.When(open, style.TextColor(p.ink)))
	})
	u.actPopover(p, s, b, open)
}

// actPopover is the filter's popover under anchor while open says so: the
// fields while none is chosen, else the chosen field's values to tick.
// Closing it (Escape, a press outside) closes the filter's popover.
func (u *UI) actPopover(p *pal, s *actSrc, anchor ui.Element, open func() bool) {
	a := &u.act
	shown := ui.NewSignal(false)
	ui.Watch(open, func(v, _ bool) { shown.Set(v) })
	ui.Watch(shown.Get, func(v, _ bool) {
		if !v && ui.Untrack(open) {
			a.pop.Set(false)
		}
	})
	ui.PopoverBase(anchor, shown, func(panel ui.Element) {
		popFrame(panel, p)
		panel.Key(s.key+"fpop").Style(style.Margin(6, 0, 0, 0), style.Padding(6), style.Width(290))
		ui.DynamicOn(a.popField.Get, func(field string) {
			if field == "" {
				u.actFieldList(p, s)
				return
			}
			u.actValueList(p, s, field)
		})
	})
}

func (u *UI) actFieldList(p *pal, s *actSrc) {
	a := &u.act
	ui.Column().Children(func() {
		for _, f := range s.fields {
			id := f.id
			hint := func() string {
				if cd := s.cond(id); cd != nil {
					return fmt.Sprintf(i18n.T("已选 %d 项", "%d chosen"), len(cd.Values))
				}
				return fmt.Sprintf(i18n.T("%d 个", "%d"), len(s.opts(id)))
			}
			row := u.actMenuRow(ui.ButtonBase().Key("field:"+id), p).OnClick(func() {
				a.popQ.Set("")
				a.popNeg.Set(false)
				if condIn(s.conds.Peek(), id) != nil {
					a.popPill.Set(true) // hang it from its chip
				}
				a.popField.Set(id)
			})
			row.Children(func() {
				p.word(f.title()).Style(style.FontSize(textBody), style.TextColor(p.ink), style.Grow(1))
				ui.Text(hint).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true))
				chevronRight(p.faint)
			})
		}
		ui.Text(s.example).
			Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Padding(8, 8, 4, 8), style.BorderColor(p.hair2), style.Margin(4, 0, 0, 0), ruleT(p))
	})
}

func (u *UI) actValueList(p *pal, s *actSrc, field string) {
	a := &u.act
	f := s.field(field)
	chosen := func() bool { return s.cond(field) != nil }
	opts := ui.NewMemoFunc(func() []actOpt {
		opts := s.opts(field)
		if s.busiest != nil && s.busiest(field) { // a long list of groups, most idle
			n := map[string]int{}
			for _, o := range opts {
				n[o.v] = s.count(field, o.v)
			}
			sort.SliceStable(opts, func(i, j int) bool { return n[opts[i].v] > n[opts[j].v] })
		}
		return opts
	}, slices.Equal)
	shown := ui.NewMemoFunc(func() []actOpt {
		q := strings.ToLower(strings.TrimSpace(a.popQ.Get()))
		var out []actOpt
		for _, o := range opts.Get() {
			if q == "" || strings.Contains(strings.ToLower(o.label), q) {
				out = append(out, o)
			}
		}
		return out
	}, slices.Equal)
	ui.Column().Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Padding(4, 6, 8, 6)).Children(func() {
			p.word(f.title()).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1))
			// 是 or 不是: the condition's, or the one about to be made's.
			neg := ui.NewSignal(0)
			ui.Watch(func() int {
				if cd := s.cond(field); cd != nil && cd.Neg || cd == nil && a.popNeg.Get() {
					return 1
				}
				return 0
			}, func(v, _ int) { neg.Set(v) })
			ui.Watch(neg.Get, func(v, _ int) {
				if condIn(s.conds.Peek(), field) != nil {
					s.setNeg(field, v == 1)
				} else {
					a.popNeg.Set(v == 1)
				}
			})
			actSeg(p, neg, []string{i18n.T("是", "is"), i18n.T("不是", "is not")})
		})
		ui.Show(func() bool { return len(opts.Get()) > 8 }, func() {
			search := fmt.Sprintf(i18n.T("搜索%s", "Search %s"), f.title())
			sf := ui.SearchField(a.popQ).Placeholder(search).Label(search)
			sf.Key(s.key + "popq").Style(style.Margin(0, 2, 6, 2))
			if focusUnasked() {
				sf.AutoFocus()
			}
		})
		ui.ScrollView().Key("vals").Style(style.MaxHeight(actSelectMaxHeight)).Children(func() {
			ui.For(shown, func(o actOpt) string { return o.v }, func(o actOpt) { u.actValueRow(p, s, field, o) })
			ui.Show(func() bool { return len(shown.Get()) == 0 }, func() {
				ui.Text(i18n.T("没有匹配的项", "Nothing matches")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Padding(10, 8))
			})
		})
		note := ""
		if s.note != nil {
			note = s.note(field)
		}
		ui.Show(func() bool { return note != "" || chosen() }, func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(8, 8, 2, 8), style.Margin(4, 0, 0, 0), style.BorderColor(p.hair2), ruleT(p)).Children(func() {
				ui.Text(note).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Grow(1), style.MinWidth(0))
				ui.Show(chosen, func() {
					link(p, i18n.T("清除", "Clear"), func() { s.setCond(field); a.pop.Set(false) })
				})
			})
		})
	})
}

// actValueRow is value o of field, ticked while the condition has it.
func (u *UI) actValueRow(p *pal, s *actSrc, field string, o actOpt) {
	a := &u.act
	on := func() bool { cd := s.cond(field); return cd != nil && slices.Contains(cd.Values, o.v) }
	row := u.actMenuRow(ui.ButtonBase().Key("val:"+o.v), p).Label(o.label).OnClick(func() { s.toggle(field, o.v, a.popNeg) })
	row.Children(func() {
		ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Radius(p.r(radiusTag)), style.BorderWidth(1), style.BorderColor(p.faint), style.Justify(style.Center), style.Align(style.Center),
			style.When(on, style.Background(p.ink), style.BorderWidth(0))).Children(func() {
			ui.Show(on, func() {
				ui.Text("✓").Style(style.FontSize(textLabel), style.FontWeight(600), style.TextColor(p.paper))
			})
		})
		if col, ok := s.mark(p, field, o.v); ok {
			swatch(col, 8).Style(style.NoShrink(true))
		}
		p.lab(ui.Text(o.label)).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"),
			style.When(on, style.TextColor(p.ink), style.FontWeight(600)))
		count := func() string {
			if n := s.count(field, o.v); n > 0 {
				return s.countFmt(n)
			}
			return "—"
		}
		ui.Text(count).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true))
	})
}

// ---- The result's title ----

// actLiveIDs are the active connections of the rows the filter keeps: what
// 断开 closes.
func (u *UI) actLiveIDs() []string {
	var live []string
	for _, cn := range u.actRows() {
		if cn.Status == "active" {
			live = append(live, cn.ID)
		}
	}
	return live
}

// actArmed says 断开 waits for its second click, armed for the filter as
// it is.
func (a *activityUI) actArmed() bool {
	armed := a.armed.Get()
	return armed != "" && armed == a.sig()
}

// arm makes 断开 wait for a second click, for actArmFor; disarmed, it
// takes one again.
func (a *activityUI) arm(on bool) {
	if a.disarm != nil {
		a.disarm()
		a.disarm = nil
	}
	if !on {
		a.armed.Set("")
		return
	}
	a.armed.Set(ui.Untrack(a.sig))
	a.disarm = ui.Current().After(actArmFor, func() { a.disarm = nil; a.armed.Set("") })
}

// actResultHead is what the filter keeps, in words, the 断开 of exactly
// that, and the status it is seen in, each status with its count.
func (u *UI) actResultHead(p *pal) {
	a := &u.act
	live := ui.NewMemoFunc(u.actLiveIDs, slices.Equal)
	n := func() int {
		if st := a.statusID(); len(a.conns.Get()) == 0 && (st == "active" || st == "all") {
			return u.tick.Get().Active // before the first fetch, taken over or not
		}
		return len(u.actRows())
	}
	word := func() string {
		w := map[string]string{"active": i18n.T("活跃", "active "), "closed": i18n.T("已关闭", "closed "), "failed": i18n.T("失败", "failed "), "blocked": i18n.T("已拦截", "blocked ")}[a.statusID()]
		return fmt.Sprintf(i18n.T("个%s连接", "%sconnections"), w)
	}
	// A memo, so that the five segments' labels count once.
	counts := ui.NewMemoFunc(u.actCounts, nil)
	ui.Row().Style(style.Gap(14), style.Padding(0, 0, 10, 0), style.Align(style.Center), actUnder(a.filtered)).Children(func() {
		what := ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Grow(1), style.MinWidth(0))
		if a.phone {
			what.Style(style.Wrap(true), style.GapY(6), style.MinHeight(28))
		}
		what.Children(func() {
			actCount(p, a.filtered, n, word)
			if !a.phone {
				// The order would have changed: say why it hasn't, so a
				// held table doesn't read as a sort that stopped working.
				ui.Show(u.actOrderHeld, func() {
					ui.Text(i18n.T("顺序暂不更新", "Order held")).Key("order-held").
						Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true)).
						Tooltip(i18n.T("数字照常更新。指针离开列表、展开的连接收起后，按当前排序重新排列。", "Numbers keep updating. Rows re-sort once the pointer leaves the list and no connection is open."))
				})
			}
			ui.Show(func() bool { return len(live.Get()) > 0 || a.actArmed() }, func() {
				// Made again as it arms and disarms: its kind changes.
				ui.DynamicOn(a.actArmed, func(armed bool) {
					label := func() string {
						n := len(live.Get())
						switch {
						case armed:
							return fmt.Sprintf(i18n.T("确认断开 %d 个？", "Close %d? Click again"), n)
						case a.statusID() == "all":
							return fmt.Sprintf(i18n.T("断开其中 %d 个活跃", "Close the %d active"), n)
						case a.filtered():
							return fmt.Sprintf(i18n.T("断开这 %d 个", "Close these %d"), n)
						}
						return i18n.T("全部断开", "Close all")
					}
					kind := ctlDanger
					if armed {
						kind = ctlDangerArmed
					}
					b := ui.ButtonBase().Key("closeall").Label(label)
					col := ctlFrame(b, p, kind, ctlS)
					b.OnClick(func() {
						if armed {
							a.arm(false)
							a.close(u, live.Peek())
							return
						}
						a.arm(true)
					}).Children(func() { ctlWord(p, label, col, 500) })
				})
			})
			ui.Show(a.filtered, func() { actClearFilter(p, "clear", a.clearFilter) })
		})
		if a.phone {
			// The status is in the filter sheet; the order the rows are in
			// shows at the line's end, as a table's head shows it.
			u.actPhoneSortMark(p)
			return
		}
		actSeg(p, a.status, func() []string { return actStatusLabels(counts.Get()) }).Key("status").Style(style.NoShrink(true))
	})
}

// actStatusLabels are the status control's labels, each with its count.
func actStatusLabels(counts map[string]int) []string {
	return []string{
		fmt.Sprintf(i18n.T("活跃 %d", "Active %d"), counts["active"]), fmt.Sprintf(i18n.T("已关闭 %d", "Closed %d"), counts["closed"]),
		fmt.Sprintf(i18n.T("失败 %d", "Failed %d"), counts["failed"]), fmt.Sprintf(i18n.T("已拦截 %d", "Blocked %d"), counts["blocked"]),
		fmt.Sprintf(i18n.T("全部 %d", "All %d"), counts["all"])}
}

// actCounts are the connections the filter keeps in each status, and in
// all: the status control's numbers.
func (u *UI) actCounts() map[string]int {
	a := &u.act
	devs := u.actDevNames()
	q, conds := a.q.Get(), a.conds.Get()
	m := map[string]int{}
	for _, c := range a.conns.Get() {
		if condsMatch(conds, c, devs) && u.actMatch(c, q, devs) {
			m[c.Status]++
			m["all"]++
		}
	}
	return m
}
