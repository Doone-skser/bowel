package core

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
	"gopkg.in/yaml.v3"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// Imported is the routing a complete Clash config brings with it: its nodes,
// groups and rules, and what those depend on. Everything else in such a
// config (ports, DNS, TUN, listeners, a controller, scripts) is Moho's to
// decide or none of the source's business, and is never used. Of that only
// the DNS lists are read at all (DNSFill), to be copied into the settings
// if the user asks.
//
// The nodes keep the names the source gave them and go at the top level of
// the runtime config. A group's `proxies:` can only name top-level proxies,
// not those of a proxy-provider, so the suffixed names of the provider's
// copy could not be used here; and with the names unchanged no reference
// has to be rewritten and a group's `filter` still means what it meant.
type Imported struct {
	Proxies        []map[string]any          `yaml:"proxies"`
	Groups         []map[string]any          `yaml:"proxy-groups"`
	Rules          []string                  `yaml:"rules"`
	SubRules       map[string][]string       `yaml:"sub-rules"`
	RuleProviders  map[string]map[string]any `yaml:"rule-providers"`
	ProxyProviders map[string]map[string]any `yaml:"proxy-providers"`
	// Unused are the parts of the config, of unusedKeys, that it has and
	// that are not used: someone who wrote them expects them to work.
	Unused []string `yaml:"-"`
	// DNS is what the config says of DNS that the settings have a place
	// for. It is not used either; it is there to be copied over when asked.
	DNS DNSFill `yaml:"-"`
}

// unusedKeys are the settings of a config that act on traffic, and that
// bowel has its own of instead: how names resolve, what listens, how
// traffic is taken in. In the order they are named in. The rest of what a
// config has beside its routing (its log level, a dashboard, a secret)
// changes nothing anyone would miss.
var unusedKeys = []string{"dns", "hosts", "sniffer", "tun", "listeners", "tunnels", "mixed-port", "port", "socks-port", "redir-port", "tproxy-port"}

// unused are the unusedKeys data has at its top level, switched on.
func unused(data []byte) []string {
	var top map[string]yaml.Node
	if yaml.Unmarshal(data, &top) != nil {
		return nil
	}
	var out []string
	for _, k := range unusedKeys {
		if v, ok := top[k]; ok && !switchedOff(k, &v) {
			out = append(out, k)
		}
	}
	return out
}

// switchedOff says whether a setting is there only to be off: empty, port
// 0, or dns, tun and sniffer without `enable: true`, as the core reads them.
func switchedOff(key string, n *yaml.Node) bool {
	switch n.Kind {
	case yaml.MappingNode:
		if key == "dns" || key == "tun" || key == "sniffer" {
			var m struct {
				Enable bool `yaml:"enable"`
			}
			return n.Decode(&m) != nil || !m.Enable
		}
		return len(n.Content) == 0
	case yaml.SequenceNode:
		return len(n.Content) == 0
	case yaml.ScalarNode:
		return n.Tag == "!!null" || n.Value == "0" || n.Value == "false"
	}
	return false
}

// builtinTargets exist in every core without being defined.
var builtinTargets = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL"}

// ParseImported reads the routing out of a provider's content. It gives nil
// and no error when the content has no groups (a list of nodes), and an
// error saying what is wrong when it has groups Moho cannot use.
//
// local stands in for the files the config's `type: file` proxy-providers
// name: it gives the files Moho itself keeps under a provider's name, and
// the path the config wrote is never read. A nil local has no such files.
func ParseImported(data []byte, local func(name string) []string) (*Imported, error) {
	var im Imported
	if err := yaml.Unmarshal(data, &im); err != nil || len(im.Groups) == 0 {
		return nil, nil // base64, node links, or nothing of the kind
	}
	if err := im.check(local); err != nil {
		return nil, err
	}
	im.Unused = unused(data)
	im.DNS = importedDNS(data)
	return &im, nil
}

// HasGroups says whether content defines groups at all, usable or not.
func HasGroups(data []byte) bool {
	var im struct {
		Groups []any `yaml:"proxy-groups"`
	}
	return yaml.Unmarshal(data, &im) == nil && len(im.Groups) > 0
}

func nameOf(m map[string]any) string {
	if v, ok := m["name"]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func stringsOf(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, fmt.Sprint(e))
	}
	return out
}

func on(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}

