package main

// The global shortcut that shows the main window, or hides it when it is
// in front (#338). None is set until the user records one in 设置; the
// system then gives bowel the keys while it runs, whichever app is in
// front.

import (
	"fmt"
	"log"
	"sync"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/i18n"
)

// hotkeyState is the shortcut the system has for bowel. mu orders its
// changes: a new one from 设置, and the pause while one is recorded.
type hotkeyState struct {
	mu sync.Mutex
	// acc is the accelerator registered, "" when none is.
	acc string
	// paused: 设置 is recording new keys and the system has none of
	// bowel's, so that pressing the old ones there records them rather
	// than toggling the window.
	paused bool
}

// The system's shortcuts, which tests replace: they run no app.
var (
	registerHotkey = func(acc string, fn func()) error {
		return mygo.GlobalShortcut.RegisterWith(acc, mygo.GlobalShortcutOptions{
			Description: i18n.T("显示或隐藏 Bowel", "Show or hide Bowel"),
			OnKeys: func(keys string) { // Wayland: the desktop picks the keys
				if keys == "" {
					log.Printf("hotkey: the desktop bound no keys to %s", acc)
				}
			},
		}, fn)
	}
	unregisterHotkey = func(acc string) { mygo.GlobalShortcut.Unregister(acc) }
)

// hasGUI says whether the app runs with windows, and so can take keys:
// also while 轻量模式 has let them go.
func (a *App) hasGUI() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.headless && a.open != nil
}

// setHotkey makes acc the toggle's keys, in place of the ones before; ""
// takes them away. On a failure, as keys another app has, the ones before
// stay. Safe from any goroutine.
func (a *App) setHotkey(acc string) error {
	a.hk.mu.Lock()
	defer a.hk.mu.Unlock()
	if a.hk.paused || acc == a.hk.acc {
		return nil // paused, resumeHotkey takes the saved keys
	}
	old := a.hk.acc
	if old != "" {
		unregisterHotkey(old)
		a.hk.acc = ""
	}
	if acc == "" {
		return nil
	}
	if err := registerHotkey(acc, a.toggleWindow); err != nil {
		if old != "" && registerHotkey(old, a.toggleWindow) == nil {
			a.hk.acc = old
		}
		return fmt.Errorf(i18n.T("无法使用快捷键 %s：%v", "Can't use the shortcut %s: %v"), hotkeyLabel(acc), err)
	}
	a.hk.acc = acc
	return nil
}

// pauseHotkey lets go of the keys while 设置 records new ones, and
// resumeHotkey takes back the saved ones.
func (a *App) pauseHotkey() {
	if !a.hasGUI() {
		return
	}
	a.hk.mu.Lock()
	defer a.hk.mu.Unlock()
	if a.hk.acc != "" {
		unregisterHotkey(a.hk.acc)
		a.hk.acc = ""
	}
	a.hk.paused = true
}

func (a *App) resumeHotkey() {
	a.hk.mu.Lock()
	was := a.hk.paused
	a.hk.paused = false
	a.hk.mu.Unlock()
	if was {
		a.startHotkey()
	}
}

// startHotkey takes the saved keys, as the app starts.
func (a *App) startHotkey() {
	if !a.hasGUI() || !desktopServices() {
		return
	}
	if err := a.setHotkey(a.settings.Get().ToggleShortcut); err != nil {
		log.Println("hotkey:", err)
	}
}

// toggleWindow is the shortcut's press: the main window comes to the
// front, or goes away when it is there already. On the main thread.
func (a *App) toggleWindow() {
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	if a.isQuitting() {
		return
	}
	if win != nil && win.IsVisible() && !win.IsMinimized() && win.IsFocused() {
		win.Hide()
		return
	}
	a.showWindow()
}
