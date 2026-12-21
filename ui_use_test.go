package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// useChosen reports whether label is the one chosen in the question of how
// a config is used.
func useChosen(tt *ui.Tester, label string) bool {
	n, ok := tt.AccessByRole(ui.RoleRadio, label)
	return ok && n.Checked
}

// The phone asks the same question, all of it within the screen.
func TestPhoneProviderUse(t *testing.T) {
	u, tt := phoneFixture(t)
	u.editSnap(func(s *Snapshot) {
		s.Providers[0].Routing = ProviderRouting{Groups: 12, Rules: 8123, InUse: true, Below: true}
	})
	u.page.Set("providers")
	u.provUseOpen(u.snap.Peek().Providers[0].ID, false)
	phoneSettle(tt)
	tt.Advance(time.Second)
	shot(t, tt, "phone-provider-use")
	if !useChosen(tt, "合并") {
		t.Errorf("what is so isn't chosen: %q", tt.Texts())
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	if u.prov.useOpen.Peek() {
		t.Error("still open")
	}
}

// Each answer is what the settings then say, and choosing what is so
// already changes nothing.
func TestProviderUseSets(t *testing.T) {
	a, id, _ := importedApp(t)
	u := fixtureUI()
	u.app = a
	for _, c := range []struct {
		mode        useMode
		over, below string
	}{{useMerge, "", id}, {useOver, id, ""}, {useNodes, "", ""}, {useNodes, "", ""}} {
		now := a.settings.Get()
		u.editSnap(func(s *Snapshot) {
			in := routingSource(now) == id
			s.Providers = []ProviderView{{ID: id, Name: "Sub", Enabled: true, Routing: ProviderRouting{Groups: 2, Rules: 3, InUse: in, Below: in && now.ImportedRouting == ""}}}
		})
		u.provUse(id, c.mode)
		ok := false
		for range 100 {
			if s := a.settings.Get(); s.ImportedRouting == c.over && s.Routing.Below == c.below {
				ok = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !ok {
			s := a.settings.Get()
			t.Errorf("%s: over %q, below %q", c.mode, s.ImportedRouting, s.Routing.Below)
		}
	}
}

// On a TV's 管理提供商 it is answered with the remote: what is so has the focus, the
// arrows go through the answers and OK chooses.
func TestTVProviderUse(t *testing.T) {
	u, tt := tvFullFixture(t, "providers", func(u *UI) {
		u.editSnap(func(s *Snapshot) {
			s.Providers[0].Routing = ProviderRouting{Groups: 12, Rules: 8123, InUse: true, Below: true}
		})
	})
	u.provUseOpen(u.snap.Peek().Providers[0].ID, false)
	tt.Frame()
	tt.Advance(time.Second)
	for range 6 {
		if tt.Focused("覆盖") {
			break
		}
		tt.Key(0, ui.KeyDown)
		tt.Advance(300 * time.Millisecond)
	}
	if !tt.Focused("覆盖") {
		t.Fatal("the arrows don't reach 覆盖")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	shot(t, tt, "tv-provider-use")
	if !useChosen(tt, "覆盖") {
		t.Error("OK doesn't choose it")
	}
	for range 6 {
		if tt.Focused("确定") || tt.Focused("取消") {
			return
		}
		tt.Key(0, ui.KeyDown)
		tt.Advance(300 * time.Millisecond)
	}
	t.Error("the arrows don't reach the buttons")
}

// Every language has the question in its own words, none cut off.
func TestProviderUseLanguages(t *testing.T) {
	defer i18n.Set("zh")
	for _, lang := range []string{"en", "ja", "zh-Hant"} {
		i18n.Set(lang)
		u, tt := phoneFixture(t)
		u.editSnap(func(s *Snapshot) {
			s.Providers[0].Routing = ProviderRouting{Groups: 12, Rules: 8123}
			s.RuleSets = map[string]RuleSetView{"x": {}}
		})
		u.page.Set("providers")
		u.provUseOpen(u.snap.Peek().Providers[0].ID, true)
		phoneSettle(tt)
		tt.Advance(time.Second)
		shot(t, tt, "phone-provider-use-"+lang)
		if lang != "zh-Hant" && hasTextPart(tt, "保留你的规则") || !useChosen(tt, useMerge.word()) {
			t.Errorf("%s: %q", lang, tt.Texts())
		}
	}
}
