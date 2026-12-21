package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"

	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/sysproxy"
)

// onDeskEnv marks a run of this test binary inside a MyGo app on a fake
// desktop, where windows are real to the app and nothing is on the screen.
const onDeskEnv = "BOWEL_TEST_DESK"

// TestMain runs the tests as ever, or, in the process onDesk starts, inside
// the app: the other tests run without a main loop, as they expect.
func TestMain(m *testing.M) {
	if os.Getenv(onDeskEnv) == "1" {
		os.Exit(apptest.Run(m))
	}
	os.Exit(m.Run())
}

// onDesk says whether the test runs on the fake desktop. Outside it, it runs
// the test there, in a process of its own, and reports what came of it.
func onDesk(t *testing.T) bool {
	t.Helper()
	if os.Getenv(onDeskEnv) == "1" {
		return true
	}
	if !desktopServices() {
		t.Skip("a computer's")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), onDeskEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("on the desktop: %v\n%s", err, out)
	} else if !bytes.Contains(out, []byte("--- PASS: "+t.Name())) {
		t.Errorf("did not run on the desktop:\n%s", out)
	}
	return false
}

// deskApp is the app as started with its window on the fake desktop, on a
// port of its own, with no core, and with the system proxy and the
// keyboard's shortcuts faked. hidden starts it in the menu bar. held is the
// shortcuts the system has for it.
func deskApp(t *testing.T, light, hidden bool) (a *App, held map[string]func()) {
	t.Helper()
	proxy := osProxy
	t.Cleanup(func() { osProxy = proxy })
	osProxy.check = func(int) (sysproxy.Status, error) { return sysproxy.Status{}, nil }
	osProxy.enable = func(string, int, []string) error { t.Error("the test tried to enable the system proxy"); return nil }
	osProxy.disable = func() error { t.Error("the test tried to disable the system proxy"); return nil }
	osProxy.snapshot = func() (sysproxy.Saved, error) { return sysproxy.Saved{}, nil }
	osProxy.restore = func(context.Context, sysproxy.Saved) error { return nil }

	held = map[string]func(){}
	reg, unreg := registerHotkey, unregisterHotkey
	t.Cleanup(func() { registerHotkey, unregisterHotkey = reg, unreg })
	registerHotkey = func(acc string, fn func()) error { held[acc] = fn; return nil }
	unregisterHotkey = func(acc string) { delete(held, acc) }

	after := trayTrimAfter
	trayTrimAfter = 50 * time.Millisecond
	t.Cleanup(func() { trayTrimAfter = after })

	dir, err := os.MkdirTemp("", "mh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	a, err = newApp()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.MixedPort, s.Lightweight, s.ToggleShortcut = freePortFor(t), light, "Ctrl+Alt+B"
	}); err != nil {
		t.Fatal(err)
	}
	mygo.RunOnMain(func() {
		registerFonts()
		a.startInterface(hidden)
		a.setupTray()
		a.startHotkey()
	})
	t.Cleanup(func() {
		mygo.RunOnMain(func() {
			a.mu.Lock()
			a.quitting = true
			tray := a.tray
			a.tray = nil
			a.mu.Unlock()
			if tray != nil {
				tray.Destroy()
			}
			for _, w := range mygo.Windows() {
				w.Destroy()
			}
		})
	})
	return a, held
}

// mainWin is the app's window, nil while it is let go.
func (a *App) mainWin() *mygo.Window {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.win
}

func waitDesk(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited for %s", what)
		}
	}
}

// letGo closes the window as its close button does, and waits for the
// interface to go.
func letGo(t *testing.T, a *App) {
	t.Helper()
	a.mainWin().Close()
	waitDesk(t, "the interface and its windows to go", func() bool {
		return a.mainWin() == nil && a.uiRef() == nil && len(mygo.Windows()) == 0
	})
}

// opened checks that the main window is there, in front and followed by its
// interface.
func opened(t *testing.T, a *App, how string) {
	t.Helper()
	w, u := a.mainWin(), a.uiRef()
	if w == nil || u == nil || u.win != w || !w.IsVisible() || !a.winShown.Load() {
		t.Fatalf("%s: window %v, interface %v, shown %v", how, w, u != nil, a.winShown.Load())
	}
}

// TestLightweightOffKeepsWindow: without 轻量模式, the default, a closed
// window is hidden and stays the window it was.
func TestLightweightOffKeepsWindow(t *testing.T) {
	if settings.Defaults.Lightweight {
		t.Fatal("on by default")
	}
	if !onDesk(t) {
		return
	}
	a, _ := deskApp(t, false, false)
	w, u := a.mainWin(), a.uiRef()
	w.Close()
	if w.IsVisible() || w.IsDestroyed() {
		t.Fatalf("closed: visible %v, destroyed %v", w.IsVisible(), w.IsDestroyed())
	}
	time.Sleep(10 * trayTrimAfter)
	if w.IsDestroyed() || a.mainWin() != w || a.uiRef() != u {
		t.Fatal("the window went with 轻量模式 off")
	}
	mygo.RunOnMain(a.showWindow)
	if opened(t, a, "shown again"); a.mainWin() != w {
		t.Fatal("another window")
	}
}

