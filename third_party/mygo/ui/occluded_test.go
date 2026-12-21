package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/style"
)

// occludedGPU is a GPU renderer that hears whether its window shows, as
// Metal's does.
type occludedGPU struct {
	told     []bool
	released int
}

func (g *occludedGPU) Render(*scene.Scene) error { return nil }
func (g *occludedGPU) Release()                  { g.released++ }
func (g *occludedGPU) SetOccluded(on bool)       { g.told = append(g.told, on) }

// occludableSurface is a surface that tells whether any of it shows.
type occludableSurface struct {
	platform.Surface
	occluded bool
}

func (s *occludableSurface) Occluded() bool { return s.occluded }
func (s *occludableSurface) RequestFrame()  {}
func (s *occludableSurface) Native() platform.SurfaceNative {
	return platform.SurfaceNative{HWND: 1}
}

// TestGPUToldOccluded checks that the GPU renderer hears when nothing of
// the window shows any more and when some of it shows again, and one made
// while none shows hears it as it is made, so that Metal's gives back its
// drawables, each as large as the window, for windows out of sight
// (#2040).
func TestGPUToldOccluded(t *testing.T) {
	t.Setenv("MYGO_GPU", "")
	var made []*occludedGPU
	newGPU = func(platform.SurfaceNative) (gpuRenderer, error) {
		g := &occludedGPU{}
		made = append(made, g)
		return g, nil
	}
	t.Cleanup(func() { newGPU = newGPURenderer })
	s := &occludableSurface{}
	// Shown, after its first frame.
	h := &windowHost{conn: &surface.Conn{Surface: s}, shown: true, last: &scene.Scene{}}
	h.e = newEngine(h)
	h.makeGPU()
	if len(made) != 1 || !slices.Equal(made[0].told, []bool{false}) {
		t.Fatalf("made: %d renderers, the first told %v", len(made), made[0].told)
	}
	g := made[0]
	s.occluded = true
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceHidden})
	s.occluded = false
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceShown})
	if want := []bool{false, true, false}; !slices.Equal(g.told, want) {
		t.Errorf("hidden then shown: told %v, want %v", g.told, want)
	}

	// The renderer made again while the window is out of sight, as after
	// the GPU went away, hears it at once.
	s.occluded = true
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceHidden})
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
	h.makeGPU()
	if len(made) != 2 || !slices.Equal(made[1].told, []bool{true}) {
		t.Errorf("made out of sight: %d renderers, the last told %v", len(made), made[len(made)-1].told)
	}
}

// deferringGPU is a GPU renderer whose frames draw nothing while defer
// is set, as Vulkan's does while GTK holds every DMA-BUF.
type deferringGPU struct {
	defer_   bool
	rendered []*scene.Scene
}

func (g *deferringGPU) Render(s *scene.Scene) error {
	g.rendered = append(g.rendered, s)
	return nil
}
func (g *deferringGPU) Release()       {}
func (g *deferringGPU) Deferred() bool { return g.defer_ }

// sizedSurface is a surface of a size, that counts the frames asked for.
type sizedSurface struct {
	platform.Surface
	asked int
}

func (s *sizedSurface) Size() (float64, float64, float64) { return 40, 30, 1 }
func (s *sizedSurface) RequestFrame()                     { s.asked++ }
func (s *sizedSurface) Native() platform.SurfaceNative {
	return platform.SurfaceNative{HWND: 1}
}

// TestDeferredFrameDrawsAgain checks that a frame the GPU renderer
// deferred, drawing nothing, renders again in the next frame the surface
// sends, though nothing changed since, and only then.
func TestDeferredFrameDrawsAgain(t *testing.T) {
	t.Setenv("MYGO_GPU", "")
	g := &deferringGPU{defer_: true}
	newGPU = func(platform.SurfaceNative) (gpuRenderer, error) { return g, nil }
	t.Cleanup(func() { newGPU = newGPURenderer })
	s := &sizedSurface{}
	h := &windowHost{conn: &surface.Conn{Surface: s}, shown: true, gpuAsked: true}
	h.e = newEngine(h)
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceFrame})
	if len(g.rendered) != 1 || !h.deferred {
		t.Fatalf("rendered %d, deferred %v", len(g.rendered), h.deferred)
	}
	sc := g.rendered[0]
	// A buffer let go: the renderer asks for a frame, and the scene draws.
	g.defer_ = false
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceFrame})
	if len(g.rendered) != 2 || g.rendered[1] != sc {
		t.Fatalf("the frame after the deferred one rendered %d scenes", len(g.rendered)-1)
	}
	if h.deferred {
		t.Error("deferred after the scene drew")
	}
	// Nothing changed and nothing deferred: no frame renders.
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceFrame})
	if len(g.rendered) != 2 {
		t.Errorf("%d scenes rendered with nothing deferred", len(g.rendered))
	}
}

