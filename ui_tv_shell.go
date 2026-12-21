package main

// A TV's own window, seen from a sofa and driven by a remote's arrows, OK
// and back: not the desktop's three columns shrunk to a room's distance.
// Everything sits in rows on a fixed grid, so an arrow goes where the eye
// expects (up and down between rows, left and right along one), and every
// row is large enough to read from across a room. What a TV has no use
// for is left out: the map, drag handles, tooltips, search boxes, the
// tables of 活动. What needs typing goes to a phone (ui_tv.go).
//
//	主页     the takeover and where traffic leaves, the day's numbers, the
//	         mode, and the route groups as cards
//	活动     who is online through Bowel, and what just went out
//	提供商   the sources of nodes, updated from here, added from a phone
//	设置     the few switches a TV needs, and the phone's settings page
//
// A group's card opens its nodes over the page, one large row each: OK
// picks one, back closes it. Each page ends in a way to the desktop's own
// page for it (全部…), so nothing the app can do is out of the remote's
// reach. Desktops, phones and tablets never draw any of this, and a TV
// draws it only where tvOwnUI asks for it: it shows the tablet's pages
// (ui_remote.go).

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// tvNative reports whether the window is a TV's own (tvView), rather than
// a tablet's, which TVs show: the pages beside the rail, with the map and
// the skins whole. What goes by the device and not by the window (the
// remote, the words, the updates) asks tvMode.
func tvNative() bool { return tvMode() && tvOwnUI() }

// tvOwnUI has a TV draw its own window in place of a tablet's: only a
// development build's MOHO_TV_UI=tv asks for it.
func tvOwnUI() bool { return tvOwn || mygo.IsDev() && os.Getenv("MOHO_TV_UI") == "tv" }

// tvOwn is tvOwnUI, for the tests.
var tvOwn bool

// The TV's measures, in dp of its 960×540 window: tvX in from the screen's
// sides, as a TV's overscan wants. Its text's are in ui_tv_text.go.
const (
	tvX     = 40
	tvTop   = 22
	tvCardR = radiusLarge
	// tvLeadSays is the line height of the two lines beside the modes, which
	// are as high as a mode's button.
	tvLeadSays = 1.35
	// tvDialogR is a dialog's corners, twice the desktop's: it is read from afar.
	tvDialogR = 2 * radiusPanel
	// tvRevealRoom is what a scroll shows past the focus: its shadow
	// (tvFocusRoom) and the next row's edge.
	tvRevealRoom = 48
)

// tvShell is the TV's window's own state.
type tvShell struct {
	// full is the desktop's page shown in place of the TV's own for the
	// page it is on (全部…), "" for the TV's.
	full *ui.Signal[string]
	// pick is the group whose nodes are open over the page, "" for none.
	pick *ui.Signal[string]
	// setSec is the section open in 全部设置 (ui_tv_settings.go), "" for
	// its list; choice is a choice of it open in a list at the right.
	setSec *ui.Signal[string]
	choice *ui.Signal[*tvChoice]
	// edit is a text or list option open in the panel at the right.
	edit *ui.Signal[*tvEdit]
	// nearCode: the code a phone scans to send here (附近的 Bowel) is
	// open, from the row nearFrom.
	nearCode *ui.Signal[bool]
	nearFrom string
	// recvFrom is the key of the row that opened the phone's code (tvOpen),
	// where the focus goes back once it is closed.
	recvFrom string
	// refocus is the key of the element the focus goes back to (tvFocusBack)
	// once it is there; els are the elements the remote lands on, by key
	// (tvRefocus).
	refocus string
	els     map[string]ui.Element
	// focused: the focus was put where the window first shows it, once.
	focused bool
	// c is the window's context, for what a handler does after it.
	c *ui.Context
}

var tvShells = map[*UI]*tvShell{}

func (u *UI) tvs() *tvShell {
	s := tvShells[u]
	if s == nil {
		s = &tvShell{
			full: ui.NewSignal(""), pick: ui.NewSignal(""), setSec: ui.NewSignal(""),
			choice: ui.NewSignal[*tvChoice](nil), edit: ui.NewSignal[*tvEdit](nil),
			nearCode: ui.NewSignal(false), els: map[string]ui.Element{},
		}
		tvShells[u] = s
	}
	return s
}

// tvPages are the TV's pages, along the top.
type tvPageDef struct{ id, zh, en string }

var tvPages = []tvPageDef{
	{"home", "主页", "Home"},
	{"activity", "活动", "Activity"},
	{"providers", "提供商", "Providers"},
	{"settings", "设置", "Settings"},
}

// tvHasPage says whether pg is one of the TV's pages.
func tvHasPage(pg string) bool {
	return slices.ContainsFunc(tvPages, func(t tvPageDef) bool { return t.id == pg })
}

// tvView is the TV's window: the pages along the top, the page, and a
// group's nodes over it when open.
func (u *UI) tvView(p *pal) {
	c := ui.Current()
	s := u.tvs()
	s.c = c
	c.SetSpatialFocus(true) // the arrows move the focus by where things are, as a remote's do
	// A page the TV has none of, as 设置's window on a desktop, is 主页.
	ui.Watch(func() bool { return !tvHasPage(u.page.Get()) }, func(off, _ bool) {
		if off {
			u.page.Set("home")
		}
	})
	// A group gone from the snapshot closes its list.
	ui.Watch(func() bool { id := s.pick.Get(); return id != "" && u.route(id).ID == "" }, func(gone, _ bool) {
		if gone {
			s.pick.Set("")
		}
	})
	ui.Column().Key("tv").Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.paper)).Children(func() {
		u.tvTopBar(p)
		ui.Box().Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() [2]string { return [2]string{u.page.Get(), s.full.Get()} }, func(k [2]string) {
				page, full := k[0], k[1]
				ui.Column().Key("tv-page:"+page+":"+full).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					if full != "" {
						u.tvFull(p, page)
						return
					}
					switch page {
					case "activity":
						u.tvActivity(p)
					case "providers":
						u.tvProviders(p)
					case "settings":
						u.tvSettings(p)
					default:
						u.tvHome(p)
					}
				})
			})
		})
	})
	u.tvPicker(p)
	u.tvChoicePanel(p) // ui_tv_settings.go
	u.tvEditPanel(p)
	u.tvNearbyCode(p)
}

// tvTakesBack reports whether the remote's back has something to do in
// the app: a list to close, a desktop page to leave, a page other than
// 主页. On 主页 it is the system's, which puts the app away. Followed.
func (u *UI) tvTakesBack() bool {
	s := u.tvs()
	return s.pick.Get() != "" || s.full.Get() != "" || u.page.Get() != "home"
}

