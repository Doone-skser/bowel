package main

// What 路由组, the tab, had besides the groups: the rules that never match
// and, while a provider's own routing is used, what that config holds
// back, now over the open group in the routes cell expanded; and testing
// an address, now in 活动 over the connections, where what did match is.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// routesTop is over the open group: the config's notes while its routing
// is used, else the rules that never match.
func (u *UI) routesTop(p *pal, inPage bool) {
	st := &u.routes
	// A config with no DNS to copy has no question about it open.
	ui.Watch(func() bool { im := u.snap.Get().config(); return im != nil && len(im.DNSFill) > 0 }, func(fills, _ bool) {
		if !fills {
			st.fillDNS.Set(false)
		}
	})
	// What the notes say of the config, by which they are made anew.
	notes := func() string {
		im := u.snap.Get().config()
		if im == nil {
			return ""
		}
		return fmt.Sprintf("%v", u.snap.Get().Below != nil) + fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%d\x00%q\x00%q\x00%q", im.Name, len(im.Groups), im.Rules, im.PausedRules, im.PausedSets, im.Unused, im.DNSFill, im.DNSSkipped)
	}
	ui.DynamicOn(notes, func(key string) {
		if key != "" {
			u.importedNotes(p, u.snap.Peek().config())
			return
		}
		ui.Column().Style(style.NoShrink(true), style.Margin(func() style.Edges {
			if inPage && len(u.routes.order.Get().hidden) == 0 {
				return style.Pad(0, -4, 0, -4) // nothing to say: the title keeps its place (pageHeadTop)
			}
			return style.Pad(12, -4, 0, -4)
		})).Children(func() { u.hiddenBanner(p) })
	})
}

// addressTester says where an address would go: at the right of 活动's
// filter, the node it leaves by, which leads to the group and the rule;
// the group, service and rule are in its tooltip. Not while a config's
// routing is used: its rules are the core's to match.
// testerW is the tester's width.
const testerW = 380

func (u *UI) addressTester(p *pal) {
	ui.Show(func() bool { return !u.imported() }, func() { u.testerBar(p, false) })
}

// testerBar is addressTester's own: it follows its window's width, or,
// wide, takes the room its row has.
func (u *UI) testerBar(p *pal, wide bool) {
	// One width whatever the answer, so the filter beside it keeps still:
	// the label, the field, and the answer in what is left.
	// One box, as the filter beside it: the field inside has no frame of
	// its own, and its focus shows on the box's.
	// On a phone it is the screen's width less 活动's margins (it sits in a
	// sheet that scrolls sideways, so it cannot take its width from there),
	// a finger's height, and the field and the answer share what is left.
	c := ui.Current()
	phone := ui.Untrack(onPhone)
	bar := ui.Row().Key("tester").Style(style.NoShrink(true), style.Height(ctlH(ctlM)), style.Padding(0, space1, 0, space3), style.Gap(space2), style.Align(style.Center), style.Radius(p.r(ctlR)), controlEdge(p))
	onGround(bar, p)
	if phone {
		bar.Style(style.Height(phoneTap), style.Radius(p.r(radiusCard)))
	}
	if wide {
		bar.Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
	} else {
		bar.Style(style.Width(func() float32 {
			sw := c.Size().Get().Width
			switch {
			case phone:
				return max(200, min(testerW, sw-2*actPhonePad-8))
			case railShown() && sw < 1100:
				// Beside the navigation rail, in a window as narrow as a
				// phone on its side: a third of the page, the filter the rest.
				return min(testerW, max(220, (sw-railRoom())/3))
			}
			return testerW
		}))
	}
	fieldState(bar, p)
	bar.Children(func() {
		lfs, ffs := float32(textMeta), float32(textBody)
		if phone {
			lfs, ffs = 14, 15
		}
		ui.Text(i18n.T("测试", "Test")).Style(style.FontSize(lfs), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true), style.NoShrink(true))
		f := ui.TextInputBase(u.routes.test).Placeholder(i18n.T("域名或 IP", "Domain or IP")).Key("test").Label(i18n.T("测试地址", "Address to test")).
			Style(style.Padding(4, 2), style.FontSize(ffs), style.TextColor(p.ink)).FocusRing(false)
		if phone {
			f.Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Shrink(1))
		} else {
			f.Style(style.Width(172), style.Shrink(0))
		}
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Justify(style.End), style.Align(style.Center)).Children(func() { u.testerPath(p) })
	})
}

