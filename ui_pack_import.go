package main

// Importing a pack from a link, a file or the gallery (docs/pack-format.md §4,
// product-ia.md §9.8–9.9). askPack fetches it and opens the confirmation:
// where it is from, which group it goes in, what it recognises, the rules
// it takes from other services, and the exit it asks for, each part
// changeable. A group pack brings its group: the panel lists each of its
// services. A group deleted with its pack comes back through here too
// (askPackRestore). Nothing is written before 导入, and 取消 leaves nothing
// behind. The panel is laid out as the add-provider link's (ui_link.go):
// the virtual-global panel §9.8 points to (§9.6) is not built yet.

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/configmerge"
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
	restore *packBack
	stock   *packStock // here already: nothing is fetched
}

// packBack is the deleted group a group pack is fetched again for.
type packBack struct {
	rec      routes.RemovedGroup
	moveBack bool // the rules handed on from its 我添加的 come back too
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
	// gallery is the gallery's index as the first step lists it.
	gallery *ui.Signal[packGalleryState]
	// query is what is typed into the gallery's search.
	query *ui.Signal[string]
	// fetch and imp are the app's unless set (tests), and index and
	// fromGallery the gallery's.
	fetch       func(ctx context.Context, source string) (*pack.Fetched, error)
	imp         func(ctx context.Context, f *pack.Fetched, c packChoice) (string, error)
	index       func(ctx context.Context, fresh bool) (*pack.Index, error)
	fromGallery func(ctx context.Context, e pack.Entry) (*pack.Fetched, error)
	again       func(ctx context.Context, rec routes.RemovedGroup) (*pack.Fetched, error)
	meet        func(ctx context.Context, st packStock, mode configmerge.Mode) error
}

// packGalleryState is the gallery's index as the first step has it.
type packGalleryState struct {
	busy bool
	err  string
	idx  *pack.Index
}

func newPackAsk() packAsk {
	return packAsk{open: ui.NewSignal(false), state: ui.NewSignal(packAskState{}), importing: ui.NewSignal(false), failed: ui.NewSignal(""), text: ui.NewSignal(""),
		gallery: ui.NewSignal(packGalleryState{}), query: ui.NewSignal("")}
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
	k.query.Set("")
	k.importing.Set(false)
	k.failed.Set("")
	k.state.Set(packAskState{gen: k.gen, input: true})
	k.open.Set(true)
	u.loadPackGallery(false)
}

// loadPackGallery fetches the gallery's index for the first step; fresh
// fetches it again even when it was fetched lately.
func (u *UI) loadPackGallery(fresh bool) {
	k := &u.pack
	index := k.index
	if index == nil && u.app != nil {
		index = u.app.galleryPacks
	}
	if index == nil {
		return
	}
	k.gallery.Set(packGalleryState{busy: true, idx: k.gallery.Peek().idx})
	u.offUI(func() {
		idx, err := index(bg(), fresh)
		u.onUI(func() {
			st := packGalleryState{idx: idx}
			if err != nil {
				st.err = err.Error()
			}
			k.gallery.Set(st)
		})
	})
}

// askPackGallery fetches gallery entry e and asks whether to import it.
func (u *UI) askPackGallery(e pack.Entry) {
	k := &u.pack
	fetch := k.fromGallery
	if fetch == nil && u.app != nil {
		fetch = u.app.fetchGalleryPack
	}
	u.askPackWith(e.Name(i18n.Lang()), k.from, nil, func(ctx context.Context) (*pack.Fetched, error) {
		if fetch == nil {
			return nil, nil
		}
		return fetch(ctx, e)
	})
}

// askPackFor is askPack from group from's page: a pack that names no group
// goes there.
func (u *UI) askPackFor(source, from string) {
	k := &u.pack
	gallery := &pack.Catalog{}
	if u.app != nil {
		gallery = u.app.packCatalog()
	}
	if st, ok := gallery.Shipped(source); ok {
		u.askPackStock(st)
		return
	}
	u.askPackWith(source, from, nil, func(ctx context.Context) (*pack.Fetched, error) {
		fetch := k.fetch
		if fetch == nil && u.app != nil {
			fetch = u.app.checkPack
		}
		if fetch == nil {
			return nil, nil
		}
		return fetch(ctx, source)
	})
}

