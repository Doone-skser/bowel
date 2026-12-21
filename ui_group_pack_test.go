package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// uiGroupPack is a group pack that shows each thing the confirmation says:
// rule sets, apps, an app many products use, a short keyword, and rules
// taken from a built-in service.
const uiGroupPack = `id: games-voice
names: {zh: 游戏与语音, en: Games and voice}
author: Someone
group:
  names: {zh: 游戏与语音, en: Games and voice}
  policy: {strategy: {region: [JP, HK]}, udp: true, quic: block, lock: true}
services:
  - id: discord
    names: {en: Discord}
    domains: [discord.com, discord.gg, discordapp.com, discordapp.net, openai.com]
    rulesets: [https://lists.example.net/discord.list]
    apps: {windows: [Discord.exe], macos: [{name: Discord.app}], linux: [discord], android: [com.discord]}
  - id: steam
    names: {zh: Steam 商店, en: Steam Store}
    domains: [steampowered.com, "keyword:ste"]
    apps: {windows: [chrome.exe], macos: [{name: Arc.app}], linux: [chrome]}
`

// packLooks makes a tester of dialog in light and dark.
func packLooks(t *testing.T, view func(), w, h float32, name string, check func(tt *ui.Tester)) {
	t.Helper()
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: dark, ReduceMotion: true})
		tt.Advance(time.Second)
		shot(t, tt, name+map[bool]string{false: "-light", true: "-dark"}[dark])
		if !dark {
			check(tt)
		}
	}
}

func wantParts(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	for _, w := range want {
		if !hasTextPart(tt, w) {
			t.Errorf("no %q in %q", w, tt.Texts())
		}
	}
}

