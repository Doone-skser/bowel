package main

// Importing a service pack from a link or a file (docs/pack-format.md §4,
// product-ia.md §9.8–9.9). askPack fetches it and opens the confirmation:
// where it is from, which group it goes in, what it recognises, the rules
// it takes from other services, and the exit it asks for, each part
// changeable. Nothing is written before 导入, and 取消 leaves nothing
// behind. The panel is laid out as the add-provider link's (ui_link.go):
// the virtual-global panel §9.8 points to (§9.6) is not built yet.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
)

// packAskState is where a pack being asked about stands.
type packAskState struct {
	gen     int
	input   bool // the source is asked for first
	source  string
	busy    bool // being fetched
	fetched *pack.Fetched
	err     string // why it couldn't be fetched
}

// packAsk is the confirmation of a pack: open while it shows.
type packAsk struct {
	open      *ui.Signal[bool]
	state     *ui.Signal[packAskState]
	importing *ui.Signal[bool]
	failed    *ui.Signal[string] // why the import failed
	text      *ui.Signal[string] // the source, as typed
	gen       int
	// from is the group the import was started from, which a pack that
	// names none goes in.
	from string
	// fetch and imp are the app's unless set (tests).
	fetch func(ctx context.Context, source string) (*pack.Fetched, error)
	imp   func(ctx context.Context, f *pack.Fetched, c packChoice) (string, error)
}

func newPackAsk() packAsk {
	return packAsk{open: ui.NewSignal(false), state: ui.NewSignal(packAskState{}), importing: ui.NewSignal(false), failed: ui.NewSignal(""), text: ui.NewSignal("")}
}

// onUI runs fn on the window's thread; at once where there is no window.
func (u *UI) onUI(fn func()) {
	if u.win == nil {
		fn()
		return
	}
	u.win.Update(fn)
}

// offUI runs fn away from the window's thread; at once where there is no
// window, so that a test sees what it did.
func (u *UI) offUI(fn func()) {
	if u.win == nil {
		fn()
		return
	}
	go fn()
}

// askPack fetches the pack at source, an https link (a GitHub or gist page
// is made raw) or a local file, and asks whether to import it. Any web
// page can send a link here, so nothing is added until the user says so.
func (u *UI) askPack(source string) { u.askPackFor(source, "") }

// openPackImport asks for a pack's source, from group rid's page (导入服务包).
func (u *UI) openPackImport(rid string) {
	k := &u.pack
	k.gen++
	k.from = rid
	k.text.Set("")
	k.importing.Set(false)
	k.failed.Set("")
	k.state.Set(packAskState{gen: k.gen, input: true})
	k.open.Set(true)
}

// askPackFor is askPack from group from's page: a pack that names no group
// goes there.
func (u *UI) askPackFor(source, from string) {
	k := &u.pack
	u.onUI(func() {
		k.from = from
		k.gen++
		gen := k.gen
		k.state.Set(packAskState{gen: gen, source: source, busy: true})
		k.importing.Set(false)
		k.failed.Set("")
		k.open.Set(true)
		fetch := k.fetch
		if fetch == nil && u.app != nil {
			fetch = u.app.checkPack
		}
		if fetch == nil {
			return
		}
		u.offUI(func() {
			f, err := fetch(bg(), source)
			u.onUI(func() {
				if k.gen != gen {
					return
				}
				st := packAskState{gen: gen, source: source, fetched: f}
				if err != nil {
					st.err = err.Error()
				}
				k.state.Set(st)
			})
		})
	})
}

// closePack closes the confirmation, and drops a fetch still under way.
func (u *UI) closePack() {
	u.pack.gen++
	u.pack.open.Set(false)
}

// packApps are a pack's apps on one platform.
type packApps struct {
	Platform string // in words
	Apps     []string
	Here     bool // this platform's
}

