package core

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/routes"
)

const quicPrefix = "AND,((NETWORK,UDP),(DST-PORT,443)"

// quicPlan is the template with these groups refusing their QUIC.
func quicPlan(ids ...string) routes.Plan {
	var p routes.Plan
	for _, id := range ids {
		p.ChangePolicy(id, func(q *routes.Policy) { q.BlockQUIC = true })
	}
	return p
}

// quicUsers are rules of every kind a user can put in the AI group, and
// one in the streaming group.
func quicUsers() []routes.UserRule {
	return []routes.UserRule{
		{Kind: routes.KindApp, Value: "ChatGPT.exe", Route: "ai"},
		{Kind: routes.KindApp, Value: "Foo (x86).exe", Route: "ai"},
		{Kind: routes.KindIP, Value: "203.0.113.0/24", Route: "ai"},
		{Kind: routes.KindIP, Value: "198.51.100.0/24", Route: "ai", Resolve: true},
		{Kind: routes.KindIP, Value: "2001:db8::/32", Route: "ai"},
		{Kind: routes.KindKeyword, Value: "a(b", Route: "ai"},
		{Kind: routes.KindDomain, Value: "chat.example", Route: "ai"},
		{Kind: routes.KindGeo, Value: "openai", Route: "ai"},
		{Kind: routes.KindGeoIP, Value: "JP", Route: "ai"},
		{Kind: routes.KindPort, Value: "udp:3478-3481", Route: "ai"},
		{Kind: routes.KindPort, Value: "tcp:22", Route: "ai"},
		{Kind: routes.KindPort, Value: "6881-6889", Route: "ai"},
		{Kind: routes.KindSuffix, Value: "tv.example", Route: "media"},
	}
}

// TestQUICBlockBeforeEachRule: with the option on, each of the group's
// rules is preceded by the line that refuses its UDP 443, in rule mode;
// no other group's is. A rule of TCP alone has none: it can't be QUIC.
func TestQUICBlockBeforeEachRule(t *testing.T) {
	users := quicUsers()
	_, rules, _ := lockConfig(t, Input{Routes: routes.Build(quicPlan("ai"), users), UserRules: users, Mode: "rule"})
	n := 0
	for i, line := range rules {
		if strings.HasPrefix(line, quicPrefix) || strings.HasPrefix(line, holdPrefix) {
			continue
		}
		rule, target := lineParts(line)
		prev := ""
		if i > 0 {
			prev = rules[i-1]
		}
		want, ok := quicBlock(rule)
		switch {
		case target == "AI 服务" && ok:
			n++
			if prev != want {
				t.Errorf("%s is preceded by %q, not %q", line, prev, want)
			}
		case target == "AI 服务":
			if strings.HasPrefix(prev, quicPrefix) {
				t.Errorf("%s, which can't be QUIC, is preceded by %s", line, prev)
			}
		case strings.HasPrefix(prev, quicPrefix):
			t.Errorf("%s, of another group, is preceded by %s", line, prev)
		}
	}
	if n < 10 {
		t.Errorf("%d rules of the group are refused their QUIC:\n%s", n, strings.Join(rules, "\n"))
	}
	for _, want := range []string{
		"AND,((NETWORK,UDP),(DST-PORT,443),(PROCESS-NAME,ChatGPT.exe)),REJECT",
		`AND,((NETWORK,UDP),(DST-PORT,443),(PROCESS-NAME-REGEX,^Foo\x20\x28x86\x29\x2eexe$)),REJECT`,
		"AND,((NETWORK,UDP),(DST-PORT,443),(IP-CIDR,203.0.113.0/24,no-resolve)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(IP-CIDR,198.51.100.0/24)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(DST-PORT,3478-3481)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(DST-PORT,6881-6889)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(DOMAIN-SUFFIX,openai.com)),REJECT",
	} {
		if !has(rules, want) {
			t.Errorf("no %s in\n%s", want, strings.Join(rules, "\n"))
		}
	}
	if slices.ContainsFunc(rules, func(r string) bool { return strings.Contains(r, "DST-PORT,22") && strings.HasPrefix(r, quicPrefix) }) {
		t.Error("the TCP port rule got a QUIC line")
	}
	if has(rules, quicLine) {
		t.Error("the default route's QUIC is refused without its option")
	}
}

