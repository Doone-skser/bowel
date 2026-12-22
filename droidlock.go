package main

// Android's locks on the core's ways in (app_android_listen.go sets them
// up; the Flutter app's bridge had the same: mobile/bridge exits.go, lan.go,
// update.go). Unlike on a Mac, any app on the phone may connect to a port on
// 127.0.0.1, and through a listener of the core leave by the user's nodes.
// So on Android every listener asks for a login or is not there, and the
// app's own requests, which its VPN leaves out, carry the login.
//
// What is here is pure, so that desktop tests can run it.

import (
	"crypto/rand"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/settings"
	"gopkg.in/yaml.v3"
)

// coreFinish changes the core's config last (core.Input.Finish): nil on
// desktops, lockListeners on Android, tunnelConfig on iOS.
var coreFinish func(map[string]any) error

const (
	// droidUser is the user name of the probe's and the app's own login,
	// and of the login sharing with the LAN makes.
	droidUser = "bowel"
	// selfListener is the core's listener for the app's own requests.
	selfListener = "bowel-self"
	// probeListener is core.BuildConfig's listener for the probes.
	probeListener = "moho-probe"
)

// droidLock is what lockListeners gives the listeners of the app's own.
type droidLock struct {
	Pass     string // the probe's and the app's own password
	SelfPort int    // the selfListener's port, 0 for none
}

// lanPrivate are the networks a phone lets in: those of a Wi-Fi or hotspot.
// A phone on a carrier's network may have a public address, and nothing
// from the internet should reach its proxy.
var lanPrivate = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10"}

// lockListeners makes cfg, a config core.BuildConfig finished, Android's:
//   - the mixed port and the HTTP and SOCKS ports are there only while
//     shared with the LAN, which takes a login (authentication) and
//     private networks (not loopback, which core.BuildConfig lets in);
//     nothing on the phone needs them, apps go by the TUN;
//   - no address skips the login: 127.0.0.1 is every app's;
//   - the probe listener and the app's own (selfListener) take l's login;
//     any other listener the LAN login, or it goes;
//   - the resolver listens on no loopback port (the VPN's DNS is hijacked);
//   - a dashboard's TCP controller without a secret goes. The app's own is
//     a unix socket in its private folder, or TCP with a secret.
func lockListeners(cfg map[string]any, l droidLock) error {
	delete(cfg, "skip-auth-prefixes")
	lanUsers := usersOf(stringList(cfg["authentication"]))
	shared, _ := cfg["allow-lan"].(bool)
	shared = shared && len(lanUsers) > 0
	if shared {
		cfg["lan-allowed-ips"] = privateOnly(stringList(cfg["lan-allowed-ips"]))
	} else {
		cfg["allow-lan"] = false
		delete(cfg, "lan-allowed-ips")
		for _, k := range []string{"mixed-port", "port", "socks-port", "redir-port", "tproxy-port"} {
			delete(cfg, k)
		}
	}
	own := []any{map[string]any{"username": droidUser, "password": l.Pass}}
	var out []any
	ls, _ := cfg["listeners"].([]any)
	for _, x := range ls {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		switch {
		case m["name"] == probeListener || m["name"] == selfListener:
			m["users"] = own
		case hasUsers(m["users"]):
		case shared:
			m["users"] = lanUsers
		default:
			continue // open to every app: not on a phone
		}
		out = append(out, m)
	}
	if l.SelfPort > 0 && !slices.ContainsFunc(out, func(x any) bool { return x.(map[string]any)["name"] == selfListener }) {
		// No proxy: the app's requests go by the rules, as any app's would.
		out = append(out, map[string]any{"name": selfListener, "type": "mixed", "listen": "127.0.0.1", "port": l.SelfPort, "users": own})
	}
	cfg["listeners"] = out
	delete(cfg, "tunnels") // a tunnel takes no login
	if dns, ok := cfg["dns"].(map[string]any); ok {
		if addr, _ := dns["listen"].(string); addr != "" && loopbackAddr(addr) {
			delete(dns, "listen")
		}
	}
	if addr, _ := cfg["external-controller"].(string); addr != "" {
		if secret, _ := cfg["secret"].(string); secret == "" {
			delete(cfg, "external-controller")
		}
	}
	for _, k := range []string{"external-controller-tls", "external-controller-cors"} {
		delete(cfg, k)
	}
	return nil
}