// packSum is what the confirmation shows of a fetched pack, worked out
// from it and the routing as it stands. Nothing is changed.
type packSum struct {
	Name, Where      string // Where: a link's host, or the file's name
	Local            bool
	Author, Homepage string
	// Group is the group the policy names, when it is there; New says the
	// policy asks for a group of the service's own, Ask names a group it
	// asks for that isn't there, which the user then picks.
	Group string
	New   bool
	Ask   string
	Sites int
	Hosts []string // of its rule sets
	Apps  []packApps
	// Shared are apps that carry many products' traffic, Whole the sites
	// that are a whole country's: the panel points them out.
	Shared, Whole []string
	Claims        []routes.Claimed
	Doubled       []routes.UserRule
	Policy        *pack.Policy
	// Ignored are the policy's fields this version has nothing for.
	Ignored []string
}

var platformWords = map[string][2]string{
	"windows": {"Windows", "Windows"}, "macos": {"macOS", "macOS"}, "linux": {"Linux", "Linux"}, "android": {"Android", "Android"},
}

// packSumOf sums up pack f of source against the routing all and the
// user's rules.
func packSumOf(f *pack.Fetched, all []routes.Route, users []routes.UserRule) packSum {
	p := f.Pack
	sv := p.Services[0]
	s := packSum{Name: p.Names.In(i18n.Lang()), Author: p.Author, Homepage: p.Homepage, Sites: len(sv.Domains), Policy: p.Policy}
	if h := pack.Host(f.Raw); h != "" {
		s.Where = h
	} else {
		s.Local, s.Where = true, filepath.Base(f.Raw)
	}
	for _, src := range sv.RuleSets {
		if h := pack.Host(src); h != "" && !slices.Contains(s.Hosts, h) {
			s.Hosts = append(s.Hosts, h)
		}
	}
	for _, pl := range []string{"windows", "macos", "linux", "android"} {
		apps := sv.Apps.On(pl)
		if len(apps) == 0 {
			continue
		}
		a := packApps{Platform: platformWords[pl][0], Apps: apps, Here: pl == pack.Platform}
		if a.Here {
			s.Apps = slices.Insert(s.Apps, 0, a)
		} else {
			s.Apps = append(s.Apps, a)
		}
		for _, app := range apps {
			if pack.Shared(app) && !slices.Contains(s.Shared, app) {
				s.Shared = append(s.Shared, app)
			}
		}
	}
	for _, d := range sv.Domains {
		if pack.WholeCountry(d) {
			s.Whole = append(s.Whole, d)
		}
	}
	texts := sv.Rules()
	for _, app := range sv.Apps.On(pack.Platform) {
		texts = append(texts, routes.UserRule{Kind: routes.KindApp, Value: app}.Mihomo())
	}
	s.Claims = routes.Claims(all, texts, "")
	s.Doubled = routes.Doubled(users, texts)
	if q := p.Policy; q != nil {
		switch q.Group {
		case "":
		case "new":
			s.New = true
		default:
			if _, ok := groupOf(all, q.Group); ok {
				s.Group = q.Group
			} else {
				s.Ask = q.Group
			}
		}
		locked := q.Lock != nil && *q.Lock
		unsupported := func(words string) {
			s.Ignored = append(s.Ignored, words)
		}
		if q.UDP != nil && *q.UDP {
			unsupported(i18n.T("只用能走 UDP 的节点", "Only nodes that carry UDP"))
		}
		if q.DNS == "node" && !locked { // the exit lock does this already (#236)
			unsupported(i18n.T("DNS 走节点", "DNS through the node"))
		}
		if q.IPv6 == "refuse" && !locked {
			unsupported(i18n.T("拒绝 IPv6", "Refuse IPv6"))
		}
		switch q.Entry {
		case "tun":
			unsupported(i18n.T("要求打开 TUN", "Asks for TUN"))
		case "window":
			unsupported(i18n.T("在专用窗口中打开", "Open in a dedicated window"))
		}
	} else if _, ok := groupOf(all, routes.Default); ok {
		s.Group = routes.Default // a pack without a policy lands in 其他流量, as a preset would (§9.10)
	}
	return s
}

