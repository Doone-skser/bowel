package main

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
)

// fakeSchemes is a system whose apps are known by id; now has clash://.
type fakeSchemes struct {
	apps   map[string]string // id → name, installed
	now    string
	stays  bool // takes Bowel's word and keeps what it had, as Windows does after a choice in its settings
	sticky bool // a Mac: Bowel keeps what no other app takes
	log    []string
}

const fakeBowel = "bowel"

func (f *fakeSchemes) take(s string) error {
	f.log = append(f.log, "take "+s)
	if !f.stays {
		f.now = fakeBowel
	}
	return nil
}
func (f *fakeSchemes) ours(string) bool                 { return f.now == fakeBowel }
func (f *fakeSchemes) handler(string) (id, name string) { return f.now, f.apps[f.now] }
func (f *fakeSchemes) give(_, id string) error {
	f.log = append(f.log, "give "+id)
	if f.apps[id] == "" {
		return errors.New("gone")
	}
	f.now = id
	return nil
}
func (f *fakeSchemes) drop(s string) error {
	f.log = append(f.log, "drop "+s)
	if f.now != fakeBowel {
		return nil
	}
	if f.sticky {
		for id := range f.apps {
			f.now = id
			return nil
		}
		return errors.ErrUnsupported
	}
	f.now = ""
	return nil
}

func clashApp(t *testing.T, f *fakeSchemes) *App {
	a, _, _ := mcpApp(t)
	if f != nil {
		a.clash.sys = f
	}
	a.readClashLinks()
	return a
}

func TestClashLinksOffAtFirst(t *testing.T) {
	f := &fakeSchemes{apps: map[string]string{"verge": "Clash Verge"}, now: "verge"}
	a := clashApp(t, f)
	a.resumeClashLinks()
	if v := a.clash.view(); v.On() || !v.Can || v.By != "Clash Verge" {
		t.Errorf("at first %+v", v)
	}
	if f.now != "verge" || len(f.log) > 0 {
		t.Errorf("the system was changed unasked: %s, %q", f.now, f.log)
	}
}

func TestClashLinksTakenAndGivenBack(t *testing.T) {
	for _, c := range []struct {
		name  string
		f     fakeSchemes
		gone  bool // what had it is uninstalled meanwhile
		after string
	}{
		{"another app had it", fakeSchemes{apps: map[string]string{"verge": "Clash Verge"}, now: "verge"}, false, "verge"},
		{"nothing had it", fakeSchemes{}, false, ""},
		{"what had it is gone", fakeSchemes{apps: map[string]string{"verge": "Clash Verge"}, now: "verge"}, true, ""},
		{"a Mac with no other app", fakeSchemes{sticky: true}, false, fakeBowel},
		{"a Mac, gone", fakeSchemes{sticky: true, apps: map[string]string{"verge": "Clash Verge"}, now: "verge"}, true, fakeBowel},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &c.f
			a := clashApp(t, f)
			if err := a.setClashLinks(true); err != nil {
				t.Fatal(err)
			}
			if v := a.clash.view(); !v.On() || f.now != fakeBowel {
				t.Fatalf("on: %+v, system has %q", v, f.now)
			}
			// Turned on again while on: what had it first is remembered.
			if err := a.setClashLinks(true); err != nil {
				t.Fatal(err)
			}
			if c.gone {
				delete(f.apps, "verge")
			}
			if err := a.setClashLinks(false); err != nil {
				t.Fatal(err)
			}
			v := a.clash.view()
			if v.On() || v.Asked || f.now != c.after || v.Ours != (c.after == fakeBowel) {
				t.Errorf("off: %+v, system has %q, want %q", v, f.now, c.after)
			}
		})
	}
}

// Another client that takes the links later keeps them, through a restart
// too, and turning the option on again takes them back.
func TestClashLinksLostToAnother(t *testing.T) {
	f := &fakeSchemes{apps: map[string]string{"verge": "Clash Verge", "x": "ClashX"}, now: "verge"}
	a := clashApp(t, f)
	if err := a.setClashLinks(true); err != nil {
		t.Fatal(err)
	}
	f.now, f.log = "x", nil
	a.resumeClashLinks()
	a.readClashLinks()
	v := a.clash.view()
	if v.On() || !v.Asked || v.By != "ClashX" || !strings.Contains(clashLinkDesc(v), "已被 ClashX 接管") {
		t.Errorf("after ClashX took it: %+v %q", v, clashLinkDesc(v))
	}
	if f.now != "x" || len(f.log) > 0 {
		t.Errorf("taken back unasked: %q", f.log)
	}
	if err := a.setClashLinks(true); err != nil || f.now != fakeBowel {
		t.Errorf("turned on again: %v, system has %q", err, f.now)
	}
	if err := a.setClashLinks(false); err != nil || f.now != "x" {
		t.Errorf("given back to %q (%v), want the last that had it", f.now, err)
	}
	// Off while another has it: nothing to give.
	f.log = nil
	if err := a.setClashLinks(false); err != nil || len(f.log) > 0 {
		t.Errorf("off twice: %v %q", err, f.log)
	}
}

