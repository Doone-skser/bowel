package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// logFacts are what a line of the core's log says, taken apart: who went
// where, and what came of it. A line of another form is all in Rest.
type logFacts struct {
	Kind          string // TCP, UDP, DNS, or actLogOther
	App, Source   string // who: the process, and the client's address
	To, Port      string // where
	Rule, Payload string
	Group, Node   string // the way out; Group alone where there is no node
	Err           string // why it failed
	Rest          string // the line's own words, its [TCP] taken off
}

// The core's lines about a connection:
//
//	[TCP] 127.0.0.1:50567(curl) --> x.example:80 match DomainSuffix(example.com) using AI 服务[洛杉矶 VPS]
//	[TCP] dial AI 服务 (match Domain/x.example) 127.0.0.1:62508(curl) --> x.example:80 error: i/o timeout
//	[DNS] x.example --> [104.18.32.47] A from https://1.1.1.1/dns-query
//
// Group names have spaces and process names parentheses, hence the lazy
// groups between fixed words (internal/monitor's dialFailRe).
var (
	logWentRe = regexp.MustCompile(`^(.+?) --> (\S+) match ([^\s()]+)(?:\((.*)\))? using (.+)$`)
	logDialRe = regexp.MustCompile(`^dial (.+?) (?:\(match ([^/()]*)/(.*?)\) )?(\[[^\]]*\]:\d+\S*|[^\s()]+(?:\(.*?\))?) --> (\S+) error: (.*)$`)
	logFailRe = regexp.MustCompile(`^(.+?) --> (\S+) (.+)$`)
	logDNSRe  = regexp.MustCompile(`^(?:cache hit )?(\S+) --> (.+)$`)
	logSrcRe  = regexp.MustCompile(`^(\[[^\]]*\]:\d+|[\d.]+:\d+)(?:\((.*)\))?$`)
)

// parseLog takes a line of the log apart.
func parseLog(text string) logFacts {
	f := logFacts{Kind: actLogKind(text)}
	body := strings.TrimSpace(text)
	if f.Kind != actLogOther {
		body = strings.TrimSpace(body[strings.IndexByte(body, ']')+1:])
	}
	f.Rest = body
	who := func(s string) {
		g := logSrcRe.FindStringSubmatch(s)
		if g == nil {
			f.App = s
			return
		}
		f.Source, f.App = g[1], g[2]
		// "curl, uid=501", or only "uid=501".
		if i := strings.LastIndex(f.App, "uid="); i >= 0 {
			f.App = strings.TrimSuffix(strings.TrimSpace(f.App[:i]), ",")
		}
	}
	to := func(s string) {
		f.To = s
		if i := strings.LastIndexByte(s, ':'); i > 0 {
			f.To, f.Port = strings.Trim(s[:i], "[]"), s[i+1:]
		}
	}
	switch f.Kind {
	case "TCP", "UDP":
		if g := logDialRe.FindStringSubmatch(body); g != nil {
			f.Group, f.Rule, f.Payload, f.Err = g[1], g[2], g[3], g[6]
			who(g[4])
			to(g[5])
		} else if g := logWentRe.FindStringSubmatch(body); g != nil {
			who(g[1])
			to(g[2])
			f.Rule, f.Payload, f.Group = g[3], g[4], g[5]
			if i := strings.IndexByte(f.Group, '['); i > 0 && strings.HasSuffix(f.Group, "]") {
				f.Group, f.Node = f.Group[:i], f.Group[i+1:len(f.Group)-1]
			}
		} else if g := logFailRe.FindStringSubmatch(body); g != nil {
			who(g[1])
			to(g[2])
			f.Err = g[3]
		}
	case "DNS":
		if g := logDNSRe.FindStringSubmatch(body); g != nil {
			f.To, f.Node = g[1], g[2]
		}
	}
	return f
}

// logRow is a line of the list: one line of the log, or the last of N in a
// row that say the same.
type logRow struct {
	LogLine
	N     int
	First int64 // the first one's Seq, which the row keeps as more come
}

// logSame is what makes two lines the same: all they say but the client's
// port, which is another one each time.
func logSame(l LogLine) string {
	f := parseLog(l.Text)
	if f.To == "" {
		return l.Level + "\x00" + l.Text
	}
	f.Source, f.Rest = "", ""
	return fmt.Sprintf("%s\x00%+v", l.Level, f)
}

// foldLogs puts lines in a row that say the same on one row.
func foldLogs(lines []LogLine) []logRow {
	out := make([]logRow, 0, len(lines))
	last := ""
	for _, l := range lines {
		same := logSame(l)
		if n := len(out); n > 0 && same == last {
			out[n-1].LogLine = l
			out[n-1].N++
			continue
		}
		out = append(out, logRow{LogLine: l, N: 1, First: l.Seq})
		last = same
	}
	return out
}

