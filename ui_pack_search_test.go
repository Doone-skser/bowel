package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// searchUI is u with the import's first step open on the gallery in packs/.
func searchUI(t *testing.T, u *UI) *UI {
	t.Helper()
	idx := galleryIndex(t)
	u.pack.index = func(context.Context, bool) (*pack.Index, error) { return idx, nil }
	u.openPackImport("dev")
	return u
}

// typeIn focuses the field named label, as a click does, and types s a key
// at a time.
func typeIn(t *testing.T, tt *ui.Tester, label, s string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Name != label || a.Bounds.W == 0 {
			continue
		}
		tt.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
		tt.Frame()
		for _, r := range s {
			tt.Type(string(r))
			tt.Frame()
		}
		return
	}
	t.Fatalf("no field %q in %q", label, tt.Texts())
}

// The search leaves the packs whose names, notes, tags or id have every word
// typed, in any language, and Bowel's groups by their services' names too. It
// keeps the focus and the dialog its size, whatever it finds.
func TestPackGallerySearch(t *testing.T) {
	names := []string{"香港银行", "美国的银行", "Notion", "Slack", "AI 服务", "流媒体", "开发", "直连"}
	for _, c := range []struct {
		typed string
		want  []string
	}{
		{"bank", []string{"香港银行", "美国的银行"}},
		{"银行", []string{"香港银行", "美国的银行"}},
		{"香港の銀行", []string{"香港银行"}},
		{"BANK hk", []string{"香港银行"}}, // the id; capitals don't matter
		{"finance", []string{"香港银行", "美国的银行"}},
		{"オクトパス", []string{"香港银行"}}, // a note
		{"chat", []string{"Slack"}},
		{"abema", []string{"流媒体"}},
		{"hugging face", []string{"AI 服务"}},
	} {
		u := searchUI(t, snapUI())
		tt := dialogParts(u.packDialog)
		tt.Advance(time.Second)
		before := tt.Texts()
		for _, n := range names {
			if !slices.Contains(before, n) {
				t.Fatalf("no %q before the search: %q", n, before)
			}
		}
		was, _ := tt.Find("导入服务包")
		typeIn(t, tt, "搜索服务包", c.typed)
		got := tt.Texts()
		for _, n := range names {
			if slices.Contains(got, n) != slices.Contains(c.want, n) {
				t.Errorf("%q: %q listed: %v", c.typed, n, slices.Contains(got, n))
			}
		}
		if now, _ := tt.Find("导入服务包"); now != was {
			t.Errorf("%q moved the dialog: %+v, then %+v", c.typed, was, now)
		}
		if on, _ := tt.TextInputActive(); !on || u.pack.query.Peek() != c.typed {
			t.Errorf("%q typed, %q in the field, focused %v", c.typed, u.pack.query.Peek(), on)
		}
		noUntracked(t, tt)
	}
}

// With nothing found it says so, and Escape clears the search, not the
// dialog; opened again, the dialog starts with no search.
func TestPackGallerySearchNone(t *testing.T) {
	u := searchUI(t, snapUI())
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	typeIn(t, tt, "搜索服务包", "zzzz")
	if !hasTextPart(tt, "没有相符的服务包") || hasTextPart(tt, "路由组") || hasTextPart(tt, "Notion") {
		t.Fatalf("%q", tt.Texts())
	}
	shot(t, tt, "pack-search-none")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !u.pack.open.Peek() || !hasTextPart(tt, "Notion") {
		t.Fatalf("open %v: %q", u.pack.open.Peek(), tt.Texts())
	}
	typeIn(t, tt, "搜索服务包", "zzzz")
	u.closePack()
	u.openPackImport("dev")
	tt.Advance(time.Second)
	if !hasTextPart(tt, "Notion") {
		t.Errorf("the last search is still on: %q", tt.Texts())
	}
}

// What isn't here yet comes before what is: Bowel's own groups are after the
// group packs. A service the search found is named first of its group's.
func TestPackGalleryOrder(t *testing.T) {
	u := searchUI(t, snapUI())
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	all := strings.Join(tt.Texts(), "\n")
	if bank, ai := strings.Index(all, "香港银行"), strings.Index(all, "AI 服务"); bank < 0 || ai < bank {
		t.Errorf("AI 服务 before 香港银行: %q", tt.Texts())
	}
	typeIn(t, tt, "搜索服务包", "abema")
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "AbemaTV、") }) {
		t.Errorf("AbemaTV isn't named first: %q", tt.Texts())
	}
}

// A group of Bowel's is found by the name the user gave it, and still by its own.
func TestPackGallerySearchRenamed(t *testing.T) {
	u := snapUI()
	u.changeRouting(func(s *settings.Settings) { s.Routing.RenameGroup("ai", "机器人") }, nil)
	searchUI(t, u)
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	for _, q := range []string{"机器人", "AI 服务"} {
		u.pack.query.Set(q)
		tt.Frame()
		if !slices.Contains(tt.Texts(), "机器人") || slices.Contains(tt.Texts(), "Notion") {
			t.Errorf("%s: %q", q, tt.Texts())
		}
	}
}

// Bowel's services are found in every language, whichever the interface is in.
func TestShippedTerms(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	i18n.Set("en")
	st, _ := routes.ShippedAs("direct")
	for _, w := range []string{"direct", "直连", "直連", "国内网站", "mainland"} {
		if !hasWords([]string{w}, st.Terms()...) {
			t.Errorf("no %q in %q", w, st.Terms())
		}
	}
}

// The first step stays in the window, its buttons and the search above all, in
// every layout: the window, a phone, a tablet both ways, a TV, and what a
// phone's keyboard leaves.
func TestPackGalleryFits(t *testing.T) {
	for _, c := range []struct {
		name       string
		w, h       float32
		tablet, tv bool
		large      bool
		keys       float32 // how much of the window the keyboard covers
	}{
		{name: "window", w: 1060, h: 760},
		{name: "phone", w: 390, h: 800},
		{name: "phone-small", w: 360, h: 640},
		{name: "phone-large", w: 390, h: 800, large: true},
		{name: "phone-keys", w: 390, h: 800, keys: 320},
		{name: "phone-side", w: 800, h: 390, tablet: true},
		{name: "tablet", w: 1180, h: 820, tablet: true},
		{name: "tablet-upright", w: 820, h: 1180, tablet: true},
		{name: "tv", w: 960, h: 540, tv: true, tablet: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.tablet {
				onTablet(t)
			}
			if c.tv {
				asTV(t)
			}
			u := fixtureUI()
			u.editSnap(func(s *Snapshot) { s.Settings.LargeText = c.large })
			tt := ui.NewTester(u.view, c.w, c.h)
			phoneSettle(tt)
			searchUI(t, u)
			phoneSettle(tt)
			shot(t, tt, "pack-search-"+c.name)
			if c.keys > 0 {
				tt.SetInsets(32, 0, c.keys, 0)
				phoneSettle(tt)
			}
			typeIn(t, tt, "搜索服务包", "银行")
			phoneSettle(tt)
			shot(t, tt, "pack-search-"+c.name+"-bank")
			if !hasTextPart(tt, "香港银行") || slices.Contains(tt.Texts(), "Notion") {
				t.Errorf("%q", tt.Texts())
			}
			for _, w := range []string{"导入服务包", "服务包库", "下一步", "取消"} {
				r, ok := tt.Find(w)
				if !ok || r.Y < 0 || r.Y+r.H > c.h-c.keys || r.X < 0 || r.X+r.W > c.w {
					t.Errorf("%q at %+v is out of the window", w, r)
				}
			}
		})
	}
}
