package main

// The first run: a window opened with no node sources shows this instead of
// the tabs, in two steps. 添加节点 takes what the Provider page's add bar
// takes; once a source is there, 开启 takes over with the system proxy (the
// VPN on a phone), and the other ways are the board's to offer.
// Taking over, or skipping a step, leaves for the board. It is decided once,
// as the window opens (openWindow): deleting the last source later stays on
// the Provider page.
//
// Behind the steps is the world in dots, where the places the nodes are in
// light up (setupWorld).

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

type setupUI struct {
	on *ui.Signal[bool] // the window shows it

	// err is why adding failed, and the text it failed on: edited, the
	// error goes.
	err *ui.Signal[setupErr]

	// add is the first step's 添加, where a remote's left from 设置 goes
	// back to (setupBar).
	add ui.Element

	// The step's words and controls, the foot and 设置, which the world
	// behind them keeps clear of, and the first's size, followed.
	body, foot, gear ui.Element
	bodySize         *ui.Signal[ui.Size]
}

type setupErr struct{ msg, input string }

func newSetupUI() setupUI {
	return setupUI{on: ui.NewSignal(false), err: ui.NewSignal(setupErr{}), bodySize: ui.NewSignal(ui.Size{})}
}

// setupLeaves is the first run's way out: it fades off what it covered.
var setupLeaves = style.Of(style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Animation: motion, Opacity: true}))

// setupStep: a step arrives from a little below, as the next page of the
// same thing.
var setupStep = style.Of(style.Enter(style.Opacity(0), style.Y(14)), style.Exit(style.Opacity(0), style.Y(-8)),
	ui.Animate(&ui.Transition{Animation: motion, Opacity: true, Pose: true}))

func (u *UI) setupLeave() {
	u.setup.on.Set(false)
	u.page.Set("home")
}

// setupReadyNow says whether a source is there, the second step's, followed.
func (u *UI) setupReadyNow() bool { return len(u.snap.Get().Providers) > 0 }

func (u *UI) setupPage(p *pal) {
	c := ui.Current()
	// Traffic taken over ends the first run: there is nothing left to set up.
	ui.Watch(func() bool { s := u.snap.Get(); return len(s.Providers) > 0 && s.Takeover.On }, func(done, _ bool) {
		if done {
			u.setupLeave()
		}
	})
	ui.Show(func() bool { return !u.setupReadyNow() }, u.provPaste)
	// A phone's width has no room for the world beside the steps, nor has a
	// tablet held upright: the steps take the screen, below the bar with
	// 设置.
	narrow := func() bool {
		sz := c.Size().Get()
		return onPhone() || (sz.Width > 0 && (sz.Width < 820 || sz.Height > sz.Width))
	}
	pads := func() [4]float32 {
		switch {
		case onPhone():
			return [4]float32{72, 20, 24, 20}
		case narrow():
			return [4]float32{72, 48, 28, 48}
		}
		return [4]float32{64, 56, 28, 64}
	}
	u.setupWorld(p, narrow)
	// On a large screen the steps stay at a width to read, and leave the
	// rest to the world.
	widest := func() float32 {
		if narrow() {
			return 1 << 14
		}
		return 720
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		ui.Box().Key("steps").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxWidth(widest)).Children(func() {
			ui.DynamicOn(u.setupReadyNow, func(ready bool) {
				ui.Column().Key(ready).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill),
					style.PaddingTop(func() float32 { return pads()[0] }), style.PaddingRight(func() float32 { return pads()[1] }),
					style.PaddingBottom(func() float32 { return pads()[2] }), style.PaddingLeft(func() float32 { return pads()[3] }), setupStep).
					Children(func() {
						// In the middle of the room over the foot; taller than
						// it (the keyboard up, a long paste), it scrolls.
						room := ui.ScrollView().Key("room").Style(style.Grow(1), style.Basis(0), style.MinHeight(0))
						roomSize := room.Size()
						room.Children(func() {
							ui.Column().Style(style.NoShrink(true), style.Justify(style.Center), style.MinHeight(func() float32 { return roomSize.Get().Height })).Children(func() {
								body := ui.Column().Key("body").Style(style.NoShrink(true))
								u.setup.body = body
								sz := body.Size()
								ui.Watch(sz.Get, func(now, _ ui.Size) { u.setup.bodySize.Set(now) })
								body.Children(func() {
									if ready {
										u.setupReady(p)
									} else {
										u.setupAdd(p)
									}
								})
							})
						})
						u.setupFoot(p, ready)
					})
			})
		})
		ui.Show(func() bool { return !narrow() }, func() {
			ui.Box().Key("beside").Style(style.Width(func() float32 { w := c.Size().Get().Width; return w * setupBeside(w) }), style.NoShrink(true))
		})
	})
	u.setupBar(p)
	u.provCameraDialog(p)
}

// setupBeside is the share of a window w wide beside the steps: less in a
// small one, or a TV's, where the headline else takes two lines.
func setupBeside(w float32) float32 {
	if w < 1040 {
		return .38
	}
	return .44
}