// tvBack is the remote's back: one step out, the focus back on what the
// step was taken from.
func (u *UI) tvBack() {
	s := u.tvs()
	switch ch, pick, sec, full, page := s.choice.Peek(), s.pick.Peek(), s.setSec.Peek(), s.full.Peek(), u.page.Peek(); {
	case ch != nil:
		s.choice.Set(nil)
		u.tvFocusBack("tv-choice:" + ch.key)
	case s.edit.Peek() != nil:
		u.tvEditClose()
	case pick != "":
		s.pick.Set("")
		u.tvFocusBack("tv-group:" + pick)
	case full == "settings" && sec != "":
		s.setSec.Set("")
		u.tvFocusBack("tv-sec:" + sec)
	case full != "":
		s.full.Set("")
		u.tvFocusBack("tv-full:" + page)
	default:
		// The focus on 主页's tab, the page shown, as up into the pages
		// lands; on the tab of the page left it read as that page's.
		u.page.Set("home")
		u.tvFocusBack("tv-tab:home")
	}
}

// tvRefocus keeps e as the element of key the focus may come back to
// (tvFocusBack), for as long as it lasts; made while the focus waits for
// it, as a page made anew, it takes it.
func (u *UI) tvRefocus(e ui.Element, key string) ui.Element {
	s := u.tvs()
	s.els[key] = e
	ui.OnCleanup(func() {
		if s.els[key] == e {
			delete(s.els, key)
		}
	})
	if s.refocus == key {
		s.refocus = ""
		e.AutoFocus()
	}
	return e
}

// tvFocusBack gives the focus to the element of key: at once if it is
// there once what the step changed is made, else as it is made.
func (u *UI) tvFocusBack(key string) {
	s := u.tvs()
	s.refocus = key
	if s.c == nil {
		return
	}
	s.c.Post(func() {
		if s.refocus != key {
			return
		}
		if e, ok := s.els[key]; ok && e.Valid() {
			s.refocus = ""
			e.Focus()
		}
	})
}

// tvKeepFocus has what the remote is on take the focus again in the window
// about to be made anew (UI.view), which scrolls to it: a skin, a theme
// color or a text size picked would else leave it past the screen's foot,
// the page starting over from its top.
func (u *UI) tvKeepFocus() {
	s := u.tvs()
	for key, e := range s.els {
		if e.Valid() && ui.Untrack(e.Focused) {
			s.refocus = key
		}
	}
}

// tvFirstFocus gives e the focus as the window first shows, once: the
// takeover on 主页, else the page's own name along the top. A remote can
// only move a focus that is somewhere.
func (u *UI) tvFirstFocus(e ui.Element) {
	if s := u.tvs(); !s.focused {
		s.focused = true
		e.AutoFocus()
	}
}

// tvClock is the time, as the top bar shows it, every ten seconds.
func tvClock() func() string {
	c := ui.Current()
	now := ui.NewSignal(c.Now().Format("15:04"))
	var stop func()
	var tick func()
	tick = func() {
		now.Set(c.Now().Format("15:04"))
		stop = c.After(10*time.Second, tick)
	}
	stop = c.After(10*time.Second, tick)
	ui.OnCleanup(func() { stop() })
	return now.Get
}

// tvTopBar is the pages along the top, and the time at the right.
func (u *UI) tvTopBar(p *pal) {
	s := u.tvs()
	ui.Row().Key("tv-top").Style(style.NoShrink(true), style.Padding(tvTop, tvX, 4+tvAir, tvX), style.Gap(6), style.Align(style.Center)).Children(func() {
		// The mark alone, no name: a TV shows the app's whole window.
		logoMark(p.ink, 34).Style(style.Margin(0, 24, 0, 0))
		// Up into the pages lands on the one shown (a tab list's checked
		// one), not on whichever is nearest to where the focus was, as on
		// a TV's launcher.
		ui.Row().Key("tv-tabs").Role(ui.RoleTabList).Label(i18n.T("页面", "Pages")).FocusGroup(ui.Horizontal).Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			for _, t := range tvPages {
				id := t.id
				on := func() bool { return u.page.Get() == id }
				label := i18n.T(t.zh, t.en)
				b := ui.ButtonBase().Key("tv-tab:"+id).Style(style.Direction(style.Vertical), style.Height(42), style.Padding(0, 16), style.Radius(radiusPill), style.Align(style.Center), style.Justify(style.Center)).
					Role(ui.RoleTab).Label(label).Checked(on).OnClick(func() {
					s.full.Set("")
					s.pick.Set("")
					s.setSec.Set("")
					s.choice.Set(nil)
					s.edit.Set(nil)
					u.page.Set(id)
				})
				u.tvRefocus(b, "tv-tab:"+id)
				tvFocusRoom(b, p)
				if id != "home" && id == u.page.Peek() {
					u.tvFirstFocus(b)
				}
				b.Children(func() {
					p.word(label).Style(style.FontSize(tvBody), style.NoWrap(true),
						style.FontWeight(func() style.Weight { return tvWeight(on()) }),
						tvInk(p, func() style.Color {
							if on() {
								return p.ink
							}
							return p.mute
						}))
					// The page shown: a short rule under its name, laid
					// apart from it, so that the name sits on the bar's
					// middle, level with the mark and the clock.
					ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(5), style.Justify(style.Center)).IgnoreInput(true).Children(func() {
						tvRule(p, on).Style(style.Width(18), style.Height(2))
					})
				})
			}
		})
		ui.Spacer()
		ui.Text(tvClock()).Style(style.FontSize(tvBody+2), style.FontWeight(500), style.FontFeatures("tnum"), tvInk(p, p.ink2), style.NoWrap(true))
	})
}

// tvWeight is the weight of a word that is chosen (on) among others.
func tvWeight(on bool) style.Weight {
	if on {
		return 700
	}
	return 500
}

// tvSection is a part's name over it: small, quiet, set a little apart.
func tvSection(p *pal, label string) {
	ui.Text(label).Style(style.FontSize(tvSmall), style.FontWeight(600), tvInk(p, p.mute), style.Padding(tvGap+12, 2, 6+tvAir, 2))
}

// tvCard is a card the remote lands on: flat, rounded, pressed by OK, and
// lifted by the focus (tvFocusRoom).
func tvCard(key string, p *pal, label string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Radius(p.r(tvCardR)), style.Background(p.card), style.Padding(16, 20), style.Gap(4)).Label(label)
	return tvFocusRoom(b, p)
}

