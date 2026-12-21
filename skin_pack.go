package main

// The skins as packs (docs/skin-format.md): the built-in ones embedded
// from skins/, and those registered from folders, installed from the
// gallery or loaded for development (skinpack.Register). Here they become
// the skins the settings offer, and what each draws over the window, the
// map and some controls, laid over them taking no input and hidden from
// accessibility.

import (
	"embed"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/skinpack"
)

// Only the built-in packs are embedded; the other folders of skins/ are in
// the gallery alone.
//
//go:embed skins/paper/skin.json skins/broadsheet/skin.json skins/phosphor/skin.json skins/neon/skin.json
//go:embed skins/blueprint/skin.json skins/sakura/skin.json skins/shanshui/skin.json skins/celadon/skin.json
//go:embed skins/dunhuang/skin.json skins/dusk/skin.json skins/aurora/skin.json skins/obsidian/skin.json
//go:embed skins/riso/skin.json skins/mrrobot/skin.json skins/machine/skin.json skins/samaritan/skin.json
//go:embed skins/christmas/skin.json
//go:embed skins/aurora/*.png
var skinFS embed.FS

// builtinSkins are the packs the app always has, in the order the settings
// offer them; the first is the default.
var builtinSkins = []string{"paper", "broadsheet", "phosphor", "neon", "blueprint", "sakura",
	"shanshui", "celadon", "dunhuang", "dusk", "aurora", "obsidian", "riso", "mrrobot", "machine", "samaritan", "christmas"}

// skins are the looks to pick, the built-in ones first, then the
// registered ones; the first is the default. They are made again when the
// packs change (skinsChanged).
var skins = loadSkins()

func loadSkins() []skin {
	sub, err := fs.Sub(skinFS, "skins")
	if err == nil {
		err = skinpack.SetBuiltin(sub, builtinSkins)
	}
	if err != nil {
		// The embedded packs are the app's own: tests catch this.
		log.Printf("skins: %v", err)
	}
	return makeSkins()
}

func init() { skinpack.OnChange(skinsChanged) }

// makeSkins is the skins of the packs there are now, and tells the
// settings their ids.
func makeSkins() []skin {
	all := skinpack.All()
	list := make([]skin, 0, len(all))
	ids := make([]string, 0, len(all))
	for _, pk := range all {
		list = append(list, skin{id: pk.ID, pack: pk, light: packPal(pk, pk.Light), dark: packPal(pk, pk.Dark), accent: pk.Accent})
		ids = append(ids, pk.ID)
	}
	if len(list) == 0 {
		panic("no skins")
	}
	settings.SetSkins(ids)
	return list
}

// skinsUI is the interface to draw again when the packs change.
var skinsUI atomic.Pointer[UI]

// skinsChanged makes the skins again on the main thread, and draws the
// windows in them.
func skinsChanged() {
	u := skinsUI.Load()
	if u == nil || u.win == nil {
		// Before the interface, or while 轻量模式 has let it go.
		skins = makeSkins()
		return
	}
	u.win.Update(func() {
		skins = makeSkins()
		u.settingsRedraw()
	})
}

// packPal is a pack's palette as the interface draws it.
func packPal(pk *skinpack.Pack, pp *skinpack.Palette) *pal {
	if pp == nil {
		return nil
	}
	l := pk.Look
	p := &pal{
		dark:  pp.Dark,
		paper: pp.Paper, paper2: pp.Paper2, card: pp.Card, sheet: pp.Sheet,
		ink: pp.Ink, ink2: pp.Ink2, mute: pp.Mute, faint: pp.Faint,
		hair: pp.Hair, hair2: pp.Hair2, hover: pp.Hover,
		signal: pp.Signal, good: pp.Good, warn: pp.Warn,
		route: map[string]style.Color{},
		font:  skinpack.Face(l.Font), display: skinpack.Face(l.Display), round: l.Round, glow: pp.Glow,
		pick: l.Pick, tags: l.Tags, marker: l.Marker, caps: l.Caps, console: l.Console,
		pack: pk,
	}
	if l.Label != "" {
		p.label = skinpack.Face(l.Label)
	}
	for id, c := range pp.Route {
		p.route[id] = c
	}
	return p
}

// skinEnv is what p's pack draws with in r: still holds what moves where
// the window is not in use.
func skinEnv(pt *ui.Painter, p *pal, r ui.Rect, still bool) *skinpack.Env {
	return &skinpack.Env{
		Dark:     p.dark,
		Platform: "desktop",
		Motion:   r.W >= 700 && !still && skinMoves(pt),
		Lang:     i18n.Lang(),
		Scale:    pt.Scale(),
		Token: func(name string) (style.Color, bool) {
			switch name {
			case "accent":
				return p.accent, true
			case "onAccent":
				return p.onAccent, true
			case "accentLine":
				return p.accentLine, true
			}
			return style.Color{}, false
		},
	}
}

