package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func importedFixture(t *testing.T) *UI {
	u := windowFixture(t)
	node := u.snap.Peek().Nodes[0].Name
	u.snap.Update(func(s *Snapshot) {
		s.Imported = &ImportedView{Provider: s.Providers[0].ID, Name: "Full config", Rules: 12, PausedRules: 3, PausedSets: 1, Groups: []GroupView{
			{Name: "Streaming", Kind: "select", Route: "g1", Rules: 9, Now: "Japan", Exit: node, Selectable: true, Members: []MemberView{{Name: "Japan", Group: true, Tested: true, Delay: 88}, {Name: "DIRECT"}}},
			{Name: "Japan", Kind: "url-test", Route: "default", Rules: 3, Now: "JP-01", Exit: node, Members: []MemberView{{Name: "JP-01", Node: node, Tested: true, Delay: 88}, {Name: "JP-02"}}},
			{Name: "Hidden", Kind: "fallback", Now: "JP-02", Exit: "JP-02", Members: []MemberView{{Name: "JP-02"}}},
		}}
	})
	// Under a config's routing the routes are its groups, as the app
	// makes them.
	u.snap.Update(func(s *Snapshot) {
		s.Routes = []RouteView{
			{ID: "g1", Name: "Streaming", Group: "Streaming", Rules: 9, Node: node},
			{ID: "default", Name: "其他流量", Group: "Japan", Rules: 3, Node: node},
		}
	})
	return u
}

func TestImportedPageShowsTheGroups(t *testing.T) {
	u := importedFixture(t)
	u.openRoutes("", "")
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	shot(t, tt, "imported-routes")
	for _, s := range []string{"Full config", "Streaming", "Japan", "手动选择", "改回 Bowel 路由", "DIRECT", "路由组", "Hidden"} {
		if !hasTextPart(tt, s) {
			t.Errorf("page lacks %q: %q", s, tt.Texts())
		}
	}
	if slices.Contains(tt.Texts(), "＋ 新建路由组") || slices.Contains(tt.Texts(), "测试一个地址") {
		t.Errorf("new route groups or testing an address are offered while the config's routing is in use: %q", tt.Texts())
	}
	if hasTextPart(tt, "不会生效") {
		t.Errorf("a config that has nothing unused says something is: %q", tt.Texts())
	}
	// What of the config's own settings is not used is named.
	u.snap.Update(func(s *Snapshot) { s.Imported.Unused = []string{"dns", "tun", "listeners"} })
	tt = ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	shot(t, tt, "imported-routes-unused")
	if !tt.HasText("这份配置里的 dns、tun、listeners 不会生效：DNS、TUN 和本机端口用的是 Bowel 自己的设置。") || !hasTextPart(tt, "新建路由组、改规则和测试一个地址现在不可用") {
		t.Errorf("unused settings: %q", tt.Texts())
	}
	u.snap.Update(func(s *Snapshot) { s.Imported.Unused = nil })
	// A group the core chooses in says so.
	u.openGroup("default")
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "imported-routes-urltest")
	if !hasTextPart(tt, "由内核自己选择") || !hasTextPart(tt, "自动最快") {
		t.Errorf("url-test group: %q", tt.Texts())
	}
	// One only other groups point at opens from the list too.
	if err := tt.Click("Hidden"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("顺序备用 · 没有规则直接指向这里 · 由内核自己选择") {
		t.Errorf("inner group: %q", tt.Texts())
	}
}

