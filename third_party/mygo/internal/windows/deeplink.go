//go:build windows && (amd64 || arm64)

package windows

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// URL schemes are registered for the current user under
// HKEY_CURRENT_USER\Software\Classes\<scheme>, whose shell\open\command
// runs the executable with the URL.

func schemeKey(scheme string) string { return `Software\Classes\` + scheme }

// openCommand is the command that opens URLs with this executable.
func openCommand() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return `"` + exe + `" "%1"`, nil
}

func (a appController) RegisterURLScheme(scheme, id, name string) error {
	cmd, err := openCommand()
	if err != nil {
		return err
	}
	key := schemeKey(scheme)
	exe := strings.TrimSuffix(strings.TrimPrefix(cmd, `"`), `" "%1"`)
	for _, v := range []struct{ path, name, value string }{
		{key, "", "URL:" + name},
		{key, "URL Protocol", ""},
		{key + `\DefaultIcon`, "", `"` + exe + `",0`},
		{key + `\shell\open\command`, "", cmd},
	} {
		if err := regSet(hkeyCurrentUser, v.path, v.name, v.value); err != nil {
			return err
		}
	}
	return nil
}

func (a appController) UnregisterURLScheme(scheme, id, name string) error {
	cmd, err := openCommand()
	if err != nil {
		return err
	}
	// The key, whether or not the user chose another application over it.
	if got, ok := regGet(hkeyCurrentUser, schemeKey(scheme)+`\shell\open\command`, ""); !ok || !strings.EqualFold(got, cmd) {
		return nil // another application's, or none
	}
	return regDeleteTree(hkeyCurrentUser, schemeKey(scheme))
}

func (a appController) IsURLSchemeRegistered(scheme, id, name string) bool {
	cmd, err := openCommand()
	if err != nil {
		return false
	}
	got, _ := a.URLSchemeHandler(scheme)
	return strings.EqualFold(got, cmd)
}

// URLSchemeHandler is the command that opens scheme: of the class the user
// chose in Settings (Default apps), else of the scheme's own, the user's
// before the machine's.
func (a appController) URLSchemeHandler(scheme string) (handler, name string) {
	class := scheme
	if v, ok := regGet(hkeyCurrentUser, `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\`+scheme+`\UserChoice`, "ProgId"); ok && v != "" {
		class = v
	}
	for _, root := range []uintptr{hkeyCurrentUser, hkeyLocalMachine} {
		if cmd, ok := regGet(root, schemeKey(class)+`\shell\open\command`, ""); ok && cmd != "" {
			exe := commandExe(cmd)
			return cmd, strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
		}
	}
	return "", ""
}

// commandExe is the program a registered command runs.
func commandExe(cmd string) string {
	if rest, ok := strings.CutPrefix(cmd, `"`); ok {
		exe, _, _ := strings.Cut(rest, `"`)
		return exe
	}
	exe, _, _ := strings.Cut(cmd, " ")
	return exe
}

func (a appController) SetURLSchemeHandler(scheme, handler string) error {
	exe := commandExe(handler)
	if st, err := os.Stat(exe); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("mygo: the program of %q is not there", handler)
	}
	key := schemeKey(scheme)
	for _, v := range []struct{ path, name, value string }{
		{key, "", "URL:" + scheme},
		{key, "URL Protocol", ""},
		{key + `\DefaultIcon`, "", `"` + exe + `",0`},
		{key + `\shell\open\command`, "", handler},
	} {
		if err := regSet(hkeyCurrentUser, v.path, v.name, v.value); err != nil {
			return err
		}
	}
	return nil
}