// askPackRestore fetches again the pack of rec, a group pack's group deleted
// with its pack, and asks whether to bring it back.
func (u *UI) askPackRestore(rec routes.RemovedGroup, moveBack bool) {
	u.askPackWith(rec.Title(), "", &packBack{rec: rec, moveBack: moveBack}, func(ctx context.Context) (*pack.Fetched, error) {
		fetch := u.pack.again
		if fetch == nil && u.app != nil {
			fetch = u.app.fetchRemovedPack
		}
		if fetch == nil {
			return nil, nil
		}
		return fetch(ctx, rec)
	})
}

// askPackWith asks whether to import what fetch gets, a pack from source
// (a link, a file, a gallery entry's name), from group from's page, or to
// bring back the deleted group of back.
func (u *UI) askPackWith(source, from string, back *packBack, fetch func(ctx context.Context) (*pack.Fetched, error)) {
	k := &u.pack
	u.onUI(func() {
		k.from = from
		k.gen++
		gen := k.gen
		k.state.Set(packAskState{gen: gen, source: source, busy: true, restore: back})
		k.importing.Set(false)
		k.failed.Set("")
		k.open.Set(true)
		u.offUI(func() {
			f, err := fetch(bg())
			if f == nil && err == nil {
				return // nothing to fetch with (a test without a fetch)
			}
			u.onUI(func() {
				if k.gen != gen {
					return
				}
				st := packAskState{gen: gen, source: source, fetched: f, restore: back}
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
	Gallery          bool   // from the gallery, checked against its signed index
	Version          string // the gallery's, as it will be installed
	Author, Homepage string
	// Group is the group the policy names, when it is there; New says the
	// policy asks for a group of the service's own, Ask names a group it
	// asks for that isn't there, which the user then picks.
	Group string
	New   bool
	Ask   string
	// What it holds: a service pack's own, or of a group pack, whose
	// services are Parts, all of them together.
	packHolds
	Parts   []packHolds
	Claims  []routes.Claimed
	Doubled []routes.UserRule
	Policy  *pack.Policy
	// Ignored are the policy's fields this version has nothing for.
	Ignored []string
}

// packHolds is what one service of a pack recognises.
type packHolds struct {
	Service string   // its name
	Domains []string // as the pack writes them
	Sites   int
	Sets    int
	Hosts   []string // of its rule sets
	Apps    []packApps
	// Shared are apps that carry many products' traffic, Whole the sites
	// that are a whole country's, Short the keywords so short that they are
	// in many names: the panel points them out.
	Shared, Whole, Short []string
}

// add adds o to h.
func (h *packHolds) add(o packHolds) {
	h.Sites, h.Sets = h.Sites+o.Sites, h.Sets+o.Sets
	h.Apps = append(h.Apps, o.Apps...)
	more := func(to *[]string, from []string) {
		for _, w := range from {
			if !slices.Contains(*to, w) {
				*to = append(*to, w)
			}
		}
	}
	more(&h.Hosts, o.Hosts)
	more(&h.Shared, o.Shared)
	more(&h.Whole, o.Whole)
	more(&h.Short, o.Short)
}

// packHoldsOf is what sv holds, this platform's apps first.
func packHoldsOf(sv pack.Service) packHolds {
	s := packHolds{Service: sv.Names.In(i18n.Lang()), Domains: sv.Domains, Sites: len(sv.Domains), Sets: len(sv.RuleSets)}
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
	for _, text := range sv.Rules() {
		if r := routes.RuleOf(text); r.Kind == routes.KindKeyword && utf8.RuneCountInString(r.Value) < pack.MinKeyword {
			s.Short = append(s.Short, r.Value)
		}
	}
	return s
}

var platformWords = map[string][2]string{
	"windows": {"Windows", "Windows"}, "macos": {"macOS", "macOS"}, "linux": {"Linux", "Linux"}, "android": {"Android", "Android"},
}

// packSumOf sums up pack f of source against the routing all and the
// user's rules.
func packSumOf(f *pack.Fetched, all []routes.Route, users []routes.UserRule) packSum {
	p := f.Pack
	s := packSum{Name: packName(p), Author: p.Author, Homepage: p.Homepage, Policy: p.Policy}
	if p.Group != nil {
		s.Policy = &p.Group.Policy
	}
	if h := pack.Host(f.Raw); f.Gallery != "" {
		s.Gallery, s.Version, s.Where = true, f.Version, h
	} else if h != "" {
		s.Where = h
	} else {
		s.Local, s.Where = true, filepath.Base(f.Raw)
	}
	var texts []string
	for _, sv := range p.Services {
		h := packHoldsOf(sv)
		s.add(h)
		if p.Group != nil {
			s.Parts = append(s.Parts, h)
		}
		for _, text := range sv.Rules() {
			if !slices.Contains(texts, text) {
				texts = append(texts, text)
			}
		}
		for _, app := range sv.Apps.On(pack.Platform) {
			if text := (routes.UserRule{Kind: routes.KindApp, Value: app}).Mihomo(); !slices.Contains(texts, text) {
				texts = append(texts, text)
			}
		}
	}
	s.Claims = routes.Claims(all, texts, "")
	s.Doubled = routes.Doubled(users, texts)
	s.New = p.Group != nil // a group pack brings its group
	if q := s.Policy; q != nil {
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
	} else if _, ok := groupOf(all, routes.Default); ok && !s.New {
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
		// In the middle of what a phone's bars and keyboard leave, so that the
		// keyboard covers neither the gallery's list nor the buttons.
		safe := ui.Current().SafeArea()
		panel.Style(style.Margin(func() style.Edges { in := safe.Get(); return style.Edges{Top: in.Top, Bottom: in.Bottom} }))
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
		case st.stock != nil:
			u.packMeet(p, *st.stock)
			return
		case st.busy:
			title := i18n.T("导入服务包", "Import service pack")
			if st.restore != nil {
				title = fmt.Sprintf(i18n.T("恢复路由组「%s」", "Restore route group %s"), st.restore.rec.Title())
			}
			dialogTitle(p, title)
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
		case st.restore != nil && f.Pack.Kind() != pack.KindGroup:
			dialogTitle(p, i18n.T("不能恢复这个路由组", "Can't restore this route group"))
			dialogText(p, i18n.T("来源现在是服务包，不是分组包", "The source is a service pack now, not a group pack"))
			ok()
			return
		}
		in := func(sv routes.ServiceConf) {
			if st, ok := packStockOf(u.settingsNow(), sv.Pack, f); ok && !st.same() {
				u.packMeet(p, st)
				return
			}
			dialogTitle(p, i18n.T("已经导入过了", "Already imported"))
			say := i18n.T("这个服务包已经导入到「%s」了。", "This service pack is already in %s.")
			if f.Pack.Kind() == pack.KindGroup {
				say = i18n.T("这个分组包已经导入了，在「%s」。", "This group pack is imported already, in %s.")
			}
			dialogText(p, fmt.Sprintf(say, u.routeNow(sv.Group).Name))
			dialogFoot(func() {
				button(p, i18n.T("知道了", "OK"), ctlPlain, ctlM).Key("pack-ok").OnClick(u.closePack)
				pill(p, i18n.T("查看", "View"), true).Key("pack-see").OnClick(func() { u.closePack(); u.openRoutes(sv.Group, sv.ID) })
			})
		}
		if u.app != nil {
			if sv, dup := u.app.installedPack(f.Raw); dup {
				in(sv)
				return
			}
			if f.Gallery != "" {
				if sv, _, dup := u.app.galleryInstalled(f.Gallery); dup {
					in(sv)
					return
				}
			}
		}
		u.packConfirm(p, f, packSumOf(f, u.builtNow(), u.settingsNow().Rules), st.restore)
	})
}

// packBodyH is how tall the confirmation's scrolling part may be: less in a
// short window, a TV's or a phone's on its side, so that what is around it,
// the buttons above all, stays in the window.
func packBodyH() func() float32 {
	size := ui.Current().Size() // read in bindings: Current is the window's only while it builds
	return func() float32 { return max(120, min(380, size.Get().Height-290)) }
}

// newGroup is the choice of a group of the service's own in packConfirm,
// and unpicked that of no group yet.
const (
	newGroup = "\x00new"
	unpicked = "\x00?"
)

// packGroupTitle is what the group of group pack s would be called: its
// name, or the one the user had given the group being restored, numbered
// while another group has it.
func (u *UI) packGroupTitle(s packSum, back *packBack) string {
	name := s.Name
	if back != nil {
		name = cmp.Or(back.rec.Group.Name, name)
	}
	next := u.settingsNow().Clone()
	id := next.Routing.AddGroupPack(next.Rules, "?", name, nil) // no pack is called that
	if g, ok := groupOf(routes.Build(next.Routing, next.Rules), id); ok {
		return routes.Title(g)
	}
	return name
}

// recordedExit is the exit a deleted group had, in words: 自动最快 · JP、HK ·
// 出口锁定. Providers and nodes read as they are now.
func (u *UI) recordedExit(g routes.GroupConf) string {
	q := g.Policy
	var w []string
	switch {
	case q.Direct:
		w = append(w, i18n.T("直接连接", "Direct"))
	case q.Follow:
		w = append(w, followWord())
	default:
		w = append(w, modeName(q.Mode))
		if q.Mode == routes.ModeFixed && q.Fixed != "" {
			w = append(w, u.nodeDisplay(q.Fixed))
		}
		if sc := scopeWord(q, u.providerName); sc != "" {
			w = append(w, sc)
		}
	}
	if g.Locked {
		w = append(w, i18n.T("出口锁定", "Exit lock"))
	}
	if q.BlockQUIC {
		w = append(w, i18n.T("拦下 QUIC", "Block QUIC"))
	}
	return strings.Join(w, " · ")
}

// packConfirm is the confirmation of a pack that can be imported, or with
// back, of the group pack that brings its deleted group back.
func (u *UI) packConfirm(p *pal, f *pack.Fetched, s packSum, back *packBack) {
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
	grouped := len(s.Parts) > 0
	groupTitle := s.Name
	if grouped {
		pick = newGroup
		groupTitle = u.packGroupTitle(s, back)
	}
	group := ui.NewSignal(pick)
	keep := ui.NewSignal(back != nil) // the exit it had when deleted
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
			return routes.Route{ID: "", Name: groupTitle}, true
		}
		return groupOf(all, g)
	}
	exits := func() bool { // the group chooses a node: the exit settings mean something
		r, ok := target()
		return ok && (r.ID == "" || routes.ChoosesExit(r.ID))
	}

	switch {
	case back != nil:
		dialogTitle(p, fmt.Sprintf(i18n.T("恢复路由组「%s」", "Restore route group %s"), groupTitle))
	case grouped:
		dialogTitle(p, fmt.Sprintf(i18n.T("导入分组包「%s」", "Import group pack “%s”"), s.Name))
	default:
		dialogTitle(p, fmt.Sprintf(i18n.T("导入服务包「%s」", "Import service pack “%s”"), s.Name))
	}
	from := fmt.Sprintf(i18n.T("来自 %s 的链接。", "A link from %s."), s.Where)
	if s.Local {
		from = fmt.Sprintf(i18n.T("来自本地文件 %s。", "From the local file %s."), s.Where)
	}
	trust := i18n.T("只在你认得这个来源时导入：它的规则会决定哪些流量走哪里，以后来源更新，规则也跟着更新。", "Import it only if you know this source: its rules decide where traffic goes, and they change when the source does.")
	if s.Gallery {
		from = i18n.T("来自 Bowel 服务包库，已核对签名。", "From the Bowel gallery, its signature checked.")
		trust = i18n.T("它的规则会决定哪些流量走哪里，服务包库更新时规则也跟着更新。", "Its rules decide where traffic goes, and they change when the gallery's version does.")
	}
	sep := i18n.T("", " ") // between sentences: none in Chinese and Japanese
	if s.Version != "" {
		from += sep + fmt.Sprintf(i18n.T("版本 %s。", "Version %s."), s.Version)
	}
	if s.Author != "" {
		from += sep + fmt.Sprintf(i18n.T("作者：%s。", "By %s."), s.Author)
	}
	dialogText(p, from+sep+trust)

	ui.ScrollView().Key("pack-body").Style(style.MaxHeight(packBodyH())).Children(func() {
		ui.Column().Style(style.Gap(space3)).Children(func() {
			claims := func() {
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
			}
			exit := func() {
				if back != nil {
					packLine(p, i18n.T("出口", "Exit"), func() {
						ui.Checkbox(keep, i18n.T("用删除前的设置：", "As it was before: ")+u.recordedExit(back.rec.Group)).Key("pack-keep").Style(style.FontSize(textBody))
						if gone := back.rec.Group.Policy.Gone(liveNodes(u.snapNow())); len(gone) > 0 {
							ui.Show(keep.Get, func() {
								packNote(p, fmt.Sprintf(i18n.T("其中 %d 个节点已经没有了，会跳过。", "%d of its nodes are gone, and are left out."), len(gone)), true)
							})
						}
						ui.Show(func() bool { return !keep.Get() }, func() {
							packNote(p, i18n.T("不用的话，从自动最快开始，按包的建议设置：", "Otherwise it starts on the fastest node, set as the pack asks:"), false)
						})
					})
				}
				ui.Show(func() bool { return !keep.Get() }, func() {
					u.packPolicy(p, s, q, regions, exits, target, lock, quic, strat, picks)
				})
			}
			if grouped {
				// The services last: they can be a long list, and what there
				// is to decide shows without scrolling past it.
				u.packGroupLine(p, groupTitle, back)
				exit()
				claims()
				packPartLines(p, s)
			} else {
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
					if s.Sets > 0 {
						parts = append(parts, fmt.Sprintf(i18n.T("规则集 %d 个（%s）", "%d rule sets (%s)"), s.Sets, strings.Join(s.Hosts, i18n.T("、", ", "))))
					}
					ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(textBody), style.TextColor(p.ink))
					packAppLines(p, s.Apps)
					packAppNote(p, s.packHolds)
					packWarnings(p, s.packHolds)
				})
				claims()
				exit()
			}
			if u.importedNow() {
				note := i18n.T("现在用着导入配置自带的路由，服务包会装上，但暂停，改回 Bowel 路由后生效。", "Your imported config's own routing is in use: the pack is installed but paused until you go back to Bowel's routing.")
				if grouped {
					note = i18n.T("现在用着导入配置自带的路由，分组包会装上，但暂停，改回 Bowel 路由后生效。", "Your imported config's own routing is in use: the group pack is installed but paused until you go back to Bowel's routing.")
				}
				packNote(p, note, true)
			}
		})
	})
	ui.Show(func() bool { return k.failed.Get() != "" }, func() {
		ui.Text(k.failed.Get).Style(style.FontSize(textMeta), style.TextColor(p.signal))
	})
	dialogFoot(func() {
		button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("pack-cancel").OnClick(u.closePack)
		ready := func() bool { return group.Get() != unpicked && !k.importing.Get() }
		yes, doing := i18n.T("导入", "Import"), i18n.T("正在导入…", "Importing…")
		if back != nil {
			yes, doing = i18n.T("恢复", "Restore"), i18n.T("正在恢复…", "Restoring…")
		}
		b := busyButton(p, yes, doing, ctlPrimary, ctlM, k.importing.Get).Key("pack-import")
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
			if back != nil {
				c.Restore = &packRestore{Group: back.rec.Group.ID, Keep: keep.Peek(), MoveBack: back.moveBack}
			}
			if g := group.Peek(); g != newGroup {
				c.Group = g
			}
			if ui.Untrack(exits) && !keep.Peek() {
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

// packGroupLine is the group a group pack brings, called title, or with
// back, brings back.
func (u *UI) packGroupLine(p *pal, title string, back *packBack) {
	label := i18n.T("新建分组", "New group")
	if back != nil {
		label = i18n.T("路由组", "Route group")
	}
	packLine(p, label, func() {
		ui.Text(title).Key("pack-group-name").Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
		if back != nil && back.moveBack {
			n := len(u.settingsNow().Routing.Handed(u.settingsNow().Rules, back.rec.Group.ID))
			packNote(p, fmt.Sprintf(i18n.T("删除时移走的 %d 条规则一起移回来。", "Its %d rules, moved away when it was deleted, come back too."), n), false)
		}
	})
}

// packPartLines are the services of group pack s, each with what it holds.
func packPartLines(p *pal, s packSum) {
	packLine(p, fmt.Sprintf(i18n.T("服务 · %d", "Services · %d"), len(s.Parts)), func() {
		packWarnings(p, s.packHolds) // before a list that can be long
		for i, h := range s.Parts {
			ui.Column().Key(fmt.Sprintf("pack-part-%d", i)).Style(style.Gap(2), style.Padding(0, 0, space2, 0)).Children(func() {
				ui.Text(h.Service).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
				if h.Sites > 0 {
					ui.Text(packSites(h.Domains)).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(p.ink2))
				}
				if h.Sets > 0 {
					ui.Text(fmt.Sprintf(i18n.T("规则集 %d 个（%s）", "%d rule sets (%s)"), h.Sets, strings.Join(h.Hosts, i18n.T("、", ", ")))).Style(style.FontSize(textMeta), style.TextColor(p.ink2))
				}
				packAppLines(p, h.Apps[:min(1, len(h.Apps))])
				if len(h.Apps) > 1 { // this platform's on a line of its own, the others' together
					var rest []string
					for _, a := range h.Apps[1:] {
						rest = append(rest, a.Platform+i18n.T("：", ": ")+strings.Join(a.Apps, i18n.T("、", ", ")))
					}
					ui.Text(strings.Join(rest, " · ")).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(p.mute))
				}
			})
		}
		packAppNote(p, s.packHolds)
	})
}

// packSites are sites in a line: the first few, and how many there are.
func packSites(sites []string) string {
	const few = 3
	names := strings.Join(sites[:min(few, len(sites))], i18n.T("、", ", "))
	if len(sites) <= few {
		return names
	}
	return fmt.Sprintf(i18n.T("%s 等 %d 个网站", "%s and others: %d sites"), names, len(sites))
}

// packAppLines are a service's apps, a line a platform.
func packAppLines(p *pal, apps []packApps) {
	for _, a := range apps {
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
}

// packAppNote says what an app among h's rules means.
func packAppNote(p *pal, h packHolds) {
	if len(h.Apps) > 0 {
		packNote(p, i18n.T("一个应用的意思是这个应用的全部流量，不管它连哪里，都走这个服务的路由组。", "An app means all of that app's traffic: wherever it connects, it goes by this service's route group."), false)
	}
}

// packWarnings say which rules of h take more than they seem to.
func packWarnings(p *pal, h packHolds) {
	sep := i18n.T("、", ", ")
	if len(h.Shared) > 0 {
		packNote(p, fmt.Sprintf(i18n.T("%s 承载很多产品的流量（浏览器、通用程序），会一起走这里。", "%s carry many products' traffic (browsers, general hosts), and all of it would go here."), strings.Join(h.Shared, sep)), true)
	}
	if len(h.Whole) > 0 {
		packNote(p, fmt.Sprintf(i18n.T("%s 是一整个国家的网站或地址。", "%s are a whole country's sites or addresses."), strings.Join(h.Whole, sep)), true)
	}
	if len(h.Short) > 0 {
		packNote(p, fmt.Sprintf(i18n.T("关键词 %s 很短，会匹配到很多不相干的网站。", "The keyword %s is short: it matches many unrelated sites."), strings.Join(h.Short, sep)), true)
	}
}

// importPackNow imports f as chosen, closing the confirmation once done
// and opening the service, or a group pack's group.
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
				} else if _, ok := groupOf(u.app.routes(), sid); ok {
					u.openRoutes(sid, "")
					u.cellTab().Set("rules") // the services it brought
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
	u.packGalleryList(p)
	ui.Text(i18n.T("从链接或文件", "From a link or a file")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.mute), style.Margin(space2, 0, 0, 0))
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
	room := packRoom()
	ui.Show(func() bool { return room() >= packShortH }, func() {
		packNote(p, i18n.T("粘贴服务包或分组包的 https 链接，或选择本地 .yaml / .json 文件。GitHub 和 gist 的页面链接也可以。", "Paste the https link of a service pack or a group pack, or choose a local .yaml or .json file. A GitHub or gist page's link works too."), false)
	})
	dialogFoot(func() {
		button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("pack-cancel").OnClick(u.closePack)
		button(p, i18n.T("下一步", "Next"), ctlPrimary, ctlM).Key("pack-next").OnClick(next)
	})
}

