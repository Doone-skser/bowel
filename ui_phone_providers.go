package main

// 手机上的提供商：tab 里是来源的列表（一行一个，点进详情），底部是导入
// 栏（粘贴的输入框、扫码、＋更多添加方式）；详情是推进来的一页
// （/providers/{id}），更新、测速、启用在上面，其余操作收进「更多」的
// 操作菜单；节点表换成一行一个节点的列表。桌面宽度下不画这里的东西。
// 设计稿：prototype/mobile-v2.html 的 provider()。

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

func init() {
	phonePage("/providers/{id}", func(u *UI, p *pal, r *ui.Route) {
		u.provPhoneDetail(p, r, r.Param("id"))
	})
}

// provPhoneLine 是列表的一行：一个来源（rule 时上面一条分隔线），或一段的
// 标题（sec）。
type provPhoneLine struct {
	sec  string
	top  bool // a title with nothing above it
	pv   ProviderView
	rule bool
}

func (l provPhoneLine) key() string {
	if l.sec != "" {
		return "sec:" + l.sec
	}
	return "p:" + l.pv.ID
}

// provPhoneLines 是列表的各行：订阅（下面还有别的段时带标题）、本地节点、
// 已停用，各段里按来源自己的顺序。
func provPhoneLines(ps []ProviderView) []provPhoneLine {
	main, local, off := provListed(ps)
	var out []provPhoneLine
	list := func(pvs []ProviderView) {
		for i, pv := range pvs {
			out = append(out, provPhoneLine{pv: pv, rule: i > 0})
		}
	}
	// With other sections under it, the first has its title too.
	if len(main) > 0 && len(local)+len(off) > 0 {
		word := i18n.T("订阅", "Subscriptions")
		if slices.ContainsFunc(main, func(pv ProviderView) bool { return pv.Kind != "subscription" }) {
			word = i18n.T("订阅和配置文件", "Subscriptions and files")
		}
		out = append(out, provPhoneLine{sec: word})
	}
	list(main)
	if len(local) > 0 {
		out = append(out, provPhoneLine{sec: i18n.T("本地节点", "Local nodes")})
		list(local)
	}
	if len(off) > 0 {
		out = append(out, provPhoneLine{sec: i18n.T("已停用", "Disabled")})
		list(off)
	}
	if len(out) > 0 {
		out[0].top = out[0].sec != ""
	}
	return out
}

// provPhoneList 是提供商 tab：标题、全部更新、来源列表，底部导入栏。
func (u *UI) provPhoneList(p *pal) {
	count := func() int { return len(u.snap.Get().Providers) }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Padding(0, phoneX, 0, 0)).Children(func() {
			phoneTitle(p, i18n.T("提供商", "Providers")).Style(style.Grow(1))
			u.provPhoneUpdateAll(p)
		})
		at := ui.NewScrollState()
		phoneTitleEdge(p, at)
		ui.ScrollView().Key("phone-provs").TrackScroll(at).Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(0, 0, space4, 0)).Children(func() {
			ui.Show(func() bool { return count() == 0 }, func() {
				ui.Column().Style(style.Padding(0, phoneX)).Children(func() { u.provEmpty(p) })
			}, func() {
				lines := ui.NewMemoFunc(func() []provPhoneLine { return provPhoneLines(u.snap.Get().Providers) }, provSame)
				ui.For(lines, provPhoneLine.key, func(l provPhoneLine) {
					if l.sec != "" {
						sec := phoneSec(p, l.sec)
						if l.top { // the list's title: nothing above it
							sec.Style(style.Padding(space2, phoneX, 4, phoneX))
						}
						return
					}
					ui.Column().Style(provRowMotion()).Children(func() {
						if l.rule {
							phoneRule(p)
						}
						id := l.pv.ID
						ui.DynamicOn(func() bool { return count() > 1 }, func(more bool) {
							var drag any
							if more {
								drag = provDrag(id)
							}
							phoneSorts(p, "sorts:"+id, drag, func(b ui.Element) func() { return u.sortsProv(p, b, id) }, func() { u.provPhoneOpen(id) }, func() { u.provPhoneItem(p, l.pv) })
						})
					})
				})
				ui.Show(func() bool { return count() > 1 }, func() {
					ui.Text(i18n.T("节点按这里的顺序排列；按住左边的手柄可以拖动调整。", "Nodes are listed in this order; drag a source by the handle at its left to move it.")).
						Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.Padding(space4, phoneX, 0, phoneX))
				})
			})
		})
		u.provPhoneDock(p)
	})
}

// provPhoneUpdateAll 是标题右边的「全部更新」，有订阅时才有。
func (u *UI) provPhoneUpdateAll(p *pal) {
	type state struct{ subs, busy bool }
	ui.DynamicOn(func() state {
		subs := slices.ContainsFunc(u.snap.Get().Providers, func(pv ProviderView) bool { return pv.Kind == "subscription" && pv.Enabled })
		return state{subs, u.pending("providers")}
	}, func(st state) {
		if !st.subs {
			return
		}
		label := i18n.T("全部更新", "Update all")
		if st.busy {
			label = i18n.T("正在更新…", "Updating…")
		}
		b := ui.ButtonBase().Key("update-all").Style(style.Direction(style.Horizontal), style.Gap(6), style.Height(phoneTap), style.Padding(0, 12), style.Align(style.Center), style.Radius(p.r(radiusPanel)),
			style.Pressed(style.Background(p.hair2))).Label(i18n.T("全部更新", "Update all"))
		b.OnClick(func() {
			if u.app != nil && !st.busy {
				u.do(func() error { return u.app.updateAll(bg()) })
			}
		}).Children(func() {
			ui.Icon(refreshIcon).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(p.ink2))
			shimmer(p.word(label).Style(style.FontSize(phoneTextBody), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true)), st.busy, p)
		})
	})
}

