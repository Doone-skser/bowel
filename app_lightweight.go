package main

// 轻量模式 (Settings.Lightweight, #655): closing the main window lets the
// whole interface go, the window, its scenes, textures and glyphs and the
// UI with its state, where without it the window only hides. The app behind
// it stays as it is: the tray, the core, the monitor, the MCP and command
// line sockets. interfaceUp makes the interface again for whatever needs it
// next: the tray, the global shortcut, a second start, a bowel:// link.
//
// It goes by the timer that trims a hidden window's memory (armTrayTrim),
// so a window brought back within trayTrimAfter is the one that was there.

import (
	"github.com/egoist/mygo"
)

// lightweight says whether a hidden interface is to be let go. Never on a
// phone, whose one window is the app.
func (a *App) lightweight() bool {
	return desktopServices() && a.settings != nil && a.settings.Get().Lightweight
}

// interfaceUp is the interface, made anew with its window hidden when 轻量模式
// let it go; nil in an app without one (`bowel daemon`) or on its way out.
// On the main thread.
func (a *App) interfaceUp() *UI {
	if u := a.uiRef(); u != nil || !a.hasGUI() || a.leaving || a.isQuitting() {
		return u
	}
	a.open(true)
	// What changed as it was made reached no interface: the next emit tells
	// it everything, whatever the last one said.
	a.mu.Lock()
	a.lastHash = [32]byte{}
	a.mu.Unlock()
	a.emit()
	return a.uiRef()
}

// releaseInterface lets the interface go in 轻量模式, once its window is
// hidden. held says that something still needs it, to be asked again later.
// On the main thread.
func (a *App) releaseInterface() (released, held bool) {
	a.mu.Lock()
	win, u, q := a.win, a.ui, a.quitting
	a.mu.Unlock()
	if win == nil || u == nil || q || a.leaving || a.winShown.Load() || !a.lightweight() {
		return false, false
	}
	if u.held() {
		return false, true
	}
	a.mu.Lock()
	a.win, a.ui = nil, nil
	a.mu.Unlock()
	skinsUI.CompareAndSwap(u, nil)
	win.Destroy()
	clearBakes()
	a.mu.Lock()
	delete(a.viewing, "window")
	delete(a.viewing, "panel")
	a.mu.Unlock()
	return true, false
}

// held says whether something besides the main window uses the interface:
// another window of the app's, as 设置 or the menu bar panel, or another
// Bowel waiting for an answer to what it offers. On the main thread.
func (u *UI) held() bool {
	for _, w := range mygo.Windows() {
		if w != u.win {
			return true
		}
	}
	return u.near.ask.Peek() != nil
}
