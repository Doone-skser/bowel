package routes

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/oboo/moho/internal/i18n"
)

// The strategies of a route group.
const (
	ModeAuto  = "auto"  // the fastest node of a range, moving on when it fails
	ModeOrder = "order" // the first that works of an ordered list
	ModeFixed = "fixed" // one node, and nothing automatic
)

// Modes are the strategies, in the order the interface offers them.
var Modes = []string{ModeAuto, ModeOrder, ModeFixed}

// Policy is how a route group chooses its node. Each strategy keeps its
// settings while another is in use.
type Policy struct {
	// Mode is empty until the core has said what the group was on before
	// this field existed (see App.adoptSelections); until then it acts as
	// ModeAuto.
	Mode      string   `json:"mode,omitempty"`
	Regions   []string `json:"regions,omitempty"`   // ModeAuto: country codes; none is all
	Providers []string `json:"providers,omitempty"` // ModeAuto: provider ids; none is all
	// ExceptProviders turns Providers around: the providers it lists are
	// left out and every other one is used, a provider added later too.
	ExceptProviders bool `json:"exceptProviders,omitempty"`
	// Nodes are the nodes picked by hand for ModeAuto, by their full names,
	// so that a pick outlives an update of its subscription as long as the
	// node keeps its name; none is every node Regions and Providers allow.
	// A range is all three at once.
	Nodes []string `json:"nodes,omitempty"`
	// ExceptNodes turns Nodes around: the nodes it lists are left out and
	// every other one Regions and Providers allow is used.
	ExceptNodes bool `json:"exceptNodes,omitempty"`
	// DownloadEvery makes ModeAuto choose by download speed instead of
	// delay: every so many hours the nodes of the range that answer
	// fastest download a test file, and the fastest download is used until
	// it fails. 0 chooses by delay alone.
	DownloadEvery int      `json:"downloadEvery,omitempty"`
	Order         []string `json:"order,omitempty"` // ModeOrder: node names, first preferred
	Fixed         string   `json:"fixed,omitempty"` // ModeFixed: a node name
	// Direct sends the group's traffic out without a node; on the default
	// route that is what no rule matched. The strategy stays, for when
	// this is turned off, and the default route's for global mode too.
	// 直连 and 拦截 never use a node and have no such choice (ChoosesExit).
	Direct bool `json:"direct,omitempty"`
	// Follow sends the group's traffic out by whatever the default route
	// uses now, a node or going direct (Route.Follows). The strategy stays,
	// for when this is turned off; Direct wins over it, and so does the
	// exit lock, which needs a node of the group's own.
	Follow bool `json:"follow,omitempty"`
	// BlockQUIC refuses the group's UDP 443, QUIC as browsers and most apps
	// send it, so that its sites fall back to TCP through its node
	// (docs/product-ia.md 9.4). It holds only while the group goes out by a
	// node (Route.BlocksQUIC); direct QUIC, and other groups', are let be.
	BlockQUIC bool `json:"blockQuic,omitempty"`
}

// DownloadEveries are the hours between the download tests of a group that
// chooses by download speed, as the interface offers them.
var DownloadEveries = []int{6, 12, 24}

// ByDownload says whether the group chooses its node by download speed.
func (p Policy) ByDownload() bool { return p.Mode == ModeAuto && p.DownloadEvery > 0 && !p.Follow }

// FromProvider says whether the automatic group may use the nodes of
// provider id.
func (p Policy) FromProvider(id string) bool {
	return len(p.Providers) == 0 || slices.Contains(p.Providers, id) != p.ExceptProviders
}

// Scoped says whether the automatic group picks from less than every node.
func (p Policy) Scoped() bool { return len(p.Regions) > 0 || len(p.Providers) > 0 || len(p.Nodes) > 0 }

// PicksAllow says whether a node may be picked for ModeAuto: none picked
// allows every one, and ExceptNodes leaves the listed ones out.
func (p Policy) PicksAllow(name string) bool {
	if len(p.Nodes) == 0 {
		return true
	}
	return slices.Contains(p.Nodes, name) != p.ExceptNodes
}

func (p Policy) clone() Policy {
	p.Regions, p.Providers, p.Nodes, p.Order = slices.Clone(p.Regions), slices.Clone(p.Providers), slices.Clone(p.Nodes), slices.Clone(p.Order)
	return p
}

// GroupConf is a route group as the user left it.
type GroupConf struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"` // what the user calls it; "" keeps a built-in's
	Policy Policy `json:"policy"`
	// Locked is the exit lock: the group's traffic leaves by a node or not
	// at all, whatever the mode, and while takeover is off too. Only the
	// groups Lockable allows keep it.
	Locked bool `json:"locked,omitempty"`
	// Pack makes it an installed group pack's group (internal/pack), by the
	// pack's id. Its name is then the pack's (PackInfo) until the user gives
	// it one, as a built-in's is the template's; PackName is the pack's when
	// imported, for when the file is gone.
	Pack     string `json:"pack,omitempty"`
	PackName string `json:"packName,omitempty"`
}

// ServiceConf is what differs from what Moho ships for a built-in service,
// or the whole of a service the user made.
type ServiceConf struct {
	ID       string   `json:"id"`
	Custom   bool     `json:"custom,omitempty"`
	Name     string   `json:"name,omitempty"`     // Custom
	Group    string   `json:"group,omitempty"`    // where it lives; "" is a built-in's own group
	Off      bool     `json:"off,omitempty"`      // switched off: its traffic falls through
	OffRules []string `json:"offRules,omitempty"` // a built-in's rules switched off
	// ResolveRules are a built-in's rules of addresses that look a name up
	// to match (UserRule.Resolve), by their text.
	ResolveRules []string `json:"resolveRules,omitempty"`
	// Source makes a Custom service a rule set: its rules come from this
	// link or file (internal/ruleset), and its id names the set.
	Source string `json:"source,omitempty"`
	// Keep has a built-in's rules count over a config below (Plan.Below),
	// where they would leave their traffic to it.
	Keep bool `json:"keep,omitempty"`
	// Pack makes a service an installed service pack's (internal/pack),
	// by the pack's id: its rules come from the pack's file (Packs), as a
	// built-in's come from the code, and OffRules, ResolveRules, Group and
	// Off are the user's changes to it, which outlive its updates. Name is
	// its name when imported, for when the file is gone. One of a group
	// pack's services has PackPartID for its id.
	Pack string `json:"pack,omitempty"`
	// Took are the rules the pack took from other services when it was
	// imported (Claim), which go back to them when it is removed.
	Took []Took `json:"took,omitempty"`
}

// Took is a rule a service pack took from another service: the rule,
// switched off there, by its text.
type Took struct {
	Service string `json:"service"`
	Rule    string `json:"rule"`
}

