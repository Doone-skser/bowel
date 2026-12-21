package main

// A pack's service in 路由组: its row and its page, and the top of a group
// pack's group. It moves,
// switches off and goes like any other service, and its rules switch off
// one by one as a built-in's do; only what they are is the pack's, kept
// up to date from its source.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
)

// packPart says whether s is one of a group pack's services.
func packPart(s routes.Service) bool {
	_, _, part := routes.PackPart(s.ID)
	return part
}

// packRowWord is a pack's service in its row, under its name, and whether
// that is news to act on. Read in a binding, it follows the packs.
func (u *UI) packRowWord(s routes.Service) (string, bool) {
	v, ok := u.snap.Get().Packs[s.Pack]
	switch {
	case s.Missing || !ok:
		return i18n.T("服务包的文件不见了，删除后重新导入", "The pack's file is gone. Delete it and import it again"), true
	case len(s.Pending) > 0:
		return fmt.Sprintf(i18n.T("更新加了 %d 个应用，同意后才生效", "An update added %d apps: they apply once you agree"), len(s.Pending)), true
	case s.Off:
		return i18n.T("已停用，这些流量回到「其他流量」", "Off: its traffic goes back to Other"), false
	case v.Error != "":
		return i18n.T("更新失败，继续使用上次的规则", "Update failed; still using the last rules"), true
	}
	w := fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), len(s.Live()))
	if n := len(s.Sets); n > 0 {
		w += " · " + fmt.Sprintf(i18n.T("规则集 %d 个", "%d rule sets"), n)
	}
	kind := i18n.T("服务包", "Service pack")
	if packPart(s) {
		kind = fmt.Sprintf(i18n.T("分组包「%s」", "Group pack “%s”"), v.Name)
	}
	return w + " · " + kind + " · " + packWhere(v.Source), false
}

// packBody is the top of a pack's page: where it comes from and how that
// is going, the apps an update added waiting for a yes, and its rule sets.
func (u *UI) packBody(p *pal, s routes.Service) {
	id := s.Pack
	key := func() string {
		v, have := u.snap.Get().Packs[id]
		sv, _ := serviceOf(u.built(), s.ID)
		return fmt.Sprintf("%v %v %+v %q %q", u.pending("pack:"+id), have, v, sv.Pending, sv.Sets)
	}
	ui.DynamicOn(key, func(string) {
		v, have := u.snapNow().Packs[id]
		sv, _ := serviceOf(u.builtNow(), s.ID)
		if !have {
			ui.Text(i18n.T("服务包的文件不见了。删除这个服务包后重新导入。", "The pack's file is gone. Delete this pack and import it again.")).Style(style.FontSize(textMeta), style.TextColor(p.signal))
			return
		}
		u.packStatus(p, id, v)
		if _, ok := packGroupOf(u.builtNow(), id); !ok { // its group's page has them else
			u.packWaiting(p, id, v)
		}
		if len(sv.Pending) > 0 {
			// §9.8: an app is all of its traffic, so one an update adds
			// waits for a yes.
			cardFrame(ui.Column().Key("pending"), p).Style(style.Gap(6), style.Padding(10, 12), style.Margin(4, 0, 4, 0)).Children(func() {
				ui.Textf(i18n.T("更新加了应用：%s", "An update added apps: %s"), strings.Join(sv.Pending, i18n.T("、", ", "))).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
				ui.Text(i18n.T("一个应用的意思是这个应用的全部流量。同意之前，它们不走这里。", "An app means all of that app's traffic. Until you agree, they don't go by this service.")).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Spacer()
					button(p, i18n.T("同意", "Agree"), ctlPrimary, ctlS).Key("pack-agree").OnClick(func() {
						if u.app != nil {
							u.do(func() error { return u.app.agreePackApps(routes.PackKey(routes.ServiceConf{ID: s.ID, Pack: id})) })
						}
					})
				})
			})
		}
		sets := u.snapNow().RuleSets
		for i, set := range sv.Sets {
			rv, ok := sets[set]
			w := fmt.Sprintf(i18n.T("规则集 %d", "Rule set %d"), i+1)
			switch {
			case !ok:
				w += " · " + i18n.T("还没下载下来，下次更新时再试", "not downloaded yet; tried again at the next update")
			case rv.Error != "":
				w += " · " + fmt.Sprintf(i18n.T("更新失败，继续使用上次的 %d 条规则", "update failed; still using the last %d rules"), rv.Count)
			default:
				w += " · " + ruleSetCount(rv.Count, rv.Skipped) + " · " + ruleSetUpdated(rv)
			}
			ui.Text(w).Key(set).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		}
	})
}

// packGroupOf is the group of group pack id in all.
func packGroupOf(all []routes.Route, id string) (routes.Route, bool) {
	i := slices.IndexFunc(all, func(r routes.Route) bool { return id != "" && r.Pack == id })
	if i < 0 {
		return routes.Route{}, false
	}
	return all[i], true
}

