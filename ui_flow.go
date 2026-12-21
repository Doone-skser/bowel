package main

// The way traffic goes, as a line from stop to stop: the app, its route
// group, the node it leaves by and where it was going. Each fact about a
// connection stands under the stop it is about, so that nothing has to be
// looked up in a list of names and values. A connection's detail and a log
// line's are made of it; across on a desktop, down on a phone.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// flowStop is one stop.
type flowStop struct {
	label string      // what it is: 应用, 路由组, 出口, 目标
	mark  func()      // its mark on the line, flowMark wide
	name  func()      // what it is called, flowName
	notes func()      // what is known of it, each a flowNote; nil for nothing
	leg   style.Color // the line on to the next stop
	cut   bool        // it got no further than this
}

// flowMark is the size of a stop's mark.
const flowMark = 10

// flowDot is a stop's mark that has no color of its own, as the map's: a
// disc where the traffic starts, a ring where it passes and ends.
func flowDot(p *pal, full bool) func() {
	return func() {
		e := ui.Box().Style(style.Width(flowMark), style.Height(flowMark), style.Radius(radiusPill), style.NoShrink(true), style.BorderWidth(2), style.BorderColor(p.ink))
		if full {
			e.Style(style.Background(p.ink))
		}
	}
}

// flowName is a stop's name, whole under the pointer.
func flowName(p *pal, s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(s).Selectable()
}

// flowNote is a line about a stop.
func flowNote(p *pal, s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.FontFeatures("tnum"), style.TextColor(p.mute), style.MinWidth(0)).Selectable()
}

// flow draws stops, down when it is a phone's.
func flow(p *pal, down bool, stops []flowStop) {
	words := func(s flowStop) {
		ui.Text(s.label).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true))
		ui.Row().Style(style.Gap(space2), style.Align(style.Center), style.MinWidth(0)).Children(s.name)
		if s.notes != nil {
			s.notes()
		}
	}
	cutMark := func() {
		ui.Text("×").Style(style.FontSize(textBody), style.FontWeight(600), style.LineHeight(1), style.TextColor(p.signal))
	}
	if down {
		ui.Column().Key("flow").Children(func() {
			for i, s := range stops {
				last := i == len(stops)-1
				ui.Row().Style(style.Gap(space3), style.Align(style.Stretch)).Children(func() {
					ui.Column().Style(style.Width(flowMark), style.NoShrink(true), style.Align(style.Center), style.Gap(space1), style.Padding(3, 0, 0, 0)).Children(func() {
						s.mark()
						if last {
							return
						}
						leg := ui.Box().Style(style.Width(2), style.Grow(1), style.Radius(radiusPill), style.Background(s.leg))
						if s.cut {
							leg.Style(style.Background(p.signal))
							cutMark()
						}
					})
					b := ui.Column().Style(style.Gap(3), style.Grow(1), style.Basis(0), style.MinWidth(0))
					if !last {
						b.Style(style.Padding(0, 0, space4, 0))
					}
					b.Children(func() { words(s) })
				})
			}
		})
		return
	}
	ui.Row().Key("flow").Style(style.Align(style.Start)).Children(func() {
		for i, s := range stops {
			last := i == len(stops)-1
			ui.Column().Style(style.Gap(space2), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				ui.Row().Style(style.Height(flowMark), style.Gap(6), style.Align(style.Center), style.Padding(0, 6, 0, 0)).Children(func() {
					s.mark()
					if last {
						return
					}
					col := s.leg
					if s.cut {
						col = p.signal
					}
					leg := func() {
						ui.Box().Style(style.Height(2), style.Grow(1), style.Radius(radiusPill), style.Background(col))
					}
					leg()
					if s.cut { // the line stops halfway
						cutMark()
						ui.Box().Style(style.Grow(1))
					}
				})
				ui.Column().Style(style.Gap(3), style.Padding(0, space4, 0, 0), style.MinWidth(0)).Children(func() { words(s) })
			})
		}
	})
}

// ruleWords is a rule of the core's, kind and what it matches, as why it
// took a connection.
func ruleWords(kind, payload string) string {
	say := ""
	switch strings.ReplaceAll(strings.ToUpper(kind), "-", "") {
	case "MATCH":
		return i18n.T("其他规则都没有命中", "No other rule matched")
	case "DOMAIN":
		say = i18n.T("域名是 %s", "Domain is %s")
	case "DOMAINSUFFIX":
		say = i18n.T("%s 和它的子域名", "%s and its subdomains")
	case "DOMAINKEYWORD":
		say = i18n.T("域名里有 %s", "Domain contains %s")
	case "GEOSITE":
		say = i18n.T("域名在 %s 分类里", "Domain is in category %s")
	case "GEOIP":
		say = i18n.T("IP 在 %s", "IP is in %s")
	case "IPCIDR", "IPCIDR6":
		say = i18n.T("IP 属于 %s", "IP is within %s")
	case "PROCESSNAME":
		say = i18n.T("应用是 %s", "App is %s")
	case "RULESET":
		say = i18n.T("在规则集 %s 里", "In rule set %s")
	}
	if say == "" || payload == "" {
		return strings.TrimSuffix(kind+","+payload, ",")
	}
	return fmt.Sprintf(say, payload)
}

