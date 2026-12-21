package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/oboo/moho/internal/i18n"
)

// groupScreen is a tui on a fake bowel with an AI group above the default
// route and direct, in English, 100 by 30. edits change AI's group, its
// row on the overview and the nodes there are, before anything reads them.
func groupScreen(t *testing.T, edits ...func(group, row map[string]any, nodes *[]any)) (*tui, *[]string) {
	t.Helper()
	i18n.Set("en")
	t.Cleanup(func() { i18n.Set("zh") })
	status := map[string]any{}
	for k, v := range statusJSON {
		status[k] = v
	}
	status["routes"] = []any{
		map[string]any{"id": "ai", "name": "AI", "node": "hk1", "nodeLabel": "🇭🇰 香港 01", "auto": true},
		map[string]any{"id": "direct", "name": "Direct", "direct": true},
		map[string]any{"id": "default", "name": "Other", "node": "hk1", "nodeLabel": "🇭🇰 香港 01", "auto": true},
	}
	order := []string{"jp"}
	nodes := []any{
		map[string]any{"name": "hk1", "label": "🇭🇰 香港 01", "provider": "p1", "type": "ss", "delayMs": 45},
		map[string]any{"name": "jp", "label": "JP-Tokyo-02", "provider": "p1", "type": "vmess", "delayMs": 800},
	}
	edit := func(group map[string]any) {
		for _, e := range edits {
			e(group, status["routes"].([]any)[0].(map[string]any), &nodes)
		}
	}
	edit(map[string]any{}) // the row and the nodes, now
	ok := func(map[string]any) (any, error) { return map[string]any{"changed": true}, nil }
	socket, calls := fake(t, map[string]func(map[string]any) (any, error){
		"get_status": func(map[string]any) (any, error) { return status, nil },
		"list_nodes": func(map[string]any) (any, error) {
			return map[string]any{"current": "hk1", "providers": map[string]string{"p1": "Sub"}, "nodes": nodes}, nil
		},
		"list_route_groups": func(a map[string]any) (any, error) {
			if a["route"] == "direct" {
				return map[string]any{"groups": []any{map[string]any{"id": "direct", "name": "Direct", "direct": true}}}, nil
			}
			out := aiGroup(order...)
			edit(out["groups"].([]any)[0].(map[string]any))
			if a["route"] == nil { // all of them: 流媒体 was deleted
				out["restorable"] = []any{map[string]any{"id": "media", "name": "Streaming"}}
			}
			return out, nil
		},
		"set_route_strategy": func(a map[string]any) (any, error) {
			if l, ok := a["order"].([]any); ok {
				order = nil
				for _, n := range l {
					order = append(order, n.(string))
				}
			}
			return map[string]any{"changed": true}, nil
		},
		"move_route_group": func(a map[string]any) (any, error) { // as bowel would
			rs := status["routes"].([]any)
			for i, r := range rs {
				if r.(map[string]any)["id"] == a["route"] {
					rs = slices.Insert(slices.Delete(slices.Clone(rs), i, i+1), int(a["position"].(float64))-1, r)
					break
				}
			}
			status["routes"] = rs
			return map[string]any{"changed": true}, nil
		},
		"create_route_group": ok, "set_route_sites": ok, "rename_route_group": ok, "delete_route_group": ok, "restore_route_group": ok,
		"list_connections": func(map[string]any) (any, error) { return map[string]any{"connections": []any{}}, nil },
		"tail_logs":        func(map[string]any) (any, error) { return map[string]any{"logs": []any{}}, nil },
		"list_rules":       func(map[string]any) (any, error) { return map[string]any{"rules": []any{}}, nil },
		"list_providers":   func(map[string]any) (any, error) { return map[string]any{"providers": []any{}}, nil },
		"get_settings":     func(map[string]any) (any, error) { return map[string]any{"settings": map[string]any{}}, nil },
	})
	c := &Ctx{env: Env{Socket: socket, Getenv: func(string) string { return "" }}, flags: map[string]string{}}
	t.Cleanup(func() {
		if c.cl != nil {
			c.cl.close()
		}
	})
	ui := &tui{c: c, w: 100, h: 30}
	ui.poll(true)
	return ui, calls
}

