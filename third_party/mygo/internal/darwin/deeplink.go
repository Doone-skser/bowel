//go:build darwin && !ios

package darwin

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/internal/platform"
)

// The URL schemes of a bundle are declared in its Info.plist
// (CFBundleURLTypes), which Launch Services registers. What an app can do
// at run time is become the default handler of one of them.

func (a appController) RegisterURLScheme(scheme, id, name string) error {
	var err error
	withPool(func() {
		bundle := send(class("NSBundle"), "mainBundle")
		if !declaresScheme(bundle, scheme) {
			err = fmt.Errorf("mygo: the app does not declare the URL scheme %q: list it in urlSchemes in mygo.config.ts", scheme)
			return
		}
		if status := lsSetDefaultHandlerForURLScheme(nsString(scheme), send(bundle, "bundleIdentifier")); status != 0 {
			err = fmt.Errorf("mygo: cannot handle the URL scheme %q (Launch Services error %d)", scheme, status)
		}
	})
	return err
}

// UnregisterURLScheme makes another application that declares scheme its
// handler. The scheme belongs to the bundle: with no other, it stays the
// app's, and the error is platform.ErrUnsupported.
func (a appController) UnregisterURLScheme(scheme, id, name string) error {
	if !a.IsURLSchemeRegistered(scheme, id, name) {
		return nil // another application's, or none
	}
	own := ""
	withPool(func() { own = goString(send(send(class("NSBundle"), "mainBundle"), "bundleIdentifier")) })
	for _, h := range schemeHandlers(scheme) {
		if !strings.EqualFold(h, own) {
			return a.SetURLSchemeHandler(scheme, h)
		}
	}
	return platform.ErrUnsupported
}

// schemeHandlers are the bundle identifiers of the applications that
// declare scheme.
func schemeHandlers(scheme string) []string {
	var ids []string
	withPool(func() {
		all := lsCopyAllHandlersForURLScheme(nsString(scheme))
		if all == 0 {
			return
		}
		defer cfRelease(uintptr(all))
		for _, h := range arrayItems(all) {
			ids = append(ids, goString(h))
		}
	})
	return ids
}

func (a appController) URLSchemeHandler(scheme string) (handler, name string) {
	app, err := shell{}.DefaultApp(scheme + "://")
	if err != nil {
		return "", ""
	}
	return app.ID, app.Name
}

func (a appController) SetURLSchemeHandler(scheme, handler string) error {
	if !slices.ContainsFunc(schemeHandlers(scheme), func(h string) bool { return strings.EqualFold(h, handler) }) {
		return fmt.Errorf("mygo: no application %q handles the URL scheme %q", handler, scheme)
	}
	var err error
	withPool(func() {
		if status := lsSetDefaultHandlerForURLScheme(nsString(scheme), nsString(handler)); status != 0 {
			err = fmt.Errorf("mygo: cannot give the URL scheme %q to %s (Launch Services error %d)", scheme, handler, status)
		}
	})
	return err
}

func (a appController) IsURLSchemeRegistered(scheme, id, name string) bool {
	ok := false
	withPool(func() {
		handler := lsCopyDefaultHandlerForURLScheme(nsString(scheme))
		if handler == 0 {
			return
		}
		defer cfRelease(uintptr(handler))
		ok = strings.EqualFold(goString(handler), goString(send(send(class("NSBundle"), "mainBundle"), "bundleIdentifier")))
	})
	return ok
}

// declaresScheme reports whether the Info.plist of bundle lists scheme.
func declaresScheme(bundle id, scheme string) bool {
	for _, t := range arrayItems(send(bundle, "objectForInfoDictionaryKey:", uintptr(nsString("CFBundleURLTypes")))) {
		for _, s := range arrayItems(send(t, "objectForKey:", uintptr(nsString("CFBundleURLSchemes")))) {
			if strings.EqualFold(goString(s), scheme) {
				return true
			}
		}
	}
	return false
}
