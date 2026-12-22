package main

import (
	"context"
	"slices"
	"testing"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
	"gopkg.in/yaml.v3"
)

// droidConfig is core.BuildConfig's config for o, locked as on Android.
func droidConfig(t *testing.T, allowLan bool, o core.Options, l droidLock) map[string]any {
	t.Helper()
	raw, err := core.BuildConfig(core.Input{
		Routes: routes.Template(), Mode: "rule", MixedPort: 7890, AllowLan: allowLan, ProbePort: 40001, Tun: true, Options: o,
		Controller: map[string]any{"external-controller": "", "external-controller-unix": "/data/x/mihomo.sock", "secret": ""},
		Finish:     func(cfg map[string]any) error { return lockListeners(cfg, l) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestAndroidLANNames(t *testing.T) {
	a := dnsApp(t, twoServices())
	osDNS.supported = false // Android sets DNS on the VPN device only.
	osDNS.dhcp = func(context.Context, string) []string { return []string{"192.168.2.1"} }
	s := a.settings.Get()
	env := devnet.Env{}
	env.LocalDNS = a.localDNS(s, env, true)
	raw, err := core.BuildConfig(core.Input{
		Routes: routes.Template(), Mode: "rule", Tun: true, Options: s.Options, Dev: overlayOf(s, env),
		Finish: func(cfg map[string]any) error { return lockListeners(cfg, droidLock{Pass: "test"}) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		DNS struct {
			Filter []string            `yaml:"fake-ip-filter"`
			Policy map[string][]string `yaml:"nameserver-policy"`
		}
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"+.local", "+.lan", "+.home", "+.home.arpa", "+.localdomain", "+.intranet", "+.corp"} {
		if !slices.Contains(cfg.DNS.Filter, pattern) || !slices.Equal(cfg.DNS.Policy[pattern], []string{"192.168.2.1"}) {
			t.Errorf("%s: filtered=%v servers=%v", pattern, slices.Contains(cfg.DNS.Filter, pattern), cfg.DNS.Policy[pattern])
		}
	}
}

func listenerNamed(cfg map[string]any, name string) map[string]any {
	ls, _ := cfg["listeners"].([]any)
	for _, x := range ls {
		if m, _ := x.(map[string]any); m != nil && m["name"] == name {
			return m
		}
	}
	return nil
}

func userOf(t *testing.T, l map[string]any) (string, string) {
	t.Helper()
	us, _ := l["users"].([]any)
	if len(us) == 0 {
		t.Fatalf("listener %v has no users", l["name"])
	}
	u := us[0].(map[string]any)
	return u["username"].(string), u["password"].(string)
}

func TestLockListenersNotShared(t *testing.T) {
	o := core.Options{HTTPPort: 7891, SocksPort: 7892, Authentication: []string{"me:pw"},
		ExtraPorts: []core.ExtraPort{{Port: 7900, Route: "nope"}}}
	cfg := droidConfig(t, false, o, droidLock{Pass: "sekrit", SelfPort: 40002})
	for _, k := range []string{"mixed-port", "port", "socks-port", "skip-auth-prefixes", "lan-allowed-ips"} {
		if _, ok := cfg[k]; ok {
			t.Errorf("%s is there: %v", k, cfg[k])
		}
	}
	if cfg["allow-lan"] != false {
		t.Errorf("allow-lan = %v", cfg["allow-lan"])
	}
	for _, name := range []string{probeListener, selfListener} {
		l := listenerNamed(cfg, name)
		if l == nil {
			t.Fatalf("no %s listener", name)
		}
		if u, p := userOf(t, l); u != droidUser || p != "sekrit" {
			t.Errorf("%s login %s:%s", name, u, p)
		}
	}
	if l := listenerNamed(cfg, selfListener); l["listen"] != "127.0.0.1" || l["port"] != 40002 || l["proxy"] != nil {
		t.Errorf("self listener %v", l)
	}
	if dns, _ := cfg["dns"].(map[string]any); dns["listen"] != nil {
		t.Errorf("resolver listens on %v", dns["listen"])
	}
	if cfg["external-controller-unix"] != "/data/x/mihomo.sock" {
		t.Errorf("controller socket %v", cfg["external-controller-unix"])
	}
}

func TestLockListenersAllowLanWithoutLogin(t *testing.T) {
	// Sharing asked for with no login (set by hand): nothing is opened.
	cfg := droidConfig(t, true, core.Options{}, droidLock{Pass: "x", SelfPort: 40002})
	if _, ok := cfg["mixed-port"]; ok || cfg["allow-lan"] != false {
		t.Errorf("mixed-port %v, allow-lan %v", cfg["mixed-port"], cfg["allow-lan"])
	}
}

func TestLockListenersShared(t *testing.T) {
	o := core.Options{Authentication: []string{"me:pw"}, LanAllowedIPs: []string{"0.0.0.0/0", "192.168.1.0/24", "::/0"}}
	cfg := droidConfig(t, true, o, droidLock{Pass: "sekrit", SelfPort: 40002})
	if cfg["mixed-port"] != 7890 || cfg["allow-lan"] != true {
		t.Errorf("mixed-port %v, allow-lan %v", cfg["mixed-port"], cfg["allow-lan"])
	}
	if _, ok := cfg["skip-auth-prefixes"]; ok {
		t.Error("loopback skips the login")
	}
	if got := stringList(cfg["lan-allowed-ips"]); !slices.Equal(got, []string{"192.168.1.0/24"}) {
		t.Errorf("lan-allowed-ips %v", got)
	}
}

// Networks narrowed by the user: BuildConfig lets loopback in beside them,
// and on a phone, where it is every app's, it goes again.
func TestLockListenersSharedNarrowed(t *testing.T) {
	o := core.Options{Authentication: []string{"me:pw"}, LanAllowedIPs: []string{"192.168.1.0/24"}}
	cfg := droidConfig(t, true, o, droidLock{Pass: "sekrit", SelfPort: 40002})
	if got := stringList(cfg["lan-allowed-ips"]); !slices.Equal(got, []string{"192.168.1.0/24"}) {
		t.Errorf("lan-allowed-ips %v", got)
	}
	// The app's own listeners have a login of their own, so the core
	// doesn't ask those networks about them.
	for _, name := range []string{probeListener, selfListener} {
		if u, p := userOf(t, listenerNamed(cfg, name)); u != droidUser || p != "sekrit" {
			t.Errorf("%s login %s:%s", name, u, p)
		}
	}
}

func TestLockListenersOtherListeners(t *testing.T) {
	ls := func() []any {
		return []any{
			map[string]any{"name": probeListener, "listen": "127.0.0.1", "port": 1},
			map[string]any{"name": "bowel-port-7900", "listen": "127.0.0.1", "port": 7900},
			map[string]any{"name": "own", "listen": "127.0.0.1", "port": 7901, "users": []any{map[string]any{"username": "a", "password": "b"}}},
		}
	}
	cfg := map[string]any{"listeners": ls(), "tunnels": []any{"tcp,127.0.0.1:6553,1.1.1.1:53,DIRECT"}, "external-controller": "0.0.0.0:9090", "secret": ""}
	_ = lockListeners(cfg, droidLock{Pass: "p"})
	if listenerNamed(cfg, "bowel-port-7900") != nil {
		t.Error("an extra port with no login stays")
	}
	if listenerNamed(cfg, "own") == nil || listenerNamed(cfg, selfListener) != nil {
		t.Error("listeners", cfg["listeners"])
	}
	if cfg["tunnels"] != nil || cfg["external-controller"] != nil {
		t.Errorf("tunnels %v, controller %v", cfg["tunnels"], cfg["external-controller"])
	}

	cfg = map[string]any{"listeners": ls(), "allow-lan": true, "authentication": []string{"me:pw"}, "external-controller": "127.0.0.1:9090", "secret": "s"}
	_ = lockListeners(cfg, droidLock{Pass: "p"})
	if u, p := userOf(t, listenerNamed(cfg, "bowel-port-7900")); u != "me" || p != "pw" {
		t.Errorf("shared extra port login %s:%s", u, p)
	}
	if cfg["external-controller"] != "127.0.0.1:9090" {
		t.Error("a controller with a secret went")
	}
}

func TestLanLogin(t *testing.T) {
	var s settings.Settings
	s.LanAllowedIPs = slices.Clone(core.DefaultOptions.LanAllowedIPs)
	lanLogin(&s)
	if len(usersOf(s.Authentication)) != 1 || !slices.Equal(s.LanAllowedIPs, lanPrivate) {
		t.Errorf("auth %v, ips %v", s.Authentication, s.LanAllowedIPs)
	}
	s.Authentication, s.LanAllowedIPs = []string{"me:pw"}, []string{"10.1.0.0/16"}
	lanLogin(&s)
	if !slices.Equal(s.Authentication, []string{"me:pw"}) || !slices.Equal(s.LanAllowedIPs, []string{"10.1.0.0/16"}) {
		t.Errorf("own choices changed: %v %v", s.Authentication, s.LanAllowedIPs)
	}
}

func TestPrivateOnly(t *testing.T) {
	for _, c := range []struct {
		in, want []string
	}{
		{[]string{"0.0.0.0/0"}, lanPrivate},
		{[]string{"192.168.0.0/16", "8.8.8.8/32", "fe80::1", "10.0.0.0/7"}, []string{"192.168.0.0/16", "fe80::1"}},
		{nil, lanPrivate},
	} {
		if got := privateOnly(c.in); !slices.Equal(got, c.want) {
			t.Errorf("privateOnly(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestLanLoginOf(t *testing.T) {
	s := settings.Settings{Authentication: []string{"nopass:", "bowel:abc:def", "x:y"}}
	if u, p, ok := lanLoginOf(s); !ok || u != "bowel" || p != "abc:def" {
		t.Fatalf("lanLoginOf = %q %q %v, want bowel abc:def", u, p, ok)
	}
	if _, _, ok := lanLoginOf(settings.Settings{Authentication: []string{":p", "u"}}); ok {
		t.Fatal("a login without a user or a password is none")
	}
}

// The config of the core in iOS's tunnel: no port is open, whatever the
// settings ask (any app on the phone may connect to 127.0.0.1, and the
// tunnel's little memory is not for other devices), the probe's listener
// alone stays, behind the login, and the tunnel downloads no rule data.
func TestTunnelConfigOpensNoPort(t *testing.T) {
	o := core.Options{HTTPPort: 7891, SocksPort: 7892, Authentication: []string{"me:pw"}, GeoAutoUpdate: true,
		ExtraPorts: []core.ExtraPort{{Port: 7900, Route: "nope"}}}
	raw, err := core.BuildConfig(core.Input{
		Routes: routes.Template(), Mode: "rule", MixedPort: 7890, AllowLan: true, ProbePort: 40001, Tun: true, Options: o,
		Controller: map[string]any{"external-controller": "", "external-controller-unix": "/group/core/c.sock", "secret": ""},
		Finish:     func(cfg map[string]any) error { return tunnelConfig(cfg, droidLock{Pass: "sekrit"}) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mixed-port", "port", "socks-port", "redir-port", "tproxy-port", "skip-auth-prefixes", "lan-allowed-ips"} {
		if _, ok := cfg[k]; ok {
			t.Errorf("%s is there: %v", k, cfg[k])
		}
	}
	if cfg["allow-lan"] != false {
		t.Errorf("allow-lan = %v", cfg["allow-lan"])
	}
	if cfg["geo-auto-update"] != false {
		t.Errorf("geo-auto-update = %v", cfg["geo-auto-update"])
	}
	ls, _ := cfg["listeners"].([]any)
	if len(ls) != 1 || listenerNamed(cfg, probeListener) == nil {
		t.Fatalf("listeners %v, want the probe's alone", ls)
	}
	if u, p := userOf(t, listenerNamed(cfg, probeListener)); u != droidUser || p != "sekrit" {
		t.Errorf("the probe's login %s:%s", u, p)
	}
	if dns, _ := cfg["dns"].(map[string]any); dns["listen"] != nil {
		t.Errorf("resolver listens on %v", dns["listen"])
	}
	if cfg["external-controller-unix"] != "/group/core/c.sock" {
		t.Errorf("controller socket %v", cfg["external-controller-unix"])
	}

	// A listener of the user's own, with a login: Android keeps it, the
	// tunnel does not.
	own := map[string]any{"listeners": []any{
		map[string]any{"name": probeListener, "listen": "127.0.0.1", "port": 1},
		map[string]any{"name": "own", "listen": "127.0.0.1", "port": 7901, "users": []any{map[string]any{"username": "a", "password": "b"}}},
	}, "allow-lan": true, "authentication": []string{"me:pw"}, "mixed-port": 7890}
	if err := tunnelConfig(own, droidLock{Pass: "p"}); err != nil {
		t.Fatal(err)
	}
	if listenerNamed(own, "own") != nil || own["mixed-port"] != nil || own["allow-lan"] != false {
		t.Errorf("the tunnel keeps a port: %v", own)
	}
}

// A core that outlived the app's last run keeps its login and ports: the
// lock read back from its config makes the same config again, TUN and all,
// so that taking it over changes no listener and starts no other core.
func TestLockOfConfig(t *testing.T) {
	want := droidLock{Pass: "0123abcd", SelfPort: 40002}
	build := func(allowLan bool, l droidLock) []byte {
		o := core.DefaultOptions.Clone()
		if allowLan {
			o.Authentication = []string{"me:secret"}
		}
		b, err := yaml.Marshal(droidConfig(t, allowLan, o, l))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, lan := range []bool{false, true} {
		cfg := build(lan, want)
		l, probe, ok := lockOf(cfg)
		if !ok || l != want || probe != 40001 {
			t.Fatalf("LAN %v: lock %+v, probe %d, ok %v", lan, l, probe, ok)
		}
		if again := build(lan, l); string(again) != string(cfg) {
			t.Errorf("LAN %v: the lock read back makes another config", lan)
		}
		if started := core.TunKey(cfg); renewVPNCore(&started, build(!lan, l)) {
			t.Errorf("LAN %v: a change of sharing starts another core", lan)
		}
	}
	for name, cfg := range map[string]string{
		"empty": "", "unreadable": "{", "no login": "listeners: [{name: moho-probe, port: 1}, {name: bowel-self, port: 2}]",
		"no self": "listeners: [{name: moho-probe, port: 1, users: [{username: bowel, password: x}]}]",
	} {
		if l, _, ok := lockOf([]byte(cfg)); ok || l != (droidLock{}) {
			t.Errorf("%s: a lock: %+v", name, l)
		}
	}
}
