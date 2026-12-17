package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPackCheck: bowel pack check prints a pack's findings without a
// running bowel, and fails on an error; --gallery is the stricter check.
func TestPackCheck(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	env := Env{Socket: filepath.Join(dir, "none.sock")} // nothing answers there
	good := write("good.yaml", "name: ChatGPT\ndomains: [chatgpt.com, 'keyword:gpt']\n")
	code, out, errOut := run(t, env, "pack", "check", good)
	if code != ExitOK || !strings.Contains(out, "domains[1]: warning: ") || !strings.Contains(out, "no errors: a service pack") || errOut != "" {
		t.Errorf("a good pack: %d\n%s\n%s", code, out, errOut)
	}
	code, out, errOut = run(t, env, "pack", "check", "--gallery", good)
	if code != ExitFail || !strings.Contains(out, "id: missing") || !strings.Contains(out, `domains[1]: keyword "gpt"`) || !strings.Contains(errOut, "3 error(s)") {
		t.Errorf("a good pack in the gallery: %d\n%s\n%s", code, out, errOut)
	}
	group := write("group.yaml", "names: {en: G}\ngroup: {names: {en: G}}\nservices: [{id: alpha, name: A, domains: [a.example]}, {id: beta, name: B, apps: {android: [com.b]}}]\n")
	if code, out, _ := run(t, env, "pack", "check", group); code != ExitOK || !strings.Contains(out, "a group pack of 2 services") {
		t.Errorf("a group pack: %d\n%s", code, out)
	}
	bad := write("bad.yaml", "name: Nodes\ndomains: [a.example]\nproxies: []\n")
	code, out, errOut = run(t, env, "pack", "check", bad)
	if code != ExitFail || !strings.Contains(out, "proxies: a pack holds no nodes") || !strings.Contains(errOut, "1 error(s)") {
		t.Errorf("a bad pack: %d\n%s\n%s", code, out, errOut)
	}
	code, out, _ = run(t, env, "--json", "pack", "check", bad)
	var v struct {
		Kind     string `json:"kind"`
		Findings []struct {
			Path, Message string
			Warning       bool
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || code != ExitFail || v.Kind != "service" || len(v.Findings) != 1 || v.Findings[0].Path != "proxies" {
		t.Errorf("--json: %d %v\n%s", code, err, out)
	}
	if code, _, errOut := run(t, env, "pack", "check", filepath.Join(dir, "missing.yaml")); code != ExitFail || errOut == "" {
		t.Errorf("a missing file: %d %s", code, errOut)
	}
	if code, _, _ := run(t, env, "pack", "check"); code != ExitUsage {
		t.Errorf("no file: %d", code)
	}
}
