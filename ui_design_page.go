package main

// The design page, `bowel design`: every shared component as the app draws
// it, live over the demo state, with what it is for and the functions that
// make it. docs/design/index.html has the tokens' values and the rules;
// what a component looks like is here, as here it is the component itself.
// It is for who works on bowel, and in Chinese only.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/settings"
)

// designPart is a component on the page: its name, the rules it follows,
// the functions to call and where they are, and the component, h tall.
type designPart struct {
	name  string
	rules []string
	code  string // functions, spaced
	file  string
	h     float32 // 0 is as tall as it is
	w     float32 // 0 is as wide as the page
	show  func(u *UI, p *pal, w float32)
}

// designGroup is a heading of the page's list.
type designGroup struct {
	name  string
	parts []designPart
}

// designParts are what the page shows, in order.
var designParts = []designGroup{
	{"基础", []designPart{
		{"颜色", []string{"底色从外到内依次变亮：paper、sheet、card。", "红色只表示出错或删除。路由组的颜色在列表、连接、地图里都一样。"}, "pal pal.routeColor swatch", "ui.go", 0, 0, designColors},
		{"字号", []string{"一共八级。标题用 600 以上的字重，正文用 400。"}, "textDisplay … textLabel", "ui_design.go", 0, 0, designType},
		{"标签和状态", []string{"颜色旁边一定有文字。", "进行中的文字上有光带扫过。"}, "tag failTag locTag shimmer meter", "ui.go · ui_design.go", 0, 0, designMarks},
	}},
	{"控件", []designPart{
		{"按钮", []string{"没有悬停效果，按下时才变化。", "一处只有一个主按钮。", "会删除东西的按钮用红字，等待再次确认时变成红底。", "高 28 用在行内，32 用在工具栏和对话框，38 用在页面顶部。"}, "button ctlFrame busyButton dangerBtn iconBtn", "ui_controls.go", 0, 0, designButtons},
		{"选择", []string{"三个以内、文字都短的选项用分段控件，其余自动换成下拉框。", "选中的一段是纯色块，没有阴影，也没有悬停效果。", "开和关用开关，不用两段的分段控件。"}, "optSegment optSelect selectMenu toggle", "ui_settings.go · ui_controls.go", 0, 0, designChoices},
		{"对话框", []string{"标题写出要做的事和对象，按钮用动词。", "取消在前，要做的事在最后。"}, "dialogBox dialogTitle dialogText dialogFoot", "ui_design.go", 0, 0, designDialog},
	}},
	{"列表和明细", []designPart{
		{"侧边列表", []string{"提供商和路由组用同一种行：宽 240，行高 50，平板上 56，表头高 46。", "左边两行是名称和概况，右边两行是数字。", "行从两侧缩进 8，圆角 6，行间不画线。打开的一行用中性灰底，没有阴影。", "平板和手机上一直显示拖动手柄，电脑上指针移到行上才显示。从行的左边缘到文字之前都能按住拖。"}, "sideList sideRow sideRowOn sideSection", "ui_list.go", 400, sideListW, func(u *UI, p *pal, w float32) {
			ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
				u.provSide(p, false, false)
			})
		}},
		{"排序", []string{"从左边的手柄拖动，拖到的位置显示 2 高的线。", "选中一行后也可以按 ⌥↑ ⌥↓ 移动。", "提供商、路由组和备用节点都用这一套。"}, "sortsRow dragGrip sortsByKey", "ui_list.go · ui_routes.go", 0, 0, designSort},
		{"对象明细", []string{"第一行是名称和操作，第二行是现在的状态，下面是内容。", "提供商和路由组共用一个骨架：顶栏、列表和标题的位置相同，切换时不动。"}, "pageFrame pageBar pageStrip pageTitle", "ui_frame.go", 460, 0, func(u *UI, p *pal, w float32) {
			cur := ui.NewMemoFunc(u.provCur, func(a, b ProviderView) bool { return a.ID == b.ID && a.Name == b.Name && a.Enabled == b.Enabled })
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { u.provDetail(p, cur) })
		}},
		{"路由组", []string{"列表按匹配顺序排列，「其他流量」固定在最后。", "标题下面的卡片写现在的出口、选择方式、延迟和今日占比，切换标签时不变。", "向下滚动时先收起标题和卡片，内容停在原处，收完再滚动；向上时先展开。", "改了节点但还没应用时，放弃和应用在标签这一行的右端，滚动时也看得到。手机上在底部。"}, "routesPane detailTitle exitCard", "ui_routes_x.go · ui_list.go", 520, 0, func(u *UI, p *pal, w float32) { u.routesPane(p, w, true) }},
		{"行内明细", []string{"从表格的一行展开，是一张卡片。", "从应用到目标排成一条线，每个事实写在它所属的那一站下面，不另列字段表。", "路由组之后的线用路由组的颜色。走不通时，线在那一段断开，下面写原因和可能的问题所在。", "操作紧跟在链路和原因后面，断开单独靠右；相关日志在操作下面。手机上线改为竖排，操作在最上面。"}, "flow connFlow flowFail rowDetail detailActions", "ui_flow.go · ui_list.go", 0, 0, designRowDetail},
	}},
	{"活动", []designPart{
		{"连接表", []string{"数字右对齐，用等宽数字。", "失败的连接没有流量，原因写在速率、下载、上传的位置。", "点一行展开明细。"}, "actTable actCells actDetail", "ui_activity.go", 560, 0, func(u *UI, p *pal, w float32) {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				u.actRowsFor()
				u.actTable(p)
			})
		}},
		{"日志表", []string{"内核的一行日志拆成谁访问了哪里，和结果。", "只有级别和失败原因用颜色，其余文字不变色。", "连续相同的行合并成一行，并写出次数。", "点一行看原文。"}, "parseLog foldLogs logHead logCells logDetail", "ui_log.go", 460, 0, func(u *UI, p *pal, w float32) {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { u.actLogList(p) })
		}},
	}},
	{"地图", []designPart{
		{"首页的地图", []string{"一个出口城市只画一条线，颜色取流量最多的路由组。", "线宽 1.2 到 4，按这条线的流量。光点从出口飞向你，下载越快越密，延迟越低越快；一条线上最多画三个路由组。", "城市名避开线和其他文字。"}, "mapCell shareEnds mapLineW", "ui_map.go", 300, 0, func(u *UI, p *pal, w float32) {
			u.mapCell(p, "normal", ui.Rect{W: w, H: 300})
		}},
		{"展开的地图", []string{"右侧每个节点一张卡片，写出延迟、占比和走它的路由组。", "指向一张卡片时，去别处的线变淡。"}, "mapCell mapExitCard mapExits", "ui_map.go", 480, 0, func(u *UI, p *pal, w float32) {
			u.mapCell(p, "expanded", ui.Rect{W: w, H: 480})
		}},
	}},
}