// check keeps only what the routing depends on and refuses what could not
// work, each with a reason a person can act on: the core would say much the
// same, but later and in its own words.
func (im *Imported) check(local func(name string) []string) error {
	if len(im.Rules) == 0 {
		return errors.New(i18n.T("这份配置有路由组，但没有规则", "This config has route groups but no rules"))
	}
	known := map[string]bool{}
	for _, n := range builtinTargets {
		known[n] = true
	}
	for _, list := range [][]map[string]any{im.Proxies, im.Groups} {
		for _, m := range list {
			n := nameOf(m)
			if n == "" {
				return errors.New(i18n.T("这份配置里有没有名字的节点或路由组", "This config has a node or route group without a name"))
			}
			if n == ProbeGroup {
				return fmt.Errorf(i18n.T("「%s」这个名字是 Bowel 自己用的", "The name %s is Bowel's own"), n)
			}
			known[n] = true
		}
	}

	usedProviders := map[string]bool{}
	for _, g := range im.Groups {
		name := nameOf(g)
		if GroupKind(g) == "relay" {
			// The core dropped this kind and refuses a config that has one.
			return fmt.Errorf(i18n.T("路由组「%s」是 relay 类型，内核已经不再支持：请在节点上改用 dialer-proxy", "Route group %s is a relay group, which the core no longer supports: use dialer-proxy on its nodes instead"), name)
		}
		members, uses := stringsOf(g["proxies"]), stringsOf(g["use"])
		allProxies := on(g, "include-all") || on(g, "include-all-proxies")
		allProviders := on(g, "include-all") || on(g, "include-all-providers")
		if len(members) == 0 && len(uses) == 0 && !allProxies && !allProviders {
			return fmt.Errorf(i18n.T("路由组「%s」里没有成员", "Route group %s has no members"), name)
		}
		for _, m := range members {
			if !known[m] {
				return fmt.Errorf(i18n.T("路由组「%s」引用的「%s」不存在", "Route group %s refers to %s, which isn't there"), name, m)
			}
		}
		for _, u := range uses {
			if _, ok := im.ProxyProviders[u]; !ok {
				return fmt.Errorf(i18n.T("路由组「%s」引用的节点来源「%s」不存在", "Route group %s refers to the provider %s, which isn't there"), name, u)
			}
			usedProviders[u] = true
		}
		if allProviders {
			for u := range im.ProxyProviders {
				usedProviders[u] = true
			}
		}
		for _, key := range []string{"filter", "exclude-filter"} {
			if _, err := filtersOf(g, key); err != nil {
				return fmt.Errorf(i18n.T("路由组「%s」的 %s 不是有效的正则表达式", "The %[2]s of route group %[1]s is not a valid regular expression"), name, key)
			}
		}
	}

	usedSets := map[string]bool{}
	checkRules := func(rules []string) error {
		for _, line := range rules {
			tp, payload, target := ruleParts(line)
			for _, set := range ruleSets(tp, payload) {
				if _, ok := im.RuleProviders[set]; !ok {
					return fmt.Errorf(i18n.T("规则「%s」引用的规则集不存在", "The rule %s refers to a rule set that isn't there"), line)
				}
				usedSets[set] = true
			}
			if tp == "SUB-RULE" {
				if _, ok := im.SubRules[target]; !ok {
					return fmt.Errorf(i18n.T("规则「%s」引用的子规则不存在", "The rule %s refers to a sub-rule that isn't there"), line)
				}
				continue
			}
			if target == "" || !known[target] {
				return fmt.Errorf(i18n.T("规则「%s」的目标不存在", "The target of rule %s isn't there"), line)
			}
		}
		return nil
	}
	if err := checkRules(im.Rules); err != nil {
		return err
	}
	for _, rules := range im.SubRules {
		if err := checkRules(rules); err != nil {
			return err
		}
	}

	var err error
	if im.RuleProviders, err = usableProviders(im.RuleProviders, usedSets, known, nil); err != nil {
		return err
	}
	im.ProxyProviders, err = usableProviders(im.ProxyProviders, usedProviders, known, local)
	return err
}

// MissingFile is why a config can't be used yet: its proxy-provider Name is
// a local file, and Moho keeps no local file under that name.
type MissingFile struct{ Name string }

