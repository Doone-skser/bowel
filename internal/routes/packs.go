package routes

// Installed packs as services (docs/pack-format.md §3). A pack's service is
// kept as a built-in is: what it holds is read from its file (Packs) each
// time the routing is built, and the plan keeps only what the user changed.
// Its apps and sites count as the user's rules, its rule sets as rule sets
// (Lines, §9.4). A service pack is one service; a group pack is a route
// group (GroupConf.Pack) and several services, its parts, each of which
// moves, switches off and is updated as a service pack's does, while the
// pack is imported and taken out whole.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// PackDef is one service of an installed pack as Build reads it.
type PackDef struct {
	Name  string   // in the interface's language
	Sites []string // its sites as mihomo writes rules, without a target
	// Apps are its apps on this platform that the user agreed to, as a
	// rule of the user's names them (KindApp); Pending the ones an update
	// added since, which are not used until the user agrees.
	Apps    []string
	Pending []string
	Sets    []string // its rule sets' ids in the rule-set store, in order
	Sources []string // where each of Sets comes from
}

// Packs says what the service at key holds: key is a service pack's id, or
// the id of a group pack's service (PackPartID). It is set where the packs
// are (the app); without it, or the pack, a pack's service has no rules.
var Packs func(key string) (PackDef, bool)

// PackAbout is what the plan needs of an installed group pack besides its
// services.
type PackAbout struct {
	Name            string // its group's, in the interface's language
	Source, Gallery string // where it came from (pack.Meta)
}

// PackInfo says what installed group pack id is called and where it came
// from. It is set where Packs is.
var PackInfo func(id string) (PackAbout, bool)

// PackServiceID is the id of the service of pack id. Its own space keeps
// it from a built-in's (a pack may be called openai) and the user's (s1).
func PackServiceID(id string) string { return "pack-" + id }

// PackPartID is the id of service service of group pack id: no other
// service's id has a slash in it.
func PackPartID(id, service string) string { return id + "/" + service }

// PackPart reads PackPartID back; ok is false for any other service's id.
func PackPart(sid string) (id, service string, ok bool) { return strings.Cut(sid, "/") }

// PackKey is what Packs is asked for service conf cf, a pack's.
func PackKey(cf ServiceConf) string {
	if _, _, part := PackPart(cf.ID); part {
		return cf.ID
	}
	return cf.Pack
}

// PackSetID is the id of rule set i (from 0) of the pack whose service is
// service, in the rule-set store, where it names a file.
func PackSetID(service string, i int) string {
	return strings.ReplaceAll(service, "/", ".") + "." + strconv.Itoa(i+1)
}

// packGroupName is the name of group pack group g when the user gave it
// none: the pack's, as its file says now.
func packGroupName(g GroupConf) string {
	if PackInfo != nil {
		if in, ok := PackInfo(g.Pack); ok && in.Name != "" {
			return in.Name
		}
	}
	return cmp.Or(g.PackName, g.Pack)
}

// packService is the service of pack conf cf, in group.
func packService(cf ServiceConf, group string) Service {
	def, ok := PackDef{}, false
	if Packs != nil {
		def, ok = Packs(PackKey(cf))
	}
	if !ok {
		return Service{ID: cf.ID, Name: cf.Name, Group: group, Off: cf.Off, Pack: cf.Pack, Missing: true,
			Changed: cf.Off || len(cf.OffRules) > 0 || len(cf.ResolveRules) > 0}
	}
	return packServiceOf(cf, group, def)
}

// packServiceOf is the service of pack conf cf, in group, holding def.
func packServiceOf(cf ServiceConf, group string, def PackDef) Service {
	s := Service{ID: cf.ID, Name: cmp.Or(def.Name, cf.Name), Group: group, Off: cf.Off, Pack: cf.Pack,
		Changed: cf.Off || len(cf.OffRules) > 0 || len(cf.ResolveRules) > 0}
	s.Sets, s.Pending = slices.Clone(def.Sets), slices.Clone(def.Pending)
	texts := make([]string, 0, len(def.Apps)+len(def.Sites))
	for _, app := range def.Apps {
		texts = append(texts, UserRule{Kind: KindApp, Value: app}.Mihomo())
	}
	texts = append(texts, def.Sites...)
	for _, text := range texts {
		if slices.ContainsFunc(s.Rules, func(r Rule) bool { return r.Text == text }) {
			continue
		}
		r := ruleOf(text)
		r.Builtin, r.Off = true, slices.Contains(cf.OffRules, text)
		r.Resolve = Resolvable(r.Kind) && slices.Contains(cf.ResolveRules, text)
		s.Rules = append(s.Rules, r)
	}
	return s
}

// Claimed are the rules a pack takes from one other service.
type Claimed struct {
	Service Service // without its rules
	Group   string  // the group it is in
	Rules   []string
}