// designUI is the state the page's components are over: the demo's, with
// traffic, and enough of it to show a run of the same line.
func designUI() *UI {
	u := fixtureUI()
	u.sample = true
	logs := actFixtureLogs()
	last := logs[len(logs)-1]
	for i := range 3 {
		l := last
		l.Seq += int64(i + 1)
		logs = append(logs, l)
	}
	// Few enough that the failed ones show too.
	var conns []Conn
	for _, c := range actFixtureConns() {
		if c.Status != "active" || len(conns) < 8 {
			conns = append(conns, c)
		}
	}
	u.act.apply(conns, logs)
	u.editSnap(func(s *Snapshot) {
		s.Providers[0].Usage.Expire = demoNow().Add(48*24*time.Hour + time.Hour).Unix()
		s.Providers[1].Usage.Expire = demoNow().Add(5*24*time.Hour + time.Hour).Unix()
		s.Providers[3].Enabled = false
	})
	u.act.status.Set(slices.Index(actStatuses, "all"))
	u.prov.open.Set("a")
	u.cellSub().Set("ai")
	return u
}

// runDesignPage opens the page in a window of its own and waits for it.
func runDesignPage() error {
	mygo.App.WhenReady(func() {
		u := designUI()
		u.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "Bowel 组件", Width: 1180, Height: 820, MinWidth: 960, MinHeight: 600,
			BackgroundColor: "light-dark(#f6f4ef, #171615)", Content: ui.View(u.designView),
		})
	})
	mygo.App.OnWindowAllClosed(func() { mygo.App.Quit() })
	return mygo.App.Run()
}

