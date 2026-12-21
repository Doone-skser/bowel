package main

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// The activity page at a phone's width (onPhone): one column, rows of two
// lines a finger can tap, what a desktop row opens into in a sheet. The top
// holds the title, the numbers and 连接 / 日志 / 设备 as tabs; what is done
// sits at the bottom, over the tab bar, in the thumb's reach: the
// conditions in force, the search, 筛选, 测试 and 实时. Everything the desktop's page
// does has its place: the filter by field, the status, level and online
// views and the sort (the filter sheet), the address tester (a sheet),
// 全部断开, 导出 and 清除筛选 (the result's line).

// actPhonePad is the page's margin at a phone's width.
const actPhonePad = 16

// actPhoneSrc is tab's filter on a phone.
func (u *UI) actPhoneSrc(tab string) *actSrc {
	switch tab {
	case actTabDevs:
		return u.actDevSrc()
	case actTabLogs:
		return u.actLogSrc()
	}
	return u.actPhoneConnSrc()
}

func (u *UI) actPhonePage(p *pal) {
	a := &u.act
	// A sheet belongs to its tab, and to the page: leaving either puts it away.
	ui.Watch(a.tab.Get, func(tab, _ string) {
		if tab != actTabConns {
			a.open.Set("")
			a.connSheet.Set(false)
			a.testSheet.Set(false)
		}
		if tab != actTabLogs {
			a.logOpen.Set(0)
			a.logSheet.Set(false)
		}
	})
	ui.OnCleanup(func() {
		a.open.Set("")
		a.logOpen.Set(0)
		a.pop.Set(false)
		a.testSheet.Set(false)
	})
	// The head is what is seen: the title, the numbers and the tabs. What
	// is done is at the bottom, over the tab bar, where the thumb is: the
	// filter's conditions, the search and its tools. The list takes the
	// room between, so the bottom never covers it.
	ui.Column().Key("act-phone").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		u.actPhoneHead(p, func() {
			ui.DynamicOn(a.tab.Get, func(tab string) {
				s := u.actPhoneSrc(tab)
				switch tab {
				case actTabDevs:
					actResultLine(p, s, func() int { return len(u.actDevices()) }, i18n.T("台设备", "devices"), nil, nil)
				case actTabLogs:
					lines := ui.NewMemoFunc(a.filteredLogs, nil)
					actResultLine(p, s, func() int { return len(lines.Get()) }, i18n.T("行日志", "log lines"), func() {
						label := func() string {
							return fmt.Sprintf(i18n.T("导出这 %d 行", "Export these %d lines"), len(lines.Get()))
						}
						b := ui.ButtonBase().Key("export").Label(label)
						col := ctlFrame(b, p, ctlPlain, ctlM)
						b.Disabled(func() bool { return len(lines.Get()) == 0 }).Style(style.NoShrink(true)).
							OnClick(func() { u.actExportLogs(lines.Peek()) }).Children(func() { ctlWord(p, label, col, 500) })
					}, nil)
				default:
					u.actResultHead(p)
				}
			})
		})
		ui.Show(func() bool { return u.tick.Get().AppsUnknown }, func() {
			ui.Text(appsUnknownNote()).Style(style.FontSize(phoneTextLabel), style.TextColor(p.signal), style.Padding(8, actPhonePad, 0, actPhonePad))
		})
		ui.Column().Key("act-list").Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
			ui.DynamicOn(a.tab.Get, func(tab string) {
				switch tab {
				case actTabDevs:
					u.actPhoneDevList(p)
				case actTabLogs:
					u.actPhoneLogList(p)
				default:
					u.actPhoneConns(p)
				}
			})
		})
		ui.DynamicOn(a.tab.Get, func(tab string) { u.actPhoneDock(p, u.actPhoneSrc(tab)) })
	})
	ui.DynamicOn(a.tab.Get, func(tab string) { u.actPhoneFilterSheet(p, u.actPhoneSrc(tab)) })
	u.actPhoneConnSheet(p)
	u.actPhoneLogSheet(p)
	u.actPhoneTestSheet(p)
}

// actPhoneConnSrc is the connections' filter on a phone: the desktop's,
// and 规则, the rule a connection matched, which the phone's filter sheet
// offers as a group of its own.
func (u *UI) actPhoneConnSrc() *actSrc {
	s := u.actConnSrc()
	s.fields = append(s.fields, actRuleField)
	return s
}

// actPhoneHead is the page's head: its title and the errors not seen, the
// traffic, and the result's line (how many, 全部断开 or 导出, 清除筛选).
func (u *UI) actPhoneHead(p *pal, result func()) {
	a := &u.act
	ui.Column().Style(style.Padding(0, actPhonePad, 0, actPhonePad), style.BorderColor(p.hair), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MinHeight(40)).Children(func() {
			// The tabs' one title: as big, and as high, as 提供商's and 设置's.
			phoneTitle(p, i18n.T("活动", "Activity")).Style(style.Padding(space3, 0, space1, 0), style.NoWrap(true))
			ui.Spacer()
			ui.Show(func() bool { return a.newErrors() > 0 && !a.logTab() }, func() {
				label := func() string {
					if n := a.newErrors(); n != 1 {
						return fmt.Sprintf(i18n.T("%d 条错误", "%d errors"), n)
					}
					return i18n.T("1 条错误", "1 error")
				}
				// A chip, tinted with the signal's color: a thing to tap, not a
				// link. Its face is ctlM; the press takes a finger's height.
				e := ui.ButtonBase().Key("errors").Group().Style(style.Height(ctlTouch), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
					Label(i18n.T("打开日志，只看错误", "Open the log, errors only")).OnClick(a.showErrors)
				e.Children(func() {
					ui.Row().Style(style.Height(ctlM), style.Gap(6), style.Align(style.Center), style.Padding(0, 8, 0, 10), style.Radius(p.r(radiusPill)),
						style.Background(p.paper.Mix(p.signal, .12)), style.GroupPressed(style.Background(p.paper.Mix(p.signal, .2)))).Children(func() {
						ui.Box().Style(style.Width(6), style.Height(6), style.Radius(p.r(radiusPill)), style.Background(p.signal))
						ui.Text(label).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.signal), style.NoWrap(true))
						phoneChevron(p.signal, false).Style(style.Width(12), style.Height(12))
					})
				})
			})
		})
		sub := func() string {
			s := u.actTraffic()
			if a.devTab() {
				s = fmt.Sprintf(i18n.T("%d / %d 台设备在线 · ", "%d / %d devices online · "), u.actOnline(), len(u.snap.Get().Devices)) + s
			}
			return s
		}
		ui.Text(sub).Style(style.FontSize(phoneTextMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.Ellipsis("…"), style.Margin(0, 0, space1, 0))
		u.actPhoneTabs(p)
	})
	// What the tab shows, in a line over its list: how many, and what can
	// be done with them.
	ui.Column().Style(style.Padding(space3, actPhonePad, 0, actPhonePad)).Children(result)
}

