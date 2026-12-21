package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// belowFixture is fixtureUI with a provider's routing under the user's one
// rule (routes.Plan.Below).
func belowFixture() *UI {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		s.Mode = "rule"
		s.Settings.Routing.Below = s.Providers[0].ID
		s.Settings.Rules = []routes.UserRule{{Kind: routes.KindSuffix, Value: "mine.example", Route: "ai"}}
		a, b := s.Nodes[0].Name, s.Nodes[1].Name
		s.Below = &ImportedView{Provider: s.Providers[0].ID, Name: "机场 A", Rules: 8123, Groups: []GroupView{
			{Name: "节点选择", Kind: "Selector", Now: b, Exit: b, Selectable: true, Route: routes.Default, Members: []MemberView{{Name: a}, {Name: b}}},
			{Name: "Netflix", Kind: "URLTest", Now: b, Exit: b, Members: []MemberView{{Name: b}}}}}
		for i := range s.Routes {
			if s.Routes[i].ID == routes.Default {
				s.Routes[i].Group, s.Routes[i].Node, s.Routes[i].Direct = "节点选择", b, false
			}
		}
	})
	return u
}

// The routes page shows both sides: the user's groups as ever, and the
// config's, with the default route standing for its rules.
func TestBelowOnRoutesPage(t *testing.T) {
	defer i18n.Set("zh")
	i18n.Set("zh")
	u := belowFixture()
	tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{ReduceMotion: true})
	tt.Advance(time.Second)
	if tt.HasText("策略") {
		t.Error("the board offers a strategy for what the config routes")
	}
	u.openRoutes(routes.Default, "")
	tt.Advance(time.Second)
	for _, want := range []string{"已合并「机场 A」 · 2 个路由组 · 8123 条规则", "来自「机场 A」的路由组", "Netflix", "＋ 新建路由组"} {
		if _, ok := findPart(tt, want); !ok && !tt.HasText(want) {
			t.Errorf("no %q", want)
		}
	}
	shot(t, tt, "below-routes")
	u.openRoutes("ai", "")
	u.cellTab().Set("rules")
	tt.Advance(time.Second)
	if !tt.HasText("我添加的") || !tt.HasText("未启用，这些流量按订阅的规则走") {
		t.Error("the user's rule or the built-in services' state is not shown")
	}
	// The service's own button puts it in use.
	u.routes.svc.Set("openai")
	tt.Advance(time.Second)
	if err := tt.Click("启用"); err != nil {
		t.Fatal(err)
	}
	st := u.shownSettings()
	for _, r := range routes.Build(st.Routing, st.Rules) {
		for _, sv := range r.Services {
			if sv.ID == "openai" && (sv.Aside || sv.Off) || sv.ID == "claude" && !sv.Aside {
				t.Errorf("after turning OpenAI on, %s: aside %v, off %v", sv.ID, sv.Aside, sv.Off)
			}
		}
	}
}
