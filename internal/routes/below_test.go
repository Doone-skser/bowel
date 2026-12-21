package routes

import (
	"slices"
	"testing"
)

func TestBelowSetsTheBuiltInsAside(t *testing.T) {
	p := Plan{Below: "x"}
	own := UserRule{Kind: KindDomain, Value: "mine.example", Route: "ai", Service: "openai"}
	users := []UserRule{own}
	p.MoveService(users, "github", "ai")
	texts := func() (out []string) {
		for _, l := range Lines(Build(p, users), Active(Build(p, users), users)) {
			out = append(out, l.Text)
		}
		return out
	}
	has := func(s string) bool { return slices.Contains(texts(), s) }
	// The user's rule in a built-in counts, and a built-in the user moved,
	// and the LAN; what else ships does not.
	for _, s := range []string{own.Mihomo(), "DOMAIN-SUFFIX,github.com", "GEOSITE,private"} {
		if !has(s) {
			t.Errorf("no %s in %v", s, texts())
		}
	}
	for _, s := range []string{"DOMAIN-SUFFIX,openai.com", "GEOSITE,cn", "DOMAIN-SUFFIX,googleapis.cn"} {
		if has(s) {
			t.Errorf("%s still counts", s)
		}
	}
	// Each service goes on and off, whichever way it started.
	for id, rule := range map[string]string{"claude": "DOMAIN-SUFFIX,claude.ai", "github": "DOMAIN-SUFFIX,github.com", "lan": "GEOSITE,private"} {
		was := has(rule)
		p.ToggleService(id)
		if has(rule) == was {
			t.Errorf("%s: toggled, still %v", id, was)
		}
		p.ToggleService(id)
		if has(rule) != was {
			t.Errorf("%s: toggled back, not %v", id, was)
		}
	}
	// Without the config, all is as before it.
	p.Below = ""
	if !has("DOMAIN-SUFFIX,openai.com") || Build(p, nil)[0].Below != "" {
		t.Error("the built-ins didn't come back")
	}
}

func TestApartFrom(t *testing.T) {
	all := Template()
	ApartFrom(all, func(n string) bool { return n == "流媒体" || n == "流媒体 (Bowel)" || n == "开发·自动" })
	for _, r := range all {
		want := map[string]string{"media": "流媒体 (Bowel 2)", "dev": "开发 (Bowel)"}[r.ID]
		if r.CoreName != want {
			t.Errorf("%s = %q, want %q", r.ID, r.CoreName, want)
		}
	}
}
