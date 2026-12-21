package cli

import (
	"strings"
	"testing"

	"github.com/oboo/moho/internal/i18n"
)

// TestDelayCellDNS: a failure whose node's name did not resolve says so;
// any other failure is still a timeout, and a refusal a refusal.
func TestDelayCellDNS(t *testing.T) {
	zero := 0
	for _, lang := range []string{"zh", "en"} {
		i18n.Set(lang)
		for _, c := range []struct {
			refused bool
			why     string
			want    string
		}{
			{false, "dns", i18n.T("域名未解析", "name not resolved")},
			{false, "tcp", i18n.T("超时", "timeout")},
			{false, "", i18n.T("超时", "timeout")},
			{true, "dns", i18n.T("被拒绝", "refused")},
		} {
			if got := delayCell(&zero, c.refused, c.why); got.text != c.want || got.color != red {
				t.Errorf("%s %v %q: %+v, want %q", lang, c.refused, c.why, got, c.want)
			}
		}
	}
	i18n.Set("zh")
	if got := delayCell(nil, false, "dns"); got.text != "—" {
		t.Errorf("untested: %+v", got)
	}
	if got := delayCell(&zero, false, "dns"); got.text != "域名未解析" {
		t.Errorf("zh: %+v", got)
	}
}

// TestNodesNamesUnresolved: `bowel nodes` shows a node whose name did not
// resolve as such, and points a provider whose failures are mostly that at
// the DNS setting for node names; `bowel providers` does too.
func TestNodesNamesUnresolved(t *testing.T) {
	socket, _ := fake(t, map[string]func(map[string]any) (any, error){
		"list_nodes": func(map[string]any) (any, error) {
			return map[string]any{"route": "default", "providers": map[string]string{"p1": "Sub A", "p2": "Sub B"},
				"namesUnresolved": []string{"p1"},
				"nodes": []any{
					map[string]any{"name": "a1", "label": "A1", "provider": "p1", "type": "ss", "delayMs": 0, "error": "dns"},
					map[string]any{"name": "a2", "label": "A2", "provider": "p1", "type": "ss", "delayMs": 120},
					map[string]any{"name": "b1", "label": "B1", "provider": "p2", "type": "ss", "delayMs": 0, "error": "tcp"},
				}}, nil
		},
		"list_providers": func(map[string]any) (any, error) {
			return map[string]any{"providers": []any{
				map[string]any{"id": "p1", "name": "Sub A", "kind": "subscription", "enabled": true, "nodes": 2, "namesUnresolved": true},
				map[string]any{"id": "p2", "name": "Sub B", "kind": "subscription", "enabled": true, "nodes": 1},
			}}, nil
		},
	})
	env := Env{Socket: socket}
	_, out, errOut := run(t, env, "nodes")
	lines := strings.Split(out, "\n")
	if !strings.Contains(lines[1], "name not resolved") || !strings.Contains(lines[3], "timeout") {
		t.Errorf("nodes:\n%s", out)
	}
	if !strings.Contains(errOut, "Most of Sub A's node names did not resolve") || !strings.Contains(errOut, "Settings › DNS › Policy for node names") || strings.Contains(errOut, "Sub B") {
		t.Errorf("hint:\n%s", errOut)
	}
	_, out, errOut = run(t, env, "providers")
	if !strings.Contains(out, "node names not resolved") || !strings.Contains(errOut, "Sub A") || strings.Contains(errOut, "Sub B") {
		t.Errorf("providers:\n%s\n%s", out, errOut)
	}
}

// TestNamesHintSilent: names that got no answer from the DNS servers point
// at those servers, not at the policy for node names.
func TestNamesHintSilent(t *testing.T) {
	socket, _ := fake(t, map[string]func(map[string]any) (any, error){
		"list_nodes": func(map[string]any) (any, error) {
			return map[string]any{"route": "default", "providers": map[string]string{"p1": "Sub A"},
				"namesUnresolved": []string{"p1"}, "dnsSilent": []string{"p1"},
				"nodes": []any{map[string]any{"name": "a1", "label": "A1", "provider": "p1", "type": "ss", "delayMs": 0, "error": "dns"}}}, nil
		},
		"list_providers": func(map[string]any) (any, error) {
			return map[string]any{"providers": []any{
				map[string]any{"id": "p1", "name": "Sub A", "kind": "subscription", "enabled": true, "nodes": 2, "namesUnresolved": true, "dnsSilent": true},
			}}, nil
		},
	})
	for _, cmd := range []string{"nodes", "providers"} {
		_, _, errOut := run(t, Env{Socket: socket}, cmd)
		if !strings.Contains(errOut, "Settings › DNS › Upstream servers") || strings.Contains(errOut, "Policy for node names") {
			t.Errorf("%s:\n%s", cmd, errOut)
		}
	}
}