func (e *MissingFile) Error() string {
	return fmt.Sprintf(i18n.T("「%[1]s」指向本地文件：添加一个名为「%[1]s」的本地文件 Provider 后就能使用", "%[1]s points at a local file: add a local file Provider named %[1]s to use it"), e.Name)
}

// usableProviders are the used ones of providers, as the core may read
// them. A remote one is the core's to download, to a place of its own
// choosing rather than one the source names. A local file can't come along:
// its path means something only on the machine the config was written on,
// and is never read. In its place goes the one file local has under the
// provider's name, if local is given: a file the user put there.
func usableProviders(all map[string]map[string]any, used map[string]bool, known map[string]bool, local func(name string) []string) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(all)) { // the same refusal each time
		p := all[name]
		if !used[name] {
			continue
		}
		q := maps.Clone(p)
		switch kind := strings.ToLower(fmt.Sprint(p["type"])); kind {
		case "http":
			delete(q, "path")
			delete(q, "path-in-bundle")
		case "inline":
		case "file":
			if local != nil {
				paths := local(name)
				if len(paths) == 0 {
					return nil, &MissingFile{Name: name}
				}
				if len(paths) > 1 {
					return nil, fmt.Errorf(i18n.T("有多个名为「%s」的本地文件 Provider，只能留一个", "More than one local file Provider is named %s; keep one"), name)
				}
				delete(q, "path-in-bundle")
				q["path"] = paths[0]
				break
			}
			return nil, fmt.Errorf(i18n.T("「%s」指向本地文件，这台机器上读不到，请改成链接或内联内容", "%s points at a local file, which can't be read here. Use a link or inline content"), name)
		default:
			return nil, fmt.Errorf(i18n.T("「%s」的类型 %s 不受支持", "%s has a type that isn't supported: %s"), name, kind)
		}
		if via, ok := p["proxy"]; ok && !known[fmt.Sprint(via)] {
			return nil, fmt.Errorf(i18n.T("「%s」下载时要用的「%v」不存在", "%s is to be downloaded through %v, which isn't there"), name, via)
		}
		out[name] = q
	}
	return out, nil
}

// ruleParts splits a rule the way the core does (RC.ParseRulePayload).
func ruleParts(line string) (tp, payload, target string) {
	item := strings.Split(line, ",")
	for i := range item {
		item[i] = strings.TrimSpace(item[i])
	}
	tp = strings.ToUpper(item[0])
	if len(item) < 2 {
		return tp, "", ""
	}
	switch tp {
	case "MATCH":
		target = item[1]
	case "NOT", "OR", "AND", "SUB-RULE", "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		target = item[len(item)-1]
		payload = strings.Join(item[1:len(item)-1], ",")
	default:
		payload = item[1]
		if len(item) > 2 {
			target = item[2]
		}
	}
	return tp, payload, target
}

// ruleSets are the rule sets a rule of type tp names: its own, or those of
// the rules it is made of, at any depth, the way the core reads AND, OR,
// NOT and a SUB-RULE's condition (rules/logic).
func ruleSets(tp, payload string) []string {
	switch tp {
	case "RULE-SET":
		return []string{payload}
	case "SUB-RULE":
		payload = "(" + payload + ")"
	case "AND", "OR", "NOT":
	default:
		return nil
	}
	var out []string
	for _, sub := range logicParts(payload) {
		t, rest, _ := strings.Cut(sub, ",")
		t, rest = strings.ToUpper(strings.TrimSpace(t)), strings.TrimSpace(rest)
		if t == "RULE-SET" {
			rest, _, _ = strings.Cut(rest, ",")
			rest = strings.TrimSpace(rest)
		}
		out = append(out, ruleSets(t, rest)...)
	}
	return out
}

// logicParts are the rules a logical rule's payload is made of, found as the
// core finds them: the outermost brackets within the payload's own. A
// payload the core would refuse has none.
func logicParts(payload string) []string {
	if !strings.HasPrefix(payload, "(") || !strings.HasSuffix(payload, ")") {
		return nil
	}
	type span struct{ start, end int }
	var open []int
	var spans []span
	for i, c := range payload {
		switch c {
		case '(':
			open = append(open, i)
		case ')':
			if len(open) == 0 {
				return nil
			}
			spans = append(spans, span{open[len(open)-1], i})
			open = open[:len(open)-1]
		}
	}
	if len(open) != 0 {
		return nil
	}
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	var out []string
	var taken []span
	for _, s := range spans {
		if s.start == 0 && s.end == len(payload)-1 {
			continue
		}
		if slices.ContainsFunc(taken, func(t span) bool { return t.start < s.start && t.end > s.end }) {
			continue
		}
		taken = append(taken, s)
		out = append(out, payload[s.start+1:s.end])
	}
	return out
}

