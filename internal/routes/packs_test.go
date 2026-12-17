package routes

import (
	"encoding/json"
	"slices"
	"testing"
)

// usePacks has Packs answer with defs for the test.
func usePacks(t *testing.T, defs map[string]PackDef) {
	t.Helper()
	old := Packs
	t.Cleanup(func() { Packs = old })
	Packs = func(id string) (PackDef, bool) {
		d, ok := defs[id]
		return d, ok
	}
}

func chatDef() PackDef {
	return PackDef{
		Name:  "ChatGPT",
		Sites: []string{"DOMAIN-SUFFIX,chatgpt.com", "DOMAIN-SUFFIX,openai.com", "DOMAIN,status.example.org"},
		Apps:  []string{"ChatGPT.exe"},
		Sets:  []string{PackSetID(PackServiceID("chatgpt"), 0)},
	}
}

func texts(lines []Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Text)
	}
	return out
}

// A pack's app comes before every other line of its group, its sites with
// the user's own rules, before the group's built-ins, and its rule sets
// with the group's rule sets, after them (§9.4).
func TestPackLinesOrder(t *testing.T) {
	usePacks(t, map[string]PackDef{"chatgpt": chatDef()})
	var p Plan
	users := []UserRule{{Kind: KindSuffix, Value: "mine.example", Route: "ai"}}
	set := p.AddRuleSet(users, "ai", "List", "https://example.com/list.yaml")
	sid := p.AddPack(users, "chatgpt", "ChatGPT", "ai")
	all := Build(p, users)
	var ai []string
	for _, l := range Lines(all, users) {
		if l.Route == "ai" {
			ai = append(ai, l.Text)
		}
	}
	at := func(text string) int {
		i := slices.Index(ai, text)
		if i < 0 {
			t.Fatalf("%s not among ai's lines %v", text, ai)
		}
		return i
	}
	app := at("PROCESS-NAME,ChatGPT.exe")
	mine := at("DOMAIN-SUFFIX,mine.example")
	site := at("DOMAIN-SUFFIX,chatgpt.com")
	builtin := at("DOMAIN-SUFFIX,claude.ai")
	ownSet := at("RULE-SET," + RuleSetProvider(set) + ",no-resolve")
	packSet := at("RULE-SET," + RuleSetProvider(PackSetID(sid, 0)) + ",no-resolve")
	if app != 0 || !(mine < site && site < builtin && builtin < ownSet && ownSet < packSet) {
		t.Fatalf("order: app %d, mine %d, pack site %d, built-in %d, set %d, pack's set %d in %v", app, mine, site, builtin, ownSet, packSet, ai)
	}
	// The pack's sites are no longer the built-in OpenAI's too.
	if n := slices.Index(ai, "DOMAIN-SUFFIX,openai.com"); n < 0 || slices.Index(ai[n+1:], "DOMAIN-SUFFIX,openai.com") >= 0 {
		t.Fatalf("openai.com once, in the pack: %v", ai)
	}
}

// A pack's rule set line says which set it is, for ExplainConn and the
// core's providers; a pack switched off has no lines.
func TestPackSetsAndOff(t *testing.T) {
	usePacks(t, map[string]PackDef{"chatgpt": chatDef()})
	var p Plan
	sid := p.AddPack(nil, "chatgpt", "ChatGPT", "ai")
	var sets []string
	for _, l := range Lines(Build(p, nil), nil) {
		if l.Set != "" {
			sets = append(sets, l.Set)
		}
	}
	if !slices.Equal(sets, []string{sid + ".1"}) {
		t.Fatalf("sets %v", sets)
	}
	s, ok := FindMatched(Build(p, nil), "RuleSet", RuleSetProvider(sid+".1"))
	if !ok || s.ID != sid {
		t.Fatalf("a hit in its set is the pack's: %+v %v", s, ok)
	}
	p.ToggleService(sid)
	for _, l := range Lines(Build(p, nil), nil) {
		if l.Text == "DOMAIN-SUFFIX,chatgpt.com" || l.Set != "" {
			t.Fatalf("an off pack's line %q", l.Text)
		}
	}
}

