package routes

import (
	"slices"

	"github.com/oboo/moho/internal/i18n"
)

// What the pack gallery offers that this copy has already
// (docs/pack-format.md §6): a route group or a service Bowel ships, or a
// pack that is installed. Opening one again installs nothing. It is
// compared with what is here (Drift), and then either only what is missing
// is added, or what the user changed goes back too (Meet).

// Stock is one of them, by where it is in the plan.
type Stock struct {
	ID string // the gallery's
	// Group is the route group it is, or a shipped service's home; "" for
	// an installed service pack, whose group was the user's choice.
	Group   string
	Grouped bool // it is a group, with Services, and not one service
	// Services are the plan's ids of its services.
	Services []string
}

// Shipped is every route group with services that Bowel ships, in the
// template's order, then every service.
func Shipped() []Stock {
	var out, services []Stock
	for _, t := range Template() {
		g := Stock{ID: t.ID, Group: t.ID, Grouped: true}
		for _, b := range builtins {
			if b.group == t.ID {
				g.Services = append(g.Services, b.id)
				services = append(services, Stock{ID: b.id, Group: b.group, Services: []string{b.id}})
			}
		}
		if len(g.Services) > 0 {
			out = append(out, g)
		}
	}
	return append(out, services...)
}

// ShippedAs is the route group or service Bowel ships that the gallery
// calls id.
func ShippedAs(id string) (Stock, bool) {
	for _, st := range Shipped() {
		if st.ID == id {
			return st, true
		}
	}
	return Stock{}, false
}

// Terms are what a search for st, one of Shipped, looks in: its id and its
// name in every language, and for a group those of its services.
func (st Stock) Terms() []string {
	out := []string{st.ID}
	if st.Grouped {
		for _, t := range Template() {
			if t.ID == st.ID {
				out = append(out, i18n.Every(t.Name, titleEn[t.ID])...)
			}
		}
	}
	for _, b := range builtins {
		if !slices.Contains(st.Services, b.id) {
			continue
		}
		out = append(out, b.id, b.name)
		if en, ok := serviceEn[b.id]; ok {
			out = append(out, i18n.Every(b.name, en)...)
		}
	}
	return out
}

// PackStock is installed pack id, whose gallery id is the caller's to say.
// The group of a group pack counts while it can be restored, too.
func (p Plan) PackStock(id string) (Stock, bool) {
	if !p.HasPack(id) {
		return Stock{}, false
	}
	st := Stock{ID: id}
	for _, s := range p.Services {
		if s.Pack == id {
			st.Services = append(st.Services, s.ID)
			_, _, part := PackPart(s.ID)
			st.Grouped = st.Grouped || part
		}
	}
	if g, ok := p.packGroup(id); ok {
		st.Grouped, st.Group = true, g.ID
		return st, true
	}
	for _, r := range p.Removed {
		if r.Group.Pack == id {
			st.Grouped, st.Group = true, r.Group.ID
		}
	}
	return st, true
}

// Drift is how what is here differs from what the gallery has.
type Drift struct {
	Deleted bool      // the group is deleted
	Moved   []Service // in another group than the gallery's, Group saying which
	Off     []Service // switched off
	Rules   int       // rules of its services switched off, or set to look names up
	Own     int       // the user's own rules in it, which overwriting deletes
	// Held are rules switched off that count somewhere else now, for a pack
	// or a rule of the user's took them: overwriting leaves them there.
	Held int
}

// Missing says whether merging has anything to add.
func (d Drift) Missing() bool { return d.Deleted }

// Changed says whether overwriting changes more than merging does.
func (d Drift) Changed() bool {
	return len(d.Moved) > 0 || len(d.Off) > 0 || d.Rules > 0 || d.Own > 0
}

// owns says whether u is a rule the user put in st: in one of its services,
// or in its group's 我添加的.
func (st Stock) owns(u UserRule) bool {
	if u.Service != "" {
		return slices.Contains(st.Services, u.Service)
	}
	return st.Grouped && u.Route == st.Group
}

// heldBy says whether a rule counts in a service other than sid.
func heldBy(all []Route, sid, text string) bool {
	for _, g := range all {
		for _, s := range g.Services {
			if s.ID != sid && !s.Off && slices.ContainsFunc(s.Rules, func(l Rule) bool { return l.Text == text && !l.Off }) {
				return true
			}
		}
	}
	return false
}

// Drift compares st with what is here. Nothing is changed.
func (p Plan) Drift(users []UserRule, st Stock) Drift {
	var d Drift
	there := hasGroup(p.groups(), st.Group)
	d.Deleted = st.Grouped && st.Group != "" && !there
	theirs := make([]UserRule, 0, len(users))
	for _, u := range users {
		if st.owns(u) {
			d.Own++
		} else {
			theirs = append(theirs, u)
		}
	}
	all := Build(p, theirs)
	for _, g := range all {
		for _, s := range g.Services {
			if !slices.Contains(st.Services, s.ID) {
				continue
			}
			if there && st.Group != "" && s.Group != st.Group {
				d.Moved = append(d.Moved, s)
			}
			if s.Off {
				d.Off = append(d.Off, s)
			}
			for _, l := range s.Rules {
				switch {
				case l.Off && heldBy(all, s.ID, l.Text):
					d.Held++
				case l.Off || l.Resolve:
					d.Rules++
				}
			}
		}
	}
	return d
}

// Meet brings st here. Merging, it only adds what is missing: a deleted
// group comes back with its services and the settings it had (RestoreGroup,
// live saying which nodes there are), and nothing the user changed moves.
// With overwrite its services also go back to their group, switched on,
// with every rule they came with, but for those that count somewhere else
// now (Drift.Held); the user's own rules in it are deleted. The group's
// name, nodes and exit settings stay either way, for a pack has none, and so
// do services the user made or moved into it. It returns the user's rules.
func (p *Plan) Meet(users []UserRule, st Stock, overwrite bool, live func(string) bool) []UserRule {
	if st.Grouped && st.Group != "" && !hasGroup(p.groups(), st.Group) {
		p.RestoreGroup(users, st.Group, Restore{Node: live})
	}
	if !overwrite {
		return users
	}
	users = slices.DeleteFunc(slices.Clone(users), st.owns)
	for _, sid := range st.Services {
		all := Build(*p, users)
		cf := p.service(sid)
		cf.Off, cf.ResolveRules = false, nil
		cf.OffRules = slices.DeleteFunc(slices.Clone(cf.OffRules), func(text string) bool { return !heldBy(all, sid, text) })
		if st.Group != "" && hasGroup(p.groups(), st.Group) {
			p.place(sid, st.Group)
		}
	}
	p.tidy()
	return users
}
