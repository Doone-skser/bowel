package devnet

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// A tunnel that comes, goes or changes is a new config, and the reload that
// takes closes every connection through a subscription's node. A VPN does
// that when somebody connects it; Xcode's device pairing makes and removes
// a utun every half minute, with a new network each time (#621).
const (
	// settleChanges is how many changes of one interface within
	// settleWindow count at once: switching a VPN off and on, twice.
	settleChanges = 4
	settleWindow  = 30 * time.Minute
	// settleFor is how long an interface past that has to stay the same
	// before it counts again.
	settleFor = 5 * time.Minute
	// settleMerge is how long a non-empty intermediate state (such as routes
	// arriving a moment before split DNS during a VPN connect, or DNS clearing
	// just before teardown) may last and still count as the same transition.
	settleMerge = 10 * time.Second
)

// TunnelSettler keeps the tunnels that never stay the same from changing
// the config each time. Its zero value is ready to use.
type TunnelSettler struct {
	mu     sync.Mutex
	ifaces map[string]*tunnelHistory
}

// tunnelState is what one interface adds to an Env: its networks, and the
// domains the system asks about through it.
type tunnelState struct {
	Tunnel    *Tunnel
	Resolvers []Resolver
}

func (s tunnelState) empty() bool { return s.Tunnel == nil && len(s.Resolvers) == 0 }

// key is the same for equal states, "" for an empty one.
func (s tunnelState) key() string {
	if s.empty() {
		return ""
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// tunnelHistory is what is known of one interface's name. Its zero value is
// one that was never there.
type tunnelHistory struct {
	now   string    // the key of the state last read
	since time.Time // when it was first read so
	// given is what the config has of it; while held, not always what it is.
	given tunnelState
	held  bool
	// changes are when it changed, and seen the states it was in, by when
	// last: both within settleWindow.
	changes []time.Time
	seen    map[string]time.Time
}

// Settle takes what was detected at now and returns what to act on: the
// same, except that an interface that changed too often lately is as it was
// last given, until it has stayed the same for settleFor. notes says which
// began or ceased to be held, for the log.
func (s *TunnelSettler) Settle(env Env, now time.Time) (out Env, notes []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ifaces == nil {
		s.ifaces = map[string]*tunnelHistory{}
	}
	// Tailscale's interface is not a VPN's, whatever had the name before.
	delete(s.ifaces, env.Tailscale.Iface)
	states := s.read(env)
	var held []string
	for _, name := range slices.Sorted(maps.Keys(states)) {
		h := s.ifaces[name]
		if h == nil {
			h = &tunnelHistory{seen: map[string]time.Time{}}
			s.ifaces[name] = h
		}
		was := h.held
		h.observe(states[name], slices.Contains(env.DefaultTunnels, name), now)
		if h.held {
			held = append(held, name)
		}
		switch {
		case h.held && !was:
			notes = append(notes, fmt.Sprintf("%s keeps changing: it counts again once it has stayed the same for %v", name, settleFor))
		case was && !h.held:
			notes = append(notes, name+" has settled")
		}
		if h.forgotten() {
			delete(s.ifaces, name)
		}
	}
	if len(held) == 0 {
		return env, notes
	}
	return s.hold(env, held), notes
}

// read is the state of every interface there is a say about: the tunnels in
// env, and those remembered, which may be gone. An interface that is no
// tunnel, as the one to the LAN, is never held.
func (s *TunnelSettler) read(env Env) map[string]tunnelState {
	states := map[string]tunnelState{}
	for name := range s.ifaces {
		states[name] = tunnelState{}
	}
	for _, t := range env.VPNs {
		states[t.Iface] = tunnelState{Tunnel: &t}
	}
	for _, r := range env.Resolvers {
		st, known := states[r.Iface]
		if r.Iface == "" || r.Iface == env.Tailscale.Iface || !known && !tunnelName(r.Iface) {
			continue
		}
		st.Resolvers = append(st.Resolvers, r)
		states[r.Iface] = st
	}
	return states
}

// hold is env with the held interfaces as they were given. Their resolvers
// go first and the rest keep their order: where the system has another
// server for the same domain while the tunnel is gone, the first wins, and
// it must not be one now and the other next.
func (s *TunnelSettler) hold(env Env, held []string) Env {
	isHeld := func(iface string) bool { return slices.Contains(held, iface) }
	var vpns []Tunnel
	var resolvers []Resolver
	for _, name := range held {
		given := s.ifaces[name].given
		if given.Tunnel != nil {
			vpns = append(vpns, *given.Tunnel)
		}
		resolvers = append(resolvers, given.Resolvers...)
	}
	for _, t := range env.VPNs {
		if !isHeld(t.Iface) {
			vpns = append(vpns, t)
		}
	}
	for _, r := range env.Resolvers {
		if !isHeld(r.Iface) {
			resolvers = append(resolvers, r)
		}
	}
	slices.SortFunc(vpns, func(a, b Tunnel) int { return strings.Compare(a.Iface, b.Iface) })
	env.VPNs, env.Resolvers = vpns, dedupeResolvers(resolvers)
	return env
}

// observe notes that the interface is in state st at now. holder: it has
// the default route, as a proxy's TUN, bowel's own included.
func (h *tunnelHistory) observe(st tunnelState, holder bool, now time.Time) {
	old := func(t time.Time) bool { return now.Sub(t) >= settleWindow }
	h.changes = slices.DeleteFunc(h.changes, old)
	maps.DeleteFunc(h.seen, func(_ string, t time.Time) bool { return old(t) })

	if holder && h.given.Tunnel != nil {
		// The name is another tunnel's now. Sending the networks of the
		// one before to it would send them round in a circle.
		h.given = st
		clear(h.seen)
	}
	key := st.key()
	if key != h.now {
		merged := h.now != "" && len(h.changes) > 0 && now.Sub(h.changes[len(h.changes)-1]) < settleMerge
		h.now, h.since = key, now
		if !merged {
			h.changes = append(h.changes, now)
		}
		h.held = h.held || len(h.changes) > settleChanges
		if _, back := h.seen[key]; back && h.held && h.given.empty() {
			// A VPN that reconnects to the same networks: it is given
			// once, and stays so while it is away.
			h.given = st
		}
	}
	if key != "" {
		h.seen[key] = now
	}
	if now.Sub(h.since) >= settleFor {
		h.held = false
	}
	if !h.held {
		h.given = st
	}
}

// forgotten says that there is nothing left to remember.
func (h *tunnelHistory) forgotten() bool {
	return h.now == "" && !h.held && len(h.changes) == 0 && len(h.seen) == 0
}
