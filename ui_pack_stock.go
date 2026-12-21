package main

// The confirmation for what the pack gallery has and so does this Bowel
// (app_pack_stock.go): how the two differ, and 合并 or 覆盖, as for a
// configuration from a nearby Bowel (ui_nearby.go).

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/configmerge"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// askPackStock asks how to bring in st, a route group or service Bowel ships.
func (u *UI) askPackStock(st routes.Stock) {
	k := &u.pack
	u.onUI(func() {
		k.gen++
		now := stockOf(u.settingsNow(), st)
		k.state.Set(packAskState{gen: k.gen, stock: &now})
		k.importing.Set(false)
		k.failed.Set("")
		k.open.Set(true)
	})
}

// packMeet is packAsked's content for st.
func (u *UI) packMeet(p *pal, st packStock) {
	k := &u.pack
	sep := i18n.T("、", ", ")
	see := func() {
		u.closePack()
		sid := ""
		if !st.Grouped && len(st.Services) > 0 {
			sid = st.Services[0]
		}
		group := st.Group
		if sv, ok := serviceOf(u.builtNow(), sid); ok {
			group = sv.Group
		}
		u.openRoutes(group, sid)
	}
	dialogTitle(p, st.Name)
	what := i18n.T("这是 Bowel 自带的服务。", "This service comes with Bowel.")
	switch {
	case st.Pack != "" && st.Grouped:
		what = i18n.T("这个分组包已经导入过了。", "This group pack is imported already.")
	case st.Pack != "":
		what = i18n.T("这个服务包已经导入过了。", "This service pack is imported already.")
	case st.Grouped:
		what = i18n.T("这是 Bowel 自带的路由组。", "This route group comes with Bowel.")
	}
	gap := i18n.T("", " ")
	if st.same() {
		dialogText(p, what+gap+i18n.T("你的和服务包库里的一样，没有要改的。", "Yours is the same as the gallery's: there is nothing to change."))
		if st.Held > 0 {
			packHeld(p, st.Held)
		}
		dialogFoot(func() {
			button(p, i18n.T("知道了", "OK"), ctlPlain, ctlM).Key("pack-ok").OnClick(u.closePack)
			pill(p, i18n.T("查看", "View"), true).Key("pack-see").OnClick(see)
		})
		return
	}
	dialogText(p, what+gap+i18n.T("你的和服务包库里的不一样：", "Yours differs from the gallery's:"))

	ui.ScrollView().Key("pack-body").Style(style.MaxHeight(packBodyH())).Children(func() {
		ui.Column().Style(style.Gap(space3)).Children(func() {
			if st.missing() {
				packLine(p, i18n.T("你没有的", "You lack"), func() {
					if st.Deleted {
						packSay(p, i18n.T("这个路由组已经删除，会连同原来的节点和出口设置一起恢复", "The route group, which is deleted: it comes back with the nodes and exit settings it had"))
					}
					if len(st.NewNames) > 0 {
						packSay(p, fmt.Sprintf(i18n.T("新服务：%s", "New services: %s"), strings.Join(st.NewNames, sep)))
					}
				})
			}
			if st.Changed() {
				packLine(p, i18n.T("你改过的", "You changed"), func() {
					if len(st.Off) > 0 {
						packSay(p, fmt.Sprintf(i18n.T("已停用：%s", "Off: %s"), serviceNames(st.Off)))
					}
					if len(st.Moved) > 0 {
						packSay(p, fmt.Sprintf(i18n.T("移到了别的路由组：%s", "Moved to another group: %s"), serviceNames(st.Moved)))
					}
					if st.Rules > 0 {
						packSay(p, fmt.Sprintf(i18n.T("关闭或改过的规则：%d 条", "Rules switched off or changed: %d"), st.Rules))
					}
					if st.Own > 0 {
						packSay(p, fmt.Sprintf(i18n.T("你自己加的规则：%d 条", "Rules you added: %d"), st.Own))
					}
				})
			}
			if st.Held > 0 {
				packHeld(p, st.Held)
			}
		})
	})
	mode := ui.NewSignal(configmerge.Compatible)
	choices := func() {
		choice := func(m configmerge.Mode, title, desc string) {
			on := func() bool { return mode.Get() == m }
			ui.ButtonBase().Key("pack-mode-"+string(m)).Label(title).
				Style(style.Direction(style.Vertical), style.Align(style.Start), style.Gap(3), style.Grow(1), style.Basis(0), style.Padding(10, 12), style.Radius(p.r(radiusCard)), style.BorderWidth(1), style.BorderColor(p.hair),
					style.When(on, chosenBox(p))).
				OnClick(func() { mode.Set(m) }).Children(func() {
				ui.Text(title).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink))
				ui.Text(desc).Style(style.FontSize(textLabel), style.TextColor(p.mute))
			})
		}
		merge := i18n.T("只添加你没有的，你改过的都不动", "Adds only what you lack; nothing you changed moves")
		if !st.missing() {
			merge = i18n.T("没有要添加的，保持现在这样", "There is nothing to add; all stays as it is")
		}
		over := i18n.T("恢复成服务包库里的样子，可以在「备份与恢复」撤销", "Puts it back as the gallery has it; undo it under Backup & restore")
		if st.Own > 0 {
			over = fmt.Sprintf(i18n.T("恢复成服务包库里的样子，并删除你加的 %d 条规则，可以在「备份与恢复」撤销", "Puts it back as the gallery has it and deletes the %d rules you added; undo it under Backup & restore"), st.Own)
		}
		choice(configmerge.Compatible, i18n.T("合并", "Merge"), merge)
		choice(configmerge.Overwrite, i18n.T("覆盖", "Overwrite"), over)
	}
	if st.Changed() { // else both would do the same
		ui.Row().Style(style.Gap(8), style.Align(style.Stretch), style.Margin(4, 0, 0, 0)).Children(choices)
	}
	note := i18n.T("节点和出口设置、你自己建的服务都不变。", "Nodes, exit settings and the services you made stay as they are.")
	if u.importedNow() {
		note += gap + i18n.T("现在用着导入配置自带的路由，改回 Bowel 路由后生效。", "Your imported config's own routing is in use: this takes effect once you go back to Bowel's routing.")
	}
	packNote(p, note, false)
	ui.Show(func() bool { return k.failed.Get() != "" }, func() {
		ui.Text(k.failed.Get).Style(style.FontSize(textMeta), style.TextColor(p.signal))
	})
	dialogFoot(func() {
		button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("pack-cancel").OnClick(u.closePack)
		busyButton(p, i18n.T("导入", "Import"), i18n.T("正在导入…", "Importing…"), ctlPrimary, ctlM, k.importing.Get).Key("pack-import").OnClick(func() {
			if k.importing.Peek() {
				return
			}
			m := mode.Peek()
			if m == configmerge.Compatible && !st.missing() {
				see()
				return
			}
			u.meetPackNow(st, m, see)
		})
	})
}

