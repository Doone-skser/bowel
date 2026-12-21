//go:build (darwin || linux) && !ios

package tun

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// asUser runs the step with sh as this user: root's checks are for this
// user's id, and the commands only root may run are left out.
func asUser(t *testing.T, st Step) (string, error) {
	t.Helper()
	var b strings.Builder
	for i, p := range st {
		if i%2 == 0 {
			b.WriteString(p)
		} else {
			b.WriteString("'" + strings.ReplaceAll(p, "'", `'\''`) + "'")
		}
	}
	sh := strings.ReplaceAll(b.String(), "= 0:700", "= "+strconv.Itoa(os.Getuid())+":700")
	out, err := exec.Command("/bin/sh", "-c", sh).CombinedOutput()
	return string(out), err
}

// stagedCore is a copy waiting for the prompt, and the copy in use.
func stagedCore(t *testing.T) (tmp, sum, dst string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "it's a b")
	src := filepath.Join(t.TempDir(), "core")
	if err := os.WriteFile(src, []byte("the core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst = filepath.Join(dir, "mihomo")
	if err := os.WriteFile(dst, []byte("in use"), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp, sum, err := copyTemp(src, dir)
	if err != nil {
		t.Fatal(err)
	}
	return tmp, sum, dst
}

func noneLeft(t *testing.T, dst string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dst), ".mihomo-root.*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestRootInstall(t *testing.T) {
	tmp, sum, dst := stagedCore(t)
	if out, err := asUser(t, rootInstall(tmp, sum, dst, "/bin/chmod 0750 core")); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if b, _ := os.ReadFile(dst); string(b) != "the core" {
		t.Errorf("installed %q", b)
	}
	if fi, err := os.Stat(dst); err != nil || fi.Mode().Perm() != 0o750 {
		t.Errorf("mode %v, %v", fi, err)
	}
	if _, err := os.Lstat(tmp); err == nil {
		t.Error("the staged copy is left")
	}
	noneLeft(t, dst)
}

// A program that writes over the staged copy while the prompt is open, or
// puts another file or a link in its place, gets nothing installed, and
// the copy in use stays.
func TestRootInstallRefusesAChangedCopy(t *testing.T) {
	for name, change := range map[string]func(tmp string) error{
		"written over": func(tmp string) error { return os.WriteFile(tmp, []byte("not core"), 0o755) },
		"a link": func(tmp string) error {
			_ = os.Remove(tmp)
			return os.Symlink("/bin/sh", tmp)
		},
		"gone": os.Remove,
	} {
		tmp, sum, dst := stagedCore(t)
		if err := change(tmp); err != nil {
			t.Fatal(err)
		}
		out, err := asUser(t, rootInstall(tmp, sum, dst, "/bin/chmod 0750 core"))
		if err == nil {
			t.Errorf("%s: installed", name)
		}
		if name != "gone" && changedErr(out) == nil {
			t.Errorf("%s: said %q", name, out)
		}
		if b, _ := os.ReadFile(dst); string(b) != "in use" {
			t.Errorf("%s: dst is %q", name, b)
		}
		noneLeft(t, dst)
	}
}

// A directory that is not root's alone is not worked in.
func TestRootInstallWantsItsOwnDirectory(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("run as root")
	}
	tmp, sum, dst := stagedCore(t)
	st := rootInstall(tmp, sum, dst, "/bin/chmod 0750 core")
	var b strings.Builder
	for i, p := range st {
		if i%2 == 1 {
			p = "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
		}
		b.WriteString(p)
	}
	if out, err := exec.Command("/bin/sh", "-c", b.String()).CombinedOutput(); err == nil {
		t.Errorf("installed from a directory of the user's: %s", out)
	}
	if b, _ := os.ReadFile(dst); string(b) != "in use" {
		t.Errorf("dst is %q", b)
	}
}

// The rights are given to the copy in root's directory after the digest
// is checked, and dst's name is taken last.
func TestInstallStepOrder(t *testing.T) {
	st, err := installStep("/a b/.t", "ab12", "/a b/mihomo")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Join(st, "")
	at := -1
	for _, w := range []string{"mktemp", "0:700", `cp "$s" core`, "= ab12 ]", "chown root:", "chmod ", `mv -f core "$d"`} {
		i := strings.Index(s, w)
		if i <= at {
			t.Fatalf("%q is missing or out of order:\n%s", w, s)
		}
		at = i
	}
	if st[1] != "/a b/.t" {
		t.Errorf("the copy is not the first path: %q", st)
	}
}
