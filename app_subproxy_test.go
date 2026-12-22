package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// restTrip is the way without the core: it counts what comes to it.
type restTrip struct {
	n   atomic.Int32
	err error
}

func (r *restTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	r.n.Add(1)
	if r.err != nil {
		return nil, r.err
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("rest")), Request: req}, nil
}

func TestViaCoreAndItsFallback(t *testing.T) {
	answer := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code); _, _ = io.WriteString(w, body) }
	}
	// What the core does with an HTTPS request it can't connect.
	hangUp := func(w http.ResponseWriter, _ *http.Request) {
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		c.Close()
	}
	for _, c := range []struct {
		name, url string
		proxy     http.HandlerFunc // nil: nothing listens
		none      bool             // no proxy to go by
		code      int
		body      string
		rest      int32
	}{
		{"answered", "http://sub.example/x", answer(200, "core"), false, 200, "core", 0},
		{"the server refuses", "http://sub.example/x", answer(403, "no"), false, 403, "no", 0},
		{"no node, http", "http://sub.example/x", answer(502, ""), false, 200, "rest", 1},
		{"no node, https", "https://sub.example/x", hangUp, false, 200, "rest", 1},
		{"port not open", "http://sub.example/x", nil, false, 200, "rest", 1},
		{"no proxy", "http://sub.example/x", answer(200, "core"), true, 200, "rest", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			host := deadAddr(t)
			if c.proxy != nil {
				srv := httptest.NewServer(c.proxy)
				defer srv.Close()
				host = srv.Listener.Addr().String()
			}
			rest := &restTrip{}
			own := func(*http.Request) *url.URL {
				if c.none {
					return nil
				}
				return &url.URL{Scheme: "http", Host: host}
			}
			resp, err := (&http.Client{Transport: newViaCore(own, rest)}).Get(c.url)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != c.code || string(b) != c.body || rest.n.Load() != c.rest {
				t.Errorf("got %d %q with %d without the core, want %d %q with %d", resp.StatusCode, b, rest.n.Load(), c.code, c.body, c.rest)
			}
		})
	}
}

func TestViaCoreSaysBothFailures(t *testing.T) {
	host := deadAddr(t)
	rest := &restTrip{err: errors.New("reset by peer")}
	own := func(*http.Request) *url.URL { return &url.URL{Scheme: "http", Host: host} }
	_, err := (&http.Client{Transport: newViaCore(own, rest)}).Get("http://sub.example/x")
	if err == nil || !strings.Contains(err.Error(), host) || !strings.Contains(err.Error(), "reset by peer") {
		t.Errorf("error %v, want both failures", err)
	}
	// One given up on is not tried again.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := rest.n.Load()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://sub.example/x", nil)
	if _, err := newViaCore(own, rest).RoundTrip(req); err == nil || rest.n.Load() != n {
		t.Errorf("cancelled: error %v, %d more tries", err, rest.n.Load()-n)
	}
}

