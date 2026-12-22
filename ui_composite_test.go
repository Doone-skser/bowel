package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/geo"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/provider"
)

// compositeFixture is the providers page with a composite node: a home
// line reached through the fastest of 服务商 A.
func compositeFixture(t *testing.T) *UI {
	u := providersUIFixture(t)
	compositeSnap(u)
	return u
}

// compositeSnap adds the composite node to u's snapshot.
func compositeSnap(u *UI) {
	u.editSnap(func(s *Snapshot) {
		s.Providers = append(s.Providers, ProviderView{ID: "c1", Name: "家宽", Kind: "composite", Enabled: true, Nodes: 1,
			Chain: &ChainView{Landing: "家宽", LandingKind: "ss", EntryFrom: "a", EntryName: "服务商 A"}})
		for i := range s.Nodes {
			if s.Nodes[i].Provider == "a" {
				s.Nodes[i].UDP = false // the first of 服务商 A carries no UDP
				break
			}
		}
		s.Nodes = append(s.Nodes, NodeView{Name: "家宽" + "‹c1", Display: "家宽", Provider: "c1", Type: "Shadowsocks", UDP: true,
			Delay: 182, Tested: true, Composite: true, Entry: "香港 03 IPLC", History: []int{}})
	})
}

// compositeParts is the button that makes a composite node and its dialog,
// over the snapshot with one.
func compositeParts(t *testing.T, w, h float32, more func(u *UI)) (*UI, *ui.Tester) {
	t.Helper()
	u := snapUI()
	provFixture(u)
	compositeSnap(u)
	if more != nil {
		more(u)
	}
	return u, provPartsOf(u, w, h, func(u *UI, p *pal) {
		u.provChainBtn(p, barCtl(palette()))
		u.provChainDialog(p)
	})
}