// provPhoneOpen 推进来源 id 的详情。
func (u *UI) provPhoneOpen(id string) {
	u.provSelect(id)
	u.phonePush("/providers/" + id)
}

// provPhoneItem 是列表里的一个来源：灯、名字、节点数和 ›；有流量额度时
// 下面一条剩余，再下面一行小字和还剩多少（先流量后天数）。点了推进它的详情。
func (u *UI) provPhoneItem(p *pal, pv ProviderView) {
	pr := &u.prov
	id := pv.ID
	counts := ui.NewMemo(func() provCount { return provCounts(u.provNodesOf(id), pr.tid.Get(), nil) })
	busy := ui.NewMemo(func() bool { return u.provBusy(pv) })
	b := phoneRow(p).Key(id).Style(style.Width(style.Fill), style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(6), style.Padding(12, phoneX)).Label(pv.Name)
	b.OnClick(func() { u.provPhoneOpen(id) }).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(p.r(radiusTag)), style.NoShrink(true),
				style.Background(func() style.Color { return u.provDot(p, pv, counts.Get()) }))
			ui.DynamicOn(busy.Get, func(busy bool) {
				name := p.word(pv.Name).Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Basis(0), style.MinWidth(0))
				if !pv.Enabled {
					name.Style(style.TextColor(p.mute))
				}
				shimmer(name, busy, p)
			})
			ui.DynamicOn(func() string {
				n := counts.Get()
				switch total := n.total(); {
				case !pv.Enabled:
					return nodesCount(max(pv.Nodes, len(u.provNodesOf(id))))
				case total == 0:
					return nodesCount(pv.Nodes)
				case n.untested == total:
					return nodesCount(total)
				default:
					return fmt.Sprintf("%d/%d", n.good+n.slow, total)
				}
			}, func(word string) { cellNum(word, 14, p.mute).Style(style.NoShrink(true)) })
			phoneChevron(p.faint, false)
		})
		// The nodes that answer, are slow, fail or are untested, as on the
		// desktop's list (provStrip), under the name.
		ui.Row().Style(style.Margin(0, 0, 0, 18)).Children(func() {
			ui.DynamicOn(counts.Get, func(n provCount) { provStrip(p, n, pv.Enabled) })
		})
		if us := pv.Usage; us != nil && us.Total > 0 {
			frac := min(1, max(0, 1-float32(us.Upload+us.Download)/float32(us.Total)))
			col := p.ink2
			if frac < .1 {
				col = p.warn
			}
			meter(p, frac, col, 4).Style(style.Margin(0, 0, 0, 18))
		}
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(0, 0, 0, 18), style.MinWidth(0)).Children(func() {
			left, col := provLeft(p, pv)
			line := provKindWord(pv.Kind)
			if pv.Kind == "subscription" {
				line += " · " + i18n.T("自动更新：", "Auto-update: ") + provAutoWord(pv.AutoUpdateMinutes)
			}
			ui.Text(line).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			if left != "" {
				ui.Spacer()
				cellNum(left, 13, col).Style(style.NoShrink(true))
			}
		})
	})
}

// provPhoneDock 是底部的导入栏：粘贴订阅或节点链接的输入框，有字时是
// 「添加」，没字时是扫码；＋ 是其余的添加方式。
func (u *UI) provPhoneDock(p *pal) {
	c := ui.Current()
	pr := &u.prov
	more := phoneSheetOpen("prov-add")
	scan := phoneSheetOpen("prov-scan")
	typed := func() bool { return strings.TrimSpace(pr.input.Get()) != "" }
	ui.Column().Key("dock").Style(style.NoShrink(true), style.Background(p.paper), style.BorderColor(p.hair2), style.Padding(space2, phoneX, space2, phoneX), style.Gap(space2), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Show(typed, func() { u.provDetectLine(p) })
		ui.Row().Style(style.Gap(space2), style.Align(style.End)).Children(func() {
			ui.Box().Key("field").Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				u.provField(p, u.provAdd).Lines(1, 4).Placeholder(i18n.T("粘贴订阅或节点链接", "Paste a link")). // the longer English wrapped in the one line
															Style(style.Width(style.Fill), style.MinHeight(phoneTap), style.Padding(11, 12), style.Radius(p.r(radiusPanel)), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair), style.FontSize(phoneTextBody),
						style.FocusWithin(style.BorderColor(p.ink)))
			})
			// 添加 while there is text or it is being added, 扫码 otherwise.
			const (
				dockScan = iota
				dockAdd
				dockAdding
			)
			ui.DynamicOn(func() int {
				switch {
				case u.pending("add"):
					return dockAdding
				case typed():
					return dockAdd
				}
				return dockScan
			}, func(st int) {
				if st == dockScan {
					u.provPhoneIcon(p, "scan", scanIcon, i18n.T("扫码", "Scan QR")).OnClick(func() { scan.Set(true) })
					return
				}
				label := i18n.T("添加", "Add")
				if st == dockAdding {
					label = i18n.T("添加中…", "Adding…")
				}
				phoneBtn(p, label, true).Key("add").OnClick(func() {
					if st != dockAdding {
						u.provAdd(pr.input.Peek())
					}
				})
			})
			u.provPhoneIcon(p, "more", nil, i18n.T("更多添加方式", "More ways to add")).OnClick(func() { more.Set(true) })
		})
	})
	paste := phoneAction{label: i18n.T("从剪贴板粘贴", "Paste from the clipboard"), sub: i18n.T("订阅链接、节点链接或 Clash 配置", "A subscription link, node links or a Clash config"), run: func() {
		if s := strings.TrimSpace(c.Clipboard().Text()); s != "" {
			u.provFill(s)
		} else {
			u.toast(i18n.T("剪贴板里没有文字", "There is no text on the clipboard"))
		}
	}}
	phoneActions(p, scan, i18n.T("扫码添加", "Add by QR code"), "", u.provPhoneScanActs)
	acts := []phoneAction{paste}
	acts = append(acts, u.tvPhoneAction()...) // 从手机发送链接 (ui_tv.go)
	acts = append(acts, u.provPhoneScanActs()...)
	acts = append(acts,
		phoneAction{label: i18n.T("选择文件…", "Choose file…"), sub: i18n.T("上传 Clash 配置或节点文件", "Upload a Clash config or a file of nodes"), run: func() { u.provPickFile(u.toast) }},
		phoneAction{label: i18n.T("创建复合节点…", "Create composite node…"), sub: i18n.T("先经过一个节点（入口），再从另一个节点（落地）出去", "Go through one node (the entry), then out by another (the landing)"), run: func() { u.provChainOpen(nil) }},
	)
	phoneActions(p, more, i18n.T("添加提供商", "Add provider"), "", func() []phoneAction { return acts })
}

