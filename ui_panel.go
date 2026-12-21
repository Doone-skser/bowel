package main

// The menu bar panel (L0 of docs/product-ia.md, "看一眼、改一下"): a flyout
// hanging from the tray icon. It reads the same u.snap and u.tick as the
// window, and follows them as they change; tray.go opens and closes it.
// Nothing in it moves: it opens, changes and closes at once.
//
//	● 正常 · 全局模式               [接管]
//	  (the issue line and its action)
//	↓ 1.31 MB/s  ↑ 60 KB/s     今日 2.4 GB
//	节点
//	✓ 自动   最快 + 故障转移
//	  🇭🇰 香港 03 IPLC     当前  41 ms
//	  …the fastest nodes
//	  全部节点…                  42 个
//	模式                   规则 全局 直连
//	打开 bowel                         ⌘O
//	退出 bowel                         ⌘Q

import (
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// panelUI is the panel's state. The flyout is set and cleared on the main
// thread and read from the goroutines that redraw it.
type panelUI struct {
	win atomic.Pointer[mygo.Window] // the open flyout, nil when closed
}

const (
	panelWidth = 320
	panelNodes = 8 // the fastest nodes the panel lists
)

// panelRedraw repaints the open panel. Safe from any goroutine. What the
// panel shows follows u.snap and u.tick by itself; tray.go asks for a
// repaint after the window's Update that changed them.
func (u *UI) panelRedraw() {
	if fl := u.panel.win.Load(); fl != nil {
		fl.Invalidate()
	}
}

func (u *UI) panelClose() {
	if fl := u.panel.win.Load(); fl != nil {
		fl.Close()
	}
}

// panelShow closes the panel and brings the window up, changing what it
// shows first.
func (u *UI) panelShow(apply func()) {
	u.panelClose()
	if u.app == nil {
		return
	}
	if u.win != nil && apply != nil {
		u.win.Update(apply)
	}
	u.app.showWindow()
}

func (u *UI) panelView() {
	c := ui.Current()
	u.watch("panel")
	c.DisableAnimations() // switches and hovers land at once
	ui.Shortcut(ui.Cmd, ui.KeyO, func() { u.panelShow(nil) })
	ui.Shortcut(ui.Cmd, ui.KeyQ, u.askQuit)
	c.Root().Style(style.Background(style.Transparent))
	ui.DynamicOn(func() setLook { return u.setLookIn(c.Theme) }, func(lk setLook) {
		lk.use()
		applyTheme(lk.large)
		p := palette()
		// The flyout's CornerRadius cuts it and its Shadow outlines it: no border here.
		ui.Column().Style(style.Width(panelWidth), style.Radius(p.r(radiusPanel)), style.Background(p.paper), style.Padding(0, 0, 6, 0)).Children(func() {
			u.panelHead(p)
			u.panelIssue(p)
			u.panelUpdate(p)
			u.panelSpeed(p)
			panelRule(p)
			u.panelNodes(p)
			panelRule(p)
			u.panelMode(p)
			panelRule(p)
			u.panelCopyProxy(p)
			panelCmd(p, "open", i18n.T("打开 Bowel", "Open Bowel"), shortcutLabel("O")).OnClick(func() { u.panelShow(nil) })
			panelCmd(p, "quit", i18n.T("退出 Bowel", "Quit Bowel"), shortcutLabel("Q")).OnClick(u.askQuit)
		})
	})
}

// panelHead: the state, the mode when it is not the usual one, and the
// one switch.
func (u *UI) panelHead(p *pal) {
	ui.Row().Style(style.Padding(14, 16, 12, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(8), style.Height(8), style.Radius(p.r(radiusTag)), style.Background(func() style.Color { return u.stateColor(p) }))
		word := func() string {
			s := u.snap.Get()
			if !s.Takeover.On {
				return stateName(StateOff)
			}
			return stateWord(s.State, s.Issue)
		}
		// While the switch applies, and while the core it started comes up,
		// the word shimmers.
		starting := func() bool {
			s := u.snap.Get()
			return u.pending("takeover") || (s.Takeover.On && s.Core.State == "starting")
		}
		ui.DynamicOn(starting, func(busy bool) {
			shimmer(disp(ui.Text(word), p).Style(style.FontSize(textTitle), style.FontWeight(600), style.LetterSpacing(trackBig), style.TextColor(p.ink)), busy, p)
		})
		mode := func() string { return u.snap.Get().Mode }
		ui.Show(func() bool { return u.snap.Get().Takeover.On && mode() != "rule" }, func() {
			ui.Text(func() string { return "· " + panelModeName(mode()) }).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(p.mute))
		})
		ui.Spacer()
		// The hero's switch: turned and refused, it goes back to what holds.
		u.takeoverSwitch(p, bigToggle).Key("takeover")
	})
}