// A composite node's row says what it is made of and the entry it goes
// out through now; open, it has no ping and no 移除, and changes its
// segments in the dialog.
func TestCompositeRow(t *testing.T) {
	u := compositeFixture(t)
	tt := ui.NewTesterWith(u.view, 1060, 900, ui.TesterOptions{})
	tt.Advance(time.Second)
	if !tt.HasText("创建复合节点…") || !tt.HasText("家宽") {
		t.Errorf("list lacks the composite node: %q", tt.Texts())
	}
	if err := tt.Click("家宽"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	for _, s := range []string{"复合节点 · 入口 服务商 A · 自动最快 → 落地 家宽", "当前入口", "香港 03 IPLC"} {
		if !tt.HasText(s) {
			t.Errorf("head lacks %q: %q", s, tt.Texts())
		}
	}
	shot(t, tt, "providers-composite")
	if !tt.HasText("修改入口和落地") || !tt.HasText("182 ms") {
		t.Errorf("open row: %q", tt.Texts())
	}
	if err := tt.Click("修改入口和落地"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	f := &u.prov.chain
	if !f.open.Peek() || f.id != "c1" || f.entryFrom.Peek() != "a" || f.entry.Peek() != "" || !f.hadLink {
		t.Fatalf("form: open=%v id=%q entryFrom=%q entry=%q hadLink=%v", f.open.Peek(), f.id, f.entryFrom.Peek(), f.entry.Peek(), f.hadLink)
	}
	for _, s := range []string{"修改复合节点", "粘贴一条节点链接", "服务商 A", "自动选最快的节点（推荐）", "保存"} {
		if !tt.HasText(s) {
			t.Errorf("dialog lacks %q: %q", s, tt.Texts())
		}
	}
	shot(t, tt, "providers-composite-edit")
}

// Changing a composite node whose landing is a link it keeps (the field
// left empty) still says how a hysteria2 landing's entry is picked.
func TestCompositeEditKeepsLinkKind(t *testing.T) {
	u, tt := compositeParts(t, 1060, 900, nil)
	ps := u.snap.Peek().Providers
	pv := ps[len(ps)-1]
	ch := *pv.Chain
	ch.LandingKind = "hysteria2"
	pv.Chain = &ch
	u.provChainOpen(&pv)
	tt.Frame()
	tt.Advance(time.Second)
	if u.prov.chain.link.Peek() != "" || !tt.HasText("hysteria2 落地只走 UDP：只在支持 UDP 的节点里选最快的") {
		t.Errorf("no UDP note for the link it keeps: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// A new composite node starts from a link pasted in and the fastest of
// the first subscription; a landing that goes by UDP alone says how its
// entry is picked, and a fixed entry without UDP warns.
func TestCompositeDialog(t *testing.T) {
	u, tt := compositeParts(t, 1060, 760, nil)
	if err := tt.Click("创建复合节点…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	f := &u.prov.chain
	if !f.open.Peek() || f.id != "" || f.from.Peek() != "" || f.entryFrom.Peek() != "a" || f.entry.Peek() != "" {
		t.Fatalf("form: open=%v id=%q from=%q entryFrom=%q entry=%q", f.open.Peek(), f.id, f.from.Peek(), f.entryFrom.Peek(), f.entry.Peek())
	}
	if !tt.HasText("新建复合节点") || !tt.HasText("创建") {
		t.Errorf("dialog: %q", tt.Texts())
	}
	f.link.Set("hysteria2://pw@5.6.7.8:443#vps")
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("hysteria2 落地只走 UDP：只在支持 UDP 的节点里选最快的") {
		t.Errorf("no UDP note: %q", tt.Texts())
	}
	shot(t, tt, "providers-composite-new")
	for _, n := range u.snap.Peek().Nodes {
		if n.Provider == "a" && !n.UDP {
			f.entry.Set(display(n.Name))
			break
		}
	}
	if f.entry.Peek() == "" {
		t.Skip("the fixture has no entry without UDP")
	}
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("这个入口不支持 UDP，而 hysteria2 落地只走 UDP：这样什么都连不上") {
		t.Errorf("no warning: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// The app gives the core a composite node made in Provider, entry group and
// all: the node is there with its dialer, the entry holds the entry's
// nodes, and the views say what it is. Deleting its entry's provider leaves
// it out of the config and says why, rather than breaking the config.
func TestCompositeInCore(t *testing.T) {
	a, _ := routingApp(t, nil)
	air, err := a.addProvider(context.Background(), "proxies:\n  - {name: HK, type: socks5, server: 127.0.0.1, port: 1, udp: true}\n  - {name: JP, type: socks5, server: 127.0.0.1, port: 2}\n")
	if err != nil {
		t.Fatal(err)
	}
	v, err := a.addComposite(provider.Chain{EntryFrom: air.ID}, "hysteria2://pw@127.0.0.1:3#家宽")
	if err != nil {
		t.Fatal(err)
	}
	node := "家宽" + core.NodeSep + v.ID
	if got := providerNode(t, a, v.ID, node); got.DialerProxy != core.EntryGroup(v.ID) {
		t.Errorf("the node = %+v", got)
	}
	if got := coreProxies(t, a)[core.EntryGroup(v.ID)].All; !slices.Equal(got, []string{"HK" + core.NodeSep + air.ID}) {
		t.Errorf("the entry holds %v: a hysteria2 landing takes only entries that carry UDP", got)
	}
	if v.Chain == nil || v.Chain.EntryName == "" || v.Error != "" || v.Chain.LandingKind != "hysteria2" {
		t.Errorf("view = %+v %+v", v, v.Chain)
	}
	if err := a.editComposite(v.ID, provider.Chain{EntryFrom: air.ID, Entry: "JP"}, ""); err != nil {
		t.Fatal(err)
	}
	if got := coreProxies(t, a)[core.EntryGroup(v.ID)].All; !slices.Equal(got, []string{"JP" + core.NodeSep + air.ID}) {
		t.Errorf("a fixed entry holds %v", got)
	}
	if got := mustProvider(t, a, v.ID).Chain; got.Landing != "家宽" {
		t.Errorf("the link did not stay: %+v", got)
	}
	if err := a.deleteProvider(air.ID); err != nil {
		t.Fatal(err)
	}
	if _, there := coreProxies(t, a)[core.EntryGroup(v.ID)]; there {
		t.Error("a composite node without its entry is still in the config")
	}
	if got := a.providerView(mustProvider(t, a, v.ID)).Error; !strings.Contains(got, "入口") {
		t.Errorf("problem = %q", got)
	}
}

// providerNode is node as the core lists it among provider id's.
func providerNode(t *testing.T, a *App, id, node string) mihomo.Proxy {
	t.Helper()
	var pp map[string]mihomo.ProxyProvider
	if err := a.coreCall(5*time.Second, func(ctx context.Context, c *mihomo.Client) (err error) {
		pp, err = c.ProxyProviders(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, p := range pp["p-"+id].Proxies {
		if p.Name == node {
			return p
		}
	}
	t.Fatalf("no %q in p-%s: %+v", node, id, pp["p-"+id].Proxies)
	return mihomo.Proxy{}
}

// entryPick opens the entry's picker in the open composite dialog.
func entryPick(t *testing.T, u *UI, tt *ui.Tester) {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleButton, i18n.T("入口节点", "Entry node")+", "+entryWordNow(u))
	if !ok {
		t.Fatalf("no entry button: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: a.Bounds.X + 20, Y: a.Bounds.Y + a.Bounds.H/2})
	tt.Advance(time.Second)
	if !u.prov.chain.picking.Peek() {
		t.Fatal("the picker did not open")
	}
}

// entryWordNow is what the entry's button says for a provider's fastest.
func entryWordNow(u *UI) string {
	f := &u.prov.chain
	name := provByID(u.snap.Peek().Providers, f.entryFrom.Peek()).Name
	if f.entry.Peek() == "" {
		return name + " · " + entryAutoWord()
	}
	return name + " · " + f.entry.Peek()
}

// entrySnap has two providers with nodes in each state a test leaves one.
func entrySnap(u *UI) {
	u.editSnap(func(s *Snapshot) {
		s.Nodes = nil
		add := func(from, name string, n NodeView) {
			n.Name, n.Display, n.Provider, n.Type = name+core.NodeSep+from, name, from, "Shadowsocks"
			cc := map[string]string{"a": "JP", "b": "KR"}[from]
			if pl, ok := geo.Country(cc); ok {
				n.Where = Located{Place: &Place{City: pl.City, Country: pl.Country, Flag: pl.Flag}, Source: "name"}
			}
			if n.History == nil {
				n.History = []int{}
			}
			s.Nodes = append(s.Nodes, n)
		}
		add("a", "东京 01", NodeView{UDP: true, Tested: true, Delay: 88, Ping: 40, History: []int{90, 88}})
		add("a", "东京 02 封锁", NodeView{UDP: true, Tested: true, History: []int{0, 0}})
		add("a", "东京 03 新", NodeView{UDP: true})
		add("b", "首尔 01", NodeView{UDP: true, Tested: true, Delay: 52, Ping: 30, History: []int{60, 52}})
		add("b", "首尔 02", NodeView{Tested: true, Delay: 31, Ping: 20, History: []int{31}})
	})
}

// The picker lists every provider's nodes together, the fastest first and
// the untested last and in words, and a press on a node of any provider
// makes it the entry.
func TestCompositeEntryPicker(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := snapUI()
		provFixture(u)
		entrySnap(u)
		tt := ui.NewTesterWith(func() { u.provChainDialog(palette()) }, 1060, 760, ui.TesterOptions{Dark: dark})
		suffix := map[bool]string{true: "-dark"}[dark]
		u.provChainOpen(nil)
		tt.Advance(time.Second)
		shot(t, tt, "composite-entry-form"+suffix)
		entryPick(t, u, tt)
		shot(t, tt, "composite-entry-pick"+suffix)
		for _, w := range []string{"服务商 A", "服务商 B", "88 ms", "31 ms", "超时", "未测速", "· 不支持 UDP", "5 / 5 个节点"} {
			if !tt.HasText(w) {
				t.Errorf("picker lacks %q: %q", w, tt.Texts())
			}
		}
		last := float32(0)
		for _, n := range []string{"首尔 02", "首尔 01", "东京 01", "东京 02 封锁", "东京 03 新"} {
			r, ok := tt.Find(n)
			if !ok || r.Y <= last {
				t.Errorf("%s at %v (found %v), want it below %v", n, r.Y, ok, last)
			}
			last = r.Y
		}
		if err := tt.Click("首尔 01"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		f := &u.prov.chain
		if f.picking.Peek() || !f.open.Peek() || f.entryFrom.Peek() != "b" || f.entry.Peek() != "首尔 01" {
			t.Fatalf("picking=%v open=%v entry=%q of %q", f.picking.Peek(), f.open.Peek(), f.entry.Peek(), f.entryFrom.Peek())
		}
		if !tt.HasText("服务商 B · 首尔 01") || !tt.HasText("52 ms") {
			t.Errorf("the form lacks the entry chosen: %q", tt.Texts())
		}
		shot(t, tt, "composite-entry-chosen"+suffix)
		// Back to the fastest, of the other provider.
		entryPick(t, u, tt)
		a, ok := tt.AccessByRole(ui.RoleButton, "服务商 A · "+entryAutoWord())
		if !ok {
			t.Fatal("no fastest of 服务商 A")
		}
		tt.ClickAt(ui.Point{X: a.Bounds.X + 40, Y: a.Bounds.Y + a.Bounds.H/2})
		tt.Advance(time.Second)
		if f.entryFrom.Peek() != "a" || f.entry.Peek() != "" {
			t.Errorf("entry=%q of %q, want the fastest of a", f.entry.Peek(), f.entryFrom.Peek())
		}
		noUntracked(t, tt)
	}
}

// Escape empties the search, then leaves the picker, then the dialog.
func TestCompositeEntrySearch(t *testing.T) {
	u, tt := compositeParts(t, 1060, 760, entrySnap)
	u.provChainOpen(nil)
	tt.Advance(time.Second)
	entryPick(t, u, tt)
	tt.Type("服务商 b")
	tt.Advance(time.Second)
	if tt.HasText("东京 01") || !tt.HasText("首尔 01") || !tt.HasText("2 / 5 个节点") {
		t.Errorf("searched a provider: %q", tt.Texts())
	}
	f := &u.prov.chain
	escape(tt)
	if !f.picking.Peek() || !tt.HasText("东京 01") {
		t.Errorf("first Escape: picking=%v %q", f.picking.Peek(), tt.Texts())
	}
	if err := tt.Click("全部地区"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(regionMenuLabel("KR")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.HasText("东京 01") || !tt.HasText("首尔 01") || !tt.HasText("2 / 5 个节点") {
		t.Errorf("one region: %q", tt.Texts())
	}
	escape(tt)
	if f.picking.Peek() || !f.open.Peek() {
		t.Errorf("second Escape: picking=%v open=%v", f.picking.Peek(), f.open.Peek())
	}
	noUntracked(t, tt)
}

// What the rows are: the fastest of each provider, counted without the
// nodes a UDP landing can't enter by, and what the filters leave.
func TestCompositeEntryRows(t *testing.T) {
	u := snapUI()
	provFixture(u)
	entrySnap(u)
	u.editSnap(func(s *Snapshot) {
		s.Nodes = append(s.Nodes, NodeView{Name: "关掉的", Display: "关掉的", Provider: "d"}, NodeView{Name: "配置的", Display: "配置的", Provider: "a", FromConfig: true})
	})
	auto := func(udp bool, from string) pickRow {
		l, _ := u.entryRows(u.snap.Peek(), entryFilter{from: from}, entryChosen{}, udp, false)
		return l.rows[0]
	}
	if r := auto(false, "b"); r.kind != "auto" || r.place != 2 || r.n.Delay != 31 {
		t.Errorf("fastest of b = %+v", r)
	}
	if r := auto(true, "b"); r.place != 1 || r.n.Delay != 52 {
		t.Errorf("fastest of b for a UDP landing = %+v", r)
	}
	l, total := u.entryRows(u.snap.Peek(), entryFilter{sortBy: "source"}, entryChosen{"a", "东京 03 新"}, false, false)
	if total != 5 || len(l.shown) != 5 || l.shown[0] != "东京 01"+core.NodeSep+"a" {
		t.Errorf("total %d, shown %q: a provider that is off and nodes of a config's own can't be an entry", total, l.shown)
	}
	for _, r := range l.rows {
		if r.picked != (r.n.Display == "东京 03 新") {
			t.Errorf("picked %v: %+v", r.picked, r)
		}
	}
}

// An entry whose node or provider is gone opens at the fastest, and one
// that is there opens as it was saved.
func TestCompositeEntryOpensAsSaved(t *testing.T) {
	u := snapUI()
	provFixture(u)
	entrySnap(u)
	f := &u.prov.chain
	for _, c := range []struct{ from, entry, wantFrom, want string }{
		{"b", "首尔 01", "b", "首尔 01"},
		{"b", "", "b", ""},
		{"b", "没有了", "b", ""},
		{"没有了", "首尔 01", "a", ""},
	} {
		u.provChainOpen(&ProviderView{ID: "c1", Chain: &ChainView{EntryFrom: c.from, Entry: c.entry}})
		if f.entryFrom.Peek() != c.wantFrom || f.entry.Peek() != c.want {
			t.Errorf("%q of %q opened as %q of %q", c.entry, c.from, f.entry.Peek(), f.entryFrom.Peek())
		}
	}
}

// Hundreds of nodes of many providers: only the rows in sight are made,
// the picker opens on the entry there is, a search finds the last, and it
// all fits the smallest window and a phone.
func TestCompositeEntryManyNodes(t *testing.T) {
	many := func(u *UI) {
		u.editSnap(func(s *Snapshot) {
			s.Nodes = nil
			for p := range 8 {
				id := fmt.Sprintf("many%d", p)
				s.Providers = append(s.Providers, ProviderView{ID: id, Name: fmt.Sprintf("机场 %d", p+1), Kind: "subscription", Enabled: true, Nodes: 100})
				for i := 1; i <= 100; i++ {
					name := fmt.Sprintf("东京 · 家宽 · %d-%03d · AnyTLS", p+1, i)
					s.Nodes = append(s.Nodes, NodeView{Name: name, Display: name, Provider: id, Type: "AnyTLS", UDP: i%5 > 0, Tested: i%3 > 0, Delay: i % 7 * 90, History: []int{}, Where: Located{Source: "name"}})
				}
			}
		})
	}
	for _, c := range []struct {
		name string
		w, h float32
		lang string
	}{{"desk", 960, 660, "zh"}, {"desk-en", 960, 660, "en"}, {"phone", 375, 667, "zh"}, {"phone-en", 320, 568, "en"}} {
		t.Run(c.name, func(t *testing.T) {
			was := i18n.Lang()
			i18n.Set(c.lang)
			t.Cleanup(func() { i18n.Set(was) })
			u, tt := compositeParts(t, c.w, c.h, many)
			u.provChainOpen(&ProviderView{ID: "c1", Chain: &ChainView{EntryFrom: "many6", Entry: "东京 · 家宽 · 7-050 · AnyTLS"}})
			tt.Advance(time.Second)
			entryPick(t, u, tt)
			shot(t, tt, "composite-entry-many-"+c.name)
			if !tt.HasText("东京 · 家宽 · 7-050 · AnyTLS") {
				t.Errorf("not opened on the entry: %q", tt.Texts())
			}
			if n := len(tt.Texts()); n > 400 {
				t.Errorf("%d texts made: the list makes rows out of sight", n)
			}
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleDialog && (a.Bounds.X < 0 || a.Bounds.Y < 0 || a.Bounds.X+a.Bounds.W > c.w || a.Bounds.Y+a.Bounds.H > c.h) {
					t.Errorf("the dialog %+v is out of the window", a.Bounds)
				}
			}
			q, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("搜索节点或提供商", "Search nodes or providers"))
			if !ok {
				t.Fatal("no search")
			}
			tt.ClickAt(ui.Point{X: q.Bounds.X + 10, Y: q.Bounds.Y + q.Bounds.H/2})
			tt.Type("8-100")
			tt.Advance(time.Second)
			shot(t, tt, "composite-entry-found-"+c.name)
			if err := tt.Click("东京 · 家宽 · 8-100 · AnyTLS"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if f := &u.prov.chain; f.entryFrom.Peek() != "many7" || f.entry.Peek() != "东京 · 家宽 · 8-100 · AnyTLS" {
				t.Errorf("entry = %q of %q", f.entry.Peek(), f.entryFrom.Peek())
			}
			noUntracked(t, tt)
		})
	}
	// Eight providers' fastest would push the nodes out of sight.
	u := snapUI()
	many(u)
	kinds := func(all bool) (autos, more int) {
		l, _ := u.entryRows(u.snap.Peek(), entryFilter{allAutos: all}, entryChosen{from: "many6"}, false, false)
		for _, r := range l.rows {
			switch r.kind {
			case "auto":
				autos++
			case "autos":
				more = r.place
			}
		}
		return autos, more
	}
	if a, m := kinds(false); a != entryAutos+1 || m != 4 {
		t.Errorf("%d fastest and %d more, want the first %d and the one chosen", a, m, entryAutos)
	}
	if a, m := kinds(true); a != 8 || m != 0 {
		t.Errorf("all: %d fastest and %d more", a, m)
	}
}

// A phone's rows say whose node each is, how it did and what it lacks.
func TestCompositeEntryPhone(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := snapUI()
		provFixture(u)
		entrySnap(u)
		tt := ui.NewTesterWith(func() { u.provChainDialog(palette()) }, 375, 740, ui.TesterOptions{Dark: dark})
		u.provChainOpen(nil)
		tt.Advance(time.Second)
		entryPick(t, u, tt)
		shot(t, tt, "composite-entry-phone"+map[bool]string{true: "-dark"}[dark])
		for _, w := range []string{"服务商 B", "31 ms", "超时", "未测速", "· 不支持 UDP"} {
			if !hasTextPart(tt, w) {
				t.Errorf("picker lacks %q: %q", w, tt.Texts())
			}
		}
		if tt.Focused("搜索节点或提供商") {
			t.Error("the search has the focus: a phone's keyboard would cover the nodes")
		}
		noUntracked(t, tt)
	}
}

// 测速 in the picker tests the nodes listed, of any provider, and no other:
// one it did not test stays untested, not failed.
func TestCompositeEntryTestsListed(t *testing.T) {
	a, _ := routingApp(t, nil)
	var ids []string
	for _, port := range []int{1, 2} {
		v, err := a.addProvider(context.Background(), fmt.Sprintf("proxies:\n  - {name: N%d, type: socks5, server: 127.0.0.1, port: %d}\n  - {name: M%d, type: socks5, server: 127.0.0.1, port: %d}\n", port, port, port, port))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	list := []string{"N1" + core.NodeSep + ids[0], "N2" + core.NodeSep + ids[1]}
	if err := a.testEntries(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	seen := 0
	snap := a.snapshot()
	for _, n := range snap.Nodes {
		if slices.Contains(list, n.Name) {
			seen++
			if n = n.On("default"); !n.Tested || n.Delay != 0 {
				t.Errorf("%s: tested %v, %d ms, want a failure", n.Name, n.Tested, n.Delay)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d of the nodes tested are in the snapshot", seen)
	}
	if slices.Contains(snap.Pending, entryTestKey) {
		t.Error("the test is still pending")
	}
}
