//go:build !ios

package netsetup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/tun"
)

// Supported says whether this system has networksetup, and with it the
// rule.
const Supported = true

// run runs one command and returns what it printed.
func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Ready says whether the rule is installed for this user.
func Ready() bool { return ruleInstalled(RulePath(os.Getuid())) }

// ruleInstalled says whether path is a regular file owned by root, as
// sudo wants its rules. What it says is root's alone to read.
func ruleInstalled(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}

// installSteps writes the rule, whose text is in the command itself: a file
// of the user's could be changed while the prompt is open. It goes beside
// the others under a name sudo skips (it has a dot), is checked there,
// where no one but root can change it, and only then takes its name.
func installSteps(rule, dst string) []tun.Step {
	stage := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".new")
	return []tun.Step{
		tun.WriteStep(stage, rule, "root:wheel", "0440"),
		{"/usr/sbin/visudo -cqf ", stage},
		{"/bin/mv -f ", stage, " ", dst},
	}
}

// Authorize installs the rule for this user under one administrator
// dialog, which shows prompt. It returns tun.ErrCanceled when the user
// canceled.
func Authorize(prompt string) error {
	uid := os.Getuid()
	if err := tun.Admin(prompt, installSteps(Rule(uid), RulePath(uid))...); err != nil {
		return err
	}
	if !Ready() {
		return errors.New(i18n.T("授权后仍然无法更改系统代理和 DNS", "The system proxy and DNS still can't be changed after the authorization"))
	}
	return nil
}