// The first step's measures: how tall it is around the gallery's list, with
// the room a dialog keeps from the window's edges; how much of that is the
// note about links, which a window under packShortH has no room for.
const (
	packGalleryRound = 410
	packLinkNoteH    = 50
	packShortH       = 510
)

// packRoom is how tall what shows of the window is, less what a phone's bars
// and keyboard cover.
func packRoom() func() float32 {
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	return func() float32 { in := safe.Get(); return size.Get().Height - in.Top - in.Bottom }
}

// packGalleryH is how tall the gallery's list is: less in a short window,
// so that what is around it stays in the window, as packBodyH.
func packGalleryH() func() float32 {
	room := packRoom()
	return func() float32 {
		h := room() - packGalleryRound
		if room() < packShortH {
			h += packLinkNoteH
		}
		return max(80, min(300, h))
	}
}

// packGalleryList is the gallery in the first step: a search over each pack
// it offers, with what it adds, and 导入 for those not imported yet.
func (u *UI) packGalleryList(p *pal) {
	k := &u.pack
	ui.Row().Style(style.Gap(space2), style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("服务包库", "Gallery")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.mute), style.Grow(1))
		ui.Show(func() bool { return k.gallery.Get().err != "" }, func() {
			button(p, i18n.T("重试", "Retry"), ctlPlain, ctlS).Key("pack-gallery-retry").OnClick(func() { u.loadPackGallery(true) })
		})
	})
	// Apart from the list, which is made anew with each word typed and each
	// index read: the field keeps its focus.
	ui.Show(func() bool { st := k.gallery.Get(); return st.idx != nil && len(st.idx.Packs) > 0 }, func() {
		hint := i18n.T("搜索服务包", "Search packs")
		f := ui.SearchField(k.query).Placeholder(hint).Key("pack-find").Label(hint).
			Style(style.Height(ctlH(ctlM)), style.FontSize(ctlWordSize()), style.Radius(p.r(ctlR)), controlEdge(p))
		if !flat(p) {
			fieldState(f, p)
		}
	})
	type shown struct {
		st packGalleryState
		q  string
	}
	ui.DynamicOn(func() shown { return shown{k.gallery.Get(), strings.Join(searchWords(k.query.Get()), " ")} }, func(now shown) {
		st := now.st
		switch {
		case st.idx == nil && st.busy:
			shimmer(ui.Text(i18n.T("正在读取服务包库…", "Reading the gallery…")).Style(style.FontSize(textMeta), style.TextColor(p.mute)), true, p)
			return
		case st.idx == nil && st.err != "":
			packNote(p, i18n.T("读不到服务包库：", "Couldn't read the gallery: ")+st.err, true)
			return
		case st.idx == nil:
			return
		case len(st.idx.Packs) == 0:
			packNote(p, i18n.T("服务包库里还没有服务包。", "The gallery has no packs yet."), false)
			return
		}
		words := strings.Fields(now.q)
		// One height whatever the search finds: the dialog stays where it is
		// while the user types.
		ui.ScrollView().Key("pack-gallery").Style(style.Height(packGalleryH())).Children(func() {
			ui.Column().Style(style.Gap(space2)).Children(func() {
				// The groups first: one brings several services at once.
				groups := u.packGalleryRows(p, st.idx, pack.KindGroup, words)
				services := u.packGalleryRows(p, st.idx, pack.KindService, words)
				if len(groups)+len(services) == 0 {
					packNote(p, i18n.T("没有相符的服务包", "No packs match"), false)
					return
				}
				part := func(title string, rows []func()) {
					if len(rows) == 0 {
						return
					}
					packGalleryHead(p, title)
					for _, row := range rows {
						row()
					}
				}
				part(i18n.T("路由组", "Route groups"), groups)
				part(i18n.T("服务", "Services"), services)
			})
		})
	})
}

