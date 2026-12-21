package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// at says whether fs has an error at path, or a warning when warn.
func at(fs Findings, path string, warn bool) bool {
	return slices.ContainsFunc(fs, func(f Finding) bool { return f.Path == path && f.Warn == warn })
}

// badAt is where each bad fixture's error is.
var badAt = map[string]string{
	"bad-mixed.yaml":               "domains",
	"bad-services-no-group.yaml":   "services",
	"bad-format.yaml":              "format",
	"bad-nodes.yaml":               "proxies",
	"bad-dns.yaml":                 "dns",
	"bad-ports.yaml":               "ports",
	"bad-script.yaml":              "script",
	"bad-unknown-field.yaml":       "colour",
	"bad-group-policy-group.yaml":  "group.policy.group",
	"bad-service-policy.yaml":      "services[0].policy",
	"bad-http-ruleset.yaml":        "rulesets[0]",
	"bad-local-ruleset.yaml":       "rulesets[0]",
	"bad-strategy.yaml":            "policy.strategy",
	"bad-region.yaml":              "policy.strategy.region[0]",
	"bad-order-twice.yaml":         "policy.strategy.order[2]",
	"bad-quic.yaml":                "policy.quic",
	"bad-lock.yaml":                "policy.lock",
	"bad-id.yaml":                  "id",
	"bad-tags.yaml":                "tags[0]",
	"bad-version.yaml":             "version",
	"bad-minapp.yaml":              "minApp",
	"bad-no-name.yaml":             "names",
	"bad-name-and-names.yaml":      "name",
	"bad-names-lang.yaml":          "names.fr",
	"bad-names-only-ja.yaml":       "names",
	"bad-android.yaml":             "apps.android[0]",
	"bad-macos-id.yaml":            "apps.macos[0].id",
	"bad-macos-field.yaml":         "apps.macos[0].path",
	"bad-program-path.yaml":        "apps.windows[0]",
	"bad-ios.yaml":                 "apps.ios",
	"bad-matches-nothing.yaml":     "domains",
	"bad-window-no-url.yaml":       "policy.entry",
	"bad-domain-mihomo.yaml":       "domains[0]",
	"bad-domain-wild.yaml":         "domains[0]",
	"bad-domain-link.yaml":         "domains[0]",
	"bad-domain-prefix.yaml":       "domains[0]",
	"bad-group-no-services.yaml":   "services",
	"bad-group-service-no-id.yaml": "services[0].id",
	"bad-not-mapping.yaml":         "",
}

// TestSchemaAgrees: on every fixture, the schema and Check say the same:
// the ok ones are good to both, the bad ones bad to both, each at the
// field badAt names.
func TestSchemaAgrees(t *testing.T) {
	files, _ := filepath.Glob("testdata/*")
	if len(files) < 20 {
		t.Fatalf("only %d fixtures", len(files))
	}
	for _, f := range files {
		name := filepath.Base(f)
		data := fixture(t, name)
		_, fs := Check(data, Import)
		schema := SchemaFindings(data)
		switch {
		case strings.HasPrefix(name, "ok-"):
			if n := fs.Errors(); n > 0 {
				t.Errorf("%s: Check: %v", name, fs.Err())
			}
			if len(schema) > 0 {
				t.Errorf("%s: schema: %v", name, schema)
			}
		case strings.HasPrefix(name, "bad-"):
			want, ok := badAt[name]
			if !ok {
				t.Errorf("%s: not in badAt", name)
			}
			if !at(fs, want, false) {
				t.Errorf("%s: Check has no error at %q: %v", name, want, fs)
			}
			if len(schema) == 0 {
				t.Errorf("%s: the schema takes it; Check: %v", name, fs)
			}
		default:
			t.Errorf("%s: a fixture is ok-* or bad-*", name)
		}
	}
	for name := range badAt {
		if _, err := os.Stat(filepath.Join("testdata", name)); err != nil {
			t.Errorf("badAt names %s: %v", name, err)
		}
	}
}

