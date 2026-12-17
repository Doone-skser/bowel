package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// restoreDay is when the tests' groups were deleted, at noon here so that
// the day shown is the same in every zone.
var restoreDay = time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)

// deletedMedia puts in u's snapshot 流媒体 deleted on restoreDay, as on a
// computer before a backup brought it here: on a node that is still listed
// and in order after one that is gone, locked, blocking QUIC, its 我添加的
// rule handed to 其他流量. It returns the node still listed.
func deletedMedia(t *testing.T, u *UI) string {
	t.Helper()
	was := routes.Now
	routes.Now = func() time.Time { return restoreDay }
	t.Cleanup(func() { routes.Now = was })
	var live string
	u.editSnap(func(s *Snapshot) {
		live = s.Nodes[0].Name
		s.Settings = settings.Defaults.Clone()
		s.Settings.Rules = append(s.Settings.Rules, routes.UserRule{Kind: routes.KindDomain, Value: "mine.example.test", Route: "media"})
		p := &s.Settings.Routing
		p.ChangePolicy("media", func(q *routes.Policy) {
			*q = routes.Policy{Mode: routes.ModeOrder, Order: []string{"gone::p9", live}, BlockQUIC: true}
		})
		p.SetLocked("media", true)
		if !p.DeleteGroup(s.Settings.Rules, "media", routes.Default) {
			t.Fatal("流媒体 not deleted")
		}
	})
	return live
}

// restoredMedia checks that 流媒体 came back with its settings, the gone
// node left out, and where its 我添加的 rule is.
func restoredMedia(t *testing.T, u *UI, live, ruleIn string) {
	t.Helper()
	s := u.shownSettings()
	if !slices.Contains(s.Routing.GroupOrder(), "media") {
		t.Fatalf("流媒体 not restored: %q", s.Routing.GroupOrder())
	}
	q := s.Routing.Policy("media")
	if q.Mode != routes.ModeOrder || !slices.Equal(q.Order, []string{live}) || !q.BlockQUIC || !s.Routing.Locked("media") {
		t.Errorf("流媒体 came back as %+v, locked %v", q, s.Routing.Locked("media"))
	}
	i := slices.IndexFunc(s.Rules, func(r routes.UserRule) bool { return r.Value == "mine.example.test" })
	if i < 0 || s.Rules[i].Route != ruleIn {
		t.Errorf("my rule is in %+v, want %s", s.Rules, ruleIn)
	}
	if len(s.Routing.Removed) != 0 {
		t.Errorf("the record stayed: %+v", s.Routing.Removed)
	}
}

// TestRestoreGroupsMenuSays: the desktop's 恢复内置分组 says for each group
// when it was deleted, and offers it again with the rules moved away when
// it was; either brings back its strategy, lock and 拦下 QUIC.
func TestRestoreGroupsMenuSays(t *testing.T) {
	for _, moveBack := range []bool{false, true} {
		u := windowFixture(t)
		live := deletedMedia(t, u)
		u.openRoutes("ai", "")
		tt := ui.NewTester(u.view, 1060, 760)
		tt.Advance(time.Second)
		openMenu(t, tt, "恢复内置分组")
		want := []string{"恢复「流媒体」", "恢复「流媒体」并移回 1 条规则"}
		if got := tt.Menu(); !slices.Equal(got, want) {
			t.Fatalf("menu %q, want %q", got, want)
		}
		items := tt.SystemMenu().Items
		if sub := items[0].Subtitle; !strings.Contains(sub, "2026-12-01 删除") {
			t.Errorf("first item says %q", sub)
		}
		if sub := items[1].Subtitle; !strings.Contains(sub, "其他流量") {
			t.Errorf("second item says %q", sub)
		}
		if err := tt.ChooseMenuItem(want[map[bool]int{false: 0, true: 1}[moveBack]]); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		in := routes.Default
		if moveBack {
			in = "media"
		}
		restoredMedia(t, u, live, in)
		if u.cellSub().Peek() != "media" {
			t.Errorf("restored group not opened: sub=%q", u.cellSub().Peek())
		}
		if tt.HasText("恢复内置分组") {
			t.Error("恢复内置分组 still shown")
		}
		noUntracked(t, tt)
	}
}

// TestRestoreGroupsPhone: a phone can't delete groups, but a plan that a
// backup brought with a deleted one shows 恢复分组 at the bottom of the
// list; its sheet brings the group back with its settings and opens it.
// Nothing shows with every group there, or with an imported config's
// routing.
func TestRestoreGroupsPhone(t *testing.T) {
	u, tt := phoneFixture(t)
	u.phoneExpand("routes")
	phoneSettle(tt)
	if tt.HasText("恢复分组") {
		t.Fatal("恢复分组 shown with every group there")
	}
	live := deletedMedia(t, u)
	phoneSettle(tt)
	if err := tt.Click("恢复分组"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	phoneSettle(tt)
	if !tt.HasText("2026-12-01 删除，节点策略和设置一起恢复") {
		t.Errorf("the sheet doesn't say when: %q", tt.Texts())
	}
	if err := tt.Click("恢复「流媒体」"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	phoneSettle(tt)
	restoredMedia(t, u, live, routes.Default)
	if u.home.sub.Peek() != "media" {
		t.Errorf("流媒体 not opened: sub=%q", u.home.sub.Peek())
	}
	noUntracked(t, tt)

	u2, tt2 := phoneFixture(t)
	deletedMedia(t, u2)
	u2.editSnap(func(s *Snapshot) { s.Imported = &ImportedView{Provider: "p1", Name: "SubConfig"} })
	u2.phoneExpand("routes")
	phoneSettle(tt2)
	if tt2.HasText("恢复分组") {
		t.Error("恢复分组 shown with an imported config's routing")
	}
}

// TestTVRestoreGroups: the TV's 主页 shows 恢复分组 under the groups when
// a backup brought a deleted one; OK lists it in the panel, and OK there
// brings it back with its settings, the rules handed on moved back too
// when that is the line chosen.
func TestTVRestoreGroups(t *testing.T) {
	asTV(t)
	u := fixtureUI()
	u.page.Set("home")
	tt := ui.NewTester(u.view, 960, 540)
	tt.Advance(time.Second)
	if tt.HasText("恢复分组") {
		t.Fatal("恢复分组 shown with every group there")
	}
	live := deletedMedia(t, u)
	tt.Advance(time.Second)
	if !tt.HasText("删除的内置分组：流媒体") {
		t.Fatalf("no 恢复分组 under the groups: %q", tt.Texts())
	}
	if err := tt.Click("恢复分组"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	ch := u.tvs().choice.Peek()
	if ch == nil || len(ch.labels) != 2 || !strings.HasPrefix(ch.labels[1], "恢复「流媒体」并移回 1 条规则") {
		t.Fatalf("the panel lists %+v", ch)
	}
	if err := tt.Click(ch.labels[1]); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Advance(400 * time.Millisecond)
	restoredMedia(t, u, live, "media")
	if u.tvs().choice.Peek() != nil {
		t.Error("the panel stayed open")
	}
	if tt.HasText("恢复分组") {
		t.Error("恢复分组 still shown")
	}
}
