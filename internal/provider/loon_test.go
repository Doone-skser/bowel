package provider

import (
	"net/url"
	"strings"
	"testing"
)

const loonSub = "https://sub.example.com/s?token=x&flag=loon"

var loonQ = url.QueryEscape(loonSub)

func TestLoonSubscription(t *testing.T) {
	plain := "http://sub.example.com/s"
	for in, want := range map[string]string{
		"loon://import?nodelist=" + loonQ:                                 loonSub,
		"LOON://Import?nodelist=" + loonQ:                                 loonSub,
		"loon://import/?nodelist=" + loonQ:                                loonSub,
		"loon:import?nodelist=" + loonQ:                                   loonSub,
		" loon://import?nodelist=" + loonQ + "\n":                         loonSub,
		"loon://import?nodelist=" + loonQ + "&name=x":                     loonSub,
		"loon://import?nodelist=" + url.QueryEscape(plain):                plain,
		"https://www.nsloon.com/openloon/import?nodelist=" + loonQ:        loonSub,
		"https://nsloon.com/openloon/import/?nodelist=" + loonQ:           loonSub,
		"https://WWW.NSLoon.com/openloon/import?nodelist=" + loonQ + "#x": loonSub,
	} {
		in = strings.TrimSpace(in)
		if k, err := Detect(in); err != nil || k != Subscription {
			t.Errorf("Detect(%q) = %v, %v; want a subscription", in, k, err)
		}
		if got := Unwrap(in); got != want {
			t.Errorf("Unwrap(%q) = %q; want %q", in, got, want)
		}
		if got, err := FromQR([]string{in}); err != nil || got != want {
			t.Errorf("FromQR(%q) = %q, %v; want %q", in, got, err, want)
		}
		if _, err := RuleSetSource(in); err == nil || !strings.Contains(err.Error(), "订阅") {
			t.Errorf("RuleSetSource(%q): %v; want it named a subscription", in, err)
		}
	}
}

func TestLoonRules(t *testing.T) {
	list := "https://rules.example.com/ai.list"
	q := url.QueryEscape(list)
	for _, in := range []string{"loon://import?rules=" + q, "https://www.nsloon.com/openloon/import?rules=" + q} {
		if got, err := RuleSetSource(in); err != nil || got != list {
			t.Errorf("RuleSetSource(%q) = %q, %v; want %q", in, got, err, list)
		}
		if got, ok := LoonRules(in); !ok || got != list {
			t.Errorf("LoonRules(%q) = %q, %v", in, got, ok)
		}
		if _, err := Detect(in); err == nil || !strings.Contains(err.Error(), "规则") {
			t.Errorf("Detect(%q): %v; want it named a rule link", in, err)
		}
		if got, err := FromQR([]string{in}); err != nil || got != in {
			t.Errorf("FromQR(%q) = %q, %v; want the link itself", in, got, err)
		}
	}
	for _, in := range []string{list, "~/rules.yaml", "loon.list", list + "#rules=Proxy"} {
		if got, err := RuleSetSource(in); err != nil || got != in {
			t.Errorf("RuleSetSource(%q) = %q, %v; want it as it is", in, got, err)
		}
		if _, ok := LoonRules(in); ok {
			t.Errorf("LoonRules(%q)", in)
		}
	}
}

