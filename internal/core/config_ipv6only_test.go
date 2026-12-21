package core

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/routes"
)

// The wait for IPv6 addresses is longer only where a policy hides the IPv4
// ones and the core looks IPv6 up at all; otherwise it is the core's own.
func TestIPv6OnlyPolicyWaits(t *testing.T) {
	for _, c := range []struct {
		server string
		ipv6   IPv6Mode
		want   any
	}{
		{"https://1.1.1.1/dns-query#Node&disable-ipv4=true", IPv6On, ipv6OnlyWait},
		{"1.1.1.1#disable-ipv4=true", IPv6On, ipv6OnlyWait},
		{"1.1.1.1#disable-ipv4=true", IPv6Off, nil},
		{"1.1.1.1#disable-ipv4=false", IPv6On, nil},
		{"https://1.1.1.1/dns-query?disable-ipv4=true", IPv6On, nil},
		{"1.1.1.1#disable-ipv6=true", IPv6On, nil},
	} {
		for _, tun := range []bool{false, true} {
			in := devInput("rule", devnet.Overlay{})
			in.Tun, in.Options.IPv6 = tun, c.ipv6
			in.Options.NameserverPolicy = []string{"geosite:gfw=" + c.server}
			dns, _ := build(t, in)["dns"].(map[string]any)
			if got := dns["ipv6-timeout"]; got != c.want {
				t.Errorf("%s, ipv6 %s, tun %v: ipv6-timeout %v, want %v", c.server, c.ipv6, tun, got, c.want)
			}
		}
	}
}

// Through the real core: the first connection to a site whose IPv6 lookup
// is slow already matches a rule of IPv6 addresses, and one to a site
// without IPv6 goes on to the rules after it.
func TestIPv6OnlyPolicyRuns(t *testing.T) {
	bin, geo := bundledMihomo(t)
	port, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	probe, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	in := devInput("rule", devnet.Overlay{})
	in.MixedPort, in.ProbePort, in.FindProcess = port, probe, "off"
	in.Options.IPv6 = IPv6On
	in.Options.NameserverPolicy = []string{"+.slow-ipv6.com=" + slowIPv6DNS(t) + "#RULES&disable-ipv4=true"} // as the guide has it
	in.UserRules = []routes.UserRule{{Kind: routes.KindIP, Value: "2000::/3", Route: "ai", Resolve: true}}
	// Nothing is dialled: what matters is the rule each connection matched.
	in.Finish = func(cfg map[string]any) error {
		rules := cfg["rules"].([]string)
		for i, r := range rules {
			if strings.HasPrefix(r, "IP-CIDR,2000::/3,") || strings.HasPrefix(r, "MATCH,") {
				rules[i] = r[:strings.LastIndex(r, ",")] + ",REJECT"
			}
		}
		return nil
	}
	b, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	dir := coreDir(t, geo)
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var log lockedBuf
	cmd := exec.Command(bin, "-d", dir, "-f", path)
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	// matched asks for host through the core until wait is over, or it has
	// logged the rule that took the connection.
	matched := func(host string, wait time.Duration) string {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), wait)
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			return ""
		}
		defer c.Close()
		fmt.Fprintf(c, "CONNECT %s:443 HTTP/1.1\r\nHost: %[1]s:443\r\n\r\n", host)
		for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			for _, l := range strings.Split(log.String(), "\n") {
				if _, rule, ok := strings.Cut(l, host+":443 match "); ok {
					return rule
				}
			}
		}
		return ""
	}
	// The port opens a moment before the core routes by its rules. Another
	// name finds out when it does, so that the ones below are not cached.
	up := false
	for i := 0; i < 100 && !up; i++ {
		up = matched("v4only-first.slow-ipv6.com", 500*time.Millisecond) != ""
	}
	if !up {
		t.Fatalf("the core did not start:\n%s", log.String())
	}
	for host, want := range map[string]string{"both.slow-ipv6.com": "IPCIDR(2000::/3) ", "v4only.slow-ipv6.com": "Match "} {
		if got := matched(host, 5*time.Second); !strings.HasPrefix(got, want) {
			t.Errorf("%s matched %q, want %s\n%s", host, got, want, log.String())
		}
	}
}

// slowIPv6DNS answers every name with an IPv4 address at once, and, after
// 300 ms, with an IPv6 one, but for those that start with "v4only".
func slowIPv6DNS(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	v6 := netip.MustParseAddr("2001:db8::1").As16()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			end := 12
			for end < n && buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5
			if end > n {
				continue
			}
			r := append([]byte{buf[0], buf[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, buf[12:end]...)
			wait := time.Duration(0)
			switch qtype := buf[end-3]; {
			case qtype == 1:
				r[7] = 1
				r = append(r, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4, 192, 0, 2, 1)
			case qtype == 28:
				wait = 300 * time.Millisecond
				if !strings.HasPrefix(string(r[13:]), "v4only") {
					r[7] = 1
					r = append(append(r, 0xc0, 0x0c, 0, 28, 0, 1, 0, 0, 0, 30, 0, 16), v6[:]...)
				}
			}
			time.AfterFunc(wait, func() { _, _ = pc.WriteTo(r, from) })
		}
	}()
	return pc.LocalAddr().String()
}