// TestQUICBlockOff: settings from before the option, and a group without
// it, give the rules as they were.
func TestQUICBlockOff(t *testing.T) {
	users := quicUsers()
	_, rules, _ := lockConfig(t, Input{Routes: routes.Build(routes.Plan{}, users), UserRules: users, Mode: "rule"})
	for _, r := range rules {
		if strings.HasPrefix(r, quicPrefix) {
			t.Errorf("a QUIC line without the option: %s", r)
		}
	}
}

// TestQUICBlockWithLock: the option's line goes before the rule, the
// exit lock's hold after it, both kept.
func TestQUICBlockWithLock(t *testing.T) {
	users := quicUsers()
	p := quicPlan("ai")
	p.SetLocked("ai", true)
	for _, mode := range []string{"rule", "global", "direct"} {
		_, rules, _ := lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: mode})
		i := slices.Index(rules, "PROCESS-NAME,ChatGPT.exe,AI 服务")
		if i < 1 || i+1 == len(rules) {
			t.Fatalf("%s: no app rule in\n%s", mode, strings.Join(rules, "\n"))
		}
		if got := rules[i-1 : i+2]; !slices.Equal(got, []string{
			"AND,((NETWORK,UDP),(DST-PORT,443),(PROCESS-NAME,ChatGPT.exe)),REJECT",
			"PROCESS-NAME,ChatGPT.exe,AI 服务",
			"AND,((NETWORK,UDP),(PROCESS-NAME,ChatGPT.exe)),REJECT",
		}) {
			t.Errorf("%s: %q", mode, got)
		}
	}
	// With takeover off the locked group is refused outright: nothing to
	// fall back to TCP by.
	_, rules, _ := lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: "rule", Guard: true})
	for _, r := range rules {
		if strings.HasPrefix(r, quicPrefix) {
			t.Errorf("a QUIC line with takeover off: %s", r)
		}
	}
}

// TestQUICBlockDefaultRoute: the default route's QUIC is refused right
// before MATCH, with its own rules wrapped as any group's; not while it
// goes direct, and not while a lock sends what isn't locked as the mode
// says.
func TestQUICBlockDefaultRoute(t *testing.T) {
	users := []routes.UserRule{{Kind: routes.KindSuffix, Value: "wiki.example", Route: routes.Default}}
	p := quicPlan(routes.Default)
	_, rules, _ := lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: "rule"})
	if n := len(rules); n < 2 || rules[n-1] != "MATCH,默认" || rules[n-2] != quicLine {
		t.Errorf("the line before MATCH: %v", rules[max(0, len(rules)-3):])
	}
	if !has(rules, "AND,((NETWORK,UDP),(DST-PORT,443),(DOMAIN-SUFFIX,wiki.example)),REJECT") {
		t.Errorf("the default route's own rule isn't wrapped:\n%s", strings.Join(rules, "\n"))
	}
	if slices.ContainsFunc(rules, func(r string) bool {
		return strings.HasPrefix(r, quicPrefix) && strings.Contains(r, "openai.com")
	}) {
		t.Error("another group's QUIC is refused")
	}

	p.ChangePolicy(routes.Default, func(q *routes.Policy) { q.Direct = true })
	_, rules, _ = lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: "rule"})
	if slices.ContainsFunc(rules, func(r string) bool { return strings.HasPrefix(r, quicPrefix) }) {
		t.Errorf("a QUIC line while the default route goes direct:\n%s", strings.Join(rules, "\n"))
	}

	p = quicPlan(routes.Default)
	p.SetLocked("ai", true)
	_, rules, _ = lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: "global"})
	if has(rules, quicLine) || rules[len(rules)-1] != "MATCH,GLOBAL" {
		t.Errorf("global mode with a lock: %v", rules[max(0, len(rules)-3):])
	}
}