// TestTUIGroups: on a route's row the keys set its strategy, move it, set
// its test sites, rename and delete it, and make a new group; in the node
// list, o puts a node in the backup order.
func TestTUIGroups(t *testing.T) {
	ui, calls := groupScreen(t)
	called := func(want string) bool {
		t.Helper()
		for _, c := range *calls {
			if c == want {
				return true
			}
		}
		t.Errorf("not called: %s\nin %v", want, *calls)
		return false
	}
	keys(ui, "s") // on a switch, not a route
	if ui.choose != nil || !strings.Contains(text(ui), "Choose a route group first") {
		t.Errorf("s on a switch:\n%s", text(ui))
	}
	keys(ui, "jjjjj")                                        // AI
	if s := text(ui); !strings.Contains(s, "[s] Strategy") { // and the rest, as wide as the bar is
		t.Errorf("the route's keys are not shown:\n%s", s)
	}
	if ui.w = 200; !strings.Contains(text(ui), "[J K] Move down/up   [e] Test sites") {
		t.Errorf("a wide bar lacks the route's keys:\n%s", text(ui))
	}
	ui.w = 100

	// The strategy: from a list, the one in use marked.
	keys(ui, "s")
	if ui.choose == nil || !strings.Contains(text(ui), "AI's strategy") || !strings.Contains(text(ui), "●  Fastest") || !strings.Contains(text(ui), "Direct  no node") {
		t.Fatalf("s did not open the strategies:\n%s", text(ui))
	}
	keys(ui, "jj\r") // a fixed node: its node first (TestTUIFixedNode)
	keys(ui, "j\r")
	called(`set_route_strategy {"mode":"fixed","node":"jp","route":"ai"}`)
	keys(ui, "sjjj\r")
	called(`set_route_strategy {"follow":true,"route":"ai"}`)
	keys(ui, "sjjjj\r")
	called(`set_route_strategy {"direct":true,"route":"ai"}`)

	// Moved down, the row going with it; the default route stays last.
	keys(ui, "J")
	called(`move_route_group {"position":2,"route":"ai"}`)
	if ui.sel[tabHome] != 6 {
		t.Errorf("the selection stayed behind: %d", ui.sel[tabHome])
	}
	keys(ui, "K")
	called(`move_route_group {"position":1,"route":"ai"}`)
	keys(ui, "jjJ")
	if !strings.Contains(text(ui), "always last") {
		t.Errorf("the default route moved:\n%s", text(ui))
	}
	keys(ui, "kk")

	// Test sites, typed over the ones there are.
	keys(ui, "e")
	if ui.input == nil || string(ui.input.buf) != "https://api.openai.com/v1/models https://api.anthropic.com/v1/models" {
		t.Fatalf("e: %+v", ui.input)
	}
	keys(ui, " gemini.google.com\r")
	called(`set_route_sites {"route":"ai","sites":["https://api.openai.com/v1/models","https://api.anthropic.com/v1/models","gemini.google.com"]}`)
	keys(ui, "e")
	ui.input.buf = []rune("reset")
	keys(ui, "\r")
	called(`set_route_sites {"reset":true,"route":"ai"}`)

	// Named, made and deleted.
	keys(ui, "R\x7f\x7fBots\r")
	called(`rename_route_group {"name":"Bots","route":"ai"}`)
	keys(ui, "nWork\r")
	called(`create_route_group {"name":"Work"}`)
	keys(ui, "d")
	if ui.confirm == nil || !strings.Contains(text(ui), "Delete route group AI?") {
		t.Fatalf("d did not ask:\n%s", text(ui))
	}
	keys(ui, "y")
	called(`delete_route_group {"route":"ai"}`)

	// The backup order, in the node list: its places shown, o adds.
	keys(ui, "\r")
	if ui.pick == nil || !strings.Contains(text(ui), "Backup") || !strings.Contains(text(ui), "[o] Backup order") {
		t.Fatalf("the picker:\n%s", text(ui))
	}
	keys(ui, "o")
	called(`set_route_strategy {"order":["jp","hk1"],"route":"ai"}`)
	if p := ui.pick; p == nil || len(p.order) != 2 {
		t.Errorf("the order shown is not the new one: %+v", ui.pick)
	}
	keys(ui, "jo")
	called(`set_route_strategy {"order":["hk1"],"route":"ai"}`)
	keys(ui, "\x1b")

	// Direct never uses a node: no strategy to choose.
	keys(ui, "js")
	if ui.choose != nil || !strings.Contains(text(ui), "uses no node") {
		t.Errorf("a strategy for direct:\n%s", text(ui))
	}
	// Every key is in the help.
	keys(ui, "?")
	for _, want := range []string{"[n] New group", "[R] Rename", "[d] Delete group", "[e] Test sites", "[Q] Block QUIC", "[o] Backup order"} {
		if !strings.Contains(text(ui), want) {
			t.Errorf("the help lacks %q:\n%s", want, text(ui))
		}
	}
}