// packNodes are the nodes in region, the fastest first, untested last.
func (u *UI) packNodes(region string) []NodeView {
	var out []NodeView
	for _, n := range u.snapNow().Nodes {
		if pl := n.Where.Place; pl != nil && strings.EqualFold(pl.Country, region) {
			out = append(out, n)
		}
	}
	slices.SortStableFunc(out, func(a, b NodeView) int {
		da, db := a.Delay, b.Delay
		if da <= 0 {
			da = 1 << 30
		}
		if db <= 0 {
			db = 1 << 30
		}
		return da - db
	})
	return out
}

// packDialog is the confirmation, made anew for each pack asked about and
// as its fetch comes back.
func (u *UI) packDialog(p *pal) {
	k := &u.pack
	ui.Dialog(k.open, func(panel ui.Element) {
		panel.Key("pack-ask")
		ui.DynamicOn(k.state.Get, func(st packAskState) { u.packAsked(p, panel, st) })
	})
}

// packAsked is packDialog's content for st.
func (u *UI) packAsked(p *pal, panel ui.Element, st packAskState) {
	ok := func() {
		dialogFoot(func() {
			button(p, i18n.T("知道了", "OK"), ctlPlain, ctlM).Key("pack-ok").OnClick(u.closePack)
		})
	}
	dialogBox(panel, p, 480, func() {
		f := st.fetched
		switch {
		case st.input:
			u.packSourceInput(p)
			return
		case st.busy:
			dialogTitle(p, i18n.T("导入服务包", "Import service pack"))
			shimmer(ui.Text(i18n.T("正在下载并检查…", "Downloading and checking…")).Style(style.FontSize(textMeta), style.TextColor(p.mute)), true, p)
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("pack-cancel").OnClick(u.closePack)
			})
			return
		case st.err != "":
			dialogTitle(p, i18n.T("打不开这个服务包", "Can't open this service pack"))
			dialogText(p, st.err)
			ok()
			return
		case f == nil:
			return
		case f.Pack == nil:
			dialogTitle(p, i18n.T("不能导入这个服务包", "Can't import this service pack"))
			dialogText(p, i18n.T("文件里有错，没有导入任何东西：", "The file has mistakes; nothing was imported:"))
			for i, fd := range f.Findings {
				if fd.Warn || i >= 6 {
					break
				}
				ui.Text(fd.String()).Style(style.Font(actMono), style.FontSize(textMeta), style.TextColor(p.ink2))
			}
			ok()
			return
		case f.Pack.Kind() == pack.KindGroup:
			dialogTitle(p, i18n.T("这是分组包", "This is a group pack"))
			dialogText(p, i18n.T("这个版本的 Bowel 还不能导入分组包，只能导入服务包。", "This version of Bowel can't import group packs yet, only service packs."))
			ok()
			return
		}
		if u.app != nil {
			if sv, dup := u.app.installedPack(f.Raw); dup {
				dialogTitle(p, i18n.T("已经导入过了", "Already imported"))
				dialogText(p, fmt.Sprintf(i18n.T("这个服务包已经导入到「%s」了。", "This service pack is already in %s."), u.routeNow(sv.Group).Name))
				dialogFoot(func() {
					button(p, i18n.T("知道了", "OK"), ctlPlain, ctlM).Key("pack-ok").OnClick(u.closePack)
					pill(p, i18n.T("查看", "View"), true).Key("pack-see").OnClick(func() { u.closePack(); u.openRoutes(sv.Group, sv.ID) })
				})
				return
			}
		}
		u.packConfirm(p, f, packSumOf(f, u.builtNow(), u.settingsNow().Rules))
	})
}

// newGroup is the choice of a group of the service's own in packConfirm,
// and unpicked that of no group yet.
const (
	newGroup = "\x00new"
	unpicked = "\x00?"
)

