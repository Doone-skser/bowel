package main

// How a provider's config is used when it brings route groups and rules of
// its own: merged under the user's, in place of them, or not at all. The
// same question as what another Bowel sends (ui_nearby.go) and what the pack
// library has (ui_pack_stock.go), in one dialog for every screen. Unlike
// those, nothing is copied: the config stays the subscription's, so its
// updates come in and it goes with it.

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// useMode is how a provider's config is used.
type useMode string

const (
	useMerge useMode = "merge" // under the user's rules (routes.Plan.Below)
	useOver  useMode = "over"  // in place of them (Settings.ImportedRouting)
	useNodes useMode = "nodes" // for its nodes alone
)

func (r ProviderRouting) use() useMode {
	switch {
	case r.InUse && r.Below:
		return useMerge
	case r.InUse:
		return useOver
	}
	return useNodes
}

func useWord() string { return i18n.T("使用方式", "How it's used") }

func (m useMode) word() string {
	switch m {
	case useMerge:
		return i18n.T("合并", "Merge")
	case useOver:
		return i18n.T("覆盖", "Overwrite")
	}
	return i18n.T("仅使用节点", "Use its nodes only")
}

// useNow says how r is used now, in a menu or a line.
func useNow(r ProviderRouting) string {
	switch r.use() {
	case useMerge:
		return i18n.T("现在：合并", "Now: merged")
	case useOver:
		return i18n.T("现在：覆盖", "Now: overwrites yours")
	}
	return i18n.T("现在：仅使用节点", "Now: its nodes only")
}

// provUseOpen asks how provider id's config is used; added, it was only just
// added, and what is suggested is chosen rather than what is so.
func (u *UI) provUseOpen(id string, added bool) {
	pr := &u.prov
	pr.useID, pr.useAdded = id, added
	pr.useOpen.Set(true)
}

// provUseOther is the other provider whose config is used now, which using
// id's would end: only one is at a time. "" when there is none.
func provUseOther(s *Snapshot, id string) string {
	if im := s.config(); im != nil && im.Provider != id {
		return im.Name
	}
	return ""
}

// provUse uses provider id's config as m says, if it isn't already.
func (u *UI) provUse(id string, m useMode) {
	if u.app == nil || u.providerView(id).Routing.use() == m {
		return
	}
	u.do(func() error {
		switch m {
		case useMerge:
			return u.app.setRouting(id, true)
		case useOver:
			return u.app.setRouting(id, false)
		}
		return u.app.setRouting("", false)
	})
}

// provUseDialog is the question, made as it opens.
func (u *UI) provUseDialog(p *pal) {
	pr := &u.prov
	u.provClosesGone(pr.useOpen, &pr.useID)
	ui.Dialog(pr.useOpen, func(panel ui.Element) {
		panel.Key("use")
		snap := u.snap.Peek()
		pv := provByID(snap.Providers, pr.useID)
		id, r := pv.ID, pv.Routing
		rules, sets := len(ui.Untrack(u.shownSettings).Rules), len(snap.RuleSets)
		other := provUseOther(&snap, id)
		first := r.use()
		if pr.useAdded && other == "" {
			first = useMerge // with another in use, adding one doesn't put it out
		}
		mode := ui.NewSignal(first)
		dialogBox(panel, p, 440, func() {
			dialogTitle(p, fmt.Sprintf(i18n.T("怎么使用「%s」的配置？", "How should “%s” be used?"), pv.Name))
			dialogText(p, fmt.Sprintf(i18n.T("它自带 %d 个路由组、%d 条规则。", "It brings %d route groups and %d rules."), r.Groups, r.Rules))
			ui.Column().Style(style.Gap(8)).Role(ui.RoleRadioGroup).Label(useWord()).Children(func() {
				choice := func(m useMode, desc string) {
					on := func() bool { return mode.Get() == m }
					b := ui.ButtonBase().Key("use-"+string(m)).Label(m.word()).Role(ui.RoleRadio).Checked(on).
						Style(style.Direction(style.Vertical), style.Align(style.Start), style.Gap(3), style.Padding(10, 12), style.Radius(p.r(radiusCard)), style.BorderWidth(1), style.BorderColor(p.hair),
							style.When(on, chosenBox(p))).
						OnClick(func() { mode.Set(m) })
					b.Children(func() {
						ui.Text(m.word()).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink))
						ui.Text(desc).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(p.mute))
					})
				}
				choice(useMerge, i18n.T("保留你的规则，没命中的按它的走", "Keeps your rules; its rules take what yours don't match"))
				over := i18n.T("只按它的规则和路由组走", "Uses only its rules and route groups")
				if rules+sets > 0 {
					over = i18n.T("只按它的走。你的规则和规则集停用，不会删除，随时可以改回", "Uses only its rules. Your rules and rule sets stop applying but aren't deleted; change back any time")
				}
				choice(useOver, over)
				choice(useNodes, i18n.T("不用它的规则和路由组", "Leaves out its rules and route groups"))
			})
			if other != "" {
				ui.Show(func() bool { return mode.Get() != useNodes }, func() {
					ui.Textf(i18n.T("现在用着「%s」的规则，会换成这一份。", "The rules of “%s” are in use now; these take their place."), other).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
				})
			}
			ui.Text(i18n.T("DNS、TUN 和本机端口仍用 Bowel 的设置。", "DNS, TUN and local ports stay as set in Bowel.")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("use-no").OnClick(func() { pr.useOpen.Set(false) })
				button(p, i18n.T("确定", "OK"), ctlPrimary, ctlM).Key("use-yes").OnClick(func() {
					pr.useOpen.Set(false)
					u.provUse(id, mode.Peek())
				})
			})
		})
	})
}