// panelIssue is the news line, with its action.
func (u *UI) panelIssue(p *pal) {
	issue := func() Issue {
		s := u.snap.Get()
		if s.Issue == nil || !s.Takeover.On {
			return Issue{}
		}
		return *s.Issue
	}
	ui.DynamicOn(issue, func(is Issue) {
		if is.Text == "" && is.Action == "" {
			return
		}
		col := p.warn
		if is.Level == "error" {
			col = p.signal
		}
		ui.Row().Key("issue").Style(style.Margin(0, 10, 10, 10), style.Padding(8, 10), style.Radius(p.r(radiusBox)), style.Background(col.Alpha(.11)), style.Gap(10), style.Align(style.Start)).
			Children(func() {
				ui.Box().Style(style.Width(3), style.Height(14), style.Radius(p.r(radiusMark)), style.Background(col), style.Margin(1, 0, 0, 0))
				ui.Text(is.Text).Style(style.FontSize(textMeta), style.TextColor(p.ink), style.Grow(1), style.Basis(0))
				if is.Action == "" {
					return
				}
				retaking := func() bool { return is.Action == "retake" && u.pending("retake") }
				label := func() string {
					if retaking() {
						return i18n.T("正在重新接管…", "Retaking…")
					}
					return is.Label
				}
				ui.ButtonBase().Key("act").Label(is.Label).OnClick(func() { u.panelIssueAction(is.Action) }).Children(func() {
					ui.Text(label).Style(style.FontSize(textMeta), style.FontWeight(600), style.Underline(true), style.NoWrap(true), style.TextColor(p.ink),
						style.When(retaking, style.TextColor(p.mute)))
				})
			})
	})
}

func (u *UI) panelIssueAction(action string) {
	switch action {
	case "retake":
		if u.app != nil {
			u.do(u.app.retake)
		}
	case "take-dns":
		if u.app != nil {
			u.do(u.app.takeDNSNow)
		}
	case authorizeNet:
		if u.app != nil {
			u.do(u.app.authorizeNetsetup)
		}
	case "tun-update":
		if u.app != nil {
			u.do(u.app.updateTun)
		}
	case "activity", "providers":
		u.panelShow(func() { u.page.Set(action) })
	default:
		u.openSite(action)
	}
}

// panelSpeed: live down and up, and today's total.
func (u *UI) panelSpeed(p *pal) {
	// Not taken over, the rates still show while there is traffic to tell
	// of: an app pointed at the port passes it either way.
	shown := func() bool { return u.snap.Get().Takeover.On || u.trafficSeen() }
	ui.Show(shown, func() {
		ui.Row().Style(style.Padding(0, 16, 12, 16), style.Gap(14), style.Align(style.Baseline)).Children(func() {
			for _, r := range []struct {
				arrow string
				v     func() int64
			}{{"↓", func() int64 { return u.tick.Get().Down }}, {"↑", func() int64 { return u.tick.Get().Up }}} {
				num := func() string { v, _ := splitRate(r.v()); return v }
				unit := func() string { _, unit := splitRate(r.v()); return " " + unit }
				ui.RichText(func() {
					ui.Text(r.arrow+" ").Style(style.FontSize(textMeta), style.TextColor(p.mute))
					ui.Text(num).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
					ui.Text(unit).Style(style.FontSize(textLabel), style.TextColor(p.mute))
				}).Style(style.FontFeatures("tnum"))
			}
			ui.Spacer()
			ui.Text(func() string { t := u.tick.Get(); return i18n.T("今日 ", "Today ") + fmtBytes(t.TodayDown+t.TodayUp) }).
				Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute))
		})
	})
}

