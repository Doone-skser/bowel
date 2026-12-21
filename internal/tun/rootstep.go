//go:build (darwin || linux) && !ios

package tun

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// What root does with what the user could have written. The administrator
// prompt stays open for as long as the user takes to answer it, and any
// program of theirs can change a file of theirs meanwhile. So nothing the
// steps make root's is taken from such a file as it is: a short text (a
// sudoers or polkit rule) is in the command itself (WriteStep), which was
// fixed before the prompt, and the core, too long for that, is checked
// against a digest in the command once it is where only root can write
// (rootInstall).

// toolDirs are where the commands run as root are looked for, in the
// order pkexec's own PATH has them.
var toolDirs = []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// tool is a command's full path, or its bare name when it is in none of
// toolDirs (the PATH of pkexec and of osascript's root shell is those).
func tool(name string) string {
	for _, d := range toolDirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return name
}

// WriteStep writes text to path as root, with owner and mode. path's
// directory has to be one only root can write.
func WriteStep(path, text, owner, mode string) Step {
	return Step{tool("rm") + " -f ", path, " && printf %s ", text, " > ", path,
		" && " + tool("chown") + " " + owner + " ", path, " && " + tool("chmod") + " " + mode + " ", path}
}

// changedErr is the error for a root shell that said msg, nil unless it
// said the copy had changed.
func changedErr(msg string) error {
	if !strings.Contains(msg, changedMark) {
		return nil
	}
	return errors.New(changedText())
}

// rootInstall makes the copy staged at tmp, whose SHA-256 is sum, dst as
// root. rights are the commands that give "core", in the current
// directory, its owner and rights.
//
// The work is done in a directory root makes beside dst, so that taking
// dst's name is a rename, which keeps file capabilities. The user owns the
// directory around it and could put another in its place, so the shell
// goes into it and, once there, checks that it is root's and closed to
// everyone else: it works on relative names alone from then on, which
// nobody else can reach. The digest is of the copy made there.
func rootInstall(tmp, sum, dst, rights string) Step {
	return Step{"(s=", tmp, "; d=", dst, "; cd ", filepath.Dir(dst),
		` && w=$(` + tool("mktemp") + ` -d ./.mihomo-root.XXXXXX) && cd "$w" && [ "$(` + statOwner + `)" = 0:700 ] || exit 1; ` +
			tool("cp") + ` "$s" core && { h=$(` + sumCommand() + ` core) && [ "${h%% *}" = ` + sum + ` ] || { echo ` + changedMark + ` >&2; false; }; } && ` +
			rights + ` && ` + tool("mv") + ` -f core "$d"; r=$?; ` +
			tool("rm") + ` -f core; cd .. && ` + tool("rmdir") + ` "$w" 2>/dev/null; exit $r) && ` + tool("rm") + " -f ", tmp}
}
