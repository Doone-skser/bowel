package main

// Rule sets in 路由组: a service whose rules come from a link or a file. It
// moves, switches off and goes like any other; only its rules are someone
// else's. Design: prototype/groups.html.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/ruleset"
)

// ruleSetDraft is the 导入规则集 panel.
type ruleSetDraft struct {
	open  *ui.Signal[bool]
	text  *ui.Signal[string]
	input ui.Element
	asked string // what was last sent to be checked
	given string // a link read elsewhere, for the next import to open with
	gen   int    // an answer to an older question is dropped

	checking  *ui.Signal[bool]
	checked   *ui.Signal[*ruleset.Checked]
	err       *ui.Signal[string]
	dup       *ui.Signal[*routes.Service]
	importing *ui.Signal[bool]
	isPack    *ui.Signal[bool] // the source is a service pack (errIsPack)
}

func newRuleSetDraft() ruleSetDraft {
	return ruleSetDraft{
		open: ui.NewSignal(false), text: ui.NewSignal(""),
		checking: ui.NewSignal(false), checked: ui.NewSignal[*ruleset.Checked](nil), err: ui.NewSignal(""),
		dup: ui.NewSignal[*routes.Service](nil), importing: ui.NewSignal(false), isPack: ui.NewSignal(false),
	}
}

func (u *UI) openRuleSetImport() {
	d := &u.routes.rs
	d.gen++
	d.asked = ""
	d.text.Set(d.given)
	d.given = ""
	d.checking.Set(false)
	d.checked.Set(nil)
	d.err.Set("")
	d.dup.Set(nil)
	d.importing.Set(false)
	d.isPack.Set(false)
	d.open.Set(true)
}

// takeRuleLink takes Loon's rule link, pasted or scanned where a
// subscription goes, to the rule set import; false for any other text. Which
// group its traffic is for is the user's to say: the groups show, and the
// next import opens with the link.
func (u *UI) takeRuleLink(text string) bool {
	src, ok := provider.LoonRules(text)
	if !ok || u.setup.on.Peek() || u.snap.Peek().Imported != nil {
		return false
	}
	u.routes.rs.given = src
	u.openRoutes("", "")
	u.toasts.Update(func(m []string) []string {
		return append(m, i18n.T("这是规则集链接。打开一个路由组，点「导入规则集」，链接已经填好", "This is a rule set link. Open a route group and choose Import rule set: the link is filled in"))
	})
	return true
}

func (u *UI) closeRuleSetImport() {
	d := &u.routes.rs
	d.open.Set(false)
	d.checking.Set(false)
	d.gen++
}

// checkDraft looks at src, the source as typed, a moment after typing
// stops.
func (u *UI) checkDraft(src string) {
	d := &u.routes.rs
	if src == d.asked {
		return
	}
	asked := src
	src, bad := provider.RuleSetSource(src) // the address inside Loon's link
	d.gen++
	gen := d.gen
	d.asked = asked
	d.checked.Set(nil)
	d.err.Set("")
	d.dup.Set(nil)
	d.isPack.Set(false)
	d.checking.Set(false)
	if bad != nil {
		d.err.Set(bad.Error())
		return
	}
	if sv, dup := routes.FindSource(u.builtNow(), src); src != "" && dup {
		d.dup.Set(&sv)
		return
	}
	if src == "" || u.app == nil {
		return
	}
	d.checking.Set(true)
	go func() {
		time.Sleep(400 * time.Millisecond)
		alive := make(chan bool, 1)
		u.win.Update(func() { alive <- d.gen == gen })
		if !<-alive {
			return
		}
		c, err := u.app.checkRuleSet(context.Background(), src)
		u.win.Update(func() {
			if d.gen != gen {
				return
			}
			d.checking.Set(false)
			d.checked.Set(c)
			d.isPack.Set(errors.Is(err, errIsPack))
			if err != nil {
				d.err.Set(err.Error())
			}
		})
	}()
}

