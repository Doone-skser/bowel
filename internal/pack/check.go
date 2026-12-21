package pack

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/oboo/moho/internal/routes"
)

var (
	idRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$`)
	semverRe  = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`)
	releaseRe = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	regionRe  = regexp.MustCompile(`^[A-Z]{2}$`)
	bundleRe  = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
	packageRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
)

// The longest texts, in characters.
const (
	maxName   = 64
	maxNote   = 200
	maxAuthor = 64
	maxApp    = 255
)

// The fields of each part of a pack.
var (
	metaKeys    = []string{"$schema", "format", "id", "version", "minApp", "names", "name", "notes", "author", "homepage", "tags"}
	bodyKeys    = []string{"domains", "rulesets", "apps", "url"}
	topKeys     = slices.Concat(metaKeys, bodyKeys, []string{"policy", "group", "services"})
	serviceKeys = slices.Concat([]string{"id", "names", "name"}, bodyKeys)
	groupKeys   = []string{"names", "name", "policy"}
	policyKeys  = []string{"group", "lock", "strategy", "udp", "dns", "ipv6", "quic", "entry"}
	appKeys     = []string{"windows", "macos", "linux", "android"}
)

// excluded are fields a pack never has (§9.8, §2.3), and why.
var excluded = map[string]string{
	"proxies":         "a pack holds no nodes: nodes come only from your subscriptions",
	"nodes":           "a pack holds no nodes: nodes come only from your subscriptions",
	"proxy-groups":    "a pack holds no nodes: nodes come only from your subscriptions",
	"proxy-providers": "a pack holds no nodes: nodes come only from your subscriptions",
	"dns":             "a pack holds no DNS servers",
	"nameserver":      "a pack holds no DNS servers",
	"nameservers":     "a pack holds no DNS servers",
	"ports":           "a pack has no port rules (format 1): a wide one takes traffic that isn't the service's",
	"port":            "a pack has no port rules (format 1): a wide one takes traffic that isn't the service's",
	"script":          "a pack carries no scripts",
	"scripts":         "a pack carries no scripts",
	"rules":           "a pack is not a mihomo config: write sites under domains and rule sets under rulesets",
	"rule-providers":  "a pack is not a mihomo config: write sites under domains and rule sets under rulesets",
}

// builtinGroups are the template's groups a service pack may name.
var builtinGroups = []string{"ai", "media", "dev", "direct", "reject", "default"}

// shared are programs that carry many products' traffic (§9.10): a pack
// that takes one takes them all.
var shared = []string{
	// Hosts of other programs.
	"node", "node.exe", "python", "python3", "python.exe", "java", "java.exe", "javaw.exe", "svchost.exe",
	// Browsers.
	"chrome.exe", "msedge.exe", "firefox.exe", "brave.exe", "opera.exe", "iexplore.exe",
	"Google Chrome.app", "Safari.app", "Firefox.app", "Microsoft Edge.app", "Brave Browser.app", "Arc.app", "Opera.app",
	"chrome", "google-chrome", "chromium", "chromium-browser", "firefox", "brave", "msedge",
	"com.android.chrome", "org.mozilla.firefox", "com.microsoft.emmx", "com.brave.browser", "com.google.android.googlequicksearchbox",
	// Holders of many products.
	"WeChat.exe", "WeChat.app", "com.tencent.mm",
}

type checker struct {
	mode Mode
	out  []Finding
}

func (c *checker) err(path, format string, a ...any) {
	c.out = append(c.out, Finding{Path: path, Msg: fmt.Sprintf(format, a...)})
}

func (c *checker) warn(path, format string, a ...any) {
	c.out = append(c.out, Finding{Path: path, Msg: fmt.Sprintf(format, a...), Warn: true})
}

// strict is an error in the gallery and a warning elsewhere: what the
// confirmation shows apart, and the gallery refuses.
func (c *checker) strict(path, format string, a ...any) {
	if c.mode == Gallery {
		c.err(path, format, a...)
	} else {
		c.warn(path, format, a...)
	}
}

