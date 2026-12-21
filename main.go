// Moho is a macOS client for the mihomo proxy core.
package main

import (
	"fmt"
	"log"
	"os"
	"runtime"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/cli"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/tun"
)

// platformData moves the data folder before the app opens it: iOS keeps it
// in the App Group folder its VPN tunnel shares (app_ios.go).
var platformData = func() {}

func main() {
	// On Windows a copy of this program, elevated, starts TUN's core and
	// ends it with the app (tun.Launch): before anything else, so that
	// nothing of the app runs with those rights.
	if len(os.Args) > 1 && os.Args[1] == tun.LauncherArg {
		os.Exit(tun.Launch(os.Args[2:]))
	}
	// The components, each live over sample data (ui_design_page.go): no
	// core, no settings and no system proxy behind it, so it runs beside
	// the app.
	if len(os.Args) > 1 && os.Args[1] == "design" {
		if err := runDesignPage(); err != nil {
			log.Fatal(err)
		}
		return
	}
	// A data folder other than the user's default, for every way in.
	if dir := os.Getenv(dataDirEnv); dir != "" {
		if err := useDataDir(dir); err != nil {
			fmt.Fprintln(os.Stderr, "bowel:", err)
			os.Exit(1)
		}
	}
	// Commands (cli.go): `bowel status`, `bowel daemon`, `bowel mcp`, …
	// Without one, or with what a launcher passes, the app opens.
	if !cli.WantsGUI(os.Args[1:]) {
		os.Exit(runCLI(os.Args[1:]))
	}
	// One app per user, for the data folder, the core and the system proxy
	// are its alone. This one hands over to the app that is running. After
	// the commands above, which run beside the app; a development build has
	// a lock of its own, as it has a data folder of its own.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	platformData()
	limitMemory()
	app, err := newApp()
	if err != nil {
		log.Fatal(err)
	}
	if mygo.IsDev() {
		app.separateFromRelease()
	}
	mygo.App.OnSecondInstance(app.onSecondInstance)
	mygo.App.OnActivate(app.onReopen)
	// bowel:// links (ui_link.go): declared in mygo.json, which registers
	// them on macOS and Linux and in the Windows installer. A Windows copy
	// that was not installed registers them itself; a development build
	// never does, so it takes nothing from the release.
	mygo.App.OnOpenURL(app.onOpenURL)
	if runtime.GOOS == "windows" && !mygo.IsDev() {
		if err := mygo.App.RegisterURLScheme(provider.LinkScheme); err != nil {
			log.Println("link: registering bowel://:", err)
		}
	}
	// clash:// is Clash clients' in common: mygo.json only says that Bowel can
	// open it, and the user's word takes it (app_clashlinks.go).
	if !mygo.IsDev() && desktopServices() {
		app.clash.sys = osSchemes{}
		app.resumeClashLinks()
	}
	mygo.App.WhenReady(app.start)
	// The window hides to the menu bar; quitting comes from the menu.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(app.beforeQuit)

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