func TestClashLinksRefusedBySystem(t *testing.T) {
	f := &fakeSchemes{apps: map[string]string{"verge": "Clash Verge"}, now: "verge", stays: true}
	a := clashApp(t, f)
	if err := a.setClashLinks(true); err == nil || !strings.Contains(err.Error(), "默认应用") {
		t.Errorf("err = %v", err)
	}
	if v := a.clash.view(); v.Asked || v.On() || f.now != "verge" {
		t.Errorf("%+v, system has %q", v, f.now)
	}
}

// Without the real system, as in tests and development builds, the option
// changes nothing and says so.
func TestClashLinksNoSystem(t *testing.T) {
	a := clashApp(t, nil)
	a.resumeClashLinks()
	if err := a.setClashLinks(true); err == nil {
		t.Error("turned on with no system")
	}
	if v := a.clash.view(); v.Can || v.On() {
		t.Errorf("%+v", v)
	}
}

func TestClashRecordBroken(t *testing.T) {
	a := clashApp(t, nil)
	if err := os.WriteFile(a.clashFile(), []byte(`{"on":true,`), 0o600); err != nil {
		t.Fatal(err)
	}
	if a.clashRecord().On {
		t.Error("a broken record turns the option on")
	}
}

// shotDark draws view in the dark, where MOHO_SHOTS asks for pictures.
func shotDark(t *testing.T, view func(), w, h float32, name string) {
	tt := ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: true})
	tt.Advance(time.Second)
	shot(t, tt, name+"-dark")
}

func TestClashLinkDialog(t *testing.T) {
	for name, c := range map[string]struct {
		link  string
		plain bool
	}{
		"clash-link":      {"clash://install-config?url=" + url.QueryEscape("https://sub.example.com/s?token=secret"), false},
		"clash-link-http": {"clash://install-config?name=%E6%9C%BA%E5%9C%BA%20A&url=" + url.QueryEscape("http://sub.example.com/s?token=secret"), true},
	} {
		l, err := provider.ParseClashLink(c.link)
		if err != nil {
			t.Fatal(err)
		}
		u := snapUI()
		u.askLink(l, nil)
		tt := dialogParts(u.linkDialog)
		tt.Advance(time.Second)
		if !hasTextPart(tt, "sub.example.com") || hasTextPart(tt, "secret") {
			t.Errorf("%s: %q", name, tt.Texts())
		}
		if hasTextPart(tt, "没有加密") != c.plain || hasTextPart(tt, "机场 A") != c.plain {
			t.Errorf("%s: %q", name, tt.Texts())
		}
		noUntracked(t, tt)
		shot(t, tt, name)
		shotDark(t, func() { u.linkDialog(palette()) }, 1060, 760, name)
	}
	u := snapUI()
	u.askLink(provider.AddLink{}, errClashOff())
	tt := dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if hasTextPart(tt, "添加订阅") || !hasTextPart(tt, "没有设为接收") {
		t.Errorf("off: %q", tt.Texts())
	}
	shot(t, tt, "clash-link-off")
	shotDark(t, func() { u.linkDialog(palette()) }, 1060, 760, "clash-link-off")
}

func TestClashLinksSetting(t *testing.T) {
	for _, c := range []struct {
		name string
		v    ClashLinksView
		want string
	}{
		{"off", ClashLinksView{Can: true}, "打开后，点它会先问你"},
		{"off-other", ClashLinksView{Can: true, By: "Clash Verge"}, "现在由 Clash Verge 打开"},
		{"off-sole", ClashLinksView{Can: true, Ours: true}, "不会添加任何东西"},
		{"on", ClashLinksView{Can: true, Asked: true, Ours: true}, "确认后才添加"},
		{"lost", ClashLinksView{Can: true, Asked: true, By: "Clash Verge"}, "已被 Clash Verge 接管"},
		{"lost-unnamed", ClashLinksView{Can: true, Asked: true}, "系统现在不再用 Bowel"},
		{"none", ClashLinksView{}, "这个版本不登记链接"},
	} {
		u := snapUI()
		u.set.section.Set("general")
		u.editSnap(func(s *Snapshot) { s.ClashLinks = c.v })
		tt := ui.NewTester(u.settingsView, 760, 760)
		tt.Advance(time.Second)
		if !hasTextPart(tt, c.want) {
			t.Errorf("%s: %q", c.name, tt.Texts())
		}
		sw, ok := tt.AccessByRole(ui.RoleSwitch, "用 Bowel 打开 clash:// 链接")
		if !ok || sw.Disabled != !c.v.Can {
			t.Errorf("%s: switch %v %+v", c.name, ok, sw)
		}
		noUntracked(t, tt)
		shot(t, tt, "clash-setting-"+c.name)
		shotDark(t, u.settingsView, 760, 760, "clash-setting-"+c.name)
	}
}