// designView is the page, in the look its bar chose.
func (u *UI) designView() {
	c := ui.Current()
	u.showToasts()
	at := ui.NewSignal(designParts[0].parts[0].name)
	ui.DynamicOn(func() setLook { return u.setLookIn(c.Theme) }, func(lk setLook) {
		lk.use()
		applyTheme(lk.large)
		p := windowPal(palette())
		c.Root().Style(style.CaretColor(p.ink))
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch), style.Background(p.paper)).Children(func() {
			sideList(ui.Column(), p).Children(func() {
				ui.Row().Style(style.Height(sideHeadH), style.NoShrink(true), style.Padding(0, paneX), style.Align(style.Center)).Children(func() { kicker(p, "组件") })
				ui.ScrollView().Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
					for _, g := range designParts {
						sideSection(p, g.name, paneX)
						for _, part := range g.parts {
							b := sideRowOn(sideRow(p, part.name), func() bool { return at.Get() == part.name }, p).Style(style.Height(ctlM)).Label(part.name).OnClick(func() { at.Set(part.name) })
							b.Children(func() {
								ui.Text(part.name).Style(style.FontSize(textBody), style.TextColor(p.ink))
							})
						}
					}
				})
			})
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				u.designBar(p)
				ui.DynamicOn(at.Get, func(name string) {
					for _, g := range designParts {
						for _, part := range g.parts {
							if part.name == name {
								u.designShow(p, part)
							}
						}
					}
				})
			})
		})
	})
}

// designBar chooses the skin and light or dark.
func (u *UI) designBar(p *pal) {
	ui.Row().Style(style.Height(sideHeadH), style.NoShrink(true), style.Padding(0, paneX), style.Gap(space3), style.Align(style.Center), style.Justify(style.End), style.BorderColor(p.hair), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ids, names := make([]string, len(skins)), make([]string, len(skins))
		for i, k := range skins {
			ids[i], names[i] = k.id, k.id
		}
		u.optSelect(p, "skin", "皮肤", ids, names, func() string { return u.shownSettings().Skin }, func(id string) {
			u.changeSample(func(s *settings.Settings) { s.Skin = id })
		})
		modes := []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark}
		mode := ui.NewSignal(max(0, slices.Index(modes, mygo.Theme.Source())))
		u.optSegment(p, "theme", "外观", []string{"跟随系统", "浅色", "深色"}, mode.Get, func(i int) {
			mode.Set(i)
			mygo.Theme.SetSource(modes[i])
		})
	})
}

// changeSample changes the settings the page's components are shown with.
func (u *UI) changeSample(fn func(*settings.Settings)) { u.changeRouting(fn, nil) }

