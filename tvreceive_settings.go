package main

// The settings a phone's browser edits for a TV, served by a linkReceiver
// (tvreceive.go): what takes typing, which a remote makes slow. Each form
// does what the same setting does in the app, through the same calls. The
// Flutter app's PhoneSettings (mobile/flutter/lib/pages/phone_settings.dart),
// with its Tailscale and 不走 Bowel 的 App sections on Android.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/ruleset"
	"github.com/oboo/moho/internal/settings"
)

// phonePanel is the page; a receiver serves one at a time.
type phonePanel struct {
	a *App
	// config is a whole config sent as a rule set, waiting for its target
	// to be picked.
	mu     sync.Mutex
	config *phoneConfig
}

type phoneConfig struct {
	link, route string
	targets     []string
}

func newPhonePanel(a *App) *phonePanel { return &phonePanel{a: a} }

func (pp *phonePanel) title() string { return i18n.T("在手机上设置 Bowel", "Set up Bowel from a phone") }

var he = html.EscapeString

func (pp *phonePanel) body(open string) string {
	s := pp.a.settings.Get()
	return strings.Join([]string{
		`<p class="sub">` + he(i18n.T("改动会马上存到这台设备上。这个页面在设备上关掉设置窗口、或一阵子不用后失效。", "Changes are saved on the device at once. This page stops working once its window on the device closes, or after a while unused.")) + `</p>`,
		pp.providers(open),
		pp.rules(open),
		pp.ruleSets(open),
		pp.tailnet(open, s),
		pp.apps(open, s),
		pp.accent(open, s),
		pp.core(open, s),
	}, "")
}

// ---- the page ----

func phSection(id, title, inner, sub string, open bool) string {
	o := ""
	if open {
		o = " open"
	}
	if sub != "" {
		sub = `<p class="sub">` + he(sub) + `</p>`
	}
	return `<details id="` + id + `"` + o + `><summary>` + he(title) + `</summary>` + sub + inner + `</details>`
}

func phForm(what, at, inner, button string) string {
	return `<form method="post"><input type="hidden" name="do" value="` + what + `"><input type="hidden" name="at" value="` + at + `">` + inner + `<button>` + he(button) + `</button></form>`
}

func phNote(note string) string {
	if note == "" {
		return ""
	}
	return `<small>` + he(note) + `</small>`
}

func phField(name, label, value, hint, typ, note string) string {
	if typ == "" {
		typ = "text"
	}
	ph := ""
	if hint != "" {
		ph = ` placeholder="` + he(hint) + `"`
	}
	return `<label for="` + he(name) + `">` + he(label) + `</label><input id="` + he(name) + `" name="` + he(name) + `" type="` + typ + `" value="` + he(value) + `"` + ph +
		` autocapitalize="off" autocomplete="off" spellcheck="false">` + phNote(note)
}

func phArea(name, label, value, hint string, rows int, note string) string {
	ph := ""
	if hint != "" {
		ph = ` placeholder="` + he(hint) + `"`
	}
	return `<label for="` + he(name) + `">` + he(label) + `</label><textarea id="` + he(name) + `" name="` + he(name) + `" rows="` + strconv.Itoa(rows) + `"` + ph +
		` autocapitalize="off" autocomplete="off" spellcheck="false">` + he(value) + `</textarea>` + phNote(note)
}

func phSelect(name, label string, options [][2]string, value, groups string) string {
	var b strings.Builder
	for _, o := range options {
		sel := ""
		if o[0] == value {
			sel = " selected"
		}
		b.WriteString(`<option value="` + he(o[0]) + `"` + sel + `>` + he(o[1]) + `</option>`)
	}
	return `<label for="` + he(name) + `">` + he(label) + `</label><select id="` + he(name) + `" name="` + he(name) + `">` + b.String() + groups + `</select>`
}

func (pp *phonePanel) providers(open string) string {
	var list []ProviderView
	for _, pv := range pp.a.snapshot().Providers {
		if pv.ID != "" {
			list = append(list, pv)
		}
	}
	add := phForm("link", "prov", phArea("link", i18n.T("订阅链接或节点链接", "Subscription or node link"), "", "https://…  vmess://…", 5,
		i18n.T("一行一个，可以一次发多个节点链接", "One a line: several node links go at once")), i18n.T("添加", "Add"))
	rename := ""
	if len(list) > 0 {
		var b strings.Builder
		b.WriteString(`<h2>` + he(i18n.T("重命名", "Rename")) + `</h2>`)
		for _, pv := range list {
			b.WriteString(phForm("rename", "prov", `<div class="row"><div>`+phField("name", pv.Name, pv.Name, "", "", "")+`</div></div><input type="hidden" name="id" value="`+he(pv.ID)+`">`, i18n.T("改名", "Rename")))
		}
		rename = b.String()
	}
	return phSection("prov", "Provider", add+rename, "", len(list) == 0 || open == "prov")
}