// Every word of this in the other languages.
func TestClashAndLoonTranslated(t *testing.T) {
	prev := i18n.Lang()
	t.Cleanup(func() { i18n.Set(prev) })
	say := func() []string {
		out := []string{errClashOff().Error()}
		for _, v := range []ClashLinksView{{}, {Can: true}, {Can: true, By: "X"}, {Can: true, Ours: true}, {Can: true, Asked: true}, {Can: true, Asked: true, By: "X"}, {Can: true, Asked: true, Ours: true}} {
			out = append(out, clashLinkDesc(v))
		}
		for _, l := range []string{"on", "off", "flowmodel=x", "proxymode=x", "editconfig", "update", "x", "import?sub=x", "import?plugin=x", "import?iconset=x", "import?geoip=x", "import?parser=x", "import?rules=x&sub=x", "import?rules=", "import?rules=x", "import?rules=ftp://a/b", "import?rules=http://u@a/b", "import?rules=http://a/b", "import?nodelist=ftp://a/b", "import?nodelist=%25zz%zz"} {
			_, err := provider.Detect("loon://" + l)
			out = append(out, err.Error())
		}
		_, err := provider.RuleSetSource("loon://import?nodelist=http://a/b")
		_, err2 := provider.ParseClashLink("clash://x")
		return append(out, err.Error(), err2.Error())
	}
	i18n.Set("zh")
	zh := say()
	for _, l := range []string{"en", "ja", "zh-Hant"} {
		i18n.Set(l)
		for i, s := range say() {
			if s == zh[i] {
				t.Errorf("%s: not translated: %s", l, s)
			}
		}
	}
}

func TestLoonRuleLinkGoesToImport(t *testing.T) {
	u := snapUI()
	link := "loon://import?rules=" + url.QueryEscape("https://rules.example.com/ai.list")
	u.page.Set("providers")
	u.provQRRead(link)
	if u.page.Peek() == "providers" || u.prov.input.Peek() != "" {
		t.Errorf("page %s, add bar %q", u.page.Peek(), u.prov.input.Peek())
	}
	u.openRuleSetImport()
	if got := u.routes.rs.text.Peek(); got != "https://rules.example.com/ai.list" {
		t.Errorf("the import opens with %q", got)
	}
	u.openRuleSetImport()
	if got := u.routes.rs.text.Peek(); got != "" {
		t.Errorf("the next one opens with %q", got)
	}
	// Pasted there, what is wrong with another of Loon's links is said.
	u.checkDraft("loon://import?plugin=x")
	if u.routes.rs.err.Peek() == "" || u.routes.rs.checking.Peek() {
		t.Errorf("a plugin link: %q", u.routes.rs.err.Peek())
	}
}

// A clash:// link is read only while the option is on; a bowel:// one is
// read as ever, and as strictly.
func TestReadLink(t *testing.T) {
	a := clashApp(t, &fakeSchemes{})
	clash := "clash://install-config?url=" + url.QueryEscape("http://sub.example.com/s")
	if l, err := a.readLink(clash); err == nil || err.Error() != errClashOff().Error() || l.URL != "" {
		t.Errorf("off: %+v, %v", l, err)
	}
	if err := a.setClashLinks(true); err != nil {
		t.Fatal(err)
	}
	if l, err := a.readLink(clash); err != nil || !l.Plain || l.Host != "sub.example.com" {
		t.Errorf("on: %+v, %v", l, err)
	}
	for _, in := range []string{"clash://quit", "bowel://add-provider?url=" + url.QueryEscape("http://sub.example.com/s"), "loon://import?nodelist=" + url.QueryEscape("https://sub.example.com/s")} {
		if l, err := a.readLink(in); err == nil {
			t.Errorf("%s: %+v; want it refused", in, l)
		}
	}
	if err := a.setClashLinks(false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.readLink(clash); err == nil {
		t.Error("taken after the option was turned off")
	}
}