// panelNodes: the default exit's nodes, listed right in the panel:
// automatic, the fastest ones, and the way to all of them. Global mode
// points at the same group, so the list serves rule and global alike.
func (u *UI) panelNodes(p *pal) {
	// Not taken over, the nodes are listed while traffic is observed: an
	// app pointed at the port leaves through the node chosen here. A memo,
	// so that the ticks change the list only as that does.
	seen := ui.NewMemo(func() bool { return !u.snap.Get().Takeover.On && u.trafficSeen() })
	ui.Column().Style(style.Padding(8, 6, 6, 6)).Children(func() {
		ui.Row().Style(style.Margin(0, 10, 4, 10), style.Align(style.Baseline)).Children(func() {
			kicker(p, i18n.T("节点", "Node"))
			ui.Spacer()
			ui.Show(func() bool { return u.pending("node:default") }, func() {
				ui.Text(i18n.T("切换中…", "Switching…")).Style(style.FontSize(textLabel), style.TextColor(p.mute))
			})
		})
		// What stands in the list's place, or the list: made again as that
		// changes, and not with every snapshot, so that a row keeps the
		// focus it has.
		type shown struct {
			note     string
			seen     bool
			imported bool
		}
		ui.DynamicOn(func() shown {
			s := u.snap.Get()
			r := s.route("default")
			note := ""
			switch {
			case !s.Takeover.On && !seen.Get():
				note = i18n.T("流量不经过 Bowel", "Traffic isn’t going through Bowel")
			case s.Mode == "direct":
				note = i18n.T("直连模式：不经过任何节点", "Direct mode: no node is used")
			case r.ID == "default" && r.Direct && !s.byConfig(r.ID):
				note = i18n.T("没命中规则的流量直接连接 · 在 Bowel 里可以改", "Traffic no rule matches goes direct · Change it in Bowel")
			case len(s.Nodes) == 0:
				note = i18n.T("还没有节点 · 在 Bowel 里添加提供商", "No nodes yet · Add a provider in Bowel")
			case r.Reject:
				note = noNodeWord(r)
			case r.ID == "" || r.Direct:
				note = i18n.T("直接连接", "Direct connection")
			}
			if note != "" {
				return shown{note: note}
			}
			_, imported := importedIn(s.config(), r)
			return shown{seen: seen.Get(), imported: imported}
		}, func(k shown) {
			if k.note != "" {
				ui.Text(k.note).Style(style.FontSize(textBody), style.TextColor(p.mute), style.Margin(2, 10, 4, 10))
				return
			}
			if k.seen {
				ui.Text(i18n.T("只有代理指向 Bowel 端口的应用经过 Bowel", "Only apps pointed at Bowel’s port go through it")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.Margin(2, 10, 4, 10))
			}
			if k.imported {
				// An imported config's group: its members, made again as
				// the group changes.
				ui.Dynamic(func() { u.panelGroup(p, u.snap.Get().route("default")) })
				return
			}
			u.panelNodeList(p)
		})
	})
}