// actPhoneTabs are 连接 / 日志 / 设备 as the head's tabs: words, the one
// open in ink over a bar of the accent sitting on the head's line, the
// others quieter.
func (u *UI) actPhoneTabs(p *pal) {
	a := &u.act
	type tab struct {
		id    string
		label func() string
	}
	tabs := []tab{
		{actTabConns, func() string { return i18n.T("连接", "Connections") }},
		{actTabLogs, func() string { return i18n.T("日志", "Log") }},
	}
	if gatewaySupported() {
		tabs = append(tabs, tab{actTabDevs, func() string { return fmt.Sprintf(i18n.T("设备 %d", "Devices %d"), u.actOnline()) }})
	}
	ui.Row().Key("act-src").Style(style.Gap(space1), style.Margin(0, -space2)).Role(ui.RoleTabList).Children(func() {
		for _, t := range tabs {
			sel := func() bool { return a.tab.Get() == t.id }
			b := ui.ButtonBase().Key("tab:"+t.id).Group().Style(style.Direction(style.Vertical), style.Align(style.Center), style.Justify(style.End), style.Height(phoneTap), style.Padding(0, space2)).
				Role(ui.RoleTab).AccessSelected(sel).Label(t.label)
			picked(b, p, sel).OnClick(func() {
				if a.tab.Peek() != t.id {
					a.tab.Set(t.id)
					a.pop.Set(false)
				}
			}).Children(func() {
				p.wordOf(t.label).Style(style.FontSize(phoneTextRow), style.FontWeight(500), style.TextColor(p.mute), style.GroupPressed(style.TextColor(p.ink2)),
					style.When(sel, style.FontWeight(600), style.TextColor(p.ink), style.GroupPressed(style.TextColor(p.ink))),
					style.NoWrap(true), style.Grow(1), style.Padding(space2, 0, 0, 0), style.AlignSelf(style.Center))
				ui.Box().Style(style.Height(2), style.Width(style.Fill), style.Radius(p.r(radiusMark)), style.Margin(space1, 0, -1, 0), style.When(sel, style.Background(p.ink)))
			})
		}
	})
}

// actDockFade is how the dock's buttons go as the search takes their room,
// and come back.
func actDockFade() style.Attr {
	return style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: actDockTurn, Ease: ui.EaseOut}, Opacity: true}),
		style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)))
}

// actPhoneDock is the bottom of the page: the conditions in force, and the
// search with 筛选, 测试 and 实时.
func (u *UI) actPhoneDock(p *pal, s *actSrc) {
	a := &u.act
	ui.Column().Key("act-dock").Style(style.NoShrink(true), style.Background(p.paper), style.BorderColor(p.hair), style.Padding(8, 0, 8, 0), style.Gap(8), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Show(func() bool { return u.actPhoneFiltered(s) }, func() {
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Key(s.key + "pchips").Children(func() {
				ui.Row().Style(style.Gap(8), style.Padding(0, actPhonePad), style.Align(style.Center)).Children(func() { u.actPhoneInForce(p, s) })
			})
		})
		ui.Row().Style(style.Gap(8), style.Padding(0, actPhonePad), style.Align(style.Center)).Children(func() {
			// Searching, the field takes the row: 筛选, 测试 and 实时 fade
			// out and give it their room over 200 ms, and 取消 comes in;
			// 取消, or the focus gone, puts them back, the words kept.
			field := ui.Row().Key(s.key+"pbar").Style(style.Gap(8), style.Align(style.Center), style.MinHeight(44), style.Padding(0, 6, 0, 12), style.Radius(p.r(radiusPanel)), style.Background(p.paper2), style.Grow(1), style.Basis(0), style.MinWidth(0),
				style.When(a.searching.Get, style.BorderColor(p.ink2)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: actDockTurn, Ease: ui.EaseOut}, Width: true}))
			field.Children(func() {
				ui.Icon(actSearchIcon).Style(style.Width(19), style.Height(19), style.NoShrink(true), style.TextColor(p.mute)).AccessHidden(true)
				// 取消 makes the field anew (qGen), which drops the focus and
				// the keyboard with it.
				ui.DynamicOn(a.qGen.Get, func(int) {
					in := u.actFilterInput(p, s)
					ui.Watch(in.Focused, func(on, _ bool) { a.searching.Set(on) })
				})
				ui.Show(func() bool { return s.q.Get() != "" }, func() {
					// A finger's square, out to the field's edge.
					x := ui.ButtonBase().Key(s.key+"pq-x").Style(style.Width(ctlTouch), style.Height(ctlTouch), style.Margin(0, -6, 0, 0), style.NoShrink(true), style.Radius(p.r(ctlTouch/2)), style.Justify(style.Center), style.Align(style.Center)).
						Label(i18n.T("清空搜索", "Clear the search")).OnClick(func() { s.q.Set("") })
					x.Children(func() {
						ui.Text("×").Style(style.FontSize(phoneTextHead), style.TextColor(p.mute))
					})
				})
			})
			ui.Show(a.searching.Get, func() {
				cancel := ui.ButtonBase().Key(s.key+"pq-cancel").Group().Style(style.MinHeight(44), style.Padding(0, 4), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), actDockFade()).
					Label(i18n.T("取消搜索", "Cancel the search")).
					OnClick(func() {}) // it acts on the press (OnPressInside, below)
				cancel.OnPressInside(func() {
					// At the press, before whoever takes the tap (the
					// suggestions' popup, the field losing its focus): a new
					// field, so that the focus and the keyboard go.
					a.searching.Set(false)
					a.qGen.Set(a.qGen.Peek() + 1)
				})
				cancel.Children(func() {
					p.word(i18n.T("取消", "Cancel")).Style(style.FontSize(phoneTextBody), style.FontWeight(600), style.TextColor(p.ink), style.GroupPressed(style.TextColor(p.mute)), style.NoWrap(true))
				})
			}, func() {
				// 筛选 counts the words searched for too, so that a search
				// kept, the field narrow again, still shows.
				n := func() int {
					n := u.actPhoneFilterCount(s)
					if s.q.Get() != "" {
						n++
					}
					return n
				}
				any := func() bool { return n() > 0 }
				fl := ui.ButtonBase().Key(s.key+"pfilter").Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Justify(style.Center), style.MinHeight(44), style.MinWidth(44), style.Padding(0, 12), style.Radius(p.r(radiusPanel)), style.Background(p.paper2), style.NoShrink(true),
					style.When(any, style.Background(p.ink)), actDockFade()).Label(i18n.T("筛选", "Filter")).
					OnClick(func() {
						a.popField.Set("")
						a.popPill.Set(false)
						a.popQ.Set("")
						a.popNeg.Set(false)
						a.pop.Set(true)
					})
				fl.Children(func() {
					word := style.Of(style.TextColor(p.ink), style.When(any, style.TextColor(p.paper)))
					p.word(i18n.T("筛选", "Filter")).Style(style.FontSize(phoneTextNote), style.FontWeight(600), word, style.NoWrap(true))
					ui.Show(any, func() {
						ui.Text(func() string { return strconv.Itoa(n()) }).Style(style.FontSize(phoneTextLabel), style.FontWeight(600), style.FontFeatures("tnum"), word)
					})
				})
				// The tester has nothing to test against a provider's routing.
				if s.key == "" {
					ui.Show(func() bool { return u.snap.Get().Imported == nil }, func() {
						actPhoneIconBtn(p, i18n.T("测试", "Test"), i18n.T("测试一个地址走哪个路由", "Test where an address goes")).
							Key("test").Style(actDockFade()).OnClick(func() { a.testSheet.Set(true) })
					})
				}
				u.actPhoneLive(p)
			})
		})
	})
}