// serviceOptions are the services a rule can go into, by route group: not
// a rule set's, whose rules are its list.
func (pp *phonePanel) serviceOptions() string {
	var b strings.Builder
	for _, r := range pp.a.routes() {
		var svcs []routes.Service
		for _, sv := range r.Services {
			if sv.Source == "" {
				svcs = append(svcs, sv)
			}
		}
		if len(svcs) == 0 {
			continue
		}
		b.WriteString(`<optgroup label="` + he(routes.Title(r)) + `">`)
		for _, sv := range svcs {
			id := sv.ID
			if sv.Mine {
				id = ""
			}
			b.WriteString(`<option value="` + he(r.ID+"\t"+id) + `">` + he(sv.Name) + `</option>`)
		}
		b.WriteString(`</optgroup>`)
	}
	return b.String()
}

func (pp *phonePanel) rules(open string) string {
	kinds := [][2]string{{"", i18n.T("自动识别", "Detect")}}
	for _, k := range routes.Kinds {
		kinds = append(kinds, [2]string{k, routes.KindName(k)})
	}
	inner := phSelect("target", i18n.T("加到", "Add to"), nil, "", pp.serviceOptions()) +
		phSelect("kind", i18n.T("类型", "Kind"), kinds, "", "") +
		phArea("rules", i18n.T("规则", "Rules"), "", "example.com\n1.2.3.0/24", 5, i18n.T("一行一条：域名、IP、链接，或按类型写的值", "One a line: a domain, an IP, a link, or a value of the kind picked"))
	return phSection("rules", i18n.T("添加规则", "Add rules"), phForm("rules", "rules", inner, i18n.T("添加", "Add")), "", open == "rules")
}

func (pp *phonePanel) groups() [][2]string {
	var out [][2]string
	for _, r := range pp.a.routes() {
		out = append(out, [2]string{r.ID, routes.Title(r)})
	}
	return out
}

func (pp *phonePanel) ruleSets(open string) string {
	groups := pp.groups()
	pp.mu.Lock()
	cfg := pp.config
	pp.mu.Unlock()
	if cfg != nil {
		name := cfg.route
		for _, g := range groups {
			if g[0] == cfg.route {
				name = g[1]
			}
		}
		var ts [][2]string
		for _, t := range cfg.targets {
			ts = append(ts, [2]string{t, t})
		}
		pick := `<p class="sub">` + he(fmt.Sprintf(i18n.T("这是一份完整配置，不是规则集。可以把其中发往一个目标的规则导入到「%s」；它的节点、策略组和 DNS 不会带进来。", "This is a whole config, not a rule set. The rules it sends to one target can be imported into %s. Its nodes, groups and DNS are left out."), name)) + `</p>` +
			`<input type="hidden" name="link" value="` + he(cfg.link) + `"><input type="hidden" name="route" value="` + he(cfg.route) + `">` +
			phSelect("target", i18n.T("目标", "Target"), ts, "", "")
		return phSection("sets", i18n.T("导入规则集", "Import a rule set"), phForm("set", "sets", pick, i18n.T("导入", "Import"))+phForm("setCancel", "sets", "", i18n.T("换一个链接", "Use another link")), "", true)
	}
	inner := phSelect("route", i18n.T("导入到", "Into"), groups, "", "") + phField("link", i18n.T("规则集链接", "Rule set link"), "", "https://…", "url", "")
	return phSection("sets", i18n.T("导入规则集", "Import a rule set"), phForm("set", "sets", inner, i18n.T("导入", "Import")), "", open == "sets")
}

// recvAndroid is whether the page has the sections only Android's app has
// (Tailscale, 不走 Bowel 的 App); tests turn it on.
var recvAndroid = onAndroid