// failWords is an error of the core's as what happened; "" for one there
// are no plainer words for.
func failWords(e string) string {
	e = strings.ToLower(e)
	for _, w := range []struct{ has, zh, en string }{
		{"i/o timeout", "超时，没有收到回应", "Timed out with no answer"},
		{"deadline exceeded", "超时，没有收到回应", "Timed out with no answer"},
		{"connection refused", "连接被拒绝", "Connection refused"},
		{"connection reset", "连接被中断", "Connection reset"},
		{"no such host", "找不到这个域名", "Domain not found"},
		{"couldn't find ip", "找不到这个域名", "Domain not found"},
		{"network is unreachable", "网络不通", "Network unreachable"},
		{"no route to host", "网络不通", "Network unreachable"},
	} {
		if strings.Contains(e, w.has) {
			return i18n.T(w.zh, w.en)
		}
	}
	return ""
}

// flowFail is why it got no further: what happened, what that points to
// (hint, "" for nothing), and, unless they show elsewhere, the core's own
// words.
func flowFail(p *pal, err, hint string, words bool) {
	say := failWords(err)
	if say == "" {
		say = i18n.T("连接失败", "Connection failed")
	}
	ui.Column().Key("fail").Style(style.Gap(space1), style.Padding(space3), style.Radius(p.r(radiusBox)), style.Background(p.signal.Alpha(.06))).Children(func() {
		ui.Row().Style(style.Wrap(true), style.GapX(space2), style.GapY(2), style.Align(style.Baseline)).Children(func() {
			ui.Text(say).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.signal))
			if hint != "" {
				ui.Text(hint).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Shrink(1), style.MinWidth(0))
			}
		})
		if words && err != "" {
			ui.Text(err).Style(style.Font(actMono), style.FontSize(textMeta), style.LineHeight(leadCode), style.TextColor(p.mute)).Selectable()
		}
	})
}

// flowRefused is why a connection was refused, as flowFail has why one
// failed.
func flowRefused(p *pal, why string) {
	ui.Column().Key("refused").Style(style.Padding(space3), style.Radius(p.r(radiusBox)), style.Background(p.warn.Alpha(.08))).Children(func() {
		ui.Text(whySay(why)).Style(style.FontSize(textBody), style.TextColor(p.ink2))
	})
}

// connHint is what the other connections through cn's node, and its last
// test, say of where the fault is.
func connHint(conns []Conn, nodes []NodeView, cn Conn) string {
	if cn.Node == "" {
		return ""
	}
	for _, n := range nodes {
		if (n.Display == cn.Node || n.Name == cn.Node) && n.Tested && n.Delay <= 0 {
			return i18n.T("这个节点最近一次测速也没有通过，可以换一个节点。", "This node failed its last test too. Try another node.")
		}
	}
	good, bad := 0, 0
	for _, c := range conns {
		switch {
		case c.Node != cn.Node || c.ID == cn.ID:
		case c.Status == "failed":
			bad++
		case c.Status != "blocked" && c.Down > 0:
			good++
		}
	}
	switch {
	case good > 0:
		return fmt.Sprintf(i18n.T("同一节点的其他 %d 个连接正常，问题可能在目标这边。", "%d other connections through this node work, so the target may be at fault."), good)
	case bad > 0:
		return fmt.Sprintf(i18n.T("同一节点还有 %d 个连接失败，可以换一个节点。", "%d other connections through this node failed too. Try another node."), bad)
	}
	return ""
}

// appBundle is the application a process is of, as the Finder has it, or
// the process.
func appBundle(proc string) string {
	if i := strings.Index(proc, ".app/"); i >= 0 {
		return proc[:i+len(".app")]
	}
	return proc
}