// logRoute is the route group the core calls name, "" for another outbound.
func (u *UI) logRoute(name string) (rid, title string) {
	switch name {
	case "DIRECT":
		return "direct", i18n.T("直连", "Direct")
	case "REJECT", "REJECT-DROP":
		return "reject", i18n.T("已拦截", "Blocked")
	case "默认":
		return routes.Default, u.snap.Get().route(routes.Default).Name
	}
	for _, r := range u.snap.Get().Routes {
		if r.Name == name {
			return r.ID, r.Name
		}
	}
	return "", name
}

// logWay is logRoute for line l, and for a connection refused the group it
// was refused for, and why.
func (u *UI) logWay(l LogLine, f logFacts) (rid, title string) {
	word := whyWord(l.Why)
	if word == "" {
		return u.logRoute(f.Group)
	}
	if r := u.route(l.Route); r.ID != "" {
		return r.ID, r.Name + " · " + word
	}
	return "reject", i18n.T("已拦截", "Blocked") + " · " + word
}

// The log's columns: when, how bad, what kind, who went where, and what
// came of it. The last two share the width.
const (
	logTimeW  = 62
	logLevelW = 38
	logKindW  = 34
	logToGrow = 1.5
)

// logHead names the log's columns.
func logHead(p *pal) {
	tableHeadRule(ui.Row().Key("log-head").Style(style.Gap(space3), style.Margin(0, paneX), style.Padding(tableHeadTop, actPadX, tableHeadBottom, actPadX), style.Align(style.Center)), p).Children(func() {
		tableHeadText(p, i18n.T("时间", "Time"), p.mute).Style(style.Width(logTimeW), style.NoShrink(true))
		tableHeadText(p, i18n.T("级别", "Level"), p.mute).Style(style.Width(logLevelW), style.NoShrink(true))
		tableHeadText(p, i18n.T("类型", "Kind"), p.mute).Style(style.Width(logKindW), style.NoShrink(true))
		tableHeadText(p, i18n.T("内容", "What"), p.mute).Style(style.Grow(logToGrow), style.Basis(0), style.MinWidth(0))
		tableHeadText(p, i18n.T("结果", "Result"), p.mute).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
	})
}

// logCells are a line's cells. Only what is wrong is in color: the level,
// and why it failed; the words around them stay as they are.
func (u *UI) logCells(p *pal, l LogLine, n int) {
	tag, _ := actLogColors(p, l.Level)
	level := actLevel(l.Level)
	ink, ink2 := p.ink, p.ink2
	if level == "debug" {
		ink, ink2 = p.mute, p.mute
	}
	f := parseLog(l.Text)
	ui.Text(l.Time.Format("15:04:05")).Style(style.Font(actMono), style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(logTimeW), style.NoShrink(true), style.NoWrap(true))
	ui.Text(actLogTag(l.Level)).Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackLabel), style.TextColor(tag), style.Width(logLevelW), style.NoShrink(true), style.NoWrap(true))
	kind := f.Kind
	if kind == actLogOther {
		kind = ""
	}
	ui.Text(kind).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Width(logKindW), style.NoShrink(true), style.NoWrap(true))
	times := func() {
		if n > 1 {
			ui.Textf("×%d", n).Style(style.FontSize(textLabel), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.Padding(0, 5), style.Radius(p.r(radiusTag)), style.Background(p.hair2), style.NoShrink(true), style.NoWrap(true)).
				Tooltip(fmt.Sprintf(i18n.T("连续 %d 次，时间是最后一次的", "%d times in a row; the time is the last one's"), n))
		}
	}
	if f.To == "" { // in the core's or bowel's own words
		ui.Row().Style(style.Gap(space2), style.Align(style.Center), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			cellClip(ui.Text(f.Rest).Style(style.FontSize(textMeta), style.TextColor(ink), style.Shrink(1), style.MinWidth(0)), f.Rest)
			times()
		})
		return
	}
	who := f.App
	if who == "" {
		who = f.Source
	}
	port := ""
	if f.Port != "" {
		port = ":" + f.Port
	}
	ui.Row().Style(style.Gap(space2), style.Align(style.Center), style.Grow(logToGrow), style.Basis(0), style.MinWidth(0)).Children(func() {
		whole := f.To + port
		if who != "" {
			whole = who + " → " + whole
		}
		cellClip(ui.RichText(func() {
			if who != "" {
				ui.Text(who).Style(style.FontSize(textMeta), style.TextColor(ink2))
				ui.Text("  →  ").Style(style.FontSize(textMeta), style.TextColor(p.faint))
			}
			ui.Text(f.To).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(ink))
			ui.Text(port).Style(style.FontSize(textLabel), style.TextColor(p.mute))
		}), whole).Style(style.Shrink(1), style.MinWidth(0))
		times()
	})
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
		if f.Kind == "DNS" {
			cellClip(ui.Text(f.Node).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Shrink(1), style.MinWidth(0)), f.Node)
			return
		}
		type way struct{ rid, title string }
		ui.DynamicOn(func() way { r, t := u.logWay(l, f); return way{r, t} }, func(w way) {
			if w.title != "" {
				if w.rid != "" {
					swatch(p.routeColor(w.rid), 8).Style(style.NoShrink(true))
				}
				s := w.title
				if f.Node != "" && l.Why == "" {
					s += " · " + f.Node
				}
				e := cellClip(ui.Text(s).Style(style.FontSize(textMeta), style.TextColor(ink2), style.MinWidth(0)), s)
				if f.Err == "" {
					e.Style(style.Shrink(1))
				} else {
					e.Style(style.NoShrink(true))
				}
			}
			if f.Err != "" {
				cellClip(ui.Text(actShortErr(f.Err)).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.Shrink(1), style.MinWidth(0)), f.Err)
			}
		})
	})
}