// Plan is what the user changed about routing. Built-in services stay in
// the code, so that what a new version ships arrives; only differences
// from them are kept.
type Plan struct {
	// Groups are every route group, in display order; empty until the
	// first change, when they are the template's.
	Groups   []GroupConf   `json:"groups,omitempty"`
	Services []ServiceConf `json:"services,omitempty"`
	// Seen are the template's groups when Groups was last saved, so that
	// one a later version ships is told from one the user deleted; empty
	// in a file from before it was kept, which stands for legacySeen.
	Seen []string `json:"seen,omitempty"`
	// Removed are the template's and the group packs' groups deleted lately,
	// newest last, as they were when deleted, so that RestoreGroup brings back their
	// settings too. It travels with the plan, so a backup restored on
	// another device carries it.
	Removed []RemovedGroup `json:"removed,omitempty"`
	// Below is the provider whose config's own groups and rules take what
	// no rule here matched, in place of the default route's strategy: the
	// two are used together, this plan first. "" is the default route's own.
	// The built-in services then leave their traffic to that config, but
	// for those the user moved or kept (ServiceConf.Keep) and the LAN.
	Below string `json:"below,omitempty"`
}

// RemovedGroup is a group as it was when deleted (Plan.Removed).
type RemovedGroup struct {
	Group GroupConf `json:"group"` // its name, policy and exit lock
	At    time.Time `json:"at"`    // when it was deleted
	// After is the group that was just before it in the list.
	After string `json:"after,omitempty"`
	// Handed are the rules of its 我添加的, each with the Route of the
	// group it was handed to; none when they were deleted along with it.
	Handed []UserRule `json:"handed,omitempty"`
	// Source and Gallery are where the pack of a group pack's group came
	// from (PackInfo), to import it again once it is uninstalled.
	Source  string `json:"source,omitempty"`
	Gallery string `json:"gallery,omitempty"`
}

// Title is the group's name as it was when deleted.
func (r RemovedGroup) Title() string {
	for _, t := range Template() {
		if t.ID == r.Group.ID {
			return Title(t)
		}
	}
	return cmp.Or(r.Group.Name, r.Group.PackName, r.Group.ID)
}

// Removed keeps at most this many groups, for at most this long.
const (
	MaxRemoved  = 20
	KeepRemoved = 90 * 24 * time.Hour
)

// Now is the time a group is deleted at; tests set it.
var Now = time.Now

// Clone is a deep copy.
func (p Plan) Clone() Plan {
	p.Groups, p.Services, p.Seen = slices.Clone(p.Groups), slices.Clone(p.Services), slices.Clone(p.Seen)
	for i := range p.Groups {
		p.Groups[i].Policy = p.Groups[i].Policy.clone()
	}
	p.Removed = slices.Clone(p.Removed)
	for i := range p.Removed {
		p.Removed[i].Group.Policy = p.Removed[i].Group.Policy.clone()
		p.Removed[i].Handed = slices.Clone(p.Removed[i].Handed)
	}
	for i := range p.Services {
		p.Services[i].OffRules = slices.Clone(p.Services[i].OffRules)
		p.Services[i].ResolveRules = slices.Clone(p.Services[i].ResolveRules)
		p.Services[i].Took = slices.Clone(p.Services[i].Took)
	}
	return p
}

// legacySeen is the template from before Seen was kept.
var legacySeen = []string{Default, "ai", "media", "dev", "direct", Reject}

func hasGroup(confs []GroupConf, id string) bool {
	return slices.ContainsFunc(confs, func(g GroupConf) bool { return g.ID == id })
}

// groups are the route groups as they stand: the template's until the first
// change, then the saved ones, with the groups the template has gained
// since before 直连, where a new group of the user's goes too.
func (p Plan) groups() []GroupConf {
	tpl := Template()
	confs := p.Groups
	if len(confs) == 0 {
		for _, t := range tpl {
			confs = append(confs, GroupConf{ID: t.ID})
		}
		return withFixed(confs)
	}
	seen := p.Seen
	if len(seen) == 0 {
		seen = legacySeen
	}
	for _, t := range tpl {
		if slices.Contains(seen, t.ID) || hasGroup(confs, t.ID) || fixedGroup(t.ID) {
			continue
		}
		confs = slices.Insert(slices.Clone(confs), newAt(confs), GroupConf{ID: t.ID})
	}
	return withFixed(confs)
}

func (p *Plan) ensure() {
	p.Groups = p.groups()
	var ids []string
	for _, t := range Template() {
		ids = append(ids, t.ID)
	}
	if !slices.Equal(ids, legacySeen) { // nothing to tell apart until the template grows
		p.Seen = ids
	}
}

// fixedGroups always exist and keep their names.
var fixedGroups = []string{Default, "direct", Reject}

func fixedGroup(id string) bool { return slices.Contains(fixedGroups, id) }

// Fixed says whether group id always exists and keeps its name.
func Fixed(id string) bool { return fixedGroup(id) }

// Movable says whether group id can be moved in the list: all but the
// default route, which takes what the others miss and so stays last.
func Movable(id string) bool { return id != Default }

// newAt is where a group that wasn't there goes in confs: after the last
// one that isn't fixed, so before 直连 and 拦截 while they are still at
// the end, and at the end once they have been moved up.
func newAt(confs []GroupConf) int {
	at := len(confs)
	for at > 0 && fixedGroup(confs[at-1].ID) {
		at--
	}
	if at == 0 { // only fixed groups: before 直连, as ever
		if i := slices.IndexFunc(confs, func(g GroupConf) bool { return g.ID == "direct" }); i >= 0 {
			return i
		}
		return len(confs)
	}
	return at
}

// ChoosesExit says whether group id chooses between a node and going
// direct: all but the two that never use one.
func ChoosesExit(id string) bool { return id != "direct" && id != Reject }

// CanFollow says whether group id can follow the default route: the groups
// that choose an exit, but for the default route itself.
func CanFollow(id string) bool { return ChoosesExit(id) && id != Default }

// withFixed is confs with the fixed groups it lacks, even if the file says
// otherwise or was saved before there was one, at the end.
func withFixed(confs []GroupConf) []GroupConf {
	for _, id := range fixedGroups {
		if !hasGroup(confs, id) {
			confs = append(slices.Clone(confs), GroupConf{ID: id})
		}
	}
	return confs
}

func (p *Plan) group(id string) *GroupConf {
	p.ensure()
	for i := range p.Groups {
		if p.Groups[i].ID == id {
			return &p.Groups[i]
		}
	}
	return nil
}

func (p *Plan) service(id string) *ServiceConf {
	for i := range p.Services {
		if p.Services[i].ID == id {
			return &p.Services[i]
		}
	}
	p.Services = append(p.Services, ServiceConf{ID: id})
	return &p.Services[len(p.Services)-1]
}