// packGroupHead is the top of a group pack's group: where the pack comes
// from and how that is going, and the services an update added waiting for
// a yes.
func (u *UI) packGroupHead(p *pal, rid string) {
	key := func() string {
		g, _ := groupOf(u.built(), rid)
		if g.Pack == "" {
			return ""
		}
		v, have := u.snap.Get().Packs[g.Pack]
		return fmt.Sprintf("%s %v %v %+v", g.Pack, u.pending("pack:"+g.Pack), have, v)
	}
	ui.DynamicOn(key, func(k string) {
		if k == "" {
			return
		}
		g, _ := groupOf(u.builtNow(), rid)
		v, have := u.snapNow().Packs[g.Pack]
		ui.Column().Key("pack-head").Style(style.Gap(space2), style.Padding(0, 0, space3, 0)).Children(func() {
			if !have {
				ui.Text(i18n.T("分组包的文件不见了。删除这个分组后重新导入。", "The group pack's file is gone. Delete this group and import it again.")).Style(style.FontSize(textMeta), style.TextColor(p.signal))
				return
			}
			u.packStatus(p, g.Pack, v)
			u.packWaiting(p, g.Pack, v)
		})
	})
}

// packWaiting are the services an update added to group pack id, each with
// what it holds, waiting for a yes.
func (u *UI) packWaiting(p *pal, id string, v PackView) {
	for _, w := range v.Waiting {
		cardFrame(ui.Column().Key("waiting:"+w.ID), p).Style(style.Gap(6), style.Padding(10, 12), style.Margin(4, 0, 4, 0)).Children(func() {
			ui.Textf(i18n.T("更新加了服务：%s", "An update added a service: %s"), w.Name).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
			parts := []string{fmt.Sprintf(i18n.T("网站 %d 个", "%d sites"), w.Sites)}
			if w.Sets > 0 {
				parts = append(parts, fmt.Sprintf(i18n.T("规则集 %d 个", "%d rule sets"), w.Sets))
			}
			if len(w.Apps) > 0 {
				parts = append(parts, fmt.Sprintf(i18n.T("应用：%s", "Apps: %s"), strings.Join(w.Apps, i18n.T("、", ", "))))
			}
			ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
			ui.Text(i18n.T("同意之前，它不生效，这些流量照旧走。", "Until you agree it isn't in use, and this traffic goes as before.")).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Spacer()
				button(p, i18n.T("同意", "Agree"), ctlPrimary, ctlS).Key("pack-agree:" + w.ID).Label(fmt.Sprintf(i18n.T("同意「%s」", "Agree to %s"), w.Name)).OnClick(func() {
					if u.app != nil {
						u.do(func() error { return u.app.agreePackServices(bg(), id, w.ID) })
					}
				})
			})
		})
	}
}

// packStatus is where pack id comes from, 更新, and how its updates go.
func (u *UI) packStatus(p *pal, id string, v PackView) {
	busy := func() bool { return u.pending("pack:" + id) }
	local := pack.Local(v.Source)
	ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(4, 0, 0, 0)).Children(func() {
		ui.Text(v.Source).Style(style.Font(actMono), style.FontSize(textMeta), style.TextColor(p.ink2), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0)).Tooltip(v.Source)
		label := i18n.T("更新", "Update")
		if local {
			label = i18n.T("重新读取", "Read again")
		}
		btn(p, label).Key("pack-update").OnClick(func() {
			if !ui.Untrack(busy) && u.app != nil {
				u.do(func() error { return u.app.updatePack(bg(), id) })
			}
		})
	})
	switch {
	case ui.Untrack(busy):
		shimmer(ui.Text(i18n.T("正在更新…", "Updating…")).Style(style.FontSize(textMeta), style.TextColor(p.mute)), true, p).Style(style.NoShrink(true))
	case v.Error != "":
		ui.Textf(i18n.T("更新失败，继续使用上次的规则：%s", "Update failed; still using the last rules: %s"), v.Error).Style(style.FontSize(textMeta), style.TextColor(p.signal))
	default:
		how := i18n.T("每天自动更新，只换规则，你的改动保留", "updates daily: only its rules change, your changes stay")
		if local {
			how = i18n.T("本地文件，不自动更新", "local file, doesn't update by itself")
		}
		kind := i18n.T("服务包", "Service pack")
		if v.Name != "" {
			kind = fmt.Sprintf(i18n.T("分组包「%s」", "Group pack “%s”"), v.Name)
		}
		ui.Text(kind+" · "+fmt.Sprintf(i18n.T("%s更新", "updated %s"), strings.ToLower(ago(v.UpdatedAt)))+" · "+how).Style(style.FontSize(textMeta), style.TextColor(p.mute))
	}
}
