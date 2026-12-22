package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/egoist/mygo/netproxy"
	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
)

// systemProxyFor is the proxy the system's settings give a request; tests
// replace it.
var systemProxyFor = netproxy.Proxy

// subClient is the client subscriptions are downloaded with: a.http, which
// goes by the system's settings, or with SubscriptionViaProxy one that goes
// through the core's mixed port first, whether anything is taken over or
// not (#701). On phones a.http is it already: Android's goes by the core
// while it runs (app_android_listen.go), and iOS's by the VPN.
func (a *App) subClient() *http.Client {
	if onMobile || a.http == nil || !a.settings.Get().SubscriptionViaProxy {
		return a.http
	}
	rest := a.http.Transport
	if rest == nil {
		rest = http.DefaultTransport
	}
	c := *a.http
	c.Transport = newViaCore(a.ownProxy, rest)
	return &c
}

// ownProxy is the core's mixed port as a proxy for req, or nil where it is
// of no use: this machine's own addresses, a core that isn't running, and
// takeover turned off with an exit lock on, when the core sends all but the
// locked groups' traffic direct (guarding). Nor where the system's settings
// lead to that port anyway: once is enough. The core asks no login of this
// machine (skip-auth-prefixes), whatever Authentication has.
func (a *App) ownProxy(req *http.Request) *url.URL {
	s := a.settings.Get()
	if h := req.URL.Hostname(); h == "" || loopbackAddr(h) || a.core.Status().State != core.Running || a.guarding(s) {
		return nil
	}
	own := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(s.MixedPort)}
	if u, _ := systemProxyFor(req); u != nil && u.Port() == own.Port() && loopbackAddr(u.Hostname()) {
		return nil
	}
	return own
}

// viaCore sends a request through the proxy own names, and by rest when it
// names none or the request doesn't get through. A subscription is where
// the nodes come from: with none yet, or every one of them expired, going
// on without them is the only way to get working ones. What the
// subscription's server answers stands, whatever it is.
type viaCore struct {
	own  func(*http.Request) *url.URL
	core *http.Transport
	rest http.RoundTripper
}

func newViaCore(own func(*http.Request) *url.URL, rest http.RoundTripper) *viaCore {
	t := netproxy.Transport().Clone()
	t.Proxy = func(req *http.Request) (*url.URL, error) { return own(req), nil }
	// A kept connection would stay on the node it was opened through.
	t.DisableKeepAlives = true
	// Nor does a node that connects and then says nothing take all the time
	// the download has (30 s, provider.fetch): half is left to go without it.
	t.ResponseHeaderTimeout = 15 * time.Second
	return &viaCore{own, t, rest}
}

func (t *viaCore) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.own(req) == nil || req.Body != nil && req.Body != http.NoBody { // a body may be half read by the second try
		return t.rest.RoundTrip(req)
	}
	resp, err := t.core.RoundTrip(req)
	// For plain HTTP the core answers 502 itself when it can't connect; for
	// HTTPS it closes the connection.
	if err == nil && req.URL.Scheme == "http" && resp.StatusCode == http.StatusBadGateway {
		resp.Body.Close()
		err = errors.New(resp.Status)
	}
	if err == nil || req.Context().Err() != nil {
		return resp, err
	}
	log.Println("subscription: not through the core, going on without it:", err)
	resp, rerr := t.rest.RoundTrip(req)
	if rerr != nil {
		return nil, fmt.Errorf(i18n.T("经 Bowel 的代理没有下载成功（%v），不经过它也失败: %w", "It didn't download through Bowel's proxy (%v), and without it failed too: %w"), err, rerr)
	}
	return resp, nil
}