// TestQUICBlockNeedsANode: the option does nothing where the group goes
// without a node: going direct, following a default route that goes
// direct, 直连 and 拦截. Following one that goes by a node, it holds.
func TestQUICBlockNeedsANode(t *testing.T) {
	users := []routes.UserRule{
		{Kind: routes.KindSuffix, Value: "ai.example", Route: "ai"},
		{Kind: routes.KindSuffix, Value: "cn.example", Route: "direct"},
		{Kind: routes.KindSuffix, Value: "ads.example", Route: routes.Reject},
	}
	none := func(name string, p routes.Plan) {
		t.Helper()
		_, rules, _ := lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: "rule"})
		for _, r := range rules {
			if strings.HasPrefix(r, quicPrefix) {
				t.Errorf("%s: %s", name, r)
			}
		}
	}
	p := quicPlan("ai", "direct", routes.Reject)
	p.ChangePolicy("ai", func(q *routes.Policy) { q.Direct = true })
	none("direct by choice, 直连 and 拦截", p)

	p = quicPlan("ai")
	p.ChangePolicy("ai", func(q *routes.Policy) { q.Follow = true })
	p.ChangePolicy(routes.Default, func(q *routes.Policy) { q.Direct = true })
	none("following a default route that goes direct", p)

	p.ChangePolicy(routes.Default, func(q *routes.Policy) { q.Direct = false })
	_, rules, _ := lockConfig(t, Input{Routes: routes.Build(p, users), UserRules: users, Mode: "rule"})
	if !has(rules, "AND,((NETWORK,UDP),(DST-PORT,443),(DOMAIN-SUFFIX,ai.example)),REJECT") {
		t.Errorf("following a default route that goes by a node:\n%s", strings.Join(rules, "\n"))
	}
}

// TestQUICBlockDevices: a gateway device given a group that refuses its
// QUIC is one of its members, and its UDP 443 is refused before its own
// line; repeated for it, a locked group's rule keeps its QUIC line too.
func TestQUICBlockDevices(t *testing.T) {
	in := deviceInput()
	p := quicPlan("media", "dev")
	p.SetLocked("dev", true)
	in.Routes = routes.Build(p, in.UserRules)
	_, rules, _ := lockConfig(t, in)
	at := func(line string) int {
		t.Helper()
		i := slices.Index(rules, line)
		if i < 0 {
			t.Fatalf("no %q in\n%s", line, strings.Join(rules, "\n"))
		}
		return i
	}
	if tv := at("SRC-IP-CIDR,192.168.1.50/32,流媒体"); rules[tv-1] != "AND,((NETWORK,UDP),(DST-PORT,443),(SRC-IP-CIDR,192.168.1.50/32)),REJECT" {
		t.Errorf("before the TV's line: %s", rules[tv-1])
	}
	if cam := at("SRC-IP-CIDR,192.168.1.60/32,DIRECT"); strings.HasPrefix(rules[cam-1], quicPrefix) {
		t.Errorf("a device that goes direct: %s", rules[cam-1])
	}
	cp := at("AND,((SRC-IP-CIDR,192.168.1.60/32),(DOMAIN-SUFFIX,npmjs.org)),开发")
	if rules[cp-1] != "AND,((SRC-IP-CIDR,192.168.1.60/32),(NETWORK,UDP),(DST-PORT,443),(DOMAIN-SUFFIX,npmjs.org)),REJECT" {
		t.Errorf("before the locked group's copy: %s", rules[cp-1])
	}
}