// The confirmation of a group pack lists the group, each service with its
// sites, rule sets and apps, what is taken over, and the exit settings,
// which can be changed; 取消 imports nothing.
func TestGroupPackAsk(t *testing.T) {
	u, got := packUI(t, uiGroupPack)
	u.askPack("https://packs.example.com/games.yaml")
	view := func() { u.packDialog(palette()) }
	packLooks(t, view, 1060, 760, "group-pack-ask", func(tt *ui.Tester) {
		wantParts(t, tt, "导入分组包「游戏与语音」", "packs.example.com", "新建分组", "服务 · 2",
			"Discord", "discord.com、discord.gg、discordapp.com 等 5 个网站", "规则集 1 个（lists.example.net）", "Discord.exe", "com.discord",
			"Steam 商店", "steampowered.com、keyword:ste", "承载很多产品的流量", "关键词 ste 很短",
			"现在在「AI 服务 / OpenAI」里，导入后归这里",
			"自动选最快的，限定在 JP、HK", "出口锁定", "拦下 QUIC", "只用能走 UDP 的节点")
		if hasTextPart(tt, "放进") {
			t.Error("a group pack asks which group it goes in")
		}
		noUntracked(t, tt)
	})
	tt := ui.NewTester(view, 390, 800)
	tt.Advance(time.Second)
	shot(t, tt, "group-pack-ask-phone")
	tt = dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if err := tt.Click("拦下 QUIC，网页退回 TCP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	c := <-got
	if c.Group != "" || c.Restore != nil || c.Lock == nil || !*c.Lock || c.QUIC == nil || *c.QUIC || c.Policy == nil || !slices.Equal(c.Policy.Regions, []string{"JP", "HK"}) {
		t.Errorf("choice %+v", c)
	}

	u, got = packUI(t, uiGroupPack)
	before := u.settingsNow()
	u.askPack("https://packs.example.com/games.yaml")
	tt = dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.pack.open.Peek() || len(got) != 0 || len(u.settingsNow().Routing.Groups) != len(before.Routing.Groups) {
		t.Error("取消 left something behind")
	}
}

// A group's name that is taken is numbered, and the panel says so before
// anything is imported; imported routing pauses the pack, which it says too.
func TestGroupPackNameTaken(t *testing.T) {
	u, _ := packUI(t, uiGroupPack)
	u.editSnap(func(s *Snapshot) {
		s.Settings.Routing.AddGroup(nil, "游戏与语音")
		s.Imported = &ImportedView{Provider: "p1", Name: "SubConfig"}
	})
	f := fetchedPack(t, "https://packs.example.com/games.yaml", uiGroupPack)
	if title := u.packGroupTitle(packSumOf(f, u.builtNow(), nil), nil); title == "游戏与语音" || !strings.HasPrefix(title, "游戏与语音") {
		t.Errorf("title %q", title)
	}
	u.askPack("https://packs.example.com/games.yaml")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	wantParts(t, tt, "分组包会装上，但暂停")
}

// groupPackUI is a window with group pack games imported: Discord in its
// group, Steam moved to 开发, an app and a service of an update waiting.
// remove deletes the pack again, locked on a node that is gone.
func groupPackUI(t *testing.T, remove bool) (*UI, string) {
	t.Helper()
	oldPacks, oldInfo := routes.Packs, routes.PackInfo
	t.Cleanup(func() { routes.Packs, routes.PackInfo = oldPacks, oldInfo })
	routes.Packs = func(key string) (routes.PackDef, bool) {
		d, ok := map[string]routes.PackDef{
			"games/discord": {Name: "Discord", Sites: []string{"DOMAIN-SUFFIX,discord.com", "DOMAIN-SUFFIX,openai.com"}, Pending: []string{"DiscordPTB.app"}},
			"games/steam":   {Name: "Steam 商店", Sites: []string{"DOMAIN-SUFFIX,steampowered.com"}},
		}[key]
		return d, ok
	}
	const src = "https://packs.example.com/games.yaml"
	routes.PackInfo = func(id string) (routes.PackAbout, bool) {
		return routes.PackAbout{Name: "游戏与语音", Source: src}, id == "games"
	}
	u := fixtureUI()
	var gid string
	u.editSnap(func(s *Snapshot) {
		s.Settings = settings.Defaults.Clone()
		p := &s.Settings.Routing
		gid = p.AddGroupPack(nil, "games", "游戏与语音", []routes.PackService{{ID: "discord", Name: "Discord"}, {ID: "steam", Name: "Steam 商店"}})
		p.MoveService(nil, "games/steam", "dev")
		p.ChangePolicy(gid, func(q *routes.Policy) { q.Regions, q.BlockQUIC, q.Nodes = []string{"JP"}, true, []string{"gone::p9"} })
		s.Settings.Rules = append(s.Settings.Rules, routes.UserRule{Kind: routes.KindSuffix, Value: "mine.example", Route: gid})
		v := s.Routes[0]
		v.ID, v.Name = gid, "游戏与语音"
		s.Routes = append(slices.Clone(s.Routes), v)
		s.Packs = map[string]PackView{"games": {Name: "游戏与语音", Source: src, UpdatedAt: time.Now().Add(-time.Hour), Pending: []string{"DiscordPTB.app"},
			Waiting: []PackWaiting{{ID: "epic", Name: "Epic", Sites: 4, Sets: 1, Apps: []string{"Epic Games Launcher.app"}}}}}
		if remove {
			s.Settings.Rules, _ = p.RemoveGroupPack(s.Settings.Rules, "games")
			s.Packs, s.Routes = nil, s.Routes[:len(s.Routes)-1]
		}
	})
	return u, gid
}

// The group's page says where the pack is from and offers 更新, with each
// service an update added waiting for 同意; its services say whose they
// are, on a computer, a phone and a tablet.
func TestGroupPackPage(t *testing.T) {
	u, gid := groupPackUI(t, false)
	u.openRoutes(gid, "")
	u.cellTab().Set("rules")
	check := func(tt *ui.Tester) {
		wantParts(t, tt, "packs.example.com/games.yaml", "更新加了服务：Epic", "网站 4 个 · 规则集 1 个 · 应用：Epic Games Launcher.app", "同意", "更新加了 1 个应用")
		noUntracked(t, tt)
	}
	packLooks(t, u.view, 1060, 760, "group-pack-page", check)

	u, gid = groupPackUI(t, false)
	u.openRoutes("dev", "games/steam")
	packLooks(t, u.view, 1060, 760, "group-pack-service", func(tt *ui.Tester) {
		wantParts(t, tt, "分组包「游戏与语音」", "Steam 商店")
		if hasTextPart(tt, "更新加了服务") {
			t.Error("a service's page asks what its group's page asks")
		}
		items := menuItems(t, tt, "服务更多")
		if !slices.Contains(items, "删除分组包「游戏与语音」") || slices.ContainsFunc(items, func(s string) bool { return strings.HasPrefix(s, "删除服务") }) {
			t.Errorf("menu %q", items)
		}
	})
}

func TestGroupPackPagePhone(t *testing.T) {
	for name, size := range map[string][2]float32{"phone": {390, 800}, "tablet": {820, 1180}} {
		u, gid := groupPackUI(t, false)
		tt := ui.NewTester(u.view, size[0], size[1])
		tt.SetInsets(32, 0, 16, 0)
		phoneSettle(tt)
		if name == "phone" {
			u.page.Set("settings")
			u.routesPhoneOpen(gid)
		} else {
			u.openRoutes(gid, "")
		}
		u.cellTab().Set("rules")
		phoneSettle(tt)
		shot(t, tt, "group-pack-"+name)
		wantParts(t, tt, "更新加了服务：Epic", "同意", "Discord")
		noUntracked(t, tt)
	}
}

// 删除分组 on a pack's group takes the whole pack unless the user unticks
// it; then its services are handed on and the pack stays.
func TestGroupPackDelete(t *testing.T) {
	for _, keep := range []bool{false, true} {
		u, gid := groupPackUI(t, false)
		u.openRoutes(gid, "")
		tt := ui.NewTester(u.view, 1060, 760)
		tt.Advance(time.Second)
		if err := chooseMore(tt, "删除分组「游戏与语音」"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Advance(time.Second)
		shot(t, tt, "group-pack-delete")
		const tick = "连同分组包一起删除（2 个服务，其中 1 个在别的分组里）"
		wantParts(t, tt, tick, "删除后 90 天内可以恢复", "连同我加的 1 条规则一起删除", "还给它们")
		if keep {
			if err := tt.Click(tick); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			wantParts(t, tt, "包里的服务留下")
		}
		if err := tt.Click("删除"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		s := u.settingsNow()
		if slices.Contains(s.Routing.GroupOrder(), gid) || s.Routing.HasPack("games") != keep || s.Routing.Uninstalled(gid) == keep {
			t.Errorf("keep %v: groups %v, has the pack %v", keep, s.Routing.GroupOrder(), s.Routing.HasPack("games"))
		}
		if g := serviceGroup(s, "games/discord"); keep && g != routes.Default {
			t.Errorf("Discord is in %q", g)
		}
		noUntracked(t, tt)
	}
}

// A group deleted with its pack comes back through the confirmation, with
// the exit it had or the pack's; one whose pack is there comes back at once.
func TestGroupPackRestore(t *testing.T) {
	for _, keep := range []bool{true, false} {
		u, gid := groupPackUI(t, true)
		got := make(chan packChoice, 1)
		u.pack.again = func(_ context.Context, rec routes.RemovedGroup) (*pack.Fetched, error) {
			return fetchedPack(t, rec.Source, uiGroupPack), nil
		}
		u.pack.imp = func(_ context.Context, _ *pack.Fetched, c packChoice) (string, error) { got <- c; return gid, nil }
		cs := restoreChoices(u.settingsNow())
		i := slices.IndexFunc(cs, func(c restoreChoice) bool { return c.id == gid && c.moveBack })
		if i < 1 || !strings.Contains(cs[i-1].sub, "和分组包一起删除") {
			t.Fatalf("choices %+v", cs)
		}
		if u.restoreGroup(cs[i]) {
			t.Fatal("restored without asking")
		}
		view := func() { u.packDialog(palette()) }
		name := "group-pack-restore"
		if !keep {
			name = "" // looked at once
		}
		if name != "" {
			packLooks(t, view, 1060, 760, name, func(tt *ui.Tester) {
				wantParts(t, tt, "恢复路由组「游戏与语音」", "用删除前的设置：", "JP", "拦下 QUIC", "其中 1 个节点已经没有了", "删除时移走的 1 条规则一起移回来")
				noUntracked(t, tt)
			})
		}
		tt := dialogParts(u.packDialog)
		tt.Advance(time.Second)
		if !keep {
			a, ok := tt.AccessByRole(ui.RoleCheckBox, "用删除前的设置："+u.recordedExit(mustDeleted(t, u, gid).Group))
			if !ok {
				t.Fatalf("no checkbox in %q", tt.Texts())
			}
			tt.ClickAt(ui.Point{X: a.Bounds.X + 10, Y: a.Bounds.Y + a.Bounds.H/2})
			tt.Advance(time.Second)
			wantParts(t, tt, "自动选最快的，限定在 JP、HK")
		}
		if err := tt.Click("恢复"); err != nil {
			t.Fatal(err)
		}
		c := <-got
		if c.Restore == nil || c.Restore.Group != gid || c.Restore.Keep != keep || !c.Restore.MoveBack || (c.Policy == nil) != keep || (c.Lock == nil) != keep {
			t.Errorf("keep %v: %+v %+v", keep, c, c.Restore)
		}
	}
}

func mustDeleted(t *testing.T, u *UI, gid string) routes.RemovedGroup {
	t.Helper()
	rec, ok := u.settingsNow().Routing.Deleted(gid)
	if !ok {
		t.Fatal("no record")
	}
	return rec
}

// On a TV, a group deleted with its pack is offered under the groups and
// comes back through the confirmation, and the page of one that is there
// shows as elsewhere.
func TestGroupPackTV(t *testing.T) {
	asTV(t)
	u, gone := groupPackUI(t, true)
	got := make(chan packChoice, 1)
	u.pack.again = func(_ context.Context, rec routes.RemovedGroup) (*pack.Fetched, error) {
		return fetchedPack(t, rec.Source, uiGroupPack), nil
	}
	u.pack.imp = func(_ context.Context, _ *pack.Fetched, c packChoice) (string, error) { got <- c; return gone, nil }
	u.page.Set("home")
	tt := tvShot(t, u, "group-pack-tv-deleted")
	wantParts(t, tt, "删除的分组：游戏与语音")
	if err := tt.Click("恢复分组"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(u.tvs().choice.Peek().labels[0]); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	shot(t, tt, "group-pack-tv-restore")
	if err := tt.Click("恢复"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	if c := <-got; c.Restore == nil || c.Restore.Group != gone || !c.Restore.Keep {
		t.Errorf("choice %+v", c)
	}

	u, gid := groupPackUI(t, false)
	u.page.Set("home")
	tt = tvShot(t, u, "group-pack-tv-home")
	if err := tt.Click("全部分组与规则"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	u.cellX().Set("routes")
	u.openGroup(gid)
	u.cellTab().Set("rules")
	tt.Advance(time.Second)
	shot(t, tt, "group-pack-tv")
	wantParts(t, tt, "游戏与语音", "更新加了服务：Epic", "Discord")
}
