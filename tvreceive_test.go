package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oboo/moho/internal/settings"
)

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 10 * time.Second}
}

func startRecv(t *testing.T, r *linkReceiver) string {
	t.Helper()
	u, err := r.start("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.stop(recvClosed) })
	return u
}

func body(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

// TestReceiverTakesALink: the address's page has the field; a link posted
// is added, cleaned of what's around it, and the receiver stops.
func TestReceiverTakesALink(t *testing.T) {
	var mu sync.Mutex
	var got []string
	r := newLinkReceiver(func(l string) error { mu.Lock(); got = append(got, l); mu.Unlock(); return nil }, nil, time.Minute)
	u := startRecv(t, r)
	if !strings.HasPrefix(u, "http://127.0.0.1:") || !strings.HasSuffix(u, "/"+r.token) || len(r.token) != 8 {
		t.Fatalf("url %q token %q", u, r.token)
	}
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	if page := body(t, res); res.StatusCode != 200 || !strings.Contains(page, `name="link"`) {
		t.Fatalf("%d %s", res.StatusCode, page)
	}
	if res.Header.Get("Content-Security-Policy") == "" || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", res.Header)
	}
	res, err = http.PostForm(u, url.Values{"link": {"  vmess://a \n trojan://b  "}})
	if err != nil {
		t.Fatal(err)
	}
	if page := body(t, res); res.StatusCode != 200 || !strings.Contains(page, "已添加") && !strings.Contains(page, "Added") {
		t.Fatalf("%d %s", res.StatusCode, page)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != "vmess://a\ntrojan://b" {
		t.Fatalf("added %q", got)
	}
	st := r.state()
	if st.Listening || st.End != recvAdded {
		t.Fatalf("after adding: %+v", st)
	}
}

// TestReceiverRefuses: not a link, an error adding, the wrong type; it goes
// on listening after each, saying why.
func TestReceiverRefuses(t *testing.T) {
	r := newLinkReceiver(func(string) error { return errors.New("boom") }, nil, time.Minute)
	u := startRecv(t, r)
	res, _ := http.PostForm(u, url.Values{"link": {"hello there"}})
	if body(t, res); res.StatusCode != 400 {
		t.Errorf("not a link: %d", res.StatusCode)
	}
	res, _ = http.PostForm(u, url.Values{"link": {"ss://x"}})
	if page := body(t, res); res.StatusCode != 422 || !strings.Contains(page, "boom") || !strings.Contains(page, "ss://x") {
		t.Errorf("failed add: %d %s", res.StatusCode, page)
	}
	if st := r.state(); !st.Listening || st.LastErr != "boom" {
		t.Errorf("%+v", st)
	}
	res, _ = http.Post(u, "application/json", strings.NewReader(`{}`))
	if body(t, res); res.StatusCode != 415 {
		t.Errorf("json: %d", res.StatusCode)
	}
	res, _ = http.Post(u, "text/plain", strings.NewReader(strings.Repeat("a", 20<<10)))
	if body(t, res); res.StatusCode != 413 {
		t.Errorf("too long: %d", res.StatusCode)
	}
}

// TestReceiverLocksOnGuesses: requests for other paths stop it after
// maxMisses; the browser's icon is no guess.
func TestReceiverLocksOnGuesses(t *testing.T) {
	r := newLinkReceiver(func(string) error { return nil }, nil, time.Minute)
	r.maxMisses = 3
	u := startRecv(t, r)
	base := strings.TrimSuffix(u, r.token)
	for range 5 {
		res, _ := http.Get(base + "favicon.ico")
		body(t, res)
	}
	if !r.state().Listening {
		t.Fatal("the icon locked it")
	}
	for i := range 3 {
		res, err := http.Get(base + "guess" + string(rune('a'+i)))
		if err != nil {
			break
		}
		if body(t, res); res.StatusCode != 404 {
			t.Errorf("guess: %d", res.StatusCode)
		}
	}
	waitFor(t, func() bool { return !r.state().Listening })
	if st := r.state(); st.End != recvLocked {
		t.Fatalf("%+v", st)
	}
	if _, err := http.Get(u); err == nil {
		t.Error("still answering once locked")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200 && !ok(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !ok() {
		t.Fatal("timed out")
	}
}

// TestReceiverTimesOut: with nothing sent, it stops after its timeout; a
// panel's is counted from the last request.
func TestReceiverTimesOut(t *testing.T) {
	r := newLinkReceiver(func(string) error { return nil }, nil, 150*time.Millisecond)
	startRecv(t, r)
	waitFor(t, func() bool { return !r.state().Listening })
	if r.state().End != recvTimeout {
		t.Fatalf("%+v", r.state())
	}

	p := &fakePanel{}
	r = newLinkReceiver(nil, p, 300*time.Millisecond)
	u := startRecv(t, r)
	for range 4 {
		time.Sleep(150 * time.Millisecond)
		res, err := http.Get(u)
		if err != nil {
			t.Fatal("stopped while used:", err)
		}
		body(t, res)
	}
	waitFor(t, func() bool { return !r.state().Listening })
}

type fakePanel struct {
	mu   sync.Mutex
	got  []url.Values
	open string
}

func (f *fakePanel) title() string { return "Panel <t>" }
func (f *fakePanel) body(open string) string {
	f.mu.Lock()
	f.open = open
	f.mu.Unlock()
	return `<form id="x"></form>`
}
func (f *fakePanel) submit(v url.Values) (string, bool) {
	f.mu.Lock()
	f.got = append(f.got, v)
	f.mu.Unlock()
	return "done " + v.Get("do"), v.Get("do") == "bad"
}

// TestReceiverPanel: a panel's form is posted, done, and the browser sent
// back to the page at its section, which says how it went once.
func TestReceiverPanel(t *testing.T) {
	p := &fakePanel{}
	r := newLinkReceiver(nil, p, time.Minute)
	u := startRecv(t, r)
	c := noRedirect()
	res, err := c.PostForm(u, url.Values{"do": {"save"}, "at": {"core"}})
	if err != nil {
		t.Fatal(err)
	}
	body(t, res)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/"+r.token+"#core" {
		t.Fatalf("%d %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = c.Get(u)
	page := body(t, res)
	if !strings.Contains(page, "done save") || !strings.Contains(page, "Panel &lt;t&gt;") || !strings.Contains(page, `<form id="x">`) || p.open != "core" {
		t.Fatalf("%s (open %q)", page, p.open)
	}
	res, _ = c.Get(u)
	if page := body(t, res); strings.Contains(page, "done save") {
		t.Error("the note shows twice")
	}
	res, _ = c.PostForm(u, url.Values{"do": {"bad"}, "at": {"../x"}})
	body(t, res)
	if res.Header.Get("Location") != "/"+r.token {
		t.Errorf("bad anchor kept: %q", res.Header.Get("Location"))
	}
	if st := r.state(); !st.Listening || st.LastErr != "done bad" {
		t.Errorf("%+v", st)
	}
	res, _ = c.Post(u, "text/plain", strings.NewReader("x"))
	if body(t, res); res.StatusCode != 415 {
		t.Errorf("text to a panel: %d", res.StatusCode)
	}
}

func TestCleanLink(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.example/sub?x=1": "https://a.example/sub?x=1",
		" vmess://a\r\n\nss://b ":   "vmess://a\nss://b",
		"hello":                     "",
		"":                          "",
		"https://a b":               "",
	} {
		got, ok := cleanLink(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}

func TestPickLAN(t *testing.T) {
	ips := func(s ...string) []net.IP {
		var out []net.IP
		for _, x := range s {
			out = append(out, net.ParseIP(x))
		}
		return out
	}
	for want, in := range map[string][]net.IP{
		"192.168.1.5": ips("127.0.0.1", "198.18.0.1", "100.100.1.2", "fe80::1", "8.8.4.4", "192.168.1.5"),
		"8.8.4.4":     ips("169.254.3.3", "8.8.4.4"),
		"":            ips("198.19.0.1", "127.0.0.1"),
	} {
		if got := pickLAN(in); got != want {
			t.Errorf("%v: %q", in, got)
		}
	}
}

// TestPhonePanel: the settings page's forms do what the app's own
// controls do. It starts the core, as the rules need a routing.
func TestPhonePanel(t *testing.T) {
	a, _ := routingApp(t, nil)
	pp := newPhonePanel(a)
	page := pp.body("")
	for _, s := range []string{`name="do" value="link"`, `value="rules"`, `value="set"`, `value="accent"`, `name="f.logLevel"`, `name="f.sniffSkip"`} {
		if !strings.Contains(page, s) {
			t.Errorf("no %s", s)
		}
	}
	if msg, bad := pp.submit(url.Values{"do": {"accent"}, "accent": {"12ab3c"}}); bad || a.settings.Get().Accent != "#12AB3C" {
		t.Errorf("accent: %s %v %q", msg, bad, a.settings.Get().Accent)
	}
	if _, bad := pp.submit(url.Values{"do": {"accent"}, "accent": {"red"}}); !bad {
		t.Error("red taken as a color")
	}
	pp.submit(url.Values{"do": {"accent"}, "accent": {""}})
	if a.settings.Get().Accent != settings.Defaults.Accent {
		t.Errorf("accent back: %q", a.settings.Get().Accent)
	}

	// The core's basics: only what changed is saved.
	form := url.Values{"do": {"core"}, "sec": {"0"}}
	m := phoneSettingsMap(a.settings.Get())
	for _, f := range phoneFieldSections()[0].fields {
		form.Set("f."+f.key, f.shown(m[f.key]))
	}
	if msg, bad := pp.submit(form); bad || !strings.Contains(msg, "没有改动") && !strings.Contains(msg, "Nothing") {
		t.Errorf("unchanged: %s", msg)
	}
	form.Set("f.logLevel", "debug")
	form.Set("f.keepAliveInterval", "45")
	form.Set("f.ipv6", "auto")
	form.Del("f.tcpConcurrent")
	was := a.settings.Get()
	if msg, bad := pp.submit(form); bad {
		t.Fatal(msg)
	}
	s := a.settings.Get()
	if s.LogLevel != "debug" || s.KeepAliveInterval != 45 || s.IPv6 != "auto" || s.TCPConcurrent || s.TestURL != was.TestURL || s.Fingerprint != was.Fingerprint {
		t.Errorf("saved %+v", s)
	}
	form.Set("f.keepAliveInterval", "soon")
	if _, bad := pp.submit(form); !bad {
		t.Error("a word taken as a number")
	}

	// A rule into a group's 我添加的.
	target := ""
	for _, r := range a.routes() {
		for _, sv := range r.Services {
			if sv.Mine && target == "" {
				target = r.ID + "\t"
			}
		}
	}
	if target == "" {
		t.Fatal("no group has 我添加的")
	}
	if msg, bad := pp.submit(url.Values{"do": {"rules"}, "target": {target}, "kind": {""}, "rules": {"phone-a.example\n\n10.9.0.0/16"}}); bad {
		t.Fatal(msg)
	}
	n := 0
	for _, r := range a.settings.Get().Rules {
		if r.Value == "phone-a.example" || r.Value == "10.9.0.0/16" {
			n++
			if r.Route+"\t" != target {
				t.Errorf("rule in %q", r.Route)
			}
		}
	}
	if n != 2 {
		t.Errorf("%d rules added: %+v", n, a.settings.Get().Rules)
	}
	if _, bad := pp.submit(url.Values{"do": {"rules"}, "target": {""}, "rules": {"x.example"}}); !bad {
		t.Error("a rule added nowhere")
	}
	if _, bad := pp.submit(url.Values{"do": {"nope"}}); !bad {
		t.Error("an unknown form done")
	}
}

// TestPhonePanelAndroid: Android's sections, Tailscale and 不走 Bowel 的 App,
// as the Flutter app's page had them. A page on the LAN posts them, so
// every field is bounded and checked, and the auth key never goes back to
// the page.
func TestPhonePanelAndroid(t *testing.T) {
	recvAndroid, canTailnet = true, true
	t.Cleanup(func() { recvAndroid, canTailnet = onAndroid, onAndroid })
	a, _ := routingApp(t, nil)
	pp := newPhonePanel(a)
	page := pp.body("")
	for _, s := range []string{`name="do" value="tailnet"`, `name="do" value="apps"`, `name="authKey"`, `name="controlUrl"`, `id="tail"`, `id="apps"`} {
		if !strings.Contains(page, s) {
			t.Errorf("no %s", s)
		}
	}

	// The apps: any separators, each once; every word a package.
	if msg, bad := pp.submit(url.Values{"do": {"apps"}, "apps": {"com.tencent.mm\ncom.a.b, com.tencent.mm、org.x_y.z"}}); bad {
		t.Fatal(msg)
	}
	if got := a.settings.Get().VPNExcluded; strings.Join(got, " ") != "com.tencent.mm com.a.b org.x_y.z" {
		t.Errorf("excluded %q", got)
	}
	if !strings.Contains(pp.body("apps"), "com.a.b\ncom.tencent.mm\norg.x_y.z</textarea>") {
		t.Error("the page doesn't show the list one a line")
	}
	many := make([]string, recvAppsMax+1)
	for i := range many {
		many[i] = "com.example.app" + strconv.Itoa(i)
	}
	for _, bad := range []string{
		"com.a.b\nnot a package",
		"com.a.b <script>alert(1)</script>",
		"com." + strings.Repeat("a", recvPackageMax),
		strings.Join(many, "\n"),
	} {
		if msg, ok := pp.submit(url.Values{"do": {"apps"}, "apps": {bad}}); !ok {
			t.Errorf("%.40q taken: %s", bad, msg)
		}
	}
	if got := a.settings.Get().VPNExcluded; len(got) != 3 {
		t.Errorf("a refused list changed it: %q", got)
	}
	if msg, bad := pp.submit(url.Values{"do": {"apps"}, "apps": {"  \n"}}); bad || len(a.settings.Get().VPNExcluded) != 0 {
		t.Errorf("emptied: %s %q", msg, a.settings.Get().VPNExcluded)
	}

	// Tailscale: a self-hosted server, a key the page never shows again.
	// The switch stays off: on, the core would start the node
	// (TestRecvTailnet has the switch).
	tail := func(kv ...string) url.Values {
		s := a.settings.Get().Tailnet
		v := url.Values{"do": {"tailnet"}, "hostname": {s.Hostname}, "controlUrl": {s.ControlURL}, "domain": {s.Domain}}
		if s.On {
			v.Set("on", "1")
			v.Set("wasOn", "1")
		}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	if msg, bad := pp.submit(tail("hostname", "living-room", "controlUrl", "https://hs.example.com", "domain", "tail.example.com", "authKey", "hskey-auth-secret1")); bad {
		t.Fatal(msg)
	}
	tn := a.settings.Get().Tailnet
	if tn.On || tn.Hostname != "living-room" || tn.ControlURL != "https://hs.example.com" || tn.Domain != "tail.example.com" || tn.AuthKey != "hskey-auth-secret1" || tn.StateID == "" {
		t.Fatalf("saved %+v", tn)
	}
	if page := pp.body("tail"); strings.Contains(page, "hskey-auth-secret1") || !strings.Contains(page, `name="clearKey"`) {
		t.Error("the page shows the key, or can't clear it")
	}
	// An empty key keeps the one set; a page that showed the switch on
	// (stale) doesn't turn it on.
	if msg, bad := pp.submit(tail("on", "1", "wasOn", "1", "hostname", "den")); bad {
		t.Fatal(msg)
	}
	if tn = a.settings.Get().Tailnet; tn.AuthKey != "hskey-auth-secret1" || tn.On || tn.Hostname != "den" {
		t.Errorf("after a save without a key: %+v", tn)
	}
	for name, form := range map[string]url.Values{
		"ftp control":        tail("controlUrl", "ftp://hs.example.com"),
		"a control too long": tail("controlUrl", "https://hs.example.com/"+strings.Repeat("a", recvURLMax)),
		"spaced name":        tail("hostname", "my tv"),
		"long name":          tail("hostname", strings.Repeat("a", recvHostMax+1)),
		"control char":       tail("authKey", "hskey\x00auth"),
		"spaced key":         tail("authKey", "hskey auth"),
		"long key":           tail("authKey", strings.Repeat("k", recvKeyMax+1)),
		"domain above":       tail("domain", "example.com"),
		"long domain":        tail("domain", strings.Repeat("a.", recvDomainMax/2+1)+"com"),
	} {
		if msg, bad := pp.submit(form); !bad {
			t.Errorf("%s taken: %s", name, msg)
		}
	}
	if !reflect.DeepEqual(a.settings.Get().Tailnet, tn) {
		t.Errorf("a refused form changed it: %+v", a.settings.Get().Tailnet)
	}
	// Another control server logs out: the key and the node's state go.
	if msg, bad := pp.submit(tail("controlUrl", "https://other.example.net", "domain", "")); bad {
		t.Fatal(msg)
	}
	if moved := a.settings.Get().Tailnet; moved.AuthKey != "" || moved.StateID == tn.StateID {
		t.Errorf("moved without logging out: %+v", moved)
	}
	if msg, bad := pp.submit(tail("authKey", "hskey-auth-2")); bad {
		t.Fatal(msg)
	}
	if msg, bad := pp.submit(tail("clearKey", "1")); bad || a.settings.Get().Tailnet.AuthKey != "" {
		t.Errorf("cleared: %s %+v", msg, a.settings.Get().Tailnet)
	}

	// 接受子网路由: the switch as the person left it, the networks one a
	// line or comma, kept as network addresses; a bad one keeps the list.
	if page := pp.body("tail"); !strings.Contains(page, `name="acceptRoutes"`) || !strings.Contains(page, `name="subnets"`) {
		t.Error("no subnet routes on the page")
	}
	if msg, bad := pp.submit(tail("acceptRoutes", "1", "subnets", "192.168.50.7/24\r\n10.20.0.0/16, ")); bad {
		t.Fatal(msg)
	}
	if tn = a.settings.Get().Tailnet; !tn.AcceptRoutes || strings.Join(tn.Subnets, " ") != "192.168.50.0/24 10.20.0.0/16" {
		t.Errorf("subnets saved as %+v", tn)
	}
	if !strings.Contains(pp.body("tail"), "192.168.50.0/24\n10.20.0.0/16</textarea>") || !strings.Contains(pp.body("tail"), `name="wasAcceptRoutes" value="1"`) {
		t.Error("the page doesn't show the subnets one a line, or the switch on")
	}
	for _, bad := range []string{"0.0.0.0/0", "100.64.0.0/10", "fd00::/64", "nas.lan", "192.168.50.0/24 " + strings.Repeat("1", recvSubnetMax+1), "10.0.0.0/8\x00"} {
		if msg, ok := pp.submit(tail("acceptRoutes", "1", "wasAcceptRoutes", "1", "subnets", bad)); !ok {
			t.Errorf("%q taken: %s", bad, msg)
		}
	}
	if got := a.settings.Get().Tailnet.Subnets; len(got) != 2 {
		t.Errorf("a refused list changed it: %q", got)
	}
	// Unticked on a page that showed it on: off, the list kept.
	if msg, bad := pp.submit(tail("wasAcceptRoutes", "1", "subnets", "192.168.50.0/24\n10.20.0.0/16")); bad || a.settings.Get().Tailnet.AcceptRoutes || len(a.settings.Get().Tailnet.Subnets) != 2 {
		t.Errorf("turned off: %s %+v", msg, a.settings.Get().Tailnet)
	}

	// Elsewhere the sections and their forms are not there.
	recvAndroid = false
	if page := pp.body(""); strings.Contains(page, `value="tailnet"`) || strings.Contains(page, `value="apps"`) {
		t.Error("the sections show off Android")
	}
	if _, bad := pp.submit(url.Values{"do": {"apps"}, "apps": {"com.a.b"}}); !bad {
		t.Error("the apps form done off Android")
	}
}

// The Tailscale form's switch changes only when the person changed it on
// the page, and its key only when one is written or 清除 is checked.
func TestRecvTailnet(t *testing.T) {
	on := settings.Tailnet{On: true, AuthKey: "tskey-old", Hostname: "tv"}
	for _, tc := range []struct {
		form   url.Values
		was    settings.Tailnet
		on     bool
		key    string
		reason string
	}{
		{url.Values{"on": {"1"}}, settings.Tailnet{}, true, "", "turned on"},
		{url.Values{"wasOn": {"1"}}, on, false, "tskey-old", "turned off"},
		{url.Values{"on": {"1"}, "wasOn": {"1"}}, settings.Tailnet{}, false, "", "a stale page showed it on"},
		{url.Values{}, on, true, "tskey-old", "a stale page showed it off"},
		{url.Values{"on": {"1"}, "wasOn": {"1"}, "clearKey": {"1"}}, on, true, "", "key cleared"},
	} {
		got := recvTailnet(tc.form, tc.was, "h", "", "", "")
		if got.On != tc.on || got.AuthKey != tc.key || got.Hostname != "h" {
			t.Errorf("%s: %+v", tc.reason, got)
		}
	}
	if got := recvTailnet(url.Values{"clearKey": {"1"}}, on, "", "", "", "tskey-new"); got.AuthKey != "tskey-new" {
		t.Errorf("a key written loses to 清除: %+v", got)
	}
}

// A bowel://add-pack link sent to the TV is refused with a reason and adds
// nothing; a bad bowel:// link says what's wrong with it.
func TestRecvAddLinkPack(t *testing.T) {
	a := &App{}
	for _, src := range []string{"https%3A%2F%2Fpacks.example.com%2Fp.yaml", "https%3A%2F%2Fbowel.dev%2Fpacks%2Ffiles%2Fnotion-1.0.0.yaml"} {
		err := a.recvAddLink("bowel://add-pack?url=" + src)
		if err == nil || !strings.Contains(err.Error(), "电视") {
			t.Errorf("pack link %s on the TV: %v; want it refused", src, err)
		}
	}
	err := a.recvAddLink("bowel://add-provider?url=http%3A%2F%2Fsub.example.com%2Fs")
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("an http subscription in a bowel link: %v; want it refused", err)
	}
}
