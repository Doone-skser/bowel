package devnet

import (
	"context"
	"time"
)

const (
	watchQuiet   = 400 * time.Millisecond
	watchMaxWait = 1200 * time.Millisecond
)

// coalesce merges a burst of raw events into a single notification after quiet
// elapses with no new events, or at most maxWait after the first event in a
// burst. It closes the returned channel when ctx ends or raw closes.
func coalesce(ctx context.Context, raw <-chan struct{}, quiet, maxWait time.Duration) <-chan struct{} {
	out := make(chan struct{}, 1)
	go func() {
		defer close(out)
		var quietC, maxC <-chan time.Time
		var quietT, maxT *time.Timer
		stopTimers := func() {
			if quietT != nil {
				quietT.Stop()
				quietT, quietC = nil, nil
			}
			if maxT != nil {
				maxT.Stop()
				maxT, maxC = nil, nil
			}
		}
		defer stopTimers()
		emit := func() {
			stopTimers()
			select {
			case out <- struct{}{}:
			default:
			}
		}
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-raw:
				if !ok {
					return
				}
				if quietT == nil {
					quietT = time.NewTimer(quiet)
					quietC = quietT.C
				} else {
					quietT.Reset(quiet)
				}
				if maxT == nil {
					maxT = time.NewTimer(maxWait)
					maxC = maxT.C
				}
			case <-quietC:
				emit()
			case <-maxC:
				emit()
			}
		}
	}()
	return out
}
