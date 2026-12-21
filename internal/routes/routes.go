// Package routes is Moho's routing template: kinds of traffic and the rules
// that recognise them. Providers only supply nodes; every provider's nodes
// can serve every route (decision D1 of docs/product-ia.md).
package routes

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/oboo/moho/internal/i18n"
)

// Route is a kind of traffic and where it may go.
type Route struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Color   string `json:"color"`   // CSS custom property of its color
	Summary string `json:"summary"` // what it matches, for people
	// Rules are mihomo rules without their target, e.g. "DOMAIN-SUFFIX,openai.com".
	Rules []string `json:"-"`
	// Direct routes never use a node.
	Direct bool `json:"direct"`
	// Reject routes are Direct ones whose traffic is refused, not let out.
	Reject bool `json:"reject,omitempty"`

	// What Build adds, for the groups as the user has them.
	Label    string    `json:"-"` // the user's name for it; Name stays the mihomo group's
	Custom   bool      `json:"-"` // made by the user
	Policy   Policy    `json:"-"`
	Services []Service `json:"-"`
	// Locked is the exit lock (GroupConf.Locked): a node, or REJECT.
	Locked bool `json:"-"`
	// Pack is the id of the group pack it is the group of (GroupConf.Pack).
	Pack string `json:"-"`
	// Below, on the default route, is the provider whose config takes what
	// no rule of bowel's matched (Plan.Below): the route then has no nodes
	// of its own and stands for where that config sends the rest.
	Below string `json:"-"`
	// CoreName is its mihomo group's name where Name is taken, by a group
	// or node of the config below; "" is Name.
	CoreName string `json:"-"`
}

// Lockable says whether group id can have the exit lock: the groups that
// choose between a node and going direct, but for the default one, whose
// lock would be the whole machine's.
func Lockable(id string) bool { return ChoosesExit(id) && id != Default }

// AnyLocked says whether one of the routes has the exit lock.
func AnyLocked(all []Route) bool {
	return slices.ContainsFunc(all, func(r Route) bool { return r.Locked })
}

// Default is the route that takes what no rule matched.
const Default = "default"

// defaultGroup is the default route's mihomo group. The interface calls the
// route 其他流量 (Title); this name stays, since it is what the core
// remembers the selector by.
const defaultGroup = "默认"

// Reject is the route whose traffic is refused.
const Reject = "reject"

// Group is the name of a route's mihomo group; Auto that of its automatic
// (fastest + failover) group.
func Group(r Route) string { return cmp.Or(r.CoreName, r.Name) }
func Auto(r Route) string  { return Group(r) + "·自动" }

// ApartFrom gives every route whose group, or a helper group of it, has a
// name in taken another one for the core (CoreName). What people read stays.
func ApartFrom(all []Route, taken func(name string) bool) {
	for i := range all {
		r := &all[i]
		clash := func() bool {
			return taken(Group(*r)) || taken(Auto(*r)) || taken(Backup(*r))
		}
		for n := 1; clash(); n++ {
			r.CoreName = r.Name + " (Bowel)"
			if n > 1 {
				r.CoreName = fmt.Sprintf("%s (Bowel %d)", r.Name, n)
			}
		}
	}
}

// Backup is the name of a route's ordered fallback group, and BackupStep
// that of its i'th place: mihomo keeps a provider's own order inside a
// group, so each place is a group of one node.
func Backup(r Route) string            { return Group(r) + "·备用" }
func BackupStep(r Route, i int) string { return fmt.Sprintf("%s·备用·%d", Group(r), i+1) }

// Internal says whether name is one of a route's helper groups.
func Internal(r Route, name string) bool { return strings.HasPrefix(name, Group(r)+"·") }

// NodeGroups says whether the core has groups of nodes for r. The default
// route keeps its own while it goes direct: global mode still uses them.
func (r Route) NodeGroups() bool {
	if r.Below != "" {
		return false
	}
	return !r.Direct && !r.Follows() || r.ID == Default && r.Policy.Direct
}

