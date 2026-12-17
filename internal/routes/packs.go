package routes

// Installed service packs as services (docs/pack-format.md §3). A pack's
// service is kept as a built-in is: what it holds is read from its file
// (Packs) each time the routing is built, and the plan keeps only what
// the user changed. Its apps and sites count as the user's rules, its rule
// sets as rule sets (Lines, §9.4).

import (
	"slices"
	"strconv"
)

// PackDef is an installed service pack as Build reads it.
type PackDef struct {
	Name  string   // in the interface's language
	Sites []string // its sites as mihomo writes rules, without a target
	// Apps are its apps on this platform that the user agreed to, as a
	// rule of the user's names them (KindApp); Pending the ones an update
	// added since, which are not used until the user agrees.
	Apps    []string
	Pending []string
	Sets    []string // its rule sets' ids in the rule-set store, in order
}

// Packs says what installed pack id holds. It is set where the packs are
// (the app); without it, or the pack, a pack's service has no rules.
var Packs func(id string) (PackDef, bool)

// PackServiceID is the id of the service of pack id. Its own space keeps
// it from a built-in's (a pack may be called openai) and the user's (s1).
func PackServiceID(id string) string { return "pack-" + id }

// PackSetID is the id of rule set i (from 0) of the pack whose service is
// service, in the rule-set store.
func PackSetID(service string, i int) string { return service + "." + strconv.Itoa(i+1) }

// packService is the service of pack conf cf, in group.
func packService(cf ServiceConf, group string) Service {
	s := Service{ID: cf.ID, Name: cf.Name, Group: group, Off: cf.Off, Pack: cf.Pack,
		Changed: cf.Off || len(cf.OffRules) > 0 || len(cf.ResolveRules) > 0}
	var def PackDef
	ok := false
	if Packs != nil {
		def, ok = Packs(cf.Pack)
	}
	if !ok {
		s.Missing = true
		return s
	}
	if def.Name != "" {
		s.Name = def.Name
	}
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
// user's own rules stay theirs and are left out; Doubled has those.
func Claims(all []Route, texts []string, self string) []Claimed {
	var out []Claimed
	for _, g := range all {
		for _, s := range g.Services {
			if s.ID == self || !s.Builtin && s.Pack == "" || s.Off {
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

// AddPack makes the service of installed pack id, called name, in group,
// and has it take its rules from the services that have them (Claims),
// keeping what it took to give back (RemovePack). A pack imported again
// starts anew. It returns the service's id.
func (p *Plan) AddPack(users []UserRule, id, name, group string) string {
	sid := PackServiceID(id)
	users = p.RemovePack(users, sid)
	p.Services = append(p.Services, ServiceConf{ID: sid, Pack: id, Name: name, Group: group})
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

// PackOf is the service of pack id in the plan.
func (p Plan) PackOf(id string) (ServiceConf, bool) {
	i := slices.IndexFunc(p.Services, func(s ServiceConf) bool { return s.Pack == id })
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
