package routes

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// gamesPack has Packs and PackInfo answer for group pack games, with
// Discord and Steam in it; Discord takes openai.com, so that there is
// something to give back.
func gamesPack(t *testing.T) map[string]PackDef {
	t.Helper()
	defs := map[string]PackDef{
		"games/discord": {Name: "Discord", Sites: []string{"DOMAIN-SUFFIX,discord.example", "DOMAIN-SUFFIX,openai.com"}, Apps: []string{"Discord.exe"},
			Sets: []string{"games.discord.1"}, Sources: []string{"https://lists.example/discord.list"}},
		"games/steam": {Name: "Steam", Sites: []string{"DOMAIN-SUFFIX,steam.example"}},
	}
	usePacks(t, defs)
	old := PackInfo
	t.Cleanup(func() { PackInfo = old })
	PackInfo = func(id string) (PackAbout, bool) {
		return PackAbout{Name: "Games", Source: "https://packs.example/games.yaml"}, id == "games"
	}
	return defs
}

var gamesServices = []PackService{{ID: "discord", Name: "Discord"}, {ID: "steam", Name: "Steam"}}

func offIn(all []Route, service, text string) bool {
	s, _ := findBuilt(all, service)
	i := slices.IndexFunc(s.Rules, func(r Rule) bool { return r.Text == text })
	return i >= 0 && s.Rules[i].Off
}

// A group pack is a group with a service for each of its, which takes the
// rules others have, called after the pack until the user names it, and
// numbered while another group has that name.
func TestAddGroupPack(t *testing.T) {
	gamesPack(t)
	var p Plan
	taken := p.AddGroup(nil, "Games")
	gid := p.AddGroupPack(nil, "games", "Games", gamesServices)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	all := Build(p, nil)
	g := groupOf(t, all, gid)
	if g.Pack != "games" || Title(g) == "Games" || !strings.HasPrefix(Title(g), "Games") {
		t.Fatalf("group %q of pack %q", Title(g), g.Pack)
	}
	for _, sid := range []string{"games/discord", "games/steam"} {
		if s, ok := serviceIn(g, sid); !ok || s.Pack != "games" || s.Missing {
			t.Fatalf("%s: %+v %v", sid, s, ok)
		}
	}
	if !offIn(all, "openai", "DOMAIN-SUFFIX,openai.com") {
		t.Fatal("OpenAI keeps openai.com")
	}
	p.RenameGroup(taken, "Other games")
	if g := groupOf(t, Build(p, nil), gid); Title(g) != "Games" {
		t.Fatalf("still numbered: %q", Title(g))
	}
	p.RenameGroup(gid, "Play")
	if g := groupOf(t, Build(p, nil), gid); Title(g) != "Play" {
		t.Fatalf("the user's name: %q", Title(g))
	}
	if cf, ok := p.PackOf("games"); !ok || cf.Group != gid || cf.ID != "" {
		t.Fatalf("PackOf %+v %v", cf, ok)
	}
}

// Deleting the pack gives back what it took, wherever its services are,
// and hands the user's own things on; the group's record brings it back
// once the pack is imported again, with its settings or without.
func TestRemoveAndRestoreGroupPack(t *testing.T) {
	gamesPack(t)
	for _, fresh := range []bool{false, true} {
		var p Plan
		gid := p.AddGroupPack(nil, "games", "Games", gamesServices)
		p.ChangePolicy(gid, func(q *Policy) { *q = Policy{Mode: ModeOrder, Order: []string{"gone", "live"}, BlockQUIC: true} })
		p.SetLocked(gid, true)
		users := []UserRule{{Kind: KindSuffix, Value: "mine.example", Route: gid}}
		own := p.AddService(users, gid, "Mine")
		p.MoveService(users, "games/steam", "dev")
		if all, away := p.PackParts("games", gid); all != 2 || away != 1 {
			t.Fatalf("parts %d, elsewhere %d", all, away)
		}
		users, gone := p.RemoveGroupPack(users, "games")
		if len(gone) != 2 || p.HasPack("games") {
			t.Fatalf("gone %v, has %v", gone, p.HasPack("games"))
		}
		all := Build(p, users)
		if offIn(all, "openai", "DOMAIN-SUFFIX,openai.com") {
			t.Fatal("openai.com isn't given back")
		}
		if s, ok := findBuilt(all, own); !ok || s.Group != Default || users[0].Route != Default {
			t.Fatalf("the user's own: %+v %v %+v", s, ok, users)
		}
		if !slices.Contains(p.Restorable(), gid) || !p.Uninstalled(gid) {
			t.Fatalf("restorable %v", p.Restorable())
		}
		rec, _ := p.Deleted(gid)
		if rec.Title() != "Games" || rec.Source != "https://packs.example/games.yaml" {
			t.Fatalf("record %+v", rec)
		}
		if p.RestoreGroup(users, gid, Restore{}) {
			t.Fatal("restored without its pack")
		}
		if next := p.Clone(); next.AddGroup(nil, "New") == gid {
			t.Fatal("a new group took the deleted one's id")
		}
		live := func(n string) bool { return n == "live" }
		if g := rec.Group.Policy.Gone(live); !slices.Equal(g, []string{"gone"}) {
			t.Fatalf("gone nodes %v", g)
		}
		if !p.RestorePack(users, gid, "games", gamesServices, Restore{Node: live, MoveBack: true, Fresh: fresh}) {
			t.Fatal("not restored")
		}
		g := groupOf(t, Build(p, users), gid)
		if fresh {
			if g.Locked || g.Policy.Mode != ModeAuto || g.Policy.BlockQUIC {
				t.Fatalf("fresh: locked %v %+v", g.Locked, g.Policy)
			}
		} else if !g.Locked || !slices.Equal(g.Policy.Order, []string{"live"}) || !g.Policy.BlockQUIC {
			t.Fatalf("as it was: locked %v %+v", g.Locked, g.Policy)
		}
		if _, ok := serviceIn(g, "games/steam"); !ok || users[0].Route != gid || len(p.Removed) != 0 {
			t.Fatalf("services %v, rule in %s, records %v", ok, users[0].Route, p.Removed)
		}
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
	}
}