// actSearchIcon and actPlayIcon are the dock's marks: the search field's
// magnifying glass, and 已暂停's play.
var (
	actSearchIcon = icon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>`)
	actPlayIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.5-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z"/></svg>`))
)

// actLiveTurn is how 实时 and 已暂停 turn into each other.
const actLiveTurn = 150 * time.Millisecond

// actDockTurn is how long the search takes to widen over the dock's row,
// and the buttons it covers to go and come back (actDockFade).
const actDockTurn = 200 * time.Millisecond

// actPhoneLive is 实时 / 已暂停 as one 44pt button, like 筛选 and 测试 by
// it: live, a green dot breathing and 实时; paused, a play mark and 已暂停.
// A tap shows as it lands, and the one turns into the other over 150 ms.
func (u *UI) actPhoneLive(p *pal) {
	a := &u.act
	label := func() string {
		if a.paused.Get() {
			return i18n.T("已暂停，点按继续", "Paused, tap to resume")
		}
		return i18n.T("实时，点按暂停", "Live, tap to pause")
	}
	b := ui.ButtonBase().Key("pause").Style(style.Direction(style.Horizontal), style.Gap(7), style.Align(style.Center), style.Justify(style.Center), style.MinHeight(44), style.MinWidth(44), style.Padding(0, 12), style.Radius(p.r(radiusPanel)), style.Background(p.paper2), style.NoShrink(true),
		style.BorderWidth(0), style.When(a.paused.Get, style.BorderWidth(1), style.BorderColor(p.hair)),
		style.Pressed(style.Background(p.hair2), style.Scale(.96)),
		// It fades with the dock's other buttons as the search takes the row.
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: actLiveTurn}, Colors: true, Opacity: true, Width: true, Pose: true, ExitDuration: actDockTurn}),
		style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0))).
		Label(label).Checked(func() bool { return !a.paused.Get() }).
		OnClick(func() { a.paused.Set(!a.paused.Peek()) })
	in := style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: actLiveTurn}, Opacity: true, Pose: true}), style.Enter(style.Opacity(0), style.Y(3)))
	b.Children(func() {
		ui.Show(a.paused.Get, func() {
			ui.Row().Key("paused").Style(style.Gap(6), style.Align(style.Center), in).Children(func() {
				ui.Icon(actPlayIcon).Style(style.Width(14), style.Height(14), style.TextColor(p.ink2))
				p.word(i18n.T("已暂停", "Paused")).Style(style.FontSize(phoneTextNote), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true))
			})
		}, func() {
			ui.Row().Key("live").Style(style.Gap(7), style.Align(style.Center), in).Children(func() {
				actBreathingDot(p.good)
				p.word(i18n.T("实时", "Live")).Style(style.FontSize(phoneTextNote), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
			})
		})
	})
}

// actBreathingDot is a dot that breathes: its halo swells and fades every
// 1.6 s, painted only (no build), at 15 frames a second, and still when
// the system or the skin asks for less motion.
func actBreathingDot(col style.Color) {
	ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true)).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		if skinMoves(pt) {
			t := float64(pt.Now().UnixMilli()%1600) / 1600
			k := float32(.5 - .5*math.Cos(2*math.Pi*t)) // 0 → 1 → 0
			var halo ui.Path
			pt.FillPath(halo.Circle(cx, cy, 4+3*k), col.Alpha(.5*(1-k)+.08))
			pt.AnimationFrameRate(15)
		}
		var dot ui.Path
		pt.FillPath(dot.Circle(cx, cy, 4), col)
	})
}

// actPhoneIconBtn is a 44pt button of the phone's dock, with a word in it.
func actPhoneIconBtn(p *pal, word, label string) ui.Element {
	b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Center), style.MinHeight(44), style.MinWidth(44), style.Padding(0, 12), style.Radius(p.r(radiusPanel)), style.Background(p.paper2), style.NoShrink(true)).Label(label)
	return b.Children(func() {
		p.word(word).Style(style.FontSize(phoneTextNote), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
	})
}

// actPhoneCondChip is field's condition as a chip: a tap opens the filter
// sheet at its field, × takes it out.
func (u *UI) actPhoneCondChip(p *pal, s *actSrc, field string) {
	a := &u.act
	f := s.field(field)
	what := func() string {
		op := i18n.T("是", "is")
		if cd := s.cond(field); cd != nil && cd.Neg {
			op = i18n.T("不是", "is not")
		}
		return actPhoneFieldTitle(f) + " " + op
	}
	value := func() string {
		var labels []string
		if cd := s.cond(field); cd != nil {
			for _, v := range cd.Values {
				labels = append(labels, s.optLabel(field, v))
			}
		}
		if len(labels) > 2 {
			return strings.Join(labels[:2], "、") + fmt.Sprintf(" +%d", len(labels)-2)
		}
		return strings.Join(labels, "、")
	}
	actPhoneRemovable(p, what, value, func() { a.popField.Set(field); a.pop.Set(true) }, func() { s.setCond(field) }).Key("cond:" + field)
}