func (pp *phonePanel) tailnet(open string, s settings.Settings) string {
	if !recvAndroid || !canTailnet {
		return ""
	}
	t := s.Tailnet
	on, was := "", ""
	if t.On {
		on, was = " checked", "1"
	}
	// The key is never sent back to the page: a field says whether one is set.
	keyHint := "tskey-auth-…"
	if t.ControlURL != "" {
		keyHint = "hskey-auth-…"
	}
	if t.AuthKey != "" {
		keyHint = i18n.T("已设置，留空不改", "Set. Leave empty to keep it")
	}
	inner := `<label class="check"><input type="checkbox" name="on" value="1"` + on + `>` + he(i18n.T("内置 Tailscale", "Built-in Tailscale")) + `</label>` +
		// What the page showed, so a stale page doesn't flip the switch back.
		`<input type="hidden" name="wasOn" value="` + was + `">` +
		phField("hostname", i18n.T("设备名", "Device name"), t.Hostname, tailnetHostname, "", i18n.T("留空用 bowel-android。已登录时改名会同步到 tailnet。", "Empty is bowel-android. Renaming while logged in renames it on the tailnet.")) +
		phField("controlUrl", i18n.T("控制服务器", "Control server"), t.ControlURL, "https://headscale.example.com", "url", i18n.T("留空用 Tailscale 官方的服务器。改了会退出登录。", "Empty is Tailscale's own server. Changing it logs out.")) +
		phField("domain", i18n.T("MagicDNS 域名", "MagicDNS domain"), t.Domain, "tail.example.com", "", i18n.T("Headscale 配置里的 base_domain", "Headscale's base_domain")) +
		phField("authKey", "Auth key", "", keyHint, "password", i18n.T("只在第一次登录时用。建议用一次性的 key。", "Used only for the first login. A one-off key is best."))
	if t.AuthKey != "" {
		inner += `<label class="check"><input type="checkbox" name="clearKey" value="1">` + he(i18n.T("清除已设置的 auth key", "Clear the auth key set")) + `</label>`
	}
	routes, wasRoutes := "", ""
	if t.AcceptRoutes {
		routes, wasRoutes = " checked", "1"
	}
	inner += `<label class="check"><input type="checkbox" name="acceptRoutes" value="1"` + routes + `>` + he(i18n.T("接受子网路由", "Accept subnet routes")) + `</label>` +
		`<input type="hidden" name="wasAcceptRoutes" value="` + wasRoutes + `">` +
		phArea("subnets", i18n.T("子网", "Subnets"), strings.Join(t.Subnets, "\n"), "192.168.50.0/24", 3,
			i18n.T("一行一个，填 tailnet 里子网路由器发布的网段。开启「接受子网路由」后，这些网段走内置 Tailscale。", "One a line: the networks the tailnet's subnet routers advertise. With Accept subnet routes on, they go by the built-in Tailscale."))
	return phSection("tail", "Tailscale", phForm("tailnet", "tail", inner, i18n.T("保存", "Save")), "", open == "tail")
}

func (pp *phonePanel) apps(open string, s settings.Settings) string {
	if !recvAndroid {
		return ""
	}
	inner := phArea("apps", i18n.T("包名", "Package names"), packagesText(s.VPNExcluded), "com.example.app", 6,
		i18n.T("一行一个。这些 App 直接联网，不经过 VPN。", "One a line. These apps go online directly, not through the VPN."))
	return phSection("apps", i18n.T("不走 Bowel 的 App", "Apps that skip Bowel"), phForm("apps", "apps", inner, i18n.T("保存", "Save")), "", open == "apps")
}

func (pp *phonePanel) accent(open string, s settings.Settings) string {
	v := ""
	if strings.HasPrefix(s.Accent, "#") && !strings.EqualFold(s.Accent, settings.Defaults.Accent) {
		v = s.Accent
	}
	inner := phField("accent", i18n.T("主题色", "Theme color"), v, "#RRGGBB", "", i18n.T("留空回到默认颜色", "Empty goes back to the default color"))
	return phSection("look", i18n.T("主题色", "Theme color"), phForm("accent", "look", inner, i18n.T("保存", "Save")), "", open == "look")
}

// phoneField is one setting of the core, by its key in the settings file,
// as the Flutter app's 内核选项 has it (options.dart).
type phoneField struct {
	key, title, kind, unit, sub string
	choices                     [][2]string
}

func pfFlag(key, title, sub string) phoneField { return phoneField{key: key, title: title, kind: "bool", sub: sub} }
func pfNum(key, title, unit, sub string) phoneField {
	return phoneField{key: key, title: title, kind: "int", unit: unit, sub: sub}
}
func pfText(key, title string) phoneField { return phoneField{key: key, title: title, kind: "text"} }
func pfLines(key, title, sub string) phoneField {
	return phoneField{key: key, title: title, kind: "list", sub: sub}
}
func pfPick(key, title string, values []string, label func(string) string) phoneField {
	f := phoneField{key: key, title: title, kind: "pick"}
	for _, v := range values {
		f.choices = append(f.choices, [2]string{v, label(v)})
	}
	return f
}