// skinDeco lays p's window surface over what is drawn before it in the
// element it is put in. place names the window, which keeps its own baked
// layers.
func skinDeco(p *pal, place string) { skinSurface(p, "window", place) }

// railPlace is skinDeco's place for the window with the navigation rail, a
// tablet's and a TV's: it has no title bar, so what a pack hangs from a
// desktop's or a phone's top (a Christmas skin's garland) would hang over
// the pages' own controls there, and is left out.
const railPlace = "rail"

// skinSurface lays surface of p's pack over the element it is put in: a
// box for each run of layers that hold still or twinkle, and one for each
// frames layer, so that its frames paint it alone.
func skinSurface(p *pal, surface, place string) {
	c := ui.Current()
	if p.pack == nil {
		return
	}
	s := p.pack.Surface(surface)
	if s == nil || len(s.Layers) == 0 {
		return
	}
	layers := tvStillLayers(s.Layers) // a TV's, those baked once (ui_tv_plain.go)
	if len(layers) == 0 {
		return
	}
	// An inactive window's skin holds still: each box repaints as the
	// window comes and goes.
	active := c.WindowActive()
	for i, run := range layerRuns(layers) {
		at := fmt.Sprintf("%s/%s/%d", place, surface, i)
		e := ui.Box().Key("skin-"+surface+"-"+fmt.Sprint(i)).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).IgnoreInput(true).AccessHidden(true)
		repaintOn(e, active.Get)
		e.Draw(func(pt *ui.Painter, r ui.Rect) { paintLayers(pt, r, p, run, at, !active.Peek()) })
	}
}

// layerRuns splits layers into runs: each frames layer alone, the others
// together.
func layerRuns(layers []*skinpack.Layer) [][]*skinpack.Layer {
	var runs [][]*skinpack.Layer
	var cur []*skinpack.Layer
	for _, l := range layers {
		if l.Motion == "frames" {
			if len(cur) > 0 {
				runs = append(runs, cur)
				cur = nil
			}
			runs = append(runs, []*skinpack.Layer{l})
			continue
		}
		cur = append(cur, l)
	}
	if len(cur) > 0 {
		runs = append(runs, cur)
	}
	return runs
}

// bakeMasksMax is the most paths and texts a layer that holds still may
// draw and be baked (skinpack.Pack.Masks).
const bakeMasksMax = 12

// skinFrozen, when set, is the moment every pack draws at: its twinkle
// layers at phase, its frames layers at time seconds. Only bowel skin
// render sets it, for a still picture of the app at a chosen moment.
var skinFrozen *struct {
	time  float64
	phase int
}

// pickPlace starts the place of a skin card's texture in the settings.
const pickPlace = "pick-"

// framesAt is where each place's frames layers were in their last frame
// that moved, in seconds: where they stay while the window is not in use.
var framesAt = map[string]float64{}

// paintLayers paints layers of p's pack over r. Layers that hold still
// are baked (skin_bake.go), runs of them together. A twinkle layer steps
// every motion.twinkle in the wide window in use, asking to be painted at
// the next. A frames layer moves at its fps in that window, drawn on a
// GPU; in another window it stops where it last was, however often that
// window is painted; in a preview of one, on a CPU, or when skins hold
// still (skinMoves), it holds where it was at the start. A skin card's
// (pickPlace) is one picture, whatever its layers are: it never moves, and
// drawn live, each frame the settings scroll drew all of it again, with the
// masks its shapes are clipped by worked out on the CPU.
func paintLayers(pt *ui.Painter, r ui.Rect, p *pal, layers []*skinpack.Layer, place string, still bool) {
	pk := p.pack
	env := skinEnv(pt, p, r, still)
	if strings.HasPrefix(place, railPlace+"/") {
		env.Platform = railPlace // neither a desktop nor a phone to the pack
	}
	now := pt.Now()
	var static []*skinpack.Layer
	group := 0
	flush := func() {
		if len(static) == 0 {
			return
		}
		run := static
		static = nil
		key := p.look() ^ pk.Serial*0x9e3779b97f4a7c15 ^ uint64(group)<<56
		paintBaked(pt, r, fmt.Sprintf("%s#%d", place, group), key, func(cp *ui.Painter, rr ui.Rect, bake float32) {
			e := *env
			e.Bake = bake
			for _, l := range run {
				pk.DrawLayer(cp, rr, l, &e)
			}
		})
		group++
	}
	for _, l := range layers {
		if !pk.LayerOn(l, r.W, r.H, env) {
			continue
		}
		if strings.HasPrefix(place, pickPlace) && skinFrozen == nil {
			static = append(static, l)
			continue
		}
		switch l.Motion {
		case "twinkle":
			flush()
			e := *env
			if skinFrozen != nil {
				e.Phase = skinFrozen.phase
			} else if env.Motion {
				step := time.Duration(pk.Twinkle) * time.Millisecond
				at := now.UnixNano()
				pt.RepaintAfter(step - time.Duration(at%int64(step)))
				e.Phase = int(at / int64(step))
			}
			pk.DrawLayer(pt, r, l, &e)
		case "frames":
			flush()
			e := *env
			if skinFrozen != nil {
				e.Time = skinFrozen.time
			} else if env.Motion && pt.Accelerated() {
				e.Time = float64(now.UnixNano()%int64(time.Hour)) / 1e9
				framesAt[place] = e.Time
				fps := l.FPS
				if fps <= 0 || fps > 30 {
					fps = 30
				}
				pt.AnimationFrameRate(fps)
			} else if still && r.W >= 700 && skinMoves(pt) {
				e.Time = framesAt[place]
			}
			pk.DrawLayer(pt, r, l, &e)
		default:
			// A layer of many paths or texts draws in the frame: baked, the
			// masks the atlas had no room for would be missing for as long
			// as the bake is kept.
			// A TV bakes it all the same, baking it again until the atlas
			// has had room for all (paintBaked): drawn in every frame, it
			// costs a TV's GPU more than the rest (ui_tv_plain.go).
			if pk.Masks(l, r.W, r.H, env) > bakeMasksMax && !tvPlain() {
				flush()
				pk.DrawLayer(pt, r, l, env)
				continue
			}
			static = append(static, l)
		}
	}
	flush()
	// A place that bakes fewer runs now keeps no bitmap of the ones before.
	for g := group; ; g++ {
		k := fmt.Sprintf("%s#%d", place, g)
		if bakes[k] == nil {
			break
		}
		delete(bakes, k)
	}
}