func filtersOf(g map[string]any, key string) ([]*regexp2.Regexp, error) {
	s, _ := g[key].(string)
	if s == "" {
		return nil, nil
	}
	var out []*regexp2.Regexp
	for _, f := range strings.Split(s, "`") {
		re, err := regexp2.Compile(f, regexp2.None)
		if err != nil {
			return nil, err
		}
		out = append(out, re)
	}
	return out, nil
}

// Match is the target of the rule that takes what no other rule matched, ""
// when the source has none: the core then lets that traffic out directly.
func (im *Imported) Match() string {
	for _, line := range slices.Backward(im.Rules) {
		if tp, _, target := ruleParts(line); tp == "MATCH" {
			return target
		}
	}
	return ""
}

// Targets are what the rules send traffic to, sub-rules included, each once
// and in the order the rules first name them. MATCH's is not left out.
func (im *Imported) Targets() []string {
	var out []string
	seen := map[string]bool{}
	var walk func(rules []string, depth int)
	walk = func(rules []string, depth int) {
		for _, line := range rules {
			tp, _, target := ruleParts(line)
			if tp == "SUB-RULE" {
				if depth < 8 {
					walk(im.SubRules[target], depth+1)
				}
				continue
			}
			if target != "" && !seen[target] {
				seen[target] = true
				out = append(out, target)
			}
		}
	}
	walk(im.Rules, 0)
	return out
}

// RulesTo is how many of the rules, sub-rules included, send traffic to target.
func (im *Imported) RulesTo(target string) int {
	n := 0
	count := func(rules []string) {
		for _, line := range rules {
			if _, _, t := ruleParts(line); t == target {
				n++
			}
		}
	}
	count(im.Rules)
	for _, rules := range im.SubRules {
		count(rules)
	}
	return n
}

// Routes are im's routes: "this traffic goes that way", which is what a
// group is when rules point at it. MATCH's target is the default route, the
// one the exit, the map and the menu bar follow. The desktop and the phone
// both show these.
func (im *Imported) Routes() []routes.Route {
	match := im.Match()
	route := func(id, name string) routes.Route {
		return routes.Route{ID: id, Name: name, Summary: fmt.Sprintf(i18n.T("%d 条规则指向这里", "%d rules point here"), im.RulesTo(name))}
	}
	direct := func(id, name string, reject bool) routes.Route {
		r := route(id, name)
		r.Direct, r.Reject, r.Color = true, reject, "--r-direct"
		return r
	}
	var def routes.Route
	switch match {
	case "", "DIRECT":
		def = direct(routes.Default, "DIRECT", false)
		def.Label = i18n.T("其他流量", "Other")
	case "REJECT", "REJECT-DROP":
		def = direct(routes.Default, match, true)
		def.Label = i18n.T("其他流量", "Other")
	default:
		def = route(routes.Default, match)
	}
	out := []routes.Route{def}
	n, hasDirect, hasReject := 0, false, false
	for _, t := range im.Targets() {
		switch t {
		case match, "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL":
		case "DIRECT":
			hasDirect = true
		case "REJECT", "REJECT-DROP":
			hasReject = true
		default:
			n++
			out = append(out, route("g"+strconv.Itoa(n), t))
		}
	}
	if hasDirect {
		r := direct("direct", "DIRECT", false)
		r.Label = i18n.T("直连", "Direct")
		out = append(out, r)
	}
	if hasReject {
		r := direct(routes.Reject, "REJECT", true)
		r.Label = i18n.T("拦截", "Block")
		out = append(out, r)
	}
	return out
}

// GroupOf is the group called name.
func (im *Imported) GroupOf(name string) (map[string]any, bool) {
	i := slices.IndexFunc(im.Groups, func(g map[string]any) bool { return nameOf(g) == name })
	if i < 0 {
		return nil, false
	}
	return im.Groups[i], true
}