// TestOccludedWindowReclaimsGPUAndAtlases checks that a window staying hidden
// past hiddenReclaimAfter releases its GPU renderer and shrinks its glyph
// atlases, then cleanly recreates the renderer when shown again.
func TestOccludedWindowReclaimsGPUAndAtlases(t *testing.T) {
	t.Setenv("MYGO_GPU", "")
	prevAfter := hiddenReclaimAfter
	hiddenReclaimAfter = 10 * time.Millisecond
	t.Cleanup(func() { hiddenReclaimAfter = prevAfter })

	var made []*occludedGPU
	newGPU = func(platform.SurfaceNative) (gpuRenderer, error) {
		g := &occludedGPU{}
		made = append(made, g)
		return g, nil
	}
	t.Cleanup(func() { newGPU = newGPURenderer })

	posted := make(chan func(), 4)
	s := &occludableSurface{}
	h := &windowHost{
		conn:  &surface.Conn{Surface: s, Post: func(fn func()) { posted <- fn }},
		shown: true,
		last:  &scene.Scene{},
	}
	h.e = newEngine(h)
	attachedHosts[h] = struct{}{}
	t.Cleanup(func() { h.detach() })

	h.makeGPU()
	h.e.text.MaskAtlas.Grow()
	if h.e.text.MaskAtlas.W <= 256 {
		t.Fatalf("MaskAtlas did not grow before reclaim: %dx%d", h.e.text.MaskAtlas.W, h.e.text.MaskAtlas.H)
	}

	s.occluded = true
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceHidden})
	select {
	case fn := <-posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("reclaim timer did not fire")
	}

	if h.gpu != nil || made[0].released != 1 || !h.reclaimed {
		t.Fatalf("after hide reclaim: gpu=%v released=%d reclaimed=%v", h.gpu, made[0].released, h.reclaimed)
	}
	if h.e.text.MaskAtlas.W != 256 || h.e.text.MaskAtlas.H != 256 {
		t.Errorf("MaskAtlas not shrunk on reclaim: %dx%d", h.e.text.MaskAtlas.W, h.e.text.MaskAtlas.H)
	}

	// Showing the window again clears reclaimed and recreates the GPU renderer.
	s.occluded = false
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceShown})
	if h.reclaimed {
		t.Error("reclaimed still set after SurfaceShown")
	}
	h.makeGPU()
	if len(made) != 2 || h.gpu != made[1] {
		t.Fatalf("after show: made=%d gpu=%v", len(made), h.gpu)
	}
}

// TestLastWindowClosedReleasesAtlases: the glyph atlases the windows share
// go with the last window, though none was hidden long enough to reclaim
// them; a window that stays keeps them.
func TestLastWindowClosedReleasesAtlases(t *testing.T) {
	if len(attachedHosts) != 0 {
		t.Fatalf("%d windows left by other tests", len(attachedHosts))
	}
	host := func() *windowHost {
		h := &windowHost{conn: &surface.Conn{Surface: &occludableSurface{}}, shown: true, last: &scene.Scene{}}
		h.e = newEngine(h)
		attachedHosts[h] = struct{}{}
		return h
	}
	first, last := host(), host()
	atlas := first.e.text.MaskAtlas
	atlas.Grow()
	first.detach()
	if atlas.W <= 256 {
		t.Fatal("the atlas was released with a window left")
	}
	last.detach()
	if atlas.W != 256 || atlas.H != 256 {
		t.Errorf("the atlas stays %dx%d after the last window", atlas.W, atlas.H)
	}
}

// No other test waits for a window out of sight to free what left it: its
// timer would run in a test after the one that made the window.
func init() { unseenAfter = time.Hour }