// panelGroup is the members of the imported group route r goes by.
func (u *UI) panelGroup(p *pal, r RouteView) {
	g, ok := u.importedGroup(r)
	if !ok {
		return
	}
	if !g.Selectable {
		ui.Text(u.groupNowWord(g)+i18n.T(" · 由内核自己选择", " · the core chooses by itself")).Style(style.FontSize(textBody), style.TextColor(p.mute), style.Margin(2, 10, 4, 10))
		return
	}
	ui.Column().Children(func() { u.groupMembers(p, g) })
}

// panelNode is a node as the panel's list rows it: what its row says.
type panelNode struct {
	n               NodeView
	chosen, current bool
	url             string // the route's test site
}

// panelNodeList is the rows of the default route's nodes: 自动, the
// fastest, and the way to all of them. The rows are kept as the snapshot
// changes, and say what it says now.
func (u *UI) panelNodeList(p *pal) {
	route := func() RouteView { return u.snap.Get().route("default") }
	choose := func(node string) {
		if u.app != nil {
			id := u.snap.Peek().route("default").ID
			u.do(func() error { return u.app.selectNode(id, node) })
		}
	}
	panelNodeRow(p, "auto", func() bool { return route().Auto }, func() {
		ui.Text(i18n.T("自动", "Auto")).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
		ui.Text(i18n.T("最快 + 故障转移", "Fastest + failover")).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.Grow(1))
	}).OnClick(func() {
		if !u.snap.Peek().route("default").Auto {
			choose("")
		}
	})
	rows := func() []panelNode {
		s := u.snap.Get()
		r := s.route("default")
		nodes := make([]NodeView, len(s.Nodes))
		for i, n := range s.Nodes {
			nodes[i] = n.On(r.ID)
		}
		sort.SliceStable(nodes, func(i, j int) bool { return rankOf(nodes[i]) < rankOf(nodes[j]) })
		if len(nodes) > panelNodes {
			nodes = nodes[:panelNodes]
		}
		out := make([]panelNode, len(nodes))
		for i, n := range nodes {
			out[i] = panelNode{n, !r.Auto && r.Node == n.Name, r.Auto && r.Node == n.Name, r.Main.URL}
		}
		return out
	}
	ui.ForStore(rows, func(x panelNode) string { return x.n.Name }, func(x *ui.Store[panelNode]) {
		name := x.Peek().n.Name
		node := func() NodeView { return x.Get().n }
		panelNodeRow(p, name, x.Select(func(x *panelNode) bool { return x.chosen }).Get, func() {
			ui.Watch(x.Select(func(x *panelNode) string { return x.url }).Get, func(url, _ string) { u.see(name, url) })
			ui.DynamicOn(func() string { return nodeFlag(node()) + "\x00" + node().Display }, func(string) {
				n := x.Peek().n
				flagged(p, n, textBody, func() {
					ui.Text(n.Display).Style(style.FontSize(textBody), style.TextColor(p.ink), style.MaxLines(1), style.Grow(1), style.Basis(0))
				}).Style(style.Grow(1), style.Basis(0))
			})
			ui.Show(x.Select(func(x *panelNode) bool { return x.current }).Get, func() {
				ui.Text(i18n.T("当前", "Current")).Style(style.FontSize(textLabel), style.FontWeight(600), style.TextColor(p.mute))
			})
			ui.DynamicOn(func() string {
				n := node()
				return fmt.Sprint(p.timedOut(n.Delay, n.Tested), "\x00", fmtDelay(n), "\x00", n.Delay, n.Tested)
			}, func(string) {
				n := x.Peek().n
				if p.timedOut(n.Delay, n.Tested) {
					failTag(p, fmtDelay(n), 10.5)
				} else {
					ui.Text(fmtDelay(n)).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(delayColor(p, n.Delay, n.Tested)))
				}
			})
		}).OnClick(func() {
			if !x.Peek().chosen {
				choose(name)
			}
		})
	})
	panelNodeRow(p, "all", false, func() {
		ui.Text(i18n.T("全部节点…", "All nodes…")).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Grow(1))
		ui.Text(func() string { return fmt.Sprintf(i18n.T("%d 个", "%d"), len(u.snap.Get().Nodes)) }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute))
	}).OnClick(func() {
		u.panelShow(func() {
			u.cellTab().Set("")
			u.openExit(u.snap.Peek().route("default").ID)
		})
	})
}