// Follows says whether r leaves by whatever the default route uses now
// (Policy.Follow): it has a group of its own in the core holding the
// default route's group, or DIRECT while that goes direct, and is Direct
// then too.
func (r Route) Follows() bool {
	return r.Policy.Follow && !r.Policy.Direct && !r.Locked && CanFollow(r.ID)
}

// BlocksQUIC says whether r's UDP 443 is refused (Policy.BlockQUIC): only
// while it goes out by a node, its own or the default route's when it
// follows that one. Direct QUIC is let be, and 直连 and 拦截 have no node.
func (r Route) BlocksQUIC() bool {
	return r.Policy.BlockQUIC && !r.Direct && ChoosesExit(r.ID)
}

// OwnExit says whether a route that goes direct by the user's choice keeps
// a group of its own in the core, holding DIRECT alone: the core then names
// the group for its connections, as it does for one that uses nodes. The
// default route has none, since MATCH is the rule that says whose they are.
func (r Route) OwnExit() bool { return r.Policy.Direct && r.ID != Default && ChoosesExit(r.ID) }

// Title is a route's name as the interface shows it. Name stays the
// mihomo group's, in Chinese, so that configs and choices keep across a
// change of language.
func Title(r Route) string {
	if r.Label != "" {
		return r.Label
	}
	if en, ok := titleEn[r.ID]; ok {
		if r.ID == Default && r.Name == defaultGroup {
			return i18n.T("其他流量", en)
		}
		return i18n.T(r.Name, en)
	}
	return r.Name
}

// Describe is a route's Summary as the interface shows it.
func Describe(r Route) string {
	if en, ok := summaryEn[r.Summary]; ok {
		return i18n.T(r.Summary, en)
	}
	return r.Summary
}

var titleEn = map[string]string{Default: "Other", "ai": "AI", "media": "Streaming", "dev": "Dev", "direct": "Direct", Reject: "Block"}

var summaryEn = map[string]string{
	"没命中任何规则的流量":                              "Traffic no rule matched",
	"OpenAI · Claude · Gemini · Perplexity 等": "OpenAI · Claude · Gemini · Perplexity and more",
	"YouTube · Netflix · Spotify · Disney+ 等": "YouTube · Netflix · Spotify · Disney+ and more",
	"GitHub · npm · Docker · PyPI · Go 等":     "GitHub · npm · Docker · PyPI · Go and more",
	"国内网站 · 局域网":                              "Mainland China sites · LAN",
	"命中规则的连接会被拒绝":                             "Connections matching its rules are refused",
}

// Template returns the routes in the order their rules apply; the default
// route comes first for display, its rule (MATCH) last. 拦截 is first, so
// that what the user blocks stays blocked whatever else would take it, and
// 直连, whose lists are broad, last before the default route.
func Template() []Route {
	return []Route{
		{ID: Default, Name: defaultGroup, Color: "--r-default", Summary: "没命中任何规则的流量"},
		{ID: Reject, Name: "拦截", Color: "--r-reject", Summary: "命中规则的连接会被拒绝", Direct: true, Reject: true},
		{ID: "ai", Name: "AI 服务", Color: "--r-ai", Summary: "OpenAI · Claude · Gemini · Perplexity 等", Rules: builtinRules("ai")},
		{ID: "media", Name: "流媒体", Color: "--r-media", Summary: "YouTube · Netflix · Spotify · Disney+ 等", Rules: builtinRules("media")},
		{ID: "dev", Name: "开发", Color: "--r-dev", Summary: "GitHub · npm · Docker · PyPI · Go 等", Rules: builtinRules("dev")},
		{ID: "direct", Name: "直连", Color: "--r-direct", Summary: "国内网站 · 局域网", Direct: true, Rules: builtinRules("direct")},
	}
}

// Count is the number of rules, MATCH included.
func Count(rs []Route) int {
	n := 1
	for _, r := range rs {
		n += len(r.Rules)
	}
	return n
}

// Target is a site a route is tested against.
type Target struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// MaxTargets is how many sites a route can be tested against. Each is a
// request through the node every few minutes.
const MaxTargets = 6