func TestProviderOffersItsRouting(t *testing.T) {
	u := windowFixture(t)
	u.snap.Update(func(s *Snapshot) { s.Providers[0].Routing = ProviderRouting{Groups: 2, Rules: 5} })
	u.page.Set("providers")
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	// Not on the page: 更多 opens the question, with what is so chosen.
	if tt.HasText("使用方式…") || hasTextPart(tt, "这份配置带") {
		t.Errorf("the page offers the routing: %q", tt.Texts())
	}
	openMenu(t, tt, "更多")
	shot(t, tt, "imported-offer")
	u.snap.Update(func(s *Snapshot) { s.RuleSets = map[string]RuleSetView{"x": {}} }) // something of the user's to pause
	if err := tt.ChooseMenuItem("使用方式…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "imported-use")
	for _, s := range []string{"合并", "覆盖", "仅使用节点", "它自带 2 个路由组、5 条规则。"} {
		if !tt.HasText(s) {
			t.Errorf("the question lacks %q: %q", s, tt.Texts())
		}
	}
	if !hasTextPart(tt, "你的规则和规则集停用，不会删除") {
		t.Errorf("what 覆盖 pauses isn't said: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	u.snap.Update(func(s *Snapshot) { s.Providers[0].Routing = ProviderRouting{Problem: "「r」指向本地文件"} })
	tt = ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	if !tt.HasText("带路由组，但不能使用：「r」指向本地文件") {
		t.Errorf("no reason: %q", tt.Texts())
	}
	// A proxy-provider that is a local file can be given one from the row,
	// besides the add bar's own button; a local file can be read again.
	files := func() (n int) {
		for _, s := range tt.Texts() {
			if s == "选择文件…" {
				n++
			}
		}
		return n
	}
	before := files()
	u.snap.Update(func(s *Snapshot) {
		s.Providers[0].Routing = ProviderRouting{Problem: "「nodes」指向本地文件", NeedsFile: "nodes"}
	})
	u.snap.Update(func(s *Snapshot) { s.Providers[2].Kind = "file" })
	tt = ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	shot(t, tt, "imported-needs-file")
	if files() != before+1 {
		t.Errorf("no file to choose: %q", tt.Texts())
	}
	u.prov.open.Set(u.snap.Peek().Providers[2].ID)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("重新读取") {
		t.Errorf("a local file can't be read again: %q", tt.Texts())
	}
}

// A config that brings a routing is asked about when it is added, and 合并
// is what is suggested, unless another's is in use. 取消 changes nothing.
func TestProviderAsksAboutItsRoutingWhenAdded(t *testing.T) {
	u := windowFixture(t)
	u.snap.Update(func(s *Snapshot) { s.Providers[0].Routing = ProviderRouting{Groups: 2, Rules: 5} })
	u.page.Set("providers")
	u.provAdded(u.snap.Peek().Providers[0])
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	shot(t, tt, "imported-ask")
	if !u.prov.useOpen.Peek() || !hasTextPart(tt, "怎么使用「") || !useChosen(tt, "合并") {
		t.Errorf("not asked, or 合并 isn't chosen: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.prov.useOpen.Peek() {
		t.Error("取消 leaves it open")
	}
	// Another provider's is in use: adding one doesn't suggest ending that.
	u.snap.Update(func(s *Snapshot) { s.Below = &ImportedView{Provider: s.Providers[1].ID, Name: "Other"} })
	u.provUseOpen(u.snap.Peek().Providers[0].ID, true)
	tt.Frame()
	tt.Advance(time.Second)
	if !useChosen(tt, "仅使用节点") || hasTextPart(tt, "现在用着「Other」") {
		t.Errorf("with another in use: %q", tt.Texts())
	}
	if err := tt.Click("合并"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	shot(t, tt, "imported-use-other")
	if !useChosen(tt, "合并") || !hasTextPart(tt, "现在用着「Other」") {
		t.Errorf("merging doesn't say what it replaces: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	// Nodes alone, a config that can't be used, one already in use: no question.
	for _, r := range []ProviderRouting{{}, {Problem: "x"}, {Groups: 2, Rules: 5, InUse: true}} {
		pv := u.snap.Peek().Providers[0]
		pv.Routing = r
		if u.provAdded(pv); u.prov.useOpen.Peek() {
			t.Errorf("%+v is asked about", r)
		}
	}
}

// The page of a config in use offers to copy its DNS into the settings, and
// says what that replaces before it does.
func TestImportedPageOffersItsDNS(t *testing.T) {
	u := importedFixture(t)
	u.openRoutes("", "")
	u.snap.Update(func(s *Snapshot) { s.Imported.Unused = []string{"dns", "hosts"} })
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	if tt.HasText("把其中的 DNS 填入设置…") {
		t.Errorf("offered with nothing to copy: %q", tt.Texts())
	}
	u.snap.Update(func(s *Snapshot) { s.Imported.DNSFill = []string{"nameserver", "nameserver-policy", "hosts"} })
	u.snap.Update(func(s *Snapshot) { s.Imported.DNSSkipped = []string{"nameserver-policy: rule-set:mine"} })
	tt = ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	shot(t, tt, "imported-dns-offer")
	if !tt.HasText("把其中的 DNS 填入设置…") || tt.HasText("确认填入") {
		t.Errorf("no offer: %q", tt.Texts())
	}
	if err := tt.Click("把其中的 DNS 填入设置…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	shot(t, tt, "imported-dns-confirm")
	for _, s := range []string{"将用这份配置的 nameserver、nameserver-policy、hosts 替换「设置 › DNS」里对应的几项，其余不动；DNS 模式、监听和劫持仍按 Bowel 的。之后订阅更新不会再改它们。", "有 1 项填不进去，会跳过：nameserver-policy: rule-set:mine", "确认填入", "取消"} {
		if !tt.HasText(s) {
			t.Errorf("confirm lacks %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.HasText("确认填入") || !tt.HasText("把其中的 DNS 填入设置…") {
		t.Errorf("after 取消: %q", tt.Texts())
	}
}

// A node that dials through a name the routing in use lacks can't connect:
// the row says how many and through what, and what to do when its config's
// routing would bring the name; the node is marked in the row's list.
func TestProviderSaysWhatItsNodesDialThrough(t *testing.T) {
	u := windowFixture(t)
	id := u.snap.Peek().Providers[0].ID
	marked := 0
	for i := range u.snap.Peek().Nodes {
		if u.snap.Peek().Nodes[i].Provider == id && marked < 2 {
			u.snap.Update(func(s *Snapshot) { s.Nodes[i].MissingDialer = "入口" })
			marked++
		}
	}
	u.page.Set("providers")
	u.prov.open.Set(id)
	u.snap.Update(func(s *Snapshot) { s.Providers[0].Routing = ProviderRouting{Groups: 2, Rules: 5} })
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	shot(t, tt, "imported-dialer-offer")
	if !tt.HasText("2 个节点要经这份配置里的「入口」连接，只有使用这份配置的路由时才能连上") || !tt.HasText("经 入口") {
		t.Errorf("no line for an unused routing: %q", tt.Texts())
	}
	// A list of nodes has no routing to offer, and one in use that lacks
	// the name is not helped by using it.
	for _, r := range []ProviderRouting{{}, {Groups: 2, Rules: 5, InUse: true}} {
		u.snap.Update(func(s *Snapshot) { s.Providers[0].Routing = r })
		tt = ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
		tt.Advance(time.Second)
		if !tt.HasText("2 个节点要经「入口」连接，现在的路由里没有这个名字，所以连不上") {
			t.Errorf("%+v: no line: %q", r, tt.Texts())
		}
	}
	shot(t, tt, "imported-dialer")
	for i := range u.snap.Peek().Nodes {
		u.snap.Update(func(s *Snapshot) { s.Nodes[i].MissingDialer = "" })
	}
	tt = ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
	if tt.HasText("经 入口") {
		t.Errorf("a line with nothing missing: %q", tt.Texts())
	}
}

// A config can list one node twice in a group: each row is its own, so a
// click on the first goes to the first, not the last.
func TestImportedGroupListsANodeTwice(t *testing.T) {
	u := importedFixture(t)
	g := &u.snap.Peek().Imported.Groups[0]
	g.Members = append(g.Members, MemberView{Name: "JP-01"}, MemberView{Name: "JP-02"}, MemberView{Name: "JP-01"})
	u.openRoutes("", "")
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(time.Second)
}

// A group's test URL is over its members, 默认 until it has one, and is
// changed in a dialog of its own; an inner group has it too.
func TestImportedGroupTestURLRow(t *testing.T) {
	u := importedFixture(t)
	u.openRoutes("", "")
	u.openGroup("g1")
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{})
	tt.Advance(2 * time.Second)
	shot(t, tt, "imported-test-url")
	if !tt.HasText("测速地址") || !tt.HasText("默认") || !tt.HasText("修改…") {
		t.Fatalf("no test URL: %q", tt.Texts())
	}
	u.snap.Update(func(s *Snapshot) {
		im := *s.Imported
		im.Groups = slices.Clone(im.Groups)
		im.Groups[0].TestURL = "http://10.0.0.2/"
		s.Imported = &im
	})
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("http://10.0.0.2/") {
		t.Errorf("the group's URL isn't shown: %q", tt.Texts())
	}
	if err := tt.Click("修改…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "imported-test-url-dialog")
	if !tt.HasText("Streaming 的测速地址") || !tt.HasText("恢复默认") || u.routes.urlNew.Peek() != "http://10.0.0.2/" || hasTextPart(tt, "内核在这个组里选节点") {
		t.Errorf("the dialog: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if u.routes.urlOpen.Peek() {
		t.Error("Esc left the dialog open")
	}
	u.openGroup("g:Hidden")
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("修改…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	shot(t, tt, "imported-test-url-fallback")
	if !tt.HasText("Hidden 的测速地址") || tt.HasText("恢复默认") || !hasTextPart(tt, "内核在这个组里选节点") {
		t.Errorf("a fallback group's dialog: %q", tt.Texts())
	}
}