// packGalleryRows are the rows of one kind that words find: the packs not
// imported yet, then what is here already, Bowel's own groups first.
func (u *UI) packGalleryRows(p *pal, idx *pack.Index, kind pack.Kind, words []string) []func() {
	var rows, here []func()
	if kind == pack.KindGroup {
		for _, sh := range routes.Shipped() {
			// By the name the user gave it, too.
			if sh.Grouped && hasWords(words, append(sh.Terms(), stockOf(u.settingsNow(), sh).Name)...) {
				here = append(here, func() { u.packShippedRow(p, sh, words) })
			}
		}
	}
	for _, e := range idx.Packs {
		if e.Kind != kind || !hasWords(words, e.Terms()...) {
			continue
		}
		row := func() { u.packGalleryRow(p, e) }
		if _, _, ok := u.galleryInstalled(e.ID); ok {
			here = append(here, row)
		} else {
			rows = append(rows, row)
		}
	}
	return append(rows, here...)
}

// galleryInstalled is App.galleryInstalled, with nothing installed where
// there is no app.
func (u *UI) galleryInstalled(id string) (routes.ServiceConf, string, bool) {
	if u.app == nil {
		return routes.ServiceConf{}, "", false
	}
	return u.app.galleryInstalled(id)
}

// hasWords says whether each of words (searchWords) is in one of texts.
func hasWords(words []string, texts ...string) bool {
	hay := strings.ToLower(strings.Join(texts, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func packGalleryHead(p *pal, title string) {
	ui.Text(title).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.mute), style.Margin(space1, 0, 0, 0))
}

// packShippedRow is route group sh of Bowel's own in the gallery, with 导入
// when the one here differs from it. Of its services it names a few, those
// that words, the search, finds first.
func (u *UI) packShippedRow(p *pal, sh routes.Stock, words []string) {
	st := stockOf(u.settingsNow(), sh)
	var names, others []string
	for _, r := range routes.Build(routes.Plan{}, nil) {
		for _, s := range r.Services {
			if !slices.Contains(sh.Services, s.ID) {
				continue
			}
			own, _ := routes.ShippedAs(s.ID)
			if len(words) > 0 && hasWords(words, own.Terms()...) {
				names = append(names, routes.ServiceTitle(s))
			} else {
				others = append(others, routes.ServiceTitle(s))
			}
		}
	}
	names = append(names, others...)
	ui.Row().Key("pack-shipped-"+sh.ID).Style(style.Gap(space3), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Gap(2), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.Text(st.Name).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
			ui.Text(strings.Join(names[:min(4, len(names))], i18n.T("、", ", "))+map[bool]string{true: i18n.T(" 等", " and more")}[len(names) > 4]).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(p.ink2))
			ui.Text(fmt.Sprintf(i18n.T("Bowel 自带 · %d 个服务", "Comes with Bowel · %d services"), len(names))).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		})
		if st.same() {
			ui.Text(i18n.T("已有", "Here already")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoShrink(true))
			return
		}
		button(p, i18n.T("导入", "Import"), ctlPlain, ctlS).Key("pack-shipped-add-" + sh.ID).
			Label(fmt.Sprintf(i18n.T("导入「%s」", "Import “%s”"), st.Name)).OnClick(func() { u.askPackStock(sh) })
	})
}

