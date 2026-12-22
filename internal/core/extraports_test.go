package core

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/oboo/moho/internal/routes"
	"gopkg.in/yaml.v3"
)

// extraListeners are the listeners of a config besides the probe's: their
// proxy by their port. Each is a mixed port of this machine alone, with UDP.
func extraListeners(t *testing.T, in Input) map[int]string {
	t.Helper()
	out := map[int]string{}
	for port, l := range listenersOf(t, in) {
		if l.Listen != "127.0.0.1" {
			t.Errorf("listener %+v", l)
		}
		out[port] = l.Proxy
	}
	return out
}

type listener struct {
	Name, Type, Listen, Proxy string
	Port                      int
	UDP                       bool
}

// listenersOf are the extra ports' listeners of a config, by their port.
func listenersOf(t *testing.T, in Input) map[int]listener {
	t.Helper()
	b, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ Listeners []listener }
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	out := map[int]listener{}
	for _, l := range cfg.Listeners {
		if l.Name == "moho-probe" {
			continue
		}
		if l.Type != "mixed" || !l.UDP || l.Name != ExtraPortListener(l.Port) {
			t.Errorf("listener %+v", l)
		}
		out[l.Port] = l
	}
	return out
}

// TestExtraPortsOnTheLan: a port marked lan listens on every address, as
// the mixed port does, only while allowLan is on, and the networks it
// answers are allowLan's own; one not marked stays on 127.0.0.1. Neither
// has users of its own, which is what gives a listener the core's
// authentication and allowed networks.
func TestExtraPortsOnTheLan(t *testing.T) {
	ports := []ExtraPort{{Port: 7901, Route: "ai", Lan: true}, {Port: 7902, Route: "media"}}
	in := Input{Routes: routes.Template(), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x",
		Options: Options{ExtraPorts: ports, LanAllowedIPs: []string{"192.168.0.0/16"}, Authentication: []string{"u:p"}}}
	for _, lan := range []bool{false, true} {
		in.AllowLan = lan
		got := listenersOf(t, in)
		want := "127.0.0.1"
		if lan {
			want = anyAddr()
		}
		if got[7901].Listen != want || got[7902].Listen != "127.0.0.1" {
			t.Errorf("allowLan %v: listening on %q and %q", lan, got[7901].Listen, got[7902].Listen)
		}
		if got[7901].Proxy != "AI 服务" || got[7902].Proxy != "流媒体" {
			t.Errorf("allowLan %v: %+v", lan, got)
		}
		b, _ := BuildConfig(in)
		var cfg struct {
			LanAllowed []string         `yaml:"lan-allowed-ips"`
			Auth       []string         `yaml:"authentication"`
			Listeners  []map[string]any `yaml:"listeners"`
		}
		if err := yaml.Unmarshal(b, &cfg); err != nil {
			t.Fatal(err)
		}
		if lan && fmt.Sprint(cfg.LanAllowed) != "[192.168.0.0/16 127.0.0.0/8 ::1/128]" || len(cfg.Auth) != 1 {
			t.Errorf("allowLan %v: allowed %v, authentication %v", lan, cfg.LanAllowed, cfg.Auth)
		}
		for _, l := range cfg.Listeners {
			if _, has := l["users"]; has {
				t.Errorf("a listener with users of its own skips the guards: %v", l)
			}
		}
	}
	if a := anyAddr(); a != "::" && a != "0.0.0.0" {
		t.Errorf("anyAddr %q", a)
	}
}

// TestExtraPortsInConfig: each extra port is a listener of this machine
// alone that goes where its route's rules go, in every mode; one whose route
// is gone is left out, and so are all of them under a provider's routing,
// which has none of these groups.
func TestExtraPortsInConfig(t *testing.T) {
	var p routes.Plan
	p.ChangePolicy("media", func(q *routes.Policy) { q.Direct = true })
	all := routes.Build(p, nil)
	ports := []ExtraPort{{Port: 7901, Route: "ai"}, {Port: 7902, Route: routes.Default}, {Port: 7903, Route: "media"}, {Port: 7904, Route: "direct"}, {Port: 7905, Route: routes.Reject}, {Port: 7906, Route: "gone"}}
	want := map[int]string{7901: "AI 服务", 7902: "默认", 7903: "流媒体", 7904: "DIRECT", 7905: "REJECT"}
	for _, mode := range []string{"rule", "global", "direct"} {
		in := Input{Routes: all, Mode: mode, MixedPort: 7899, ProbePort: 7900, TestURL: "x", Options: Options{ExtraPorts: ports}}
		got := extraListeners(t, in)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s mode: listeners %v, want %v", mode, got, want)
		}
	}
	in := Input{Routes: all, Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x", Options: Options{ExtraPorts: ports},
		Imported: &Imported{Rules: []string{"MATCH,DIRECT"}}}
	if got := extraListeners(t, in); len(got) != 0 {
		t.Errorf("a provider's routing: listeners %v", got)
	}
	if got := extraListeners(t, Input{Routes: all, Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x"}); len(got) != 0 {
		t.Errorf("no extra ports: listeners %v", got)
	}
}