func (p Plan) findService(id string) ServiceConf {
	for _, s := range p.Services {
		if s.ID == id {
			return s
		}
	}
	return ServiceConf{}
}

// tidy forgets a built-in's entry once nothing differs.
func (p *Plan) tidy() {
	p.Services = slices.DeleteFunc(p.Services, func(s ServiceConf) bool {
		return !s.Custom && s.Pack == "" && s.Group == "" && !s.Off && !s.Keep && len(s.OffRules) == 0 && len(s.ResolveRules) == 0
	})
}

func builtinOf(id string) (builtin, bool) {
	for _, b := range builtins {
		if b.id == id {
			return b, true
		}
	}
	return builtin{}, false
}

// Build is the routing as it stands: every route group with its services
// and rules, built-ins merged with the user's changes. The routes' Rules
// are the live built-in rules; users are the user's own.
func Build(p Plan, users []UserRule) []Route {
	tpl := Template()
	confs := p.groups()
	out := make([]Route, 0, len(confs))
	builtinGroup := map[string]bool{}
	for _, g := range confs {
		r := Route{ID: g.ID, Name: g.ID, Custom: true}
		if i := slices.IndexFunc(tpl, func(t Route) bool { return t.ID == g.ID }); i >= 0 {
			r = tpl[i]
			r.Rules = nil
			builtinGroup[g.ID] = true
		}
		r.Label, r.Policy, r.Pack = g.Name, g.Policy.clone(), g.Pack
		if r.Policy.Mode == "" {
			r.Policy.Mode = ModeAuto
		}
		if g.Policy.Direct && ChoosesExit(g.ID) {
			r.Direct = true
		}
		r.Locked = g.Locked && Lockable(g.ID)
		if g.ID == Default && p.Below != "" {
			// Where the rest goes is the config's to say; the strategy
			// stays in the plan.
			r.Below, r.Direct, r.Policy = p.Below, false, Policy{Mode: ModeAuto}
		}
		out = append(out, r)
	}
	// A group pack's group goes by the pack's name, which changes with the
	// language and the pack's updates: numbered here while another has it.
	for i, g := range confs {
		if g.Pack != "" && g.Name == "" {
			out[i].Label = uniqueName(packGroupName(g), func(n string) bool { return groupTaken(out, g.ID, n) })
		}
	}
	if d := slices.IndexFunc(out, func(r Route) bool { return r.ID == Default }); d >= 0 {
		for i := range out {
			if out[i].Follows() {
				out[i].Direct = out[d].Direct
			}
		}
	}
	at := func(id string) int { return slices.IndexFunc(out, func(r Route) bool { return r.ID == id }) }
	moved := map[string]bool{}
	for _, b := range builtins {
		cf := p.findService(b.id)
		i := at(cmp.Or(cf.Group, b.group))
		if i < 0 {
			i = at(Default)
		}
		if out[i].ID != b.group {
			moved[out[i].ID], moved[b.group] = true, true
		}
		if cf.Off {
			moved[out[i].ID] = true
		}
		s := Service{ID: b.id, Name: b.name, Group: out[i].ID, Builtin: true, Off: cf.Off, Except: slices.Clone(b.except),
			Aside:   p.Below != "" && !cf.Off && !cf.Keep && b.id != lanService && out[i].ID == b.group,
			Changed: cf.Off || out[i].ID != b.group || len(cf.OffRules) > 0 || len(cf.ResolveRules) > 0}
		for _, text := range b.rules {
			r := ruleOf(text)
			r.Builtin, r.Off = true, slices.Contains(cf.OffRules, text)
			r.Resolve = Resolvable(r.Kind) && slices.Contains(cf.ResolveRules, text)
			s.Rules = append(s.Rules, r)
		}
		out[i].Services = append(out[i].Services, s)
	}
	for _, cf := range p.Services {
		if !cf.Custom {
			continue
		}
		i := at(cf.Group)
		if i < 0 {
			i = at(Default)
		}
		moved[out[i].ID] = true
		out[i].Services = append(out[i].Services, Service{ID: cf.ID, Name: cf.Name, Group: out[i].ID, Off: cf.Off, Source: cf.Source})
	}
	for _, cf := range p.Services {
		if cf.Pack == "" || cf.Custom {
			continue
		}
		i := at(cf.Group)
		if i < 0 {
			i = at(Default)
		}
		moved[out[i].ID] = true
		out[i].Services = append(out[i].Services, packService(cf, out[i].ID))
	}
	for i := range out {
		out[i].Services = append(out[i].Services, Service{ID: MineID(out[i].ID), Group: out[i].ID, Mine: true})
	}
	for _, u := range users {
		i := at(u.Route)
		if i < 0 {
			continue
		}
		list := out[i].Services
		j := slices.IndexFunc(list, func(s Service) bool { return s.ID == u.Service })
		if j < 0 {
			j = len(list) - 1 // 我添加的
		}
		list[j].Rules = append(list[j].Rules, Rule{Text: u.Mihomo(), Kind: u.Kind, Value: u.Value, Resolve: u.Resolve && Resolvable(u.Kind)})
		if list[j].Builtin {
			list[j].Changed = true
		}
	}
	for i := range out {
		r := &out[i]
		var names []string
		for _, s := range r.Services {
			if !s.Builtin || s.Off || s.Aside {
				if !s.Mine && !s.Off && !s.Aside {
					names = append(names, ServiceTitle(s))
				}
				continue
			}
			names = append(names, ServiceTitle(s))
			for _, l := range s.Live() {
				if l.Builtin { // the user's own come from the rules themselves
					r.Rules = append(r.Rules, l.Text)
				}
			}
		}
		if r.ID != Default && (r.Custom || moved[r.ID]) {
			r.Summary = i18n.T("还没有服务", "No services yet")
			if len(names) > 0 {
				r.Summary = strings.Join(names[:min(3, len(names))], " · ")
				if len(names) > 3 {
					r.Summary += i18n.T(" 等", " and more")
				}
			}
		}
	}
	return out
}

// Active are the user's rules that count now: those of a service switched
// off, or of a group that is gone, do not, nor one naming a GeoSite or
// GeoIP list the core's data doesn't hold, which would make the core
// refuse the whole config.
func Active(all []Route, users []UserRule) []UserRule {
	out := make([]UserRule, 0, len(users))
	for _, u := range users {
		i := slices.IndexFunc(all, func(r Route) bool { return r.ID == u.Route })
		if i < 0 {
			continue
		}
		if u.Unlisted() {
			continue
		}
		j := slices.IndexFunc(all[i].Services, func(s Service) bool { return s.ID == u.Service })
		if j >= 0 && all[i].Services[j].Off {
			continue
		}
		out = append(out, u)
	}
	return out
}