// Claims are the rules of texts that other services have now, switched
// on, by service: what importing a pack with them takes (AddPack). The
// user's own rules stay theirs and are left out; Doubled has those. self is
// the service they are for, "" before there is one: a group pack's service
// takes nothing from the pack's others, whose exit is its own.
func Claims(all []Route, texts []string, self string) []Claimed {
	own, _, part := PackPart(self)
	var out []Claimed
	for _, g := range all {
		for _, s := range g.Services {
			if s.ID == self || part && s.Pack == own || !s.Builtin && s.Pack == "" || s.Off {
				continue
			}
			var hit []string
			for _, l := range s.Rules {
				if l.Builtin && !l.Off && slices.Contains(texts, l.Text) {
					hit = append(hit, l.Text)
				}
			}
			if len(hit) > 0 {
				head := s
				head.Rules = nil
				out = append(out, Claimed{Service: head, Group: g.ID, Rules: hit})
			}
		}
	}
	return out
}

// Doubled are the user's own rules that match as one of texts does. They
// stay where they are: the user's rules come before a pack's in the same
// group (Lines), and where they are is the user's to say.
func Doubled(users []UserRule, texts []string) []UserRule {
	var out []UserRule
	for _, u := range users {
		if slices.Contains(texts, u.Mihomo()) {
			out = append(out, u)
		}
	}
	return out
}

// AddPack makes the service of installed service pack id, called name, in
// group, and has it take its rules from the services that have them
// (Claims), keeping what it took to give back (RemovePack). A pack imported
// again starts anew. It returns the service's id.
func (p *Plan) AddPack(users []UserRule, id, name, group string) string {
	return p.addPackService(users, ServiceConf{ID: PackServiceID(id), Pack: id, Name: name, Group: group})
}

// addPackService is AddPack for the service cf of a pack.
func (p *Plan) addPackService(users []UserRule, cf ServiceConf) string {
	sid := cf.ID
	users = p.RemovePack(users, sid)
	p.Services = append(p.Services, cf)
	all := Build(*p, users)
	s, ok := findBuilt(all, sid)
	if !ok {
		return sid
	}
	var texts []string
	for _, l := range s.Live() {
		texts = append(texts, l.Text)
	}
	var took []Took
	for _, c := range Claims(all, texts, sid) {
		for _, text := range c.Rules {
			p.ToggleRule(c.Service.ID, text)
			took = append(took, Took{Service: c.Service.ID, Rule: text})
		}
	}
	p.service(sid).Took = took
	return sid
}

// RemovePack takes out the service of a pack, sid, giving back to the
// other services the rules it took from them while they are still off
// there, and the rules the user added to it. It returns users without
// those. A service that isn't a pack's is left as it is.
func (p *Plan) RemovePack(users []UserRule, sid string) []UserRule {
	i := slices.IndexFunc(p.Services, func(s ServiceConf) bool { return s.ID == sid && s.Pack != "" })
	if i < 0 {
		return users
	}
	took := p.Services[i].Took
	users = p.RemoveService(users, sid)
	for _, t := range took {
		j := slices.IndexFunc(p.Services, func(s ServiceConf) bool { return s.ID == t.Service })
		if j >= 0 && slices.Contains(p.Services[j].OffRules, t.Rule) {
			p.ToggleRule(t.Service, t.Rule)
		}
	}
	return users
}

// ---- Group packs ----

// PackService is one service of a group pack as it is added: its id in the
// pack and its name.
type PackService struct{ ID, Name string }

// AddGroupPack makes the group of installed group pack id, called name
// until the user calls it something else, on the fastest of every node,
// with services in it, each taking its rules as AddPack's does. A record
// of the pack's group deleted before goes: it is back. It returns the
// group's id.
func (p *Plan) AddGroupPack(users []UserRule, id, name string, services []PackService) string {
	p.Removed = slices.DeleteFunc(p.Removed, func(r RemovedGroup) bool { return r.Group.Pack == id })
	if len(p.Removed) == 0 {
		p.Removed = nil
	}
	gid := p.insertGroup("", Policy{Mode: ModeAuto})
	g := p.group(gid)
	g.Pack, g.PackName = id, name
	for _, s := range services {
		p.AddPackPart(users, id, s)
	}
	return gid
}

// RestorePack brings back deleted group gid of group pack id, uninstalled
// and now installed again, as RestoreGroup does a group, with services in
// it. It reports whether it did.
func (p *Plan) RestorePack(users []UserRule, gid, id string, services []PackService, o Restore) bool {
	rec, ok := p.Deleted(gid)
	if !ok || rec.Group.Pack != id || p.HasPack(id) {
		return false
	}
	p.bringBack(users, gid, o)
	for _, s := range services {
		p.AddPackPart(users, id, s)
	}
	return true
}

// AddPackPart adds service s of group pack id, one it came with or one an
// update added and the user agreed to, to the pack's group; with that
// deleted, where the pack's other services are. It returns the service's
// id.
func (p *Plan) AddPackPart(users []UserRule, id string, s PackService) string {
	return p.addPackService(users, ServiceConf{ID: PackPartID(id, s.ID), Pack: id, Name: s.Name, Group: p.packHome(id)})
}

// packGroup is the group of group pack id, while it is there.
func (p Plan) packGroup(id string) (GroupConf, bool) {
	i := slices.IndexFunc(p.Groups, func(g GroupConf) bool { return id != "" && g.Pack == id })
	if i < 0 {
		return GroupConf{}, false
	}
	return p.Groups[i], true
}