// packConfirm is the confirmation of a pack that can be imported.
func (u *UI) packConfirm(p *pal, f *pack.Fetched, s packSum) {
	k := &u.pack
	all := u.builtNow()
	q := s.Policy
	if q == nil {
		q = &pack.Policy{}
	}
	pick := unpicked
	switch {
	case s.New:
		pick = newGroup
	case k.from != "" && s.Ask == "" && q.Group == "": // it names none: where it was asked from
		pick = k.from
	case s.Group != "":
		pick = s.Group
	}
	group := ui.NewSignal(pick)
	lock := ui.NewSignal(q.Lock != nil && *q.Lock)
	quic := ui.NewSignal(q.QUIC == "block")
	strat := ui.NewSignal(q.Strategy != nil)
	// The nodes picked for the strategy: one for fixed, one a region for
	// order; the fastest of each to begin with.
	var regions []string
	if q.Strategy != nil {
		regions = q.Strategy.Regions
	}
	picks := make([]*ui.Signal[string], len(regions))
	for i, r := range regions {
		first := ""
		if ns := u.packNodes(r); len(ns) > 0 {
			first = ns[0].Name
		}
		picks[i] = ui.NewSignal(first)
	}
	target := func() (routes.Route, bool) {
		g := group.Get()
		if g == newGroup {
			return routes.Route{ID: "", Name: s.Name}, true
		}
		return groupOf(all, g)
	}
	exits := func() bool { // the group chooses a node: the exit settings mean something
		r, ok := target()
		return ok && (r.ID == "" || routes.ChoosesExit(r.ID))
	}

	dialogTitle(p, fmt.Sprintf(i18n.T("导入服务包「%s」", "Import service pack “%s”"), s.Name))
	from := fmt.Sprintf(i18n.T("来自 %s 的链接。", "A link from %s."), s.Where)
	if s.Local {
		from = fmt.Sprintf(i18n.T("来自本地文件 %s。", "From the local file %s."), s.Where)
	}
	sep := i18n.T("", " ") // between sentences: none in Chinese and Japanese
	if s.Author != "" {
		from += sep + fmt.Sprintf(i18n.T("作者：%s。", "By %s."), s.Author)
	}
	dialogText(p, from+sep+i18n.T("只在你认得这个来源时导入：它的规则会决定哪些流量走哪里，以后来源更新，规则也跟着更新。", "Import it only if you know this source: its rules decide where traffic goes, and they change when the source does."))

	ui.ScrollView().Key("pack-body").Style(style.MaxHeight(380)).Children(func() {
		ui.Column().Style(style.Gap(space3)).Children(func() {
			packLine(p, i18n.T("放进", "Goes in"), func() {
				label := func() string {
					switch g := group.Get(); g {
					case newGroup:
						return fmt.Sprintf(i18n.T("新建分组「%s」", "New group “%s”"), s.Name)
					case unpicked:
						return i18n.T("选择路由组…", "Choose a route group…")
					default:
						r, _ := groupOf(all, g)
						return routes.Title(r)
					}
				}
				sel := selectBtn(p, label, ctlM, false).Key("pack-group").Label(i18n.T("放进哪个路由组", "Which route group"))
				sel.Style(style.MaxWidth(260))
				sel.Menu(func(m *ui.Menu) {
					m.Item(fmt.Sprintf(i18n.T("新建分组「%s」", "New group “%s”"), s.Name)).Checked(group.Peek() == newGroup).OnClick(func() { group.Set(newGroup) })
					for _, r := range routes.Listed(all) {
						m.Item(routes.Title(r)).Checked(group.Peek() == r.ID).OnClick(func() { group.Set(r.ID) })
					}
				})
				if s.Ask != "" {
					packNote(p, fmt.Sprintf(i18n.T("包要放进的路由组「%s」现在没有，请选一个。", "The pack asks for route group “%s”, which isn't here: choose one."), s.Ask), true)
				}
			})
			packLine(p, i18n.T("认出它", "Recognises"), func() {
				parts := []string{fmt.Sprintf(i18n.T("网站 %d 个", "%d sites"), s.Sites)}
				if n := len(f.Pack.Services[0].RuleSets); n > 0 {
					parts = append(parts, fmt.Sprintf(i18n.T("规则集 %d 个（%s）", "%d rule sets (%s)"), n, strings.Join(s.Hosts, i18n.T("、", ", "))))
				}
				ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(textBody), style.TextColor(p.ink))
				for _, a := range s.Apps {
					w := a.Platform + i18n.T("：", ": ") + strings.Join(a.Apps, i18n.T("、", ", "))
					if a.Here {
						w += i18n.T("（本机）", " (this device)")
					}
					col := p.ink2
					if !a.Here {
						col = p.mute
					}
					ui.Text(w).Style(style.FontSize(textMeta), style.TextColor(col))
				}
				if len(s.Apps) > 0 {
					packNote(p, i18n.T("一个应用的意思是这个应用的全部流量，不管它连哪里，都走这个服务的路由组。", "An app means all of that app's traffic: wherever it connects, it goes by this service's route group."), false)
				}
				if len(s.Shared) > 0 {
					packNote(p, fmt.Sprintf(i18n.T("%s 承载很多产品的流量（浏览器、通用程序），会一起走这里。", "%s carry many products' traffic (browsers, general hosts), and all of it would go here."), strings.Join(s.Shared, i18n.T("、", ", "))), true)
				}
				if len(s.Whole) > 0 {
					packNote(p, fmt.Sprintf(i18n.T("%s 是一整个国家的网站或地址。", "%s are a whole country's sites or addresses."), strings.Join(s.Whole, i18n.T("、", ", "))), true)
				}
			})
			if len(s.Claims) > 0 || len(s.Doubled) > 0 {
				packLine(p, i18n.T("从别处拿来", "Taken over"), func() {
					for _, c := range s.Claims {
						first := routes.RuleOf(c.Rules[0])
						g, _ := groupOf(all, c.Group)
						var w string
						if len(c.Rules) == 1 {
							w = fmt.Sprintf(i18n.T("%s 现在在「%s / %s」里，导入后归这里", "%s is in %s / %s now, and comes here"), first.Shown(), routes.Title(g), routes.ServiceTitle(c.Service))
						} else {
							w = fmt.Sprintf(i18n.T("%s 等 %d 个现在在「%s / %s」里，导入后归这里", "%s and others, %d in all, are in %s / %s now, and come here"), first.Shown(), len(c.Rules), routes.Title(g), routes.ServiceTitle(c.Service))
						}
						ui.Text(w).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
					}
					if n := len(s.Doubled); n > 0 {
						ui.Text(fmt.Sprintf(i18n.T("你自己加的 %d 条同样的规则留在原处，照旧生效。", "%d of your own rules match the same, and stay where they are."), n)).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
					}
				})
			}
			u.packPolicy(p, s, q, regions, exits, target, lock, quic, strat, picks)
			if u.importedNow() {
				packNote(p, i18n.T("现在用着导入配置自带的路由，服务包会装上，但暂停，改回 Bowel 路由后生效。", "Your imported config's own routing is in use: the pack is installed but paused until you go back to Bowel's routing."), true)
			}
		})
	})
	ui.Show(func() bool { return k.failed.Get() != "" }, func() {
		ui.Text(k.failed.Get).Style(style.FontSize(textMeta), style.TextColor(p.signal))
	})
	dialogFoot(func() {
		button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("pack-cancel").OnClick(u.closePack)
		ready := func() bool { return group.Get() != unpicked && !k.importing.Get() }
		b := busyButton(p, i18n.T("导入", "Import"), i18n.T("正在导入…", "Importing…"), ctlPrimary, ctlM, k.importing.Get).Key("pack-import")
		b.Style(ui.LiveOpacity(func() float32 {
			if ready() {
				return 1
			}
			return .45
		}))
		b.OnClick(func() {
			if !ui.Untrack(ready) {
				return
			}
			c := packChoice{}
			if g := group.Peek(); g != newGroup {
				c.Group = g
			}
			if ui.Untrack(exits) {
				if lockable := c.Group == "" || routes.Lockable(c.Group); lockable && (q.Lock != nil || lock.Peek()) {
					on := lock.Peek()
					c.Lock = &on
				}
				if q.QUIC != "" || quic.Peek() {
					on := quic.Peek()
					c.QUIC = &on
				}
				if q.Strategy != nil && strat.Peek() {
					var nodes []string
					for _, s := range picks {
						nodes = append(nodes, s.Peek())
					}
					c.Policy = packPolicyOf(q.Strategy, nodes)
				}
			}
			u.importPackNow(f, c)
		})
	})
}