// Line is one rule in the order the core tries them.
type Line struct {
	Text  string
	Route string
	Mine  bool
	Set   string // the id of the rule set this line stands for, if it does
	// Resolve has the core look a name up to match the line, a rule of
	// addresses (UserRule.Resolve); Text says no-resolve all the same.
	Resolve bool
}

// Core is the line as the core is given it: Text, without no-resolve
// where the line resolves.
func (l Line) Core() string {
	if l.Resolve {
		return strings.TrimSuffix(l.Text, ",no-resolve")
	}
	return l.Text
}

// RuleSetProvider is the name of a rule set's rule-provider in the core.
func RuleSetProvider(id string) string { return "rs-" + id }

// rank orders the rules of one route group: an application's first, then
// a whole name, longer suffixes, longer keywords, GeoSite lists, longer
// address prefixes, GeoIP lists. A group's rules all have its exit, so
// this only says which of them a connection is put down to; which group
// takes it is the list's order alone (Lines).
func rank(text string) (class, length int) {
	kind, rest, _ := strings.Cut(text, ",")
	value, _, _ := strings.Cut(rest, ",")
	if strings.HasPrefix(kind, "PROCESS-") {
		return -1, 0
	}
	switch kind {
	case "DOMAIN":
		return 0, 0
	case "DOMAIN-SUFFIX":
		return 1, -len(value)
	case "DOMAIN-KEYWORD":
		return 2, -len(value)
	case "GEOSITE":
		return 3, 0
	case "IP-CIDR", "IP-CIDR6":
		_, bits, _ := strings.Cut(value, "/")
		n, _ := strconv.Atoi(bits)
		return 4, -n
	}
	return 5, 0
}

// Listed are the routes in the order the interface lists them, which is
// the order their rules apply in: the default route, which takes what the
// others miss, comes last.
func Listed(all []Route) []Route {
	out := make([]Route, 0, len(all))
	var last []Route
	for _, r := range all {
		if r.ID == Default {
			last = append(last, r)
		} else {
			out = append(out, r)
		}
	}
	return append(out, last...)
}

// Lines are all rules in the order the core tries them, which is the order
// of the list (Listed): route group by route group from the top, the
// default route last, before MATCH. The first group with a rule that
// matches takes the connection. Nothing else counts: not how specific a
// rule is, whose it is or what kind; a broad rule in a group above a
// narrow one in a group below comes first (Shadowed tells of those).
//
// Inside a group every rule has its exit, so their order there changes
// nothing about where traffic goes, only which rule a connection is put
// down to: the user's, then the exceptions of its services (to the
// default route, Service.Except), what ships, the more specific first,
// and its rule sets in their place in it.
func Lines(all []Route, users []UserRule) []Line {
	var out []Line
	for _, r := range Listed(all) {
		var mine, shipped []Line
		for _, u := range users {
			if u.Route == r.ID {
				mine = append(mine, Line{Text: u.Mihomo(), Route: r.ID, Mine: true, Resolve: u.Resolve && Resolvable(u.Kind)})
			}
		}
		// A service pack's apps and sites count as the user's rules
		// (§9.4): with theirs, an app's first.
		for _, s := range r.Services {
			if s.Pack != "" {
				for _, l := range s.Live() {
					mine = append(mine, Line{Text: l.Text, Route: r.ID, Resolve: l.Resolve})
				}
			}
		}
		out = append(out, sorted(mine)...)
		var resolving []string
		for _, s := range r.Services {
			for _, l := range s.Live() {
				if l.Builtin && l.Resolve {
					resolving = append(resolving, l.Text)
				}
			}
		}
		for _, s := range r.Services {
			for _, t := range s.ExceptLines() {
				out = append(out, Line{Text: t, Route: Default})
			}
		}
		for _, t := range r.Rules {
			shipped = append(shipped, Line{Text: t, Route: r.ID, Resolve: slices.Contains(resolving, t)})
		}
		out = append(out, sorted(shipped)...)
		for _, s := range r.Services {
			if liveSet(s) {
				out = append(out, Line{Text: "RULE-SET," + RuleSetProvider(s.ID) + ",no-resolve", Route: r.ID, Set: s.ID})
			}
			if s.Pack != "" && !s.Off { // a pack's rule sets, as the group's others
				for _, id := range s.Sets {
					out = append(out, Line{Text: "RULE-SET," + RuleSetProvider(id) + ",no-resolve", Route: r.ID, Set: id})
				}
			}
		}
	}
	return out
}

// liveSet says whether s is a rule set in use.
func liveSet(s Service) bool { return s.Source != "" && !s.Off }

func sorted(lines []Line) []Line {
	slices.SortStableFunc(lines, func(a, b Line) int {
		ca, la := rank(a.Text)
		cb, lb := rank(b.Text)
		return cmp.Or(cmp.Compare(ca, cb), cmp.Compare(la, lb))
	})
	return lines
}

// FindSource is the rule set that comes from source.
func FindSource(all []Route, source string) (Service, bool) {
	for _, r := range all {
		for _, s := range r.Services {
			if s.Source == source {
				return s, true
			}
		}
	}
	return Service{}, false
}

// FindRule finds the service a rule is in, off or not.
func FindRule(all []Route, text string) (Service, bool) {
	for _, r := range all {
		for _, s := range r.Services {
			if slices.ContainsFunc(s.Rules, func(l Rule) bool { return l.Text == text && !(l.Builtin && l.Off) }) {
				return s, true
			}
		}
	}
	return Service{}, false
}

// FindMatched is the service holding the rule the core reports having
// matched, by the core's name for its type: DomainSuffix, GeoIP…
func FindMatched(all []Route, ruleType, payload string) (Service, bool) {
	t := strings.ToLower(ruleType)
	for _, r := range all {
		for _, s := range r.Services {
			if t == "ruleset" && s.Source != "" && payload == RuleSetProvider(s.ID) {
				return s, true
			}
			if t == "ruleset" && slices.ContainsFunc(s.Sets, func(id string) bool { return payload == RuleSetProvider(id) }) {
				return s, true
			}
			for _, l := range s.Rules {
				if (l.Off || s.Aside) && l.Builtin {
					continue
				}
				if (UserRule{Kind: l.Kind, Value: l.Value}).Matched(ruleType, payload) {
					return s, true
				}
			}
		}
	}
	return Service{}, false
}

// ---- Changes ----

// Policy is route group id's policy as stored; zero if there is none.
func (p Plan) Policy(id string) Policy {
	for _, g := range p.Groups {
		if g.ID == id {
			return g.Policy
		}
	}
	return Policy{}
}

// ChangePolicy edits route group id's policy.
func (p *Plan) ChangePolicy(id string, fn func(*Policy)) {
	if g := p.group(id); g != nil {
		fn(&g.Policy)
	}
}

