package main

// The user's own skins: packs made on this computer, mostly by an agent the
// user talks to, kept in the data folder (skingallery's Store.Mine) and put
// on without a copy of the source. Here is what the command line and the
// agents' tools (app_mcp_skins.go) share: finding a pack, keeping and
// wearing one, going back to the look before it, and drawing one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/nowindow"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/skingallery"
	"github.com/oboo/moho/internal/skinpack"
)

// mySkinsDir is the user's own packs' folder, in the data folder.
const mySkinsDir = "my-skins"

// skinFiles are the files of the pack id among those kept under data, the
// user's own first, or of the built-in one.
func skinFiles(data, id string) (fs.FS, error) {
	if !skingallery.ValidID(id) {
		return nil, fmt.Errorf("%q is not a skin id", id)
	}
	for _, root := range []string{mySkinsDir, "skins"} {
		dir := filepath.Join(data, root, id)
		if _, err := os.Stat(filepath.Join(dir, "skin.json")); err == nil {
			return os.DirFS(dir), nil
		}
	}
	if slices.Contains(builtinSkins, id) {
		return fs.Sub(skinFS, "skins/"+id)
	}
	return nil, fmt.Errorf(i18n.T("没有这款皮肤: %s", "No such skin: %s"), id)
}

// skinDir is a folder with the files of the pack id: where it is, or for a
// built-in one a temporary copy, which done removes.
func (a *App) skinDir(id string) (dir string, done func(), err error) {
	done = func() {}
	if st := skinStoreFor(a); st != nil {
		for _, p := range st.Installed() {
			if p.ID == id {
				return p.Dir, done, nil
			}
		}
	}
	files, err := skinFiles(a.dataDir, id)
	if err != nil {
		return "", done, err
	}
	tmp, err := os.MkdirTemp("", "bowel-skin-")
	if err != nil {
		return "", done, err
	}
	done = func() { os.RemoveAll(tmp) }
	if err := os.CopyFS(tmp, files); err != nil {
		done()
		return "", func() {}, err
	}
	return tmp, done, nil
}

// writtenSkin puts a skin.json given as JSON in a temporary folder, as a
// pack with no images; done removes it. It is indented, so that what reads
// it later, a person among them, finds a line for each field.
func writtenSkin(skin json.RawMessage) (dir string, done func(), err error) {
	done = func() {}
	if len(skin) > skingallery.MaxSkinJSON {
		return "", done, fmt.Errorf("skin: %d KB; at most %d KB", len(skin)>>10, skingallery.MaxSkinJSON>>10)
	}
	// A client may send the object as a string of JSON.
	var text string
	if json.Unmarshal(skin, &text) == nil {
		skin = json.RawMessage(text)
	}
	b := indentJSON(skin)
	if b == nil {
		return "", done, errors.New("skin: not JSON")
	}
	tmp, err := os.MkdirTemp("", "bowel-skin-")
	if err != nil {
		return "", done, err
	}
	done = func() { os.RemoveAll(tmp) }
	// A pack's folder has its id for a name.
	var m struct{ ID string }
	if json.Unmarshal(b, &m) != nil || !skingallery.ValidID(m.ID) {
		done()
		return "", func() {}, fmt.Errorf("id: %q: [a-z0-9-], 2-32 characters", m.ID)
	}
	dir = filepath.Join(tmp, m.ID)
	err = os.Mkdir(dir, 0o755)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "skin.json"), b, 0o644)
	}
	if err != nil {
		done()
		return "", func() {}, err
	}
	return dir, done, nil
}

// lookBefore is the look a skin put on by wearSkin replaced, kept in the
// folder of the user's own skins so that it outlives a restart. It holds
// while To is still what is worn: a skin picked in the window since is the
// user's own way on, with nothing to go back from.
type lookBefore struct {
	Skin   string `json:"skin"`
	Accent string `json:"accent"`
	To     string `json:"to"`
}

