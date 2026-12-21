package main

import (
	"testing"

	"github.com/egoist/mygo"
)

// TestReopenShowsHiddenWindow: opened again from Finder while hidden in the
// menu bar, the app shows the window it has, 轻量模式 or not; with a window
// on the screen, or on its way out, it leaves things be.
func TestReopenShowsHiddenWindow(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, _ := deskApp(t, false, false)
	w := a.mainWin()
	reopen := func(visible bool) { mygo.RunOnMain(func() { a.onReopen(visible) }) }
	setQuitting := func(on bool) { a.mu.Lock(); a.quitting = on; a.mu.Unlock() }

	w.Close()
	for _, c := range []struct {
		how      string
		visible  bool
		set, put func()
	}{
		{"another window on the screen", true, func() {}, func() {}},
		{"leaving", false, func() { a.leaving = true }, func() { a.leaving = false }},
		{"quitting", false, func() { setQuitting(true) }, func() { setQuitting(false) }},
	} {
		mygo.RunOnMain(c.set)
		reopen(c.visible)
		mygo.RunOnMain(c.put)
		if w.IsVisible() {
			t.Fatalf("%s: the window came back", c.how)
		}
	}
	reopen(false)
	if opened(t, a, "opened again from Finder"); a.mainWin() != w {
		t.Fatal("another window")
	}
}
