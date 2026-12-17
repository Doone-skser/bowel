package main

// The core's own Tailscale (settings.Tailnet), on Android: a node of the
// tailnet inside the core (tsnet), for the phone that can't run the
// Tailscale app beside bowel, since Android lets one app at a time be the
// VPN. Ported from the Flutter app's bridge (mobile/bridge/tailnet.go):
// the same hostname, state folder and log lines, so that a node the
// Flutter app logged in (its state moved to <data>/core/tailscale) goes on
// as the same machine. Off Android nothing here touches the config.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
)

// canTailnet is whether the node is the app's to run: Android alone. A
// variable for the tests.
var canTailnet = onAndroid

// tailnetProbe is an address only the tailnet has: dialing it through the
// node makes the core start it, which it otherwise does on first use.
const tailnetProbe = "http://100.100.100.100/"

// tailnetHostname names the phone on the tailnet when the user hasn't: Go
// on Android can't read the name the phone was given. The Flutter app's.
const tailnetHostname = "bowel-android"

// tailnetLines is how many of the core's [Tailscale] lines are kept.
const tailnetLines = 200

// withTailnet is o, the developer networks' overlay, with the node in it
// when s turns it on: the node takes the tailnet, o keeps the rest. It is
// overlayOf's last step, so every reader of the overlay (the config, the
// route explanation, the rule order) sees the node.
func withTailnet(s settings.Settings, o devnet.Overlay) devnet.Overlay {
	if !canTailnet || !s.Tailnet.On {
		return o
	}
	return o.WithTsnet(tsnetOf(s.Tailnet))
}

// tsnetOf is the node as the core's config takes it.
func tsnetOf(t settings.Tailnet) devnet.Tsnet {
	host := t.Hostname
	if host == "" {
		host = tailnetHostname
	}
	return devnet.Tsnet{Hostname: host, AuthKey: t.AuthKey, ControlURL: t.Control(), Domain: t.Domain, StateDir: tailnetStateDir(t),
		AcceptRoutes: t.AcceptRoutes, Routes: t.Routes()}
}

// tailnetStateDir is the node's state folder, relative to the core's.
func tailnetStateDir(t settings.Tailnet) string {
	if t.StateID == "" {
		return core.TsnetStateDir
	}
	return filepath.Join(core.TsnetStateDir, t.StateID)
}

// tailnetStatus is the node as the Tailscale page shows it.
type tailnetStatus struct {
	// State: "off", "idle" (on, but the core hasn't started the node: it
	// does on first use), "starting", "login" (LoginURL waits), "on", or
	// "error" (Error says why).
	State    string
	LoginURL string
	Error    string
	Hostname string
}

// tailnetLog is what the core has said of its node since it last started
// it: the core can't be asked how its node is.
type tailnetLog struct {
	mu    sync.Mutex
	lines []string
	st    tailnetStatus // State, LoginURL and Error, as the lines say
	once  sync.Once
	// starting is set while a start of the node is under way.
	starting atomic.Bool
}

var tnet tailnetLog

// take reads one of the core's lines: its [Tailscale] ones say how the
// node is. It tells whether the line was one.
func (l *tailnetLog) take(line string) bool {
	if !strings.Contains(line, "[Tailscale](") {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
	if len(l.lines) > tailnetLines {
		l.lines = l.lines[len(l.lines)-tailnetLines:]
	}
	tailnetRead(line, &l.st)
	return true
}

// forget drops what the lines said: they were of a node that is gone.
func (l *tailnetLog) forget() {
	l.mu.Lock()
	l.lines, l.st = nil, tailnetStatus{}
	l.mu.Unlock()
}

// Lines are the kept lines, the oldest first.
func (l *tailnetLog) Lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

func (l *tailnetLog) status() tailnetStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.st
}

// tailnetRead puts in d what one line of the core's says; the bridge's
// readTailnetLog, a line at a time.
func tailnetRead(line string, d *tailnetStatus) {
	_, msg, ok := strings.Cut(line, "[Tailscale](")
	if !ok {
		return
	}
	if _, rest, ok := strings.Cut(msg, ") "); ok {
		msg = rest
	}
	msg = strings.TrimRight(msg, `"`)
	switch {
	case strings.HasPrefix(msg, "tsnet starting"):
		d.State, d.LoginURL, d.Error = "starting", "", ""
	case strings.Contains(msg, "state is NeedsLogin"):
		d.State = "login"
	case strings.Contains(msg, " or go to: "):
		_, u, _ := strings.Cut(msg, " or go to: ")
		d.State, d.LoginURL = "login", strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(u), `\n`))
	case strings.HasPrefix(msg, "AuthLoop: state is"), strings.HasPrefix(msg, "Authkey is set; but state is"):
		d.State, d.LoginURL, d.Error = "on", "", ""
	case strings.Contains(line, "level=error") || strings.Contains(line, "level=warning") && strings.Contains(msg, "failed"):
		d.State, d.Error = "error", msg
	}
}

