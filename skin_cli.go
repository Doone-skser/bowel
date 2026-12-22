package main

// bowel skin: the loop of whoever writes a skin pack (docs/skin-format.md),
// an agent or a person. check validates a pack, render draws it to a PNG
// with the real engine on a CPU painter, without the app running, new starts
// one from a pack Bowel has, guide says how to write one, and export copies
// one out. None of it needs the source code. The commands that work on the
// running app (list, use, back, remove) are internal/cli's.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/skinpack"
	skinfiles "github.com/oboo/moho/skins"
)

const skinUsage = `bowel skin check <dir>
bowel skin render <dir> [--surface app|app-map|window|map|card|adorn] [--appearance light|dark]
                  [--size 1280x800] [--scale 2] [--time 3.2] [--phase 5] [--lang zh|zh-Hant|en|ja]
                  [--only <id>[,<id>]] -o out.png
bowel skin new <id> [--from paper] [--dir .]
bowel skin guide [schema]
bowel skin export <id> [--dir .]
bowel skin key <dir>

bowel skin list [--json]
bowel skin use <id|dir> [--json]
bowel skin back [--json]
bowel skin remove <id> [--json]
bowel skin submit <id|dir>`

func runSkinCLI(args []string) error { return skinCLI(args, os.Stdout) }

func skinCLI(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(out, skinUsage)
		return nil
	}
	pos, flags, err := skinArgs(args[1:])
	if err != nil {
		return err
	}
	switch args[0] {
	case "check":
		if len(pos) != 1 {
			return errors.New("usage: " + strings.Split(skinUsage, "\n")[0])
		}
		return skinCheck(pos[0], out)
	case "render":
		if len(pos) != 1 {
			return errors.New("usage: bowel skin render <dir> ... -o out.png")
		}
		return skinRender(pos[0], flags, out)
	case "key":
		if len(pos) != 1 {
			return errors.New("usage: bowel skin key <dir>")
		}
		d, err := skinpack.Digest(pos[0])
		if err != nil {
			return err
		}
		// The key of the pack's previews: its files, and the engine and app
		// that draw them.
		fmt.Fprintf(out, "%s-e%d\n", d, skinpack.EngineVersion)
		return nil
	case "guide":
		switch {
		case len(pos) == 0:
			_, err := io.WriteString(out, skinfiles.Guide)
			return err
		case len(pos) == 1 && pos[0] == "schema":
			_, err := out.Write(skinfiles.Schema)
			return err
		}
		return errors.New("usage: bowel skin guide [schema]")
	case "export":
		if len(pos) != 1 {
			return errors.New("usage: bowel skin export <id> [--dir .]")
		}
		return skinExport(pos[0], flags, out)
	case "new":
		if len(pos) != 1 {
			return errors.New("usage: bowel skin new <id> [--from paper] [--dir .]")
		}
		return skinNew(pos[0], flags, out)
	}
	return fmt.Errorf("unknown command %q\n%s", args[0], skinUsage)
}

// skinArgs splits args into positional ones and --flag value pairs, in
// any order; -o is --o.
func skinArgs(args []string) (pos []string, flags map[string]string, err error) {
	flags = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		if k, v, ok := strings.Cut(name, "="); ok {
			flags[k] = v
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, fmt.Errorf("%s needs a value", a)
		}
		flags[name] = args[i+1]
		i++
	}
	return pos, flags, nil
}

// skinCheck prints the pack's findings, one a line; an error among them
// fails.
func skinCheck(dir string, out io.Writer) error {
	pk, err := skinpack.LoadDir(dir)
	if err != nil {
		return err
	}
	bad := 0
	for _, f := range pk.Check() {
		fmt.Fprintln(out, f)
		if !f.Warn {
			bad++
		}
	}
	if bad > 0 {
		return fmt.Errorf("%s: %d error(s)", pk.ID, bad)
	}
	return nil
}