// TestShapes: what the good fixtures read as.
func TestShapes(t *testing.T) {
	for _, tc := range []struct {
		file     string
		kind     Kind
		id       string
		name     string // Names.In("en")
		services []string
		rules    [][]string
		check    func(t *testing.T, p *Pack)
	}{
		{file: "ok-chatgpt.yaml", kind: KindService, id: "chatgpt", name: "ChatGPT", services: []string{"chatgpt"},
			rules: [][]string{{"DOMAIN-SUFFIX,chatgpt.com", "DOMAIN-SUFFIX,openai.com", "DOMAIN-SUFFIX,oaistatic.com", "DOMAIN-SUFFIX,oaiusercontent.com", "DOMAIN-SUFFIX,sora.com"}},
			check: func(t *testing.T, p *Pack) {
				if p.Version != "1.2.0" || p.MinApp != "0.6.0" || p.Format != 1 {
					t.Errorf("meta: %q %q %d", p.Version, p.MinApp, p.Format)
				}
				q := p.Policy
				if q == nil || q.Group != "new" || q.Lock == nil || !*q.Lock || q.Strategy == nil || q.Strategy.Mode != "fixed" || !slices.Equal(q.Strategy.Regions, []string{"US"}) {
					t.Errorf("policy: %+v", q)
				}
				a := p.Services[0].Apps
				if !slices.Equal(a.Windows, []string{"ChatGPT.exe"}) || len(a.MacOS) != 1 || a.MacOS[0] != (MacApp{"ChatGPT.app", "com.openai.chat"}) || !slices.Equal(a.Android, []string{"com.openai.chatgpt"}) {
					t.Errorf("apps: %+v", a)
				}
			}},
		{file: "ok-legacy.yaml", kind: KindService, id: "", name: "ChatGPT", services: []string{""},
			check: func(t *testing.T, p *Pack) {
				if p.Format != 1 || p.Names["zh"] != "ChatGPT" || p.Services[0].Names.In("ja") != "ChatGPT" {
					t.Errorf("legacy: format %d, names %v", p.Format, p.Names)
				}
				q := p.Policy
				if q == nil || q.UDP == nil || !*q.UDP || q.DNS != "node" || q.IPv6 != "refuse" || q.QUIC != "allow" || q.Entry != "tun" {
					t.Errorf("policy: %+v", q)
				}
			}},
		{file: "ok-games-voice.yaml", kind: KindGroup, id: "games-voice", name: "Games and voice", services: []string{"discord", "steam-store"},
			rules: [][]string{
				{"DOMAIN-SUFFIX,discord.com", "DOMAIN-SUFFIX,discord.gg", "DOMAIN-SUFFIX,discordapp.com", "DOMAIN-SUFFIX,discordapp.net", "DOMAIN-SUFFIX,discord.media"},
				{"DOMAIN-SUFFIX,steampowered.com", "DOMAIN-SUFFIX,steamcommunity.com", "DOMAIN-SUFFIX,steamstatic.com"},
			},
			check: func(t *testing.T, p *Pack) {
				g := p.Group
				if p.Policy != nil || g.Names.In("zh") != "游戏与语音" || g.Policy.Group != "" || g.Policy.UDP == nil || !*g.Policy.UDP ||
					g.Policy.Strategy == nil || g.Policy.Strategy.Mode != "region" || !slices.Equal(g.Policy.Strategy.Regions, []string{"JP", "HK"}) {
					t.Errorf("group: %+v, policy %+v", g, p.Policy)
				}
				if p.Notes.In("en") != "UDP-capable nodes only, the fastest first" || p.Services[1].Names.In("zh") != "Steam 商店" {
					t.Errorf("texts: %v %v", p.Notes, p.Services[1].Names)
				}
				if p.Services[0].Apps.MacOS[0] != (MacApp{Name: "Discord.app"}) {
					t.Errorf("macOS app: %+v", p.Services[0].Apps.MacOS)
				}
			}},
		{file: "ok-json.json", kind: KindService, id: "telegram", name: "Telegram", services: []string{"telegram"},
			rules: [][]string{{"DOMAIN-SUFFIX,telegram.org", "DOMAIN-SUFFIX,t.me", "DOMAIN-SUFFIX,telegra.ph", "GEOIP,telegram,no-resolve"}},
			check: func(t *testing.T, p *Pack) {
				if p.Names.In("zh") != "Telegram" || p.Policy.Strategy.Mode != "order" || !slices.Equal(p.Policy.Strategy.Regions, []string{"SG", "JP"}) {
					t.Errorf("%+v %+v", p.Names, p.Policy.Strategy)
				}
				if p.Services[0].Apps.MacOS[0] != (MacApp{Name: "Telegram.app"}) {
					t.Errorf("a macOS app by name alone: %+v", p.Services[0].Apps.MacOS)
				}
			}},
		{file: "ok-rules.yaml", kind: KindService, id: "every-rule", name: "Every rule", services: []string{"every-rule"},
			rules: [][]string{{"DOMAIN-SUFFIX,example.com", "DOMAIN,api.example.com", "DOMAIN-KEYWORD,examplecdn",
				"IP-CIDR,203.0.113.0/24,no-resolve", "IP-CIDR,198.51.100.7/32,no-resolve", "IP-CIDR6,2001:db8::/32,no-resolve",
				"GEOSITE,netflix", "GEOIP,netflix,no-resolve", "DOMAIN-SUFFIX,xn--bcher-kva.example"}},
			check: func(t *testing.T, p *Pack) {
				want := []string{"https://raw.githubusercontent.com/someone/lists/main/example.yaml",
					"https://gist.githubusercontent.com/someone/0123456789abcdef/raw", "https://rules.example.com/example.list"}
				s := p.Services[0]
				if !slices.Equal(s.RuleSets, want) || s.URL != "https://example.com/app" || p.Author != "Bowel" || p.Policy.Entry != "window" {
					t.Errorf("%+v", s)
				}
			}},
		{file: "ok-apps-only.yaml", kind: KindService, name: "Code editors", services: []string{""}, rules: [][]string{{}},
			check: func(t *testing.T, p *Pack) {
				a := p.Services[0].Apps
				if !slices.Equal(a.Linux, []string{"code", "cursor"}) || a.MacOS[0].Name != "Visual Studio Code.app" || a.MacOS[1].ID != "com.todesktop.230313mzl4w4u92" {
					t.Errorf("%+v", a)
				}
			}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			p, err := Parse(fixture(t, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind() != tc.kind || p.ID != tc.id || p.Names.In("en") != tc.name {
				t.Errorf("kind %s, id %q, name %q", p.Kind(), p.ID, p.Names.In("en"))
			}
			var ids []string
			for _, s := range p.Services {
				ids = append(ids, s.ID)
			}
			if !slices.Equal(ids, tc.services) {
				t.Errorf("services %q, want %q", ids, tc.services)
			}
			for i, want := range tc.rules {
				if got := p.Services[i].Rules(); !slices.Equal(got, want) {
					t.Errorf("services[%d] rules:\n got %q\nwant %q", i, got, want)
				}
			}
			if tc.check != nil {
				tc.check(t, p)
			}
		})
	}
}

// TestParseRefuses: Parse gives no pack for a bad file, and says why.
func TestParseRefuses(t *testing.T) {
	p, err := Parse(fixture(t, "bad-format.yaml"))
	if p != nil || err == nil || !strings.Contains(err.Error(), "update Bowel") {
		t.Errorf("%v, %v", p, err)
	}
	for _, data := range []string{"", "  \n", "{", "name: [", "just words"} {
		if p, err := Parse([]byte(data)); p != nil || err == nil {
			t.Errorf("%q: %v, %v", data, p, err)
		}
	}
}

func TestRule(t *testing.T) {
	for _, tc := range []struct{ entry, rule string }{
		{"openai.com", "DOMAIN-SUFFIX,openai.com"},
		{"OpenAI.com", "DOMAIN-SUFFIX,openai.com"},
		{"full:api.openai.com", "DOMAIN,api.openai.com"},
		{"keyword:openai", "DOMAIN-KEYWORD,openai"},
		{"geo:youtube", "GEOSITE,youtube"},
		{"geo:google@cn", "GEOSITE,google@cn"},
		{"geoip:telegram", "GEOIP,telegram,no-resolve"},
		{"geoip:cn", "GEOIP,CN,no-resolve"},
		{"91.108.4.0/22", "IP-CIDR,91.108.4.0/22,no-resolve"},
		{"91.108.4.9/22", "IP-CIDR,91.108.4.0/22,no-resolve"},
		{"1.1.1.1", "IP-CIDR,1.1.1.1/32,no-resolve"},
		{"2001:b28:f23d::/48", "IP-CIDR6,2001:b28:f23d::/48,no-resolve"},
		{"2001:db8::1", "IP-CIDR6,2001:db8::1/128,no-resolve"},
		{"例子.中国", "DOMAIN-SUFFIX,xn--fsqu00a.xn--fiqs8s"},
		// Bad ones.
		{"", ""},
		{"DOMAIN-SUFFIX,openai.com", ""},
		{"openai.com chatgpt.com", ""},
		{"*.openai.com", ""},
		{".openai.com", ""},
		{"https://openai.com", ""},
		{"openai.com:443", ""},
		{"openai.com/path", ""},
		{"geosite:youtube", ""},
		{"domain:openai.com", ""},
		{"geo:", ""},
		{"full:*.openai.com", ""},
		{"keyword:geoip:cn", ""},
		{"keyword:a/b", ""},
		{"geo:you tube", ""},
		{"geo:geoip:cn", ""},
		{"-bad-.com", ""},
		{"openai", ""},
		{"tcp:22", ""},
		{"DST-PORT,22", ""},
	} {
		got, err := Rule(tc.entry)
		if tc.rule == "" {
			if err == nil {
				t.Errorf("Rule(%q) = %q, want an error", tc.entry, got)
			}
			continue
		}
		if err != nil || got != tc.rule {
			t.Errorf("Rule(%q) = %q, %v; want %q", tc.entry, got, err, tc.rule)
		}
	}
}

func TestRawLink(t *testing.T) {
	for _, tc := range []struct {
		in, out string
		changed bool
		err     bool
	}{
		{"https://github.com/u/r/blob/main/rules/ai.yaml", "https://raw.githubusercontent.com/u/r/main/rules/ai.yaml", true, false},
		{"https://github.com/u/r/blob/main/ai.yaml?plain=1", "https://raw.githubusercontent.com/u/r/main/ai.yaml", true, false},
		{"https://github.com/u/r/raw/v1.0/ai.list", "https://raw.githubusercontent.com/u/r/v1.0/ai.list", true, false},
		{"https://www.github.com/u/r/blob/main/ai.yaml", "https://raw.githubusercontent.com/u/r/main/ai.yaml", true, false},
		{"https://github.com/u/r", "https://github.com/u/r", false, false},
		{"https://github.com/u/r/tree/main/rules", "https://github.com/u/r/tree/main/rules", false, false},
		{"https://gist.github.com/u/abc123", "https://gist.githubusercontent.com/u/abc123/raw", true, false},
		{"https://gist.github.com/u/abc123/raw/def/ai.yaml", "https://gist.githubusercontent.com/u/abc123/raw/def/ai.yaml", true, false},
		{"https://gist.github.com/u/abc123#file-ai-yaml", "", false, true},
		{"https://raw.githubusercontent.com/u/r/main/ai.yaml", "https://raw.githubusercontent.com/u/r/main/ai.yaml", false, false},
		{"https://rules.example.com/ai.yaml", "https://rules.example.com/ai.yaml", false, false},
	} {
		out, changed, err := RawLink(tc.in)
		if tc.err {
			if err == nil {
				t.Errorf("RawLink(%q) = %q, want an error", tc.in, out)
			}
			continue
		}
		if err != nil || out != tc.out || changed != tc.changed {
			t.Errorf("RawLink(%q) = %q, %v, %v; want %q, %v", tc.in, out, changed, err, tc.out, tc.changed)
		}
	}
}

// service is a service pack with these lines after its name.
func service(lines ...string) []byte {
	return []byte("names: {en: Test}\n" + strings.Join(lines, "\n") + "\n")
}

// items is a YAML flow list of n of f's.
func items(n int, f func(i int) string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = f(i)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// TestLimits: each of §2.3's limits holds, and one under it is fine; the
// schema agrees, but for the file's size, which it can't see.
func TestLimits(t *testing.T) {
	site := func(i int) string { return fmt.Sprintf("s%d.example", i) }
	svc := func(i int) string { return fmt.Sprintf("{id: s%d, names: {en: S}, domains: [s.example]}", i) }
	set := func(i int) string { return fmt.Sprintf("https://rules.example/%d.yaml", i) }
	exe := func(i int) string { return fmt.Sprintf("p%d.exe", i) }
	group := func(n int) []byte {
		return []byte("names: {en: G}\ngroup: {names: {en: G}}\nservices: " + items(n, svc) + "\n")
	}
	for _, tc := range []struct {
		name     string
		ok, over []byte
		path     string
	}{
		{"sites", service("domains: " + items(MaxSites, site)), service("domains: " + items(MaxSites+1, site)), "domains"},
		{"services", group(MaxServices), group(MaxServices + 1), "services"},
		{"rule sets", service("rulesets: " + items(MaxRuleSets, set)), service("rulesets: " + items(MaxRuleSets+1, set)), "rulesets"},
		{"windows apps", service("apps: {windows: " + items(MaxApps, exe) + "}"), service("apps: {windows: " + items(MaxApps+1, exe) + "}"), "apps.windows"},
		{"android apps", service("apps: {android: " + items(MaxApps, func(i int) string { return fmt.Sprintf("com.p%d", i) }) + "}"),
			service("apps: {android: " + items(MaxApps+1, func(i int) string { return fmt.Sprintf("com.p%d", i) }) + "}"), "apps.android"},
	} {
		if _, fs := Check(tc.ok, Gallery); fs.Errors() > 0 && !at(fs, "id", false) {
			t.Errorf("%s at the limit: %v", tc.name, fs)
		}
		if fs := SchemaFindings(tc.ok); len(fs) > 0 {
			t.Errorf("%s at the limit, schema: %v", tc.name, fs)
		}
		if _, fs := Check(tc.over, Import); !at(fs, tc.path, false) {
			t.Errorf("%s over the limit: no error at %s: %v", tc.name, tc.path, fs)
		}
		if fs := SchemaFindings(tc.over); len(fs) == 0 {
			t.Errorf("%s over the limit: the schema takes it", tc.name)
		}
	}
	pad := "# " + strings.Repeat("x", MaxSize) + "\n"
	if _, fs := Check(append([]byte(pad), service("domains: [a.example]")...), Import); fs.Errors() != 1 || !strings.Contains(fs[0].Msg, "256 KB") {
		t.Errorf("a file over 256 KB: %v", fs)
	}
	if _, fs := Check(append([]byte(pad[:MaxSize-200]+"\n"), service("domains: [a.example]")...), Import); fs.Errors() > 0 {
		t.Errorf("a file under 256 KB: %v", fs)
	}
}

// TestGoOnly: what Check refuses that the schema can't tell.
func TestGoOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		path string
	}{
		{"one id twice", []byte("names: {en: G}\ngroup: {names: {en: G}}\nservices: [{id: a, names: {en: A}, domains: [a.example]}, {id: a, names: {en: B}, domains: [b.example]}]\n"), "services[1].id"},
		{"a bad domain", service("domains: [-bad-.example]"), "domains[0]"},
		{"a gist file's anchor", service("rulesets: ['https://gist.github.com/u/abc#file-ai-yaml']"), "rulesets[0]"},
	} {
		if _, fs := Check(tc.data, Import); !at(fs, tc.path, false) {
			t.Errorf("%s: no error at %s: %v", tc.name, tc.path, fs)
		}
	}
}