// The real core takes every line the option can write: for each kind of
// rule a group holds, a rule set's, a device's, and the default route's.
func TestQUICBlockAccepted(t *testing.T) {
	bin, geo := bundledMihomo(t)
	dir := coreDir(t, geo)
	users := append(quicUsers(),
		routes.UserRule{Kind: routes.KindApp, Value: "Safari.app", Route: "ai"},
		routes.UserRule{Kind: routes.KindSuffix, Value: "wiki.example", Route: routes.Default})
	p := quicPlan("ai", "media", routes.Default)
	p.SetLocked("media", true)
	id := p.AddRuleSet(users, "ai", "list", "https://x.example/a.yaml")
	set := filepath.Join(dir, "set.yaml")
	if err := os.WriteFile(set, []byte("payload:\n  - DOMAIN-SUFFIX,set.bowel-test.dev\n  - IP-CIDR,192.0.2.0/24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := devInput("rule", devnet.Overlay{})
	in.Routes, in.UserRules = routes.Build(p, users), users
	in.RuleSets = []RuleSetRef{{ID: id, Path: set, Behavior: "classical"}}
	in.Devices = []DeviceRoute{{IP: "192.168.1.50", Route: "ai"}, {IP: "192.168.1.60"}}
	b, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"AND,((NETWORK,UDP),(DST-PORT,443),(RULE-SET," + routes.RuleSetProvider(id) + ",no-resolve)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(GEOSITE,openai)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(GEOIP,JP,no-resolve)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(DOMAIN-REGEX,a\\x28b)),REJECT",
		"AND,((NETWORK,UDP),(DST-PORT,443),(IP-CIDR,2001:db8::/32,no-resolve)),REJECT",
		quicLine,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "-t", "-d", dir, "-f", path).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s\n%s", err, out, b)
	}
}

// Through the real core, with a node that carries TCP and UDP: the AI
// group's UDP 443 goes by the node until the group refuses its QUIC, and
// is refused then, while its TCP still goes by the node and its UDP to
// another port too. Another group's UDP 443, by the same node, still gets
// through. The node takes every datagram to one echo, whatever port it was
// for, so that nothing here listens on 443.
func TestQUICBlockRuns(t *testing.T) {
	bin, geo := bundledMihomo(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer web.Close()
	echo := udpEcho(t)
	node, datagrams := socksNode(t, echo)
	users := []routes.UserRule{
		{Kind: routes.KindIP, Value: "127.0.0.1/32", Route: "ai"},
		{Kind: routes.KindIP, Value: "192.0.2.1/32", Route: "ai"},
		{Kind: routes.KindIP, Value: "192.0.2.2/32", Route: "media"},
	}
	aiQUIC := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	aiOther := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 8443}
	mediaQUIC := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 2), Port: 443}
	for _, block := range []bool{false, true} {
		t.Run(fmt.Sprintf("blockQuic=%v", block), func(t *testing.T) {
			var p routes.Plan
			p.ChangePolicy("ai", func(q *routes.Policy) { q.BlockQUIC = block })
			dir := coreDir(t, geo)
			nodes := fmt.Sprintf("proxies:\n  - {name: hop, type: socks5, server: 127.0.0.1, port: %d, udp: true}\n", node)
			if err := os.WriteFile(filepath.Join(dir, "nodes.yaml"), []byte(nodes), 0o600); err != nil {
				t.Fatal(err)
			}
			in := devInput("rule", devnet.Overlay{})
			in.Routes, in.UserRules = routes.Build(p, users), users
			in.FindProcess, in.TestURL = "off", web.URL+"/"
			in.Providers = []ProviderRef{{ID: "a", Path: "nodes.yaml"}}
			port, log := runCore(t, bin, dir, in)

			proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
			client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
			answered := false
			for i := 0; i < 40 && !answered; i++ {
				if res, err := client.Get(web.URL + "/"); err == nil {
					body, _ := io.ReadAll(res.Body)
					res.Body.Close()
					answered = string(body) == "ok"
				}
				if !answered {
					time.Sleep(200 * time.Millisecond)
				}
			}
			if !answered {
				t.Fatalf("TCP by the node wasn't answered:\n%s", log.String())
			}
			send := func(to *net.UDPAddr, msg string) string {
				got := ""
				for i := 0; i < 3 && got == ""; i++ {
					got = udpThrough(t, port, to, msg, time.Second)
				}
				return got
			}
			before := datagrams(aiQUIC.String())
			got := send(aiQUIC, "quic")
			switch {
			case block && (got != "" || datagrams(aiQUIC.String()) != before):
				t.Errorf("the group's UDP 443 got out: %q\n%s", got, log.String())
			case !block && got != "quic":
				t.Errorf("without the option the group's UDP 443 didn't go by the node: %q\n%s", got, log.String())
			}
			if got := send(aiOther, "other"); got != "other" {
				t.Errorf("the group's UDP to another port didn't go by the node: %q\n%s", got, log.String())
			}
			if got := send(mediaQUIC, "media"); got != "media" || datagrams(mediaQUIC.String()) == 0 {
				t.Errorf("another group's UDP 443 didn't go by the node: %q\n%s", got, log.String())
			}
		})
	}
}