// skinRender draws one surface of the pack in dir, or its adornments on
// sample controls, or the app's main window wearing the pack (app, and
// app-map with the map open), into a PNG.
func skinRender(dir string, flags map[string]string, out io.Writer) error {
	pk, err := skinpack.LoadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range pk.Check() {
		if !f.Warn {
			fmt.Fprintln(out, f)
		}
	}
	dest := flags["o"]
	if dest == "" {
		return errors.New("render: -o out.png is missing")
	}
	surface := flagOr(flags, "surface", "window")
	dark := false
	switch a := flagOr(flags, "appearance", ""); a {
	case "dark":
		dark = true
	case "light":
	case "":
		dark = pk.Light == nil
	default:
		return fmt.Errorf("render: --appearance %q: light or dark", a)
	}
	pp := pk.Palette(dark)
	if pp == nil {
		return fmt.Errorf("render: %s has no %s palette", pk.ID, map[bool]string{false: "light", true: "dark"}[dark])
	}
	app := surface == "app" || surface == "app-map"
	defW, defH := 1280, 800
	if surface == "card" {
		defW, defH = 300, 160
	} else if surface == "adorn" {
		defW, defH = 720, 200
	}
	w, h := defW, defH
	if s := flags["size"]; s != "" {
		if _, err := fmt.Sscanf(s, "%dx%d", &w, &h); err != nil || w <= 0 || h <= 0 || w > 8192 || h > 8192 {
			return fmt.Errorf("render: --size %q: like 1280x800", s)
		}
	}
	scale, err := flagNum(flags, "scale", 2)
	if err != nil || scale <= 0 || scale > 4 {
		return fmt.Errorf("render: --scale: a number from 0 to 4")
	}
	t, err := flagNum(flags, "time", 0)
	if err != nil {
		return fmt.Errorf("render: --time: %v", err)
	}
	phase, err := flagNum(flags, "phase", 0)
	if err != nil {
		return fmt.Errorf("render: --phase: %v", err)
	}
	only := map[string]bool{}
	for _, id := range strings.Split(flags["only"], ",") {
		if id != "" {
			only[id] = true
		}
	}
	lang := flagOr(flags, "lang", "zh")
	if !i18n.Known(lang) {
		return fmt.Errorf("render: --lang %q: one of %s", lang, strings.Join(i18n.Languages, ", "))
	}
	if app {
		img, err := renderApp(dir, pk.ID, surface == "app-map", dark, lang, w, h, float32(scale), t, int(phase))
		if err != nil {
			return err
		}
		return savePNG(dest, img, out, fmt.Sprintf("%s: %s %s %dx%d at %gx\n", dest, pk.ID, surface, w, h, scale))
	}
	env := &skinpack.Env{Dark: dark, Platform: flagOr(flags, "platform", "desktop"), Motion: true,
		Phase: int(phase), Time: float64(t), Lang: lang, Scale: float32(scale)}
	var s *skinpack.Surface
	if surface != "adorn" {
		if s = pk.Surface(surface); s == nil {
			return fmt.Errorf("render: %s has no surface %q", pk.ID, surface)
		}
	}
	paper := pp.Paper
	if surface == "card" {
		paper = pp.Card
	}
	tt := ui.NewTesterWith(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(paper)).Draw(func(p *ui.Painter, r ui.Rect) {
			if surface == "adorn" {
				renderAdorn(p, r, pk, pp, env)
				return
			}
			for _, l := range s.Layers {
				if len(only) > 0 && !only[l.ID] {
					continue
				}
				if pk.LayerOn(l, r.W, r.H, env) {
					pk.DrawLayer(p, r, l, env)
				}
			}
		})
	}, float32(w), float32(h), ui.TesterOptions{Dark: dark, Now: time.Unix(0, 0)})
	tt.SetScale(float32(scale))
	tt.Frame()
	return savePNG(dest, tt.Image(), out, fmt.Sprintf("%s: %s %s %dx%d at %gx\n", dest, pk.ID, surface, w, h, scale))
}

func savePNG(dest string, img image.Image, out io.Writer, done string) error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	if err := os.WriteFile(dest, buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Fprint(out, done)
	return nil
}

// renderApp draws the app's main window wearing the pack in dir, over the
// demo state the website's screenshots show (demo_fixture.go): the Today
// board, or with mapOpen the map with its scene. The pack is registered
// for this render only, as the gallery would install it, in place of a
// built-in one of its id; no settings are read or written. What moves is
// held at t seconds and phase, as skinFrozen says.
// coverAt is the instant a cover is drawn at.
var coverAt = time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)

func renderApp(dir, id string, mapOpen, dark bool, lang string, w, h int, scale float32, t float64, phase int) (image.Image, error) {
	if _, err := skinpack.Register(dir); err != nil {
		return nil, fmt.Errorf("render: %v", err)
	}
	defer skinpack.Unregister(id)
	defer i18n.Set(i18n.Lang())
	i18n.Set(lang)
	skinFrozen = &struct {
		time  float64
		phase int
	}{t, phase}
	defer func() { skinFrozen = nil }()
	// Every time the cover shows is relative to one fixed instant, so the
	// same pack renders to the same bytes.
	at := func() time.Time { return coverAt }
	defer func(d, u func() time.Time) { demoNow, uiNow = d, u }(demoNow, uiNow)
	demoNow, uiNow = at, at

	u := fixtureUI()
	u.editSnap(func(s *Snapshot) {
		s.Settings = settings.Defaults.Clone()
		skinPick(&s.Settings, id)
		s.Settings.Appearance = map[bool]string{false: "light", true: "dark"}[dark]
	})
	view := u.view
	if mapOpen {
		// The map opens as the window does: a view writes no signal, so
		// the change is posted.
		view = func() {
			u.view()
			ui.Current().Post(func() { u.home.x.Set("map") })
		}
	}
	tt := ui.NewTesterWith(view, float32(w), float32(h), ui.TesterOptions{Dark: dark, Now: time.Unix(0, 0),
		ReduceMotion: true})
	tt.SetScale(scale)
	tt.Advance(time.Second)
	if mapOpen {
		tt.Advance(2 * time.Second)
	}
	tt.Frame()
	return tt.Image(), nil
}

