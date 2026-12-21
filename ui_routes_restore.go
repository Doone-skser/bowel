package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// restoreChoice is one way to bring back a deleted group, as the
// desktop's menu, the phone's sheet and the TV's panel offer it.
type restoreChoice struct {
	id       string // the group
	name     string // what it was called
	label    string // 恢复「AI 服务」
	sub      string // when it was deleted, and what comes back
	moveBack bool   // the rules handed on from its 我添加的 come back too
}

// restoreChoices are the deleted groups of s, built in or a group pack's, each once, and
// again with its handed-on rules where some are still where they went.
func restoreChoices(s settings.Settings) []restoreChoice {
	var out []restoreChoice
	for _, id := range s.Routing.Restorable() {
		name := removedTitle(s.Routing, id)
		c := restoreChoice{id: id, name: name, label: fmt.Sprintf(i18n.T("恢复「%s」", "Restore “%s”"), name),
			sub: i18n.T("按默认设置恢复", "Comes back with default settings")}
		rec, kept := s.Routing.Deleted(id)
		if kept {
			c.sub = fmt.Sprintf(i18n.T("%s 删除，节点策略和设置一起恢复", "Deleted %s; its node strategy and settings come back"), rec.At.Local().Format("2006-01-02"))
		}
		if s.Routing.Uninstalled(id) {
			c.sub = fmt.Sprintf(i18n.T("%s 和分组包一起删除，重新读取包、确认后恢复", "Deleted %s with its group pack; the pack is read again and you confirm"), rec.At.Local().Format("2006-01-02"))
		}
		out = append(out, c)
		if handed := s.Routing.Handed(s.Rules, id); len(handed) > 0 {
			to := handed[0].Route
			for _, r := range routes.Build(s.Routing, s.Rules) {
				if r.ID == to {
					to = routes.Title(r)
				}
			}
			out = append(out, restoreChoice{id: id, name: name, moveBack: true,
				label: fmt.Sprintf(i18n.T("恢复「%s」并移回 %d 条规则", "Restore “%s” with its %d rules"), name, len(handed)),
				sub:   fmt.Sprintf(i18n.T("删除时移到「%s」的规则一起移回来", "The rules moved to “%s” when it was deleted come back too"), to)})
		}
	}
	return out
}

// restoreKey is what restoreChoices shows, to make it anew when it changes.
func restoreKey(cs []restoreChoice) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "%s\x00%s\x00%s\x01", c.id, c.label, c.sub)
	}
	return b.String()
}

// restoreChoicesNow are the choices while Bowel's own routing is in use;
// none with an imported config's.
func (u *UI) restoreChoicesNow() []restoreChoice {
	if u.imported() {
		return nil
	}
	return restoreChoices(u.shownSettings())
}

// liveNodes says whether a node by that name is in s, for RestoreGroup to
// drop the picks of nodes that are gone; nil while s lists none, when
// nothing can be told.
func liveNodes(s Snapshot) func(string) bool {
	if len(s.Nodes) == 0 {
		return nil
	}
	names := make(map[string]bool, len(s.Nodes))
	for _, n := range s.Nodes {
		names[n.Name] = true
	}
	return func(name string) bool { return names[name] }
}

// restoreGroup brings back c's group as c says, with the nodes the
// snapshot lists now. One whose group pack is uninstalled asks first
// (askPackRestore). It reports whether the group is back already.
func (u *UI) restoreGroup(c restoreChoice) bool {
	if plan := u.settingsNow().Routing; plan.Uninstalled(c.id) {
		rec, _ := plan.Deleted(c.id)
		u.askPackRestore(rec, c.moveBack)
		return false
	}
	o := routes.Restore{Node: liveNodes(u.snapNow()), MoveBack: c.moveBack}
	u.changeRouting(func(s *settings.Settings) { s.Routing.RestoreGroup(s.Rules, c.id, o) }, nil)
	return true
}

// restoreGroupsPhone is 恢复分组 at the bottom of the phone's list of
// groups while a deleted group can come back (one deleted on a
// computer, say, and brought here by a backup): a sheet of them, and the
// one picked opens.
func (u *UI) restoreGroupsPhone(p *pal) {
	ui.DynamicOn(func() string { return restoreKey(u.restoreChoicesNow()) }, func(key string) {
		if key == "" {
			return
		}
		cs := ui.Untrack(u.restoreChoicesNow)
		open := phoneSheetOpen("restore-groups")
		ui.Column().Style(style.Padding(space2, 0, 0, 0)).Children(func() {
			phoneRule(p)
			label := i18n.T("恢复分组", "Restore groups")
			phoneRow(p).Key("restore-groups").Style(style.Width(style.Fill)).Label(label).OnClick(func() { open.Set(true) }).Children(func() {
				p.word(label).Style(style.FontSize(phoneTextBody), style.FontWeight(500), style.TextColor(p.ink), style.Grow(1), style.Basis(0), style.MinWidth(0))
				ui.Text("›").Style(style.FontSize(phoneTextBody), style.TextColor(p.mute), style.NoShrink(true))
			})
		})
		phoneSheet(p, open, i18n.T("恢复分组", "Restore groups"), i18n.T("删除的分组", "Deleted groups"), func() {
			for i, c := range cs {
				if i > 0 {
					phoneRule(p)
				}
				phoneRow(p).Key(fmt.Sprintf("restore:%s:%t", c.id, c.moveBack)).Style(style.Width(style.Fill)).Label(c.label).OnClick(func() {
					open.Set(false)
					if u.restoreGroup(c) {
						u.routesPhoneOpen(c.id)
					}
				}).Children(func() {
					ui.Column().Style(style.Gap(2), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						p.word(c.label).Style(style.FontSize(phoneTextBody), style.FontWeight(500), style.TextColor(p.ink), style.MaxLines(2), style.Ellipsis("…"))
						ui.Text(c.sub).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.MaxLines(2), style.Ellipsis("…"))
					})
				})
			}
		})
	})
}
