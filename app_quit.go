package main

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// quitLimit is the most quitting may take. The steps are bounded on their
// own and normally end well before it; it is there for what no one foresaw,
// as the session may be logging out and waiting for this app.
const quitLimit = 8 * time.Second

// quitWait is the most beforeQuit waits for the shutdown: quitLimit and
// some for what comes before its steps, as handing the core over, which
// has no limit of its own.
var quitWait = quitLimit + 4*time.Second

// quitStep is one thing to put right before the app goes.
type quitStep struct {
	name string
	run  func(ctx context.Context)
}

// runQuitSteps runs the steps side by side until they are done or ctx ends,
// and returns those that did not finish. A step that panics counts as done,
// so that it cannot take the others down with it.
func runQuitSteps(ctx context.Context, steps []quitStep) (unfinished []string) {
	type result struct {
		name string
		took time.Duration
	}
	done := make(chan result, len(steps))
	for _, s := range steps {
		go func() {
			start := time.Now()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("quit: %s: %v", s.name, r)
				}
				done <- result{s.name, time.Since(start)}
			}()
			s.run(ctx)
		}()
	}
	left := make([]string, 0, len(steps))
	for _, s := range steps {
		left = append(left, s.name)
	}
	var took []string
	for len(left) > 0 {
		select {
		case r := <-done:
			took = append(took, fmt.Sprintf("%s %dms", r.name, r.took.Milliseconds()))
			left = slices.DeleteFunc(left, func(n string) bool { return n == r.name })
		case <-ctx.Done():
			log.Printf("quit: gave up on %s (%s)", strings.Join(left, ", "), strings.Join(took, ", "))
			return left
		}
	}
	log.Printf("quit: %s", strings.Join(took, ", "))
	return nil
}

// beforeQuit takes bowel off the screen at once and cleans up behind it,
// with the main thread's loop still turning so that the app is not seen
// to hang. On the main thread.
func (a *App) beforeQuit(e *mygo.QuitEvent) {
	if a.leaving {
		e.PreventDefault() // a second quit, while the first is under way
		return
	}
	a.leaving = true
	defer func() { a.leaving = false }()
	if e.SessionEnding {
		// The session ends the core and the guard with it: nothing is left
		// for a new version, and the system goes back as on any quit.
		a.handingOver.Store(false)
	}
	for _, w := range mygo.Windows() {
		w.Hide()
	}
	// Taken away before it goes, so that nothing redraws it: a redraw
	// waits for the main thread, which waits here for the shutdown (#437).
	a.mu.Lock()
	tray := a.tray
	a.tray = nil
	a.mu.Unlock()
	if tray != nil {
		tray.Destroy()
	}
	if runtime.GOOS == "darwin" {
		mygo.App.Dock.Hide()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.shutdown()
	}()
	// Bounded, whatever the shutdown waits for: while this process runs it
	// holds the single instance lock, and every later launch, the update's
	// restart included, waits for it unseen (#437).
	pumpUntil(quitBound(done, quitWait))
}

// quitBound closes once done does, or after limit, whichever comes first.
func quitBound(done <-chan struct{}, limit time.Duration) <-chan struct{} {
	out := make(chan struct{})
	go func() {
		defer close(out)
		t := time.NewTimer(limit)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
			log.Printf("quit: shutdown still running after %s; quitting without it", limit)
		}
	}()
	return out
}

func (a *App) isQuitting() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.quitting
}

// shutdown puts back what bowel changed on the system and ends the core,
// in at most quitLimit; a restart for an update leaves all of it for the
// new version instead (handOver). It runs once, however often it is
// called. What it could not finish is left for the next launch: the copy
// of the system proxy stays on disk, and a core still there is ended
// before a new one starts.
func (a *App) shutdown() {
	a.quitOnce.Do(func() {
		a.mu.Lock()
		a.quitting = true
		a.mu.Unlock()
		a.stopDevWatch()
		stopMCP()
		stopCLI()
		stopNearby()
		// A restart for an update leaves the core, the system proxy, the
		// system's DNS servers and the gateway as they are, for the new
		// version to take over.
		if a.handingOver.Load() && a.handOver() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), quitLimit)
		defer cancel()
		// Side by side, so that the slow ones do not add up. Any order is
		// fine: all of it goes in the same moment anyway.
		runQuitSteps(ctx, []quitStep{
			{"gateway", a.quitGateway},
			{"system proxy", a.quitSystemProxy},
			{"system dns", a.quitSystemDNS},
			{"core", a.quitCore},
			{"update", a.quitUpdate},
		})
	})
}

// quitGateway ends the gateway: other devices lose the network now,
// forwarding goes back as it was, and the Mac may sleep again.
func (a *App) quitGateway(context.Context) {
	a.stopDHCP()
	if err := a.gw.Disable(); err != nil {
		log.Println("gateway:", err)
	}
}

// quitSystemProxy puts back what the system proxy had before bowel took
// it over: it must never point at a proxy that is gone.
func (a *App) quitSystemProxy(ctx context.Context) {
	a.proxyMu.Lock()
	defer a.proxyMu.Unlock()
	port := a.settings.Get().MixedPort
	s, err := osProxy.check(port)
	if err != nil {
		log.Println("system proxy:", err)
		return
	}
	if !s.Ours {
		a.dropProxyBackup() // another program has the proxy now
		return
	}
	if err := a.disableProxy(ctx, port); err != nil {
		log.Println("system proxy:", err)
	}
}

// quitCore ends the core for good, and saves the traffic counted so far.
func (a *App) quitCore(context.Context) {
	a.core.Close()
	a.mu.Lock()
	cancel := a.monCancel
	a.monCancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.mon.Flush()
}