// ruleSetImport is the panel: a source, what it holds, and 导入, which is the
// confirmation. r is the group it imports to.
func (u *UI) ruleSetImport(p *pal, all []routes.Route, r routes.Route) {
	st := &u.routes
	d := &st.rs
	ui.Watch(func() string { return strings.TrimSpace(d.text.Get()) }, func(src, _ string) { u.checkDraft(src) })
	ready := func() bool { return d.checked.Get() != nil && !d.importing.Get() }
	add := func() {
		if !ui.Untrack(ready) {
			return
		}
		checked, group := d.checked.Peek(), r.ID
		d.importing.Set(true)
		go func() {
			id, err := u.app.importRuleSet(checked, group)
			u.win.Update(func() {
				d.importing.Set(false)
				if err != nil {
					d.err.Set(err.Error())
					d.checked.Set(nil)
					return
				}
				u.closeRuleSetImport()
				st.svc.Set(id)
				u.clearRuleDraft()
			})
		}()
	}
	cardFrame(ui.Column().Key("import"), p).Style(style.Gap(6), style.Padding(12, 14), style.Margin(0, 0, 10, 0)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			in := ui.TextInput(d.text).Placeholder("https://example.com/rules.yaml").OnSubmit(add).
				Key("src").Ref(&d.input).Label(i18n.T("规则集来源", "Rule set source"))
			if focusUnasked() {
				in.AutoFocus()
			}
			ctlField(in, p, ctlM).Style(style.Font(actMono), style.Grow(1), style.Basis(0), style.MinWidth(0))
			btn(p, i18n.T("选择文件…", "Choose file…")).Key("file").OnClick(func() {
				if u.app == nil {
					return
				}
				go func() {
					path, err := u.app.pickRuleSetFile(bg())
					if err != nil {
						u.toast(err.Error())
					} else if path != "" {
						u.win.Update(func() { d.text.Set(path) })
					}
				}()
			})
		})
		type state struct {
			checking bool
			dup      *routes.Service
			err      string
			checked  *ruleset.Checked
			isPack   bool
		}
		ui.DynamicOn(func() state {
			return state{d.checking.Get(), d.dup.Get(), d.err.Get(), d.checked.Get(), d.isPack.Get()}
		}, func(at state) {
			switch {
			case at.checking:
				shimmer(ui.Text(i18n.T("正在下载并检查…", "Downloading and checking…")).Style(style.FontSize(textMeta), style.TextColor(p.mute)), true, p).Style(style.NoShrink(true))
			case at.dup != nil:
				sv := *at.dup
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Textf(i18n.T("已经导入到「%s」了", "Already imported to %s"), u.routeNow(sv.Group).Name).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
					ui.ButtonBase().Key("see").OnClick(func() { u.closeRuleSetImport(); u.openRoutes(sv.Group, sv.ID) }).Children(func() {
						ui.Text(i18n.T("查看", "View")).Style(style.FontSize(textMeta), style.FontWeight(600), style.Underline(true), style.TextColor(p.ink), style.NoWrap(true))
					})
				})
			case at.isPack: // pasted here, it goes on to the pack's confirmation
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(i18n.T("这是一个服务包，不是规则集。", "This is a service pack, not a rule set.")).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
					ui.ButtonBase().Key("as-pack").OnClick(func() {
						src, _ := provider.RuleSetSource(d.text.Peek())
						u.closeRuleSetImport()
						u.askPackFor(src, r.ID)
					}).Children(func() {
						ui.Text(i18n.T("按服务包导入", "Import as a service pack")).Style(style.FontSize(textMeta), style.FontWeight(600), style.Underline(true), style.TextColor(p.ink), style.NoWrap(true))
					})
				})
			case at.err != "":
				ui.Text(at.err).Style(style.FontSize(textMeta), style.TextColor(p.signal))
			case at.checked != nil:
				set := at.checked.Set
				ui.Text(ruleSetCount(len(set.Rules), set.Skipped)+" · "+fmt.Sprintf(i18n.T("来自 %s", "from %s"), ruleSetWhere(at.checked.Source))).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2))
				ui.Textf(i18n.T("命中的流量走「%s」。和这个路由组里的其他规则一样，按它在列表里的位置匹配：上面的路由组先匹配。", "Matching traffic goes by %s. Like the group's other rules, it is tried where the group is in the list: the groups above come first."), routes.Title(r)).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
			default:
				ui.Text(i18n.T("粘贴规则集链接，或选择本地 .yaml / .list 文件。", "Paste a link to a rule set, or choose a local .yaml or .list file.")).Style(style.FontSize(textMeta), style.TextColor(p.faint))
			}
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(2, 0, 0, 0)).Children(func() {
			ui.Spacer()
			btn(p, i18n.T("取消", "Cancel")).Key("cancel").OnClick(u.closeRuleSetImport)
			btn(p, i18n.T("导入", "Import")).Key("import").Style(ui.LiveOpacity(func() float32 {
				if ready() {
					return 1
				}
				return .45
			})).OnClick(add)
		})
	})
}

