package main

import (
	"testing"

	"github.com/oboo/moho/internal/routes"
)

// TestPhoneHomeAddRule: 路由组 on the home has ＋ 加规则; it asks which
// group, then opens that group's 我添加的 with its field, in the routes
// cell, so back goes to the group's rules and then to the home.
func TestPhoneHomeAddRule(t *testing.T) {
	u, tt := phoneFixture(t)
	shot(t, tt, "phone-home-add-rule")
	if err := tt.Click("＋ 加规则"); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	shot(t, tt, "phone-add-rule-groups")
	if !tt.HasText("加到哪个路由组") {
		t.Fatalf("no sheet of the groups: %q", tt.Texts())
	}
	if err := tt.Click("AI 服务"); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	shot(t, tt, "phone-add-rule-ai")
	if u.home.x.Peek() != "routes" || u.home.sub.Peek() != "ai" || u.cellTab().Peek() != "rules" || u.routes.svc.Peek() != routes.MineID("ai") {
		t.Fatalf("opened x %q sub %q tab %q svc %q", u.home.x.Peek(), u.home.sub.Peek(), u.cellTab().Peek(), u.routes.svc.Peek())
	}
	if _, ok := tt.Find("新规则"); !ok {
		t.Errorf("no field for the rule: %q", tt.Texts())
	}
	u.phoneEscape()
	phoneSettle(tt)
	if u.routes.svc.Peek() != "" || u.home.x.Peek() != "routes" {
		t.Errorf("first back: svc %q x %q", u.routes.svc.Peek(), u.home.x.Peek())
	}
	u.phoneEscape()
	phoneSettle(tt)
	if u.home.x.Peek() != "" {
		t.Errorf("second back left the cell %q open", u.home.x.Peek())
	}
	// The ways in that were there before land where they did: 换节点 and a
	// group from the list on its strategy, not on the rules 加规则 showed.
	u.phoneOpenCell("routes", routes.Default)
	phoneSettle(tt)
	if u.cellTab().Peek() != "" {
		t.Errorf("换节点 after 加规则 opens tab %q", u.cellTab().Peek())
	}
	u.phoneFold()
	u.phoneExpand("routes")
	u.phoneSetGroup("media")
	phoneSettle(tt)
	if u.cellTab().Peek() != "" {
		t.Errorf("a group from the list after 加规则 opens tab %q", u.cellTab().Peek())
	}
	// A tab the user chose is theirs: 加规则 gives it back.
	u.cellTab().Set("rules")
	u.phoneFold()
	u.phoneAddRuleTo("ai")
	u.phoneEscape()
	u.phoneEscape()
	u.phoneExpand("routes")
	u.phoneSetGroup("media")
	if u.cellTab().Peek() != "rules" {
		t.Errorf("the user's tab %q wasn't kept", u.cellTab().Peek())
	}
	noUntracked(t, tt)
}

// TestPhoneHomeAddRuleImported: with a config's own routing in use, the
// sheet says the user's rules are paused and how to bring them back,
// rather than opening a group whose rules wouldn't apply.
func TestPhoneHomeAddRuleImported(t *testing.T) {
	u, tt := phoneFixture(t)
	u.editSnap(func(s *Snapshot) {
		s.Imported = &ImportedView{Provider: s.Providers[0].ID, Name: "Full config", PausedRules: 3, PausedSets: 1}
	})
	phoneSettle(tt)
	if err := tt.Click("＋ 加规则"); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	shot(t, tt, "phone-add-rule-imported")
	if !hasTextPart(tt, "暂停") || !hasTextPart(tt, "「合并」") {
		t.Errorf("the sheet doesn't say the rules are paused: %q", tt.Texts())
	}
	if err := tt.Click("去提供商"); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	if u.page.Peek() != "providers" || u.home.x.Peek() != "" {
		t.Errorf("page %q x %q", u.page.Peek(), u.home.x.Peek())
	}
	noUntracked(t, tt)
}

// TestPhoneHomeModeWord: the mode chip says it is the mode in words, so
// that 规则 on it isn't taken for a place to add rules.
func TestPhoneHomeModeWord(t *testing.T) {
	_, tt := phoneFixture(t)
	if !tt.HasExactText("模式") {
		t.Errorf("the mode chip shows only the mode's word: %q", tt.Texts())
	}
}