// Importing takes the rules other services have (Claims, for the panel),
// and removing gives them back, but not ones the user turned off since.
func TestPackClaimAndRemove(t *testing.T) {
	usePacks(t, map[string]PackDef{"chatgpt": chatDef()})
	var p Plan
	want := []string{"DOMAIN-SUFFIX,openai.com", "DOMAIN-SUFFIX,chatgpt.com"} // in OpenAI's order
	all := Build(p, nil)
	cs := Claims(all, chatDef().Sites, PackServiceID("chatgpt"))
	if len(cs) != 1 || cs[0].Service.ID != "openai" || cs[0].Group != "ai" || !slices.Equal(cs[0].Rules, want) {
		t.Fatalf("claims %+v", cs)
	}
	users := []UserRule{{Kind: KindSuffix, Value: "chatgpt.com", Route: "media"}}
	if d := Doubled(users, chatDef().Sites); len(d) != 1 {
		t.Fatalf("the user's own rule is told of: %v", d)
	}
	sid := p.AddPack(users, "chatgpt", "ChatGPT", "g9") // a group that isn't: 其他流量
	open := groupOf(t, Build(p, users), "ai")
	o, _ := serviceIn(open, "openai")
	for _, l := range o.Rules {
		if slices.Contains(want, l.Text) != l.Off {
			t.Fatalf("OpenAI's %s off=%v", l.Text, l.Off)
		}
	}
	if s, ok := serviceIn(groupOf(t, Build(p, users), Default), sid); !ok || s.Pack != "chatgpt" || s.Name != "ChatGPT" {
		t.Fatalf("the pack's service in 其他流量: %+v", s)
	}
	// The user turns one back on in OpenAI: it stays theirs to decide.
	p.ToggleRule("openai", "DOMAIN-SUFFIX,openai.com")
	p.ToggleRule("openai", "DOMAIN-SUFFIX,openai.com")
	p.ToggleRule("openai", "DOMAIN-SUFFIX,chatgpt.com") // on again
	users = append(users, UserRule{Kind: KindSuffix, Value: "in.pack.example", Route: Default, Service: sid})
	users = p.RemovePack(users, sid)
	if len(users) != 1 {
		t.Fatalf("the rules added to the pack go with it: %v", users)
	}
	if _, ok := p.PackOf("chatgpt"); ok {
		t.Fatal("still there")
	}
	o, _ = serviceIn(groupOf(t, Build(p, users), "ai"), "openai")
	for _, l := range o.Rules {
		if l.Off {
			t.Fatalf("OpenAI's %s is still off", l.Text)
		}
	}
	if len(p.Services) != 0 {
		t.Fatalf("nothing left behind: %+v", p.Services)
	}
}

// What the user changed keeps when the pack's file changes: a rule off, its
// group, the service off. An app an update adds waits for the user.
func TestPackUpdateKeepsChanges(t *testing.T) {
	defs := map[string]PackDef{"chatgpt": chatDef()}
	usePacks(t, defs)
	var p Plan
	sid := p.AddPack(nil, "chatgpt", "ChatGPT", "ai")
	p.ToggleRule(sid, "DOMAIN,status.example.org")
	p.MoveService(nil, sid, "media")
	b, _ := json.Marshal(p)
	var back Plan
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	next := chatDef()
	next.Sites = append(next.Sites, "DOMAIN-SUFFIX,sora.com")
	next.Pending = []string{"Codex.exe"}
	defs["chatgpt"] = next
	s, ok := serviceIn(groupOf(t, Build(back, nil), "media"), sid)
	if !ok {
		t.Fatal("moved to media, and stays there")
	}
	var live []string
	for _, l := range s.Live() {
		live = append(live, l.Text)
	}
	want := []string{"PROCESS-NAME,ChatGPT.exe", "DOMAIN-SUFFIX,chatgpt.com", "DOMAIN-SUFFIX,openai.com", "DOMAIN-SUFFIX,sora.com"}
	if !slices.Equal(live, want) {
		t.Fatalf("live %v, want %v", live, want)
	}
	if !slices.Equal(s.Pending, []string{"Codex.exe"}) {
		t.Fatalf("pending %v", s.Pending)
	}
	if slices.Contains(texts(Lines(Build(back, nil), nil)), "PROCESS-NAME,Codex.exe") {
		t.Fatal("an app not agreed to has a line")
	}
	if err := back.Check(); err != nil {
		t.Fatal(err)
	}
}

// A pack whose file is gone shows, with no rules, and has no lines.
func TestPackMissing(t *testing.T) {
	usePacks(t, nil)
	var p Plan
	sid := p.AddPack(nil, "gone", "Gone", "ai")
	s, ok := serviceIn(groupOf(t, Build(p, nil), "ai"), sid)
	if !ok || !s.Missing || len(s.Rules) != 0 || s.Name != "Gone" {
		t.Fatalf("%+v", s)
	}
}

// Dropping a group with a pack in it removes the pack as RemovePack does.
func TestDropGroupRemovesPack(t *testing.T) {
	usePacks(t, map[string]PackDef{"chatgpt": chatDef()})
	var p Plan
	g := p.AddGroup(nil, "ChatGPT")
	sid := p.AddPack(nil, "chatgpt", "ChatGPT", g)
	_, gone, ok := p.DropGroup(nil, g, Default)
	if !ok || !slices.Contains(gone, sid) {
		t.Fatalf("gone %v", gone)
	}
	o, _ := serviceIn(groupOf(t, Build(p, nil), "ai"), "openai")
	if slices.ContainsFunc(o.Rules, func(r Rule) bool { return r.Off }) {
		t.Fatal("OpenAI has its rules back")
	}
}