func join(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func idx(base string, i int) string { return fmt.Sprintf("%s[%d]", base, i) }

// known reports the fields of o not in keys: an excluded one with why.
func (c *checker) known(path string, o map[string]any, keys []string) {
	var unknown []string
	for k := range o {
		if !slices.Contains(keys, k) {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		if why, ok := excluded[k]; ok {
			c.err(join(path, k), "%s", why)
			continue
		}
		c.err(join(path, k), "unknown field (known: %s)", strings.Join(keys, ", "))
	}
}

// mapping is v as a mapping, reporting it when it isn't one.
func (c *checker) mapping(path string, v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		c.err(path, "must be a mapping of fields")
	}
	return m, ok
}

// list is v as a list, reporting it when it isn't one.
func (c *checker) list(path string, v any) ([]any, bool) {
	l, ok := v.([]any)
	if !ok {
		c.err(path, "must be a list")
	}
	return l, ok
}

// str is v as a string, reporting it when it isn't one or is empty.
func (c *checker) str(path string, v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		c.err(path, "must be a string, in quotes if it reads as a number")
		return "", false
	}
	if strings.TrimSpace(s) == "" {
		c.err(path, "must not be empty")
		return "", false
	}
	return s, true
}

func (c *checker) boolean(path string, v any) *bool {
	b, ok := v.(bool)
	if !ok {
		c.err(path, "must be true or false")
		return nil
	}
	return &b
}

// oneOf is v as one of choices.
func (c *checker) oneOf(path string, v any, choices ...string) string {
	s, ok := v.(string)
	if !ok || !slices.Contains(choices, s) {
		c.err(path, "must be %s", strings.Join(choices, " or "))
		return ""
	}
	return s
}

// integer is v as a whole number.
func integer(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case uint64:
		if n <= math.MaxInt32 {
			return int(n), true
		}
	case float64:
		if n == math.Trunc(n) && math.Abs(n) <= math.MaxInt32 {
			return int(n), true
		}
	case json.Number:
		if i, err := n.Int64(); err == nil && i <= math.MaxInt32 && i >= math.MinInt32 {
			return int(i), true
		}
	}
	return 0, false
}

func (c *checker) pack(o map[string]any) *Pack {
	p := &Pack{Format: Format}
	c.known("", o, topKeys)
	if v, ok := o["format"]; ok {
		switch n, ok := integer(v); {
		case !ok:
			c.err("format", "must be a whole number: %d", Format)
		case n > Format:
			c.err("format", "format %d is newer than this Bowel reads (%d): update Bowel", n, Format)
		case n != Format:
			c.err("format", "format %d is unknown: it is %d", n, Format)
		}
	}
	p.ID = c.id("id", o, c.mode == Gallery)
	p.Version = c.version("version", o, semverRe, c.mode == Gallery, "a semantic version like 1.2.0")
	p.MinApp = c.version("minApp", o, releaseRe, false, "a version of Bowel like 0.6.0")
	p.Names = c.names("", o, true)
	if v, ok := o["notes"]; ok {
		p.Notes = c.text("notes", v, maxNote)
	}
	if v, ok := o["author"]; ok {
		if s, ok := c.str("author", v); ok {
			if utf8.RuneCountInString(s) > maxAuthor {
				c.err("author", "longer than %d characters", maxAuthor)
			}
			p.Author = s
		}
	}
	if v, ok := o["homepage"]; ok {
		p.Homepage = c.webLink("homepage", v)
	}
	if v, ok := o["tags"]; ok {
		p.Tags = c.tags("tags", v)
	}

	if g, ok := o["group"]; ok {
		for _, k := range append(slices.Clone(bodyKeys), "policy") {
			if _, ok := o[k]; ok {
				c.err(k, "a group pack's services have %s, not the pack: move it into one of services, or take out group to make a service pack", k)
			}
		}
		p.Group = c.group("group", g)
		v, ok := o["services"]
		if !ok {
			c.err("services", "missing: a group pack holds services")
			return p
		}
		l, ok := c.list("services", v)
		if !ok {
			return p
		}
		if len(l) == 0 {
			c.err("services", "a group pack holds at least one service")
		}
		if len(l) > MaxServices {
			c.err("services", "%d services, more than a pack's %d", len(l), MaxServices)
		}
		seen := map[string]int{}
		for i, sv := range l {
			s := c.service(idx("services", i), sv)
			if s.ID != "" {
				if j, dup := seen[s.ID]; dup {
					c.err(join(idx("services", i), "id"), "%q is services[%d]'s id too: each service's id is its own", s.ID, j)
				} else {
					seen[s.ID] = i
				}
			}
			p.Services = append(p.Services, s)
		}
		return p
	}

	if _, ok := o["services"]; ok {
		c.err("services", "services come with a group: add group to make a group pack, or take out services")
	}
	s := c.body("", o)
	s.ID, s.Names = p.ID, p.Names
	p.Services = []Service{s}
	if v, ok := o["policy"]; ok {
		p.Policy = c.policy("policy", v, true)
		if p.Policy != nil && p.Policy.Entry == "window" && s.URL == "" {
			c.err("policy.entry", "window opens the service's url: add url")
		}
	}
	return p
}

