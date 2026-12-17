package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// tvRestoreGroups is 恢复分组 under the TV's groups while a deleted
// built-in group can come back: OK lists them in the TV's panel, and OK
// on one brings it back.
func (u *UI) tvRestoreGroups(p *pal) {
	ui.DynamicOn(func() string { return restoreKey(u.restoreChoicesNow()) }, func(key string) {
		if key == "" {
			return
		}
		cs := ui.Untrack(u.restoreChoicesNow)
		title := i18n.T("恢复分组", "Restore groups")
		labels := make([]string, len(cs))
		var names []string
		for i, c := range cs {
			labels[i] = c.label + " · " + c.sub
			if !c.moveBack {
				names = append(names, templateTitle(c.id))
			}
		}
		k := "tv-choice:restore-groups"
		b := ui.ButtonBase().Key(k).Style(style.Direction(style.Horizontal), style.Height(62), style.Padding(0, 22), style.Gap(14), style.Radius(p.r(tvCardR)), style.Align(style.Center), style.Margin(tvGap+10, 0, 0, 0), style.BorderWidth(1), style.BorderColor(p.hair2)).
			Label(title).OnClick(func() {
			u.tvs().choice.Set(&tvChoice{key: "restore-groups", title: title, labels: labels, sel: -1, set: func(i int) { u.restoreGroup(cs[i]) }})
		})
		tvFocusRoom(b, p)
		u.tvRefocus(b, k)
		b.Children(func() {
			ui.Column().Style(style.Gap(1), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				p.word(title).Style(style.FontSize(tvBody), style.FontWeight(700), tvInk(p, p.ink), style.NoWrap(true))
				ui.Text(fmt.Sprintf(i18n.T("删除的内置分组：%s", "Deleted built-in groups: %s"), strings.Join(names, i18n.T("、", ", ")))).Style(style.FontSize(tvNote), tvInk(p, p.mute), style.SingleLine(true), style.Ellipsis("…"))
			})
			ui.Text("›").Style(style.FontSize(26), style.FontWeight(300), tvInk(p, p.mute), style.NoShrink(true))
		})
	})
}