// actPhoneRemovable is a chip of what is in force: what, the value, and ×.
func actPhoneRemovable(p *pal, what, value func() string, open, remove func()) ui.Element {
	// Its face is provChipH; it and its × take a finger's height.
	chip := ui.Row().Style(style.Align(style.Center), style.NoShrink(true), style.MaxWidth(280))
	touchFace(chip, provChipH, p.ink, style.Color{}, 0, p.r(provChipH/2))
	return chip.Children(func() {
		b := ui.ButtonBase().Key("edit").Style(style.Direction(style.Horizontal), style.Gap(5), style.Align(style.Center), style.Padding(0, 2, 0, 13), style.Height(style.Fill), style.Shrink(1), style.MinWidth(0)).
			Label(func() string { return what() + " " + value() }).OnClick(open)
		b.Children(func() {
			p.wordOf(what).Style(style.FontSize(phoneTextMeta), style.TextColor(p.paper.Alpha(.7)), style.NoWrap(true))
			p.lab(ui.Text(value)).Style(style.FontSize(phoneTextNote), style.FontWeight(600), style.TextColor(p.paper), style.NoWrap(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
		})
		x := ui.ButtonBase().Key("x").Style(style.Width(ctlTouch), style.Height(ctlTouch), style.Margin(0, 0, 0, -4), style.Justify(style.Center), style.Align(style.Center)).
			Label(func() string { return i18n.T("去掉", "Remove") + " " + what() }).OnClick(remove)
		x.Children(func() {
			ui.Text("×").Style(style.FontSize(phoneTextRow), style.TextColor(p.paper.Alpha(.8)))
		})
	})
}

// fixedWord is the binding of a word that does not change.
func fixedWord(s string) func() string { return func() string { return s } }

// actSortChanged says whether the connections are not in the first order,
// the rate's, largest first.
func (a *activityUI) actSortChanged() bool {
	by := a.sort.Get()
	return by != "" && by != "rate" || a.asc.Get()
}

// actPhoneInForce are the chips of what narrows the list now: the view
// when it is not the first, the sort when it is not the first, and each
// condition.
func (u *UI) actPhoneInForce(p *pal, s *actSrc) {
	a := &u.act
	open := func() { a.popField.Set(actDimView); a.pop.Set(true) }
	status := fixedWord(i18n.T("状态", "Status"))
	switch {
	case s.key == "dev-":
		ui.Show(func() bool { return a.devSt.Get() != 0 }, func() {
			actPhoneRemovable(p, status, func() string { return actDevViewLabels(0, 0)[a.devSt.Get()] }, open, func() { a.devSt.Set(0) }).Key("view")
		})
	case s.key == "log-":
		ui.Show(func() bool { return a.level.Get() != 0 }, func() {
			level := func() string { l := actLevels[a.level.Get()]; return i18n.T(l.zh, l.en) }
			actPhoneRemovable(p, fixedWord(i18n.T("级别", "Level")), level, open, func() { a.level.Set(0) }).Key("view")
		})
	default:
		ui.Show(func() bool { return a.status.Get() != 0 }, func() {
			actPhoneRemovable(p, status, func() string { return actStatusWords()[a.status.Get()] }, open, func() { a.status.Set(0) }).Key("view")
		})
		ui.Show(a.actSortChanged, func() {
			actPhoneRemovable(p, fixedWord(i18n.T("排序", "Sort")), func() string { return actSortLabel(a.sort.Get(), a.asc.Get()) },
				func() { a.popField.Set(actDimSort); a.pop.Set(true) }, func() { a.sort.Set(""); a.asc.Set(false) }).Key("sort")
		})
	}
	fields := func() []string {
		var out []string
		for _, cd := range s.conds.Get() {
			if s.has(cd.Field) {
				out = append(out, cd.Field)
			}
		}
		return out
	}
	ui.For(fields, func(f string) string { return f }, func(f string) { u.actPhoneCondChip(p, s, f) })
}

// actPhoneFiltered says whether anything of actPhoneInForce is.
func (u *UI) actPhoneFiltered(s *actSrc) bool { return u.actPhoneFilterCount(s) > 0 }

// actPhoneFilterCount is how many things narrow the list now: 筛选's number.
func (u *UI) actPhoneFilterCount(s *actSrc) int {
	a := &u.act
	n := 0
	for _, cd := range s.conds.Get() {
		if s.has(cd.Field) {
			n++
		}
	}
	switch s.key {
	case "dev-":
		if a.devSt.Get() != 0 {
			n++
		}
	case "log-":
		if a.level.Get() != 0 {
			n++
		}
	default:
		if a.status.Get() != 0 {
			n++
		}
		if a.actSortChanged() {
			n++
		}
	}
	return n
}

// actStatusWords are the connections' statuses, as the status control names them.
func actStatusWords() []string {
	return []string{i18n.T("活跃", "Active"), i18n.T("已关闭", "Closed"), i18n.T("失败", "Failed"), i18n.T("已拦截", "Blocked"), i18n.T("全部", "All")}
}

// actDevViewLabels are 全部, 在线 and 离线, with their counts when all > 0.
func actDevViewLabels(all, on int) []string {
	if all == 0 && on == 0 {
		return []string{i18n.T("全部", "All"), i18n.T("在线", "Online"), i18n.T("离线", "Offline")}
	}
	return actDevCountLabels(all, on)
}

// actDevCountLabels are 全部, 在线 and 离线 with their counts, 0 too: the
// desktop's filter counts no device as it counts some.
func actDevCountLabels(all, on int) []string {
	return []string{fmt.Sprintf(i18n.T("全部 %d", "All %d"), all), fmt.Sprintf(i18n.T("在线 %d", "Online %d"), on), fmt.Sprintf(i18n.T("离线 %d", "Offline %d"), all-on)}
}

// actSortLabel is the sort in words, its direction an arrow.
func actSortLabel(key string, asc bool) string {
	return actSortTitle(key) + map[bool]string{true: " ↑", false: " ↓"}[asc]
}

// actSortTitle is the name of the column the rows are sorted by.
func actSortTitle(key string) string {
	if key == "" {
		key = "rate"
	}
	for _, col := range actCols {
		if col.sort == key {
			return actColTitle(col)
		}
	}
	return key
}

// actPhoneSortMark is the order the connections are in, at the end of the
// result's line: the column's name and its arrow in ink, as the desktop's
// head marks the column it sorts by. A tap opens the sort in the filter
// sheet, where it changes.
func (u *UI) actPhoneSortMark(p *pal) {
	a := &u.act
	// A finger's height, its room taken from the line's padding.
	b := ui.ButtonBase().Key("sortmark").Style(style.Direction(style.Horizontal), style.Gap(3), style.Align(style.Center), style.MinHeight(phoneTap), style.Margin(-8, 0), style.Padding(0, 0, 0, space2), style.NoShrink(true)).
		Label(func() string { return i18n.T("排序：", "Sorted by ") + actSortLabel(a.sort.Get(), a.asc.Get()) }).
		OnClick(func() { a.popField.Set(actDimSort); a.pop.Set(true) })
	// Its mark is made again as the order changes; pressed, it is quieter.
	b.Style(style.Pressed(style.Opacity(.7)))
	b.Children(func() {
		ui.DynamicOn(func() string { return a.sort.Get() + "\x00" + strconv.FormatBool(a.asc.Get()) }, func(string) {
			tableHeadText(p, actSortTitle(a.sort.Peek()), p.ink)
			sortMark(a.asc.Peek(), p.ink)
		})
	})
}

// ---- Connections ----

func (u *UI) actPhoneConns(p *pal) {
	a := &u.act
	ui.Show(u.actIdle, func() {
		ui.Row().Style(style.Gap(10), style.Padding(8, actPhonePad), style.Background(p.hair2), style.Align(style.Center)).Children(func() {
			ui.Text(actIdleNote()).
				Style(style.FontSize(phoneTextMeta), style.TextColor(p.ink2), style.Grow(1), style.Basis(0), style.MinWidth(0))
			btn(p, i18n.T("去开启 →", "Turn on →")).Style(style.NoShrink(true)).OnClick(func() { u.page.Set("home") })
		})
	})
	// As the desktop's (hold): under a finger, or with a sheet open, the
	// rows keep their order, so the one about to be tapped stays put.
	rows := a.rows // this page's, not one a page made later sets
	hovered := ui.NewSignal(false)
	ui.Watch(func() bool { return len(rows.Get()) > 0 && (hovered.Get() || a.open.Get() != "") }, func(on, _ bool) { a.hold.Set(on) })
	devs := ui.NewMemoFunc(u.actDevNames, nil)
	// Before the list: with no rows the list still takes the room left, and
	// what came after it showed at the page's foot.
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Column().Key("empty").Style(style.Padding(48, 0), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Show(u.actNothing, func() {
				head := func() string {
					if u.trafficSeen() {
						return i18n.T("现在没有经过 Bowel 的连接", "No connections through Bowel right now")
					}
					return i18n.T("流量现在不经过 Bowel", "Traffic isn’t going through Bowel")
				}
				ui.Text(head).Style(style.FontSize(phoneTextHead), style.FontWeight(600), style.TextColor(p.ink2), style.TextAlign(style.Center))
				ui.Text(i18n.T("开启接管后，经过 Bowel 的连接会显示在这里。", "Turn on Takeover, and connections through Bowel show up here.")).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.TextAlign(style.Center))
				btn(p, i18n.T("去主控开启 →", "Turn on in Control →")).Style(style.Margin(10, 0, 0, 0)).OnClick(func() { u.page.Set("home") })
			}, func() {
				ui.Text(i18n.T("没有符合条件的连接", "No matching connections")).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute))
			})
		})
	})
	list := ui.List(rows, func(cn Conn) string { return cn.ID }, func(cn Conn, _ ui.ListRow) { u.actPhoneConnRow(p, cn, devs.Get) }).
		MoveAnimation(motion). // as the desktop's table: rows glide as they sort again
		Style(style.Grow(1), style.Padding(0, actPhonePad, 16, actPhonePad))
	list.Key("pconns").OnHover(hovered.Set)
	// Keep the scroll position when a rate change moves the top row.
	list.KeepOffset(true)
}