// id reads the id field of o.
func (c *checker) id(path string, o map[string]any, required bool) string {
	v, ok := o["id"]
	if !ok {
		if required {
			c.err(path, "missing: an id of [a-z0-9-], 2-32 characters")
		}
		return ""
	}
	s, ok := c.str(path, v)
	if !ok {
		return ""
	}
	if !idRe.MatchString(s) {
		c.err(path, "%q: an id is [a-z0-9-], 2-32 characters, not starting or ending with -", s)
		return ""
	}
	return s
}

// tags are a pack's words for the gallery's filter: each [a-z0-9-] like
// an id, at most MaxTags, none twice.
func (c *checker) tags(path string, v any) []string {
	l, ok := c.list(path, v)
	if !ok {
		return nil
	}
	if len(l) > MaxTags {
		c.err(path, "%d tags: at most %d", len(l), MaxTags)
	}
	var out []string
	for i, t := range l {
		at := fmt.Sprintf("%s[%d]", path, i)
		s, ok := c.str(at, t)
		if !ok {
			continue
		}
		if !idRe.MatchString(s) {
			c.err(at, "%q: a tag is [a-z0-9-], 2-32 characters, like an id", s)
			continue
		}
		if slices.Contains(out, s) {
			c.err(at, "%q is there twice", s)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (c *checker) version(key string, o map[string]any, re *regexp.Regexp, required bool, what string) string {
	v, ok := o[key]
	if !ok {
		if required {
			c.err(key, "missing: %s", what)
		}
		return ""
	}
	s, ok := v.(string)
	if !ok {
		c.err(key, "%v is not %s: write it in quotes", v, what)
		return ""
	}
	if !re.MatchString(s) {
		c.err(key, "%q is not %s", s, what)
		return ""
	}
	return s
}

// names reads names, or a §9.8 file's name, of the part at path.
func (c *checker) names(path string, o map[string]any, required bool) Text {
	nv, hasNames := o["names"]
	n, hasName := o["name"]
	switch {
	case hasNames && hasName:
		c.err(join(path, "name"), "write names or name, not both")
	case hasName:
		if s, ok := c.str(join(path, "name"), n); ok {
			if utf8.RuneCountInString(s) > maxName {
				c.err(join(path, "name"), "longer than %d characters", maxName)
			}
			return Text{"zh": s}
		}
	case hasNames:
		return c.text(join(path, "names"), nv, maxName)
	case required:
		c.err(join(path, "names"), "missing: the name by language, as names: {zh: …, en: …}")
	}
	return nil
}

// text reads a Text: a word or a sentence by language.
func (c *checker) text(path string, v any, limit int) Text {
	m, ok := c.mapping(path, v)
	if !ok {
		return nil
	}
	t := Text{}
	for _, l := range sortedKeys(m) {
		if !slices.Contains(Langs, l) {
			c.err(join(path, l), "unknown language (known: %s)", strings.Join(Langs, ", "))
			continue
		}
		s, ok := c.str(join(path, l), m[l])
		if !ok {
			continue
		}
		if utf8.RuneCountInString(s) > limit {
			c.err(join(path, l), "longer than %d characters", limit)
		}
		t[l] = s
	}
	if len(m) > 0 && m["zh"] == nil && m["en"] == nil {
		c.err(path, "needs zh or en, which the other languages fall back to")
	}
	if len(m) == 0 {
		c.err(path, "is empty")
	}
	return t
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// group reads a group pack's group.
func (c *checker) group(path string, v any) *Group {
	g := &Group{}
	m, ok := c.mapping(path, v)
	if !ok {
		return g
	}
	c.known(path, m, groupKeys)
	g.Names = c.names(path, m, true)
	if pv, ok := m["policy"]; ok {
		if q := c.policy(join(path, "policy"), pv, false); q != nil {
			g.Policy = *q
		}
	}
	return g
}

// service reads one of a group pack's services.
func (c *checker) service(path string, v any) Service {
	m, ok := c.mapping(path, v)
	if !ok {
		return Service{}
	}
	if _, ok := m["policy"]; ok {
		c.err(join(path, "policy"), "a group pack's services take no policy: the group's decides their exit")
	}
	c.known(path, m, append(slices.Clone(serviceKeys), "policy"))
	s := c.body(path, m)
	s.ID = c.id(join(path, "id"), m, true)
	s.Names = c.names(path, m, true)
	return s
}

// body reads what recognises a service, and the url it opens.
func (c *checker) body(path string, m map[string]any) Service {
	var s Service
	if v, ok := m["domains"]; ok {
		s.Domains = c.domains(join(path, "domains"), v)
	}
	if v, ok := m["rulesets"]; ok {
		s.RuleSets = c.ruleSets(join(path, "rulesets"), v)
	}
	if v, ok := m["apps"]; ok {
		s.Apps = c.apps(join(path, "apps"), v)
	}
	if v, ok := m["url"]; ok {
		s.URL = c.webLink(join(path, "url"), v)
	}
	_, d := m["domains"]
	_, r := m["rulesets"]
	_, a := m["apps"]
	if !d && !r && !a {
		where := path
		if where == "" {
			where = "domains"
		}
		c.err(where, "the service matches nothing: give it domains, rulesets or apps")
	}
	return s
}

func (c *checker) domains(path string, v any) []string {
	l, ok := c.list(path, v)
	if !ok {
		return nil
	}
	if len(l) > MaxSites {
		c.err(path, "%d sites, more than a service's %d: put the rest in a rule set", len(l), MaxSites)
	}
	var out []string
	seen := map[string]bool{}
	for i, e := range l {
		p := idx(path, i)
		s, ok := c.str(p, e)
		if !ok {
			continue
		}
		r, err := parseEntry(s)
		if err != nil {
			c.err(p, "%v", err)
			continue
		}
		text, _ := Rule(s)
		if seen[text] {
			c.warn(p, "%q is in the list already", s)
			continue
		}
		seen[text] = true
		if wholeCountry(r) {
			c.strict(p, "%q takes a whole country's sites or addresses, far more than one service's", s)
		}
		if r.Kind == routes.KindKeyword && utf8.RuneCountInString(r.Value) < MinKeyword {
			c.strict(p, "keyword %q is shorter than %d characters: it is in too many names", r.Value, MinKeyword)
		}
		out = append(out, s)
	}
	return out
}

func (c *checker) ruleSets(path string, v any) []string {
	l, ok := c.list(path, v)
	if !ok {
		return nil
	}
	if len(l) > MaxRuleSets {
		c.err(path, "%d rule sets, more than a service's %d", len(l), MaxRuleSets)
	}
	var out []string
	for i, e := range l {
		p := idx(path, i)
		s, ok := c.str(p, e)
		if !ok {
			continue
		}
		u, err := url.Parse(s)
		switch {
		case err != nil || u.Scheme == "" || u.Host == "":
			c.err(p, "%q: a rule set is an HTTPS link; a pack can't name a file on this computer", s)
			continue
		case u.Scheme != "https":
			c.err(p, "%q: only HTTPS links", s)
			continue
		}
		raw, changed, err := RawLink(s)
		if err != nil {
			c.err(p, "%q: %v", s, err)
			continue
		}
		if changed {
			c.warn(p, "a page, not the file: read as %s", raw)
		}
		if slices.Contains(out, raw) {
			c.warn(p, "%q is in the list already", s)
			continue
		}
		out = append(out, raw)
	}
	return out
}

// webLink reads an http or https link to a page.
func (c *checker) webLink(path string, v any) string {
	s, ok := c.str(path, v)
	if !ok {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		c.err(path, "%q is not an http or https link", s)
		return ""
	}
	return s
}

func (c *checker) apps(path string, v any) Apps {
	var a Apps
	m, ok := c.mapping(path, v)
	if !ok {
		return a
	}
	if _, ok := m["ios"]; ok {
		c.err(join(path, "ios"), "iOS can't tell which app opened a connection: no rule can name one")
		delete(m, "ios")
	}
	c.known(path, m, appKeys)
	for _, k := range sortedKeys(m) {
		if !slices.Contains(appKeys, k) {
			continue
		}
		p := join(path, k)
		l, ok := c.list(p, m[k])
		if !ok {
			continue
		}
		if len(l) > MaxApps {
			c.err(p, "%d apps, more than a service's %d on one platform", len(l), MaxApps)
		}
		var names []string // to tell repeats, in lower case
		for i, e := range l {
			ep := idx(p, i)
			var name string
			switch k {
			case "macos":
				ma, ok := c.macApp(ep, e)
				if !ok {
					continue
				}
				a.MacOS = append(a.MacOS, ma)
				name = ma.Name
			case "android":
				s, ok := c.str(ep, e)
				if !ok {
					continue
				}
				if !packageRe.MatchString(s) {
					c.err(ep, "%q is not an Android package name, as com.example.app", s)
					continue
				}
				a.Android = append(a.Android, s)
				name = s
			default:
				s, ok := c.program(ep, e)
				if !ok {
					continue
				}
				if k == "windows" && !strings.HasSuffix(strings.ToLower(s), ".exe") {
					c.warn(ep, "%q: a program on Windows is named with .exe", s)
				}
				if k == "windows" {
					a.Windows = append(a.Windows, s)
				} else {
					a.Linux = append(a.Linux, s)
				}
				name = s
			}
			if slices.Contains(names, strings.ToLower(name)) {
				c.warn(ep, "%q is in the list already", name)
			}
			names = append(names, strings.ToLower(name))
			if slices.ContainsFunc(shared, func(s string) bool { return strings.EqualFold(s, name) }) {
				c.warn(ep, "%q carries many products' traffic, and the service would take all of it", name)
			}
		}
	}
	return a
}

// program reads a program's name: no path, as rules name them.
func (c *checker) program(path string, v any) (string, bool) {
	s, ok := c.str(path, v)
	if !ok {
		return "", false
	}
	bad := strings.ContainsFunc(s, func(r rune) bool { return r == '/' || r == '\\' || r == ',' || r < ' ' || r == 0x7f })
	if bad || s == "." || s == ".." || len(s) > maxApp || strings.TrimSpace(s) != s {
		c.err(path, "%q is not a program's name: write the name alone, without its folder", s)
		return "", false
	}
	return s, true
}

// macApp reads a macOS application: its name, or {name, id}.
func (c *checker) macApp(path string, v any) (MacApp, bool) {
	if _, ok := v.(string); ok {
		s, ok := c.program(path, v)
		return MacApp{Name: s}, ok
	}
	m, ok := v.(map[string]any)
	if !ok {
		c.err(path, "must be an app's name, or {name, id}")
		return MacApp{}, false
	}
	c.known(path, m, []string{"name", "id"})
	nv, ok := m["name"]
	if !ok {
		c.err(join(path, "name"), "missing: the app's name, as ChatGPT.app")
		return MacApp{}, false
	}
	name, ok := c.program(join(path, "name"), nv)
	if !ok {
		return MacApp{}, false
	}
	a := MacApp{Name: name}
	if iv, ok := m["id"]; ok {
		id, ok := c.str(join(path, "id"), iv)
		if !ok {
			return MacApp{}, false
		}
		if !bundleRe.MatchString(id) {
			c.err(join(path, "id"), "%q is not a bundle id, as com.example.app", id)
			return MacApp{}, false
		}
		a.ID = id
	}
	return a, true
}

// policy reads a policy; withGroup says whether it may name a group: a
// service pack's may, a group pack's group's is its own.
func (c *checker) policy(path string, v any, withGroup bool) *Policy {
	m, ok := c.mapping(path, v)
	if !ok {
		return nil
	}
	if _, ok := m["group"]; ok && !withGroup {
		c.err(join(path, "group"), "a group pack always makes its own group")
		delete(m, "group")
	}
	c.known(path, m, policyKeys)
	q := &Policy{}
	for _, k := range sortedKeys(m) {
		p, v := join(path, k), m[k]
		switch k {
		case "group":
			s, ok := c.str(p, v)
			if !ok {
				break
			}
			if s != "new" && !slices.Contains(builtinGroups, s) {
				c.strict(p, "%q is neither new nor a built-in group (%s): the import will ask which group", s, strings.Join(builtinGroups, ", "))
			}
			q.Group = s
		case "lock":
			q.Lock = c.boolean(p, v)
		case "udp":
			q.UDP = c.boolean(p, v)
		case "strategy":
			q.Strategy = c.strategy(p, v)
		case "dns":
			q.DNS = c.oneOf(p, v, "node")
		case "ipv6":
			q.IPv6 = c.oneOf(p, v, "refuse")
		case "quic":
			q.QUIC = c.oneOf(p, v, "allow", "block")
		case "entry":
			q.Entry = c.oneOf(p, v, "tun", "window")
		}
	}
	if q.Lock != nil && *q.Lock {
		if q.DNS != "" {
			c.warn(join(path, "dns"), "lock: true does this already")
		}
		if q.IPv6 != "" {
			c.warn(join(path, "ipv6"), "lock: true does this already")
		}
	}
	if (q.Group == "direct" || q.Group == "reject") && q.Strategy != nil {
		c.warn(join(path, "strategy"), "the %s group takes no node: the strategy has no use", q.Group)
	}
	return q
}

// strategy reads {fixed: US}, {region: [US, JP]} or {order: [US, JP]}.
func (c *checker) strategy(path string, v any) *Strategy {
	m, ok := c.mapping(path, v)
	if !ok {
		return nil
	}
	c.known(path, m, []string{"fixed", "region", "order"})
	var modes []string
	for _, k := range []string{"fixed", "region", "order"} {
		if _, ok := m[k]; ok {
			modes = append(modes, k)
		}
	}
	if len(modes) != 1 {
		if len(m) > 0 && len(modes) == 0 {
			return nil // the unknown fields are reported
		}
		c.err(path, "one of fixed, region or order, as {fixed: US}")
		return nil
	}
	s := &Strategy{Mode: modes[0]}
	p := join(path, s.Mode)
	if s.Mode == "fixed" {
		code, ok := c.str(p, m["fixed"])
		if !ok || !c.region(p, code) {
			return nil
		}
		s.Regions = []string{code}
		return s
	}
	l, ok := c.list(p, m[s.Mode])
	if !ok {
		return nil
	}
	if len(l) == 0 {
		c.err(p, "names at least one region")
	}
	for i, e := range l {
		code, ok := c.str(idx(p, i), e)
		if !ok || !c.region(idx(p, i), code) {
			continue
		}
		if slices.Contains(s.Regions, code) {
			c.err(idx(p, i), "%s is in the list already", code)
			continue
		}
		s.Regions = append(s.Regions, code)
	}
	return s
}

// region checks a country's code.
func (c *checker) region(path, code string) bool {
	if !regionRe.MatchString(code) {
		c.err(path, "%q is not a country's two-letter code in capitals, as US", code)
		return false
	}
	return true
}