// renderAdorn draws the controls adornments go on, in a row, each with its
// target's items.
func renderAdorn(p *ui.Painter, r ui.Rect, pk *skinpack.Pack, pp *skinpack.Palette, env *skinpack.Env) {
	accent := pp.Route["default"]
	if c, err := parseHex(pk.Accent); err == nil {
		accent = c
	}
	type control struct {
		target string
		w, h   float32
		radius float32
		fill   style.Color
	}
	controls := []control{
		{"tab-track", 220, 32, 16, pp.Paper2},
		{"status-pill", 96, 28, 14, pp.Card},
		{"round-button", 40, 40, 20, pp.Card},
		{"primary-button", 120, 36, 18, accent},
	}
	x := r.X + 24
	y := r.Y + r.H/2 - 10
	for _, c := range controls {
		box := ui.Rect{X: x, Y: y, W: c.w, H: c.h}
		p.Fill(box, c.fill, c.radius)
		p.Border(box, pp.Hair, 1, c.radius)
		e := *env
		e.Radius = c.radius
		pk.DrawAdorn(p, box, c.target, &e)
		x += c.w + 32
	}
}

func parseHex(s string) (style.Color, error) {
	if !regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(s) {
		return style.Color{}, fmt.Errorf("not #rrggbb: %q", s)
	}
	return style.Hex(s), nil
}

func flagOr(flags map[string]string, name, def string) string {
	if v, ok := flags[name]; ok {
		return v
	}
	return def
}

func flagNum(flags map[string]string, name string, def float64) (float64, error) {
	v, ok := flags[name]
	if !ok {
		return def, nil
	}
	return strconv.ParseFloat(v, 64)
}

var packID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// keptSkin are the files of the pack id that Bowel has here (skinFiles).
func keptSkin(id string) (fs.FS, error) {
	data, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return nil, err
	}
	return skinFiles(data, id)
}

// skinExport copies the pack id, one of the user's own say, to dir/id.
func skinExport(id string, flags map[string]string, out io.Writer) error {
	files, err := keptSkin(id)
	if err != nil {
		return err
	}
	dest := filepath.Join(flagOr(flags, "dir", "."), id)
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("export: %s is there already", dest)
	}
	if err := os.CopyFS(dest, files); err != nil {
		return err
	}
	fmt.Fprintln(out, dest)
	return nil
}

// skinNew starts a pack named id in dir/id from one Bowel has, built in,
// downloaded or the user's own: its files, with the id, names and version
// its own.
func skinNew(id string, flags map[string]string, out io.Writer) error {
	if !packID.MatchString(id) {
		return fmt.Errorf("new: %q is not an id: lowercase letters, digits and -, from 2 to 32", id)
	}
	from := flagOr(flags, "from", "paper")
	sub, err := keptSkin(from)
	if err != nil {
		return fmt.Errorf("new: %w", err)
	}
	dest := filepath.Join(flagOr(flags, "dir", "."), id)
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("new: %s is there already", dest)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(sub, path)
		if err != nil {
			return err
		}
		if path == "skin.json" {
			if data, err = renamePack(data, id); err != nil {
				return err
			}
		}
		return os.WriteFile(filepath.Join(dest, path), data, 0o644)
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: from %s; edit skin.json, then: bowel skin check %s, and bowel skin use %s\n", dest, from, dest, dest)
	return nil
}

// renamePack sets the top fields of a pack's JSON that make it a new one,
// keeping the order and text of the rest.
func renamePack(data []byte, id string) ([]byte, error) {
	set := func(key string, v any) error {
		b, _ := json.Marshal(v)
		re := regexp.MustCompile(`(?m)^(\s*"` + key + `"\s*:\s*)("(?:[^"\\]|\\.)*"|\{[^{}]*\})`)
		loc := re.FindSubmatchIndex(data)
		if loc == nil {
			return fmt.Errorf("new: no %q in the pack", key)
		}
		data = append(append(append([]byte{}, data[:loc[4]]...), b...), data[loc[5]:]...)
		return nil
	}
	if err := set("id", id); err != nil {
		return nil, err
	}
	if err := set("version", "0.1.0"); err != nil {
		return nil, err
	}
	if err := set("names", map[string]string{"zh": id, "en": id}); err != nil {
		return nil, err
	}
	// The first "id" of a pack somebody wrote may be a layer's.
	var got struct{ ID string }
	if json.Unmarshal(data, &got) != nil || got.ID != id {
		return nil, errors.New("new: the pack's own id comes after another in its skin.json; copy it and edit it by hand")
	}
	return data, nil
}