// packHome is where group pack id is: its group, or with that deleted, the
// group its first service is in.
func (p Plan) packHome(id string) string {
	if g, ok := p.packGroup(id); ok {
		return g.ID
	}
	for _, s := range p.Services {
		if s.Pack == id && hasGroup(p.groups(), s.Group) {
			return s.Group
		}
	}
	return Default
}

// packParts are the ids of the services of group pack id in the plan.
func (p Plan) packParts(id string) []string {
	var out []string
	for _, s := range p.Services {
		if pk, _, part := PackPart(s.ID); part && pk == id {
			out = append(out, s.ID)
		}
	}
	return out
}

// PackParts counts the services of group pack id in the plan, and those of
// them that are in another group than group.
func (p Plan) PackParts(id, group string) (all, elsewhere int) {
	for _, s := range p.Services {
		if pk, _, part := PackPart(s.ID); part && pk == id {
			all++
			if s.Group != group {
				elsewhere++
			}
		}
	}
	return all, elsewhere
}

// RemovePackParts takes out every service of group pack id, wherever it
// is, as RemovePack does a service pack's, leaving its group. It returns
// users without the rules in them, and the ids of the services.
func (p *Plan) RemovePackParts(users []UserRule, id string) ([]UserRule, []string) {
	parts := p.packParts(id)
	for _, sid := range parts {
		users = p.RemovePack(users, sid)
	}
	return users, parts
}

// RemoveGroupPack takes out group pack id: its services, and its group,
// which is kept in Removed. What else is in the group, the user's rules
// and the services they put there, goes to the default route. It returns
// users as they are then, and the ids of the services.
func (p *Plan) RemoveGroupPack(users []UserRule, id string) ([]UserRule, []string) {
	users, gone := p.RemovePackParts(users, id)
	if g, ok := p.packGroup(id); ok {
		p.DeleteGroup(users, g.ID, Default)
	}
	return users, gone
}

// DropPackParts takes out the services of group pack id that an update
// left out, all but those in keep. One the user moved to another group
// stays there as a service of theirs (§4.3), with the rules it had, which
// def gives by the service's id in the pack; its rule sets become services
// of their own, and moved is each one's id in the rule-set store before
// and now. The others go, what they took going back, and the rules the
// user added to them to the group's 我添加的.
func (p *Plan) DropPackParts(users []UserRule, id string, keep []string, def func(service string) (PackDef, bool)) (out []UserRule, moved map[string]string) {
	moved = map[string]string{}
	home, there := p.packGroup(id)
	for _, sid := range p.packParts(id) {
		_, part, _ := PackPart(sid)
		if slices.Contains(keep, part) {
			continue
		}
		cf := p.findService(sid)
		group := cf.Group
		if !hasGroup(p.groups(), group) {
			group = Default
		}
		d, known := def(part)
		if there && cf.Group == home.ID || !known {
			for i := range users {
				if users[i].Service == sid {
					users[i].Service = ""
				}
			}
			users = p.RemovePack(users, sid)
			continue
		}
		p.Services = slices.DeleteFunc(p.Services, func(s ServiceConf) bool { return s.ID == sid })
		old := packServiceOf(cf, group, d)
		mine := slices.ContainsFunc(users, func(u UserRule) bool { return u.Service == sid })
		if len(old.Rules) > 0 || mine || len(d.Sets) == 0 {
			nid := p.AddService(users, group, old.Name)
			p.service(nid).Off = cf.Off
			for i := range users {
				if users[i].Service == sid {
					users[i].Service = nid
				}
			}
			for _, l := range old.Rules {
				u := l.User(Service{ID: nid, Group: group})
				if !l.Off && !slices.ContainsFunc(users, u.Same) { // the user's own of the same stays
					users = append(users, u)
				}
			}
		}
		for i, set := range d.Sets {
			src := d.Sources[i]
			if slices.ContainsFunc(p.Services, func(s ServiceConf) bool { return s.Source == src }) {
				continue // the user has it already
			}
			nid := p.AddRuleSet(users, group, old.Name, src)
			p.service(nid).Off = cf.Off
			moved[set] = nid
		}
	}
	return users, moved
}

// HasPack says whether the plan has pack id, as a service or a group.
func (p Plan) HasPack(id string) bool { _, ok := p.PackOf(id); return ok }

// PackOf is where pack id is in the plan: a service pack's service; a group
// pack's group (Group, with no ID), or with that deleted, the first of its
// services.
func (p Plan) PackOf(id string) (ServiceConf, bool) {
	if g, ok := p.packGroup(id); ok {
		return ServiceConf{Pack: id, Name: g.PackName, Group: g.ID}, true
	}
	i := slices.IndexFunc(p.Services, func(s ServiceConf) bool { return id != "" && s.Pack == id })
	if i < 0 {
		return ServiceConf{}, false
	}
	return p.Services[i], true
}

func findBuilt(all []Route, id string) (Service, bool) {
	for _, r := range all {
		for _, s := range r.Services {
			if s.ID == id {
				return s, true
			}
		}
	}
	return Service{}, false
}
