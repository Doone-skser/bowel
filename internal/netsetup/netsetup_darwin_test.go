//go:build !ios

package netsetup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rule is checked before it takes its name, and under a name sudo
// skips until then (one with a dot).
func TestInstallSteps(t *testing.T) {
	dst := RulePath(501)
	if dst != "/private/etc/sudoers.d/bowel-netsetup-501" {
		t.Fatalf("RulePath = %q", dst)
	}
	steps := installSteps("the rule\n", dst)
	stage := "/private/etc/sudoers.d/.bowel-netsetup-501.new"
	if len(steps) != 3 {
		t.Fatalf("steps %v", steps)
	}
	if steps[0][1] != stage || steps[0][3] != "the rule\n" || !strings.Contains(steps[0][6], "chown root:wheel") || !strings.Contains(steps[0][8], "chmod 0440") {
		t.Errorf("install %v", steps[0])
	}
	if !strings.Contains(steps[1][0], "visudo -c") || steps[1][1] != stage {
		t.Errorf("check %v", steps[1])
	}
	if !strings.HasPrefix(steps[2][0], "/bin/mv") || steps[2][1] != stage || steps[2][3] != dst {
		t.Errorf("rename %v", steps[2])
	}
}

func TestReadyNeedsRoot(t *testing.T) {
	f := filepath.Join(t.TempDir(), "rule")
	if err := os.WriteFile(f, []byte(Rule(501)), 0o440); err != nil {
		t.Fatal(err)
	}
	if ruleInstalled(f) || ruleInstalled(filepath.Join(t.TempDir(), "missing")) {
		t.Error("a file of the user's counts as the installed rule")
	}
}