func same(v string) string { return v }

// phoneFieldSections are the core's settings, section by section.
func phoneFieldSections() []struct {
	title  string
	fields []phoneField
} {
	type sec = struct {
		title  string
		fields []phoneField
	}
	sec_, hour := i18n.T("秒", "s"), i18n.T("小时", "h")
	return []sec{
		{i18n.T("基本", "Basic"), []phoneField{
			pfPick("logLevel", i18n.T("日志级别", "Log level"), settings.LogLevels, same),
			pfText("testUrl", i18n.T("默认测速地址", "Default test URL")),
			pfPick("ipv6", "IPv6", core.IPv6Modes, func(v string) string {
				return map[string]string{"off": i18n.T("关闭", "Off"), "auto": i18n.T("自动", "Auto"), "on": i18n.T("开启", "On")}[v]
			}),
			pfFlag("unifiedDelay", i18n.T("统一延迟", "Unified delay"), i18n.T("只算节点到目标的时间，不算握手", "Count only node-to-target time, not the handshake")),
			pfFlag("tcpConcurrent", i18n.T("TCP 并发", "TCP concurrency"), i18n.T("同时连接域名的多个地址，用最快的", "Connect to a domain's addresses at once and use the fastest")),
			pfFlag("disableKeepAlive", i18n.T("关闭 TCP Keep-Alive", "Disable TCP Keep-Alive"), ""),
			pfNum("keepAliveInterval", i18n.T("Keep-Alive 间隔", "Keep-Alive interval"), sec_, ""),
			pfPick("fingerprint", i18n.T("TLS 指纹", "TLS fingerprint"), core.Fingerprints, func(v string) string {
				if v == "" {
					return i18n.T("不使用", "None")
				}
				if v == "random" {
					return i18n.T("随机", "Random")
				}
				return v
			}),
		}},
		{i18n.T("自动选择", "Auto select"), []phoneField{
			pfNum("urlTestInterval", i18n.T("测速间隔", "Test interval"), sec_, i18n.T("自动选择节点多久测一次", "How often automatic selection tests nodes")),
			pfNum("urlTestTolerance", i18n.T("切换容差", "Switch tolerance"), "ms", i18n.T("另一个节点要快这么多才切换", "Another node must be this much faster to switch")),
			pfNum("healthInterval", i18n.T("Provider 检查间隔", "Provider check interval"), sec_, ""),
		}},
		{"DNS", []phoneField{
			pfPick("dnsMode", i18n.T("DNS 模式", "DNS mode"), core.DNSModes, func(v string) string {
				return map[string]string{"fake-ip": "Fake IP", "redir-host": "Redir Host"}[v]
			}),
			pfLines("nameservers", i18n.T("DNS 服务器", "DNS servers"), ""),
			pfLines("defaultNameservers", i18n.T("解析 DNS 服务器的 DNS", "DNS for resolving DNS servers"), ""),
			pfLines("fallback", i18n.T("备用 DNS", "Fallback DNS"), ""),
			pfLines("proxyNameservers", i18n.T("解析节点地址的 DNS", "DNS for node addresses"), ""),
			pfLines("proxyNameserverPolicy", i18n.T("按域名指定解析节点地址的 DNS", "DNS for node addresses by domain"), i18n.T("每行一条：节点域名=服务器，其余节点照旧", "One per line: node domain=server; other nodes stay as they are")),
			pfLines("nameserverPolicy", i18n.T("按域名指定 DNS", "DNS by domain"), i18n.T("每行一条：域名=服务器", "One per line: domain=server")),
			pfText("fakeIpRange", i18n.T("Fake IP 地址段", "Fake IP range")),
			pfText("fakeIpRangeV6", i18n.T("IPv6 Fake-IP 网段", "IPv6 Fake-IP range")),
			pfLines("fakeIpFilter", i18n.T("Fake IP 例外", "Fake IP exceptions"), ""),
			pfLines("hosts", "Hosts", i18n.T("每行一条：域名=IP", "One per line: domain=IP")),
			pfFlag("respectRules", i18n.T("DNS 请求也按规则走", "Route DNS requests by rules"), ""),
			pfFlag("useHosts", i18n.T("使用 Hosts", "Use Hosts"), ""),
			pfFlag("useSystemHosts", i18n.T("使用系统 Hosts", "Use system Hosts"), ""),
			pfFlag("preferH3", i18n.T("优先 DoH/3", "Prefer DoH/3"), ""),
		}},
		{i18n.T("域名嗅探", "Domain sniffing"), []phoneField{
			pfFlag("sniff", i18n.T("域名嗅探", "Domain sniffing"), i18n.T("从流量本身读出域名", "Read the domain from the traffic itself")),
			pfLines("sniffHttp", i18n.T("HTTP 端口", "HTTP ports"), ""),
			pfLines("sniffTls", i18n.T("TLS 端口", "TLS ports"), ""),
			pfLines("sniffQuic", i18n.T("QUIC 端口", "QUIC ports"), ""),
			pfFlag("sniffOverride", i18n.T("用嗅探结果覆盖目标", "Override the target with the sniffed domain"), ""),
			pfFlag("sniffForceDnsMapping", i18n.T("嗅探 DNS 映射的连接", "Sniff DNS-mapped connections"), ""),
			pfFlag("sniffParsePureIp", i18n.T("嗅探纯 IP 连接", "Sniff IP-only connections"), ""),
			pfLines("sniffSkip", i18n.T("跳过这些域名", "Skip these domains"), ""),
		}},
		{i18n.T("Geo 数据", "Geo data"), []phoneField{
			pfFlag("geoAutoUpdate", i18n.T("自动更新", "Auto update"), ""),
			pfNum("geoUpdateInterval", i18n.T("更新间隔", "Update interval"), hour, ""),
			pfText("geoipUrl", i18n.T("GeoIP 地址", "GeoIP URL")),
			pfText("geositeUrl", i18n.T("GeoSite 地址", "GeoSite URL")),
			pfText("mmdbUrl", i18n.T("MMDB 地址", "MMDB URL")),
		}},
	}
}