// meetPackNow brings st in as mode says, closing the confirmation and
// showing it once done.
func (u *UI) meetPackNow(st packStock, mode configmerge.Mode, see func()) {
	k := &u.pack
	meet := k.meet
	if meet == nil && u.app != nil {
		meet = u.app.meetPack
	}
	if meet == nil {
		return
	}
	gen := k.gen
	k.importing.Set(true)
	k.failed.Set("")
	u.offUI(func() {
		err := meet(bg(), st, mode)
		u.onUI(func() {
			k.importing.Set(false)
			if k.gen != gen {
				return
			}
			if err != nil {
				k.failed.Set(err.Error())
				return
			}
			see()
		})
	})
}

// serviceNames are services in a line: the first few, and how many there are.
func serviceNames(list []routes.Service) string {
	const few = 6
	var w []string
	for _, s := range list[:min(few, len(list))] {
		w = append(w, routes.ServiceTitle(s))
	}
	names := strings.Join(w, i18n.T("、", ", "))
	if len(list) > few {
		return fmt.Sprintf(i18n.T("%s 等 %d 个", "%s and others, %d in all"), names, len(list))
	}
	return names
}

// packSay is a line of what packLine holds.
func packSay(p *pal, s string) {
	ui.Text(s).Style(style.FontSize(textBody), style.LineHeight(leadText), style.TextColor(p.ink))
}

// packHeld says that n rules stay where something else took them.
func packHeld(p *pal, n int) {
	packNote(p, fmt.Sprintf(i18n.T("另有 %d 条规则现在归别的服务包或你自己的规则，留在那边。", "%d more rules belong to another pack or to rules of yours now, and stay there."), n), false)
}
