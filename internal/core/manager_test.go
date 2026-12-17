package core

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/routes"
)

func coreBin(t *testing.T) string {
	if p := os.Getenv("MOHO_CORE"); p != "" {
		return p
	}
	p, _ := filepath.Abs(filepath.Join("..", "..", "resources", runtime.GOOS+"-"+runtime.GOARCH, "bin", BinName))
	if _, err := os.Stat(p); err != nil {
		t.Skip("no mihomo binary; run scripts/fetch-core.sh")
	}
	return p
}

func TestWindowsControllerUsesPipe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "core")
	m, err := newManager("/nonexistent/mihomo", dir, "windows")
	if err != nil {
		t.Fatal(err)
	}
	m.SetExternalController("127.0.0.1:9090", "secret")
	fields := m.ControllerFields()
	pipe, ok := fields["external-controller-pipe"].(string)
	if !ok || pipe == "" {
		t.Fatal("missing Windows controller pipe")
	}
	if !strings.HasPrefix(pipe, `\\.\pipe\bowel-`) {
		t.Fatalf("windows controller pipe = %q", pipe)
	}
	if fields["external-controller"] != "" || fields["secret"] != "" || m.TCPAddr() != "" {
		t.Fatal("Windows controller unexpectedly uses TCP")
	}
	next, err := newManager("/nonexistent/mihomo", dir, "windows")
	if err != nil || next.ControllerFields()["external-controller-pipe"] != pipe {
		t.Fatalf("pipe changed on restart: %v", err)
	}
	cfg, err := BuildConfig(Input{Routes: routes.Template(), Mode: "rule", Controller: fields, Options: Options{ExtController: "127.0.0.1:9090", ExtSecret: "secret"}})
	if err != nil {
		t.Fatal(err)
	}
	text := string(cfg)
	for _, want := range []string{"external-controller-pipe:", `\\.\pipe\bowel-`, "external-controller: 127.0.0.1:9090", "secret: secret"} {
		if !strings.Contains(text, want) {
			t.Fatalf("generated Windows config lacks %q:\n%s", want, text)
		}
	}
}

// geo copies the bundled geo data into dir, as the app does.
func geo(t *testing.T, dir string) {
	src, _ := filepath.Abs(filepath.Join("..", "..", "resources", "geo"))
	for _, f := range []string{"GeoSite.dat", "GeoIP.dat"} {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Skip("no geo data; run scripts/fetch-core.sh")
		}
		_ = os.WriteFile(filepath.Join(dir, f), b, 0o600)
	}
}

// waitNodes waits until the core has read the nodes of these providers. It
// answers /proxies before that, with COMPATIBLE in the groups that take
// their nodes.
func waitNodes(t *testing.T, ctx context.Context, c *mihomo.Client, ids ...string) {
	t.Helper()
	for {
		ps, err := c.ProxyProviders(ctx)
		if err != nil {
			t.Fatalf("waiting for the nodes of %q: %v", ids, err)
		}
		if !slices.ContainsFunc(ids, func(id string) bool { return len(ps[providerName(id)].Proxies) == 0 }) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const yamlNodes = "proxies:\n  - {name: \"东京 01\", type: direct}\n  - {name: \"香港 02\", type: direct}\n"
const linkNodes = "trojan://pw@203.0.113.11:443?sni=example.com#%E9%A6%99%E6%B8%AF%2002\n"

func TestManagerLifecycle(t *testing.T) {
	bin := coreBin(t)
	dir, err := os.MkdirTemp("", "moho")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	geo(t, dir)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte(yamlNodes), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte(linkNodes), 0o600)
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	probe, _ := FreePort()
	in := Input{
		Providers: []ProviderRef{{ID: "aaa", Path: filepath.Join(dir, "a.txt")}, {ID: "bbb", Path: filepath.Join(dir, "b.txt")}},
		Routes:    routes.Template(), Mode: "rule", MixedPort: mustFree(t), LogLevel: "info",
		TestURL: "https://www.gstatic.com/generate_204", ProbePort: probe, Controller: m.ControllerFields(),
	}
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, m.logs.last(10), cfg)
	}
	defer m.Stop()

	c, _ := m.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	waitNodes(t, ctx, c, "aaa", "bbb")
	px, err := c.Proxies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := px["默认"]
	if g.Type != "Selector" || g.Now != "默认·自动" {
		t.Fatalf("默认 = %+v", g)
	}
	// Both providers' 香港 02 are there, told apart by the marker.
	var hk []string
	for _, n := range g.All {
		if strings.HasPrefix(n, "香港 02"+NodeSep) {
			hk = append(hk, n)
		}
	}
	if len(hk) != 2 {
		t.Fatalf("香港 02 nodes = %q in %q", hk, g.All)
	}
	if err := c.Select(ctx, "AI 服务", "东京 01"+NodeSep+"aaa"); err != nil {
		t.Fatal(err)
	}
	if _, ok := px[ProbeGroup]; !ok {
		t.Fatal("no probe group")
	}
	// The 设置 window's DNS buttons; the core answers even without DNS on.
	if err := c.FlushDNS(ctx); err != nil {
		t.Errorf("flush DNS: %v", err)
	}
	if err := c.FlushFakeIP(ctx); err != nil {
		t.Errorf("flush fake-ip: %v", err)
	}

	// Reload with a provider disabled, without restarting.
	pid := m.Status().PID
	in.Providers = in.Providers[:1]
	in.Mode = "global"
	cfg, _ = BuildConfig(in)
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	conf, _ := c.Config(ctx)
	if conf.Mode != "global" || m.Status().PID != pid {
		t.Fatalf("after reload: %+v pid %d → %d", conf, pid, m.Status().PID)
	}
	m.Stop()
	if s := m.Status(); s.State != Stopped {
		t.Fatalf("after stop: %+v", s)
	}
}