// importPackNow imports f as chosen, closing the confirmation once done
// and opening the service.
func (u *UI) importPackNow(f *pack.Fetched, c packChoice) {
	k := &u.pack
	imp := k.imp
	if imp == nil && u.app != nil {
		imp = u.app.importPack
	}
	if imp == nil {
		return
	}
	gen := k.gen
	k.importing.Set(true)
	k.failed.Set("")
	u.offUI(func() {
		sid, err := imp(bg(), f, c)
		u.onUI(func() {
			k.importing.Set(false)
			if k.gen != gen {
				return
			}
			if err != nil {
				k.failed.Set(err.Error())
				return
			}
			u.closePack()
			if u.app != nil {
				if sv, ok := serviceOf(u.app.routes(), sid); ok {
					u.openRoutes(sv.Group, sid)
				}
			}
		})
	})
}

// packPolicyOf is a pack's strategy as a group's: the nodes picked stand
// for the regions of fixed and order. Nil when it can't be: no node in a
// region the strategy fixes on.
func packPolicyOf(st *pack.Strategy, picks []string) *routes.Policy {
	switch st.Mode {
	case "region":
		return &routes.Policy{Mode: routes.ModeAuto, Regions: slices.Clone(st.Regions)}
	case "fixed":
		if len(picks) == 0 || picks[0] == "" {
			return nil
		}
		return &routes.Policy{Mode: routes.ModeFixed, Fixed: picks[0]}
	case "order":
		var order []string
		for _, n := range picks {
			if n != "" && !slices.Contains(order, n) {
				order = append(order, n)
			}
		}
		if len(order) == 0 {
			return nil
		}
		return &routes.Policy{Mode: routes.ModeOrder, Order: order}
	}
	return nil
}

