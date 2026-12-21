package devnet

import (
	"context"
	"testing"
	"time"
)

func TestCoalesceBurstAndCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	raw := make(chan struct{}, 10)
	out := coalesce(ctx, raw, 40*time.Millisecond, 150*time.Millisecond)

	// Send a burst of events: they should coalesce into one notification.
	for range 5 {
		raw <- struct{}{}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-out:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for coalesced event")
	}
	// No second spurious event should follow.
	select {
	case <-out:
		t.Fatal("unexpected second event from single burst")
	case <-time.After(80 * time.Millisecond):
	}

	// Cancel closes out promptly.
	cancel()
	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("expected out to close on cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("out did not close after cancel")
	}
}

func TestCoalesceMaxWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	raw := make(chan struct{}, 1)
	out := coalesce(ctx, raw, 80*time.Millisecond, 120*time.Millisecond)

	// Keep feeding events faster than quiet; maxWait must still emit.
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				select {
				case raw <- struct{}{}:
				default:
				}
			}
		}
	}()

	select {
	case <-out:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for maxWait emission")
	}
	cancel()
	<-done
}

func TestCoalesceRawClose(t *testing.T) {
	raw := make(chan struct{})
	out := coalesce(context.Background(), raw, 40*time.Millisecond, 150*time.Millisecond)
	close(raw)
	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("expected out to close when raw closes")
		}
	case <-time.After(time.Second):
		t.Fatal("out did not close after raw closed")
	}
}