// provPhoneScanActs 是读二维码的几种方式，桌面「扫码」菜单里的那些。
func (u *UI) provPhoneScanActs() []phoneAction {
	acts := []phoneAction{
		{label: i18n.T("用摄像头扫描", "Scan with the camera"), sub: i18n.T("对准手机或纸上的二维码", "Hold up a code on a phone or paper"), run: u.provCameraOpen},
	}
	if !onMobile { // a phone has no other displays to read
		acts = append(acts, phoneAction{label: i18n.T("扫描屏幕上的二维码", "Scan the screen"), run: func() {
			if u.app != nil {
				u.provQRScreen()
			}
		}})
	}
	acts = append(acts,
		phoneAction{label: i18n.T("从图片读取…", "From a picture…"), run: func() {
			if u.app != nil {
				u.provQR(u.app.qrImageFile)
			}
		}},
		phoneAction{label: i18n.T("从剪贴板里的图片读取", "From a picture on the clipboard"), run: func() {
			if u.app == nil {
				return
			}
			u.provQR(func(context.Context) (string, error) {
				s, ok, err := u.app.qrClipboard()
				if !ok && err == nil {
					err = errors.New(i18n.T("剪贴板里没有图片", "There is no picture on the clipboard"))
				}
				return s, err
			})
		}},
	)
	return acts
}

// provPhoneIcon 是导入栏里 44×44 的图标按钮；icon 为 nil 时画一个 ＋。
func (u *UI) provPhoneIcon(p *pal, key string, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Width(phoneTap), style.Height(phoneTap), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.Radius(p.r(radiusPanel)), style.BorderWidth(1), style.BorderColor(p.hair), style.Background(p.card),
		style.Pressed(style.Background(p.hair2))).Label(label)
	return b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.Width(20), style.Height(20), style.TextColor(p.ink2))
			return
		}
		ui.Text("＋").Style(style.FontSize(phoneTextTitle), style.TextColor(p.ink2))
	})
}

// ---- 详情 ----

// provPhoneDetail 是推进来的来源详情：名字和用量，更新 / 测速 / 启用，
// 说明，再是节点列表；其余操作在「更多」里。
func (u *UI) provPhoneDetail(p *pal, r *ui.Route, id string) {
	c := ui.Current()
	pr := &u.prov
	shown := func() bool { return u.phoneShown(r) }
	// The dialogs this page opens (分享, 删除, 链, …) show over it: drawn
	// on the list's page under it, this page would cover them.
	ui.Show(shown, func() { u.provDialogs(p) })
	ui.Watch(shown, func(on, _ bool) {
		if on {
			u.provSelect(id)
		}
	})
	cur := ui.NewMemoFunc(func() ProviderView { return u.providerView(id) }, provSame)
	r.Title(func() string {
		if name := cur.Get().Name; name != "" {
			return name
		}
		return i18n.T("提供商", "Provider")
	})
	ui.Show(func() bool { return cur.Get().ID == "" }, func() {
		ui.Text(i18n.T("这个来源已经删除。", "This source is gone.")).Style(style.FontSize(phoneTextBody), style.TextColor(p.mute), style.Padding(space4, phoneX))
	}, func() {
		busy := ui.NewMemo(func() bool { return u.provBusy(cur.Get()) })
		nodes := ui.NewMemoFunc(func() []NodeView { return u.provNodesOf(id) }, provSame)
		more := phoneSheetOpen("prov-more:" + id)
		ui.ScrollView().Key("prov:"+id).Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Gap(space2), style.Padding(space1, phoneX, space3, phoneX)).Children(func() {
				// The page's head says the name: it isn't said twice, but
				// while it is renamed.
				ui.Show(func() bool { return pr.renaming.Get() == id }, func() { u.provPhoneRename(p, id) })
				ui.Row().Style(style.Wrap(true), style.GapX(space3), style.GapY(space2), style.Align(style.Center)).Children(func() {
					ui.Dynamic(func() {
						pv := cur.Get()
						u.provGauge(p, pv)
						u.provPhoneMeta(p, pv, busy.Get())
					})
				})
				ui.Row().Style(style.Wrap(true), style.Gap(space2), style.Align(style.Center), style.Margin(space1, 0, 0, 0)).Children(func() {
					ui.Dynamic(func() { u.provPhoneActions(p, cur.Get(), busy.Get(), more) })
				})
				ui.Dynamic(func() { u.provLines(p, cur.Get(), nodes.Get()) })
			})
			// The nodes on the card, under a line, as the desktop's table.
			ui.Column().Key("body").Style(style.MinHeight(func() float32 { return c.Size().Get().Height / 2 }), style.Margin(space2, 0, 0, 0), style.Background(p.card), style.BorderColor(p.hair), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				u.provPhoneNodes(p, cur)
			})
		})
		ui.Dynamic(func() { u.provPhoneMore(p, cur.Get(), more) })
	})
}

