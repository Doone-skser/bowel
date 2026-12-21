package main

// 用 Bowel 打开 clash:// 链接: the import buttons of subscription sites are
// clash:// links, a scheme Clash clients have in common. Bowel takes it when
// the user says so, remembers what had it, and gives it back when the user
// turns the option off. It never takes it back by itself: another client
// that takes it later keeps it, and the option says so.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
)

// schemeSystem is the system's table of what opens which links. The app's
// is nil, and changes nothing, unless main gave it the real one: a test or a
// development build must never change what opens the user's links.
type schemeSystem interface {
	// take makes Bowel open scheme.
	take(scheme string) error
	// ours says whether the system opens scheme with Bowel.
	ours(scheme string) bool
	// handler is what opens scheme, for give, and its name for people.
	handler(scheme string) (id, name string)
	// give gives scheme to handler id.
	give(scheme, id string) error
	// drop gives scheme up, to whichever app the system has for it.
	// errors.ErrUnsupported when there is none and the system keeps it
	// with Bowel (macOS, whose apps declare their links).
	drop(scheme string) error
}

// osSchemes is the real schemeSystem.
type osSchemes struct{}

func (osSchemes) take(s string) error              { return mygo.App.RegisterURLScheme(s) }
func (osSchemes) ours(s string) bool               { return mygo.App.IsURLSchemeRegistered(s) }
func (osSchemes) handler(s string) (id, nm string) { return mygo.App.URLSchemeHandler(s) }
func (osSchemes) give(s, id string) error          { return mygo.App.SetURLSchemeHandler(s, id) }
func (osSchemes) drop(s string) error              { return mygo.App.UnregisterURLScheme(s) }

// clashRecord is what is kept of the option, on this computer alone: it is
// no setting, as those travel in a backup, and what opened the links here
// means nothing elsewhere.
type clashRecord struct {
	On bool `json:"on"`
	// Before is what opened clash:// when Bowel took it (schemeSystem.handler).
	Before string `json:"before,omitempty"`
}

// ClashLinksView is the option as the settings show it.
type ClashLinksView struct {
	// Can is false in a build that registers nothing.
	Can bool `json:"can"`
	// Asked: the user turned it on.
	Asked bool `json:"asked"`
	// Ours: the system opens clash:// with Bowel. Without Asked too, on a
	// Mac where no other app does.
	Ours bool `json:"ours"`
	// By names the other app that opens it, "" for none or unknown.
	By string `json:"by,omitempty"`
}

// On is what the switch shows: that a link clicked now is taken.
func (v ClashLinksView) On() bool { return v.Asked && v.Ours }

// clashLinks is the option's state in App.
type clashLinks struct {
	sys  schemeSystem
	mu   sync.Mutex // held over a change, and over a look at the system
	last ClashLinksView
	seen sync.Mutex // guards last, so a snapshot never waits for the system
}

func (c *clashLinks) view() ClashLinksView {
	c.seen.Lock()
	defer c.seen.Unlock()
	return c.last
}

func (a *App) clashFile() string { return filepath.Join(a.dataDir, "clash-links.json") }

func (a *App) clashRecord() clashRecord {
	var r clashRecord
	if b, err := os.ReadFile(a.clashFile()); err == nil {
		if json.Unmarshal(b, &r) != nil {
			return clashRecord{}
		}
	}
	return r
}

func (a *App) saveClashRecord(r clashRecord) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := a.clashFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.clashFile())
}

// resumeClashLinks takes the links up again as the app starts, before Run.
// Windows and Linux hand a link over as an argument, which reaches the app
// only for a scheme registered in this run. That is done only where the
// system still has Bowel for it, so nothing changes hands.
func (a *App) resumeClashLinks() {
	c := &a.clash
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sys == nil || runtime.GOOS == "darwin" || !a.clashRecord().On || !c.sys.ours(provider.ClashScheme) {
		return
	}
	if err := c.sys.take(provider.ClashScheme); err != nil {
		log.Println("link: clash://:", err)
	}
}

// readClashLinks asks the system again what opens clash://.
func (a *App) readClashLinks() {
	a.clash.mu.Lock()
	changed := a.lookClashLinks()
	a.clash.mu.Unlock()
	if changed {
		a.emit()
	}
}