// packGalleryRow is gallery entry e: its name and note, what it adds, and
// what can be done with it here.
func (u *UI) packGalleryRow(p *pal, e pack.Entry) {
	lang := i18n.Lang()
	_, have, installed := u.galleryInstalled(e.ID)
	newer := installed && pack.Newer(e.Version, have)
	var tooNew error
	if u.app != nil {
		tooNew = u.app.packCatalog().Installable(e)
	}
	ui.Row().Key("pack-gallery-"+e.ID).Style(style.Gap(space3), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Gap(2), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.Text(e.Name(lang)).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink))
			if n := e.Note(lang); n != "" {
				ui.Text(n).Style(style.FontSize(textMeta), style.LineHeight(leadText), style.TextColor(p.ink2))
			}
			ui.Text(packEntryLine(e)).Style(style.FontSize(textMeta), style.TextColor(p.mute))
		})
		switch {
		case newer:
			ui.Text(fmt.Sprintf(i18n.T("已导入 %s，会自动更新到 %s", "%s imported; updates to %s by itself"), have, e.Version)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoShrink(true))
		case installed:
			ui.Text(i18n.T("已导入", "Imported")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoShrink(true))
		case tooNew != nil:
			ui.Text(fmt.Sprintf(i18n.T("需要 Bowel %s", "Needs Bowel %s"), e.MinApp)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoShrink(true))
		default:
			button(p, i18n.T("导入", "Import"), ctlPlain, ctlS).Key("pack-gallery-add-" + e.ID).
				Label(fmt.Sprintf(i18n.T("导入「%s」", "Import “%s”"), e.Name(lang))).OnClick(func() { u.askPackGallery(e) })
		}
	})
}

// packEntryLine is what a gallery entry adds, in a line.
func packEntryLine(e pack.Entry) string {
	var parts []string
	if e.Kind == pack.KindGroup {
		parts = append(parts, fmt.Sprintf(i18n.T("分组包 · %d 个服务", "Group pack · %d services"), e.Services))
	}
	if e.Sites > 0 {
		parts = append(parts, fmt.Sprintf(i18n.T("网站 %d 个", "%d sites"), e.Sites))
	}
	if e.Apps > 0 {
		parts = append(parts, fmt.Sprintf(i18n.T("应用 %d 个", "%d apps"), e.Apps))
	}
	if len(e.Hosts) > 0 {
		parts = append(parts, fmt.Sprintf(i18n.T("规则集来自 %s", "rule sets from %s"), strings.Join(e.Hosts, i18n.T("、", ", "))))
	}
	if e.Author != "" {
		parts = append(parts, fmt.Sprintf(i18n.T("作者 %s", "by %s"), e.Author))
	}
	return strings.Join(parts, " · ")
}
