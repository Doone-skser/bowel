package main

import (
	"context"
	"sync"
	"time"

	"github.com/oboo/moho/internal/tun"
)

// Why a node's test failed, when that is known: its server's name did not
// resolve (failDNS), or it did and the node still did not answer (failTCP).
const (
	failDNS = "dns"
	failTCP = "tcp"
)

const (
	// nameCheckAge is how long a lookup of a node's server stands.
	nameCheckAge = 2 * time.Minute
	// serversAge is how long a provider's servers, read from its file,
	// stand.
	serversAge = time.Minute
	// nameTimeout is a lookup's: a name that takes longer does not resolve
	// for the core either.
	nameTimeout = 3 * time.Second
	// nameWorkers is how many lookups run at once.
	nameWorkers = 8
)

// nameChecks are lookups of failed nodes' server names, so that a failure
// can say whether the name was the cause. A node is looked up when a test
// of it fails, never before.
type nameChecks struct {
	mu      sync.Mutex
	hosts   map[string]nameCheck     // server name → its lookup
	busy    map[string]chan struct{} // server names being looked up → closed when done
	servers map[string]providerAt    // provider id → its servers
	slots   chan struct{}
}

type nameCheck struct {
	resolves bool
	at       time.Time
}

type providerAt struct {
	servers map[string]string // node, by its name in the file → server
	at      time.Time
}

// failureKind is why a test failed: "" when it did not fail, when the site
// turned the node away (that is Refused), or when the cause is not known
// yet.
func failureKind(t NodeTest, check nameCheck, known bool) string {
	if !t.Tested || t.Delay > 0 || t.Refused || !known {
		return ""
	}
	if check.resolves {
		return failTCP
	}
	return failDNS
}

// namesUnresolved says most of a provider's failed nodes failed because
// their names did not resolve: 80% of them, and at least two, so that one
// odd node does not make the provider look misconfigured. The nodes whose
// servers bowel doesn't know (FromConfig) never say why, and don't count.
func namesUnresolved(nodes []NodeView, provider string) bool {
	failed, dns := 0, 0
	for _, n := range nodes {
		if n.Provider != provider || n.FromConfig || !n.Tested || n.Delay > 0 || n.Refused {
			continue
		}
		failed++
		if n.Error == failDNS {
			dns++
		}
	}
	return dns >= 2 && dns*5 >= failed*4
}

// serverOf is node's server name, from its provider's file; "" when it has
// none of its own, or is composite (its traffic goes to its entry first).
func (a *App) serverOf(node string) string {
	id := providerOf(node)
	if id == "" {
		return ""
	}
	if p, _ := a.providers.Get(id); p.Chain != nil {
		return ""
	}
	n := &a.names
	n.mu.Lock()
	defer n.mu.Unlock()
	at, ok := n.servers[id]
	if !ok || time.Since(at.at) > serversAge {
		at = providerAt{servers: a.providers.Servers(id), at: time.Now()}
		if n.servers == nil {
			n.servers = map[string]providerAt{}
		}
		n.servers[id] = at
	}
	return at.servers[display(node)]
}

// nameCheckOf is the standing lookup of node's server, if there is one.
// Without one, a lookup starts in the background when ask is true, and the
// view is drawn again when it is done.
func (a *App) nameCheckOf(node string, ask bool) (nameCheck, bool) {
	host := a.serverOf(node)
	if host == "" {
		return nameCheck{}, false
	}
	n := &a.names
	n.mu.Lock()
	c, ok := n.hosts[host]
	n.mu.Unlock()
	if ask && (!ok || time.Since(c.at) >= nameCheckAge) {
		if done, started := n.start(host); started {
			go func() {
				if a.lookUpName(context.Background(), host, done) {
					a.emit()
				}
			}()
		}
	}
	return c, ok
}

// start claims host's lookup: started is true when the caller is to run
// it, and done is closed when whoever runs it is done.
func (n *nameChecks) start(host string) (done chan struct{}, started bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if done, ok := n.busy[host]; ok {
		return done, false
	}
	if c, ok := n.hosts[host]; ok && time.Since(c.at) < nameCheckAge {
		return nil, false
	}
	if n.busy == nil {
		n.busy = map[string]chan struct{}{}
	}
	done = make(chan struct{})
	n.busy[host] = done
	return done, true
}

// lookUpName resolves host as a ping would, and keeps whether it did;
// false when there was no answer to keep.
func (a *App) lookUpName(ctx context.Context, host string, done chan struct{}) bool {
	defer close(done)
	n := &a.names
	n.mu.Lock()
	if n.slots == nil {
		n.slots = make(chan struct{}, nameWorkers)
	}
	slots := n.slots
	n.mu.Unlock()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		a.nameDone(host, nil)
		return false
	}
	defer func() { <-slots }()
	resolves, known := a.resolves(ctx, host)
	if !known {
		a.nameDone(host, nil)
		return false
	}
	a.nameDone(host, &nameCheck{resolves: resolves, at: time.Now()})
	return true
}

func (a *App) nameDone(host string, c *nameCheck) {
	n := &a.names
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.busy, host)
	if c != nil {
		if n.hosts == nil {
			n.hosts = map[string]nameCheck{}
		}
		n.hosts[host] = *c
	}
}

// resolves looks host up as a ping of its node does: through the core
// while TUN is on (the system's resolver would get a fake address), the
// system's resolver otherwise. known is false when there was nothing to
// ask, or the caller gave up first.
func (a *App) resolves(ctx context.Context, host string) (resolves, known bool) {
	c, err := a.core.Client()
	if err != nil {
		return false, false
	}
	st := a.settings.Get()
	tunOn := a.takeoverOn(st) && st.Tun && tun.Installed(a.tunBin) && a.tunFault.Load() == nil
	lctx, cancel := context.WithTimeout(ctx, nameTimeout)
	defer cancel()
	_, err = resolveServer(lctx, c, host, tunOn)
	if err != nil && ctx.Err() != nil {
		return false, false
	}
	return err == nil, true
}

// checkFailedNames looks up, before returning, the servers of the nodes in
// snap whose test on route failed for a cause not yet known: a caller that
// just ran the tests gets their causes with them.
func (a *App) checkFailedNames(ctx context.Context, snap Snapshot, route string) {
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for _, v := range snap.Nodes {
		v = v.On(route)
		if !v.Tested || v.Delay > 0 || v.Refused || v.Error != "" {
			continue
		}
		host := a.serverOf(v.Name)
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		done, started := a.names.start(host)
		if done == nil {
			continue // a lookup stands
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if started {
				a.lookUpName(ctx, host, done)
				return
			}
			select { // someone else's lookup
			case <-done:
			case <-ctx.Done():
			}
		}()
	}
	wg.Wait()
}

// testedSnapshot is the view after a test of route's nodes, with the
// causes of its failures.
func (a *App) testedSnapshot(ctx context.Context, route string) Snapshot {
	snap := a.snapshot()
	ctx, cancel := context.WithTimeout(ctx, 2*nameTimeout)
	defer cancel()
	a.checkFailedNames(ctx, snap, route)
	return a.snapshot()
}