// TestExtraPortsOfImportedRouting: under a provider's own routing an extra
// port goes to the group of that config it names, in every mode, whether or
// not a rule points at the group. A node, a built-in target, one of bowel's
// route ids and a name that is not there open nothing. A name that is one of
// bowel's route ids and a group of the config as well is open under either
// routing, and goes to the group of that name there.
func TestExtraPortsOfImportedRouting(t *testing.T) {
	im := mustParse(t, strings.Replace(issue33, "rules:", "  - {name: Tokyo, type: select, proxies: [JP-01]}\n  - {name: media, type: select, proxies: [JP-02]}\nrules:", 1))
	ports := []ExtraPort{{Port: 7901, Route: "Streaming"}, {Port: 7902, Route: "Japan"}, {Port: 7903, Route: "Tokyo"}, {Port: 7904, Route: "JP-01"}, {Port: 7905, Route: "DIRECT"}, {Port: 7906, Route: "ai"}, {Port: 7907, Route: routes.Default}, {Port: 7908, Route: "gone"}, {Port: 7909, Route: "media"}}
	want := map[int]string{7901: "Streaming", 7902: "Japan", 7903: "Tokyo", 7909: "media"}
	own := map[int]string{7906: "AI 服务", 7907: "默认", 7909: "流媒体"}
	for _, mode := range []string{"rule", "global", "direct"} {
		in := Input{Routes: routes.Template(), Mode: mode, MixedPort: 7899, ProbePort: 7900, TestURL: "x", Options: Options{ExtraPorts: ports}, Imported: im}
		if got := extraListeners(t, in); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s mode: listeners %v, want %v", mode, got, want)
		}
		in.Imported = nil
		if got := extraListeners(t, in); fmt.Sprint(got) != fmt.Sprint(own) {
			t.Errorf("%s mode, Bowel's routing: listeners %v, want %v", mode, got, own)
		}
	}
}

func TestExtraPortsValidate(t *testing.T) {
	for _, bad := range [][]ExtraPort{{{Port: 0, Route: "ai"}}, {{Port: 70000, Route: "ai"}}, {{Port: 7901, Route: ""}}} {
		o := DefaultOptions.Clone()
		o.ExtraPorts = bad
		if err := o.Validate(); err == nil {
			t.Errorf("%v should not pass", bad)
		}
	}
	o := DefaultOptions.Clone()
	o.ExtraPorts = []ExtraPort{{Port: 7901, Route: "ai"}}
	if err := o.Validate(); err != nil {
		t.Error(err)
	}
	c := o.Clone()
	c.ExtraPorts[0].Port = 1
	if o.ExtraPorts[0].Port != 7901 {
		t.Error("the clone shares the list")
	}
	// lan is left out where it is off, so settings saved before it are
	// written as they were.
	for e, want := range map[ExtraPort]string{
		{Port: 7901, Route: "ai"}:            `{"port":7901,"route":"ai"}`,
		{Port: 7901, Route: "ai", Lan: true}: `{"port":7901,"route":"ai","lan":true}`,
	} {
		if b, _ := json.Marshal(e); string(b) != want {
			t.Errorf("%+v: %s", e, b)
		}
	}
}

// TestExtraPortsRealCore: in direct mode, where the mixed port sends
// everything straight out, two extra ports still leave by their own groups;
// and one that another program holds is told as the mixed port's is.
func TestExtraPortsRealCore(t *testing.T) {
	bin := coreBin(t)
	dir, err := os.MkdirTemp("", "moho")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	geo(t, dir)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte(yamlNodes), 0o600)
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer web.Close()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	held := taken.Addr().(*net.TCPAddr).Port

	mixed, ai, media, probe := mustFree(t), mustFree(t), mustFree(t), mustFree(t)
	in := Input{
		Providers: []ProviderRef{{ID: "aaa", Path: filepath.Join(dir, "a.txt")}},
		Routes:    routes.Template(), Mode: "direct", MixedPort: mixed, LogLevel: "info",
		TestURL: "http://x/", ProbePort: probe, Controller: m.ControllerFields(),
		Options: Options{FindProcess: "off", ExtraPorts: []ExtraPort{{Port: ai, Route: "ai"}, {Port: media, Route: "media"}, {Port: held, Route: "dev"}}},
	}
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, m.logs.last(10), cfg)
	}
	defer m.Stop()

	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: status %+v\n%s", what, m.Status(), m.logs.last(30))
			}
		}
	}
	waitFor("the held port is told", func() bool { return strings.Contains(m.Status().Error, strconv.Itoa(held)) })

	get := func(port int) (*http.Response, error) {
		proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
		client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
		return client.Get(web.URL)
	}
	// The controller answers before the core routes anything: until then
	// each of its ports answers 502 itself, with nothing in the log. Wait
	// until a request gets through.
	waitFor("the core routes", func() bool {
		res, err := get(mixed)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 200
	})

	for port, via := range map[int]string{ai: "AI 服务", media: "流媒体", mixed: "DIRECT"} {
		res, err := get(port)
		if err != nil {
			t.Fatalf("port %d: %v\n%s", port, err, m.logs.last(30))
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("port %d: status %d", port, res.StatusCode)
		}
		waitFor(fmt.Sprintf("port %d goes by %s", port, via), func() bool {
			for _, l := range m.logs.all() {
				if strings.Contains(l, strings.TrimPrefix(web.URL, "http://")) && strings.Contains(l, "using "+via) {
					return true
				}
			}
			return false
		})
	}
}
