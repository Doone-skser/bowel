package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// quicTitle is 拦下 QUIC's name, as the switch is labelled.
const quicTitle = "拦下 QUIC"

func quicShown(tt *ui.Tester) bool {
	_, ok := tt.AccessByRole(ui.RoleSwitch, quicTitle)
	return ok
}

// TestRouteQUICOption: a group that goes by a node has 拦下 QUIC under
// its strategy, with what it does said beside it; turning it saves it.
// Going direct hides it and keeps it, as following a default route that
// goes direct does; 直连 has none, nor does a config's own routing.
func TestRouteQUICOption(t *testing.T) {
	u := routesFixture(t)
	u.selectGroup("ai")
	u.cellTab().Set("") // the group's strategy
	tt := ui.NewTester(u.view, 1060, 1100)
	defer tt.Close()
	tt.Advance(time.Second)
	if !quicShown(tt) || !hasTextPart(tt, "改用 TCP 走节点") {
		t.Fatalf("no 拦下 QUIC on a group that goes by a node: %q", tt.Texts())
	}
	if sw := turn(t, tt, quicTitle); !sw.Checked || !u.shownSettings().Routing.Policy("ai").BlockQUIC {
		t.Fatalf("turned on: switch %v, saved %+v", sw.Checked, u.shownSettings().Routing.Policy("ai"))
	}
	tt.Advance(time.Second)
	shot(t, tt, "routes-quic")

	pickPolicy(t, tt, "直接连接")
	if quicShown(tt) || !u.shownSettings().Routing.Policy("ai").BlockQUIC {
		t.Errorf("going direct: shown %v, kept %v", quicShown(tt), u.shownSettings().Routing.Policy("ai").BlockQUIC)
	}
	pickPolicy(t, tt, "跟随默认")
	if !quicShown(tt) {
		t.Error("following a default route that goes by a node: hidden")
	}
	u.changeRouting(func(st *settings.Settings) {
		st.Routing.ChangePolicy(routes.Default, func(q *routes.Policy) { q.Direct = true })
	}, nil)
	tt.Advance(time.Second)
	if quicShown(tt) {
		t.Error("following a default route that goes direct: shown")
	}

	u.selectGroup("direct")
	tt.Advance(time.Second)
	if quicShown(tt) {
		t.Error("直连 has 拦下 QUIC")
	}
	noUntracked(t, tt)
}

// TestRouteQUICImported: a config's own routing has no 拦下 QUIC: Bowel's
// group options don't apply there.
func TestRouteQUICImported(t *testing.T) {
	u := importedFixture(t)
	u.openRoutes("", "")
	u.selectGroup(u.snap.Peek().Routes[0].ID)
	u.cellTab().Set("")
	tt := ui.NewTester(u.view, 1060, 1100)
	defer tt.Close()
	tt.Advance(time.Second)
	if quicShown(tt) {
		t.Errorf("拦下 QUIC under a config's own routing: %q", tt.Texts())
	}
}

// TestPhoneRouteQUICOption: on a phone the group's page has 拦下 QUIC as
// a row that is the switch.
func TestPhoneRouteQUICOption(t *testing.T) {
	u, tt := phoneFixture(t)
	u.page.Set("settings")
	u.routesPhoneOpen("ai")
	u.cellTab().Set("")
	phoneSettle(tt)
	if !quicShown(tt) {
		t.Fatalf("no 拦下 QUIC on the group's page: %q", tt.Texts())
	}
	if sw := turn(t, tt, quicTitle); !sw.Checked || !u.shownSettings().Routing.Policy("ai").BlockQUIC {
		t.Fatalf("turned on: switch %v, saved %+v", sw.Checked, u.shownSettings().Routing.Policy("ai"))
	}
	phoneSettle(tt)
	shot(t, tt, "phone-group-quic")
	noUntracked(t, tt)
}