func (a *App) lookBeforePath() string { return filepath.Join(a.dataDir, mySkinsDir, "before.json") }

// skinBefore is the look to go back to, ok when there is one.
func (a *App) skinBefore() (b lookBefore, ok bool) {
	raw, err := os.ReadFile(a.lookBeforePath())
	if err != nil || json.Unmarshal(raw, &b) != nil {
		return b, false
	}
	return b, b.Skin != b.To && b.To == a.settings.Get().Skin && settings.KnownSkin(b.Skin)
}

// wearSkin puts the registered pack id on, with its theme color or accent
// when one is given, and keeps what it replaces to go back to.
func (a *App) wearSkin(id, accent string) error {
	pk := skinpack.Get(id)
	if pk == nil {
		return fmt.Errorf(i18n.T("没有这款皮肤: %s", "No such skin: %s"), id)
	}
	// The interface makes its list of skins again on the main thread, a
	// moment after a pack is registered: the settings must know it now.
	settings.SetSkins(skinIDs())
	if accent == "" {
		if accent = pk.Accent; !settings.ValidAccent(accent) {
			accent = settings.Defaults.Accent
		}
	}
	old := a.settings.Get()
	if err := a.updateSettings(func(s *settings.Settings) { s.Skin, s.Accent = id, accent }); err != nil {
		return err
	}
	if old.Skin == id {
		return nil // drawn again as it was saved: what was before stays
	}
	b, _ := json.Marshal(lookBefore{Skin: old.Skin, Accent: old.Accent, To: id})
	if err := os.MkdirAll(filepath.Join(a.dataDir, mySkinsDir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(a.lookBeforePath(), b, 0o644)
}

// skinBack puts the look before the last wearSkin back on, and says which.
func (a *App) skinBack() (string, error) {
	b, ok := a.skinBefore()
	if !ok {
		return "", errNoSkinBefore()
	}
	return b.Skin, a.wearSkin(b.Skin, b.Accent)
}

func errNoSkinBefore() error {
	return errors.New(i18n.T("没有可以换回的皮肤", "There is no earlier skin to go back to"))
}

// skinIDs are the packs there are, by id.
func skinIDs() []string {
	var ids []string
	for _, p := range skinpack.All() {
		ids = append(ids, p.ID)
	}
	return ids
}

// skinsRedrawn has the settings window list the packs again.
func (a *App) skinsRedrawn() {
	if u := a.uiRef(); u != nil {
		galleryUpdate(u, func() { skinGal.update(func(s *skinGalleryState) { s.rev++ }) })
	}
}

// drawSkin draws the pack in dir as `bowel skin render` does and returns the
// PNG. It runs that command: drawing the app in a pack takes the
// interface's globals for itself (renderApp), which the app is using.
// Tests replace it.
var drawSkin = func(ctx context.Context, dir, surface, appearance string) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "bowel-draw-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out := filepath.Join(tmp, "skin.png")
	args := []string{"skin", "render", dir, "--surface", surface, "--scale", "1", "--lang", i18n.Lang(), "-o", out}
	if appearance != "" {
		args = append(args, "--appearance", appearance)
	}
	cmd := nowindow.CommandContext(ctx, exe, args...)
	if said, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(said) > 0 {
			return nil, errors.New(strings.TrimSpace(string(said)))
		}
		return nil, err
	}
	return os.ReadFile(out)
}

// skinWarnings are what the engine's check says of the pack in dir that
// doesn't refuse it: contrast, most of all.
func skinWarnings(dir string) []string {
	out := []string{}
	p, err := skinpack.LoadDir(dir)
	if err != nil {
		return out
	}
	for _, f := range p.Check() {
		if f.Warn {
			out = append(out, f.String())
		}
	}
	return out
}

// readSkinJSON is the skin.json in dir.
func readSkinJSON(dir string) ([]byte, error) {
	f, err := os.Open(filepath.Join(dir, "skin.json"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, skingallery.MaxSkinJSON))
}
