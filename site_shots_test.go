package main

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// TestSiteShots renders the screenshots the README and the website show, at
// 2× for Retina screens, in each of the interface's languages, when BOWEL_SITE_SHOTS names
// a directory:
//
//	BOWEL_SITE_SHOTS=site/shots CGO_ENABLED=0 go test -run SiteShots .
//
// BOWEL_SITE_SHOTS_LANG renders one language alone, and
// BOWEL_SITE_SHOTS_SKINS=0 leaves the skins out.
//
// scripts/site-shots.sh runs it and compresses the PNGs.
func TestSiteShots(t *testing.T) {
	dir := os.Getenv("BOWEL_SITE_SHOTS")
	if dir == "" {
		t.Skip("BOWEL_SITE_SHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(tt *ui.Tester, name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	render := func(view func(), w, h float32, dark bool, settle func(*ui.Tester)) *ui.Tester {
		// A still picture: what blinks holds on.
		tt := ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: dark, ReduceMotion: true})
		tt.SetScale(2)
		tt.Advance(time.Second)
		if settle != nil {
			settle(tt)
		}
		return tt
	}
	defer i18n.Set("zh")
	defer func(f func() string) { mcpCommand = f }(mcpCommand)
	mcpCommand = func() string { return "/Applications/bowel.app/Contents/MacOS/bowel" }
	for _, lang := range i18n.Languages {
		if only := os.Getenv("BOWEL_SITE_SHOTS_LANG"); only != "" && only != lang {
			continue
		}
		i18n.Set(lang)
		for _, dark := range []bool{false, true} {
			sfx := "-" + lang
			if dark {
				sfx += "-dark"
			}

			u := siteUI()
			save(render(u.view, 1060, 760, dark, nil), "home"+sfx)

			// 路由组 at a group: how it leaves, and what it takes.
			for name, tab := range map[string]string{"routes": "", "groups": "rules"} {
				u = siteUI()
				siteGroups(u)
				save(render(u.view, 1060, 760, dark, func(tt *ui.Tester) {
					u.openRoutes("ai", "")
					u.cellTab().Set(tab)
					tt.Frame()
					tt.Advance(2 * time.Second)
				}), name+sfx)
				if got := u.page.Peek(); got != "routes" {
					t.Fatalf("%s: the window is at %q, not 路由组", name, got)
				}
			}

			u = siteUI()
			save(render(u.view, 1060, 760, dark, func(tt *ui.Tester) {
				u.home.x.Set("map")
				tt.Frame()
				tt.Advance(2 * time.Second)
			}), "map"+sfx)

			u = siteUI()
			u.page.Set("activity")
			conns, logs := actFixtureConns(), actFixtureLogs()
			shotWords(&conns)
			shotWords(&logs)
			u.act.apply(conns, logs)
			save(render(u.view, 1060, 760, dark, nil), "activity"+sfx)

			u = siteUI()
			provFixture(u)
			u.editSnap(func(s *Snapshot) { shotWords(&s.Providers) })
			save(render(u.view, 1060, 760, dark, nil), "providers"+sfx)

			u = siteUI()
			save(render(u.panelView, 320, 490, dark, nil), "panel"+sfx)

			for _, sec := range []string{"rules", "mcp"} {
				u = siteUI()
				u.set.section.Set(sec)
				save(render(u.settingsView, 760, 760, dark, nil), "settings-"+sec+sfx)
			}
		}

		if os.Getenv("BOWEL_SITE_SHOTS_SKINS") == "0" {
			continue
		}
		for _, k := range skins {
			dark := k.fixed() == "dark"
			u := siteUI()
			u.editSnap(func(s *Snapshot) { s.Settings = settings.Defaults.Clone(); skinPick(&s.Settings, k.id) })
			save(render(u.view, 1060, 760, dark, nil), "skin-"+k.id+"-"+lang)
		}
	}
}