// socksNode is a SOCKS5 node that carries TCP (CONNECT) and UDP (UDP
// ASSOCIATE). Every datagram goes to echo, whatever it was sent to, and
// the answer comes back as from where it was sent. It returns its port,
// and how many datagrams were sent to each address.
func socksNode(t *testing.T, echo *net.UDPAddr) (int, func(to string) int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	sent := map[string]int{}
	addr := func(r io.Reader, atyp byte) (string, []byte, bool) {
		var raw []byte
		host := ""
		switch atyp {
		case 1, 4:
			raw = make([]byte, map[byte]int{1: 4, 4: 16}[atyp])
			if _, err := io.ReadFull(r, raw); err != nil {
				return "", nil, false
			}
			host = net.IP(raw).String()
			raw = append([]byte{atyp}, raw...)
		case 3:
			n := make([]byte, 1)
			if _, err := io.ReadFull(r, n); err != nil {
				return "", nil, false
			}
			name := make([]byte, n[0])
			if _, err := io.ReadFull(r, name); err != nil {
				return "", nil, false
			}
			host = string(name)
			raw = append([]byte{3, n[0]}, name...)
		default:
			return "", nil, false
		}
		pb := make([]byte, 2)
		if _, err := io.ReadFull(r, pb); err != nil {
			return "", nil, false
		}
		return net.JoinHostPort(host, fmt.Sprint(binary.BigEndian.Uint16(pb))), append(raw, pb...), true
	}
	serve := func(c net.Conn) {
		defer c.Close()
		head := make([]byte, 2)
		if _, err := io.ReadFull(c, head); err != nil || head[0] != 5 {
			return
		}
		if _, err := io.ReadFull(c, make([]byte, head[1])); err != nil {
			return
		}
		c.Write([]byte{5, 0})
		req := make([]byte, 4)
		if _, err := io.ReadFull(c, req); err != nil {
			return
		}
		target, _, ok := addr(c, req[3])
		if !ok {
			return
		}
		switch req[1] {
		case 1: // CONNECT
			up, err := net.Dial("tcp", target)
			if err != nil {
				c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
				return
			}
			defer up.Close()
			c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
			go io.Copy(up, c)
			io.Copy(c, up)
		case 3: // UDP ASSOCIATE
			pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				return
			}
			defer pc.Close()
			reply := []byte{5, 0, 0, 1, 127, 0, 0, 1}
			reply = binary.BigEndian.AppendUint16(reply, uint16(pc.LocalAddr().(*net.UDPAddr).Port))
			c.Write(reply)
			go func() {
				buf := make([]byte, 2048)
				var client *net.UDPAddr
				hdr := map[string][]byte{} // what the echo's answers go back as
				for {
					n, from, err := pc.ReadFromUDP(buf)
					if err != nil {
						return
					}
					if from.String() == echo.String() {
						if client != nil {
							for _, h := range hdr {
								pc.WriteToUDP(append(slices.Clone(h), buf[:n]...), client)
								break
							}
						}
						continue
					}
					if n < 4 {
						continue
					}
					r := bytes.NewReader(buf[3:n])
					atyp, _ := r.ReadByte()
					to, raw, ok := addr(r, atyp)
					if !ok {
						continue
					}
					client = from
					clear(hdr)
					hdr[to] = append([]byte{0, 0, 0}, raw...)
					mu.Lock()
					sent[to]++
					mu.Unlock()
					payload := buf[n-r.Len() : n]
					pc.WriteToUDP(payload, echo)
				}
			}()
			io.Copy(io.Discard, c) // the association lasts while this does
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, func(to string) int {
		mu.Lock()
		defer mu.Unlock()
		return sent[to]
	}
}