// actPhoneConnRow is a connection in two lines: the host and its traffic;
// the route and exit, and the rule it matched. A tap opens its sheet. The
// row is made anew as the connection changes (List).
func (u *UI) actPhoneConnRow(p *pal, cn Conn, devs func() map[string]string) {
	a := &u.act
	id := cn.ID
	host := actHost(cn)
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
	// The whole host, route and rule are in the row's sheet, a tap away.
	ui.DynamicOn(func() bool { return a.open.Get() == id }, func(open bool) {
		row := tableRowRule(ui.ButtonBase().Key(id).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(4), style.Padding(tableRowYTouch, 0), style.MinHeight(58)), p).
			Label(cn.App + " " + actTarget(cn)).OnClick(func() { a.open.Set(id) })
		tableRowOpenTouch(row, p, open)
		row.Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusTag)), style.Background(dot), style.NoShrink(true))
				hostCol := ink
				if cn.Status == "failed" {
					hostCol = p.signal
				}
				actClip(ui.RichText(func() {
					ui.Text(host).Style(style.FontSize(phoneTextBody), style.FontWeight(600), style.TextColor(hostCol))
					ui.Textf(":%d", cn.Port).Style(style.FontSize(phoneTextLabel), style.TextColor(p.mute))
				})).
					Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0))
				// What it moves, by the host: the number the eye looks for.
				var right string
				col := ink2
				switch {
				case cn.Status == "failed":
					right, col = i18n.T("失败", "Failed"), p.signal
				case cn.Status == "blocked":
					right, col = i18n.T("已拦截", "Blocked"), p.warn
				case cn.Status == "active" && cn.DownRate+cn.UpRate > 0:
					right, col = fmtRate(cn.DownRate+cn.UpRate), ink
				default:
					right = "↓ " + fmtBytes(cn.Down) + " ↑ " + fmtBytes(cn.Up)
				}
				cellNum(right, 14, col).Style(style.FontWeight(600), style.NoShrink(true))
			})
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(0, 0, 0, 15)).Children(func() {
				swatch(p.routeColor(cn.Route), 8).Style(style.NoShrink(true))
				// The device's and the route's names follow the snapshot.
				spans := func() []ui.Span {
					var spans []ui.Span
					if d, ok := devs()[cn.Source]; ok {
						spans = append(spans, ui.Span{Text: "LAN " + d + " · ", Style: style.Of(style.FontSize(phoneTextMeta), style.TextColor(p.mute))})
					}
					spans = append(spans, ui.Span{Text: u.actRouteName(cn), Style: style.Of(style.FontSize(phoneTextMeta), style.TextColor(ink2))})
					if cn.Status == "failed" {
						msg := actShortErr(cn.Error)
						if cn.Node != "" {
							msg = cn.Node + " " + msg
						}
						spans = append(spans, ui.Span{Text: " · " + msg, Style: style.Of(style.FontSize(phoneTextMeta), style.TextColor(p.signal))})
					} else if actNode(cn) != "" && (cn.Node != "" || cn.Status == "blocked" || !u.route(cn.Route).Direct) {
						spans = append(spans, ui.Span{Text: " · " + actNode(cn), Style: style.Of(style.FontSize(phoneTextMeta), style.TextColor(ink2))})
					}
					return spans
				}
				actClip(ui.Spans(spans)).Style(style.Shrink(1), style.MinWidth(0))
				// The rule it matched, quieter, after where it went.
				actClip(ui.Text(func() string { return u.actRuleWord(cn) }).Style(style.FontSize(phoneTextLabel), style.TextColor(p.mute))).Style(style.Grow(1), style.Shrink(2), style.Basis(0), style.MinWidth(0), style.TextAlign(style.End))
			})
		})
	})
}

// actShownConn is the connection open, as it is now, or nil: one the tab
// shows, that the fetch still lists.
func (u *UI) actShownConn() *Conn {
	a := &u.act
	id := a.open.Get()
	if id == "" || a.tab.Get() != actTabConns {
		return nil
	}
	conns := a.conns.Get()
	if i := slices.IndexFunc(conns, func(cn Conn) bool { return cn.ID == id }); i >= 0 {
		return &conns[i]
	}
	return nil
}

