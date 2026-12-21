package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/settings"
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
	// nameTimeout is a lookup's: one that takes longer leaves a test
	// (mainTimeout) little time for the node, and counts as not answered.
	nameTimeout = 3 * time.Second
	// nameWorkers is how many lookups run at once: enough for most
	// subscriptions' names to be through within testedSnapshot's wait when
	// no server answers and each takes all of nameTimeout.
	nameWorkers = 32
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
	gen     int // goes up when the core gets another config; see forget
}

// nameCheck is a lookup of a name by the core. silent, when it does not
// resolve: the DNS servers gave no answer, rather than that there is no
// such name.
type nameCheck struct {
	resolves, silent bool
	at               time.Time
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

// dnsSilent says that most of a provider's names that did not resolve had
// no answer from the DNS servers: it is those that need a look then, not
// which server the provider's names are asked of.
func (a *App) dnsSilent(nodes []NodeView, provider string) bool {
	dns, silent := 0, 0
	for _, n := range nodes {
		if n.Provider != provider || n.Error != failDNS {
			continue
		}
		dns++
		if c, ok := a.nameCheckOf(n.Name, false); ok && c.silent {
			silent++
		}
	}
	return silent*2 > dns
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

// forget drops the lookups that stand, and what those under way find: the
// core has another config, perhaps with other DNS servers.
func (n *nameChecks) forget() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.hosts = nil
	n.gen++
}

// lookUpName resolves host as the core does, and keeps whether it did;
// false when there was nothing to keep.
func (a *App) lookUpName(ctx context.Context, host string, done chan struct{}) bool {
	defer close(done)
	n := &a.names
	n.mu.Lock()
	if n.slots == nil {
		n.slots = make(chan struct{}, nameWorkers)
	}
	slots, gen := n.slots, n.gen
	n.mu.Unlock()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		a.nameDone(host, nil, gen)
		return false
	}
	defer func() { <-slots }()
	check, known := a.resolves(ctx, host)
	if !known {
		a.nameDone(host, nil, gen)
		return false
	}
	check.at = time.Now()
	a.nameDone(host, &check, gen)
	return true
}

func (a *App) nameDone(host string, c *nameCheck, gen int) {
	n := &a.names
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.busy, host)
	if c != nil && gen == n.gen {
		if n.hosts == nil {
			n.hosts = map[string]nameCheck{}
		}
		n.hosts[host] = *c
	}
}

// resolves looks host up as the core does when it connects to a node: in
// its hosts, then with its DNS servers. The system's own resolver is not
// asked: it may know a name the core's servers can't be reached for.
// known is false when the core could not be asked, when the caller gave up
// first, and when the nodes' names have servers of their own in the
// settings, which the core offers no way to ask.
func (a *App) resolves(ctx context.Context, host string) (check nameCheck, known bool) {
	if net.ParseIP(host) != nil {
		return nameCheck{resolves: true}, true
	}
	c, err := a.core.Client()
	if err != nil {
		return nameCheck{}, false
	}
	lctx, cancel := context.WithTimeout(ctx, nameTimeout)
	defer cancel()
	s := a.settings.Get()
	if a.inCoreHosts(lctx, s, host) {
		return nameCheck{resolves: true}, true
	}
	if len(s.ProxyNameservers) > 0 || len(s.ProxyNameserverPolicy) > 0 {
		return nameCheck{}, false
	}
	r := c.ResolveName(lctx, host)
	if r == mihomo.NameNoAnswer && ctx.Err() != nil { // cut short, not unanswered
		return nameCheck{}, false
	}
	return nameCheck{resolves: r == mihomo.NameFound, silent: r == mihomo.NameNoAnswer}, r != mihomo.NameUnknown
}

// inCoreHosts says whether the core has host's address without asking a
// server: in the settings' Hosts, from a developer network, or, with
// UseSystemHosts, in the system's hosts file.
func (a *App) inCoreHosts(ctx context.Context, s settings.Settings, host string) bool {
	for _, h := range s.Hosts {
		if pattern, v, ok := core.Pair(h); ok && hostsPattern(pattern, host) {
			if _, err := netip.ParseAddr(v); err == nil { // a name for a name is for the traffic's lookups alone
				return true
			}
		}
	}
	if len(overlayOf(s, a.devEnv()).Hosts[strings.ToLower(host)]) > 0 {
		return true
	}
	if !s.UseSystemHosts {
		return false
	}
	// Go's own resolver with no server to ask: only the file can answer.
	file := net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("hosts only")
	}}
	_, err := file.LookupHost(ctx, host)
	return err == nil
}

// hostsPattern says whether host is one of the names pattern stands for in
// the core's hosts: +.a is a and every name under it, .a the names under
// it, and a * one label.
func hostsPattern(pattern, host string) bool {
	pattern, host = strings.ToLower(pattern), strings.ToLower(strings.TrimSuffix(host, "."))
	if d, ok := strings.CutPrefix(pattern, "+."); ok {
		return host == d || strings.HasSuffix(host, "."+d)
	}
	if strings.HasPrefix(pattern, ".") {
		return strings.HasSuffix(host, pattern)
	}
	p, h := strings.Split(pattern, "."), strings.Split(host, ".")
	if len(p) != len(h) {
		return false
	}
	for i := range p {
		if p[i] != "*" && p[i] != h[i] {
			return false
		}
	}
	return true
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