// designShow is a component with its rules, the functions that make it and
// the component itself.
func (u *UI) designShow(p *pal, part designPart) {
	ui.ScrollView().Key(part.name).Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Gap(space4), style.Padding(space5, paneX)).Children(func() {
			disp(ui.Text(part.name), p).Style(style.FontSize(textTitle), style.FontWeight(600), style.TextColor(p.ink)).Role(ui.RoleHeading)
			ui.Column().Style(style.Gap(space1)).Children(func() {
				for _, r := range part.rules {
					ui.Text(r).Style(style.FontSize(textBody), style.LineHeight(leadText), style.TextColor(p.ink2))
				}
			})
			facts(p, func(fact func(string, int, func())) {
				fact("函数", 2, factText(part.code, p.ink))
				fact("文件", 2, factText(part.file, p.ink))
			})
			box := ui.Column().Key("live").Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(p.hair), style.Radius(p.r(radiusCard)), style.Overflow(style.Clip), style.Background(p.paper))
			if part.h > 0 {
				box.Style(style.Height(part.h+2), style.NoShrink(true))
			} else {
				box.Style(style.Padding(space5), style.Gap(space4), style.Background(p.sheet))
			}
			if part.w > 0 {
				box.Style(style.Width(part.w + 2))
			}
			size := box.Size()
			box.Children(func() {
				ui.DynamicOn(func() float32 { return size.Get().Width }, func(w float32) {
					if w > 0 {
						part.show(u, p, w-2)
					}
				})
			})
		})
	})
}

// ---- The parts with no page of their own ----

// designRow is a line of samples, wrapping.
func designRow(body func()) {
	ui.Row().Style(style.Wrap(true), style.GapX(space3), style.GapY(space3), style.Align(style.Center)).Children(body)
}

func designColors(u *UI, p *pal, _ float32) {
	chip := func(name string, col style.Color) {
		ui.Row().Style(style.Gap(space2), style.Width(150), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(28), style.Height(28), style.Radius(p.r(radiusInner)), style.Background(col), style.BorderWidth(1), style.BorderColor(p.hair), style.NoShrink(true))
			ui.Text(name).Style(style.Font(actMono), style.FontSize(textMeta), style.TextColor(p.ink2))
		})
	}
	designRow(func() {
		chip("paper", p.paper)
		chip("paper2", p.paper2)
		chip("sheet", p.sheet)
		chip("card", p.card)
		chip("hair", p.hair)
		chip("hover", p.hover)
	})
	designRow(func() {
		chip("ink", p.ink)
		chip("ink2", p.ink2)
		chip("mute", p.mute)
		chip("faint", p.faint)
	})
	designRow(func() {
		chip("accent", p.accent)
		chip("good", p.good)
		chip("warn", p.warn)
		chip("signal", p.signal)
	})
	designRow(func() {
		for _, r := range ui.Untrack(u.snap.Get).Routes {
			chip(r.Name, p.routeColor(r.ID))
		}
	})
}

func designType(_ *UI, p *pal, _ float32) {
	for _, t := range []struct {
		name string
		size float32
	}{{"textDisplay", textDisplay}, {"textPage", textPage}, {"textTitle", textTitle}, {"textSection", textSection}, {"textRow", textRow}, {"textBody", textBody}, {"textMeta", textMeta}, {"textLabel", textLabel}} {
		ui.Row().Style(style.Gap(space4), style.Align(style.Baseline)).Children(func() {
			ui.Textf("%s %g", t.name, t.size).Style(style.Font(actMono), style.FontSize(textMeta), style.TextColor(p.mute), style.Width(150), style.NoShrink(true))
			ui.Text("香港 03 IPLC 41 ms").Style(style.FontSize(t.size), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
		})
	}
}

func designMarks(_ *UI, p *pal, _ float32) {
	designRow(func() {
		locTag(p, "probe")
		locTag(p, "name")
		tag(p, "你的规则", p.ink2)
		failTag(p, "超时", textLabel)
	})
	shimmer(ui.Text("正在更新…").Style(style.FontSize(textBody), style.TextColor(p.ink2)), true, p)
	for _, m := range []struct {
		frac float32
		col  style.Color
	}{{.69, p.good}, {.06, p.warn}, {1, p.signal}} {
		meter(p, m.frac, m.col, 4).Style(style.Width(240))
	}
}

func designButtons(_ *UI, p *pal, _ float32) {
	for _, h := range []float32{ctlS, ctlM, ctlL} {
		designRow(func() {
			ui.Textf("%g", h).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Width(24))
			button(p, "添加", ctlPrimary, h)
			button(p, "更新", ctlPlain, h)
			button(p, "清除筛选", ctlQuiet, h)
			button(p, "删除", ctlDanger, h)
			button(p, "再按一次删除", ctlDangerArmed, h)
			button(p, "不可用", ctlPlain, h).Disabled(true)
		})
	}
	designRow(func() {
		busyButton(p, "测速", "测速中…", ctlPlain, ctlM, func() bool { return true })
		iconBtn(p, "×", 15, "移除")
	})
}

