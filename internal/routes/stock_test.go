package routes

import (
	"reflect"
	"slices"
	"testing"
)

func stock(t *testing.T, id string) Stock {
	t.Helper()
	st, ok := ShippedAs(id)
	if !ok {
		t.Fatalf("no %s", id)
	}
	return st
}

// The gallery goes by these ids, a pack's own among them: each is one thing.
func TestShippedIDs(t *testing.T) {
	seen := map[string]bool{}
	groups := 0
	for _, st := range Shipped() {
		if seen[st.ID] {
			t.Errorf("%s twice", st.ID)
		}
		seen[st.ID] = true
		if st.Grouped {
			groups++
		}
	}
	if groups != 4 || len(seen) != groups+len(builtins) {
		t.Errorf("%d groups, %d in all", groups, len(seen))
	}
}

func TestMeetUntouched(t *testing.T) {
	var p Plan
	for _, st := range Shipped() {
		if d := p.Drift(nil, st); d.Missing() || d.Changed() || d.Held > 0 {
			t.Errorf("%s drifts in a fresh plan: %+v", st.ID, d)
		}
		for _, over := range []bool{false, true} {
			q := p.Clone()
			q.Meet(nil, st, over, nil)
			if len(q.Services) > 0 {
				t.Errorf("%s leaves a mark: %+v", st.ID, q)
			}
		}
	}
}

// Merging leaves every change; overwriting takes back the group's own, and
// nothing of another group's.
func TestMeetGroup(t *testing.T) {
	ai := stock(t, "ai")
	var p Plan
	users := []UserRule{
		{Kind: KindSuffix, Value: "mine.example", Route: "ai"},
		{Kind: KindSuffix, Value: "more.example", Route: "ai", Service: "claude"},
		{Kind: KindSuffix, Value: "other.example", Route: "dev"},
	}
	p.ChangePolicy("ai", func(q *Policy) { q.Mode, q.Fixed = ModeFixed, "HK 1" })
	p.ToggleService("grok")
	p.ToggleRule("openai", "DOMAIN-SUFFIX,sora.com")
	p.MoveService(users, "poe", "media")
	p.ToggleService("github") // another group's
	own := p.AddService(users, "ai", "My service")

	d := p.Drift(users, ai)
	if len(d.Moved) != 1 || d.Moved[0].ID != "poe" || d.Moved[0].Group != "media" || len(d.Off) != 1 || d.Off[0].ID != "grok" || d.Rules != 1 || d.Own != 2 || d.Missing() {
		t.Fatalf("drift: %+v", d)
	}

	merged := p.Clone()
	if got := merged.Meet(users, ai, false, nil); !reflect.DeepEqual(got, users) || !reflect.DeepEqual(merged, p) {
		t.Errorf("merging changed something: %+v", merged)
	}

	before := slices.Clone(users)
	got := p.Meet(users, ai, true, nil)
	if !reflect.DeepEqual(users, before) {
		t.Error("the caller's rules were changed")
	}
	if len(got) != 1 || got[0].Value != "other.example" {
		t.Errorf("rules left: %+v", got)
	}
	if d := p.Drift(got, ai); d.Changed() || d.Held > 0 {
		t.Errorf("still drifts: %+v", d)
	}
	all := Build(p, got)
	for _, g := range all {
		if g.ID == "ai" && (g.Policy.Fixed != "HK 1" || g.Policy.Mode != ModeFixed) {
			t.Errorf("the exit changed: %+v", g.Policy)
		}
		for _, s := range g.Services {
			if s.ID == "github" && !s.Off {
				t.Error("another group's service was switched on")
			}
			if s.ID == own && g.ID != "ai" {
				t.Error("the user's own service left the group")
			}
		}
	}
}

// One service alone: the rest of its group isn't touched.
func TestMeetService(t *testing.T) {
	var p Plan
	users := []UserRule{{Kind: KindSuffix, Value: "mine.example", Route: "ai"}}
	p.ToggleService("openai")
	p.ToggleService("claude")
	p.MoveService(users, "openai", "media")
	users = p.Meet(users, stock(t, "openai"), true, nil)
	if len(users) != 1 {
		t.Error("the group's own rules went with one service")
	}
	if p.findService("openai").ID != "" || !p.findService("claude").Off {
		t.Errorf("services: %+v", p.Services)
	}
}