// TestGallery: the gallery needs an id and a version, and refuses whole
// countries and short keywords, which an import only warns of.
func TestGallery(t *testing.T) {
	if _, fs := Check(fixture(t, "ok-chatgpt.yaml"), Gallery); fs.Errors() > 0 {
		t.Errorf("the draft's example: %v", fs)
	}
	if _, fs := Check(fixture(t, "ok-games-voice.yaml"), Gallery); fs.Errors() > 0 {
		t.Errorf("the draft's group pack: %v", fs)
	}
	_, fs := Check(fixture(t, "ok-legacy.yaml"), Gallery)
	if !at(fs, "id", false) || !at(fs, "version", false) {
		t.Errorf("a §9.8 file in the gallery: %v", fs)
	}
	for _, entry := range []string{"geo:cn", "geo:geolocation-!cn", "geo:geolocation-cn", "geo:tld-cn", "geo:jp@ads", "geoip:CN", "geoip:us", "keyword:gpt", "keyword:ai"} {
		data := []byte("id: test\nversion: 1.0.0\n" + string(service("domains: [example.com, '"+entry+"']")))
		if _, fs := Check(data, Import); fs.Errors() > 0 || !at(fs, "domains[1]", true) {
			t.Errorf("%s on import: want a warning: %v", entry, fs)
		}
		if _, fs := Check(data, Gallery); !at(fs, "domains[1]", false) {
			t.Errorf("%s in the gallery: want an error: %v", entry, fs)
		}
	}
	for _, entry := range []string{"geo:google@cn", "geo:netflix", "geoip:telegram", "keyword:openai"} {
		data := []byte("id: test\nversion: 1.0.0\n" + string(service("domains: ['"+entry+"']")))
		if _, fs := Check(data, Gallery); len(fs) > 0 {
			t.Errorf("%s in the gallery: %v", entry, fs)
		}
	}
	data := []byte("id: test\nversion: 1.0.0\n" + string(service("domains: [a.example]", "policy: {group: games}")))
	if _, fs := Check(data, Import); fs.Errors() > 0 || !at(fs, "policy.group", true) {
		t.Errorf("an unknown group on import: %v", fs)
	}
	if _, fs := Check(data, Gallery); !at(fs, "policy.group", false) {
		t.Errorf("an unknown group in the gallery: %v", fs)
	}
}