// tvFocusRoom marks what the remote's focus may land on. The focus lifts
// it, as 0.4.13's did: a surface a step lighter than the cards (tvLifted),
// rimmed in the theme color, raised off the page by a soft shadow over its
// neighbors, its words in their own colors; it neither grows nor moves.
// The rim is painted inside the edge, so it takes no room: out of the
// focus a thing keeps its own edge, a hairline or none, and nothing inside
// shifts as the focus comes. A hairline of its own takes the theme color
// too, over the rim.
// Nothing animates, so a press of the remote redraws in one frame only the
// place the focus left and the one it reached, not the screen over the
// frames of an animation, which a TV box's GPU draws slowly.
func tvFocusRoom(b ui.Element, p *pal) ui.Element {
	// The ring's reach is what a scroll keeps in view around the focus, so
	// a row scrolled in isn't flush with the screen's edge; the ring itself
	// is not drawn, a card's width out from the card.
	b.FocusRingOffset(tvRevealRoom).FocusRing(false)
	return b.Style(style.Focused(style.ZIndex(2), style.Background(tvLifted(p)), style.BorderColor(p.accentLine),
		style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: tvLiftShade(p)}, style.BoxShadow{Spread: 2, Color: p.accentLine, Inset: true})))
}

// tvLifted is the surface under the focus: a step lighter than anything a
// dark skin draws, white on a light one.
func tvLifted(p *pal) style.Color {
	if p.dark {
		return p.card.Mix(p.ink, .10)
	}
	return style.RGB(255, 255, 255)
}

// tvInk is a word's color c. The focus's lift (tvFocusRoom) leaves it.
func tvInk[V style.ColorValue](_ *pal, c V) style.Attr {
	return style.TextColor(c)
}

// tvLiftShade is the shadow under the focus: soft, and darker on a dark
// skin, where the paper is near black.
func tvLiftShade(p *pal) style.Color {
	if p.dark {
		return style.RGBA(0, 0, 0, .45)
	}
	return p.ink.Alpha(.16)
}

// tvShimmer is shimmer for what is applied only while on says so: a band
// of ink passes over e then.
func tvShimmer(e ui.Element, on func() bool) ui.Element {
	ui.Show(on, func() {
		t := ui.Loop(1100*time.Millisecond, ui.Linear)
		dim := style.RGBA(0, 0, 0, .35)
		ui.Effect(func() {
			at := t.Get()
			e.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: dim, At: 0},
				{Color: dim, At: max(0, at-.25)},
				{Color: style.RGBA(0, 0, 0, 1), At: at},
				{Color: dim, At: min(1, at+.25)},
				{Color: dim, At: 1},
			}}})
		})
		ui.OnCleanup(func() { e.Mask() })
	})
	return e
}

// ---- 主页 ----

// tvControlH is the height of 主页's first row: the control card, and the
// traffic beside it. Low enough that two rows of groups show whole under
// it on the first screen.
const tvControlH = 160

// tvHome is the home page, in the desktop's own manner: one control card
// at the left, the takeover and its exit over the three modes, the last
// minute's traffic at the right; then the groups, and the desktop's home,
// for the rules.
func (u *UI) tvHome(p *pal) {
	ui.ScrollView().Key("tv-home").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(4, tvX, tvTop, tvX)).Children(func() {
		ui.Row().Style(style.Gap(tvGap), style.Align(style.Stretch), style.Height(tvControlH), style.NoShrink(true), style.Margin(2+tvAir, 0, 0, 0)).Children(func() {
			ui.Column().Role(ui.RoleGroup).Label(i18n.T("接管与模式", "Takeover and mode")).Style(style.Grow(1.7), style.Basis(0), style.MinWidth(0),
				style.Radius(p.r(tvCardR)), style.Background(p.card), style.Padding(6), style.Gap(2)).Children(func() {
				u.tvHero(p)
				u.tvModes(p)
			})
			u.tvTraffic(p)
		})
		// How many, so that groups past the first row, under the screen's
		// edge, are known to be there.
		ui.Text(func() string {
			label := i18n.T("分组", "Route groups")
			if n := len(u.phoneGroupsShown()); n > tvGroupsPerRow {
				label += fmt.Sprintf(" · %d", n)
			}
			return label
		}).Style(style.FontSize(tvSmall), style.FontWeight(600), tvInk(p, p.mute), style.Padding(tvGap+12, 2, 6+tvAir, 2))
		u.tvGroups(p)
		u.tvRestoreGroups(p) // ui_tv_restore.go
		u.tvFullLink(p, i18n.T("全部分组与规则", "All groups and rules"))
	})
}

// tvHeroNow is how the takeover stands, as tvHero shows it.
type tvHeroNow struct {
	on, busy bool
	word     string // the state, in a word
	rid      string // the group the exit is for
	headline string // the exit, or what there is in its place
	ex       NodeView
	ok, bad  bool // there is an exit; it fails
}

func (u *UI) tvHeroNow(p *pal) tvHeroNow {
	s := u.snap.Get()
	h := tvHeroNow{on: s.Takeover.On, busy: u.pending("takeover"), rid: u.phoneHeroRoute()}
	h.word = u.phoneTakeoverState(p).word
	h.headline, h.ex, h.ok, h.bad = u.heroHeadline(h.rid, false)
	if h.on && !h.ok && !h.bad && u.route(h.rid).Node == "" && coreWaiting(s) {
		h.headline = coreStateWord("starting")
	}
	if !h.on {
		// Off, the card shows where traffic would go; only its state line
		// says it is off, as on a phone.
		h.ex, h.ok = u.phoneExit(h.rid)
		switch {
		case h.ok:
			h.headline = h.ex.Display
		case len(s.Nodes) == 0 && s.Mode != "direct":
			h.headline = i18n.T("还没有节点", "No nodes yet")
		default:
			h.headline = i18n.T("直接连接", "Direct")
		}
	}
	return h
}