// provPhoneRename 是改名：输入框，取消和保存；回车和离开输入框也保存。
func (u *UI) provPhoneRename(p *pal, id string) {
	pr := &u.prov
	keep := func() {
		if pr.renaming.Peek() == id {
			u.provRename(id, pr.newName.Peek())
		}
	}
	ui.TextInput(pr.newName).OnSubmit(keep).Key("rename").Style(style.Width(style.Fill), style.MinHeight(phoneTap), style.Padding(10, 12), style.Radius(p.r(radiusCard)), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.ink), style.FontSize(phoneTextTitle), style.FontWeight(600)).
		Label(i18n.T("名称", "Name")).AutoFocus().OnFocusLeave(keep)
	ui.Row().Style(style.Gap(space2)).Children(func() {
		ui.Spacer()
		phoneBtn(p, i18n.T("取消", "Cancel"), false).Key("rename-cancel").OnClick(func() { pr.renaming.Set("") })
		phoneBtn(p, i18n.T("保存", "Save"), true).Key("rename-save").OnClick(keep)
	})
}

// provPhoneActions 是更新（或重新读取）、测速、复制链接、链的修改、更多，
// 和启用。
func (u *UI) provPhoneActions(p *pal, pv ProviderView, busy bool, more *ui.Signal[bool]) {
	c := ui.Current()
	id := pv.ID
	if pv.Enabled {
		switch pv.Kind {
		case "subscription":
			provPhoneBtn(p, i18n.T("更新", "Update"), false).Key("update").OnClick(func() {
				if u.app != nil && !busy {
					u.do(func() error { return u.app.updateProvider(bg(), id) })
				}
			})
		case "file":
			provPhoneBtn(p, i18n.T("重新读取", "Reload"), false).Key("reload").OnClick(func() {
				if u.app != nil && !busy {
					u.do(func() error { return u.app.reloadProvider(bg(), id) })
				}
			})
		}
	}
	if pv.Enabled && pv.Nodes > 0 {
		u.provPhoneTest(p, pv)
	}
	if provShares(pv.Kind) {
		// An icon: in words it would push 启用 onto a line of its own.
		ui.ButtonBase().Key("copy").Style(style.Width(provPhoneH), style.Height(provPhoneH), style.Align(style.Center), style.Justify(style.Center), style.Radius(p.r(radiusBox)), style.BorderWidth(1), style.BorderColor(p.hair), style.Background(p.card), style.NoShrink(true),
			style.Pressed(style.BorderColor(p.ink), style.Background(p.hair2))).Label(provCopyWord(pv.Kind)).
			OnClick(func() { u.provCopy(c, pv) }).Children(func() {
			ui.Icon(provCopyIcon).Style(style.Width(18), style.Height(18), style.TextColor(p.ink))
		})
	}
	if pv.Chain != nil {
		provPhoneBtn(p, i18n.T("修改入口和落地", "Change entry and landing"), false).Key("chain").OnClick(func() { u.provChainOpen(&pv) })
	}
	provPhoneBtn(p, i18n.T("更多", "More"), true).Key("more").OnClick(func() { more.Set(true) })
	ui.Spacer()
	u.provPhoneEnabled(p, pv)
}

// provPhoneMeta 是更新于几时，和订阅的自动更新间隔（面板里选）。
func (u *UI) provPhoneMeta(p *pal, pv ProviderView, busy bool) {
	// A binding: how long ago goes on counting (agoNow).
	meta := func() string {
		var meta string
		switch {
		case busy:
			meta = i18n.T("正在更新…", "Updating…")
		case pv.Kind == "subscription" || !pv.UpdatedAt.IsZero():
			meta = i18n.T("更新于 ", "Updated ") + agoNow(pv.UpdatedAt)
		}
		if w := provUsageWord(pv); w != "" {
			if meta != "" {
				meta += " · "
			}
			meta += w
		}
		return meta
	}
	if ui.Untrack(meta) != "" {
		shimmer(ui.Text(meta).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.NoWrap(true)), busy, p)
	}
	if pv.Kind != "subscription" {
		return
	}
	mins, labels := provAutoOptions(pv)
	id := pv.ID
	sel := max(0, slices.Index(mins, max(0, pv.AutoUpdateMinutes)))
	provPhonePill(p, "auto:"+id, i18n.T("自动更新", "Auto-update"), labels, func() int { return sel }, nil, func(i int) {
		h := mins[i]
		if u.app != nil {
			u.do(func() error { return u.app.setAutoUpdate(id, h) })
		}
	})
}