// actLogLine is a line of the log in another list: under a connection.
func (u *UI) actLogLine(p *pal, l LogLine) {
	tableRowRule(ui.Row().Key(l.Seq).Style(style.Gap(space3), style.Padding(6, 0), style.Align(style.Center)), p).Children(func() { u.logCells(p, l, 1) })
}

// logRowView is a row of the log, and what it opens into.
func (u *UI) logRowView(p *pal, r logRow) {
	a := &u.act
	isOpen := func() bool { return a.logOpen.Get() == r.First }
	ui.Column().Key(r.First).Children(func() {
		ui.DynamicOn(isOpen, func(open bool) {
			row := tableRowRule(ui.ButtonBase().Key("row").Style(style.Direction(style.Horizontal), style.Gap(space3), style.Padding(tableRowY, actPadX), style.Align(style.Center)), p).
				Label(actLogTag(r.Level) + " " + r.Text)
			tableRowOpen(row, p, open)
			row.OnClick(func() {
				if a.logOpen.Peek() == r.First {
					a.logOpen.Set(0)
				} else {
					a.logOpen.Set(r.First)
				}
			}).Children(func() { u.logCells(p, r.LogLine, r.N) })
		})
		ui.Show(isOpen, func() { u.logDetail(p, r) })
	})
}

// logFlow is the way of the connection the line is about, as a
// connection's detail has it (connFlow), from what the line says.
func (u *UI) logFlow(p *pal, l LogLine, f logFacts) {
	stops := []flowStop{{label: i18n.T("应用", "App"), mark: flowDot(p, true), leg: p.faint,
		name: func() { flowName(p, f.App) }, notes: func() { flowNote(p, f.Source) }}}
	if f.Group != "" {
		rid, title := f.Group, f.Group
		ui.Untrack(func() bool { rid, title = u.logWay(l, f); return true })
		col := p.routeColor(rid)
		stops = append(stops, flowStop{label: i18n.T("路由组", "Route group"), leg: col, cut: l.Why != "" || f.Err != "" && f.Node == "",
			mark: func() { swatch(col, flowMark).Style(style.NoShrink(true)) },
			name: func() { flowName(p, title) },
			notes: func() {
				if f.Rule != "" {
					flowNote(p, ruleWords(core.OwnRule(l.Why, f.Rule, f.Payload)))
				}
			}})
		if f.Node != "" && l.Why == "" {
			stops = append(stops, flowStop{label: i18n.T("出口", "Exit"), mark: flowDot(p, false), leg: col, cut: f.Err != "", name: func() { flowName(p, f.Node) }})
		}
	}
	flow(p, false, append(stops, flowStop{label: i18n.T("目标", "Target"), mark: flowDot(p, false),
		name: func() { flowName(p, f.To) }, notes: func() { flowNote(p, strings.TrimSpace(f.Kind+" "+f.Port)) }}))
}

// logDetail is a line whole, as the core wrote it, what it says by name,
// and where to go on from it.
func (u *UI) logDetail(p *pal, r logRow) {
	c := ui.Current()
	a := &u.act
	f := parseLog(r.Text)
	rowDetail(p, "detail", func() {
		if f.App != "" && f.To != "" && f.Group+f.Err != "" {
			u.logFlow(p, r.LogLine, f)
		}
		if failWords(f.Err) != "" { // the line itself is under it
			flowFail(p, f.Err, "", false)
		}
		if r.Why != "" {
			flowRefused(p, r.Why)
		}
		factCode(p, r.Text)
		detailActions(func() {
			if f.To != "" && slices.ContainsFunc(ui.Untrack(a.conns.Get), func(cn Conn) bool { return cn.Host == f.To || cn.IP == f.To }) {
				btn(p, i18n.T("查看连接", "See its connections")).Key("conns").OnClick(func() { a.showConnsOf("host", f.To) })
			}
			if f.To != "" {
				btn(p, i18n.T("只看这个目标", "Only this target")).Key("only-host").OnClick(func() { a.logQ.Set(f.To) })
			}
			btn(p, i18n.T("复制这一行", "Copy the line")).Key("copy").OnClick(func() {
				c.Clipboard().SetText(r.Text)
				u.toasts.Update(func(m []string) []string { return append(m, i18n.T("已复制", "Copied")) })
			})
		})
	})
}