// TestTUIFixedNode: choosing a fixed node as a group's strategy opens the
// node list first, the node saved from before in front; Enter there sends
// the strategy and the node in one call, and Esc sends nothing. The keys
// that would change the route some other way do nothing there, and with
// no nodes the list doesn't open.
func TestTUIFixedNode(t *testing.T) {
	// AI goes direct, a fixed node saved from before.
	direct := func(group, row map[string]any, _ *[]any) {
		row["direct"] = true
		group["direct"] = true
		if st, ok := group["strategy"].(map[string]any); ok {
			st["fixed"] = "jp"
		}
	}
	ui, calls := groupScreen(t, direct)
	strategy := func() []string {
		var out []string
		for _, c := range *calls {
			if strings.HasPrefix(c, "set_route_strategy") || strings.HasPrefix(c, "select_node") {
				out = append(out, c)
			}
		}
		return out
	}
	keys(ui, "jjjjjskk\r") // AI, from Direct up to Fixed node
	p := ui.pick
	if p == nil || p.fix == nil || !strings.Contains(text(ui), "Choose AI's fixed node") {
		t.Fatalf("the node list did not open:\n%s", text(ui))
	}
	if p.nodes[p.sel].Name != "jp" {
		t.Errorf("the saved node is not in front: %s", p.nodes[p.sel].Name)
	}
	s := text(ui)
	if !strings.Contains(s, "[⏎] Fix on this node") || !strings.Contains(s, "[Esc] Back; the strategy stays") || strings.Contains(s, "[a]") || strings.Contains(s, "[o]") || strings.Contains(s, "[t]") {
		t.Errorf("the keys of the list:\n%s", s)
	}
	keys(ui, "aot") // none of them changes anything here
	if got := strategy(); got != nil || ui.pick == nil {
		t.Errorf("a, o or t did something: %v", got)
	}
	keys(ui, "\x1b")
	if got := strategy(); got != nil || ui.pick != nil {
		t.Errorf("Esc: %v", got)
	}

	keys(ui, "skk\rk\r") // another node this time
	if got := strategy(); !slices.Equal(got, []string{`set_route_strategy {"direct":false,"mode":"fixed","node":"hk1","route":"ai"}`}) {
		t.Errorf("Enter: %v", got)
	}
	if ui.pick != nil || !strings.Contains(text(ui), "AI: Fixed node · 🇭🇰 香港 01") {
		t.Errorf("after Enter:\n%s", text(ui))
	}

	// No nodes: nothing to choose, nothing sent.
	ui, calls = groupScreen(t, func(_, _ map[string]any, nodes *[]any) { *nodes = []any{} })
	keys(ui, "jjjjjsjj\r")
	if got := strategy(); got != nil || ui.pick != nil || !strings.Contains(text(ui), "No nodes to choose from") {
		t.Errorf("with no nodes: %v\n%s", got, text(ui))
	}
}

// TestTUIRestoreGroup: u on the overview lists the built-in groups that
// were deleted, and the one chosen comes back.
func TestTUIRestoreGroup(t *testing.T) {
	ui, calls := groupScreen(t)
	keys(ui, "u")
	if ui.choose == nil || !strings.Contains(text(ui), "Restore a route group") || !strings.Contains(text(ui), "Streaming") {
		t.Fatalf("u did not list the deleted groups:\n%s", text(ui))
	}
	keys(ui, "\r")
	if want := `restore_route_group {"route":"media"}`; !slices.Contains(*calls, want) {
		t.Errorf("not called: %s\nin %v", want, *calls)
	}
	keys(ui, "?")
	if !strings.Contains(text(ui), "[u] Restore group") {
		t.Errorf("the help lacks u:\n%s", text(ui))
	}
}

// TestTUIBlockQUIC: Q on a route's row turns 拦下 QUIC on or off; on one
// that goes direct it says why it does nothing, and calls nothing.
func TestTUIBlockQUIC(t *testing.T) {
	ui, calls := groupScreen(t)
	keys(ui, "jjjjj") // AI
	keys(ui, "Q")
	if !slices.Contains(*calls, `set_route_strategy {"blockQuic":true,"route":"ai"}`) {
		t.Errorf("Q on AI: %v", *calls)
	}
	if ui.w = 240; !strings.Contains(text(ui), "[Q] Block QUIC") {
		t.Errorf("the bar lacks Q:\n%s", text(ui))
	}
	ui.w = 100
	n := len(*calls)
	keys(ui, "j") // Direct
	keys(ui, "Q")
	if slices.ContainsFunc((*calls)[n:], func(c string) bool { return strings.Contains(c, "blockQuic") }) || !strings.Contains(text(ui), "blocking QUIC does nothing") {
		t.Errorf("Q on Direct: %v\n%s", (*calls)[n:], text(ui))
	}
}