// provPhoneTest 是测速：正在测时是「停止」；否则点了从面板里选测哪个
// 路由的目标（桌面测速菜单里的那些）。
func (u *UI) provPhoneTest(p *pal, pv ProviderView) {
	pr := &u.prov
	id := pv.ID
	ui.DynamicOn(func() bool { return u.pending("test-provider:" + id) }, func(testing bool) {
		if testing {
			provPhoneBtn(p, i18n.T("停止测速", "Stop test"), false).Key("stop").OnClick(func() {
				if u.app != nil {
					go u.app.stopProviderTest(id)
				}
			})
			return
		}
		open := phoneSheetOpen("prov-test:" + id)
		provPhoneBtn(p, i18n.T("测速", "Test"), true).Key("test").OnClick(func() { open.Set(true) })
		// What the groups test on, as the sheet opens: its size and its
		// rows are both worked out then.
		targets := func() []phoneOpt {
			var opts []phoneOpt
			for _, t := range ui.Untrack(u.provTargets) {
				opts = append(opts, phoneOpt{ID: t.route, Label: t.verb, Sub: t.host})
			}
			return opts
		}
		n := fmt.Sprintf(i18n.T("测 %d 个节点", "Tests %d nodes"), pv.Nodes)
		if h := len(pv.Hidden); h > 0 {
			n += fmt.Sprintf(i18n.T("，不使用的 %d 个不测", "; the %d not in use are skipped"), h)
		}
		phoneSheetFit(p, open, i18n.T("测速", "Test"), n, func(w float32) float32 {
			var rows []phoneLine
			for _, o := range targets() {
				rows = append(rows, phoneLine{o.Label, phoneTextBody, o.Sub})
			}
			return phoneRowsNeed(p, w, 18+space3, rows)
		}, func() {
			for i, o := range targets() {
				if i > 0 {
					phoneRule(p)
				}
				route := o.ID
				phoneRow(p).Key(route).Style(style.Width(style.Fill)).Label(o.Label).OnClick(func() {
					open.Set(false)
					if route == "default" {
						pr.tid.Set("")
					} else {
						pr.tid.Set(route)
					}
					if u.app != nil {
						u.do(func() error { return u.app.testProviderOn(bg(), id, route) })
					}
				}).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(o.Label).Style(style.FontSize(phoneTextBody), style.FontWeight(500), style.TextColor(p.ink))
						ui.Text(o.Sub).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.SingleLine(true), style.Ellipsis("…"))
					})
					ui.Text(func() string {
						if tid := pr.tid.Get(); tid == route || tid == "" && route == "default" {
							return "✓"
						}
						return ""
					}).Style(style.FontSize(phoneTextRow), style.FontWeight(600), style.TextColor(p.accentLine), style.Width(18), style.NoShrink(true))
				})
			}
		})
	})
}

// provPhoneMore 是详情的「更多」：重命名、上移下移、用不用它的配置、
// 分享、删除，桌面「更多」菜单和拖动排序的那些。
func (u *UI) provPhoneMore(p *pal, pv ProviderView, open *ui.Signal[bool]) {
	pr := &u.prov
	id := pv.ID
	r := pv.Routing
	acts := []phoneAction{{label: i18n.T("重命名", "Rename"), run: func() {
		pr.newName.Set(pv.Name)
		pr.renaming.Set(id)
	}}}
	// 上移 and 下移 are by where it is among the sources now: its place
	// changes without the source itself changing, so they are made from
	// the order, followed, as the sheet's rows are.
	order := ui.NewMemoFunc(func() []string {
		var ids []string
		for _, o := range u.snap.Get().Providers {
			ids = append(ids, o.ID)
		}
		return ids
	}, slices.Equal[[]string])
	moves := func() []phoneAction {
		list := order.Get()
		at := slices.Index(list, id)
		if len(list) < 2 || at < 0 {
			return nil
		}
		return []phoneAction{
			{label: i18n.T("上移", "Move up"), sub: i18n.T("节点按来源的顺序排列", "Nodes are listed in the sources' order"), off: at == 0, run: func() {
				if at > 0 {
					u.moveProvider(id, list[at-1])
				}
			}},
			{label: i18n.T("下移", "Move down"), off: at == len(list)-1, run: func() {
				if at < len(list)-1 {
					u.moveProvider(id, list[at+1])
				}
			}},
		}
	}
	if r.Problem == "" && r.Groups > 0 && pv.Enabled {
		mark := func(on bool) string {
			if on {
				return "✓ "
			}
			return ""
		}
		acts = append(acts,
			phoneAction{label: mark(!r.InUse) + i18n.T("仅使用节点", "Use its nodes only"), run: func() {
				if r.InUse {
					u.useRouting("")
				}
			}},
			phoneAction{label: mark(r.InUse) + i18n.T("使用其提供配置", "Use its config"), sub: fmt.Sprintf(i18n.T("%d 个路由组、%d 条规则", "%d route groups, %d rules"), r.Groups, r.Rules), run: func() {
				if r.InUse {
					return
				}
				if snap := u.snap.Peek(); len(ui.Untrack(u.shownSettings).Rules)+len(snap.RuleSets) > 0 {
					pr.useID = id
					pr.useOpen.Set(true)
				} else {
					pr.offer.Set("")
					u.useRouting(id)
				}
			}},
		)
	}
	if pv.Kind == "subscription" {
		acts = append(acts, phoneAction{label: i18n.T("修改订阅链接…", "Change link…"), sub: i18n.T("名称、节点和路由组不变", "Its name, nodes and route groups stay"), run: func() { u.provSourceOpen(id) }})
	}
	if pv.Kind == "subscription" || pv.Kind == "link" {
		acts = append(acts, phoneAction{label: i18n.T("分享", "Share"), sub: i18n.T("二维码和链接", "QR code and link"), run: func() { u.provShareOpen(id) }})
	}
	acts = append(acts, phoneAction{label: i18n.T("删除", "Delete"), danger: true, run: func() {
		pr.delID = id
		pr.delOpen.Set(true)
	}})
	sub := ""
	if pv.Source != "" {
		sub = provKindWord(pv.Kind) + " · " + phoneTrim(pv.Source)
	}
	phoneActions(p, open, pv.Name, sub, func() []phoneAction { return slices.Concat(acts[:1], moves(), acts[1:]) })
}

