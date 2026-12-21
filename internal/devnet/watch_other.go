//go:build !darwin || ios

package devnet

import "context"

// Watch returns nil on platforms without a kernel route watcher; callers keep
// their periodic ticker.
func Watch(context.Context) <-chan struct{} { return nil }
