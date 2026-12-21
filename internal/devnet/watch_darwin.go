//go:build !ios

package devnet

import (
	"context"
	"errors"

	"golang.org/x/sys/unix"
)

// Watch notifies on the returned channel whenever the macOS kernel reports an
// interface, address, or routing change (such as Tailscale or a VPN connecting
// or disconnecting), coalescing bursts into a single notification. It stops and
// closes the channel when ctx is done.
func Watch(ctx context.Context) <-chan struct{} {
	routeFd, err := unix.Socket(unix.AF_ROUTE, unix.SOCK_RAW, unix.AF_UNSPEC)
	if err != nil {
		return nil
	}
	unix.CloseOnExec(routeFd)
	if err := unix.SetNonblock(routeFd, true); err != nil {
		_ = unix.Close(routeFd)
		return nil
	}
	var wake [2]int
	if err := unix.Pipe(wake[:]); err != nil {
		_ = unix.Close(routeFd)
		return nil
	}
	unix.CloseOnExec(wake[0])
	unix.CloseOnExec(wake[1])

	raw := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
		}
		_ = unix.Close(wake[1])
	}()
	go func() {
		defer close(raw)
		defer close(done)
		defer func() {
			_ = unix.Close(routeFd)
			_ = unix.Close(wake[0])
		}()
		buf := make([]byte, 4096)
		fds := []unix.PollFd{
			{Fd: int32(routeFd), Events: unix.POLLIN},
			{Fd: int32(wake[0]), Events: unix.POLLIN},
		}
		for {
			_, err := unix.Poll(fds, -1)
			if err != nil {
				if errors.Is(err, unix.EINTR) {
					continue
				}
				return
			}
			if fds[1].Revents != 0 || ctx.Err() != nil {
				return
			}
			if fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
				return
			}
			if fds[0].Revents&unix.POLLIN == 0 {
				continue
			}
			interesting := false
			for {
				n, rerr := unix.Read(routeFd, buf)
				if n > 0 && routeMsgInteresting(buf[:n]) {
					interesting = true
				}
				if rerr != nil {
					if errors.Is(rerr, unix.EINTR) {
						continue
					}
					if !errors.Is(rerr, unix.EAGAIN) && !errors.Is(rerr, unix.EWOULDBLOCK) {
						return
					}
					break
				}
				if n == 0 {
					return
				}
			}
			if interesting {
				select {
				case raw <- struct{}{}:
				default:
				}
			}
		}
	}()
	return coalesce(ctx, raw, watchQuiet, watchMaxWait)
}

// routeMsgInteresting reports whether a Darwin routing socket message reflects
// an interface, address, or route change worth re-detecting developer networks.
// All Darwin routing headers start with (uint16 msglen, uint8 version, uint8 type).
func routeMsgInteresting(msg []byte) bool {
	if len(msg) < 4 {
		return false
	}
	switch msg[3] {
	case unix.RTM_ADD, unix.RTM_DELETE, unix.RTM_CHANGE,
		unix.RTM_NEWADDR, unix.RTM_DELADDR,
		unix.RTM_IFINFO, unix.RTM_IFINFO2:
		return true
	}
	return false
}