// lockOf is the lock lockListeners gave cfg, a config the core runs with,
// and its probe listener's port; ok is false when cfg does not have both.
func lockOf(cfg []byte) (l droidLock, probe int, ok bool) {
	var c struct {
		Listeners []struct {
			Name  string
			Port  int
			Users []struct{ Username, Password string }
		}
	}
	if yaml.Unmarshal(cfg, &c) != nil {
		return droidLock{}, 0, false
	}
	for _, x := range c.Listeners {
		if len(x.Users) != 1 || x.Users[0].Username != droidUser || x.Users[0].Password == "" || x.Port <= 0 {
			continue
		}
		switch x.Name {
		case probeListener:
			l.Pass, probe = x.Users[0].Password, x.Port
		case selfListener:
			l.SelfPort = x.Port
		}
	}
	if l.Pass == "" || l.SelfPort == 0 {
		return droidLock{}, 0, false
	}
	return l, probe, true
}

// tunnelConfig makes cfg, a config core.BuildConfig finished, that of the
// core in iOS's tunnel (app_ios.go), as the Flutter app's bridge had it
// (mobile/bridge: no port on iOS, sharing with the LAN and the geo update
// Android's alone):
//   - Android's locks (lockListeners) with nothing shared, whatever the
//     settings say: no port for apps set by hand, as any app on the phone
//     may connect to 127.0.0.1, and none for other devices, whose
//     connections the tunnel's little memory is not for;
//   - of the listeners the probe's alone, behind l's login: the app's own
//     requests go by the TUN, as any app's;
//   - no download of the rule data in the tunnel, for the same memory: it
//     ships with the app (copyGeo).
func tunnelConfig(cfg map[string]any, l droidLock) error {
	cfg["allow-lan"] = false
	if err := lockListeners(cfg, droidLock{Pass: l.Pass}); err != nil {
		return err
	}
	ls, _ := cfg["listeners"].([]any)
	cfg["listeners"] = slices.DeleteFunc(ls, func(x any) bool { return x.(map[string]any)["name"] != probeListener })
	cfg["geo-auto-update"] = false
	return nil
}

// lanLogin is what sharing with the LAN turned on needs on a phone: a login
// if there is none, and private networks only where the setting lets in all.
func lanLogin(s *settings.Settings) {
	if len(usersOf(s.Authentication)) == 0 {
		s.Authentication = []string{droidUser + ":" + lanPassword()}
	}
	if len(s.LanAllowedIPs) == 0 || slices.Equal(s.LanAllowedIPs, core.DefaultOptions.LanAllowedIPs) {
		s.LanAllowedIPs = slices.Clone(lanPrivate)
	}
}

// lanLoginOf is the first login of the settings, which other devices fill
// in to use the shared port.
func lanLoginOf(s settings.Settings) (user, pass string, ok bool) {
	for _, a := range s.Authentication {
		if u, p, found := strings.Cut(a, ":"); found && u != "" && p != "" {
			return u, p, true
		}
	}
	return "", "", false
}

// lanPassword is 10 letters and digits, easy to type on another computer:
// none that look alike (0 O 1 l I).
func lanPassword() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// usersOf are the "user:pass" entries as a listener's users; one without
// a password is no login.
func usersOf(auth []string) []any {
	var out []any
	for _, a := range auth {
		u, p, ok := strings.Cut(a, ":")
		if ok && u != "" && p != "" {
			out = append(out, map[string]any{"username": u, "password": p})
		}
	}
	return out
}

func hasUsers(v any) bool {
	switch u := v.(type) {
	case []any:
		return len(u) > 0
	case []map[string]any:
		return len(u) > 0
	}
	return false
}

func stringList(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		var out []string
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// privateOnly keeps the networks of nets inside lanPrivate; with none left,
// lanPrivate itself.
func privateOnly(nets []string) []string {
	var priv []netip.Prefix
	for _, p := range lanPrivate {
		priv = append(priv, netip.MustParsePrefix(p))
	}
	var out []string
	for _, n := range nets {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			a, aerr := netip.ParseAddr(n)
			if aerr != nil {
				continue
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		p = p.Masked()
		if slices.ContainsFunc(priv, func(q netip.Prefix) bool { return q.Bits() <= p.Bits() && q.Contains(p.Addr()) }) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return slices.Clone(lanPrivate)
	}
	return out
}

// loopbackAddr says whether addr (host:port, or a host) is on the loopback
// interface or every address, which includes it.
func loopbackAddr(addr string) bool {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	if host == "" || host == "localhost" {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && (a.IsLoopback() || a.IsUnspecified())
}