// tvHero is the takeover, the control card's top (tvHome), as the
// desktop's hero has it: the logo and what is taken over, the exit in the
// largest type on the screen (in the skin's box or on its block, as
// there) with its delay, and Bowel's switch. OK turns it on or off.
func (u *UI) tvHero(p *pal) {
	h := func() tvHeroNow { return u.tvHeroNow(p) }
	label := func() string {
		hn := h()
		act := i18n.T("开启接管", "Take over")
		if hn.on {
			act = i18n.T("关闭接管", "Stop taking over")
		}
		return act + " · " + hn.word
	}
	on := func() bool { return u.snap.Get().Takeover.On }
	b := tvCard("tv-hero", p, "").Label(label).Style(style.Grow(1), style.Radius(p.r(tvCardR-4)), style.Padding(10, 16), style.Gap(6), style.Justify(style.Center)).Role(ui.RoleSwitch).Checked(on).
		OnClick(func() {
			if u.app == nil || ui.Untrack(func() bool { return u.pending("takeover") }) {
				return
			}
			next := !u.snap.Peek().Takeover.On
			u.do(func() error { return u.app.setTakeover(next) })
		})
	u.tvFirstFocus(b)
	u.tvRefocus(b, "tv-hero")
	b.Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			logoMark(p.ink2, 18).Style(style.NoShrink(true))
			u.tvStateLine(p, func() string { return h().rid })
		})
		ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
			size := tvExit
			col := func() style.Color {
				switch hn := h(); {
				case hn.bad:
					return p.signal
				case !hn.on:
					return p.mute
				}
				return p.ink
			}
			text := func(col func() style.Color) ui.Element {
				t := disp(ui.Text(func() string { return h().headline }), p).Style(style.FontSize(size), style.FontWeight(700), style.LetterSpacing(-.8*size/heroBig), tvInk(p, col), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				return tvShimmer(t, func() bool { return u.pending("node:" + h().rid) })
			}
			ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				// Made anew as the exit comes or goes, or changes its flag.
				ui.DynamicOn(func() string {
					if hn := h(); hn.ok {
						return "exit:" + nodeFlag(hn.ex)
					}
					return ""
				}, func(k string) {
					if k == "" {
						text(col)
						return
					}
					ex := ui.Untrack(func() NodeView { return h().ex })
					box := flagged(p, ex, size, func() {
						if p.pick == "block" {
							text(func() style.Color { return p.onAccent })
							return
						}
						text(col)
					}).Style(style.Shrink(1), style.MinWidth(0))
					if p.pick != "" {
						// The skin's box or block round the name, jutting out
						// so the flag stays in line with what is under it.
						box.Style(style.Padding(4, 10), style.Margin(-4, 0, -4, -10))
						if p.pick == "block" {
							box.Style(style.Background(p.accent))
						} else {
							picked(box, p, true)
						}
					}
				})
			})
			ui.Show(func() bool { hn := h(); return hn.ok && hn.ex.Tested }, func() {
				ui.Text(func() string { return fmtDelay(h().ex) }).Style(style.FontSize(tvSmall+1), style.FontWeight(600), style.FontFeatures("tnum"), style.NoWrap(true), style.NoShrink(true),
					tvInk(p, func() style.Color {
						if ex := h().ex; ex.Delay > 0 {
							return delayColor(p, ex.Delay, ex.Tested)
						}
						return p.signal
					}))
			})
			ui.DynamicOn(func() string {
				hn := h()
				if !hn.ok || len(hn.ex.History) == 0 {
					return ""
				}
				return fmt.Sprint(hn.ex.History)
			}, func(k string) {
				if k == "" {
					return
				}
				hist := ui.Untrack(func() []int { return h().ex.History })
				stabilityBarsIn(p, p.ink.Alpha(.7), hist, 4, 16).Style(style.NoShrink(true))
			})
			// Bowel's switch, at a TV's size; the card is what is pressed.
			knob := ui.AnimateTo(func() float32 {
				if on() {
					return 1
				}
				return 0
			}, ui.Animation{Duration: 160 * time.Millisecond})
			tvShimmer(tvSwitchFace(ui.Box().Key("tv-switch").Style(style.Width(52), style.Height(30), style.NoShrink(true), style.Margin(0, 0, 0, 4)).AccessHidden(true), p, knob.Get), func() bool { return h().busy })
		})
	})
}

// tvSwitchFace is Bowel's switch (switchFace) painted rather than filled,
// so that it keeps its colors over the focus's lift, where a fill as large
// as a switch's gives way to the lift's. Its knob is at pos (0 off, 1 on),
// which it follows.
func tvSwitchFace(e ui.Element, p *pal, pos func() float32) ui.Element {
	if p.console {
		return switchFace(e, p, pos, false)
	}
	ui.Effect(func() {
		pos()
		e.Repaint()
	})
	off := toContrast(p.ink, p.paper, 2).Over(p.paper)
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		at := ui.Untrack(pos)
		pt.Fill(r, off.Mix(p.accent, at), r.H/2)
		in := float32(3)
		d := r.H - 2*in
		knob := ui.Rect{X: r.X + in + at*(r.W-r.H), Y: r.Y + in, W: d, H: d}
		pt.Shadow(knob, d/2, 0, 1, 3, 0, style.RGBA(0, 0, 0, .25))
		pt.Fill(knob, style.RGB(255, 255, 255), d/2)
	})
}

// tvRule is the short rule under what is chosen (a page, a mode, a way),
// in the ink. Not chosen (on), it holds the room alone. It follows on.
func tvRule(p *pal, on func() bool) ui.Element {
	e := ui.Box().Style(style.NoShrink(true)).AccessHidden(true)
	ui.Effect(func() {
		on()
		e.Repaint()
	})
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		if ui.Untrack(on) {
			pt.Fill(r, p.ink, r.H/2)
		}
	})
}

// tvStateLine is the desktop's line over the exit: what is taken over and
// which group the exit is for, in words.
func (u *UI) tvStateLine(p *pal, rid func() string) {
	line := func() (string, style.Color) {
		s := u.snap.Get()
		t := s.Takeover
		switch {
		case u.pending("takeover") && !t.On: // the settings say where it goes
			return i18n.T("正在关闭", "Stopping"), p.ink2
		case u.pending("takeover"):
			return i18n.T("正在接管…", "Taking over…"), p.ink2
		case t.On && t.System.Wanted && t.System.Status == "hijacked":
			return i18n.T("系统代理被改了", "The system proxy was changed"), p.signal
		case !t.On:
			return i18n.T("所有应用直接上网", "Apps go online directly"), p.mute
		case s.Mode == "direct":
			return i18n.T("正在接管 · 直连模式", "Taking over · Direct mode"), p.ink2
		case s.Mode == "global":
			return i18n.T("正在接管 · 全局", "Taking over · Global"), p.ink2
		}
		// The desktop's words: "正在接管 ·", the group, "从这里出去".
		lead := i18n.T("正在接管 ·", "Taking over ·")
		if r := u.route(rid()); r.Name != "" {
			return lead + " " + r.Name + " · " + i18n.T("从这里出去", "leaves here"), p.ink2
		}
		return strings.TrimSuffix(lead, " ·"), p.ink2
	}
	t := ui.Text(func() string { s, _ := line(); return s }).Style(style.FontSize(tvSmall+1), style.FontWeight(500), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0),
		tvInk(p, func() style.Color { _, c := line(); return c }))
	tvShimmer(t, func() bool { return u.pending("takeover") })
}

// tvModes are 规则, 全局 and 直连, the control card's foot (tvHome), as the
// desktop's hero sets them: words in the display type, the one in use in
// ink over a short rule, the others faint; OK on another switches to it.
// Beside them, what the mode does.
func (u *UI) tvModes(p *pal) {
	busy := func() bool { return u.pending("mode") }
	ui.Row().Style(style.Gap(14), style.Align(style.Center), style.Padding(0, 6, 2, 6)).Children(func() {
		u.tvModeWords(p, busy)
		u.tvModeSays(p)
	})
}