// importedNotes is what the routing of a provider's config holds back,
// and the way back to Bowel's: im as the notes are made.
func (u *UI) importedNotes(p *pal, im *ImportedView) {
	below := u.snap.Peek().Below != nil
	cardFrame(ui.Column().Key("imported"), p).Style(style.NoShrink(true), style.Margin(12, 22, 4, 22), style.Padding(10, 12), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			title := i18n.T("路由来自「%s」 · %d 个路由组 · %d 条规则，按配置里的顺序生效", "Routing from %s · %d route groups · %d rules, in the config's order")
			if below {
				title = i18n.T("已合并「%s」 · %d 个路由组 · %d 条规则", "Merged with %s · %d route groups · %d rules")
			}
			ui.Textf(title, im.Name, len(im.Groups), im.Rules).
				Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.MaxLines(2), style.Grow(1), style.Basis(0), style.MinWidth(0))
			btn(p, i18n.T("改回 Bowel 路由", "Back to Bowel's routing")).Key("back").Style(style.NoShrink(true)).OnClick(func() { u.useRouting("") })
		})
		note := i18n.T("新建路由组、改规则和测试一个地址现在不可用；实际命中了哪条规则，可以在「活动」里看。", "New route groups, rule changes and testing an address aren't available now; Activity shows which rule each connection matched.")
		if below {
			note = i18n.T("先按你加的规则、规则集和服务包分流，没命中的按这份配置的。内置的服务默认不用，要用哪个，在它的页面点「启用」；你移到别的分组的和「局域网」照常生效。", "The rules, rule sets and service packs you added come first, and this config's rules take the rest. Built-in services aren't used by default: turn on the ones you want on their pages. Those you moved to another group, and Local network, apply as before.")
		} else if im.PausedRules+im.PausedSets > 0 {
			note = fmt.Sprintf(i18n.T("你的 %d 条规则和 %d 个规则集已暂停，改回 Bowel 路由后恢复。", "Your %d rules and %d rule sets are paused until you go back to Bowel's routing. "), im.PausedRules, im.PausedSets) + note
		}
		ui.Text(note).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		if len(im.Unused) > 0 {
			// Someone who wrote them expects them to work.
			ui.Textf(i18n.T("这份配置里的 %s 不会生效：DNS、TUN 和本机端口用的是 Bowel 自己的设置。", "Not used from this config: %s. DNS, TUN and local ports follow Bowel's own settings."), strings.Join(im.Unused, i18n.T("、", ", "))).
				Style(style.FontSize(textMeta), style.TextColor(p.mute))
		}
		if len(im.DNSFill) > 0 {
			ui.Column().Style(style.Margin(0, -26, -12, -26)).Children(func() { u.importedDNSFill(p, im) })
		}
	})
}

// innerWord heads innerGroups.
func (u *UI) innerWord() string {
	if im := ui.Untrack(u.snap.Get).Below; im != nil {
		return fmt.Sprintf(i18n.T("来自「%s」的路由组", "Route groups from %s"), im.Name)
	}
	return i18n.T("只被其他组使用的组", "Groups only other groups use")
}

// asideWord says a built-in service leaves its traffic to the config below.
func asideWord() string {
	return i18n.T("未启用，这些流量按订阅的规则走", "Not in use: its traffic goes by the subscription's rules")
}

// innerGroups are the imported config's groups that are no route: only
// other groups point at them.
// Read in a binding, it follows the snapshot.
func (u *UI) innerGroups() []GroupView {
	im := u.snap.Get().config()
	if im == nil {
		return nil
	}
	var out []GroupView
	for _, g := range im.Groups {
		if g.Route == "" {
			out = append(out, g)
		}
	}
	return out
}

// innerGroup is the one of inner that sel, "g:" and its name, opens.
func innerGroup(inner []GroupView, sel string) (GroupView, bool) {
	name, ok := strings.CutPrefix(sel, "g:")
	if !ok {
		return GroupView{}, false
	}
	i := slices.IndexFunc(inner, func(g GroupView) bool { return g.Name == name })
	if i < 0 {
		return GroupView{}, false
	}
	return inner[i], true
}