// SetStrategy switches group id to mode. A strategy that has nothing to
// work with yet starts from the node in use.
func (p *Plan) SetStrategy(id, mode, current string) {
	p.ChangePolicy(id, func(q *Policy) {
		if mode == ModeFixed && q.Fixed == "" {
			q.Fixed = current
		}
		if mode == ModeOrder && len(q.Order) == 0 && current != "" {
			q.Order = []string{current}
		}
		q.Mode = mode
	})
}

// MoveOrder gives node the place of to in the order of a group in
// ModeOrder, as MoveGroup does a group: the nodes between the two shift by
// one, as rows do when one is dragged onto another. It reports whether
// anything moved: not if either is missing from the order.
func (q *Policy) MoveOrder(node, to string) bool {
	from, at := slices.Index(q.Order, node), slices.Index(q.Order, to)
	if from < 0 || at < 0 || from == at {
		return false
	}
	q.Order = slices.Insert(slices.Delete(slices.Clone(q.Order), from, from+1), at, node)
	return true
}

// ShiftOrder moves node by places in the order, up for a negative number
// and down for a positive one, stopping at either end. It reports whether
// anything moved.
func (q *Policy) ShiftOrder(node string, by int) bool {
	from := slices.Index(q.Order, node)
	if from < 0 {
		return false
	}
	at := min(max(from+by, 0), len(q.Order)-1)
	return q.MoveOrder(node, q.Order[at])
}

// MoveOrder gives node the place of to in group id's order (Policy.MoveOrder).
func (p *Plan) MoveOrder(id, node, to string) bool {
	g := p.group(id)
	return g != nil && g.Policy.MoveOrder(node, to)
}

// ShiftOrder moves node by places in group id's order (Policy.ShiftOrder).
func (p *Plan) ShiftOrder(id, node string, by int) bool {
	g := p.group(id)
	return g != nil && g.Policy.ShiftOrder(node, by)
}

// SetLocked turns group id's exit lock on or off. Locking a group that
// goes direct by choice puts it back on its nodes: the lock says it leaves
// by one. False if the group can't be locked.
func (p *Plan) SetLocked(id string, on bool) bool {
	if !Lockable(id) {
		return false
	}
	g := p.group(id)
	if g == nil {
		return false
	}
	g.Locked = on
	if on {
		g.Policy.Direct, g.Policy.Follow = false, false
	}
	return true
}

// SetBlockQUIC turns group id's 拦下 QUIC on or off (Policy.BlockQUIC);
// false for 直连 and 拦截, which never use a node and have no such option.
// A group that goes direct keeps it, for when it goes by a node again.
func (p *Plan) SetBlockQUIC(id string, on bool) bool {
	if !ChoosesExit(id) {
		return false
	}
	g := p.group(id)
	if g == nil {
		return false
	}
	g.Policy.BlockQUIC = on
	return true
}

// AnyLocked says whether a group has the exit lock, as Build would say of
// the routes, without building them.
func (p Plan) AnyLocked() bool {
	return slices.ContainsFunc(p.Groups, func(g GroupConf) bool { return g.Locked && Lockable(g.ID) })
}

// Locked says whether group id has the exit lock.
func (p Plan) Locked(id string) bool {
	for _, g := range p.Groups {
		if g.ID == id {
			return g.Locked && Lockable(id)
		}
	}
	return false
}

// PickNode pins group id to node; "" goes back to the fastest. Either is
// the group's own choice, so it stops following the default route.
func (p *Plan) PickNode(id, node string) {
	p.ChangePolicy(id, func(q *Policy) {
		q.Follow = false
		if node == "" {
			q.Mode = ModeAuto
			return
		}
		q.Mode, q.Fixed = ModeFixed, node
	})
}

func (p *Plan) freeID(prefix string, taken func(string) bool) string {
	for i := 1; ; i++ {
		if id := prefix + strconv.Itoa(i); !taken(id) {
			return id
		}
	}
}

// uniqueName is name, numbered if another has it.
func uniqueName(name string, taken func(string) bool) string {
	n := name
	for i := 2; taken(n); i++ {
		n = fmt.Sprintf("%s %d", name, i)
	}
	return n
}

// groupTaken says whether a group other than id is called name.
func groupTaken(all []Route, id, name string) bool {
	return slices.ContainsFunc(all, func(r Route) bool { return r.ID != id && Title(r) == name })
}

// insertGroup adds a group after the others that can move (newAt).
func (p *Plan) insertGroup(name string, q Policy) string {
	p.ensure()
	id := p.freeID("g", func(s string) bool {
		return hasGroup(p.Groups, s) ||
			slices.ContainsFunc(p.Removed, func(r RemovedGroup) bool { return r.Group.ID == s }) // it may come back
	})
	p.Groups = slices.Insert(p.Groups, newAt(p.Groups), GroupConf{ID: id, Name: name, Policy: q})
	return id
}

// MoveGroup gives group id the place of group to. The others between the
// two shift by one, as rows do when one is dragged onto another. Every
// group moves, 直连 and 拦截 too (拦截 first, say, so a block list beats
// an equally specific rule elsewhere), but the default route, which takes
// what all the others miss. It reports whether anything moved.
func (p *Plan) MoveGroup(id, to string) bool {
	if id == to || !Movable(id) || !Movable(to) || p.group(id) == nil || p.group(to) == nil {
		return false
	}
	from := slices.IndexFunc(p.Groups, func(g GroupConf) bool { return g.ID == id })
	at := slices.IndexFunc(p.Groups, func(g GroupConf) bool { return g.ID == to })
	g := p.Groups[from]
	p.Groups = slices.Insert(slices.Delete(slices.Clone(p.Groups), from, from+1), at, g)
	return true
}

// MoveRuleSet gives rule set id the place of rule set to, which is in the
// same group; a set changes groups as any service does (MoveService). The
// sets between the two shift by one. It reports whether anything moved.
func (p *Plan) MoveRuleSet(id, to string) bool {
	from := slices.IndexFunc(p.Services, func(s ServiceConf) bool { return s.ID == id })
	at := slices.IndexFunc(p.Services, func(s ServiceConf) bool { return s.ID == to })
	if id == to || from < 0 || at < 0 {
		return false
	}
	a, b := p.Services[from], p.Services[at]
	if a.Source == "" || b.Source == "" || a.Group != b.Group {
		return false
	}
	p.Services = slices.Insert(slices.Delete(slices.Clone(p.Services), from, from+1), at, a)
	return true
}

// GroupOrder are the ids of the route groups in their order.
func (p Plan) GroupOrder() []string {
	confs := p.groups()
	ids := make([]string, len(confs))
	for i, g := range confs {
		ids[i] = g.ID
	}
	return ids
}