// tvModeWords are the three modes' words, a radio group.
func (u *UI) tvModeWords(p *pal, busy func() bool) {
	// Down from the takeover lands on the mode in use (the radio group's
	// checked one), wherever it sits.
	ui.Row().Key("tv-modes").Role(ui.RoleRadioGroup).Label(i18n.T("模式", "Mode")).FocusGroup(ui.Horizontal).Style(style.Gap(4), style.Align(style.End), style.NoShrink(true)).Children(func() {
		for _, m := range []string{"rule", "global", "direct"} {
			key := "tv-mode:" + m
			on := func() bool { return u.snap.Get().Mode == m }
			b := ui.ButtonBase().Key(key).Style(style.Direction(style.Vertical), style.Padding(5+tvWordY, 12, 6+tvWordY, 12), style.Radius(p.r(radiusCard)), style.Align(style.Start)).
				Role(ui.RoleRadio).Checked(on).Label(panelModeWord(m)).OnClick(func() {
				if u.app == nil || ui.Untrack(on) || ui.Untrack(busy) {
					return
				}
				u.do(func() error { return u.app.setMode(m) })
			})
			u.tvRefocus(b, key)
			tvFocusRoom(b, p)
			if p.brackets() {
				picked(b, p, on)
			}
			b.Children(func() {
				// The word's color is the display type's own (dispIn): made
				// anew as the mode changes.
				ui.DynamicOn(on, func(on bool) {
					col := p.faint
					if on {
						col = p.ink
					}
					tvShimmer(dispIn(ui.Text(modeWord(m)), p, col).Style(style.FontSize(tvWord), style.FontWeight(600), tvInk(p, col), style.NoWrap(true)), func() bool { return on && busy() })
				})
				tvRule(p, on).Style(style.Height(3), style.Width(style.Fill), style.Margin(4, 0, 0, 0))
			})
		}
	})
}

// tvModeSays is what the mode in use does, in words.
func (u *UI) tvModeSays(p *pal) {
	ui.Text(func() string {
		s := u.snap.Get()
		if s.Mode == "rule" && s.Imported != nil {
			return fmt.Sprintf(i18n.T("按「%[1]s」自带的 %[2]d 条规则分流。", "Split by the %[2]d rules of %[1]s."), s.Imported.Name, s.Imported.Rules)
		}
		if s.Mode == "rule" && s.Below != nil {
			return fmt.Sprintf(i18n.T("先按你的规则分流，其余按「%s」的规则", "Your rules first, then those of %s"), s.Below.Name)
		}
		return map[string]string{
			// Its two clauses a line each, so the narrow room beside the
			// modes doesn't break a word of either.
			"rule": fmt.Sprintf(i18n.T("按 %[1]d 条规则分流", "%d %s sort the traffic"), s.RuleCount, rulesWord(s.RuleCount)) + "\n" +
				i18n.T("没命中的归「其他流量」", "What none matches is Other"),
			"global": i18n.T("所有流量都走当前出口，规则暂不生效。", "All traffic goes through the current exit; rules are paused."),
			"direct": i18n.T("所有流量直接连接，不经过任何节点。", "All traffic connects directly, through no node."),
		}[s.Mode]
	}).Style(style.FontSize(tvNote), style.LineHeight(tvLeadSays), tvInk(p, p.mute), style.MaxLines(2), style.Balance(true), style.Ellipsis("…"), style.Grow(1), style.Basis(0), style.MinWidth(0))
}

// tvTraffic is the last minute's traffic, as under the desktop's map: the
// speed in the display type, each second's download stacked by route in
// the routes' colors, and which color is which. OK opens 活动.
func (u *UI) tvTraffic(p *pal) {
	t := u.tick.Get
	b := tvCard("tv-numbers", p, i18n.T("活动", "Activity")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(12, 20), style.Gap(4)).
		OnClick(func() { u.page.Set("activity") })
	u.tvRefocus(b, "tv-numbers")
	b.Children(func() {
		ui.Row().Style(style.Gap(18), style.Align(style.Baseline)).Children(func() {
			ui.Row().Style(style.Align(style.Baseline), style.Gap(4)).Children(func() {
				disp(ui.Text(func() string { v, _ := splitRate(t().Down); return "↓ " + v }), p).Style(style.FontSize(tvHead), style.FontWeight(600), style.FontFeatures("tnum"), tvInk(p, p.ink), style.NoWrap(true))
				ui.Text(func() string { _, unit := splitRate(t().Down); return unit }).Style(style.FontSize(tvSmall), tvInk(p, p.mute), style.NoWrap(true))
			})
			ui.Row().Style(style.Align(style.Baseline), style.Gap(4)).Children(func() {
				ui.Text(func() string { v, _ := splitRate(t().Up); return "↑ " + v }).Style(style.FontSize(tvBody+2), style.FontWeight(600), style.FontFeatures("tnum"), tvInk(p, p.ink2), style.NoWrap(true))
				ui.Text(func() string { _, unit := splitRate(t().Up); return unit }).Style(style.FontSize(tvNote), tvInk(p, p.mute), style.NoWrap(true))
			})
		})
		u.trafficBars(p, 60).Style(style.Grow(1), style.MinHeight(40))
		ui.Row().Style(style.Gap(10)).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf(i18n.T("今日 %s · 本月 %s", "Today %s · This month %s"), fmtBytes(t().TodayDown), fmtBytes(t().MonthDown))
			}).Style(style.FontSize(tvNote), tvInk(p, p.mute), style.NoWrap(true), style.Grow(1), style.NoShrink(true))
			ui.Text(i18n.T("颜色 = 路由", "Color = route")).Style(style.FontSize(tvNote), tvInk(p, p.mute), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
		// Which color is which, as the map's legend: on one line, the
		// busiest groups, then how many more.
		legend := func() ([]tvLegend, int) { return tvLegendItems(u.phoneGroupsShown(), u.tvLegendTraffic()) }
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			ui.For(func() []tvLegend { l, _ := legend(); return l }, func(l tvLegend) string { return l.id }, func(l tvLegend) {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
					ui.Box().Style(style.Width(12), style.Height(3), style.Radius(radiusMark), style.Background(p.routeColor(l.id)), style.NoShrink(true))
					ui.Text(l.name).Style(style.FontSize(tvNote), tvInk(p, p.ink2), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.MaxWidth(100)) // a long one leaves the others room
				})
			})
			ui.Show(func() bool { _, n := legend(); return n > 0 }, func() {
				ui.Text(func() string { _, n := legend(); return fmt.Sprintf("+%d", n) }).Style(style.FontSize(tvNote), tvInk(p, p.mute), style.NoWrap(true), style.NoShrink(true))
			})
		})
	})
}