// DefaultTargets are the sites route id is tested against unless the user
// changes them, the first being the main target. The default route starts
// with the test URL of the settings, which is added by Settings.TargetsOf.
func DefaultTargets(id string) []Target {
	switch id {
	case Default:
		return []Target{{"Google", "https://www.google.com"}, {"GitHub", "https://github.com"}}
	case "ai":
		// The two APIs tell a refusal apart (Expected), which their web
		// pages don't: a node may be let into one and not the other.
		return []Target{{"OpenAI", "https://api.openai.com/v1/models"}, {"Claude", "https://api.anthropic.com/v1/models"}, {"Gemini", "https://gemini.google.com"}}
	case "media":
		return []Target{{"YouTube", "https://www.youtube.com/generate_204"}, {"Netflix", "https://www.netflix.com"},
			{"Spotify", "https://open.spotify.com"}, {"Disney+", "https://www.disneyplus.com"}}
	case "dev":
		// npm first: its registry answers everywhere a node can reach the
		// public internet, while raw.githubusercontent.com is turned away or
		// left unanswered on plenty of them.
		return []Target{{"npm", "https://registry.npmjs.org"}, {"GitHub Raw", "https://raw.githubusercontent.com"}, {"GitHub", "https://github.com"},
			{"Docker Hub", "https://registry-1.docker.io/v2/"}, {"PyPI", "https://pypi.org"}}
	}
	return nil
}

// refusing are the hosts of test sites that turn a request away for where
// it comes from before they ask who sent it, and the status they do it
// with: without a key, an exit they serve gets 401 (405 for a HEAD at
// Anthropic), one they don't gets 403 (issue 260).
var refusing = map[string]int{
	"api.openai.com":    403,
	"api.anthropic.com": 403,
}

// Expected is the statuses that make an answer from test site rawURL count
// as one, in the core's words (its expected-status), "" when any does. A
// site that refuses by its status is only reached through a node when it
// answers with another: the core then takes a node the site turns away as
// it takes a dead one, and the automatic group does not choose it.
func Expected(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	st, ok := refusing[strings.ToLower(u.Hostname())]
	if !ok {
		return ""
	}
	return fmt.Sprintf("100-%d/%d-599", st-1, st+1)
}

// ParseTarget makes a target of an address as typed: the scheme is optional,
// and the site's name, its host without "www.", stands for it.
func ParseTarget(input string) (Target, error) {
	s := strings.TrimSpace(input)
	if s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.ContainsAny(u.Host, " \t") {
		return Target{}, fmt.Errorf(i18n.T("测速站点要是 http 或 https 链接: %s", "A test site must be an http or https link: %s"), input)
	}
	return Target{Name: strings.TrimPrefix(u.Hostname(), "www."), URL: s}, nil
}

// ValidTargets says what is wrong with a list of targets for route id.
func ValidTargets(id string, list []Target) error {
	if id == "direct" || id == Reject { // the groups no node carries
		return fmt.Errorf(i18n.T("路由 %s 不能设置测速站点", "Route %s can't have test sites"), id)
	}
	if len(list) == 0 {
		return errors.New(i18n.T("至少要留一个测速站点", "Keep at least one test site"))
	}
	if len(list) > MaxTargets {
		return fmt.Errorf(i18n.T("一条路由最多 %d 个测速站点", "A route can have at most %d test sites"), MaxTargets)
	}
	for i, t := range list {
		if _, err := ParseTarget(t.URL); err != nil {
			return err
		}
		if t.Name == "" || !strings.Contains(t.URL, "://") {
			return fmt.Errorf(i18n.T("测速站点要是 http 或 https 链接: %s", "A test site must be an http or https link: %s"), t.URL)
		}
		if slices.ContainsFunc(list[:i], func(o Target) bool { return o.URL == t.URL }) {
			return fmt.Errorf(i18n.T("测速站点 %s 重复了", "Test site %s is there twice"), t.URL)
		}
	}
	return nil
}