// Deleting only the group leaves the pack: its services go to the group
// named, and the group comes back at once with every one of them. With the
// user's own things dropped, another pack's service goes home.
func TestDeletePackGroupKeepsPack(t *testing.T) {
	gamesPack(t)
	var p Plan
	gid := p.AddGroupPack(nil, "games", "Games", gamesServices)
	if !p.DeleteGroup(nil, gid, "media") || !p.HasPack("games") || p.Uninstalled(gid) {
		t.Fatal("the pack went too")
	}
	if cf, _ := p.PackOf("games"); cf.Group != "media" {
		t.Fatalf("its services are in %s", cf.Group)
	}
	if !p.RestoreGroup(nil, gid, Restore{}) {
		t.Fatal("not restored")
	}
	g := groupOf(t, Build(p, nil), gid)
	if len(g.Services) < 2 || g.Pack != "games" {
		t.Fatalf("back with %d services, pack %q", len(g.Services), g.Pack)
	}
	p.MoveService(nil, "games/steam", "dev")
	if _, gone, ok := p.DropGroup(nil, "dev", Default); !ok || len(gone) != 0 {
		t.Fatalf("drop dev: %v %v", gone, ok)
	}
	if s, _ := findBuilt(Build(p, nil), "games/steam"); s.Group != gid {
		t.Fatalf("steam is in %s", s.Group)
	}
	if _, _, ok := p.DropGroup(nil, gid, "media"); !ok || !p.HasPack("games") {
		t.Fatal("dropping the group's own things took the pack")
	}
}

// A record is kept for KeepRemoved, the pack's as a template group's.
func TestPackGroupRecordExpires(t *testing.T) {
	gamesPack(t)
	was := Now
	t.Cleanup(func() { Now = was })
	var p Plan
	gid := p.AddGroupPack(nil, "games", "Games", gamesServices)
	p.RemoveGroupPack(nil, "games")
	Now = func() time.Time { return was().Add(91 * 24 * time.Hour) }
	if slices.Contains(p.Restorable(), gid) {
		t.Fatal("still there after 91 days")
	}
	// The user's own group is never kept.
	own := p.AddGroup(nil, "Mine")
	p.DeleteGroup(nil, own, Default)
	if _, ok := p.Deleted(own); ok {
		t.Fatal("the user's group is on record")
	}
}

// An update that leaves out a service: in the pack's group it goes, what
// it took going back and the rules the user added staying in the group;
// moved elsewhere, it stays as the user's, with its rules and rule sets.
func TestDropPackParts(t *testing.T) {
	defs := gamesPack(t)
	old := func(service string) (PackDef, bool) { d, ok := defs["games/"+service]; return d, ok }
	for _, moved := range []bool{false, true} {
		var p Plan
		gid := p.AddGroupPack(nil, "games", "Games", gamesServices)
		users := []UserRule{{Kind: KindSuffix, Value: "mine.example", Route: gid, Service: "games/discord"}}
		p.ToggleRule("games/discord", "DOMAIN-SUFFIX,discord.example")
		if moved {
			p.MoveService(users, "games/discord", "dev")
		}
		users, sets := p.DropPackParts(users, "games", []string{"steam"}, old)
		all := Build(p, users)
		if _, ok := findBuilt(all, "games/discord"); ok {
			t.Fatal("still there")
		}
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
		if !moved {
			if offIn(all, "openai", "DOMAIN-SUFFIX,openai.com") || len(sets) != 0 || len(users) != 1 || users[0].Service != "" || users[0].Route != gid {
				t.Fatalf("in its group: sets %v, users %+v", sets, users)
			}
			continue
		}
		to := sets["games.discord.1"]
		set, ok := findBuilt(all, to)
		if !ok || set.Group != "dev" || set.Source != "https://lists.example/discord.list" {
			t.Fatalf("its rule set: %v %+v", sets, set)
		}
		i := slices.IndexFunc(users, func(u UserRule) bool { return u.Value == "openai.com" })
		if i < 0 || users[i].Route != "dev" || slices.ContainsFunc(users, func(u UserRule) bool { return u.Value == "discord.example" }) {
			t.Fatalf("its rules: %+v", users)
		}
		if s, ok := findBuilt(all, users[i].Service); !ok || s.Name != "Discord" || s.Pack != "" || users[0].Service != s.ID {
			t.Fatalf("the user's service: %+v, users %+v", s, users)
		}
	}
}