func panelNodeRow[C bool | func() bool](p *pal, key string, checked C, content func()) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Direction(style.Horizontal), style.Gap(8), style.Padding(5, 10, 5, 6), style.Radius(p.r(radiusInner)), style.Align(style.Center),
		style.Hover(style.Background(p.hair2)))
	mark := func() string {
		if on, _ := any(checked).(bool); on {
			return "✓"
		}
		if on, ok := any(checked).(func() bool); ok && on() {
			return "✓"
		}
		return ""
	}
	return b.Children(func() {
		if _, fixed := any(checked).(bool); fixed {
			ui.Text(mark()).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.Width(12))
		} else {
			ui.Text(mark).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.Width(12))
		}
		content()
	})
}

// panelModeWord is a mode's short name; panelModeName its name in full.
func panelModeWord(m string) string {
	switch m {
	case "rule":
		return i18n.T("规则", "Rule")
	case "global":
		return i18n.T("全局", "Global")
	case "direct":
		return i18n.T("直连", "Direct")
	}
	return m
}

func panelModeName(m string) string {
	return fmt.Sprintf(i18n.T("%s模式", "%s mode"), panelModeWord(m))
}

// panelMode: the three modes in one segmented control.
func (u *UI) panelMode(p *pal) {
	ui.Row().Style(style.Padding(10, 16), style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("模式", "Mode")).Style(style.FontSize(textBody), style.FontWeight(500), style.TextColor(p.ink2))
		ui.Spacer()
		segTrack(ui.Row(), p, ctlS).Children(func() {
			for _, m := range []string{"rule", "global", "direct"} {
				on := func() bool { return u.snap.Get().Mode == m }
				b := ui.ButtonBase().Key("mode-" + m).Label(panelModeName(m))
				word := segItem(b, p, on)
				b.Style(style.Padding(0, 12)).OnClick(func() {
					if u.snap.Peek().Mode != m && u.app != nil {
						u.do(func() error { return u.app.setMode(m) })
					}
				}).Children(func() {
					ctlWord(p, panelModeWord(m), p.ink2, 500).Style(word,
						style.When(func() bool { return on() && u.pending("mode") }, style.TextColor(p.mute)))
				})
			}
		})
	})
}

// panelCmd is a command row at the bottom, with its shortcut.
func panelCmd[L string | func() string](p *pal, key string, label L, kbd string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Direction(style.Horizontal), style.Padding(6, 10), style.Margin(0, 6), style.Radius(p.r(ctlR)), style.Align(style.Center),
		style.Hover(style.Background(p.hair2))).Label(label)
	return b.Children(func() {
		ui.Text(label).Style(style.FontSize(textBody), style.TextColor(p.ink), style.Grow(1))
		ui.Text(kbd).Style(style.FontSize(textMeta), style.TextColor(p.mute))
	})
}

// panelCopyProxy copies the command that puts a terminal window on the
// proxy. The panel stays open, so the row itself says it is done, for two
// seconds.
func (u *UI) panelCopyProxy(p *pal) {
	c := ui.Current()
	copied := ui.NewSignal(false)
	var cancel func()
	label := func() string {
		if copied.Get() {
			return i18n.T("已复制", "Copied")
		}
		return i18n.T("复制终端代理命令", "Copy terminal proxy command")
	}
	panelCmd(p, "copy-proxy", label, "").OnClick(func() {
		c.WriteClipboard(u.snap.Peek().Dev.Exports)
		copied.Set(true)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(2*time.Second, func() { copied.Set(false) })
	})
}

func panelRule(p *pal) {
	ui.Box().Style(style.Height(1), style.Margin(4, 16), style.Background(p.hair2))
}