// tvLegend is a group in the traffic's legend.
type tvLegend struct{ id, name string }

// tvLegendMax is how many groups the legend names: as many as one line of
// the traffic card holds.
const tvLegendMax = 3

// tvLegendItems are the groups the legend names, the busiest by traffic
// first (in their own order when even), and how many more there are.
// Refused traffic has no color and is not among them.
func tvLegendItems(groups []RouteView, traffic map[string]int64) ([]tvLegend, int) {
	var out []tvLegend
	for _, r := range groups {
		if !r.Reject {
			out = append(out, tvLegend{r.ID, r.Name})
		}
	}
	slices.SortStableFunc(out, func(a, b tvLegend) int { return cmp.Compare(traffic[b.id], traffic[a.id]) })
	if len(out) <= tvLegendMax {
		return out, 0
	}
	return out[:tvLegendMax], len(out) - tvLegendMax
}

// tvLegendTraffic is what each route downloaded over the traffic's minute
// and a half (UI.home's history).
func (u *UI) tvLegendTraffic() map[string]int64 {
	sum := map[string]int64{}
	for _, t := range u.home.hist.Get() {
		for id, v := range t.ByRoute {
			sum[id] += v
		}
	}
	return sum
}

// tvGroupsPerRow is how many group cards a row holds.
const tvGroupsPerRow = 4

// tvGroups are the route groups as cards, in rows of four: a group's name
// and where it leaves by; OK opens its nodes. The cards stay as the
// groups change, and are made anew only when which groups there are does.
func (u *UI) tvGroups(p *pal) {
	ui.DynamicOn(func() string {
		var ids []string
		for _, r := range u.phoneGroupsShown() {
			ids = append(ids, r.ID)
		}
		return strings.Join(ids, "\n")
	}, func(key string) {
		if key == "" {
			ui.Text(i18n.T("还没有分组", "No route groups yet")).Style(style.FontSize(tvBody), tvInk(p, p.mute))
			return
		}
		ids := strings.Split(key, "\n")
		ui.Column().Style(style.Gap(tvGap)).Children(func() {
			for i := 0; i < len(ids); i += tvGroupsPerRow {
				row := ids[i:min(i+tvGroupsPerRow, len(ids))]
				ui.Row().Style(style.Gap(tvGap)).Children(func() {
					for _, rid := range row {
						u.tvGroupCard(p, rid)
					}
					for range tvGroupsPerRow - len(row) { // the row's grid, kept
						ui.Box().Style(style.Grow(1), style.Basis(0), style.Padding(16, 20))
					}
				})
			}
		})
	})
}

// tvGroupCard is group rid's card: its color as a small square, its name,
// and the exit with its delay.
func (u *UI) tvGroupCard(p *pal, rid string) {
	key := "tv-group:" + rid
	r := func() RouteView { return u.route(rid) }
	exit := func() (string, string, style.Color) { return u.tvGroupExit(p, r()) }
	b := tvCard(key, p, "").Label(func() string { e, _, _ := exit(); return r().Name + " · " + e }).
		Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(96), style.Justify(style.SpaceBetween)).
		OnClick(func() {
			if !ui.Untrack(func() bool { return u.tvCanPick(r()) }) {
				return
			}
			u.tvs().pick.Set(rid)
			if u.app != nil && !ui.Untrack(func() bool { return u.pending("test:" + rid) }) {
				go u.app.testRoute(bg(), rid) //nolint:errcheck // the delays show as they come
			}
		})
	u.tvRefocus(b, key)
	b.Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(10), style.Height(10), style.Radius(radiusMark), style.Background(p.routeColor(rid)), style.NoShrink(true))
			p.wordOf(func() string { return r().Name }).Style(style.FontSize(tvBody+1), style.FontWeight(700), tvInk(p, p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Baseline)).Children(func() {
			t := ui.Text(func() string { e, _, _ := exit(); return e }).Style(style.FontSize(tvSmall), tvInk(p, p.ink2), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Basis(0), style.MinWidth(0))
			tvShimmer(t, func() bool { return u.pending("node:" + rid) })
			ui.Show(func() bool { _, d, _ := exit(); return d != "" }, func() {
				ui.Text(func() string { _, d, _ := exit(); return d }).Style(style.FontSize(tvSmall), style.FontWeight(600), style.FontFeatures("tnum"), style.NoWrap(true), style.NoShrink(true),
					tvInk(p, func() style.Color { _, _, c := exit(); return c }))
			})
		})
	})
}

// coreWaiting is whether s is from before the core said where its groups
// go: while it starts, or, taking over, before it has started. A cold
// start's first snapshots list every group with no node for a few seconds.
func coreWaiting(s Snapshot) bool {
	return s.Core.State == "starting" || s.Takeover.On && s.Core.State == "stopped"
}

// tvGroupExit is where group r leaves by, in words, its delay and the
// delay's color.
func (u *UI) tvGroupExit(p *pal, r RouteView) (exit, delay string, col style.Color) {
	col = p.mute
	switch {
	case r.Reject:
		return noNodeWord(r), "", col
	case r.Direct:
		return i18n.T("直接连接", "Direct"), "", col
	}
	n, ok := u.node(r.Node)
	if !ok && r.Node == "" && coreWaiting(u.snap.Get()) {
		return coreStateWord("starting"), "", col
	}
	if !ok {
		return i18n.T("没有可用节点", "No node available"), "", p.signal
	}
	n = n.On(r.ID)
	exit = n.Display
	if q := u.policy(r.ID); q.Mode == routes.ModeAuto {
		exit = i18n.T("自动", "Auto") + " · " + exit
	}
	if !n.Tested {
		return exit, "", col
	}
	if n.Delay <= 0 { // timed out or refused, in words
		return exit, fmtDelay(n), p.signal
	}
	return exit, fmtDelay(n), delayColor(p, n.Delay, n.Tested)
}

// tvCanPick reports whether group r has nodes to choose among: not one
// whose traffic is refused, and not an imported group's. Followed.
func (u *UI) tvCanPick(r RouteView) bool {
	return !r.Reject && !u.snap.Get().byConfig(r.ID)
}

// ---- A group's nodes ----

