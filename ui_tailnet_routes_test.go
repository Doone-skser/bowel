package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// shows says whether a text reads s exactly.
func shows(tt *ui.Tester, s string) bool { return slices.Contains(tt.Texts(), s) }

// 接受子网路由 on a phone and a tablet: off by default, the list of subnets
// hidden; on, the list under it, which keeps what is typed as a network
// address (issue 474).
func TestTailnetSubnetsPage(t *testing.T) {
	for _, form := range []struct {
		name  string
		w, h  float32
		setup func(*testing.T)
	}{
		{"phone", phoneW, phoneH, func(*testing.T) {}},
		{"tablet", 1133, 744, asTablet},
		{"tablet-upright", 744, 1133, asTablet},
	} {
		t.Run(form.name, func(t *testing.T) {
			form.setup(t)
			onTailnetPage(t)
			u := fixtureUI()
			u.page.Set("settings")
			u.editSnap(func(s *Snapshot) {
				s.Settings.Tailnet.On = true
				s.Core.State = "running"
			})
			if form.name != "phone" {
				u.set.section.Set("tailnet")
			}
			tt := ui.NewTester(u.view, form.w, form.h)
			if form.name != "phone" {
				tt.SetInsets(40, 0, 16, 0)
			}
			tt.Advance(time.Second)
			if form.name == "phone" {
				u.phonePush("/settings/tailnet")
				tt.Advance(time.Second)
			}
			down := func() {
				for range 12 {
					tt.Scroll(ui.Point{X: form.w / 2, Y: form.h / 2}, 0, 400)
				}
				tt.Advance(time.Second)
			}
			down()
			if !shows(tt, "接受子网路由") {
				t.Fatalf("no switch: %q", tt.Texts())
			}
			if shows(tt, "子网") || u.shownSettings().Tailnet.AcceptRoutes {
				t.Errorf("on by default, or the subnets show while it is off")
			}
			shot(t, tt, "tailnet-routes-"+form.name+"-off")

			if err := tt.Click("接受子网路由"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if !u.shownSettings().Tailnet.AcceptRoutes || !shows(tt, "子网") {
				t.Fatalf("the switch did not show the subnets: %q", tt.Texts())
			}
			// Typed as an address in the network: kept as the network.
			for _, typed := range []string{"192.168.50.7/24", "10.20.0.0/16"} {
				down()
				ok, f := tvField(tt, "子网")
				if !ok {
					t.Fatalf("no field for the subnets: %+v", tt.AccessAll())
				}
				tt.ClickAt(ui.Point{X: f.Bounds.X + f.Bounds.W/2, Y: f.Bounds.Y + f.Bounds.H/2})
				tt.Type(typed)
				tt.Key(0, ui.KeyEnter)
				tt.Advance(time.Second)
			}
			if got := u.shownSettings().Tailnet.Subnets; !slices.Equal(got, []string{"192.168.50.0/24", "10.20.0.0/16"}) {
				t.Errorf("kept %q", got)
			}
			down()
			shot(t, tt, "tailnet-routes-"+form.name+"-on")
			noUntracked(t, tt)
		})
	}
}

// The same on a TV, by the remote: down to the switch, OK turns it on,
// down to 子网, OK opens its panel, and what is entered is kept.
func TestTVTailnetSubnets(t *testing.T) {
	// The page first: asTV keeps the sections as they are without a copy,
	// and adding the page in place behind its back would change what it
	// puts back.
	onTailnetPage(t)
	asTV(t)
	tvRemote.Store(true)
	t.Cleanup(func() { tvRemote.Store(false) })
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) { s.Settings.Tailnet.On = true })
	u.page.Set("settings")
	tt := ui.NewTester(u.view, 960, 540)
	tt.Advance(time.Second)
	s := u.tvs()
	s.full.Set("settings")
	s.setSec.Set("tailnet")
	tt.Frame()
	tt.Advance(time.Second)
	for i := 0; i < 30 && !strings.HasPrefix(tvFocused(tt), "接受子网路由"); i++ {
		tvPress(tt, ui.KeyDown)
	}
	if got := tvFocused(tt); !strings.HasPrefix(got, "接受子网路由") {
		t.Fatalf("down never reached the switch: on %q", got)
	}
	shot(t, tt, "tailnet-routes-tv-off")
	tvPress(tt, ui.KeyEnter)
	tt.Advance(time.Second)
	if !u.shownSettings().Tailnet.AcceptRoutes {
		t.Fatal("OK did not turn it on")
	}
	tvPress(tt, ui.KeyDown)
	if got := tvFocused(tt); !strings.HasPrefix(got, "子网") {
		t.Fatalf("down from the switch: on %q, want 子网", got)
	}
	tvPress(tt, ui.KeyEnter)
	if e := s.edit.Peek(); e == nil || e.key != "tn-subnets" {
		t.Fatalf("OK opened %+v, want the subnets' panel", e)
	}
	tvPress(tt, ui.KeyEnter) // open it for typing
	tt.Type("192.168.50.7/24")
	tvPress(tt, ui.KeyEnter)
	if got := u.shownSettings().Tailnet.Subnets; !slices.Equal(got, []string{"192.168.50.0/24"}) {
		t.Fatalf("entered 192.168.50.7/24, the list is %q", got)
	}
	for i := 0; i < 3 && s.edit.Peek() != nil; i++ {
		tvPress(tt, ui.KeyEscape)
	}
	tt.Advance(time.Second)
	shot(t, tt, "tailnet-routes-tv-on")
}