// actPhoneConnSheet is the open connection's detail, and what can be done
// with it, in a sheet (the shell's phoneSheet). It stays while the
// connection is known, closed or not; put away, nothing is open.
func (u *UI) actPhoneConnSheet(p *pal) {
	a := &u.act
	// The connection shown: the open one as it changes, and the last one
	// while the sheet goes.
	shown := ui.NewMemoFunc(func() Conn {
		if cn := u.actShownConn(); cn != nil {
			return *cn
		}
		return a.shownConn
	}, func(x, y Conn) bool { return reflect.DeepEqual(x, y) })
	ui.Watch(func() bool { return u.actShownConn() != nil }, func(on, _ bool) {
		if on {
			a.shownConn = shown.Peek()
		}
		a.connSheet.Set(on)
	})
	ui.Watch(a.connSheet.Get, func(on, _ bool) {
		if !on {
			a.open.Set("")
		}
	})
	// How long it has been open is worked out again at each fetch: an idle
	// connection's is the same each time, which shown does not pass on.
	status := func() string {
		a.conns.Get()
		return u.actPhoneStatusWord(shown.Get())
	}
	// The detail is made for the connection and for what it reads of the
	// rest: the name of the device it came from, and where it leaves.
	type detail struct {
		cn         Conn
		from, exit string
	}
	now := ui.NewMemoFunc(func() detail {
		cn := shown.Get()
		return detail{cn, u.actDevNames()[cn.Source], connExit(u.snap.Get().Nodes, cn)}
	}, func(x, y detail) bool { return reflect.DeepEqual(x, y) })
	actSheet(p, a.connSheet, func() string { return actHost(shown.Get()) }, status, func() {
		ui.Dynamic(func() {
			if cn := now.Get().cn; cn.ID != "" {
				ui.Untrack(func() bool { u.actDetail(p, cn, u.actDevNames); return true })
			}
		})
	})
}

// actSheet is the shell's phoneSheet, open while open says so: its title
// and line under it follow title and sub.
func actSheet(p *pal, open *ui.Signal[bool], title, sub func() string, body func()) {
	phoneSheetOf(p, open, title, sub, nil, body)
}

// actPhoneStatusWord is a connection's status, and since when, in words.
func (u *UI) actPhoneStatusWord(cn Conn) string {
	switch cn.Status {
	case "":
		return ""
	case "failed":
		return i18n.T("失败", "Failed")
	case "blocked":
		return i18n.T("已拦截", "Blocked")
	case "closed":
		return i18n.T("已关闭", "Closed") + " · " + actFmtDur(actDuration(cn, uiNow()))
	}
	return i18n.T("活跃", "Active") + " · " + fmtRate(cn.DownRate+cn.UpRate) + " · " + actFmtDur(actDuration(cn, uiNow()))
}

// ---- The filter sheet ----

// actRuleField is 规则, the rule a connection matched: the phone's filter
// sheet has it as a dimension of its own (actPhoneConnSrc).
var actRuleField = actField{"rule", "规则", "Rule", []string{"rule", "规则"}}

// actPhoneFieldTitle is a field's title in the filter sheet: the node a
// connection leaves by is its 出口.
func actPhoneFieldTitle(f actField) string {
	if f.id == "node" {
		return i18n.T("出口", "Exit")
	}
	return f.title()
}

// actPhoneFieldOrder is the order of the connections' fields, after 状态:
// where it leaves, by which rule, from which app, then the rest.
var actPhoneFieldOrder = []string{"node", "route", "rule", "app", "src", "net", "host"}

// The filter sheet's dimensions that are not fields: the tab's view
// (status, level, online), and the connections' sort and its direction.
const (
	actDimView = "_view"
	actDimSort = "_sort"
	actDimDir  = "_dir"
)

// actPhoneFilterSheet is the tab's filter in the shared phoneFilterSheet:
// the view first, then each field (its values, busiest first, 排除 to
// leave them out), then for the connections the sort. 确定 applies it all;
// the words searched for stay as they are. The sheet is made as it opens,
// from the filter as it is then.
func (u *UI) actPhoneFilterSheet(p *pal, s *actSrc) {
	phoneFilterSheet(p, u.act.pop, func() phoneFilterSpec { return u.actPhoneFilterSpec(s) })
}