// What else Loon's links do is refused by name, in either form, wherever a
// link can be pasted.
func TestLoonRefused(t *testing.T) {
	enc := url.QueryEscape
	for in, word := range map[string]string{
		"import?plugin=" + loonQ:      "插件",
		"import?sub=" + loonQ:         "整份配置",
		"import?iconset=" + loonQ:     "图标集",
		"import?geoip=" + loonQ:       "GeoIP",
		"import?parser=" + loonQ:      "解析器",
		"on":                          "打开 Loon",
		"off":                         "关闭 Loon",
		"off/":                        "关闭 Loon",
		"flowmodel=direct":            "模式",
		"proxymode=tun":               "接管",
		"editconfig":                  "编辑",
		"update?sub=all":              "更新",
		"":                            "不支持",
		"import":                      "不支持",
		"import?url=" + loonQ:         "不支持",
		"something?nodelist=" + loonQ: "不支持",
		"import?nodelist=" + loonQ + "&plugin=" + loonQ:   "不止一样",
		"import?nodelist=" + loonQ + "&nodelist=" + loonQ: "不止一样",
		"import?nodelist=" + loonQ + "&rules=" + loonQ:    "不止一样",
		"import?nodelist=":              "没有订阅地址",
		"import?rules=":                 "没有规则集地址",
		"import?nodelist=%zz":           "写错",
		"import?nodelist=" + enc(loonQ): "写错", // encoded twice
		"import?nodelist=" + enc("https://bank.example@evil.example/s"): "用户名",
		"import?rules=" + enc("https://u:p@evil.example/r.list"):        "用户名",
		"import?nodelist=" + enc("file:///etc/passwd"):                  "写错",
		"import?rules=" + enc("file:///etc/passwd"):                     "写错",
		"import?nodelist=" + enc("ftp://a.example/s"):                   "http",
		"import?nodelist=" + enc("javascript:alert(1)"):                 "写错",
		"import?nodelist=" + enc("vmess://abc"):                         "http",
		"import?nodelist=" + enc("clash://install-config?url="+loonQ):   "http",
		"import?nodelist=" + enc("loon://import?nodelist="+loonQ):       "http",
		"import?nodelist=" + enc("https://a.example/s b"):               "写错",
		"import?nodelist=" + enc("https://a.example/s\nb"):              "写错",
		"import?nodelist=" + enc("https://nsloon.com/openloon/off"):     "写错",
	} {
		for _, form := range []string{"loon://", "https://www.nsloon.com/openloon/"} {
			link := form + in
			if _, err := Detect(link); err == nil || !strings.Contains(err.Error(), word) {
				t.Errorf("Detect(%q): %v; want it to say %s", link, err, word)
			}
			if got := Unwrap(link); got != link {
				t.Errorf("Unwrap(%q) = %q; want it as it is", link, got)
			}
			if got, err := FromQR([]string{link}); err == nil || !strings.Contains(err.Error(), word) {
				t.Errorf("FromQR(%q) = %q, %v; want it to say %s", link, got, err, word)
			}
			if got, err := RuleSetSource(link); err == nil {
				t.Errorf("RuleSetSource(%q) = %q; should be refused", link, got)
			}
		}
	}
	// Other pages of Loon's site, and look-alikes, are addresses like any.
	for _, in := range []string{"https://www.nsloon.com/openloons/on", "https://nsloon.app/docs/Scheme/", "https://www.nsloon.com.evil.example/openloon/on"} {
		if k, err := Detect(in); err != nil || k != Subscription || Unwrap(in) != in {
			t.Errorf("Detect(%q) = %v, %v", in, k, err)
		}
	}
}

func TestLoonAddRefusedChangesNothing(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"loon://off", "loon://import?rules=" + loonQ, "loon://import?sub=" + loonQ} {
		if _, err := s.Add(t.Context(), nil, in); err == nil || !strings.Contains(err.Error(), "Loon") {
			t.Errorf("Add(%q): %v", in, err)
		}
	}
	if n := len(s.List()); n != 0 {
		t.Errorf("%d providers after refused links", n)
	}
}

func TestLoonNodesExplained(t *testing.T) {
	for _, data := range []string{
		`HK = Shadowsocks,hk.example.com,443,aes-128-gcm,"pw",fast-open=false`,
		"[Proxy]\r\n香港 01 = trojan, hk.example.com, 443, \"pw\"\r\n",
		"# nodes\nA = https,a.example,443\n",
	} {
		if err := looksLikeNodes([]byte(data)); err == nil || !strings.Contains(err.Error(), "Loon") {
			t.Errorf("looksLikeNodes(%q): %v", data, err)
		}
	}
	for _, data := range []string{"not found", "a = b, c, d", "x=https,"} {
		if err := looksLikeNodes([]byte(data)); err == nil || strings.Contains(err.Error(), "Loon") {
			t.Errorf("looksLikeNodes(%q): %v", data, err)
		}
	}
}