// ---- 节点 ----

// provPhoneSorts 是排序的选项，和它们的字。
var provPhoneSorts = []string{"", "name", "place", "delay", "ping", "proto", "hist", "use"}

func provPhoneSortWords() []string {
	return []string{i18n.T("来源顺序", "Source order"), i18n.T("节点名", "Name"), i18n.T("出口位置", "Exit location"), phoneViaWord(), phonePingWord(), i18n.T("协议", "Protocol"), i18n.T("最近 12 次", "Last 12"), i18n.T("正在用", "In use by")}
}

// provPhoneNodes 是节点列表：筛选（关键字、状态、地区、分组、排序）在
// 上面，一行一个节点。
func (u *UI) provPhoneNodes(p *pal, cur *ui.Memo[ProviderView]) {
	pr := &u.prov
	tab := u.provTableOf(cur)
	// Sorted by a number the tests change (a delay), the nodes hold still
	// under a finger, as the desktop's connections under the pointer. Not
	// in groups, whose order the rows' places make.
	held := ui.NewMemoFunc(func() []provNode {
		shown := tab.shown.Get()
		sig := fmt.Sprint(cur.Get().ID, pr.q.Get(), pr.states.Get(), pr.regions.Get(), pr.sortCol.Get(), pr.sortDir.Get(), pr.group.Get())
		if pr.hold.Get() && sig == pr.heldSig && pr.sortCol.Get() != "" && pr.group.Get() == "" {
			shown = holdOrder(shown, pr.held, func(r provNode) string { return r.n.Name })
		}
		pr.held, pr.heldSig = shown, sig
		return shown
	}, provSame)
	items := ui.NewMemoFunc(func() []provTableItem { return provTableItems(held.Get(), pr.group.Get(), pr.shut.Get()) }, provSame)

	ui.Column().Key("filters").Style(style.Gap(space2), style.Padding(space3, phoneX, space2, phoneX)).Children(func() {
		ui.TextInput(pr.q).Placeholder(i18n.T("关键字，多个用逗号分开", "Keywords, separated by commas")).Key("q").
			Style(style.Width(style.Fill), style.Height(provPhoneH), style.Padding(0, 12), style.Radius(p.r(radiusBox)), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair), style.FontSize(phoneTextNote),
				style.FocusWithin(style.BorderColor(p.ink))).
			Label(i18n.T("筛选节点", "Filter nodes"))
		// The four choices on one line that scrolls sideways, as chips:
		// on two lines of boxes they stood taller than the nodes' head.
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Margin(0, -phoneX)).Key("chips").Children(func() {
			ui.Row().Style(style.Gap(space2), style.Align(style.Center), style.Padding(0, phoneX)).Children(func() {
				u.provFilterMulti(p, tab.rows)
				// The sort before the grouping, in sight at a phone's width:
				// sorted by a column, its arrow follows its name, in ink, as
				// on the desktop's head.
				provPhonePill(p, "sort", i18n.T("排序", "Sort"), provPhoneSortWords(), func() int { return max(0, slices.Index(provPhoneSorts, pr.sortCol.Get())) }, func() {
					ui.DynamicOn(func() int {
						if pr.sortCol.Get() == "" {
							return 0
						}
						return pr.sortDir.Get()
					}, func(dir int) {
						if dir != 0 {
							sortMark(dir > 0, p.ink)
						}
					})
				}, func(i int) {
					pr.sortCol.Set(provPhoneSorts[i])
					if provPhoneSorts[i] == "" {
						pr.sortDir.Set(0)
					} else {
						pr.sortDir.Set(1)
					}
				})
				provPhonePill(p, "group", i18n.T("分组", "Group"), provGroupWords(), func() int { return max(0, slices.Index(provGroupVals, pr.group.Get())) }, nil,
					func(i int) { pr.group.Set(provGroupVals[i]) })
				ui.Show(func() bool { return len(pr.states.Get()) > 0 || len(pr.regions.Get()) > 0 || pr.q.Get() != "" }, func() {
					link(p, i18n.T("清除", "Clear"), func() {
						pr.states.Set(nil)
						pr.regions.Set(nil)
						pr.q.Set("")
					})
				})
			})
		})
	})
	// What the rows lay out by, from the page's width less what stands
	// beside their lines: the tick and the insets.
	c := ui.Current()
	cols := ui.NewMemo(func() phoneNodeCols {
		return phoneNodeColsFor(p, c.Size().Get().Width-phoneTap-2*space1-phoneX, false)
	})
	// The numbers' names stay at the top as the nodes scroll under them.
	ui.DynamicOn(func() phoneNodeCols {
		if len(tab.shown.Get()) == 0 {
			return phoneNodeCols{}
		}
		return cols.Get()
	}, func(cols phoneNodeCols) {
		if cols == (phoneNodeCols{}) { // no node to name them for
			return
		}
		phoneNodeHead(p, cols, 0, func() {
			ui.Text(i18n.T("名称", "Name")).Style(style.FontSize(phoneNodeSmall), style.FontWeight(600), style.TextColor(p.mute), style.Padding(0, 0, 0, phoneTap+space1))
		}).Key("cols").Style(style.Position(style.Sticky), style.Top(0), style.Padding(0, phoneX, 0, space1), style.Background(p.card))
	})
	// The page scrolls as a whole (provPhoneDetail): the list is as high as
	// its rows, and makes a node's only while it shows, or is a screen
	// from it. 500 nodes made at once stalled the push on Android.
	listItems := ui.NewMemoFunc(func() []provListRow {
		rows := provListRows(cur.Get(), len(tab.rows.Get()), len(tab.shown.Get()), items.Get())
		for i := range rows {
			rows[i].cols = cols.Get()
		}
		return rows
	}, nil)
	nodes := ui.List(listItems, func(r provListRow) string { return r.id }, func(r provListRow, _ ui.ListRow) {
		switch r.kind {
		case 1:
			ui.Text(r.msg).Style(style.FontSize(phoneTextNote), style.TextColor(p.mute), style.Padding(space3, phoneX))
		case 2:
			ui.Textf(i18n.T("还有 %d 个节点…", "%d more nodes…"), r.more).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.Padding(space2, phoneX))
		case 3:
			ui.Textf(i18n.T("慢或不稳：延迟 %d ms 以上，或最近 12 次里失败 3 次以上。取消勾选的节点不再使用：路由组不会选它，订阅更新后仍保持，也不再测速。", "Slow or unsteady: %d ms or more, or 3 failures in the last 12. An unticked node is not in use: route groups don't pick it, it stays so when the subscription updates, and it isn't tested."), provSlowMs).Key("note").
				Style(style.FontSize(phoneTextMeta), style.LineHeight(leadText), style.TextColor(p.mute), style.Padding(space3, phoneX, 0, phoneX))
		default:
			if r.it.head {
				ui.Column().Style(style.Padding(0, phoneX)).Children(func() { u.provGroupRow(p, r.it.group, r.it.key, r.it.members) })
				return
			}
			u.provPhoneNode(p, r.it.r, r.it.group, r.cols)
		}
	}).MadeWhileShown(func(r provListRow) bool { return r.kind == 0 }).EstimatedRowHeight(phoneNodeH(p)).RowStyle(style.Radius(0)).Key("nodes")
	nodes.OnHover(func(in bool) { pr.hold.Set(in && len(tab.shown.Peek()) > 0) })
}