// setupBar is the window's top edge, to drag it by, with 设置.
func (u *UI) setupBar(p *pal) {
	c := ui.Current()
	ui.Row().Key("bar").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
		style.Height(func() float32 { return max(c.TitleBar().Get().Height, 50) }),
		style.PaddingRight(func() float32 { return c.TitleBar().Get().Right + 16 }),
		style.PaddingLeft(func() float32 { return c.TitleBar().Get().Left + 14 }),
		style.Justify(style.End), style.Align(style.Center)).DragWindow().
		Children(func() {
			b := u.settingsButton(p)
			u.setup.gear = b
			if tvMode() {
				// Left from 设置, alone at the top right, goes back to
				// 添加, whose right comes to it, not to the text box
				// nearer to it by where things are.
				b.OnKey(func(k ui.KeyEvent) bool {
					if k.Key != ui.KeyLeft || k.Mods != 0 || !u.setup.add.Valid() {
						return false
					}
					u.setup.add.Focus()
					return true
				})
			}
		})
}

// setupTitle is a step's words: who is speaking, the headline, and a line.
// kick and title are values or bindings.
func setupTitle[K, T string | func() string](p *pal, kick K, title T, lede string) {
	p.wordOf(strOf(kick)).Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackKicker), style.TextColor(p.mute)) // kicker's
	// 52 takes a phone's width for three characters a line. Followed: a
	// phone's window may come to its width after the page is built.
	size := func() float32 { return map[bool]float32{false: 52, true: 34}[onPhone()] }
	track := func() float32 { return map[bool]float32{false: -1.1, true: -.6}[onPhone()] }
	disp(ui.Text(strOf(title)), p).Style(style.FontSize(size), style.FontWeight(600), style.LetterSpacing(track), style.TextColor(p.ink), style.Margin(12, 0, 0, 0), style.Balance(true)).ContentTransition(morphText)
	ui.Text(lede).Style(style.FontSize(textRow), style.TextColor(p.ink2), style.Margin(12, 0, 0, 0))
}

// ---- Step one: a source ----

func (u *UI) setupAdd(p *pal) {
	setupTitle(p, i18n.T("欢迎使用 Bowel", "Welcome to Bowel"),
		i18n.T("为开发者，一通到底", "For developers. All the way through."),
		i18n.T("添加一个节点来源，就可以开始使用。", "Add a source of nodes to get started."))
	u.setupCard(p)
	u.setupNote(p)
}

// setupCard is the add bar at the size of the page: the text, and under it
// the other ways in and 添加.
func (u *UI) setupCard(p *pal) {
	var card ui.Element
	card = ui.Column().Key("card").Ref(&card).Style(style.Margin(28, 0, 0, 0), style.Radius(p.r(radiusLarge)), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair),
		style.FocusWithin(style.BorderColor(p.ink)), colorsFade())
	card.Children(func() {
		// Taller than the add bar's: four lines to seven.
		u.provField(p, func(in string) { u.provSubmit(in, u.setupFail) }).
			Lines(4, 7).Style(style.Padding(15, 18, 6, 18), style.FontSize(textRow))
		ways := func() {
			u.provScanBtn(p)
			u.provFileBtn(p, u.setupFail)
			u.tvSetupBtn(p) // Android's 从手机发送链接 (ui_tv.go)
		}
		add := func() { u.provAddBtn(p, ctlM, &u.setup.add, func() { u.provSubmit(u.prov.input.Peek(), u.setupFail) }) }
		ui.Show(onPhone, func() {
			// A phone's width has no room for the ways in and 添加 on one
			// line: the ways wrap, and 添加 has the line under them.
			ui.Row().Style(style.Wrap(true), style.Gap(8), style.Padding(4, 10, 0, 12), style.Align(style.Center)).Children(ways)
			ui.Row().Style(style.Padding(8, 10, 10, 12)).Children(func() {
				ui.Spacer()
				add()
			})
		}, func() {
			ui.Row().Style(style.Gap(8), style.Padding(4, 10, 10, 12), style.Align(style.Center)).Children(func() {
				ways()
				ui.Spacer()
				add()
			})
		})
	})
}

// setupErrNow is why adding the text in the add bar failed, "" when it
// didn't, or it has been edited since.
func (u *UI) setupErrNow() string {
	e := u.setup.err.Get()
	if e.msg == "" || e.input != strings.TrimSpace(u.prov.input.Get()) {
		return ""
	}
	return e.msg
}

// setupNote says what the text will be added as, or why it could not be. Its
// room is kept, so that the card stays put as the words come and go.
func (u *UI) setupNote(p *pal) {
	ui.Column().Style(style.Margin(10, 2, 0, 2), style.MinHeight(36)).Children(func() {
		ui.Show(func() bool { return u.setupErrNow() != "" }, func() {
			ui.Text(u.setupErrNow).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.MaxLines(2), style.Ellipsis("…")).Tooltip(u.setupErrNow)
		}, func() { u.provDetectLine(p) })
	})
}

// setupFail keeps what went wrong under the card: from any goroutine.
func (u *UI) setupFail(msg string) {
	if u.win == nil {
		return
	}
	u.win.Update(func() {
		u.setup.err.Set(setupErr{msg, strings.TrimSpace(u.prov.input.Peek())})
	})
}

