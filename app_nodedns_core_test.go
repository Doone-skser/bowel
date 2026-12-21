package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// nameServer is a name server on a port of its own that answers names, by
// name and type ("v4.bowel.test. A"), and says any other does not exist.
// While silent it answers nothing.
func nameServer(t *testing.T, names map[string]string) (addr string, silent *atomic.Bool) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	silent = new(atomic.Bool)
	srv := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		if silent.Load() {
			return
		}
		m := new(dns.Msg)
		m.SetReply(q)
		name := strings.ToLower(q.Question[0].Name)
		if v := names[name+" "+dns.TypeToString[q.Question[0].Qtype]]; v != "" {
			rr, err := dns.NewRR(name + " 60 IN " + dns.TypeToString[q.Question[0].Qtype] + " " + v)
			if err != nil {
				t.Error(err)
				return
			}
			m.Answer = append(m.Answer, rr)
		} else if names[name+" A"]+names[name+" AAAA"] == "" {
			m.Rcode = dns.RcodeNameError
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return conn.LocalAddr().String(), silent
}

// systemDNS makes addr the system's resolver for this process; nothing on
// this machine changes.
func systemDNS(t *testing.T, addr string) {
	t.Helper()
	saved := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		if !strings.HasPrefix(network, "udp") {
			return nil, errors.New("udp only")
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	t.Cleanup(func() { net.DefaultResolver = saved })
}

// nodeErrors runs a core whose options are prepare's, tests one node for
// each of servers, on a port nothing listens on, and returns why each
// failed, with the provider's view.
func nodeErrors(t *testing.T, prepare func(*settings.Settings), servers ...string) (map[string]string, ProviderView) {
	t.Helper()
	a, _ := routingApp(t, func(s *settings.Settings) {
		s.DevOff = true
		prepare(s)
	})
	closed, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxies:\n")
		for _, s := range servers {
			_, _ = io.WriteString(w, "  - {name: \""+s+"\", type: http, server: \""+s+"\", port: "+strconv.Itoa(closed)+"}\n")
		}
	}))
	t.Cleanup(sub.Close)
	ctx := context.Background()
	pv, err := a.addProvider(ctx, sub.URL+"/names")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.testRoute(ctx, routes.Default); err != nil {
		t.Fatal(err)
	}
	// The last results may take a refresh more to show.
	var snap Snapshot
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		a.refresh()
		snap = a.testedSnapshot(ctx, routes.Default)
		if !slices.ContainsFunc(snap.Nodes, func(n NodeView) bool { return n.Provider == pv.ID && !n.Tested }) || time.Now().After(end) {
			break
		}
	}
	got := map[string]string{}
	for _, n := range snap.Nodes {
		if n.Provider != pv.ID {
			continue
		}
		if !n.Tested || n.Delay != 0 {
			t.Fatalf("%s should have failed: %+v", n.Display, n)
		}
		got[display(n.Name)] = n.Error
	}
	if len(got) != len(servers) {
		t.Fatalf("nodes %v, want %v", got, servers)
	}
	for _, v := range snap.Providers {
		if v.ID == pv.ID {
			return got, v
		}
	}
	t.Fatal("no provider")
	return nil, ProviderView{}
}

// TestCoreNodeNamesUpstreamSilent: the core's upstream server does not
// answer and the system's does. The core can't find the nodes, whatever
// the system knows, so their names are the cause.
func TestCoreNodeNamesUpstreamSilent(t *testing.T) {
	system, _ := nameServer(t, map[string]string{"a.bowel.test. A": "127.0.0.1", "b.bowel.test. A": "127.0.0.1"})
	upstream, silent := nameServer(t, nil)
	silent.Store(true)
	systemDNS(t, system)
	got, pv := nodeErrors(t, func(s *settings.Settings) { s.Nameservers = []string{upstream} }, "a.bowel.test", "b.bowel.test")
	for n, why := range got {
		if why != failDNS {
			t.Errorf("%s failed for %q, want %q", n, why, failDNS)
		}
	}
	if !pv.NamesUnresolved || !pv.DNSSilent {
		t.Errorf("the provider should say its names did not resolve for want of an answer: %v %v", pv.NamesUnresolved, pv.DNSSilent)
	}
}

// TestCoreNodeNamesUpstreamAnswers: the core's upstream server answers and
// the system's knows none of the names. A name the core has an address for,
// an IPv6 one or one from its hosts too, is not why a node failed; one the
// server says does not exist is, and the hint is then not to change the
// server.
func TestCoreNodeNamesUpstreamAnswers(t *testing.T) {
	system, _ := nameServer(t, nil)
	upstream, _ := nameServer(t, map[string]string{"v4.bowel.test. A": "127.0.0.1", "v6.bowel.test. AAAA": "::1"})
	systemDNS(t, system)
	servers := []string{"v4.bowel.test", "v6.bowel.test", "a.hosts.bowel.test", "127.0.0.1"}
	for i := range 16 { // enough for the provider to say so: 80% of its nodes
		servers = append(servers, fmt.Sprintf("none%d.bowel.test", i))
	}
	got, pv := nodeErrors(t, func(s *settings.Settings) {
		s.Nameservers = []string{upstream}
		s.IPv6 = core.IPv6On
		s.Hosts = []string{"+.hosts.bowel.test=127.0.0.1"}
	}, servers...)
	for n, why := range got {
		want := failTCP
		if strings.HasPrefix(n, "none") {
			want = failDNS
		}
		if why != want {
			t.Errorf("%s failed for %q, want %q", n, why, want)
		}
	}
	if !pv.NamesUnresolved || pv.DNSSilent {
		t.Errorf("the provider should say its names did not resolve, with an answer: %v %v", pv.NamesUnresolved, pv.DNSSilent)
	}
}

// TestCoreNodeNamesOwnServers: nodes' names with DNS servers of their own
// are looked up by those, which the core gives no way to ask; the upstream
// servers' answer is no cause then, and nor is one from before they were
// set.
func TestCoreNodeNamesOwnServers(t *testing.T) {
	upstream, _ := nameServer(t, nil)
	own, _ := nameServer(t, map[string]string{"a.bowel.test. A": "127.0.0.1"})
	a, _ := routingApp(t, func(s *settings.Settings) { s.DevOff, s.Nameservers = true, []string{upstream} })
	const host = "a.bowel.test"
	lookUp := func() (nameCheck, bool) {
		t.Helper()
		done, started := a.names.start(host)
		if !started {
			t.Fatal("an earlier lookup stands")
		}
		a.lookUpName(context.Background(), host, done)
		c, ok := a.names.hosts[host]
		return c, ok
	}
	if c, ok := lookUp(); !ok || c.resolves || c.silent {
		t.Fatalf("by the upstream servers: %+v %v", c, ok)
	}
	// A caller that gives up early learns nothing.
	a.names.forget()
	short, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	if c, known := a.resolves(short, host); known {
		t.Errorf("cut short: %+v, want no verdict", c)
	}
	for name, set := range map[string]func(*settings.Settings){
		"servers": func(s *settings.Settings) { s.ProxyNameservers = []string{own} },
		"policy": func(s *settings.Settings) {
			s.ProxyNameservers, s.ProxyNameserverPolicy = nil, []string{"+.bowel.test=" + own}
		},
	} {
		if err := a.updateSettings(set); err != nil {
			t.Fatal(err)
		}
		if c, ok := lookUp(); ok {
			t.Errorf("%s: %+v, want no verdict", name, c)
		}
	}
}