// unseenSurface is a surface of a window none of which shows: it draws no
// frame it is asked for. One of a Wayland window on another workspace does
// not always tell so (Occluded), only its frames stay away. One that does
// is minimized here, which on Windows leaves it no size.
type unseenSurface struct {
	platform.Surface
	occluded bool
}

func (s *unseenSurface) Size() (float64, float64, float64) {
	if s.occluded {
		return 0, 0, 1
	}
	return 200, 400, 1
}

func (s *unseenSurface) Occluded() bool                           { return s.occluded }
func (s *unseenSurface) RequestFrame()                            {}
func (s *unseenSurface) SetCursor(platform.Cursor)                {}
func (s *unseenSurface) SetTextInput(platform.TextInputState)     {}
func (s *unseenSurface) UpdateAccessibility(*platform.AccessTree) {}
func (s *unseenSurface) Native() platform.SurfaceNative           { return platform.SurfaceNative{} }
func (s *unseenSurface) PresentPixels([]byte, int, int, int)      {}

// TestUnseenWindowFreesWhatLeft checks that a window out of sight whose
// content goes on changing keeps no more of it than it shows: the rows
// that left, with an exit transition or without, are freed though the
// surface draws no frame, whether it tells that the window is out of
// sight or its frames just stop coming. Bowel's live heap grew for as
// long as its window was on another workspace (Bowel #566). What it holds
// keeps the size it showed at, and is what it draws once shown again.
func TestUnseenWindowFreesWhatLeft(t *testing.T) {
	prev := unseenAfter
	unseenAfter = time.Millisecond
	t.Cleanup(func() { unseenAfter = prev })
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprintf("occluded=%v", told), func(t *testing.T) {
			posted := make(chan func(), 64)
			s := &unseenSurface{}
			h := &windowHost{conn: &surface.Conn{Surface: s, Post: func(fn func()) { posted <- fn }}}
			h.e = newEngine(h)
			t.Cleanup(h.detach)
			first := NewSignal(0)
			h.view = func() {
				For(func() []int {
					at := first.Get()
					return []int{at, at + 1, at + 2, at + 3, at + 4}
				}, self, func(i int) {
					Box().Style(style.Height(20), style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)),
						Animate(&Transition{Opacity: true, Animation: Animation{Duration: time.Millisecond}})).Children(func() { Text(fmt.Sprint(i)) })
				})
			}
			draw := func() { h.event(platform.SurfaceEvent{Kind: platform.SurfaceFrame}) }
			draw()
			nodes := len(h.e.nodes)
			if told {
				s.occluded = true
				h.event(platform.SurfaceEvent{Kind: platform.SurfaceHidden})
			}
			for i, runs := 0, true; i < 300; i++ {
				h.e.handle(func() { first.Set(5 * (i + 1)) })
				if !runs {
					continue
				}
				select {
				case fn := <-posted:
					fn()
				case <-time.After(2 * time.Second):
					t.Error("nothing ran for the window while it drew no frame")
					runs = false
				}
			}
			// Three times over: what shows, what leaves, and what left
			// since the last time.
			if n := len(h.e.nodes); n > 4*nodes {
				t.Errorf("%d nodes after 300 changes out of sight, from %d", n, nodes)
			}
			if n := len(h.e.retired) + len(h.e.moving); n > 4*nodes {
				t.Errorf("%d nodes kept after they left", n)
			}
			if h.e.width != 200 || h.e.height != 400 {
				t.Errorf("laid out out of sight at %v×%v, want 200×400", h.e.width, h.e.height)
			}

			s.occluded = false
			h.event(platform.SurfaceEvent{Kind: platform.SurfaceShown})
			for range 3 {
				time.Sleep(2 * time.Millisecond)
				draw()
			}
			// Glyphs alone: a machine with no fonts draws none, here or in fresh.
			if h.last == nil {
				t.Fatal("nothing drawn as the window shows again")
			}
			fresh := NewTester(func() {
				for i := range 5 {
					Box().Style(style.Height(20)).Children(func() { Text(fmt.Sprint(1500 + i)) })
				}
			}, 200, 400)
			if got, want := len(h.last.Glyphs), len(fresh.h.last.Glyphs); got != want {
				t.Errorf("shown again it draws %d glyphs, want %d", got, want)
			}
		})
	}
}