// connFlow is the way cn went. dev names the device it came from, "" for
// this one. seen runs after something in it opens another page.
func (u *UI) connFlow(p *pal, cn Conn, dev string, down bool, seen func()) {
	rname := ui.Untrack(func() string { return u.actRouteName(cn) })
	col := p.routeColor(cn.Route)
	app := flowStop{label: i18n.T("应用", "App"), mark: flowDot(p, true), leg: p.faint}
	app.name = func() { flowName(p, cn.App) }
	if dev != "" {
		app.label = i18n.T("来源", "Source")
		app.name = func() { flowName(p, dev) }
	}
	app.notes = func() {
		switch {
		case dev != "":
			flowNote(p, cn.Source)
		case cn.Process != "" && down:
			flowNote(p, cn.Process)
		case cn.Process != "":
			flowNote(p, appBundle(cn.Process)).Style(style.SingleLine(true)).Tooltip(cn.Process)
		}
		if !cn.Start.IsZero() {
			at := cn.Start.Format("15:04:05")
			if !cn.End.IsZero() {
				at += " – " + cn.End.Format("15:04:05")
			}
			flowNote(p, at)
		}
	}

	group := flowStop{label: i18n.T("路由组", "Route group"), leg: col, cut: cn.Status == "blocked",
		mark: func() { swatch(col, flowMark).Style(style.NoShrink(true)) },
		name: func() { flowName(p, rname) }}
	group.notes = func() {
		flowNote(p, ruleWords(cn.Rule, cn.Payload)).Tooltip(strings.TrimSuffix(cn.Rule+","+cn.Payload, ","))
		// Whose the rule is and where it lives, as the rules are now: the
		// detail of a connection that has ended stays open over rules taken
		// out and moved.
		type ruleAt struct {
			mine       bool
			group, svc string
			ok         bool
		}
		ui.DynamicOn(func() ruleAt {
			u.shownSettings() // what ruleOf and ruleHome read once
			u.imported()
			_, mine := u.ruleOf(cn)
			group, svc, ok := u.ruleHome(cn)
			return ruleAt{mine, group, svc, ok}
		}, func(r ruleAt) {
			if !r.mine && !r.ok {
				return
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if r.mine {
					mineTag(p)
				}
				if r.ok {
					link(p, i18n.T("查看规则", "See the rule"), func() { u.openRoutes(r.group, r.svc); seen() }).Key("see-rule")
				}
			})
		})
	}
	stops := []flowStop{app, group}

	if cn.Status != "blocked" {
		node := func() (NodeView, bool) {
			for _, n := range u.snap.Get().Nodes {
				if cn.Node != "" && (n.Display == cn.Node || n.Name == cn.Node) {
					return n, true
				}
			}
			return NodeView{}, false
		}
		var n NodeView
		known := ui.Untrack(func() (ok bool) { n, ok = node(); return })
		exit := flowStop{label: i18n.T("出口", "Exit"), mark: flowDot(p, false), leg: col, cut: cn.Status == "failed"}
		exit.name = func() {
			if !known {
				flowName(p, actNode(cn))
				return
			}
			flagBadge(p, nodeFlag(n), 12)
			flowName(p, cn.Node)
			ui.Text(func() string {
				if n, _ := node(); n.Tested {
					return fmtDelay(n)
				}
				return ""
			}).Style(style.FontSize(textMeta), style.FontWeight(500), style.FontFeatures("tnum"), style.NoWrap(true), style.NoShrink(true),
				style.TextColor(func() style.Color { n, _ := node(); return delayColor(p, n.Delay, n.Tested) }))
		}
		exit.notes = func() {
			if known || cn.Node == "" {
				if net := exitNet(n.Where); net != "" {
					flowNote(p, placeName(n)+" · "+n.Type)
					flowNote(p, net)
				} else {
					flowNote(p, connExit(ui.Untrack(u.snap.Get).Nodes, cn))
				}
			}
			// The groups the group went through to the node.
			var via []string
			for i, s := range cn.Chain {
				if i < len(cn.Chain)-1 && s != rname && s != cn.Node && s != "默认" {
					via = append(via, s)
				}
			}
			if len(via) > 0 {
				flowNote(p, fmt.Sprintf(i18n.T("经过 %s", "Through %s"), strings.Join(via, " → ")))
			}
		}
		stops = append(stops, exit)
	}

	to := flowStop{label: i18n.T("目标", "Target"), mark: flowDot(p, false), name: func() { flowName(p, actHost(cn)) }}
	to.notes = func() {
		net := fmt.Sprintf("%s %d", strings.ToUpper(cn.Network), cn.Port)
		if cn.IP != "" && cn.IP != actHost(cn) {
			net = cn.IP + " · " + net
		}
		flowNote(p, net)
		if down { // a phone has no row above it that says so
			flowNote(p, fmt.Sprintf("↓ %s · ↑ %s", fmtBytes(cn.Down), fmtBytes(cn.Up)))
		}
	}
	flow(p, down, append(stops, to))
}