// siteUI is fixtureUI with its groups, nodes and providers named in the
// interface's language, as the app and a person using it in that language
// would.
func siteUI() *UI {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		for i, r := range s.Routes {
			s.Routes[i].Name = routes.Title(routes.Route{ID: r.ID, Name: r.Name})
			s.Routes[i].Summary = routes.Describe(routes.Route{ID: r.ID, Summary: r.Summary})
		}
		shotWords(s)
	})
	t := u.tick.Peek()
	shotWords(&t)
	u.tick.Set(t)
	return u
}

// siteGroups gives u a group of the user's own, above the built-in ones,
// with an app and sites of theirs in it.
func siteGroups(u *UI) {
	name := i18n.T("工作", "Work")
	if l := map[string]string{"ja": "仕事", "zh-Hant": "工作"}[i18n.Lang()]; l != "" {
		name = l
	}
	u.editSnap(func(s *Snapshot) {
		s.Settings = settings.Defaults.Clone()
		st := &s.Settings
		for _, id := range []string{routes.Default, "work", routes.Reject, "ai", "media", "dev", "direct"} {
			g := routes.GroupConf{ID: id}
			if id == "work" {
				g.Name = name
			}
			st.Routing.Groups = append(st.Routing.Groups, g)
		}
		st.Routing.Services = append(st.Routing.Services, routes.ServiceConf{ID: "corp", Custom: true, Name: "Acme", Group: "work"})
		st.Rules = append(st.Rules,
			routes.UserRule{Kind: routes.KindSuffix, Value: "corp.example", Route: "work", Service: "corp"},
			routes.UserRule{Kind: routes.KindSuffix, Value: "git.corp.example", Route: "work", Service: "corp"})
		s.Routes = slices.Insert(s.Routes, 1, RouteView{ID: "work", Name: name, Rules: 2, Auto: true, Node: s.Nodes[3].Name})
	})
}

// shotWords puts what the fixture says in Chinese in the interface's
// language, in every string under v, which is a pointer. Places keep their
// Chinese names: those are keys the app translates itself.
func shotWords(v any) {
	words := map[string][]string{
		"en": {"其他流量", "Other", "AI 服务", "AI", "流媒体", "Streaming", "开发", "Dev", "直连", "Direct", "默认", "Other",
			"香港", "Hong Kong", "东京", "Tokyo", "新加坡", "Singapore", "洛杉矶", "Los Angeles",
			"朋友分享的专线", "Shared by a friend", "Relay-7 专线", "Relay 7", "服务商", "Provider", "自建", "My own",
			"订阅下载失败：", "Couldn't download the subscription: ", "健康检查超时（连续第 3 次）", "health check timed out (3rd in a row)"},
		"zh-Hant": {"AI 服务", "AI 服務", "流媒体", "串流媒體", "开发", "開發", "直连", "直連", "默认", "預設",
			"东京", "東京", "洛杉矶", "洛杉磯", "朋友分享的专线", "朋友分享的專線", "专线", "專線", "服务商", "供應商",
			"订阅下载失败", "訂閱下載失敗", "健康检查超时（连续第 3 次）", "健康檢查逾時（連續第 3 次）"},
		"ja": {"其他流量", "その他", "AI 服务", "AI", "流媒体", "ストリーミング", "开发", "開発", "直连", "直接接続", "默认", "その他",
			"东京", "東京", "新加坡", "シンガポール", "洛杉矶", "ロサンゼルス", "朋友分享的专线", "友人の共有ノード", "专线", "専用線",
			"服务商", "プロバイダ", "自建", "自前", "订阅下载失败：", "サブスクリプションをダウンロードできません: ", "健康检查超时（连续第 3 次）", "ヘルスチェックがタイムアウト（3 回連続）"},
	}[i18n.Lang()]
	if words == nil {
		return
	}
	rep := strings.NewReplacer(words...)
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() && v.Type() != reflect.TypeFor[*Place]() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.String:
			if v.CanSet() {
				v.SetString(rep.Replace(v.String()))
			}
		}
	}
	walk(reflect.ValueOf(v))
}