// tvSheet is a panel over the page at the right, w wide, as a TV's own
// settings open: the page it came from stays in sight, dimmed. Back
// closes it: the window's own back is not heard past a modal's edge. It
// shows while open says so.
func tvSheet(p *pal, key string, w float32, open func() bool, back func(), body func()) {
	ui.Show(open, func() {
		ui.Overlay(func() { // as Modal wants: the remote's arrows stay in it
			ui.Box().Key(key+"-scrim").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGBA(0, 0, 0, .55)),
				ui.Animate(&tvFade), style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0))).Modal().Children(func() {
				escAway(back)
				ui.Column().Key(key).Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Right(0), style.Width(w), style.Background(p.paper), style.BorderColor(p.hair2), style.Padding(tvTop+4+tvAir, tvX, tvTop, tvX-4), style.BorderWidth(0, 0, 0, 1),
					ui.Animate(&tvSlide), style.Enter(style.X(80), style.Opacity(0)), style.Exit(style.X(80), style.Opacity(0))).Children(body)
			})
		})
	})
}

// tvFade is how a scrim comes and goes; tvSlide how a panel slides in
// from the right, and a dialog rises.
var (
	tvFade  = ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}}
	tvSlide = ui.Transition{Opacity: true, Pose: true, Animation: ui.Snappy}
)

// tvPicker is a group's nodes over the page: its strategy as a row of
// cards, then its nodes one large row each, fastest first. OK on a node
// uses it; back closes the list.
func (u *UI) tvPicker(p *pal) {
	s := u.tvs()
	tvSheet(p, "tv-pick", 580, func() bool { return s.pick.Get() != "" }, u.tvBack, func() {
		ui.DynamicOn(s.pick.Get, func(rid string) {
			if rid != "" {
				u.tvPickerBody(p, rid)
			}
		})
	})
}

// tvPickerBody is group rid's list.
func (u *UI) tvPickerBody(p *pal, rid string) {
	r := func() RouteView { return u.route(rid) }
	ui.Row().Style(style.Gap(12), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(14), style.Height(14), style.Radius(radiusTag), style.Background(p.routeColor(rid)), style.NoShrink(true))
		disp(ui.Text(func() string { return r().Name }), p).Style(style.FontSize(tvNum), style.FontWeight(700), tvInk(p, p.ink), style.Grow(1), style.Basis(0), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
		ui.Show(func() bool { return u.pending("test:" + rid) }, func() {
			shimmer(ui.Text(i18n.T("正在测速…", "Testing…")).Style(style.FontSize(tvSmall), tvInk(p, p.mute)), true, p)
		})
	})
	ui.Text(i18n.T("按返回键关闭", "Press back to close")).Style(style.FontSize(tvSmall), tvInk(p, p.faint), style.Margin(2, 0, 0, 0), style.NoShrink(true))
	cur := func() string { return u.policyType(rid) }
	// Up from the nodes lands on the way chosen now (the radio group's
	// checked one).
	ui.Row().Key("tv-ways").Role(ui.RoleRadioGroup).Label(i18n.T("策略", "Strategy")).FocusGroup(ui.Horizontal).Style(style.Gap(4+tvAir), style.Wrap(true), style.Margin(12+tvAir, 0, 4+tvAir, 0), style.NoShrink(true)).Children(func() {
		for _, t := range policyTypes(rid) {
			key, label := t[0], t[1]
			on := func() bool { return cur() == key }
			b := ui.ButtonBase().Key("tv-policy:"+key).Style(style.Direction(style.Vertical), style.Height(46), style.Padding(0, 18), style.Radius(radiusPill), style.Align(style.Center), style.Justify(style.Center), style.Background(p.card)).Role(ui.RoleRadio).Checked(on).Label(label).OnClick(func() {
				// A TV's list has no draft to apply: at once, as before.
				u.setPolicyType(rid, key)
				u.applyDraft(rid)
			})
			tvFocusRoom(b, p)
			b.Children(func() {
				// The way chosen: in ink over a short rule, as a page's
				// name in the bar is; the others quieter.
				p.word(label).Style(style.FontSize(tvBody-1), style.NoWrap(true),
					style.FontWeight(func() style.Weight { return tvWeight(on()) }),
					tvInk(p, func() style.Color {
						if on() {
							return p.ink
						}
						return p.ink2
					}))
				tvRule(p, on).Style(style.Width(16), style.Height(2), style.Margin(3, 0, 0, 0))
			})
		}
	})
	ui.Show(func() bool { return u.policy(rid).Direct || u.following(rid) }, func() {
		ui.Text(func() string {
			if u.following(rid) {
				return i18n.T("这个分组和「其他流量」走同一个出口。", "This group goes the way Other goes.")
			}
			return i18n.T("这个分组的流量不经过节点。", "This group's traffic goes by no node.")
		}).Style(style.FontSize(tvBody), tvInk(p, p.mute), style.Margin(12, 0, 0, 0))
	}, func() {
		// Wider than the rows by the focus's room on each side, so that a
		// row's capsule and its shadow (tvFocusRoom) are not cut at the
		// list's edge.
		ui.ScrollView().Key("tv-nodes").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Margin(2+tvAir, -40, 0, -40), style.Padding(0, 40)).Children(func() {
			nodes := func() []NodeView { return u.tvNodes(rid) }
			ui.Show(func() bool { return len(nodes()) == 0 }, func() {
				ui.Text(i18n.T("还没有节点：在「提供商」里从手机添加。", "No nodes yet: add some under Providers, from a phone.")).Style(style.FontSize(tvBody), tvInk(p, p.mute), style.Margin(12, 0, 0, 0))
			})
			// The list's focus starts on the node in use, or the first
			// while there is none; not on the rows that come later.
			start := true
			ui.ForStore(nodes, func(n NodeView) string { return n.Name }, func(n *ui.Store[NodeView]) {
				u.tvNodeRow(p, rid, n, start)
			})
			start = false
		})
	})
}