// provPhoneNode 是一个节点：勾（44 宽，用不用它），再是两行（phoneNodeCells）。
// 长按说出截短了的名字，和正在用它的路由组。group 是它所在的分组方式，""
// 不分组。
func (u *UI) provPhoneNode(p *pal, r provNode, group string, cols phoneNodeCols) {
	n := r.n
	row := tableRowRule(ui.Row().Key(n.Name).Style(style.Height(phoneNodeH(p)), style.Padding(0, phoneX, 0, space1), style.Gap(space1), style.Align(style.Center)), p)
	// What is on screen is tested by itself: the rows in view say so.
	if !r.hidden {
		ui.Show(row.InView(ui.InViewOptions{}).Get, func() {
			u.seeOn("providers", n.Name, ui.Untrack(func() string { return u.route("default").Main.URL }))
			u.seePingOn("providers", n.Name)
		})
	}
	var cut ui.Reader[bool]
	row.Children(func() {
		if !r.ticks() {
			ui.Box().Style(style.Width(phoneTap), style.Height(phoneTap), style.NoShrink(true))
		} else {
			label := i18n.T("不再使用：路由组不会选它，订阅更新后仍保持", "Take out of use: route groups won't pick it, also after the subscription updates")
			if r.hidden {
				label = i18n.T("恢复使用", "Bring back into use")
			}
			ui.ButtonBase().Key("ck").Style(style.Width(phoneTap), style.Height(phoneTap), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.Radius(p.r(radiusBox)),
				style.Pressed(style.Background(p.hair2))).Label(label).
				OnClick(func() {
					if r.hidden {
						u.provRestore(n.Name)
					} else {
						u.provHide(n.Name, n.Display)
					}
				}).Children(func() { provCheckMark(p, !r.hidden, false) })
		}
		phoneNodeCells(p, phoneNode{n: n, cols: cols, flag: group != "place" && !r.hidden, off: r.hidden,
			used: func() bool { return u.provUsed(n.Name) },
			name: func(e ui.Element) { cut = cellClip(e, n.Display).Truncated() }})
	})
	row.OnLongPress(func() {
		full, used := n.Display, u.phoneUsedBy(n.Name)
		if used != "" {
			full += "\n" + fmt.Sprintf(i18n.T("正在用：%s", "In use by %s"), used)
		} else if !cut.Get() {
			return
		}
		u.toasts.Update(func(m []string) []string { return append(m, full) })
	})
}

// provUsed says whether a route group uses node now (provUsedBy's chips).
// It follows the snapshot, read in a binding.
func (u *UI) provUsed(node string) bool {
	return slices.ContainsFunc(u.snap.Get().Routes, func(r RouteView) bool { return r.Node != "" && r.Node == node })
}

// provPhoneH is the height of the page's buttons, selects and filters: the
// desktop's look, a finger's height.
const provPhoneH = ctlTouch

// provChipH is the face of the filter's chips under the field: lower than
// a button, a finger's height to press (touchFace).
const provChipH = 36

// provPhoneBtn is the desktop's provBtn at a finger's height; menu adds
// its chevron, as the desktop's 测速 and 更多 have.
// provCopyIcon is 复制链接's, two sheets.
var provCopyIcon = icon(`<rect x="8.5" y="8.5" width="12" height="12" rx="2"/><path d="M15.5 8.5v-3a2 2 0 0 0-2-2h-8a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h3"/>`)