// AddGroup makes a route group: the fastest of all nodes. It returns its id.
func (p *Plan) AddGroup(users []UserRule, name string) string {
	all := Build(*p, users)
	return p.insertGroup(uniqueName(name, func(n string) bool { return groupTaken(all, "", n) }), Policy{Mode: ModeAuto})
}

// GroupNameError says what is wrong with name for group id, "" if nothing.
func GroupNameError(all []Route, id, name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return i18n.T("名字不能为空", "The name can't be empty")
	}
	if groupTaken(all, id, s) {
		return i18n.T("已经有同名的路由组", "There's already a route group by that name")
	}
	return ""
}

// ServiceNameError says what is wrong with name for service id, "" if nothing.
func ServiceNameError(all []Route, id, name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return i18n.T("名字不能为空", "The name can't be empty")
	}
	if serviceTaken(all, id, s) {
		return i18n.T("已经有同名的服务", "There's already a service by that name")
	}
	return ""
}

func serviceTaken(all []Route, id, name string) bool {
	for _, r := range all {
		if slices.ContainsFunc(r.Services, func(s Service) bool { return s.ID != id && !s.Mine && ServiceTitle(s) == name }) {
			return true
		}
	}
	return false
}

// RenameGroup names a group; the fixed groups keep theirs.
func (p *Plan) RenameGroup(id, name string) {
	if g := p.group(id); g != nil && !fixedGroup(id) {
		g.Name = strings.TrimSpace(name)
	}
}

// DeleteGroup removes a group. Its services move to group to, and the
// user's rules go with them; those in 我添加的 join to's. A template group,
// or a group pack's, is kept in Removed as it was, for RestoreGroup. A
// group pack stays installed, its services in to (RemovePackParts takes
// them out). It reports whether it did: the fixed groups stay.
func (p *Plan) DeleteGroup(users []UserRule, id, to string) bool {
	if fixedGroup(id) || id == to || p.group(to) == nil || p.group(id) == nil {
		return false
	}
	p.remember(users, id, to)
	for _, r := range Build(*p, users) {
		if r.ID != id {
			continue
		}
		for _, s := range r.Services {
			if !s.Mine {
				p.place(s.ID, to)
			}
		}
	}
	for i := range users {
		if users[i].Route == id {
			users[i].Route = to
		}
	}
	p.Groups = slices.DeleteFunc(p.Groups, func(g GroupConf) bool { return g.ID == id })
	p.tidy()
	return true
}

// DropGroup removes group id as DeleteGroup does, except that what the
// user put in it goes instead of moving: their rules there and the
// services they made in it. Its built-in services move to group to, and so
// do its group pack's (RemovePackParts takes those out); another group
// pack's service moved here goes back to that pack's group, or to to when
// that is gone.
// It returns users without those rules, the ids of the services it took
// out (a rule set's file can go with it), and whether it did.
func (p *Plan) DropGroup(users []UserRule, id, to string) ([]UserRule, []string, bool) {
	if fixedGroup(id) || id == to || p.group(to) == nil || p.group(id) == nil {
		return users, nil, false
	}
	var gone []string
	for _, r := range Build(*p, users) {
		if r.ID != id {
			continue
		}
		for _, s := range r.Services {
			pk, _, part := PackPart(s.ID)
			switch {
			case part:
				home := to
				if g, ok := p.packGroup(pk); ok {
					home = g.ID
				}
				p.MoveService(users, s.ID, home)
			case s.Pack != "":
				gone = append(gone, s.ID)
				users = p.RemovePack(users, s.ID)
			case !s.Builtin && !s.Mine:
				gone = append(gone, s.ID)
				users = p.RemoveService(users, s.ID)
			}
		}
	}
	users = slices.DeleteFunc(users, func(u UserRule) bool { return u.Route == id })
	p.DeleteGroup(users, id, to)
	return users, gone, true
}

// remember keeps group id, the template's or a group pack's, in Removed as
// it is before it is deleted, its 我添加的 handed to group to.
func (p *Plan) remember(users []UserRule, id, to string) {
	i := slices.IndexFunc(p.Groups, func(g GroupConf) bool { return g.ID == id })
	if p.Groups[i].Pack == "" && !slices.ContainsFunc(Template(), func(t Route) bool { return t.ID == id }) {
		return // a group of the user's is gone with its services moved or deleted
	}
	rec := RemovedGroup{Group: p.Groups[i], At: Now()}
	if g := rec.Group; g.Pack != "" {
		rec.Group.PackName = packGroupName(g)
		if PackInfo != nil {
			if in, ok := PackInfo(g.Pack); ok {
				rec.Source, rec.Gallery = in.Source, in.Gallery
			}
		}
	}
	rec.Group.Policy = rec.Group.Policy.clone()
	if i > 0 {
		rec.After = p.Groups[i-1].ID
	}
	for _, u := range users {
		if u.Route == id && u.Service == "" {
			u.Route = to
			rec.Handed = append(rec.Handed, u)
		}
	}
	p.Removed = append(slices.DeleteFunc(p.Removed, func(r RemovedGroup) bool { return r.Group.ID == id }), rec)
	p.forget(rec.At)
}

// forget drops from Removed what is older than KeepRemoved at now, and
// the oldest past MaxRemoved.
func (p *Plan) forget(now time.Time) {
	p.Removed = slices.DeleteFunc(p.Removed, func(r RemovedGroup) bool { return now.Sub(r.At) > KeepRemoved })
	if n := len(p.Removed); n > MaxRemoved {
		p.Removed = slices.Delete(p.Removed, 0, n-MaxRemoved)
	}
	if len(p.Removed) == 0 {
		p.Removed = nil
	}
}

// Deleted is what Removed kept of deleted group id, while it is still
// deleted and the record not older than KeepRemoved; ok is false when
// there is none, as for a group deleted before records were kept.
func (p Plan) Deleted(id string) (RemovedGroup, bool) {
	if hasGroup(p.groups(), id) {
		return RemovedGroup{}, false
	}
	for i := len(p.Removed) - 1; i >= 0; i-- {
		if r := p.Removed[i]; r.Group.ID == id {
			return r, Now().Sub(r.At) <= KeepRemoved
		}
	}
	return RemovedGroup{}, false
}

// Restore says how RestoreGroup brings a group back.
type Restore struct {
	// Node says whether a node by that full name exists now; the policy's
	// picks of nodes that don't are dropped. Nil keeps every pick, for
	// when the nodes aren't known.
	Node func(name string) bool
	// MoveBack moves the rules handed on from its 我添加的 back to it,
	// those still in the group they were handed to.
	MoveBack bool
	// Fresh leaves out what was kept of a group pack's group's exit: its
	// policy and exit lock (RestorePack).
	Fresh bool
}