// tvNodes are the nodes group rid may use, the fastest on its target first,
// those untested after them and those that failed last. Followed.
func (u *UI) tvNodes(rid string) []NodeView {
	var out []NodeView
	for _, n := range u.snap.Get().Nodes {
		out = append(out, n.On(rid))
	}
	rank := func(n NodeView) int {
		switch {
		case n.Tested && n.Delay > 0:
			return 0
		case !n.Tested:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b NodeView) int {
		if c := cmp.Compare(rank(a), rank(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.Delay, b.Delay)
	})
	return out
}

// tvNodeRow is one node of group rid's list: its flag and name, where it
// is, and its delay; the one in use marked. start: the list is being
// opened, and the focus starts on the node in use (or the first).
func (u *UI) tvNodeRow(p *pal, rid string, n *ui.Store[NodeView], start bool) {
	name := n.Peek().Name
	on := func() bool { r := u.route(rid); return r.Node == n.Get().Name && r.Broken == "" }
	u.see(name, u.snap.Peek().route(rid).Main.URL)
	b := ui.ButtonBase().Key("tv-node:"+name).Style(style.Direction(style.Horizontal), style.MinHeight(58), style.Padding(8, 18), style.Gap(14), style.Radius(p.r(radiusPanel)), style.Align(style.Center), style.Margin(0, 0, 4+tvAir/2, 0),
		style.When(on, style.Background(p.card))).
		Label(func() string { return n.Get().Display }).Role(ui.RoleRadio).Checked(on).OnClick(func() {
		if u.app == nil { // a test's or demo's UI, with no app behind it
			return
		}
		u.do(func() error { return u.app.selectNode(rid, name) })
	})
	tvFocusRoom(b, p)
	if start {
		r, list := u.snap.Peek().route(rid), ui.Untrack(func() []NodeView { return u.tvNodes(rid) })
		if r.Node == name && r.Broken == "" || r.Node == "" && len(list) > 0 && list[0].Name == name {
			b.AutoFocus()
		}
	}
	b.Children(func() {
		// Made anew as the node's place (its flag) changes.
		ui.DynamicOn(func() string { return nodeFlag(n.Get()) }, func(string) {
			flagged(p, n.Peek(), tvBody+2, func() {
				p.wordOf(func() string { return n.Get().Display }).Style(style.FontSize(tvBody+2), tvInk(p, p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0),
					style.FontWeight(func() style.Weight { return tvWeight(on()) }))
			}).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		})
		ui.Show(on, func() {
			// In use: the theme's dot and the words.
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(radiusTag), style.Background(p.accentLine), style.NoShrink(true))
				ui.Text(i18n.T("正在使用", "In use")).Style(style.FontSize(tvSmall), style.FontWeight(600), tvInk(p, p.ink2), style.NoWrap(true))
			})
		})
		ui.DynamicOn(func() string {
			switch nv := n.Get(); {
			case !nv.Tested:
				return "untested"
			case nv.Delay <= 0:
				return "failed:" + fmtDelay(nv)
			}
			return "ms"
		}, func(k string) {
			switch {
			case k == "untested":
				ui.Text("—").Style(style.FontSize(tvBody), tvInk(p, p.faint), style.NoShrink(true))
			case strings.HasPrefix(k, "failed:"): // timed out or refused: in words, in any skin
				failTag(p, strings.TrimPrefix(k, "failed:"), tvSmall).Style(style.NoShrink(true))
			default:
				ui.RichText(func() {
					ui.Text(func() string { return fmt.Sprint(n.Get().Delay) }).Style(style.FontSize(tvBody+2), style.FontWeight(700),
						style.TextColor(func() style.Color { nv := n.Get(); return delayColor(p, nv.Delay, nv.Tested) }))
					ui.Text(" ms").Style(style.FontSize(tvSmall), style.TextColor(p.mute))
				}).Style(style.FontFeatures("tnum"), style.NoWrap(true), style.NoShrink(true))
			}
		})
	})
}

// ---- The desktop's pages ----

// tvFullLink is the last row of a TV page: the desktop's own page for it,
// with every detail the TV's leaves out.
func (u *UI) tvFullLink(p *pal, label string) {
	page := u.page.Peek()
	key := "tv-full:" + page
	b := ui.ButtonBase().Key(key).Style(style.Direction(style.Horizontal), style.Height(62), style.Padding(0, 22), style.Gap(14), style.Radius(p.r(tvCardR)), style.Align(style.Center), style.Margin(tvGap+10, 0, 0, 0), style.BorderWidth(1), style.BorderColor(p.hair2)).
		Label(label).OnClick(func() { u.tvs().full.Set(page) })
	tvFocusRoom(b, p)
	u.tvRefocus(b, key)
	sub := i18n.T("桌面版的完整页面，每个功能都在这里", "The desktop's full page: every feature is here")
	if page == "settings" { // the TV's own pages (ui_tv_settings.go)
		sub = i18n.T("每一项设置，都能用遥控器改", "Every setting, each changed by the remote")
	}
	b.Children(func() {
		ui.Column().Style(style.Gap(1), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			p.word(label).Style(style.FontSize(tvBody), style.FontWeight(700), tvInk(p, p.ink), style.NoWrap(true))
			ui.Text(sub).Style(style.FontSize(tvNote), tvInk(p, p.mute), style.SingleLine(true), style.Ellipsis("…"))
		})
		ui.Text("›").Style(style.FontSize(26), style.FontWeight(300), tvInk(p, p.mute), style.NoShrink(true))
	})
}

// tvFull is the desktop's page for page, as a tablet has it, under the
// TV's bar: back leaves it.
func (u *UI) tvFull(p *pal, page string) {
	ui.Column().Key("tv-full").Style(style.Width(style.Fill), style.Height(style.Fill), style.BorderColor(p.hair2), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		switch page {
		case "activity":
			u.activityPage(p)
		case "providers":
			u.providersPage(p)
		case "settings":
			u.tvSettingsAll(p) // the TV's own, not the desktop's window (ui_tv_settings.go)
		default:
			u.homePage(p)
		}
	})
}

// ---- A phone's code ----

// tvOpenFrom opens the phone's code (tvOpen) from the row key.
func (u *UI) tvOpenFrom(key string, settings bool) {
	u.tvs().recvFrom = key
	u.tvOpen(settings)
}

// tvRecvView is the phone's code over the page, on a TV: the code large
// beside the address and what to do with it, in the skin's colors; back
// or 关闭 closes it.
func (u *UI) tvRecvView(p *pal, title func() string) {
	t := u.tv()
	shut := func() { t.open.Set(false) }
	tvDialog(p, "tv-recv", t.open.Get, shut, func() {
		u.tvTicker(t)
		ui.Row().Style(style.Gap(30), style.Align(style.Center)).Children(func() {
			t.code(p, 260, 12, 16)
			ui.Column().Style(style.Gap(12), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				disp(ui.Text(title), p).Style(style.FontSize(tvHead), style.FontWeight(700), tvInk(p, p.ink))
				ui.Text(t.say).Style(style.FontSize(tvSmall), style.LineHeight(leadText), tvInk(p, p.mute))
				ui.Show(t.live, func() {
					ui.Text(t.url).Key("tv-url").Style(style.FontSize(tvBody+2), style.FontWeight(700), style.FontFeatures("tnum"), tvInk(p, p.ink), style.Padding(8, 12), style.Radius(p.r(radiusCard)), style.Background(p.card))
				})
				ui.Text(t.statusText).Key("tv-status").Style(style.FontSize(tvSmall), style.LineHeight(leadText), tvInk(p, t.statusColor(p)))
			})
		})
		ui.Row().Style(style.Gap(12)).Children(func() {
			ui.Spacer()
			ui.Show(t.again, func() {
				tvDialogButton(p, "tv-again", i18n.T("重新开始", "Start again"), false, func() { u.tvStart(t.settings, false) })
			})
			tvDialogButton(p, "tv-close", i18n.T("关闭", "Close"), false, shut).AutoFocus()
		})
	})
}