// GroupName is a group's name, GroupKind its type in the core's own words.
func GroupName(g map[string]any) string { return nameOf(g) }
func GroupKind(g map[string]any) string { return strings.ToLower(fmt.Sprint(g["type"])) }

// ProviderNames are the source's own node providers that are in use.
func (im *Imported) ProviderNames() []string {
	return slices.Sorted(maps.Keys(im.ProxyProviders))
}

// Downloads are how many of the source's own node providers the core
// downloads: all but the inline ones, whose nodes are in the source.
func (im *Imported) Downloads() int {
	n := 0
	for _, p := range im.ProxyProviders {
		if !strings.EqualFold(fmt.Sprint(p["type"]), "inline") {
			n++
		}
	}
	return n
}

// Inline says whether a node provider's nodes are in the config itself.
func Inline(p map[string]any) bool { return strings.EqualFold(fmt.Sprint(p["type"]), "inline") }

// Names says whether name is one of the config's own groups or nodes.
func (im *Imported) Names(name string) bool {
	is := func(m map[string]any) bool { return nameOf(m) == name }
	return slices.ContainsFunc(im.Groups, is) || slices.ContainsFunc(im.Proxies, is)
}

// RemoteHosts are the hosts the named providers of the source, of nodes or
// of rules, are downloaded from, each once.
func (im *Imported) RemoteHosts(names []string) []string {
	var out []string
	for _, n := range names {
		for _, all := range []map[string]map[string]any{im.ProxyProviders, im.RuleProviders} {
			s, _ := all[n]["url"].(string)
			if u, err := url.Parse(s); err == nil && u.Host != "" && !slices.Contains(out, u.Host) {
				out = append(out, u.Host)
			}
		}
	}
	return out
}

// Without takes the nodes the user removed from this config's Provider
// (#160) out of its routing too: out of its own proxies, out of every
// group's members, and out of the rules that send traffic straight to one,
// which go to REJECT instead: a removed node is no way out, and none is
// put in its place. A group it was all of falls back as an empty group
// does (runtimeGroups), so it doesn't quietly widen. The config's own
// proxy-providers aren't touched: their nodes aren't the Provider's.
func (im *Imported) Without(hidden []string) *Imported {
	if im == nil || len(hidden) == 0 {
		return im
	}
	gone := func(n string) bool { return slices.Contains(hidden, n) }
	out := *im
	out.Proxies = slices.DeleteFunc(slices.Clone(im.Proxies), func(p map[string]any) bool { return gone(nameOf(p)) })
	out.Groups = make([]map[string]any, len(im.Groups))
	for i, g := range im.Groups {
		g = maps.Clone(g)
		if list, ok := g["proxies"].([]any); ok {
			kept := slices.DeleteFunc(slices.Clone(list), func(m any) bool { return gone(fmt.Sprint(m)) })
			allProxies := on(g, "include-all") || on(g, "include-all-proxies")
			allProviders := on(g, "include-all") || on(g, "include-all-providers")
			if len(kept) == 0 && len(stringsOf(g["use"])) == 0 && !allProxies && !allProviders {
				fallback, _ := g["empty-fallback"].(string)
				if fallback == "" {
					fallback = "COMPATIBLE"
				}
				kept = []any{fallback}
			}
			g["proxies"] = kept
		}
		out.Groups[i] = g
	}
	retarget := func(rules []string) []string {
		res := make([]string, len(rules))
		for i, line := range rules {
			res[i] = line
			if _, _, target := ruleParts(line); gone(target) {
				res[i] = withRuleTarget(line, "REJECT")
			}
		}
		return res
	}
	out.Rules = retarget(im.Rules)
	if im.SubRules != nil {
		out.SubRules = make(map[string][]string, len(im.SubRules))
		for k, rules := range im.SubRules {
			out.SubRules[k] = retarget(rules)
		}
	}
	return &out
}