// phoneSettingsMap is s as its file has it, key by key.
func phoneSettingsMap(s settings.Settings) map[string]any {
	b, _ := json.Marshal(s)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	if m["ipv6"] == false { // Off is written as the false it was
		m["ipv6"] = "off"
	}
	return m
}

// shown is a setting's value as the page shows it, a field's text.
func (f phoneField) shown(v any) string {
	switch f.kind {
	case "bool":
		if v == true {
			return "1"
		}
		return ""
	case "int":
		if n, ok := v.(float64); ok {
			return strconv.FormatInt(int64(n), 10)
		}
		return ""
	case "list":
		var lines []string
		if l, ok := v.([]any); ok {
			for _, x := range l {
				lines = append(lines, fmt.Sprint(x))
			}
		}
		return strings.Join(lines, "\n")
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (pp *phonePanel) core(open string, s settings.Settings) string {
	m := phoneSettingsMap(s)
	var b strings.Builder
	for i, sec := range phoneFieldSections() {
		var in strings.Builder
		in.WriteString(`<input type="hidden" name="sec" value="` + strconv.Itoa(i) + `">`)
		for _, f := range sec.fields {
			v := f.shown(m[f.key])
			name := "f." + f.key
			label := f.title
			if f.unit != "" {
				label = fmt.Sprintf(i18n.T("%s（%s）", "%s (%s)"), f.title, f.unit)
			}
			switch f.kind {
			case "bool":
				chk := ""
				if v == "1" {
					chk = " checked"
				}
				in.WriteString(`<label class="check"><input type="checkbox" name="` + name + `" value="1"` + chk + `>` + he(f.title) + `</label>` + phNote(f.sub))
			case "int":
				in.WriteString(phField(name, label, v, "", "number", f.sub))
			case "pick":
				in.WriteString(phSelect(name, f.title, f.choices, v, ""))
			case "list":
				note := f.sub
				if note == "" {
					note = i18n.T("每行一条", "One per line")
				}
				in.WriteString(phArea(name, f.title, v, "", 5, note))
			default:
				in.WriteString(phField(name, f.title, v, "", "", f.sub))
			}
		}
		b.WriteString(`<h2>` + he(sec.title) + `</h2>` + phForm("core", "core", in.String(), fmt.Sprintf(i18n.T("保存「%s」", "Save %s"), sec.title)))
	}
	return phSection("core", i18n.T("内核选项", "Core options"), b.String(), i18n.T("只有改过的项会存", "Only what was changed is saved"), open == "core")
}

// ---- the forms ----

func (pp *phonePanel) submit(form url.Values) (string, bool) {
	ok := func(m string) (string, bool) { return m, false }
	no := func(m string) (string, bool) { return m, true }
	switch form.Get("do") {
	case "link":
		link, valid := cleanLink(form.Get("link"))
		if !valid {
			return no(i18n.T("这不是订阅链接或节点链接", "That isn't a subscription or node link"))
		}
		if err := pp.a.recvAddLink(link); err != nil {
			return no(fmt.Sprintf(i18n.T("没有添加：%s", "Not added: %s"), err))
		}
		return ok(i18n.T("已添加", "Added"))
	case "rename":
		id, name := form.Get("id"), strings.TrimSpace(form.Get("name"))
		if !slices.ContainsFunc(pp.a.snapshot().Providers, func(pv ProviderView) bool { return pv.ID == id }) {
			return no(i18n.T("这个 Provider 已经不在了", "That Provider is gone"))
		}
		if name == "" {
			return no(i18n.T("名字不能为空", "The name cannot be empty"))
		}
		if err := pp.a.renameProvider(id, name); err != nil {
			return no(fmt.Sprintf(i18n.T("没有改名：%s", "Not renamed: %s"), err))
		}
		return ok(fmt.Sprintf(i18n.T("已改名为「%s」", "Renamed to %s"), name))
	case "rules":
		return pp.addRules(form)
	case "set":
		return pp.importSet(form)
	case "setCancel":
		pp.mu.Lock()
		pp.config = nil
		pp.mu.Unlock()
		return ok(i18n.T("可以换一个链接了", "Send another link"))
	case "accent":
		hex := strings.ToUpper(strings.TrimSpace(form.Get("accent")))
		if hex == "" {
			if err := pp.a.updateSettings(func(s *settings.Settings) { s.Accent = settings.Defaults.Accent }); err != nil {
				return no(err.Error())
			}
			return ok(i18n.T("已回到默认颜色", "Back to the default color"))
		}
		if !strings.HasPrefix(hex, "#") {
			hex = "#" + hex
		}
		if !settings.ValidAccent(hex) || hex == "INK" {
			return no(i18n.T("主题色要写成 #RRGGBB", "The theme color must be #RRGGBB"))
		}
		if err := pp.a.updateSettings(func(s *settings.Settings) { s.Accent = hex }); err != nil {
			return no(err.Error())
		}
		return ok(fmt.Sprintf(i18n.T("主题色已改为 %s", "Theme color is now %s"), hex))
	case "core":
		return pp.saveCore(form)
	case "tailnet":
		if !recvAndroid || !canTailnet {
			break
		}
		return pp.saveTailnet(form)
	case "apps":
		if !recvAndroid {
			break
		}
		return pp.saveApps(form)
	}
	return no(i18n.T("不认识这个表单，请刷新页面", "That form isn't known. Reload the page."))
}

func (pp *phonePanel) addRules(form url.Values) (string, bool) {
	target := strings.Split(form.Get("target"), "\t")
	if len(target) != 2 || target[0] == "" {
		return i18n.T("先选要加到哪里", "Pick where to add them first"), true
	}
	var lines []string
	for _, x := range strings.Split(form.Get("rules"), "\n") {
		if x = strings.TrimSpace(x); x != "" {
			lines = append(lines, x)
		}
	}
	if len(lines) == 0 {
		return i18n.T("没有写规则", "No rules were written"), true
	}
	var failed []string
	added := 0
	for _, text := range lines {
		r, err := routes.ParseRule(form.Get("kind"), text, target[0])
		if err == nil {
			r.Service = target[1]
			_, err = pp.a.addRule(r)
		}
		if err != nil {
			failed = append(failed, fmt.Sprintf(i18n.T("%s：%s", "%s: %s"), text, err))
			continue
		}
		added++
	}
	if len(failed) == 0 {
		return fmt.Sprintf(i18n.T("已添加 %d 条规则", "Added %d rules"), added), false
	}
	return fmt.Sprintf(i18n.T("添加了 %d 条，%d 条没有添加", "Added %d, %d not added"), added, len(failed)) + "\n" + strings.Join(failed, "\n"), true
}

func (pp *phonePanel) importSet(form url.Values) (string, bool) {
	link, route := strings.TrimSpace(form.Get("link")), form.Get("route")
	if link == "" || route == "" {
		return i18n.T("写上规则集链接", "Write the rule set link"), true
	}
	link, err := provider.RuleSetSource(link) // the address inside Loon's link
	if err != nil {
		return err.Error(), true
	}
	src := ruleset.WithTarget(link, form.Get("target"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, err := pp.a.checkRuleSet(ctx, src)
	var ce *ruleset.ConfigError
	if errors.As(err, &ce) && len(ce.Targets) > 0 {
		cfg := &phoneConfig{link: link, route: route}
		for _, t := range ce.Targets {
			cfg.targets = append(cfg.targets, t.Name)
		}
		pp.mu.Lock()
		pp.config = cfg
		pp.mu.Unlock()
		return i18n.T("这是一份完整配置，选一个目标再导入", "This is a whole config: pick a target, then import"), false
	}
	if err != nil {
		return err.Error(), true
	}
	if len(c.Set.Rules) == 0 {
		return i18n.T("里面没有能用的规则", "It holds no usable rules"), true
	}
	if _, err := pp.a.importRuleSet(c, route); err != nil {
		return err.Error(), true
	}
	pp.mu.Lock()
	pp.config = nil
	pp.mu.Unlock()
	return fmt.Sprintf(i18n.T("已导入 %d 条规则", "Imported %d rules"), len(c.Set.Rules)), false
}

var phoneNumber = regexp.MustCompile(`^-?\d+$`)

func (pp *phonePanel) saveCore(form url.Values) (string, bool) {
	secs := phoneFieldSections()
	i, err := strconv.Atoi(form.Get("sec"))
	if err != nil || i < 0 || i >= len(secs) {
		return i18n.T("不认识这个表单，请刷新页面", "That form isn't known. Reload the page."), true
	}
	had := phoneSettingsMap(pp.a.settings.Get())
	patch := map[string]any{}
	for _, f := range secs[i].fields {
		raw := form.Get("f." + f.key)
		was := f.shown(had[f.key])
		// each compared as the page showed it, so what wasn't touched stays
		switch f.kind {
		case "bool":
			if (raw == "1") != (was == "1") {
				patch[f.key] = raw == "1"
			}
		case "int":
			t := strings.TrimSpace(raw)
			if t == was || t == "" && had[f.key] == nil {
				continue
			}
			if !phoneNumber.MatchString(t) {
				return fmt.Sprintf(i18n.T("「%s」要写数字", "%s must be a number"), f.title), true
			}
			n, _ := strconv.Atoi(t)
			patch[f.key] = n
		case "pick":
			if !slices.ContainsFunc(f.choices, func(c [2]string) bool { return c[0] == raw }) || raw == was {
				continue
			}
			patch[f.key] = raw
		case "list":
			list := []string{}
			for _, x := range strings.Split(raw, "\n") {
				if x = strings.TrimSpace(x); x != "" {
					list = append(list, x)
				}
			}
			if strings.Join(list, "\n") != was {
				patch[f.key] = list
			}
		default:
			if t := strings.TrimSpace(raw); t != was {
				patch[f.key] = t
			}
		}
	}
	if len(patch) == 0 {
		return i18n.T("没有改动", "Nothing changed"), false
	}
	b, _ := json.Marshal(patch)
	var bad error
	err = pp.a.updateSettings(func(s *settings.Settings) {
		next := s.Clone()
		if bad = json.Unmarshal(b, &next); bad == nil {
			*s = next
		}
	})
	if err = errors.Join(bad, err); err != nil {
		return fmt.Sprintf(i18n.T("没有保存：%s", "Not saved: %s"), err), true
	}
	return fmt.Sprintf(i18n.T("已保存 %d 项", "Saved %d"), len(patch)), false
}

// The longest a Tailscale field may be: a page on the LAN posts them, and
// the settings file keeps them.
const (
	recvHostMax   = 63 // a DNS label's
	recvURLMax    = 2048
	recvDomainMax = 253
	recvKeyMax    = 512
	// recvAppsMax is the most packages the list takes from the page, far
	// above a phone's apps.
	recvAppsMax = 1000
	// recvPackageMax is Android's longest package name.
	recvPackageMax = 255
	// recvSubnetsMax is the most networks the Tailscale form takes, and
	// recvSubnetMax the longest one ("255.255.255.255/32").
	recvSubnetsMax = 256
	recvSubnetMax  = 18
)

// recvPrintable says whether s has no control characters, which no field
// here holds.
func recvPrintable(s string) bool { return !strings.ContainsFunc(s, unicode.IsControl) }

// saveTailnet saves the Tailscale form as the app's Tailscale page does:
// another control server logs out (tailnetMoved), and the key is changed
// only when one is written or 清除 is checked.
func (pp *phonePanel) saveTailnet(form url.Values) (string, bool) {
	host := strings.TrimSpace(form.Get("hostname"))
	control := strings.TrimSpace(form.Get("controlUrl"))
	domain := strings.TrimSpace(form.Get("domain"))
	key := strings.TrimSpace(form.Get("authKey"))
	switch {
	case !recvPrintable(host + control + domain + key + strings.Join(recvSubnets(form), "")):
		return i18n.T("不认识这个表单，请刷新页面", "That form isn't known. Reload the page."), true
	case len(host) > recvHostMax: // what it may hold, Settings.Validate says
		return i18n.T("设备名只能用字母、数字和连字符", "The device name may only have letters, digits and hyphens"), true
	case len(control) > recvURLMax:
		return i18n.T("控制服务器要是 http 或 https 链接", "The control server must be an http or https link"), true
	case len(domain) > recvDomainMax:
		return i18n.T("MagicDNS 域名的写法不对，例如 tail.example.com", "Malformed MagicDNS domain: write it as tail.example.com"), true
	case len(key) > recvKeyMax:
		return i18n.T("auth key 太长", "The auth key is too long"), true
	case len(recvSubnets(form)) > recvSubnetsMax:
		return fmt.Sprintf(i18n.T("最多 %d 个子网", "At most %d subnets"), recvSubnetsMax), true
	}
	for _, x := range recvSubnets(form) {
		if len(x) > recvSubnetMax {
			return fmt.Sprintf(i18n.T("「%s」不是网段：写成 192.168.50.0/24 这样，单台设备写 /32", "%s isn't a network: write it as 192.168.50.0/24, or /32 for one device"), recvShort(x)), true
		}
	}
	id := newTailnetStateID()
	moved := false
	err := pp.a.updateSettings(func(s *settings.Settings) {
		was := s.Tailnet
		s.Tailnet = recvTailnet(form, was, host, control, domain, key)
		moved = tailnetMoved(was, &s.Tailnet, id)
	})
	if err != nil {
		return fmt.Sprintf(i18n.T("没有保存：%s", "Not saved: %s"), err), true
	}
	if moved {
		pp.a.tailnetForget(id)
	}
	return i18n.T("Tailscale 设置已保存", "Tailscale settings saved"), false
}

// recvTailnet is t with the Tailscale form's fields, trimmed: the
// switches only when the person changed them on the page (wasOn and
// wasAcceptRoutes are what the page showed, so a stale page doesn't flip
// them back), the key only when one is written or 清除 is checked, the
// subnets when the page had their field.
func recvTailnet(form url.Values, t settings.Tailnet, host, control, domain, key string) settings.Tailnet {
	if on := form.Get("on") == "1"; on != (form.Get("wasOn") == "1") {
		t.On = on
	}
	if on := form.Get("acceptRoutes") == "1"; on != (form.Get("wasAcceptRoutes") == "1") {
		t.AcceptRoutes = on
	}
	if _, ok := form["subnets"]; ok {
		t.Subnets = recvSubnets(form)
	}
	t.Hostname, t.ControlURL, t.Domain = host, control, domain
	switch {
	case key != "":
		t.AuthKey = key
	case form.Get("clearKey") == "1":
		t.AuthKey = ""
	}
	return t
}

// recvSubnets are the networks written in the Tailscale form, split as
// the apps' list is; Settings.Validate checks each.
func recvSubnets(form url.Values) []string {
	return slices.DeleteFunc(recvAppsSplit.Split(form.Get("subnets"), -1), func(x string) bool { return x == "" })
}

// recvAppsSplit is what separates package names in the list, as the
// Flutter app took them: spaces, lines, commas, 、.
var recvAppsSplit = regexp.MustCompile(`[\s,，、]+`)

// saveApps saves the list of apps that skip Bowel, in place of the one
// there. Every word must be a package name.
func (pp *phonePanel) saveApps(form url.Values) (string, bool) {
	var ids []string
	for _, x := range recvAppsSplit.Split(form.Get("apps"), -1) {
		if x == "" || slices.Contains(ids, x) {
			continue
		}
		if len(x) > recvPackageMax || !packageWholeRe.MatchString(x) {
			return fmt.Sprintf(i18n.T("「%s」不是包名，例如 com.example.app", "%s isn't a package name, as com.example.app"), recvShort(x)), true
		}
		ids = append(ids, x)
		if len(ids) > recvAppsMax {
			return fmt.Sprintf(i18n.T("最多 %d 个 App", "At most %d apps"), recvAppsMax), true
		}
	}
	if err := pp.a.updateSettings(func(s *settings.Settings) { s.VPNExcluded = ids }); err != nil {
		return fmt.Sprintf(i18n.T("没有保存：%s", "Not saved: %s"), err), true
	}
	if len(ids) == 0 {
		return i18n.T("所有 App 都走 Bowel", "Every app goes through Bowel"), false
	}
	return fmt.Sprintf(i18n.T("已保存，%d 个 App 不走 Bowel", "Saved: %d apps skip Bowel"), len(ids)), false
}

// recvShort is a word of the form as a message quotes it: not all of a
// long one.
func recvShort(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}
