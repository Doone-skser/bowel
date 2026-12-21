package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oboo/moho/internal/settings"
)

// A large window draws larger and lays 总控 out wide; a small one keeps the
// board as it was. Large text has it too, in a window drawn less larger.
func TestWideBoard(t *testing.T) {
	for _, c := range []struct {
		w, h, zoom float32
		wide       bool
	}{{1060, 760, 1, false}, {1300, 900, 1, false}, {1440, 900, 1, true}, {1512, 945, 1.1, true}, {1728, 1080, 1.2, true}, {2560, 1400, 1.5, true}} {
		u := siteUI()
		siteGroups(u)
		tt := ui.NewTesterWith(u.view, c.w, c.h, ui.TesterOptions{ReduceMotion: true})
		tt.Advance(2 * time.Second)
		l := u.home.layout()
		if got := c.w / l.w; l.wide != c.wide || got < c.zoom-.01 || got > c.zoom+.01 {
			t.Errorf("%v×%v: wide %v, zoom %v", c.w, c.h, l.wide, got)
		}
		if dir := os.Getenv("BOWEL_WIDE_SHOTS"); dir != "" {
			wideShot(t, tt, dir, fmt.Sprintf("%v", c.w))
		}
		if !c.wide {
			continue
		}
		// A group pressed in the table has its nodes at the left; no drawer.
		u.focusOn("media")
		tt.Advance(2 * time.Second)
		if got := ui.Untrack(u.heroRoute); got != "media" {
			t.Errorf("the hero shows %q", got)
		}
		if dir := os.Getenv("BOWEL_WIDE_SHOTS"); dir != "" {
			wideShot(t, tt, dir, fmt.Sprintf("%v-media", c.w))
		}
		u.focusOn("")
		// Another cell opens as it does in a small window, and goes back.
		// 出口 and the row it is not in stay where they are.
		for x, still := range map[string][]string{
			"mode": {"hero", "traffic", "apps", "events"}, "takeover": {"hero", "traffic", "apps", "events"}, "map": {"hero", "traffic", "apps", "events"},
			"traffic": {"hero", "mode", "takeover", "map"}, "apps": {"hero", "mode", "takeover", "map"}, "events": {"hero", "mode", "takeover", "map"},
		} {
			u.home.open(x, "")
			tt.Advance(2 * time.Second)
			l := u.home.layout()
			for i, id := range l.ids {
				if slices.Contains(still, id) != l.stays(i) {
					t.Errorf("%v×%v, %s open: %s stays %v", c.w, c.h, x, id, l.stays(i))
				}
				if b := l.final[i]; id == x && (b.W < 500 || b.H < 400) {
					t.Errorf("%v×%v: %s open in %v", c.w, c.h, x, b)
				}
			}
			if dir := os.Getenv("BOWEL_WIDE_SHOTS"); dir != "" {
				wideShot(t, tt, dir, fmt.Sprintf("%v-open-%s", c.w, x))
			}
		}
		// 分组 squeezed comes back whole.
		u.openCell("groups")
		tt.Advance(2 * time.Second)
		if x := u.home.x.Peek(); x != "" {
			t.Errorf("分组 pressed beside an open cell: %q is open", x)
		}
		tt.Advance(2 * time.Second)
		// Small again, it is as it was.
		tt.Resize(1060, 760)
		tt.Advance(2 * time.Second)
		if l := u.home.layout(); l.wide || l.w != 1060 {
			t.Errorf("back at 1060: wide %v, %v wide", l.wide, l.w)
		}
	}
}

func wideShot(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestWideBoardLargeText(t *testing.T) {
	for _, c := range []struct {
		w, h, zoom float32
		wide       bool
	}{{1060, 760, 1, false}, {1440, 900, 1, true}, {1710, 1073, 1.1, true}} {
		u := siteUI()
		siteGroups(u)
		u.editSnap(func(s *Snapshot) { s.Settings = settings.Defaults.Clone(); s.Settings.LargeText = true })
		tt := ui.NewTester(u.view, c.w, c.h)
		tt.Advance(2 * time.Second)
		l := u.home.layout()
		if got := c.w / l.w; l.wide != c.wide || got < c.zoom-.01 || got > c.zoom+.01 {
			t.Errorf("%v×%v: wide %v, zoom %v", c.w, c.h, l.wide, got)
		}
		if dir := os.Getenv("BOWEL_WIDE_SHOTS"); dir != "" {
			wideShot(t, tt, dir, fmt.Sprintf("%v-large", c.w))
		}
	}
}

// What the events leave of their cell on the wide board is the connections'
// as they come, the group's alone with one shown.
func TestWideBoardLive(t *testing.T) {
	u := siteUI()
	siteGroups(u)
	tt := ui.NewTester(u.view, 1710, 1073)
	tt.Advance(2 * time.Second)
	if !tt.HasText("Arc → googlevideo.com") || !tt.HasText("Claude → api.anthropic.com") {
		t.Error("no connections under the events")
	}
	u.focusOn("ai")
	tt.Advance(2 * time.Second)
	if tt.HasText("Arc → googlevideo.com") || !tt.HasText("Claude → api.anthropic.com") {
		t.Error("with one group shown, not its connections alone")
	}
}
