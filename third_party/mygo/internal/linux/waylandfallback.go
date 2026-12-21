//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"encoding/binary"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GTK 4.15 to 4.18 bind the compositor's zwp_linux_dmabuf_v1 at whatever
// version it offers, and read a null pointer in gtk_init_check where that
// is 6 or later: from version 6 on, the feedback has no main_device event,
// at which GTK makes what the events after it fill. KWin offers version 6
// since Plasma 6.8. GTK 4.14 only logs the events, and GTK 4.19 and later
// bind version 5 at most. Where GTK would crash so, Init has it open the
// X11 display (XWayland).

// dmabufVersionGTKCrashesOn is the first version of zwp_linux_dmabuf_v1
// without main_device.
const dmabufVersionGTKCrashesOn = 6

// avoidWaylandCrash keeps GTK off a Wayland display it would crash on. It
// asks GDK rather than set GDK_BACKEND, which the programs the app starts
// would inherit. Without an X11 display gtk_init_check then fails, which
// Init reports.
func avoidWaylandCrash() {
	if !crashesOnWayland(os.Getenv, gtkMinor) {
		return
	}
	var setAllowedBackends func(backends *byte)
	if !bind(libGDK, &setAllowedBackends, "gdk_set_allowed_backends") {
		return
	}
	log.Printf("mygo: using X11: GTK 4.%d crashes on this Wayland compositor, which offers linux-dmabuf version %d or later (fixed in GTK 4.19)", gtkMinor, dmabufVersionGTKCrashesOn)
	setAllowedBackends(cs("x11"))
}

// crashesOnWayland reports whether GTK 4.minor would open a Wayland display
// and crash on it, where it may open an X11 one instead: GDK_BACKEND, set
// to Wayland alone, is left to the user.
func crashesOnWayland(getenv func(string) string, minor uint32) bool {
	if minor < 15 || minor > 18 || !waylandThenX11(getenv("GDK_BACKEND")) {
		return false
	}
	// A connection already open, which only one client can use.
	if getenv("WAYLAND_SOCKET") != "" {
		return false
	}
	// As wl_display_connect finds the socket.
	socket := getenv("WAYLAND_DISPLAY")
	if socket == "" {
		socket = "wayland-0"
	}
	if !filepath.IsAbs(socket) {
		dir := getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			return false
		}
		socket = filepath.Join(dir, socket)
	}
	return waylandGlobalVersion(socket, "zwp_linux_dmabuf_v1", 2*time.Second) >= dmabufVersionGTKCrashesOn
}

// waylandThenX11 reports whether GDK, with GDK_BACKEND set to backends,
// tries Wayland first and may go on to X11. Unset, it tries every backend,
// Wayland first.
func waylandThenX11(backends string) bool {
	if backends == "" {
		return true
	}
	first, rest, _ := strings.Cut(backends, ",")
	if first == "*" {
		return true
	}
	if first != "wayland" {
		return false
	}
	for _, b := range strings.Split(rest, ",") {
		if b == "x11" || b == "*" {
			return true
		}
	}
	return false
}

// waylandGlobalVersion asks the compositor at socket for the version of the
// global named name, the highest if it offers several, and returns 0 if it
// offers none or does not answer in time. It speaks the protocol itself,
// which takes two requests: get_registry, and a sync that ends the list.
func waylandGlobalVersion(socket, name string, timeout time.Duration) uint32 {
	deadline := time.Now().Add(timeout)
	conn, err := net.DialTimeout("unix", socket, timeout)
	if err != nil {
		return 0
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	// A message is the object's id, its size and opcode, and the arguments,
	// in 32-bit words of the host's byte order.
	const (
		display  = 1 // wl_display, which every connection starts with
		registry = 2
		callback = 3
		header   = 8
	)
	order := binary.NativeEndian
	var req []byte
	for _, word := range []uint32{
		display, (header+4)<<16 | 1, registry, // wl_display.get_registry
		display, (header+4)<<16 | 0, callback, // wl_display.sync
	} {
		req = order.AppendUint32(req, word)
	}
	if _, err := conn.Write(req); err != nil {
		return 0
	}
	var version uint32
	head := make([]byte, header)
	for {
		if _, err := io.ReadFull(conn, head); err != nil {
			return 0
		}
		object, sizeOp := order.Uint32(head), order.Uint32(head[4:])
		size, opcode := sizeOp>>16, sizeOp&0xffff
		if size < header {
			return 0
		}
		args := make([]byte, size-header)
		if _, err := io.ReadFull(conn, args); err != nil {
			return 0
		}
		switch {
		case object == callback: // done
			return version
		case object == display && opcode == 0: // error
			return 0
		case object == registry && opcode == 0: // global
			// name uint, interface string, version uint. A string is its
			// length with the NUL, and its bytes padded to a word.
			if len(args) < 12 {
				return 0
			}
			n := uint64(order.Uint32(args[4:]))
			end := 8 + (n+3)&^3
			if n == 0 || end+4 > uint64(len(args)) {
				return 0
			}
			if string(args[8:8+n-1]) == name {
				version = max(version, order.Uint32(args[end:]))
			}
		}
	}
}