// TestWarnings: what is allowed but worth saying.
func TestWarnings(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		path string
	}{
		{"a browser", service("apps: {windows: [chrome.exe]}"), "apps.windows[0]"},
		{"a host of programs", service("apps: {linux: [python3]}"), "apps.linux[0]"},
		{"a program without .exe", service("apps: {windows: [ChatGPT]}"), "apps.windows[0]"},
		{"an app twice", service("apps: {macos: [ChatGPT.app, {name: chatgpt.app}]}"), "apps.macos[1]"},
		{"a site twice", service("domains: [openai.com, OpenAI.com]"), "domains[1]"},
		{"a GitHub page", service("rulesets: ['https://github.com/u/r/blob/main/x.yaml']"), "rulesets[0]"},
		{"dns with lock", service("domains: [a.example]", "policy: {lock: true, dns: node}"), "policy.dns"},
		{"a strategy for direct", service("domains: [a.example]", "policy: {group: direct, strategy: {fixed: US}}"), "policy.strategy"},
	} {
		_, fs := Check(tc.data, Import)
		if fs.Errors() > 0 || !at(fs, tc.path, true) {
			t.Errorf("%s: want a warning at %s alone: %v", tc.name, tc.path, fs)
		}
	}
}

// TestFindingsOrder: errors come before warnings, and print with where
// they are.
func TestFindingsOrder(t *testing.T) {
	_, fs := Check(service("domains: [a.example, a.example]", "apps: {windows: [a/b.exe]}"), Import)
	if len(fs) != 2 || fs[0].Warn || !fs[1].Warn {
		t.Fatalf("%v", fs)
	}
	if s := fs[0].String(); s != `apps.windows[0]: "a/b.exe" is not a program's name: write the name alone, without its folder` {
		t.Errorf("%s", s)
	}
	if s := fs[1].String(); !strings.HasPrefix(s, "domains[1]: warning: ") {
		t.Errorf("%s", s)
	}
}

func TestTextIn(t *testing.T) {
	tx := Text{"zh": "游戏", "en": "Games", "ja": "ゲーム"}
	for lang, want := range map[string]string{"ja": "ゲーム", "zh-Hant": "Games", "zh": "游戏", "fr": "Games"} {
		if got := tx.In(lang); got != want {
			t.Errorf("In(%s) = %q, want %q", lang, got, want)
		}
	}
	if got := (Text{"zh": "游戏"}).In("en"); got != "游戏" {
		t.Errorf("Chinese alone: %q", got)
	}
}