// lookClashLinks is readClashLinks with clash.mu held; it says whether
// anything is different.
func (a *App) lookClashLinks() bool {
	c := &a.clash
	v := ClashLinksView{Asked: a.clashRecord().On}
	if c.sys != nil {
		v.Can, v.Ours = true, c.sys.ours(provider.ClashScheme)
		if !v.Ours {
			_, v.By = c.sys.handler(provider.ClashScheme)
		}
	}
	c.seen.Lock()
	defer c.seen.Unlock()
	changed := c.last != v
	c.last = v
	return changed
}

// setClashLinks takes clash:// links or gives them up. What the system did
// is read back, and the option shows that.
func (a *App) setClashLinks(on bool) error {
	err := a.changeClashLinks(on)
	a.emit()
	return err
}

func (a *App) changeClashLinks(on bool) error {
	c := &a.clash
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sys == nil {
		return errors.New(i18n.T("这个版本不登记链接", "This build doesn't register links"))
	}
	defer a.lookClashLinks()
	const scheme = provider.ClashScheme
	r := a.clashRecord()
	if !on {
		// First the word that links are no longer taken, then the system's.
		if err := a.saveClashRecord(clashRecord{}); err != nil {
			return err
		}
		if !c.sys.ours(scheme) {
			return nil // another app's already
		}
		return c.giveBack(r.Before)
	}
	next := clashRecord{On: true, Before: r.Before}
	if !c.sys.ours(scheme) {
		next.Before, _ = c.sys.handler(scheme)
	}
	if err := c.sys.take(scheme); err != nil {
		return err
	}
	if !c.sys.ours(scheme) {
		_ = c.giveBack(next.Before)
		return errors.New(i18n.T("系统仍然用别的应用打开 clash:// 链接，请在系统的「默认应用」设置里改成 Bowel", "The system still opens clash:// links with another app. Choose Bowel in the system's default apps settings"))
	}
	if err := a.saveClashRecord(next); err != nil {
		_ = c.giveBack(next.Before)
		return err
	}
	return nil
}

// giveBack gives clash:// up: to before, what had it, when that is still
// there, else to whatever the system has for it.
func (c *clashLinks) giveBack(before string) error {
	// Dropped first, so that what Bowel wrote goes whoever takes it next.
	err := c.sys.drop(provider.ClashScheme)
	if before != "" {
		gerr := c.sys.give(provider.ClashScheme, before)
		if gerr == nil {
			return nil
		}
		log.Println("link: giving clash:// back:", gerr)
	}
	if errors.Is(err, errors.ErrUnsupported) {
		return nil // a Mac with no other app for it: the option says so
	}
	return err
}

// errClashOff answers a clash:// link that reached Bowel while the option is
// off, as a Mac sends it one when no other app opens them.
func errClashOff() error {
	return errors.New(i18n.T("Bowel 没有设为接收 clash:// 链接，所以什么都没有添加。要接收，请在「设置 › 通用」里打开「用 Bowel 打开 clash:// 链接」", "Bowel isn't set to take clash:// links, so nothing was added. To take them, turn on Open clash:// links with Bowel in Settings › General"))
}

// clashLinkDesc words the option as it is now.
func clashLinkDesc(v ClashLinksView) string {
	switch {
	case !v.Can:
		return i18n.T("这个版本不登记链接", "This build doesn't register links")
	case v.On():
		return i18n.T("点网页上的一键导入按钮会打开 Bowel，确认后才添加订阅", "One-click import buttons on web pages open Bowel, which asks before it adds the subscription")
	case v.Asked && v.By != "":
		return fmt.Sprintf(i18n.T("已被 %s 接管，现在点这种链接会打开它。再次打开这一项，可以换回 Bowel", "%s has taken them over, and such links now open it. Turn this on again to switch back to Bowel"), v.By)
	case v.Asked:
		return i18n.T("系统现在不再用 Bowel 打开这种链接。再次打开这一项，可以换回 Bowel", "The system no longer opens such links with Bowel. Turn this on again to switch back to Bowel")
	case v.Ours:
		return i18n.T("没有别的应用接收这种链接，所以点了仍会打开 Bowel，但不会添加任何东西", "No other app takes such links, so they still open Bowel, but nothing is added")
	case v.By != "":
		return fmt.Sprintf(i18n.T("网页上的一键导入按钮多半是这种链接，现在由 %s 打开", "Most one-click import buttons on web pages are such links. %s opens them now"), v.By)
	}
	return i18n.T("网页上的一键导入按钮多半是这种链接。打开后，点它会先问你，再添加订阅", "Most one-click import buttons on web pages are such links. With this on, Bowel asks you, then adds the subscription")
}