// actPhoneFilterSpec is the filter sheet of s's tab, from the filter as
// it is now.
func (u *UI) actPhoneFilterSpec(s *actSrc) phoneFilterSpec {
	a := &u.act
	tab := s.key
	spec := phoneFilterSpec{Title: s.label, Expand: a.popField.Peek(), Cur: phoneFilterPicks{}}
	var fields []actField
	switch tab {
	case "dev-":
		all, on := u.actDevCounts()
		counts := []int{all, on, all - on}
		view := phoneFilterDim{ID: actDimView, Title: i18n.T("状态", "Status"), Single: true, Default: "0"}
		for i, w := range actDevViewLabels(0, 0) {
			view.Opts = append(view.Opts, phoneFilterOpt{ID: strconv.Itoa(i), Label: w, Count: counts[i]})
		}
		spec.Dims = append(spec.Dims, view)
		spec.Cur[actDimView] = phoneFilterPick{Values: []string{strconv.Itoa(a.devSt.Peek())}}
		fields = s.fields
		spec.Unit = i18n.T(" 台", "")
	case "log-":
		counts := a.levelCounts()
		view := phoneFilterDim{ID: actDimView, Title: i18n.T("级别", "Level"), Single: true, Default: "0"}
		for i, l := range actLevels {
			view.Opts = append(view.Opts, phoneFilterOpt{ID: strconv.Itoa(i), Label: i18n.T(l.zh, l.en), Count: counts[l.id]})
		}
		spec.Dims = append(spec.Dims, view)
		spec.Cur[actDimView] = phoneFilterPick{Values: []string{strconv.Itoa(a.level.Peek())}}
		fields = s.fields
		spec.Unit = i18n.T(" 行", " lines")
	default:
		counts := u.actCounts()
		view := phoneFilterDim{ID: actDimView, Title: i18n.T("状态", "Status"), Single: true, Default: "0"}
		for i, w := range actStatusWords() {
			view.Opts = append(view.Opts, phoneFilterOpt{ID: strconv.Itoa(i), Label: w, Count: counts[actStatuses[i]]})
		}
		spec.Dims = append(spec.Dims, view)
		spec.Cur[actDimView] = phoneFilterPick{Values: []string{strconv.Itoa(a.status.Peek())}}
		for _, id := range actPhoneFieldOrder {
			if s.has(id) {
				fields = append(fields, s.field(id))
			}
		}
		spec.Unit = i18n.T(" 个", "")
	}
	for _, f := range fields {
		d := phoneFilterDim{ID: f.id, Title: actPhoneFieldTitle(f), Exclude: true}
		for _, o := range s.opts(f.id) {
			d.Opts = append(d.Opts, phoneFilterOpt{ID: o.v, Label: o.label, Count: s.count(f.id, o.v)})
		}
		sort.SliceStable(d.Opts, func(i, j int) bool { return d.Opts[i].Count > d.Opts[j].Count })
		spec.Dims = append(spec.Dims, d)
		if cd := s.cond(f.id); cd != nil {
			spec.Cur[f.id] = phoneFilterPick{Values: slices.Clone(cd.Values), Exclude: cd.Neg}
		}
	}
	if tab == "" {
		so := phoneFilterDim{ID: actDimSort, Title: i18n.T("排序", "Sort"), Single: true, Default: "rate"}
		for _, col := range actCols {
			if col.sort != "" {
				so.Opts = append(so.Opts, phoneFilterOpt{ID: col.sort, Label: actColTitle(col), Count: -1})
			}
		}
		dir := phoneFilterDim{ID: actDimDir, Title: i18n.T("顺序", "Order"), Single: true, Default: "desc", Opts: []phoneFilterOpt{
			{ID: "desc", Label: i18n.T("降序 ↓（大的、Z 在前）", "Descending ↓"), Count: -1},
			{ID: "asc", Label: i18n.T("升序 ↑（小的、A 在前）", "Ascending ↑"), Count: -1},
		}}
		spec.Dims = append(spec.Dims, so, dir)
		if by := a.sort.Peek(); by != "" {
			spec.Cur[actDimSort] = phoneFilterPick{Values: []string{by}}
		}
		if a.asc.Peek() {
			spec.Cur[actDimDir] = phoneFilterPick{Values: []string{"asc"}}
		}
	}
	// conds are the conditions picks make: a condition on a field this
	// sheet does not show stays.
	conds := func(pk phoneFilterPicks) []actCond {
		var out []actCond
		for _, f := range fields {
			if v := pk[f.id]; len(v.Values) > 0 {
				out = append(out, actCond{Field: f.id, Values: slices.Clone(v.Values), Neg: v.Exclude})
			}
		}
		for _, cd := range s.conds.Peek() {
			if !slices.ContainsFunc(fields, func(f actField) bool { return f.id == cd.Field }) {
				out = append(out, cd)
			}
		}
		return out
	}
	view := func(pk phoneFilterPicks) int {
		v, _ := strconv.Atoi(pk.One(actDimView, "0"))
		return v
	}
	spec.Apply = func(pk phoneFilterPicks) {
		switch tab {
		case "dev-":
			a.devSt.Set(view(pk))
		case "log-":
			a.level.Set(view(pk))
		default:
			a.status.Set(view(pk))
			by := pk.One(actDimSort, "rate")
			if by == "rate" {
				by = ""
			}
			a.sort.Set(by)
			a.asc.Set(pk.One(actDimDir, "desc") == "asc")
		}
		s.conds.Set(conds(pk))
		a.popField.Set("")
	}
	// The count: what the picks would keep.
	spec.Count = func(pk phoneFilterPicks) int {
		q := s.q.Peek()
		switch tab {
		case "dev-":
			return len(u.actDevicesBy(view(pk), q, conds(pk)))
		case "log-":
			return len(a.filteredLogsBy(view(pk), q, conds(pk)))
		}
		st := actStatuses[min(max(view(pk), 0), len(actStatuses)-1)]
		return len(u.actFilterBy(q, conds(pk), st, "", false, uiNow()))
	}
	return spec
}

// ---- The address tester ----

func (u *UI) actPhoneTestSheet(p *pal) {
	a := &u.act
	actSheet(p, a.testSheet, fixedWord(i18n.T("测试地址", "Test an address")), fixedWord(i18n.T("输入域名或 IP，看它会走哪个路由", "Type a domain or IP to see the route it takes")), func() {
		// The tester is as wide as on a desktop: narrower phones scroll it.
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Key("test-body").Children(func() {
			ui.Row().Style(style.Padding(4, actPhonePad)).Children(func() { u.addressTester(p) })
		})
	})
}

// ---- Logs ----

func (u *UI) actPhoneLogList(p *pal) {
	a := &u.act
	lines := ui.NewMemoFunc(a.filteredLogs, nil)
	ui.List(lines, func(l LogLine) int64 { return l.Seq }, func(l LogLine, _ ui.ListRow) { u.actPhoneLogRow(p, l) }).
		FollowEnd().Style(style.Grow(1), style.Padding(0, actPhonePad, 16, actPhonePad)).Key("plogs")
	ui.Show(func() bool { return len(lines.Get()) == 0 }, func() {
		msg := func() string {
			if len(a.logs.Get()) > 0 {
				return i18n.T("没有符合条件的日志", "No matching logs")
			}
			return i18n.T("还没有日志", "No logs yet")
		}
		ui.Text(msg).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
	})
}

// actLogColors are a level's tag color and its text's.
func actLogColors(p *pal, level string) (tag, text style.Color) {
	switch actLevel(level) {
	case "debug":
		return p.faint, p.mute
	case "warning":
		return p.warn, p.warn
	case "error":
		return p.signal, p.signal
	}
	return p.mute, p.ink2
}

// actPhoneLogRow is a line of the log, compact: the time and the level in
// small type, then at most three lines of it. A tap shows it whole.
func (u *UI) actPhoneLogRow(p *pal, l LogLine) {
	a := &u.act
	tag, text := actLogColors(p, l.Level)
	seq := l.Seq
	kind := actLogKind(l.Text)
	body := l.Text
	if kind != actLogOther {
		body = strings.TrimSpace(body[strings.IndexByte(body, ']')+1:]) // the kind is in the line above
	}
	// The log's rows are the desktop's, compact: its row padding, not a
	// card's. Three lines of a line at most; its sheet has it whole.
	ui.DynamicOn(func() bool { return a.logOpen.Get() == seq }, func(open bool) {
		row := tableRowRule(ui.ButtonBase().Key(l.Seq).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(3), style.Padding(tableRowY, 0), style.MinHeight(44)), p).
			Label(l.Text).OnClick(func() { a.logOpen.Set(seq) })
		tableRowOpenTouch(row, p, open)
		row.Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(l.Time.Format("15:04:05")).Style(style.Font(actMono), style.FontSize(phoneTextLabel), style.FontFeatures("tnum"), style.TextColor(p.faint), style.NoWrap(true))
				ui.Text(actLogTag(l.Level)).Style(style.Font(actMono), style.FontSize(phoneTextLabel), style.FontWeight(600), style.TextColor(tag), style.NoWrap(true))
				if kind != actLogOther {
					ui.Text(kind).Style(style.Font(actMono), style.FontSize(phoneTextLabel), style.TextColor(p.mute), style.NoWrap(true))
				}
			})
			f := parseLog(l.Text)
			if f.To == "" {
				ui.Text(body).Style(style.FontSize(phoneTextMeta), style.LineHeight(leadText), style.TextColor(text), style.MaxLines(3), style.Ellipsis("…"))
				return
			}
			// Who went where; under it, what came of it.
			who := f.App
			if who == "" {
				who = f.Source
			}
			ui.RichText(func() {
				if who != "" {
					ui.Text(who+" → ").Style(style.FontSize(phoneTextMeta), style.TextColor(p.ink2))
				}
				ui.Text(f.To).Style(style.FontSize(phoneTextMeta), style.FontWeight(600), style.TextColor(p.ink))
			}).Style(style.MaxLines(2), style.Ellipsis("…"))
			ui.DynamicOn(func() string { _, t := u.logWay(l, f); return t }, func(way string) {
				if f.Node != "" && l.Why == "" {
					way = strings.TrimPrefix(way+" · "+f.Node, " · ")
				}
				if way != "" {
					ui.Text(way).Style(style.FontSize(phoneTextLabel), style.TextColor(p.mute), style.SingleLine(true))
				}
				if f.Err != "" {
					ui.Text(actShortErr(f.Err)).Style(style.FontSize(phoneTextLabel), style.TextColor(p.signal), style.MaxLines(2), style.Ellipsis("…"))
				}
			})
		})
	})
}