func designChoices(u *UI, p *pal, _ float32) {
	seg, sel := ui.NewSignal(0), ui.NewSignal("gvisor")
	on := ui.NewSignal(true)
	line := func(name string, body func()) {
		ui.Row().Style(style.Align(style.Center), style.Gap(space4)).Children(func() {
			ui.Text(name).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Width(150), style.NoShrink(true))
			body()
		})
	}
	line("三个短选项", func() { u.optSegment(p, "seg", "模式", []string{"规则", "全局", "直连"}, seg.Get, seg.Set) })
	line("选项多或文字长", func() {
		l := []string{"gvisor", "system", "mixed", "自动"}
		u.optSegment(p, "many", "协议栈", l, func() int { return max(0, slices.Index(l, sel.Get())) }, func(i int) { sel.Set(l[i]) })
	})
	line("开和关", func() { toggle(p, on).Label("开关样例") })
}

func designDialog(_ *UI, p *pal, _ float32) {
	panel := ui.Column().Style(style.Padding(space5), style.Background(p.sheet), style.BorderWidth(1), style.BorderColor(p.hair), style.AlignSelf(style.Start))
	panel.Children(func() {
		dialogBox(panel, p, 420, func() {
			dialogTitle(p, "删除「服务商 A」？")
			dialogText(p, "它的 42 个节点会一起移除，删除后要重新添加才能找回。")
			dialogFoot(func() {
				button(p, "取消", ctlPlain, ctlM)
				button(p, "删除", ctlDangerArmed, ctlM)
			})
		})
	})
}

// designDrag is what the sample list's handle carries.
type designDrag string

func designSort(_ *UI, p *pal, _ float32) {
	order := ui.NewSignalFunc([]string{"香港 03 IPLC", "东京 01", "新加坡 01", "洛杉矶 VPS"}, slices.Equal)
	move := func(name, to string) {
		order.Update(func(l []string) []string {
			from, at := slices.Index(l, name), slices.Index(l, to)
			return slices.Insert(slices.Delete(slices.Clone(l), from, from+1), at, name)
		})
	}
	at := func(name string) int { return slices.Index(order.Peek(), name) }
	ui.Column().Style(style.Width(sideListW + 80)).Children(func() {
		ui.For(order.Get, func(s string) string { return s }, func(name string) {
			b := sideRow(p, name).Style(style.Height(ctlTouch)).Label(name)
			mark := sortsRow(p, b, func(d designDrag) bool { return string(d) != name }, func(d designDrag) bool { return at(string(d)) < at(name) },
				func(d designDrag) { move(string(d), name) })
			sortsByKey(b, func(by int) {
				if i := at(name) + by; i >= 0 && i < len(order.Peek()) {
					move(name, order.Peek()[i])
				}
			})
			b.Children(func() {
				mark()
				ui.Text(func() string { order.Get(); return fmt.Sprint(at(name) + 1) }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Width(14))
				dragGrip(p, b, designDrag(name), sideGripW, sideGripIn)
				ui.Text(name).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
			})
		})
	})
}

func designRowDetail(u *UI, p *pal, _ float32) {
	for _, c := range actFixtureConns() {
		if c.ID != "c05" && c.Status != "failed" {
			continue
		}
		u.actDetail(p, c, func() map[string]string { return nil })
		if c.Status == "failed" {
			return
		}
	}
}

// designFuncs are the functions the page names, for the test that they are
// still there.
func designFuncs() []string {
	var out []string
	for _, g := range designParts {
		for _, part := range g.parts {
			out = append(out, strings.Fields(part.code)...)
		}
	}
	return out
}