// A deleted group comes back both ways; only overwriting undoes the rest.
func TestMeetDeletedGroup(t *testing.T) {
	media := stock(t, "media")
	for _, over := range []bool{false, true} {
		var p Plan
		p.ChangePolicy("media", func(q *Policy) { q.Mode, q.Regions = ModeAuto, []string{"JP"} })
		p.ToggleService("tiktok")
		p.DeleteGroup(nil, "media", Default)
		if d := p.Drift(nil, media); !d.Missing() || len(d.Moved) > 0 {
			t.Fatalf("drift: %+v", d)
		}
		p.Meet(nil, media, over, nil)
		d := p.Drift(nil, media)
		if d.Deleted || len(d.Moved) > 0 || (len(d.Off) == 0) != over {
			t.Errorf("overwrite %v: %+v", over, d)
		}
		if g := p.group("media"); g == nil || !slices.Equal(g.Policy.Regions, []string{"JP"}) {
			t.Errorf("overwrite %v: its settings: %+v", over, g)
		}
	}
}

// A shipped service whose group is deleted stays where it was handed.
func TestMeetServiceWithoutItsGroup(t *testing.T) {
	var p Plan
	p.DeleteGroup(nil, "media", "dev")
	p.ToggleService("netflix")
	p.Meet(nil, stock(t, "netflix"), true, nil)
	if s, _ := findBuilt(Build(p, nil), "netflix"); s.Off || s.Group != "dev" {
		t.Errorf("netflix: %+v", s)
	}
	if hasGroup(p.groups(), "media") {
		t.Error("the group came back with one service")
	}
}

// What a rule of the user's elsewhere took stays taken.
func TestMeetHeld(t *testing.T) {
	var p Plan
	mine := UserRule{Kind: KindSuffix, Value: "sora.com", Route: "media"}
	p.Claim(nil, mine)
	users := []UserRule{mine}
	ai := stock(t, "ai")
	if d := p.Drift(users, ai); d.Held != 1 || d.Changed() {
		t.Fatalf("drift: %+v", d)
	}
	users = p.Meet(users, ai, true, nil)
	if len(users) != 1 || !slices.Contains(p.findService("openai").OffRules, "DOMAIN-SUFFIX,sora.com") {
		t.Errorf("taken from the user's rule: %+v %+v", users, p.Services)
	}
	// With that rule in the group itself, it goes, and the rule is back on.
	mine.Route = "ai"
	users = p.Meet([]UserRule{mine}, ai, true, nil)
	if len(users) != 0 || len(p.Services) != 0 {
		t.Errorf("left: %+v %+v", users, p.Services)
	}
}

func TestMeetGroupPack(t *testing.T) {
	defer func(old func(string) (PackDef, bool)) { Packs = old }(Packs)
	Packs = func(key string) (PackDef, bool) {
		return PackDef{Name: key, Sites: []string{"DOMAIN-SUFFIX," + key[len("bank/"):] + ".example"}}, key == "bank/aa" || key == "bank/bb"
	}
	var p Plan
	gid := p.AddGroupPack(nil, "bank", "Bank", []PackService{{ID: "aa", Name: "A"}, {ID: "bb", Name: "B"}})
	st, ok := p.PackStock("bank")
	if !ok || !st.Grouped || st.Group != gid || len(st.Services) != 2 {
		t.Fatalf("stock: %+v", st)
	}
	p.ToggleService("bank/aa")
	p.MoveService(nil, "bank/bb", "media")
	p.Meet(nil, st, true, nil)
	if d := p.Drift(nil, st); d.Changed() || d.Missing() {
		t.Errorf("drift: %+v", d)
	}
	p.DeleteGroup(nil, gid, Default)
	st, _ = p.PackStock("bank")
	if d := p.Drift(nil, st); !d.Missing() {
		t.Errorf("deleted: %+v %+v", st, d)
	}
	p.Meet(nil, st, false, nil)
	if d := p.Drift(nil, st); d.Missing() || d.Changed() {
		t.Errorf("restored: %+v", d)
	}
}