// packPolicy is the confirmation's exit settings, as the pack asks for
// them, each changeable; what this version lacks is said to be left out.
func (u *UI) packPolicy(p *pal, s packSum, q *pack.Policy, regions []string, exits func() bool, target func() (routes.Route, bool),
	lock, quic, strat *ui.Signal[bool], picks []*ui.Signal[string]) {
	asks := q.Strategy != nil || q.Lock != nil || q.QUIC != "" || len(s.Ignored) > 0
	if !asks {
		return
	}
	packLine(p, i18n.T("出口", "Exit"), func() {
		ui.Show(func() bool { return !exits() }, func() {
			packNote(p, i18n.T("这个路由组不走节点，包要求的出口设置用不上。", "This route group uses no node: the exit settings the pack asks for don't apply."), false)
		}, func() {
			if st := q.Strategy; st != nil {
				var say string
				names := strings.Join(regions, i18n.T("、", ", "))
				switch st.Mode {
				case "fixed":
					say = fmt.Sprintf(i18n.T("固定一个 %s 的节点", "One node in %s, fixed"), names)
				case "region":
					say = fmt.Sprintf(i18n.T("自动选最快的，限定在 %s", "The fastest, in %s only"), names)
				case "order":
					say = fmt.Sprintf(i18n.T("按顺序备用：%s 各一个节点", "In order, one node each: %s"), names)
				}
				ui.Checkbox(strat, say).Key("pack-strategy").Style(style.FontSize(textBody))
				if st.Mode == "fixed" || st.Mode == "order" {
					for i, r := range regions {
						nodes := u.packNodes(r)
						if len(nodes) == 0 {
							packNote(p, fmt.Sprintf(i18n.T("你的节点里没有 %s 的，节点策略保持不变。", "None of your nodes is in %s: the node strategy stays as it is."), r), true)
							continue
						}
						label := func() string {
							if n := picks[i].Get(); n != "" {
								return r + " · " + u.nodeDisplay(n)
							}
							return r
						}
						sel := selectBtn(p, label, ctlS, false).Key(fmt.Sprintf("pack-node-%d", i)).Label(fmt.Sprintf(i18n.T("%s 的节点", "Node in %s"), r))
						sel.Style(style.MaxWidth(300), style.Margin(0, 0, 0, 24))
						sel.Menu(func(m *ui.Menu) {
							for _, n := range nodes {
								m.Item(u.nodeDisplay(n.Name)).Checked(picks[i].Peek() == n.Name).OnClick(func() { picks[i].Set(n.Name) })
							}
						})
					}
				}
			}
			ui.Show(func() bool {
				r, ok := target()
				return ok && (r.ID == "" || routes.Lockable(r.ID))
			}, func() {
				ui.Checkbox(lock, i18n.T("出口锁定：只走这个组的节点，走不了就断开", "Exit lock: only this group's nodes, or nothing")).Key("pack-lock").Style(style.FontSize(textBody))
			})
			ui.Checkbox(quic, i18n.T("拦下 QUIC，网页退回 TCP", "Block QUIC: pages fall back to TCP")).Key("pack-quic").Style(style.FontSize(textBody))
			ui.Show(func() bool { r, _ := target(); return r.ID != "" }, func() {
				ui.Text(func() string {
					r, _ := target()
					return fmt.Sprintf(i18n.T("这些设置作用于整个「%s」，里面的其他服务也一样。", "These settings are for all of %s, its other services too."), routes.Title(r))
				}).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(p.mute))
			})
		})
		for _, w := range s.Ignored {
			packNote(p, fmt.Sprintf(i18n.T("%s：这个版本的 Bowel 还不支持，已忽略", "%s: this version of Bowel doesn't support it yet; ignored"), w), false)
		}
	})
}