// ---- Step two: taking over ----

func (u *UI) setupReady(p *pal) {
	first := func() ProviderView {
		if ps := u.snap.Get().Providers; len(ps) > 0 {
			return ps[0]
		}
		return ProviderView{}
	}
	title := func() string {
		pv := first()
		n := pv.Nodes
		shown := 0
		for _, nd := range u.snap.Get().Nodes {
			if nd.Provider == pv.ID {
				shown++
			}
		}
		if n = max(n, shown); n > 0 {
			return nodesCount(n) + i18n.T("已就绪", " ready")
		}
		return i18n.T("来源已添加", "Source added")
	}
	setupTitle(p, func() string { return i18n.T("来自 ", "From ") + first().Name }, title,
		setupOnLede())
	ui.Show(func() bool { return first().Error != "" }, func() {
		ui.Text(func() string { return first().Error }).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.MaxLines(2), style.Margin(10, 0, 0, 0))
	})
	// A complete config is asked about here too: someone who added one for
	// its routing would otherwise leave this page on bowel's. Made anew as
	// what the line says changes: the source and its routing.
	type routingLine struct {
		id string
		r  ProviderRouting
		on bool
	}
	ui.Column().Key("routing").Style(style.Margin(10, 0, 0, 0)).Children(func() {
		ui.DynamicOn(func() routingLine {
			pv := first()
			return routingLine{pv.ID, pv.Routing, pv.Enabled}
		}, func(routingLine) { u.provRouting(p, ui.Untrack(first), true) })
	})
	u.provUseDialog(p)
	u.setupOnBtn(p)
}

// setupOnLede is what turning Bowel on does.
func setupOnLede() string {
	if onMobile {
		return i18n.T("开启后，所有应用都会通过 Bowel 上网。首次需要在系统弹窗里允许。", "Once on, all apps go online through Bowel. Allow it in the system dialog the first time.")
	}
	return i18n.T("开启后，浏览器和大多数应用会通过 Bowel 上网。", "Once on, browsers and most apps go online through Bowel.")
}

// setupOnBtn turns Bowel on: the system proxy, or a phone's VPN.
func (u *UI) setupOnBtn(p *pal) {
	label := i18n.T("开启 Bowel", "Turn on Bowel")
	h := float32(ctlL)
	if onMobile {
		h = ctlTouch
	}
	ui.Row().Key("on").Style(style.Margin(28, 0, 0, 0)).Children(func() {
		ui.DynamicOn(func() bool { return u.pending("entry:sys") || u.pending("entry:tun") }, func(busy bool) {
			word := label
			b := ui.ButtonBase().Key("on-btn").Label(label).Style(style.MinWidth(148))
			b.Style(style.Grow(func() float32 { // across a phone
				if onPhone() {
					return 1
				}
				return 0
			}))
			fg := ctlFrame(b, p, ctlPrimary, h)
			if tvMode() {
				tvFocusRoom(b, p)
			}
			if busy {
				word = i18n.T("正在开启…", "Turning on…")
				b.Disabled(true).DimDisabled(false).Busy(true)
			}
			b.OnClick(func() { u.do(func() error { return u.app.setSystemProxy(true) }) }).Children(func() {
				shimmer(ctlWord(p, word, fg, 600), busy, p).Style(style.TextColor(fg))
			})
		})
	})
}

// ---- The foot: where you are, and the way out ----

func (u *UI) setupFoot(p *pal, ready bool) {
	word, skip := i18n.T("添加节点", "Add nodes"), i18n.T("稍后再添加", "Add one later")
	if ready {
		word, skip = i18n.T("开启", "Turn on"), i18n.T("暂不开启，先进入主界面", "Not now, open the main window")
	}
	foot := ui.Row().Style(style.Gap(10), style.Align(style.Center))
	u.setup.foot = foot
	foot.Children(func() {
		for i := range 2 {
			col := p.hair
			if i == 0 || ready {
				col = p.accentLine
			}
			ui.Box().Key(i).Style(style.Width(26), style.Height(3), style.Radius(p.r(radiusMark)), style.Background(col))
		}
		kicker(p, word).Style(style.Margin(0, 0, 0, 4), style.NoWrap(true))
		ui.Spacer()
		out := ui.ButtonBase().Key("skip").Group().Style(style.Padding(5, 6), style.Margin(-5, -6)).Label(skip).OnClick(u.setupLeave)
		if tvMode() {
			tvFocusRoom(out.Style(style.Padding(8, 14), style.Margin(-8, -14), style.Radius(p.r(ctlR))), p)
		}
		out.Children(func() {
			ui.Text(skip).Style(style.FontSize(textBody), style.FontWeight(500), style.TextColor(p.mute), style.NoWrap(true))
		})
	})
}

// setupLogoAt is the scale of the logo in r, and where its corner is.
func setupLogoAt(r ui.Rect) (s, x, y float32) {
	s = min(r.W/194, r.H/188) * .72
	return s, r.X + (r.W-200*s)/2, r.Y + (r.H-200*s)/2
}
