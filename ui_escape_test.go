package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/settings"
)

// escape presses Escape and lets the frame after it settle.
func escape(tt *ui.Tester) {
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
}

// TestEscapePutsTheWindowAway: in the main window Escape steps back first,
// and only with nothing left to step back from hides the window; a held
// Escape's repeats never do.
func TestEscapePutsTheWindowAway(t *testing.T) {
	u := fixtureUI()
	tt := ui.NewTester(u.view, 1060, 760)
	tt.MoveTo(ui.Point{X: 1040, Y: 740})
	tt.Advance(time.Second)
	u.home.x.Set("traffic")
	tt.Frame()
	tt.Advance(time.Second)

	escape(tt)
	if u.home.x.Peek() != "" || u.home.sub.Peek() != "" || u.closes != 0 {
		t.Fatalf("first Escape: x %q sub %q closes %d, want the whole board", u.home.x.Peek(), u.home.sub.Peek(), u.closes)
	}
	tt.KeyRepeat(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if u.closes != 0 {
		t.Fatalf("a held Escape's repeat hid the window")
	}
	escape(tt)
	if u.closes != 1 {
		t.Fatalf("Escape on the whole board: closes %d, want 1", u.closes)
	}
	noUntracked(t, tt)
}

func escapeWithOpenConnection(t *testing.T) (*UI, *ui.Tester) {
	t.Helper()
	u := actUI(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if err := tt.Click("api.anthropic.com:443"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("复制域名") {
		t.Fatal("connection detail did not open")
	}
	return u, tt
}

// With the expanded connection gone there is no detail to close.
func TestEscapeAfterConnectionLeaves(t *testing.T) {
	u, tt := escapeWithOpenConnection(t)
	u.act.apply(nil, nil)
	tt.Advance(time.Second)
	tt.ClickAt(ui.Point{X: 1040, Y: 740})
	escape(tt)
	if u.closes != 1 {
		t.Fatal("Escape did not hide the window after the connection left")
	}
}

// TestEscapeInTheLog: an open connection closes first; a text field keeps
// Escape while it has the focus (a search field clears on it), and the
// window has it again once the focus leaves.
func TestEscapeInTheLog(t *testing.T) {
	u, tt := escapeWithOpenConnection(t)
	escape(tt)
	if u.act.open.Peek() != "" || u.closes != 0 {
		t.Fatalf("Escape with a connection open: open %q closes %d", u.act.open, u.closes)
	}

	if err := tt.Click("筛选连接"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	escape(tt)
	if u.closes != 0 {
		t.Fatalf("Escape in an empty search field hid the window")
	}
	// It gave the focus up (TestEscapeLeavesATextField): back in the field.
	if err := tt.Click("筛选连接"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Type("zzzz")
	tt.Advance(time.Second)
	escape(tt)
	if u.act.q.Peek() != "" || u.closes != 0 {
		t.Fatalf("Escape in the search field: q %q closes %d, want it cleared", u.act.q, u.closes)
	}
	// Words that match a value (the app Arc) list it: Escape clears
	// them all the same, and the list goes with them.
	tt.Type("arc")
	tt.Advance(time.Second)
	if !tt.HasText("筛选为") {
		t.Fatalf("arc suggests nothing: %q", tt.Texts())
	}
	escape(tt)
	if u.act.q.Peek() != "" || u.closes != 0 || tt.HasText("筛选为") {
		t.Fatalf("Escape with suggestions: q %q closes %d, want them cleared", u.act.q, u.closes)
	}
	escape(tt)
	if u.closes != 0 {
		t.Fatalf("Escape in the cleared search field hid the window")
	}
	tt.ClickAt(ui.Point{X: 1040, Y: 740}) // off the field
	tt.Advance(time.Second)
	escape(tt)
	if u.closes != 1 {
		t.Fatalf("Escape after the search: closes %d, want 1", u.closes)
	}
	noUntracked(t, tt)
}

// TestEscapeLeavesSelectsAndSetup: a select's options open, and the first
// setup never hides on Escape.
func TestEscapeLeavesSelectsAndSetup(t *testing.T) {
	u := providersUIFixture(t)
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	// The options are the system's menu now, which takes Escape itself:
	// it never reaches the window, so only that they open is checked.
	if m := menuItems(t, tt, "每 12 小时"); !slices.Contains(m, "每 24 小时") || u.closes != 0 {
		t.Fatalf("auto-update options did not open: %q (closes %d)", m, u.closes)
	}

	u = setupFixture(t)
	tt = ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	escape(tt)
	if u.closes != 0 {
		t.Fatalf("Escape in the first setup hid the window")
	}
	noUntracked(t, tt)
}

// TestEscapeClosesSettings: Escape clears a search, then closes, but not
// from a text field, whose edit it would lose.
func TestEscapeClosesSettings(t *testing.T) {
	u := fixtureUI()
	u.editSnap(func(s *Snapshot) { s.Settings = settings.Defaults.Clone() })
	tt := ui.NewTesterWith(u.settingsView, 760, 900, ui.TesterOptions{})
	tt.Advance(time.Second)

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Advance(time.Second)
	escape(tt)
	if u.closes != 0 {
		t.Fatalf("Escape in the empty search field closed settings")
	}

	u.set.query.Set("端口")
	tt.Frame()
	tt.ClickAt(ui.Point{X: 5, Y: 890}) // off the field: the focus leaves it
	tt.Advance(time.Second)
	if u.set.query.Peek() != "端口" {
		t.Fatalf("the click off the field changed the search to %q", u.set.query)
	}
	escape(tt)
	if u.set.query.Peek() != "" || u.closes != 0 {
		t.Fatalf("Escape with a search: query %q closes %d, want it cleared", u.set.query, u.closes)
	}
	escape(tt)
	if u.closes != 1 {
		t.Fatalf("Escape in settings: closes %d, want 1", u.closes)
	}
	noUntracked(t, tt)
}

// TestEscapeClosesWhatsNew: What's new closes on Escape as on ⌘W.
func TestEscapeClosesWhatsNew(t *testing.T) {
	u := fixtureUI()
	tt := ui.NewTesterWith(u.changelogView, 560, 700, ui.TesterOptions{})
	tt.Advance(time.Second)
	escape(tt)
	if u.closes != 1 {
		t.Fatalf("Escape in What's new: closes %d, want 1", u.closes)
	}
	noUntracked(t, tt)
}