// A node that takes the request and never answers leaves time to go on
// without it: the download as a whole has 30 seconds.
func TestViaCoreGivesUpOnASilentNode(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer srv.Close()
	defer close(stop)
	own := func(*http.Request) *url.URL { return &url.URL{Scheme: "http", Host: srv.Listener.Addr().String()} }
	rest := &restTrip{}
	v := newViaCore(own, rest)
	if d := v.core.ResponseHeaderTimeout; d <= 0 || d > 15*time.Second {
		t.Errorf("waits %v for an answer, want at most half of the download's 30s", d)
	}
	v.core.ResponseHeaderTimeout = min(max(v.core.ResponseHeaderTimeout, 0), 100*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://sub.example/x", nil)
	resp, err := v.RoundTrip(req)
	if err != nil || rest.n.Load() != 1 {
		t.Fatalf("error %v, %d tries without the core, want one that answers", err, rest.n.Load())
	}
	resp.Body.Close()
}

// proxyNode is an HTTP proxy for a node to be: it answers every request
// with a subscription of one node named by what was asked for.
func proxyNode(t *testing.T) (port int, asked *atomic.Int32) {
	asked = &atomic.Int32{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		_, _ = io.WriteString(w, "proxies:\n  - {name: through-node, type: direct}\n")
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || !strings.HasPrefix(r.Host, "sub.example:") {
			http.Error(w, "not for this node", http.StatusForbidden)
			return
		}
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		_ = (&http.Server{Handler: h}).Serve(&oneConn{c: c})
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port, asked
}

// oneConn is a listener with one connection to give.
type oneConn struct {
	c    net.Conn
	done bool
}

func (l *oneConn) Accept() (net.Conn, error) {
	if l.done {
		return nil, io.EOF
	}
	l.done = true
	return l.c, nil
}
func (l *oneConn) Close() error   { return nil }
func (l *oneConn) Addr() net.Addr { return l.c.LocalAddr() }

// With nothing taken over, a real core carries the download to the node its
// rules say, with a login set for the LAN; off, and where the core is of no
// use, it goes as it always did.
func TestCoreSubscriptionThroughTheMixedPort(t *testing.T) {
	a, _ := routingApp(t, func(s *settings.Settings) {
		s.Authentication, s.AllowLan = []string{"u:p"}, true
		s.Rules = []routes.UserRule{{Kind: "domain", Value: "sub.example", Route: "ai"}}
	})
	s := a.settings.Get()
	if a.takeoverOn(s) || a.core.Status().State != core.Running {
		t.Fatalf("takeover %v, core %v: want off and running", a.takeoverOn(s), a.core.Status().State)
	}
	port, asked := proxyNode(t)
	file := fmt.Sprintf("proxies:\n  - {name: carrier, type: http, server: 127.0.0.1, port: %d}\n", port)
	if _, err := a.addProvider(context.Background(), file); err != nil {
		t.Fatal(err)
	}
	node := ""
	for end := time.Now().Add(10 * time.Second); node == "" && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		a.refresh()
		for _, n := range a.snapshot().Nodes {
			if strings.HasPrefix(n.Name, "carrier") {
				node = n.Name
			}
		}
	}
	if err := a.selectNode("ai", node); err != nil {
		t.Fatal(err)
	}
	rest := &restTrip{err: errors.New("reset by peer")}
	a.http = &http.Client{Transport: rest}

	const link = "http://sub.example/token"
	if a.subClient() != a.http {
		t.Error("off, the client is not the app's own")
	}
	if _, err := a.addProvider(context.Background(), link); err == nil || rest.n.Load() != 1 || asked.Load() != 0 {
		t.Fatalf("off: error %v, %d direct, %d by the node", err, rest.n.Load(), asked.Load())
	}

	pid := a.core.Status().PID
	if err := a.updateSettings(func(s *settings.Settings) { s.SubscriptionViaProxy = true }); err != nil {
		t.Fatal(err)
	}
	p, err := a.addProvider(context.Background(), link)
	if err != nil || asked.Load() != 1 || rest.n.Load() != 1 {
		t.Fatalf("on: error %v, %d direct, %d by the node", err, rest.n.Load(), asked.Load())
	}
	if err := a.updateProvider(context.Background(), p.ID); err != nil || asked.Load() != 2 {
		t.Errorf("update: error %v, %d by the node", err, asked.Load())
	}
	if _, err := a.providers.SetAutoUpdateMinutes(p.ID, 60); err != nil {
		t.Fatal(err)
	}
	a.autoUpdateProviders(time.Now().Add(48 * time.Hour))
	// The one without the core is routingApp's own, on this machine.
	if asked.Load() != 3 || rest.n.Load() != 2 {
		t.Errorf("automatic update: %d by the node, %d direct", asked.Load(), rest.n.Load())
	}
	if got := a.core.Status().PID; got != pid {
		t.Errorf("the core's pid went %d → %d", pid, got)
	}

	// A node that has gone: the core can't connect, and the download goes on
	// without it.
	rest.err = nil
	if err := a.updateSettings(func(s *settings.Settings) {
		s.Rules = []routes.UserRule{{Kind: "domain", Value: "sub.example", Route: routes.Reject}}
	}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"http://sub.example/", "https://sub.example/"} {
		n := rest.n.Load()
		resp, err := a.subClient().Get(u)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if rest.n.Load() != n+1 {
			t.Errorf("%s: refused by the core, it was not tried without", u)
		}
	}
}

func TestOwnProxy(t *testing.T) {
	a, _ := routingApp(t, nil)
	ask := func(u string) *url.URL {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a.ownProxy(req)
	}
	want := fmt.Sprintf("http://127.0.0.1:%d", a.settings.Get().MixedPort)
	if got := ask("https://sub.example/"); got == nil || got.String() != want {
		t.Errorf("proxy %v, want %s", got, want)
	}
	if got := ask("http://127.0.0.1:8080/"); got != nil {
		t.Errorf("this machine's own address goes by %v", got)
	}
	// The system's settings lead there already: not twice.
	system := ""
	saved := systemProxyFor
	t.Cleanup(func() { systemProxyFor = saved })
	systemProxyFor = func(*http.Request) (*url.URL, error) { return url.Parse(system) }
	system = want
	if got := ask("https://sub.example/"); got != nil {
		t.Errorf("the system's proxy is the core already, yet %v", got)
	}
	system = "http://127.0.0.1:1" // another's
	if got := ask("https://sub.example/"); got == nil {
		t.Error("another program's proxy is preferred to the core")
	}
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Routing.SetLocked("ai", true) }); err != nil {
		t.Fatal(err)
	}
	if got := ask("https://sub.example/"); got != nil {
		t.Errorf("takeover off with an exit lock: goes by %v, which would send it direct", got)
	}
}