// WithoutInFile leaves hidden out of the config's `type: file`
// proxy-providers that read path: a local file Provider of Moho's that the
// config uses by name (ParseImported's local), whose removed nodes would
// otherwise come back through it. They join the provider's own
// exclude-filter as another backtick-separated part.
func (im *Imported) WithoutInFile(path string, hidden []string) *Imported {
	if im == nil || len(hidden) == 0 {
		return im
	}
	var out *Imported
	for name, p := range im.ProxyProviders {
		if !strings.EqualFold(fmt.Sprint(p["type"]), "file") || fmt.Sprint(p["path"]) != path {
			continue
		}
		if out == nil {
			c := *im
			c.ProxyProviders = maps.Clone(im.ProxyProviders)
			out = &c
		}
		q := maps.Clone(p)
		f := hiddenPattern(hidden)
		if old, _ := q["exclude-filter"].(string); old != "" {
			f = old + "`" + f
		}
		q["exclude-filter"] = f
		out.ProxyProviders[name] = q
	}
	if out == nil {
		return im
	}
	return out
}

// withRuleTarget is line with its target, where ruleParts finds it,
// replaced by target.
func withRuleTarget(line, target string) string {
	item := strings.Split(line, ",")
	tp := strings.ToUpper(strings.TrimSpace(item[0]))
	i := 2
	switch tp {
	case "MATCH":
		i = 1
	case "NOT", "OR", "AND", "SUB-RULE", "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		i = len(item) - 1
	}
	if i >= len(item) {
		return line
	}
	item[i] = target
	return strings.Join(item, ",")
}

// runtimeGroups are the groups as they go to the core. `include-all` and its
// kin mean every proxy and provider of the config, which would take in the
// nodes of Moho's own providers and the developer networks' outbounds; so
// they become the same lists, of the source's own. A group that is left
// empty falls back as the core would have made it.
//
// urls are the test URLs the user gave groups, by name. One that chooses
// its member by the core's tests is tested on its URL too: choosing by one
// address while its state is told by another, a group of nodes that only
// reach a private network would find them all dead and take the first. The
// statuses the config expects are those of its own URL, and go with it: any
// answer will do. A select group chooses nothing, and stays as written.
func (im *Imported) runtimeGroups(urls map[string]string) ([]any, error) {
	own := make([]string, 0, len(im.Proxies))
	for _, p := range im.Proxies {
		own = append(own, nameOf(p))
	}
	providers := im.ProviderNames()
	groups := make([]any, 0, len(im.Groups)+1)
	for _, g := range im.Groups {
		out := maps.Clone(g)
		allProxies := on(g, "include-all") || on(g, "include-all-proxies")
		allProviders := on(g, "include-all") || on(g, "include-all-providers")
		for _, k := range []string{"include-all", "include-all-proxies", "include-all-providers"} {
			delete(out, k)
		}
		if u := urls[nameOf(g)]; u != "" && choosesByTests(g) {
			delete(out, "expected-status")
			out["url"] = u
			expecting(out, u)
		}
		if allProviders {
			out["use"] = providers
		}
		if allProxies || allProviders {
			members := stringsOf(g["proxies"])
			if allProxies {
				filters, err := filtersOf(g, "filter")
				if err != nil {
					return nil, err
				}
				for _, n := range own {
					if !slices.Contains(members, n) && matchesAny(filters, n) {
						members = append(members, n)
					}
				}
			}
			if len(members) == 0 && !(allProviders && len(providers) > 0) {
				fallback, _ := g["empty-fallback"].(string)
				if fallback == "" {
					fallback = "COMPATIBLE"
				}
				members = []string{fallback}
			}
			if len(members) > 0 {
				out["proxies"] = members
			} else {
				delete(out, "proxies")
			}
		}
		groups = append(groups, out)
	}
	return groups, nil
}

// choosesByTests says whether the core chooses among group g's members by
// how they do on its test URL.
func choosesByTests(g map[string]any) bool {
	return slices.Contains([]string{"url-test", "fallback", "load-balance"}, GroupKind(g))
}

func matchesAny(filters []*regexp2.Regexp, name string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, re := range filters {
		if ok, _ := re.MatchString(name); ok {
			return true
		}
	}
	return false
}

// importedRules are the source's rules behind the developer networks' own.
// Outside rule mode the list is reduced as rulesFor does: the way to this
// machine's own networks stays and the rest goes as the mode says.
func importedRules(mode string, dev devnet.Overlay, source, stun []string) []string {
	var own []string
	for _, r := range dev.Rules {
		own = append(own, withTarget(r.Text, r.Target))
	}
	switch {
	case dev.Empty() || mode == "rule":
		return slices.Concat(own, stun, source)
	case mode == "global":
		return append(own, "MATCH,GLOBAL")
	}
	return append(own, "MATCH,DIRECT")
}