// TestLightweightReleases: closed, the window, its interface and what they
// hold go; each way in makes them again, and they tell what changed
// meanwhile.
func TestLightweightReleases(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, held := deskApp(t, true, false)
	opened(t, a, "started")
	w := a.mainWin()
	old := weak.Make(a.uiRef())
	letGo(t, a)
	if !w.IsDestroyed() {
		t.Fatal("the window was not destroyed")
	}
	waitDesk(t, "the interface to be collected", func() bool { runtime.GC(); return old.Value() == nil })

	if err := a.updateSettings(func(s *settings.Settings) { s.LogLevel = "debug" }); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		how  string
		open func()
	}{
		{"the tray's menu", a.showWindow},
		{"the shortcut", func() { held["Ctrl+Alt+B"]() }},
		{"a second start", func() { a.onSecondInstance(nil, "") }},
		{"opened again from Finder", func() { a.onReopen(false) }},
		{"a link", func() { a.onOpenURL("bowel://add-provider?url=https%3A%2F%2Fexample.com%2Fs") }},
	} {
		mygo.RunOnMain(c.open)
		opened(t, a, c.how)
		u := a.uiRef()
		waitDesk(t, "the settings as they are now", func() (ok bool) {
			mygo.RunOnMain(func() { ok = u.snap.Peek().Settings.LogLevel == "debug" })
			return ok
		})
		if c.how == "a link" {
			waitDesk(t, "the link's dialog", func() (ok bool) {
				mygo.RunOnMain(func() { ok = u.link.open.Peek() })
				return ok
			})
		}
		letGo(t, a)
	}
}

// TestLightweightBackAtOnce: a window brought back before the interface
// goes is the one that was there, and stays.
func TestLightweightBackAtOnce(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, _ := deskApp(t, true, false)
	w := a.mainWin()
	mygo.RunOnMain(func() {
		w.Hide()
		a.showWindow()
	})
	time.Sleep(10 * trayTrimAfter)
	if opened(t, a, "back at once"); a.mainWin() != w {
		t.Fatal("another window")
	}
}

// TestLightweightShortcutChanged: a shortcut changed while the interface is
// gone is the system's at once, and brings the window back; the old one is
// given up.
func TestLightweightShortcutChanged(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, held := deskApp(t, true, false)
	letGo(t, a)
	if err := a.updateSettings(func(s *settings.Settings) { s.ToggleShortcut = "Ctrl+Alt+J" }); err != nil {
		t.Fatal(err)
	}
	if held["Ctrl+Alt+B"] != nil || held["Ctrl+Alt+J"] == nil {
		t.Fatalf("the system has %d shortcuts, the new one: %v", len(held), held["Ctrl+Alt+J"] != nil)
	}
	mygo.RunOnMain(held["Ctrl+Alt+J"])
	opened(t, a, "the new shortcut")
	if err := a.updateSettings(func(s *settings.Settings) { s.ToggleShortcut = "" }); err != nil || len(held) != 0 {
		t.Fatalf("taken away: %v, %d left", err, len(held))
	}
}

// TestLightweightTrayPanel: with the interface gone, a click on the tray
// icon opens the panel, as it does otherwise, and not the main window. The
// interface stays while the panel is open and goes after it.
func TestLightweightTrayPanel(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, _ := deskApp(t, true, false)
	letGo(t, a)
	mygo.RunOnMain(a.togglePanel)
	u := a.uiRef()
	if u == nil || u.panel.win.Load() == nil {
		t.Fatal("no panel")
	}
	time.Sleep(10 * trayTrimAfter)
	if a.uiRef() != u || u.panel.win.Load() == nil {
		t.Fatal("the interface went with the panel open")
	}
	if a.winShown.Load() || a.mainWin().IsVisible() {
		t.Fatal("the main window came up with the panel")
	}
	mygo.RunOnMain(a.togglePanel)
	waitDesk(t, "the interface to go after the panel", func() bool { return a.uiRef() == nil && len(mygo.Windows()) == 0 })
}

// TestLightweightSettingsHold: an open settings window keeps the interface
// it belongs to, until it closes too.
func TestLightweightSettingsHold(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, _ := deskApp(t, true, false)
	u := a.uiRef()
	mygo.RunOnMain(u.openSettings)
	a.mainWin().Close()
	time.Sleep(10 * trayTrimAfter)
	if a.uiRef() != u || u.set.win.Load() == nil {
		t.Fatal("the interface went with 设置 open")
	}
	u.set.win.Load().Close()
	waitDesk(t, "the interface to go after 设置", func() bool { return a.uiRef() == nil && len(mygo.Windows()) == 0 })
}

// TestLightweightStartsHidden: opened at login into the menu bar, the
// interface is not made until it is asked for.
func TestLightweightStartsHidden(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, held := deskApp(t, true, true)
	if a.uiRef() != nil || len(mygo.Windows()) != 0 {
		t.Fatal("an interface was made")
	}
	if held["Ctrl+Alt+B"] == nil {
		t.Fatal("the shortcut was not registered")
	}
	mygo.RunOnMain(a.showWindow)
	opened(t, a, "asked for")
}

// TestLightweightTurnedOnHidden: turned on from a command while the window
// is hidden, it lets the interface go without another close.
func TestLightweightTurnedOnHidden(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, _ := deskApp(t, false, false)
	a.mainWin().Close()
	time.Sleep(10 * trayTrimAfter)
	if a.mainWin() == nil {
		t.Fatal("the window went with 轻量模式 off")
	}
	if err := a.updateSettings(func(s *settings.Settings) { s.Lightweight = true }); err != nil {
		t.Fatal(err)
	}
	waitDesk(t, "the interface to go", func() bool { return a.uiRef() == nil })
}

// TestLightweightSetting: the core does not hear of it, and the tools know
// its key while it is off.
func TestLightweightSetting(t *testing.T) {
	old := settings.Defaults.Clone()
	next := old.Clone()
	next.Lightweight = true
	if !appOnly(old, next) {
		t.Error("turning it on reloads the core")
	}
	if !slices.Contains(editable(old), "lightweight") {
		t.Error("the settings tools do not know lightweight")
	}
}