// actShownLog is the line open, or nil: on the logs, still kept.
func (u *UI) actShownLog() *LogLine {
	a := &u.act
	seq := a.logOpen.Get()
	if seq == 0 || a.tab.Get() != actTabLogs {
		return nil
	}
	logs := a.logs.Get()
	if i := slices.IndexFunc(logs, func(l LogLine) bool { return l.Seq == seq }); i >= 0 {
		return &logs[i]
	}
	return nil
}

// actPhoneLogSheet is the line tapped, whole, to read, select and copy.
func (u *UI) actPhoneLogSheet(p *pal) {
	c := ui.Current()
	a := &u.act
	// The line shown: the open one, and the last one while the sheet goes.
	shown := ui.NewMemo(func() LogLine {
		if l := u.actShownLog(); l != nil {
			return *l
		}
		return a.shownLog
	})
	ui.Watch(func() bool { return u.actShownLog() != nil }, func(on, _ bool) {
		if on {
			a.shownLog = shown.Peek()
		}
		a.logSheet.Set(on)
	})
	ui.Watch(a.logSheet.Get, func(on, _ bool) {
		if !on {
			a.logOpen.Set(0)
		}
	})
	sub := func() string {
		if l := shown.Get(); l.Seq != 0 {
			return l.Time.Format("2006-01-02 15:04:05") + " · " + actLogTag(l.Level)
		}
		return ""
	}
	actSheet(p, a.logSheet, fixedWord(i18n.T("日志", "Log line")), sub, func() {
		ui.DynamicOn(shown.Get, func(l LogLine) {
			if l.Seq == 0 {
				return
			}
			tag, text := actLogColors(p, l.Level)
			ui.Column().Style(style.Gap(14), style.Padding(4, actPhonePad, 16, actPhonePad)).Children(func() {
				ui.Text(actLogTag(l.Level)).Style(style.Font(actMono), style.FontSize(phoneTextLabel), style.FontWeight(600), style.TextColor(tag))
				ui.Text(l.Text).Style(style.Font(actMono), style.FontSize(phoneTextMeta), style.LineHeight(leadCode), style.TextColor(text)).Selectable()
				if l.Why != "" {
					flowRefused(p, l.Why)
				}
				ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
					btn(p, i18n.T("复制这一行", "Copy the line")).Key("copy").OnClick(func() {
						c.Clipboard().SetText(l.Text)
						u.toasts.Update(func(m []string) []string { return append(m, i18n.T("已复制", "Copied")) })
					})
				})
			})
		})
	})
}

// ---- Devices ----

func (u *UI) actPhoneDevList(p *pal) {
	devs := ui.NewMemoFunc(u.actDevices, nil)
	ui.ScrollView().Key("pdevices").Style(style.Grow(1), style.Padding(0, actPhonePad, 16, actPhonePad)).Children(func() {
		ui.Show(func() bool { return len(devs.Get()) == 0 }, func() {
			msg := func() string {
				switch {
				case !u.snap.Get().Takeover.Gateway.Wanted:
					return i18n.T("网关没有打开。在「主控」页的「接管」里打开后，经过这台设备的其他设备会列在这里。", "The gateway is off. Turn it on under Takeover on the Control page, and the devices that go through this one are listed here.")
				case len(u.snap.Get().Devices) == 0:
					return i18n.T("还没有设备经过这里", "No device has come through yet")
				}
				return i18n.T("没有符合条件的设备", "No matching devices")
			}
			ui.Text(msg).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
		})
		ui.For(devs, devKey, func(d DeviceView) { u.actPhoneDevRow(p, d) })
	})
}

// actPhoneDevRow is a device in two lines, and when it came and went
// under it while it is open. It is made anew as the device changes (For).
func (u *UI) actPhoneDevRow(p *pal, d DeviceView) {
	a := &u.act
	key := devKey(d)
	isOpen := func() bool { return a.devOpen.Get() == key }
	title := deviceTitle(d)
	via := i18n.T("手动", "Manual")
	if d.Via == "auto" {
		via = i18n.T("自动", "Automatic")
	}
	line := d.IP + " · " + via + " · " + deviceNow(d)
	ui.DynamicOn(isOpen, func(open bool) {
		row := tableRowRule(ui.ButtonBase().Key("pdev-"+key).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(4), style.Padding(tableRowYTouch, 0), style.MinHeight(58)), p).
			Label(title).OnClick(func() {
			if a.devOpen.Peek() == key {
				a.devOpen.Set("")
			} else {
				a.devOpen.Set(key)
			}
		})
		tableRowOpenTouch(row, p, open)
		var name, sub ui.Element
		row.Children(func() {
			dot, col := p.faint, p.mute
			if d.Online {
				dot, col = p.good, p.ink
			}
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusPill)), style.Background(dot), style.NoShrink(true))
				name = cellClip(dispIn(ui.Text(title), p, col).Style(style.FontSize(phoneTextBody), style.FontWeight(600), style.TextColor(col), style.Grow(1), style.Basis(0), style.MinWidth(0)), title)
				actDevRouteTag(p, d)
				chevron(p.mute, open)
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 0, 15)).Children(func() {
				sub = cellClip(ui.Text(line).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.Grow(1), style.Basis(0), style.MinWidth(0)), line)
				if d.Down+d.Up > 0 {
					cellNum("↓ "+fmtBytes(d.Down)+" ↑ "+fmtBytes(d.Up), 13, p.ink2).Style(style.NoShrink(true))
				}
			})
		})
		// The name or its line cut short shows whole on a long press.
		nameCut, subCut := name.Truncated(), sub.Truncated()
		actHoldFull(u, row, func() bool { return nameCut.Get() || subCut.Get() }, title+"\n"+line)
	})
	ui.Show(isOpen, func() { u.actDevEvents(p, d) })
}

// actHoldFull is the table's holdFull: row shows full on a long press
// while cut says it is cut short.
func actHoldFull(u *UI, row ui.Element, cut func() bool, full string) {
	u.holdFull(row, cut, full)
}
