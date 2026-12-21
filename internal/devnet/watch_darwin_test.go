//go:build !ios

package devnet

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestRouteMsgInteresting(t *testing.T) {
	makeMsg := func(typ uint8) []byte {
		return []byte{0x08, 0x00, unix.RTM_VERSION, typ, 0, 0, 0, 0}
	}
	for _, typ := range []uint8{
		unix.RTM_ADD, unix.RTM_DELETE, unix.RTM_CHANGE,
		unix.RTM_NEWADDR, unix.RTM_DELADDR,
		unix.RTM_IFINFO, unix.RTM_IFINFO2,
	} {
		if !routeMsgInteresting(makeMsg(typ)) {
			t.Errorf("routeMsgInteresting(%d) = false, want true", typ)
		}
	}
	for _, typ := range []uint8{unix.RTM_GET, unix.RTM_MISS, unix.RTM_LOSING} {
		if routeMsgInteresting(makeMsg(typ)) {
			t.Errorf("routeMsgInteresting(%d) = true, want false", typ)
		}
	}
	if routeMsgInteresting([]byte{0x03, 0x00, unix.RTM_VERSION}) {
		t.Error("short message should not be interesting")
	}
}

func TestWatchCancelAndClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := Watch(ctx)
	if ch == nil {
		t.Fatal("Watch returned nil on macOS")
	}
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			// Drain one buffered notification if a kernel route event happened
			// to fire in the instant before cancel, then expect close.
			select {
			case _, ok := <-ch:
				if ok {
					t.Fatal("expected watch channel to close after cancel")
				}
			case <-time.After(time.Second):
				t.Fatal("watch channel did not close after cancel")
			}
		}
	case <-time.After(time.Second):
		t.Fatal("watch channel did not close after cancel")
	}
}