func ruleSetCount(n, skipped int) string {
	s := fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), n)
	if skipped > 0 {
		s += fmt.Sprintf(i18n.T("，跳过 %d 条不支持的", ", %d unsupported skipped"), skipped)
	}
	return s
}

// ruleSetWhere is a source in a word or two: a link's host.
func ruleSetWhere(source string) string {
	if ruleset.Local(source) {
		return i18n.T("本地文件", "Local file")
	}
	_, rest, _ := strings.Cut(source, "://")
	host, _, _ := strings.Cut(rest, "/")
	return host
}

func ruleSetUpdated(v RuleSetView) string {
	return fmt.Sprintf(i18n.T("%s更新", "updated %s"), strings.ToLower(ago(v.UpdatedAt)))
}

// ruleSetRowWord is a rule set in its row, under its name. Read in a
// binding, it follows the rule sets.
func (u *UI) ruleSetRowWord(s routes.Service) (string, bool) {
	v, ok := u.snap.Get().RuleSets[s.ID]
	switch {
	case s.Off:
		return i18n.T("已停用，这些规则不再生效", "Off: these rules no longer apply"), false
	case !ok:
		return i18n.T("本地副本不见了，点开后更新", "The saved copy is gone. Open it and update"), true
	case v.Error != "":
		return i18n.T("更新失败，继续使用上次的规则", "Update failed; still using the last rules"), true
	}
	return fmt.Sprintf(i18n.T("%d 条规则", "%d rules"), v.Count) + " · " + ruleSetUpdated(v) + " · " + ruleSetWhere(s.Source), false
}

// ruleSetBody is an open rule set: where it comes from, how that is going,
// and a taste of what it holds, made anew as they change.
func (u *UI) ruleSetBody(p *pal, s routes.Service) {
	local := ruleset.Local(s.Source)
	busy := func() bool { return u.pending("ruleset:" + s.ID) }
	ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(4, 0, 0, 0)).Children(func() {
		ui.Text(s.Source).Style(style.Font(actMono), style.FontSize(textMeta), style.TextColor(p.ink2), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0)).Tooltip(s.Source)
		label := i18n.T("更新", "Update")
		if local {
			label = i18n.T("重新读取", "Read again")
		}
		btn(p, label).Key("update").OnClick(func() {
			if !busy() && u.app != nil {
				u.do(func() error { return u.app.updateRuleSet(bg(), s.ID) })
			}
		})
	})
	key := func() string {
		v, have := u.snap.Get().RuleSets[s.ID]
		return fmt.Sprintf("%v %v %+v", busy(), have, v)
	}
	ui.DynamicOn(key, func(string) {
		v, have := u.snap.Peek().RuleSets[s.ID]
		switch {
		case ui.Untrack(busy):
			shimmer(ui.Text(i18n.T("正在更新…", "Updating…")).Style(style.FontSize(textMeta), style.TextColor(p.mute)), true, p).Style(style.NoShrink(true))
		case !have:
			ui.Text(i18n.T("本地副本不见了，点更新重新获取", "The saved copy is gone. Update to fetch it again")).Style(style.FontSize(textMeta), style.TextColor(p.signal))
		case v.Error != "":
			ui.Textf(i18n.T("更新失败，继续使用上次的 %d 条规则：%s", "Update failed; still using the last %d rules: %s"), v.Count, v.Error).Style(style.FontSize(textMeta), style.TextColor(p.signal))
		default:
			how := i18n.T("每天自动更新", "updates daily")
			if local {
				how = i18n.T("本地文件，不自动更新", "local file, doesn't update by itself")
			}
			ui.Text(ruleSetCount(v.Count, v.Skipped)+" · "+ruleSetUpdated(v)+" · "+how).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		}
		if !have {
			return
		}
		ui.Column().Children(func() {
			for _, l := range v.Preview {
				ui.Row().Key(l.Text).Style(style.Gap(10), style.Padding(5, 0), style.Align(style.Center), style.BorderColor(p.hair2), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					kindMark(p.mute, l.Kind)
					ui.Text(l.Shown()).Style(style.Font(actMono), style.FontSize(textBody), style.TextColor(p.ink), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0))
				})
			}
		})
		if more := v.Count - len(v.Preview); more > 0 {
			ui.Textf(i18n.T("还有 %d 条，由来源维护，这里不能单独改。", "%d more, kept by the source; they can't be edited here."), more).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		}
	})
}

// matchRuleSet lets 测试一个地址 look inside the rule sets.
func (u *UI) matchRuleSet() func(id, host, ip string) (string, bool) {
	if u.app == nil {
		return nil
	}
	return u.app.matchRuleSet
}