func provPhoneBtn(p *pal, label string, menu bool) ui.Element {
	b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(5), style.Align(style.Center), style.Height(provPhoneH), style.Padding(0, 14), style.Radius(p.r(radiusBox)), style.BorderWidth(1), style.BorderColor(p.hair), style.Background(p.card), style.NoShrink(true),
		style.Pressed(style.BorderColor(p.ink), style.Background(p.hair2))).Label(label)
	return b.Children(func() {
		p.word(label).Style(style.FontSize(phoneTextNote), style.FontWeight(500), style.TextColor(p.ink), style.NoWrap(true))
		if menu {
			chevron(p.mute, false)
		}
	})
}

// provPhonePill is a choice as the desktop's selects draw it (自动更新 ·
// 每 12 小时 ⌄), a finger's height; pressed, its choices in a sheet. sel
// is the one chosen, followed; mark, when given, is made after its word
// (the sort's arrow).
func provPhonePill(p *pal, key, title string, labels []string, sel func() int, mark func(), set func(int)) {
	open := phoneSheetOpen("pill:" + key)
	cur := func() string {
		if i := sel(); i >= 0 && i < len(labels) {
			return labels[i]
		}
		return ""
	}
	b := ui.ButtonBase().Key(key).Group().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Height(ctlTouch), style.Padding(0, 12), style.NoShrink(true)).
		Label(func() string { return title + ", " + cur() })
	b.OnClick(func() { open.Set(true) }).Children(func() {
		// The face, provChipH tall in a finger's height.
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top((ctlTouch-provChipH)/2), style.Height(provChipH), style.Radius(min(p.r(9999), provChipH/2)),
			style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair),
			style.GroupPressed(style.BorderColor(p.ink), style.Background(p.hair2.Over(p.card)))).IgnoreInput(true).AccessHidden(true)
		ui.Text(title).Style(style.FontSize(phoneTextMeta), style.TextColor(p.mute), style.NoWrap(true))
		ui.Text(cur).Style(style.FontSize(phoneTextNote), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
		if mark != nil {
			mark()
		}
		chevron(p.mute, false)
	})
	opts := make([]phoneOpt, len(labels))
	for i, l := range labels {
		opts[i] = phoneOpt{ID: fmt.Sprint(i), Label: l}
	}
	phonePick(p, open, title, func() []phoneOpt { return opts }, func() string { return fmt.Sprint(sel()) }, func(id string) {
		var i int
		if _, err := fmt.Sscan(id, &i); err == nil && i != ui.Untrack(sel) {
			set(i)
		}
	})
}

// provPhoneEnabled is 启用, as the desktop's: the switch and its word, the
// row a finger's height, the word a press too.
func (u *UI) provPhoneEnabled(p *pal, pv ProviderView) {
	id := pv.ID
	on := ui.NewSignal(pv.Enabled)
	ui.Watch(on.Get, func(on, _ bool) {
		if on == pv.Enabled {
			return
		}
		if !on && pv.Routing.InUse {
			u.toast(i18n.T("这份配置的路由已停用，现在用的是 Bowel 路由。重新启用后恢复", "This config's routing has stopped and Bowel's is in use. It comes back when you enable the Provider"))
		}
		if u.app != nil {
			u.do(func() error { return u.app.setProviderEnabled(id, on) })
		}
	})
	ui.Row().Key("enabled").Style(style.Gap(7), style.Align(style.Center), style.MinHeight(phoneTap), style.NoShrink(true)).Children(func() {
		toggle(p, on).Label(i18n.T("启用", "Enabled"))
		word := i18n.T("启用", "Enabled")
		if !pv.Enabled {
			word = i18n.T("已停用", "Disabled")
		}
		ui.ButtonBase().Key("word").Style(style.MinHeight(phoneTap), style.Align(style.Center)).Label(word).OnClick(func() { on.Set(!on.Peek()) }).Children(func() {
			ui.Text(word).Style(style.FontSize(phoneTextNote), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true))
		})
	})
}

// provMultiSheet is provMulti's list on a phone: the shared filter sheet,
// one section of 44-high rows to tick, 重置 and 确定 kept in sight. What is
// ticked counts only on 确定; nothing ticked, as every box, is all.
func provMultiSheet(p *pal, key string, open *ui.Signal[bool], sel *ui.Signal[map[string]bool], opts func() []provOpt) {
	title := i18n.T("状态", "State")
	if key == "regions" {
		title = i18n.T("地区", "Region")
	}
	phoneFilterSheet(p, open, func() phoneFilterSpec {
		d := phoneFilterDim{ID: key, Title: title}
		var cur []string
		os, set := opts(), sel.Get()
		for _, o := range os {
			d.Opts = append(d.Opts, phoneFilterOpt{ID: o.key, Label: o.word, Count: o.count})
			if set[o.key] {
				cur = append(cur, o.key)
			}
		}
		n := len(os)
		return phoneFilterSpec{
			Title:  i18n.T("筛选节点", "Filter nodes"), // the section says what of them
			Dims:   []phoneFilterDim{d},
			Cur:    phoneFilterPicks{key: {Values: cur}},
			Expand: key,
			Apply: func(m phoneFilterPicks) {
				v := m[key].Values
				if len(v) == 0 || len(v) == n {
					sel.Set(nil)
					return
				}
				next := map[string]bool{}
				for _, k := range v {
					next[k] = true
				}
				sel.Set(next)
			},
		}
	})
}
