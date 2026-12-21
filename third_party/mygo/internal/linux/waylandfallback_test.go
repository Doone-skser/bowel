//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"encoding/binary"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

type waylandGlobal struct {
	name    string
	version uint32
}

// waylandMessage is a message of the Wayland protocol, its arguments given
// as their bytes.
func waylandMessage(object, opcode uint32, args []byte) []byte {
	order := binary.NativeEndian
	m := order.AppendUint32(nil, object)
	m = order.AppendUint32(m, uint32(8+len(args))<<16|opcode)
	return append(m, args...)
}

// fakeCompositor listens as a Wayland compositor at socket, answers a
// client's get_registry and sync with the globals, and then whatever else
// end holds in place of the callback's done.
func fakeCompositor(t *testing.T, socket string, globals []waylandGlobal, end []byte) {
	t.Helper()
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	order := binary.NativeEndian
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			req := make([]byte, 24)
			if _, err := io.ReadFull(c, req); err != nil {
				c.Close()
				continue
			}
			want := append(waylandMessage(1, 1, order.AppendUint32(nil, 2)), waylandMessage(1, 0, order.AppendUint32(nil, 3))...)
			if string(req) != string(want) {
				t.Errorf("the client asked % x, want % x", req, want)
			}
			var out []byte
			for i, g := range globals {
				args := order.AppendUint32(nil, uint32(i+1))
				args = order.AppendUint32(args, uint32(len(g.name)+1))
				args = append(args, g.name...)
				args = append(args, make([]byte, 4-len(g.name)%4)...) // the NUL and the padding
				args = order.AppendUint32(args, g.version)
				out = append(out, waylandMessage(2, 0, args)...)
			}
			c.Write(append(out, end...))
			// Left open, as a compositor leaves it: the client ends it.
			io.Copy(io.Discard, c)
			c.Close()
		}
	}()
}

var waylandDone = waylandMessage(3, 0, []byte{1, 0, 0, 0})

func TestWaylandGlobalVersion(t *testing.T) {
	const dmabuf = "zwp_linux_dmabuf_v1"
	kwin := []waylandGlobal{{"wl_compositor", 6}, {"wl_shm", 2}, {dmabuf, 6}, {"xdg_wm_base", 7}}
	short := waylandMessage(2, 0, []byte{1, 0, 0, 0})
	long := waylandMessage(2, 0, append([]byte{1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}, make([]byte, 8)...))
	for _, c := range []struct {
		name    string
		globals []waylandGlobal
		end     []byte
		want    uint32
	}{
		{"offered", kwin, waylandDone, 6},
		{"an older one", []waylandGlobal{{dmabuf, 5}}, waylandDone, 5},
		{"not offered", []waylandGlobal{{"wl_compositor", 6}, {dmabuf + "x", 9}}, waylandDone, 0},
		{"none", nil, waylandDone, 0},
		{"an error", kwin, waylandMessage(1, 0, make([]byte, 16)), 0},
		{"a message without its arguments", kwin, short, 0},
		{"a string past its message", kwin, long, 0},
		{"a size below the header's", kwin, make([]byte, 8), 0},
		{"no end", kwin, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			socket := filepath.Join(t.TempDir(), "w")
			fakeCompositor(t, socket, c.globals, c.end)
			start := time.Now()
			if got := waylandGlobalVersion(socket, dmabuf, 300*time.Millisecond); got != c.want {
				t.Errorf("version %d, want %d", got, c.want)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("it took %v", d)
			}
		})
	}
	if got := waylandGlobalVersion(filepath.Join(t.TempDir(), "gone"), dmabuf, time.Second); got != 0 {
		t.Errorf("version %d without a compositor", got)
	}
}

func TestCrashesOnWayland(t *testing.T) {
	runtime := t.TempDir()
	offer := func(name string, version uint32) {
		fakeCompositor(t, filepath.Join(runtime, name), []waylandGlobal{{"zwp_linux_dmabuf_v1", version}}, waylandDone)
	}
	offer("wayland-0", 6)
	offer("wayland-1", 6)
	offer("wayland-5", 5)
	for _, c := range []struct {
		name  string
		minor uint32
		env   map[string]string
		want  bool
	}{
		{"KWin 6.8", 18, map[string]string{"WAYLAND_DISPLAY": "wayland-1"}, true},
		{"the default socket", 18, nil, true},
		{"a socket's path", 18, map[string]string{"WAYLAND_DISPLAY": filepath.Join(runtime, "wayland-1")}, true},
		{"GTK 4.16", 16, map[string]string{"WAYLAND_DISPLAY": "wayland-1"}, true},
		{"GTK 4.14, which only logs", 14, map[string]string{"WAYLAND_DISPLAY": "wayland-1"}, false},
		{"GTK 4.20, which binds 5", 20, map[string]string{"WAYLAND_DISPLAY": "wayland-1"}, false},
		{"version 5", 18, map[string]string{"WAYLAND_DISPLAY": "wayland-5"}, false},
		{"no compositor", 18, map[string]string{"WAYLAND_DISPLAY": "wayland-9"}, false},
		{"a connection handed over", 18, map[string]string{"WAYLAND_DISPLAY": "wayland-1", "WAYLAND_SOCKET": "3"}, false},
		{"X11 chosen", 18, map[string]string{"GDK_BACKEND": "x11"}, false},
		{"X11 first", 18, map[string]string{"GDK_BACKEND": "x11,wayland"}, false},
		{"Wayland alone", 18, map[string]string{"GDK_BACKEND": "wayland"}, false},
		{"Wayland, then X11", 18, map[string]string{"GDK_BACKEND": "wayland,x11"}, true},
		{"Wayland, then any", 18, map[string]string{"GDK_BACKEND": "wayland,*"}, true},
		{"any", 18, map[string]string{"GDK_BACKEND": "*"}, true},
	} {
		getenv := func(k string) string {
			if v := c.env[k]; v != "" || k != "XDG_RUNTIME_DIR" {
				return v
			}
			return runtime
		}
		if got := crashesOnWayland(getenv, c.minor); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