// Gone are the nodes q picks that live doesn't know, each once: its fixed
// node, those in its order and those picked for its range. None when live
// is nil.
func (q Policy) Gone(live func(string) bool) []string {
	var out []string
	for _, n := range slices.Concat([]string{q.Fixed}, q.Order, q.Nodes) {
		if live != nil && n != "" && !live(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// keepNodes drops the picks of nodes live doesn't know: the fixed node,
// those in the order and those picked for the automatic range. The range's
// regions and providers stay.
func (q *Policy) keepNodes(live func(string) bool) {
	if live == nil {
		return
	}
	gone := func(n string) bool { return !live(n) }
	if q.Fixed != "" && gone(q.Fixed) {
		q.Fixed = ""
	}
	if q.Order = slices.DeleteFunc(q.Order, gone); len(q.Order) == 0 {
		q.Order = nil
	}
	if q.Nodes = slices.DeleteFunc(q.Nodes, gone); len(q.Nodes) == 0 {
		q.Nodes, q.ExceptNodes = nil, false
	}
}

// Restorable are the template's groups that were deleted, in the
// template's order, then the group packs' deleted lately (Removed).
// RestoreGroup can bring them back, but for a group of a pack that is
// uninstalled (Uninstalled), which is imported again (RestorePack).
func (p Plan) Restorable() []string {
	confs := p.groups()
	var ids []string
	for _, t := range Template() {
		if !fixedGroup(t.ID) && !hasGroup(confs, t.ID) {
			ids = append(ids, t.ID)
		}
	}
	for _, r := range p.Removed {
		if r.Group.Pack == "" || slices.Contains(ids, r.Group.ID) {
			continue
		}
		if _, ok := p.Deleted(r.Group.ID); !ok {
			continue
		}
		if p.HasPack(r.Group.Pack) || r.Source != "" || r.Gallery != "" {
			ids = append(ids, r.Group.ID)
		}
	}
	return ids
}

// Uninstalled says whether deleted group id is that of a group pack that
// isn't installed any more: it comes back by importing the pack again.
func (p Plan) Uninstalled(id string) bool {
	r, ok := p.Deleted(id)
	return ok && r.Group.Pack != "" && !p.HasPack(r.Group.Pack)
}

// RestoreGroup brings back template group id, deleted: its id, name and
// colour, and its built-in services, with the user's rules in them,
// wherever they went. What Removed kept of it comes back too: its name,
// policy (Restore.Node dropping the nodes that are gone), exit lock and
// 拦下 QUIC, and its place just after the group that was before it, if
// that is still there; without a record it is on the fastest of every
// node, just after the template group before it that is still there.
// The rules that were in its 我添加的 stay where they were handed unless
// o.MoveBack, and the other groups don't change: one that took its name
// meanwhile keeps it, and this one comes back numbered, as a new group
// would. A group pack's group comes back by its record alone, with every
// service of the pack, wherever they went. It reports whether it did: not
// for a group whose pack is uninstalled.
func (p *Plan) RestoreGroup(users []UserRule, id string, o Restore) bool {
	if !slices.Contains(p.Restorable(), id) || p.Uninstalled(id) {
		return false
	}
	p.bringBack(users, id, o)
	return true
}

// bringBack is RestoreGroup for a group that can come back.
func (p *Plan) bringBack(users []UserRule, id string, o Restore) {
	rec, kept := p.Deleted(id)
	p.ensure()
	at := newAt(p.Groups)
	for _, t := range Template() {
		if t.ID == id {
			break
		}
		if i := slices.IndexFunc(p.Groups, func(g GroupConf) bool { return g.ID == t.ID }); i >= 0 && t.ID != Default {
			at = i + 1
		}
	}
	conf := GroupConf{ID: id}
	if kept {
		conf = rec.Group
		conf.ID, conf.Policy = id, conf.Policy.clone()
		conf.Policy.keepNodes(o.Node)
		if o.Fresh {
			conf.Policy, conf.Locked = Policy{Mode: ModeAuto}, false
		}
		conf.Locked = conf.Locked && Lockable(id)
		if i := slices.IndexFunc(p.Groups, func(g GroupConf) bool { return g.ID == rec.After }); i >= 0 && rec.After != "" {
			at = i + 1
		}
	}
	all := Build(*p, users)
	if conf.Pack != "" && conf.Name != "" { // without a name of its own Build numbers it
		conf.Name = uniqueName(conf.Name, func(n string) bool { return groupTaken(all, id, n) })
	}
	for _, t := range Template() {
		if t.ID != id {
			continue
		}
		name := cmp.Or(conf.Name, Title(t))
		if groupTaken(all, id, name) { // another took its name meanwhile
			conf.Name = uniqueName(name, func(n string) bool { return groupTaken(all, id, n) })
		}
	}
	p.Groups = slices.Insert(p.Groups, at, conf)
	for _, b := range builtins {
		if b.group == id {
			p.MoveService(users, b.id, id)
		}
	}
	for _, sid := range p.packParts(conf.Pack) {
		p.MoveService(users, sid, id)
	}
	if kept && o.MoveBack {
		for _, h := range rec.Handed {
			for i := range users {
				if users[i].Route == h.Route && users[i].Service == "" && users[i].Kind == h.Kind && users[i].Value == h.Value {
					users[i].Route = id
				}
			}
		}
	}
	p.Removed = slices.DeleteFunc(p.Removed, func(r RemovedGroup) bool { return r.Group.ID == id })
	if len(p.Removed) == 0 {
		p.Removed = nil
	}
}

// Handed are the rules handed on from deleted group id's 我添加的 that are
// still in the group they were handed to, which Restore.MoveBack brings
// back with it.
func (p Plan) Handed(users []UserRule, id string) []UserRule {
	rec, ok := p.Deleted(id)
	if !ok {
		return nil
	}
	var out []UserRule
	for _, u := range users {
		if u.Service == "" && slices.ContainsFunc(rec.Handed, func(h UserRule) bool {
			return h.Route == u.Route && h.Kind == u.Kind && h.Value == u.Value
		}) {
			out = append(out, u)
		}
	}
	return out
}

// Own counts what the user put in group r, which DropGroup takes out with
// it: their rules there and the services they made in it. A group pack's
// services aren't counted: they go with the pack.
func Own(r Route, users []UserRule) (rules, services int) {
	for _, u := range users {
		if u.Route == r.ID {
			rules++
		}
	}
	for _, s := range r.Services {
		if _, _, part := PackPart(s.ID); !s.Builtin && !s.Mine && !part {
			services++
		}
	}
	return rules, services
}

// OwnLabel offers to delete what Own counted along with its group.
func OwnLabel(rules, services int) string {
	switch {
	case services == 0:
		return fmt.Sprintf(i18n.T("连同我加的 %d 条规则一起删除", "Also delete my rules in it (%d)"), rules)
	case rules == 0:
		return fmt.Sprintf(i18n.T("连同我加的 %d 个服务一起删除", "Also delete my services in it (%d)"), services)
	}
	return fmt.Sprintf(i18n.T("连同我加的 %d 条规则、%d 个服务一起删除", "Also delete my rules (%d) and services (%d) in it"), rules, services)
}

// place records that service id lives in group to.
func (p *Plan) place(id, to string) {
	cf := p.service(id)
	if b, ok := builtinOf(id); ok && b.group == to {
		cf.Group = ""
		return
	}
	cf.Group = to
}

// MoveService moves a service, and the user's rules in it, to group to.
func (p *Plan) MoveService(users []UserRule, id, to string) {
	if p.group(to) == nil {
		return
	}
	p.place(id, to)
	for i := range users {
		if users[i].Service == id {
			users[i].Route = to
		}
	}
	p.tidy()
}

// SplitService gives a service a route group of its own, on the strategy
// of the group it was in. It returns the new group's id.
func (p *Plan) SplitService(users []UserRule, id string) string {
	all := Build(*p, users)
	for _, r := range all {
		for _, s := range r.Services {
			if s.ID != id {
				continue
			}
			name := uniqueName(ServiceTitle(s), func(n string) bool { return groupTaken(all, "", n) })
			g := p.insertGroup(name, r.Policy.clone())
			p.MoveService(users, id, g)
			return g
		}
	}
	return ""
}

// AddService makes an empty service in a group. It returns its id.
func (p *Plan) AddService(users []UserRule, group, name string) string {
	all := Build(*p, users)
	id := p.freeID("s", func(s string) bool {
		return slices.ContainsFunc(p.Services, func(c ServiceConf) bool { return c.ID == s })
	})
	name = uniqueName(name, func(n string) bool { return serviceTaken(all, "", n) })
	p.Services = append(p.Services, ServiceConf{ID: id, Custom: true, Name: name, Group: group})
	return id
}

// AddRuleSet makes a service whose rules come from source. It returns its id.
func (p *Plan) AddRuleSet(users []UserRule, group, name, source string) string {
	id := p.AddService(users, group, name)
	p.service(id).Source = source
	return id
}

// RenameService names a service the user made.
func (p *Plan) RenameService(id, name string) {
	if cf := p.service(id); cf.Custom {
		cf.Name = strings.TrimSpace(name)
	}
	p.tidy()
}

// lanService is the built-in that keeps the LAN off the nodes. It counts
// over a config below too: not every config has rules for the LAN.
const lanService = "lan"

// ToggleService switches a service off or back on. Over a config below, a
// built-in that leaves its traffic to the config is off until it is kept
// (ServiceConf.Keep), and leaves it again when switched back.
func (p *Plan) ToggleService(id string) {
	state := func() (off, aside bool) {
		for _, r := range Build(*p, nil) {
			for _, s := range r.Services {
				if s.ID == id {
					return s.Off, s.Aside
				}
			}
		}
		return p.findService(id).Off, false
	}
	off, aside := state()
	cf := p.service(id)
	if off || aside {
		cf.Off = false
		if _, aside = state(); aside {
			cf.Keep = true
		}
	} else {
		cf.Keep = false
		if _, aside = state(); !aside {
			cf.Off = true
		}
	}
	p.tidy()
}

// SetResolve says whether a built-in service's rule of addresses, by its
// text, looks a name up to match (UserRule.Resolve).
func (p *Plan) SetResolve(id, text string, on bool) {
	cf := p.service(id)
	cf.ResolveRules = slices.DeleteFunc(cf.ResolveRules, func(t string) bool { return t == text })
	if on {
		cf.ResolveRules = append(cf.ResolveRules, text)
	}
	p.tidy()
}

// ToggleRule switches one of a built-in service's rules off or back on.
func (p *Plan) ToggleRule(id, text string) {
	cf := p.service(id)
	if i := slices.Index(cf.OffRules, text); i >= 0 {
		cf.OffRules = slices.Delete(cf.OffRules, i, i+1)
	} else {
		cf.OffRules = append(cf.OffRules, text)
	}
	p.tidy()
}

// RemoveService takes out a service the user made, or puts a built-in
// back as shipped; either way the rules the user added to it go. It
// returns users without them.
func (p *Plan) RemoveService(users []UserRule, id string) []UserRule {
	p.Services = slices.DeleteFunc(p.Services, func(s ServiceConf) bool { return s.ID == id })
	return slices.DeleteFunc(users, func(u UserRule) bool { return u.Service == id })
}

// Claim makes r the one rule for its traffic: the same rule in a built-in
// service is switched off, since a rule belongs to one service. A rule of
// the user's elsewhere is replaced by Upsert.
func (p *Plan) Claim(users []UserRule, r UserRule) {
	all := Build(*p, users)
	for _, g := range all {
		for _, s := range g.Services {
			if !s.Builtin && s.Pack == "" || s.ID == r.Service {
				continue
			}
			if slices.ContainsFunc(s.Rules, func(l Rule) bool { return l.Builtin && !l.Off && l.Text == r.Mihomo() }) {
				p.ToggleRule(s.ID, r.Mihomo())
			}
		}
	}
}

// Check says what is wrong with a plan.
func (p Plan) Check() error {
	all := Build(p, nil)
	seen := map[string]bool{}
	for _, r := range all {
		t := Title(r)
		if strings.TrimSpace(t) == "" {
			return errors.New(i18n.T("名字不能为空", "The name can't be empty"))
		}
		if m := r.Policy.Mode; !slices.Contains(Modes, m) {
			return fmt.Errorf(i18n.T("未知的节点策略: %s", "Unknown node strategy: %s"), m)
		}
		if r.ID == Default {
			continue // named 其他流量 after people had named groups, so it can share a name
		}
		// 拦截 arrived after people had named groups, so it can share a name.
		if seen[t] && r.ID != Reject {
			return fmt.Errorf(i18n.T("已经有同名的路由组: %s", "There's already a route group called %s"), t)
		}
		seen[t] = true
	}
	// A record of a group this version doesn't know, from a later one by
	// way of a backup, is let be: RestoreGroup only uses the template's.
	removed := map[string]bool{}
	for _, r := range p.Removed {
		id := r.Group.ID
		if id == "" || fixedGroup(id) || removed[id] {
			return fmt.Errorf(i18n.T("删除记录有误: %q", "A deleted group on record is wrong: %q"), id)
		}
		removed[id] = true
		if m := r.Group.Policy.Mode; m != "" && !slices.Contains(Modes, m) {
			return fmt.Errorf(i18n.T("未知的节点策略: %s", "Unknown node strategy: %s"), m)
		}
	}
	return nil
}
