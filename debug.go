package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/settings"
)

// A development build runs beside the released app on the same Mac. Its
// data is apart already ("bowel Dev"), so what's left is the ports and the
// system's one proxy setting.
const (
	devMixedPort = 17899
	devDNSPort   = 11053
)

// separateFromRelease moves a development build off the released app's
// ports and starts it without taking over: it is turned on by hand in its
// window, for as long as that run. A port the user chose stays; the default
// one is never kept.
func (a *App) separateFromRelease() {
	core.LocalDNSPort = devDNSPort
	if _, err := a.settings.Update(func(s *settings.Settings) {
		s.Paused = true
		if s.MixedPort == settings.Defaults.MixedPort {
			s.MixedPort = devMixedPort
		}
	}); err != nil {
		log.Println("dev separation:", err)
	}
}

// debugDriver lets scripts drive a development build: with MOHO_DEBUG_DIR
// set under `mygo dev`, it runs the command written to <dir>/cmd and
// writes "ok" or an error to <dir>/out. Commands: "shot" (the main window
// to shot.png), "page <home|activity|providers>", "x <cell>" (expand a
// cell, "" to collapse), "drawer <route>" (its node drawer, "" to put it
// away), "sub <route>", "tools" (the developer tools list, past the
// first-run screen), "demo" (the demo's load), "cpu <seconds>" (a CPU
// profile to cpu.pprof), "hide" and "show" (the main window), "panel" (the
// menu bar panel, or away with it), "windows" (how many there are, to out).
// Off otherwise.
func (a *App) debugDriver() {
	dir := os.Getenv("MOHO_DEBUG_DIR")
	if dir == "" || !mygo.IsDev() {
		return
	}
	cmdFile := filepath.Join(dir, "cmd")
	for range time.Tick(250 * time.Millisecond) {
		b, err := os.ReadFile(cmdFile)
		if err != nil {
			continue
		}
		_ = os.Remove(cmdFile)
		out := a.debugRun(dir, strings.TrimSpace(string(b)))
		_ = os.WriteFile(filepath.Join(dir, "out.tmp"), []byte(out), 0o600)
		_ = os.Rename(filepath.Join(dir, "out.tmp"), filepath.Join(dir, "out"))
	}
}

func (a *App) debugRun(dir, cmd string) string {
	verb, arg, _ := strings.Cut(cmd, " ")
	switch verb { // what needs no window: 轻量模式 may have let it go
	case "show":
		mygo.RunOnMain(a.showWindow)
		return "ok"
	case "panel":
		mygo.RunOnMain(a.togglePanel)
		return "ok"
	case "windows":
		return strconv.Itoa(len(mygo.Windows()))
	}
	u := a.uiRef()
	if u == nil || u.win == nil {
		return "error: no window"
	}
	switch verb {
	case "shot":
		png, err := u.win.CapturePage()
		if err != nil {
			return "error: " + err.Error()
		}
		if err := os.WriteFile(filepath.Join(dir, "shot.png"), png, 0o600); err != nil {
			return "error: " + err.Error()
		}
	case "page":
		u.win.Update(func() { u.page.Set(arg) })
	case "x":
		u.win.Update(func() { u.home.open(arg, "") })
	case "sub":
		u.win.Update(func() { u.openRoutes(arg, "") })
	case "drawer": // a group's node drawer; "" puts it away
		u.win.Update(func() {
			if arg == "" {
				u.drawer.close()
				return
			}
			u.openDrawer(arg)
		})
	case "tools":
		u.win.Update(func() {
			u.setup.on.Set(false)
			u.page.Set("home")
			u.takeGo("tools")
		})
	case "demo":
		// The demo state, taking over, with a tick a second as the monitor
		// sends: the same load every run, to measure frames under.
		if u.demo.Swap(true) {
			return "ok"
		}
		s := fixture()
		s.Settings = a.settings.Get()
		u.win.Update(func() { u.setup.on.Set(false); u.snap.Set(s); u.snapSeq++ })
		go func() {
			i := 0
			for range time.Tick(time.Second) {
				t := fixtureTick(i)
				i++
				u.win.Update(func() { u.tick.Set(t); u.home.pushTick(t) })
			}
		}()
	case "cpu":
		// "cpu 8" profiles the next eight seconds to cpu.pprof.
		secs, err := strconv.Atoi(arg)
		if err != nil {
			return "error: " + err.Error()
		}
		f, err := os.Create(filepath.Join(dir, "cpu.pprof"))
		if err != nil {
			return "error: " + err.Error()
		}
		runtime.SetCPUProfileRate(500) // a frame is 16 ms; StartCPUProfile's 100 sees one sample of it
		if err := pprof.StartCPUProfile(f); err != nil {
			return "error: " + err.Error()
		}
		time.AfterFunc(time.Duration(secs)*time.Second, func() { pprof.StopCPUProfile(); _ = f.Close() })
	case "skin":
		u.win.Update(func() {
			u.setOpt(func(s *settings.Settings) { skinPick(s, arg) })
			u.snap.Update(func(s *Snapshot) { skinPick(&s.Settings, arg) })
		})
	case "hide":
		mygo.RunOnMain(func() {
			if a.win != nil {
				a.win.Hide()
			}
		})
	default:
		return "error: unknown command"
	}
	return "ok"
}