// tailnetStatusOf is the node under settings t, with the core running or
// not, as lines have said.
func tailnetStatusOf(t settings.Tailnet, running bool, said tailnetStatus) tailnetStatus {
	host := t.Hostname
	if host == "" {
		host = tailnetHostname
	}
	d := tailnetStatus{State: "off", Hostname: host}
	if !t.On {
		return d
	}
	d.State = "idle"
	if !running || said.State == "" {
		return d
	}
	d.State, d.LoginURL, d.Error = said.State, said.LoginURL, said.Error
	return d
}

// tailnetStatus is the node as it is now.
func (a *App) tailnetStatus() tailnetStatus {
	return tailnetStatusOf(a.settings.Get().Tailnet, a.core.Status().State == core.Running, tnet.status())
}

// tailnetApplied follows a config the core took: it starts reading the
// core's [Tailscale] lines, and with AutoLogin brings the node up, so the
// page says 已登录 rather than waiting for 登录.
func (a *App) tailnetApplied() {
	if !canTailnet {
		return
	}
	tnet.once.Do(func() {
		for _, l := range a.core.Logs() {
			tnet.take(l)
		}
		a.core.Subscribe(func(line string) {
			if tnet.take(line) {
				if u := a.uiRef(); u != nil {
					u.settingsRedraw()
				}
			}
		})
	})
	if t := a.settings.Get().Tailnet; t.On && t.AutoLogins() {
		a.tailnetKick()
	}
}

// tailnetKick asks the core to start the node, by a request through it.
// One start at a time: a start under way covers the next.
func (a *App) tailnetKick() {
	if !canTailnet || !a.settings.Get().Tailnet.On {
		return
	}
	c, err := a.core.Client()
	if err != nil || a.core.Status().State != core.Running {
		return
	}
	if !tnet.starting.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer tnet.starting.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = c.ProxyDelay(ctx, devnet.TailscaleOutbound, tailnetProbe, "", 15*time.Second)
	}()
}

// tailnetLogin starts the node and waits, up to 15 seconds, for it to be
// logged in, to fail, or to give the login link the page opens.
func (a *App) tailnetLogin(ctx context.Context) (tailnetStatus, error) {
	if !a.settings.Get().Tailnet.On {
		return a.tailnetStatus(), nil
	}
	if a.core.Status().State != core.Running {
		return a.tailnetStatus(), errors.New(i18n.T("先开启 VPN", "Turn the VPN on first"))
	}
	a.tailnetKick()
	deadline := time.After(15 * time.Second)
	for {
		d := a.tailnetStatus()
		if d.State == "on" || d.State == "error" || d.LoginURL != "" {
			return d, nil
		}
		select {
		case <-ctx.Done():
			return d, ctx.Err()
		case <-deadline:
			return d, nil
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// tailnetLogout forgets the node: the next start logs in anew. The core
// closes a node it no longer uses only when it gets round to it, and until
// then the node may still write its state, so the next one gets a folder
// of its own and the others are removed.
func (a *App) tailnetLogout() error {
	id := newTailnetStateID()
	if err := a.updateSettings(func(s *settings.Settings) { s.Tailnet.AuthKey, s.Tailnet.StateID = "", id }); err != nil {
		return err
	}
	a.tailnetForget(id)
	return nil
}

// tailnetMoved logs out, as tailnetLogout does, when t names another
// control server than was: a node, and a key, belong to one. The key goes
// unless t brought a new one, and so does the domain when t is Tailscale's
// own server, whose names are ts.net's. It says whether t moved; id is
// the new state folder's name.
func tailnetMoved(was settings.Tailnet, t *settings.Tailnet, id string) bool {
	if t.Control() == was.Control() {
		return false
	}
	t.StateID = id
	if t.AuthKey == was.AuthKey {
		t.AuthKey = ""
	}
	if t.ControlURL == "" && t.Domain == was.Domain {
		t.Domain = ""
	}
	return true
}

// newTailnetStateID names a node's state folder.
func newTailnetStateID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// tailnetForget removes what the nodes before the one of folder id left:
// their state, and what they said, which no longer holds.
func (a *App) tailnetForget(id string) {
	tnet.forget()
	tailnetRemoveOthers(filepath.Join(a.core.Dir, core.TsnetStateDir), id)
	if u := a.uiRef(); u != nil {
		u.settingsRedraw()
	}
}

// tailnetRemoveOthers removes everything in root but the folder keep.
func tailnetRemoveOthers(root, keep string) {
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.Name() != keep {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}