// TestDashboardControllerBesideOwn: the dashboards' TCP controller answers
// with its secret while Bowel's own controller (a pipe on Windows, a unix
// socket elsewhere) keeps working (#495).
func TestDashboardControllerBesideOwn(t *testing.T) {
	bin := coreBin(t)
	dir, err := os.MkdirTemp("", "moho") // short enough for a unix socket
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	geo(t, dir)
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.TCPAddr() != "" {
		t.Fatal("own controller fell back to TCP")
	}
	probe, _ := FreePort()
	port, _ := FreePort()
	dash := "127.0.0.1:" + strconv.Itoa(port)
	cfg, err := BuildConfig(Input{Routes: routes.Template(), Mode: "rule", MixedPort: mustFree(t), LogLevel: "info",
		TestURL: "https://www.gstatic.com/generate_204", ProbePort: probe, Controller: m.ControllerFields(),
		Options: Options{ExtController: dash, ExtSecret: "s3cret"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, m.logs.last(10), cfg)
	}
	defer m.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	own, _ := m.Client()
	if _, err := own.Version(ctx); err != nil {
		t.Fatalf("own controller: %v", err)
	}
	if _, err := mihomo.NewTCP(dash, "s3cret").Version(ctx); err != nil {
		t.Fatalf("dashboards' controller: %v", err)
	}
	if _, err := mihomo.NewTCP(dash, "wrong").Version(ctx); err == nil {
		t.Fatal("dashboards' controller answered a wrong secret")
	}
}

func TestBuildConfigWithoutProviders(t *testing.T) {
	out, err := BuildConfig(Input{Routes: routes.Template(), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"MATCH,默认", "GEOSITE,cn,DIRECT", "DOMAIN-SUFFIX,openai.com,AI 服务", "proxy: MOHO-PROBE"} {
		if !strings.Contains(s, want) {
			t.Errorf("config lacks %q", want)
		}
	}
	if strings.Contains(s, "proxy-providers") || strings.Contains(s, "tun:") {
		t.Errorf("unexpected section:\n%s", s)
	}
}

// TestUserRulesGoWithTheirGroup: the user's rules go where their group is
// listed, each to its route's group, a direct route's to DIRECT: one in
// 直连 after AI 服务's, which is listed above it, one in AI 服务 before
// 直连's. A rule for a route that is gone is left out.
func TestUserRulesGoWithTheirGroup(t *testing.T) {
	out, err := BuildConfig(Input{Routes: routes.Template(), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x",
		UserRules: []routes.UserRule{
			{Kind: "suffix", Value: "openai.com", Route: "direct"},
			{Kind: "ip", Value: "1.2.3.0/24", Route: "ai"},
			{Kind: "domain", Value: "x.cn", Route: "default"},
			{Kind: "suffix", Value: "gone.com", Route: "gone"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	mine := strings.Index(s, "- DOMAIN-SUFFIX,openai.com,DIRECT")
	tpl := strings.Index(s, "- DOMAIN-SUFFIX,openai.com,AI 服务")
	ip, cn := strings.Index(s, "- IP-CIDR,1.2.3.0/24,AI 服务"), strings.Index(s, "- GEOSITE,cn,DIRECT")
	if mine < 0 || tpl < 0 || tpl > mine || ip < 0 || cn < 0 || ip > cn {
		t.Errorf("not in the list's order: AI 服务's openai.com %d, 直连's %d; AI 服务's address %d, 直连's GeoSite %d:\n%s", tpl, mine, ip, cn, s)
	}
	for _, want := range []string{"- IP-CIDR,1.2.3.0/24,AI 服务,no-resolve", "- DOMAIN,x.cn,默认"} {
		if !strings.Contains(s, want) {
			t.Errorf("config lacks %q", want)
		}
	}
	if strings.Contains(s, "gone.com") {
		t.Error("a rule for a missing route was kept")
	}
}

// TestRejectRoute: a rule of the route that refuses targets REJECT, in its
// proper place among the rules, and the route has no group of its own.
func TestRejectRoute(t *testing.T) {
	out, err := BuildConfig(Input{Routes: routes.Template(), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x",
		UserRules: []routes.UserRule{
			{Kind: "suffix", Value: "ads.example.com", Route: routes.Reject},
			{Kind: "ip", Value: "1.2.3.0/24", Route: routes.Reject},
			{Kind: "suffix", Value: "example.com", Route: "direct"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"- DOMAIN-SUFFIX,ads.example.com,REJECT", "- IP-CIDR,1.2.3.0/24,REJECT,no-resolve"} {
		if !strings.Contains(s, want) {
			t.Errorf("config lacks %q:\n%s", want, s)
		}
	}
	if i, j := strings.Index(s, "ads.example.com,REJECT"), strings.Index(s, "- DOMAIN-SUFFIX,example.com,DIRECT"); j < 0 || i > j {
		t.Errorf("the more specific rule isn't first (%d, %d)", i, j)
	}
	if strings.Contains(s, "name: 拦截") {
		t.Errorf("the route got a group:\n%s", s)
	}
}

// TestCloseKeepsCoreDown: after Close nothing starts a core, whatever is
// still under way when the app quits.
func TestCloseKeepsCoreDown(t *testing.T) {
	m, err := New("/nonexistent/mihomo", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	if err := m.start(); !errors.Is(err, ErrClosed) {
		t.Errorf("start after Close: %v", err)
	}
}

// TestStrategyGroups: a real core takes the groups of all three strategies:
// a range filters 自动 by exact names, even ones with regex characters, an
// empty range rejects rather than widens, and the backup list keeps its
// order. A group that follows the default route goes by the node that
// route is on.
func TestStrategyGroups(t *testing.T) {
	bin := coreBin(t)
	dir, err := os.MkdirTemp("", "moho")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	geo(t, dir)
	nodes := "proxies:\n  - {name: \"东京 01\", type: direct}\n  - {name: \"香港 (IEPL) 02\", type: direct}\n  - {name: \"美国 03\", type: direct}\n"
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte(nodes), 0o600)
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	probe, _ := FreePort()
	tokyo, hk, us := "东京 01"+NodeSep+"aaa", "香港 (IEPL) 02"+NodeSep+"aaa", "美国 03"+NodeSep+"aaa"
	all := routes.Template()
	for i := range all {
		if all[i].ID == "media" {
			all[i].Policy.Follow = true
		}
	}
	in := Input{
		Providers: []ProviderRef{{ID: "aaa", Path: filepath.Join(dir, "a.txt")}},
		Routes:    all, Mode: "rule", MixedPort: mustFree(t), LogLevel: "info",
		TestURL: "https://www.gstatic.com/generate_204", ProbePort: probe, Controller: m.ControllerFields(),
		Scopes: map[string][]string{"ai": {hk, tokyo}, "dev": {}},
		Orders: map[string][]string{"ai": {us, hk}},
	}
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, m.logs.last(10), cfg)
	}
	c, _ := m.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	waitNodes(t, ctx, c, "aaa")
	px, err := c.Proxies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ai, dev, media, def routes.Route
	for _, r := range all {
		switch r.ID {
		case "ai":
			ai = r
		case "dev":
			dev = r
		case "media":
			media = r
		case routes.Default:
			def = r
		}
	}
	auto := px[routes.Auto(ai)].All
	slices.Sort(auto)
	want := []string{hk, tokyo}
	slices.Sort(want)
	if !slices.Equal(auto, want) {
		t.Errorf("scoped 自动 = %q, want %q", auto, want)
	}
	if got := px[routes.Auto(dev)].All; !slices.Equal(got, []string{"REJECT"}) {
		t.Errorf("empty range = %q", got)
	}
	backup := px[routes.Backup(ai)]
	if backup.Type != "Fallback" || !slices.Equal(backup.All, []string{routes.BackupStep(ai, 0), routes.BackupStep(ai, 1)}) {
		t.Fatalf("backup = %+v", backup)
	}
	for i, n := range []string{us, hk} {
		if got := px[routes.BackupStep(ai, i)].All; !slices.Equal(got, []string{n}) {
			t.Errorf("step %d = %q, want %q", i, got, n)
		}
	}
	// A strategy is only a position of the selector.
	if err := c.Select(ctx, routes.Group(ai), routes.Backup(ai)); err != nil {
		t.Errorf("select the backup group: %v", err)
	}
	if err := c.Select(ctx, routes.Group(ai), us); err != nil {
		t.Errorf("select a node out of range: %v", err)
	}
	if g := px[routes.Group(media)]; !slices.Equal(g.All, []string{routes.Group(def)}) || px[routes.Auto(media)].Name != "" {
		t.Errorf("following group = %+v, auto %+v", g, px[routes.Auto(media)])
	}
	if err := c.Select(ctx, routes.Group(def), tokyo); err != nil {
		t.Fatalf("select a node for the default route: %v", err)
	}
	if px, err = c.Proxies(ctx); err != nil {
		t.Fatal(err)
	}
	name := routes.Group(media)
	for i := 0; i < 8 && px[name].Now != ""; i++ {
		name = px[name].Now
	}
	if name != tokyo {
		t.Errorf("the following group goes by %q, want %q", name, tokyo)
	}
}

func mustFree(t *testing.T) int {
	t.Helper()
	p, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestListenErrorFromCoreLog reads the line of each system, and leaves the
// other listeners and the core's other complaints alone.
func TestListenErrorFromCoreLog(t *testing.T) {
	const prefix = `time="2026-11-10T04:08:08Z" level=error msg="`
	for _, tc := range []struct {
		name, msg, port string
	}{
		{"unix", `Start Mixed(http+socks) server error: listen tcp 127.0.0.1:7899: bind: address already in use`, "7899"},
		{"windows", `Start Mixed(http+socks) server error: listen tcp 127.0.0.1:7899: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.`, "7899"},
		{"reserved on windows", `Start Mixed(http+socks) server error: listen tcp 127.0.0.1:7899: bind: An attempt was made to access a socket in a way forbidden by its access permissions.`, "7899"},
		{"all interfaces", `Start HTTP server error: listen tcp :8080: bind: address already in use`, "8080"},
		{"socks", `Start SOCKS server error: listen tcp [::1]:1080: bind: address already in use`, "1080"},
		{"an extra port", `Listener bowel-port-7901 listen err: listen tcp 127.0.0.1:7901: bind: address already in use`, "7901"},
		{"the probe's is not the user's", `Listener moho-probe listen err: listen tcp 127.0.0.1:7900: bind: address already in use`, ""},
		{"dns is not the proxy", `Start DNS server error: listen udp 127.0.0.1:1053: bind: address already in use`, ""},
		{"not a bind", `Start Mixed(http+socks) server error: too many open files`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manager{status: Status{State: Running}}
			calls := 0
			m.OnListenError = func() { calls++ }
			m.noteListenError(prefix + tc.msg + `"`)
			got := m.Status().Error
			if tc.port == "" {
				if got != "" || calls != 0 {
					t.Fatalf("error %q, %d calls", got, calls)
				}
				return
			}
			if !strings.Contains(got, tc.port) || calls != 1 {
				t.Fatalf("error %q, %d calls", got, calls)
			}
			m.noteListenError(prefix + tc.msg + `"`)
			if calls != 1 {
				t.Errorf("the same line again told %d times", calls)
			}
		})
	}
}

// TestListenErrorOnlyWhileRunning: a stopped core has no port to complain of.
func TestListenErrorOnlyWhileRunning(t *testing.T) {
	m := &Manager{status: Status{State: Stopped}}
	m.setListenErr("port")
	if got := m.Status().Error; got != "" {
		t.Errorf("stopped: %q", got)
	}
}

// TestProxyPortTaken runs the real core with its port taken: it goes on
// running, which must not pass for working, and a reload that gets the port
// clears the error.
func TestProxyPortTaken(t *testing.T) {
	bin := coreBin(t)
	dir := t.TempDir()
	geo(t, dir)
	m, err := New(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	told := make(chan struct{}, 8)
	m.OnListenError = func() { told <- struct{}{} }
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port
	probe, _ := FreePort()
	cfg, err := BuildConfig(Input{
		Routes: routes.Template(), Mode: "rule", MixedPort: port, LogLevel: "info",
		TestURL: "http://x/", ProbePort: probe, Controller: m.ControllerFields(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("start: %v\n%s", err, m.logs.last(10))
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: status %+v\n%s", what, m.Status(), m.logs.last(10))
			}
		}
	}
	want := strconv.Itoa(port)
	waitFor("port taken", func() bool { return strings.Contains(m.Status().Error, want) })
	if s := m.Status(); s.State != Running {
		t.Errorf("state %s, the core is still up", s.State)
	}
	<-told

	taken.Close()
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("reload: %v\n%s", err, m.logs.last(10))
	}
	waitFor("port free", func() bool { return m.Status().Error == "" })
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+want, time.Second)
	if err != nil {
		t.Fatalf("the core should have the port now: %v", err)
	}
	c.Close()
}

// Issue 117: a core that cannot bring the TUN device up says so in one
// line and goes on; the reason is kept until the device comes up, the
// config is loaded again or the core starts anew.
func TestTunErrorFromCoreLog(t *testing.T) {
	m := &Manager{status: Status{State: Running}}
	calls := 0
	m.OnListenError = func() { calls++ }
	m.noteTunError(`time="2026-11-12T01:08:08Z" level=info msg="[TUN] default interface changed by monitor, => WLAN"`)
	if got := m.Status().TunError; got != "" || calls != 0 {
		t.Fatalf("nothing failed: %q, %d calls", got, calls)
	}
	m.noteTunError(`time="2026-11-12T01:08:08Z" level=error msg="Start TUN listening error: configure tun interface: Access is denied."`)
	if got := m.Status().TunError; got != "configure tun interface: Access is denied." || calls != 1 {
		t.Fatalf("as the core prints it: %q, %d calls", got, calls)
	}
	// As streamLogs writes what the controller says of a task's core.
	m.setTunErr("")
	m.noteTunError(`level=error msg="Start TUN listening error: create tun: operation not permitted"`)
	if got := m.Status().TunError; got != "create tun: operation not permitted" {
		t.Fatalf("from the controller: %q", got)
	}
	m.noteTunError(`level=info msg="[TUN] Tun adapter listening at: Meta([198.18.0.1/30],[]), mtu: 9000"`)
	if got := m.Status().TunError; got != "" {
		t.Fatalf("the device came up: %q", got)
	}
	// A core that is not running has no device to speak of.
	m.setTunErr("x")
	m.status = Status{State: Stopped}
	if got := m.Status().TunError; got != "" {
		t.Fatalf("stopped: %q", got)
	}
}

// TestResolvingRules: a rule of addresses set to resolve reaches the core
// without no-resolve, the user's and a built-in's alike (#395).
func TestResolvingRules(t *testing.T) {
	var plan routes.Plan
	plan.SetResolve("cn", "GEOIP,CN,no-resolve", true)
	users := []routes.UserRule{{Kind: "ip", Value: "1.2.3.0/24", Route: "ai", Resolve: true}}
	out, err := BuildConfig(Input{Routes: routes.Build(plan, users), Mode: "rule", MixedPort: 7899, ProbePort: 7900, TestURL: "x", UserRules: users})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"- GEOIP,CN,DIRECT\n", "- IP-CIDR,1.2.3.0/24,AI 服务\n", "- GEOIP,private,DIRECT,no-resolve\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("config lacks %q:\n%s", strings.TrimSpace(want), s)
		}
	}
	if strings.Contains(s, "GEOIP,CN,DIRECT,no-resolve") {
		t.Error("国内网站's GeoIP rule still says no-resolve")
	}
}