// packLine is a part of the confirmation: what it is about, and what it says.
func packLine(p *pal, label string, body func()) {
	ui.Row().Style(style.Gap(space3), style.Align(style.Start)).Children(func() {
		ui.Text(label).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.mute), style.Width(64), style.NoShrink(true), style.Padding(2, 0, 0, 0))
		ui.Column().Style(style.Gap(space1), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(body)
	})
}

// packNote is a sentence of the confirmation's, a warning when bad.
func packNote(p *pal, s string, bad bool) {
	col := p.mute
	if bad {
		col = p.signal
	}
	ui.Text(s).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(col))
}

// packSourceInput is the confirmation's first step from 导入服务包: a link
// or a file.
func (u *UI) packSourceInput(p *pal) {
	k := &u.pack
	next := func() {
		if src := strings.TrimSpace(k.text.Peek()); src != "" {
			u.askPackFor(src, k.from)
		}
	}
	dialogTitle(p, i18n.T("导入服务包", "Import service pack"))
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		in := ui.TextInput(k.text).Placeholder("https://example.com/chatgpt.yaml").OnSubmit(next).Key("pack-src").Label(i18n.T("服务包来源", "Service pack source")).AutoFocus()
		ctlField(in, p, ctlM).Style(style.Font(actMono), style.Grow(1), style.Basis(0), style.MinWidth(0))
		button(p, i18n.T("选择文件…", "Choose file…"), ctlPlain, ctlM).Key("pack-file").OnClick(func() {
			if u.app == nil {
				return
			}
			go func() {
				path, err := u.app.pickPackFile(bg())
				if err != nil {
					u.toast(err.Error())
				} else if path != "" {
					u.onUI(func() { u.askPackFor(path, k.from) })
				}
			}()
		})
	})
	packNote(p, i18n.T("粘贴服务包的 https 链接，或选择本地 .yaml / .json 文件。GitHub 和 gist 的页面链接也可以。", "Paste the pack's https link, or choose a local .yaml or .json file. A GitHub or gist page's link works too."), false)
	dialogFoot(func() {
		button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("pack-cancel").OnClick(u.closePack)
		button(p, i18n.T("下一步", "Next"), ctlPrimary, ctlM).Key("pack-next").OnClick(next)
	})
}
