package routes

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestBlockQUICOldSettings: a plan saved before the option reads with it
// off, and one saved without it on writes nothing new, so that saved
// settings keep their meaning both ways.
func TestBlockQUICOldSettings(t *testing.T) {
	old := `{"groups":[{"id":"ai","policy":{"mode":"fixed","fixed":"JP 01"},"locked":true},{"id":"default","policy":{}}]}`
	var p Plan
	if err := json.Unmarshal([]byte(old), &p); err != nil {
		t.Fatal(err)
	}
	for _, r := range Build(p, nil) {
		if r.Policy.BlockQUIC || r.BlocksQUIC() {
			t.Errorf("%s refuses its QUIC from settings that never asked", r.ID)
		}
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "blockQuic") {
		t.Errorf("written without the option: %s", b)
	}
	p.SetBlockQUIC("ai", true)
	b, _ = json.Marshal(p)
	var back Plan
	if err := json.Unmarshal(b, &back); err != nil || !back.Policy("ai").BlockQUIC {
		t.Errorf("not kept: %s, %v", b, err)
	}
}

// TestBlocksQUIC: the option holds while the group goes by a node, its
// own or the default route's, and not for 直连, 拦截 or a group that goes
// direct; those that never use a node can't take it at all.
func TestBlocksQUIC(t *testing.T) {
	var p Plan
	for _, id := range []string{"ai", "media", "dev", Default} {
		if !p.SetBlockQUIC(id, true) {
			t.Errorf("%s refused it", id)
		}
	}
	for _, id := range []string{"direct", Reject} {
		if p.SetBlockQUIC(id, true) {
			t.Errorf("%s took it", id)
		}
	}
	p.ChangePolicy("media", func(q *Policy) { q.Direct = true })
	p.ChangePolicy("dev", func(q *Policy) { q.Follow = true })
	on := map[string]bool{}
	for _, r := range Build(p, nil) {
		on[r.ID] = r.BlocksQUIC()
	}
	want := map[string]bool{"ai": true, "media": false, "dev": true, Default: true, "direct": false, Reject: false}
	for id, w := range want {
		if on[id] != w {
			t.Errorf("%s: %v, want %v", id, on[id], w)
		}
	}
	// Following a default route that goes direct, a group goes direct too.
	p.ChangePolicy(Default, func(q *Policy) { q.Direct = true })
	for _, r := range Build(p, nil) {
		if (r.ID == "dev" || r.ID == Default) && r.BlocksQUIC() {
			t.Errorf("%s refuses its QUIC going direct", r.ID)
		}
	}
	if !p.Policy("media").BlockQUIC {
		t.Error("going direct lost the option it keeps for coming back")
	}
}