// mapSurface paints the map surface of p's pack over the map's ground r,
// over its land and under its routes, in a map not too small to hold it.
func mapSurface(pt *ui.Painter, r ui.Rect, p *pal, still bool) {
	if p.pack == nil {
		return
	}
	s := p.pack.Surface("map")
	if s == nil || r.W < s.MinSize[0] || r.H < s.MinSize[1] {
		return
	}
	paintLayers(pt, r, p, s.Layers, "map", still)
}

// cardSurface paints the card surface of p's pack, the texture shown
// small, over r: in the settings' skin card.
func cardSurface(pt *ui.Painter, r ui.Rect, p *pal, place string) {
	if p.pack == nil {
		return
	}
	if s := p.pack.Surface("card"); s != nil {
		paintLayers(pt, r, p, s.Layers, place, true)
	}
}

// adorn draws target's items of p's pack on the element it is put in, a
// control with corners of radius: snow on its top edge, a ribbon round it.
// They may rise the pack's room above it. It takes no input and is hidden
// from assistive technology; a pack with nothing for target puts nothing
// there.
func adorn(p *pal, target string, radius float32) {
	pk := p.pack
	if pk == nil || !pk.HasAdorn(target) {
		return
	}
	room := pk.Room
	// The pack is the look's, and the root makes the tree again when the
	// look changes: room holds still while this box lasts.
	ui.Box().Key("adorn-"+target).Style(style.Position(style.Absolute), style.Top(-room), style.Left(0), style.Right(0), style.Bottom(0)).IgnoreInput(true).AccessHidden(true).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			env := skinEnv(pt, p, r, true)
			env.Radius = radius
			pk.DrawAdorn(pt, ui.Rect{X: r.X, Y: r.Y + room, W: r.W, H: r.H - room}, target, env)
		})
}

// draws says whether p's pack draws target itself, in place of the app's
// own fill, border or mark.
func (p *pal) draws(target string) bool { return p.pack != nil && p.pack.HasAdorn(target) }

// drawFace draws target's items as the face of a control at r.
func drawFace(pt *ui.Painter, r ui.Rect, p *pal, target string, on bool, cell string) {
	env := skinEnv(pt, p, r, true)
	env.On, env.Cell = on, cell
	p.pack.DrawAdorn(pt, r, target, env)
}

// watchSkinDir registers the pack in dir and registers it again whenever
// a file in it changes, until stop is closed: the development hook, which
// draws a pack being written as it is saved. Its findings are logged.
func watchSkinDir(dir string, stop <-chan struct{}) {
	var last time.Time
	var mu sync.Mutex
	check := func() {
		newest := time.Time{}
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
					newest = info.ModTime()
				}
			}
			return nil
		})
		mu.Lock()
		defer mu.Unlock()
		if !newest.After(last) {
			return
		}
		last = newest
		if pk, err := skinpack.Register(dir); err != nil {
			log.Printf("skin %s: %v", dir, err)
		} else {
			for _, f := range pk.Check() {
				log.Printf("skin %s: %s", pk.ID, f)
			}
			log.Printf("skin %s: loaded %s %s", dir, pk.ID, pk.Version)
		}
	}
	check()
	t := time.NewTicker(400 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			check()
		}
	}
}

// skinDevDir is the folder BOWEL_SKIN_DEV names: a pack to load and
// reload on every save, for whoever is writing one.
func startSkinDev() {
	if dir := os.Getenv("BOWEL_SKIN_DEV"); dir != "" {
		go watchSkinDir(dir, nil)
	}
}
