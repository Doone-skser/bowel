package main

// The journal behind 最近事件: what changed lately, by itself or by hand.
// Nothing reports to it: each time an action ends (App.begin) and each time
// the app looks around (App.refresh), what there is is compared with what
// there was then, so a change made anywhere, in the window, the menu bar,
// the settings or by an assistant, is told once and the same way. What the
// core switched by itself is told by noticeSwitches, the failed dials are the
// monitor's own events (App.notes).

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"github.com/oboo/moho/internal/monitor"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// The kinds of a Note.
const (
	noteFail     = "fail"     // Name (a host) could not be reached by From (an app)
	noteSwitch   = "switch"   // Route moved by itself from node From to Name; Bad: From failed
	noteNode     = "node"     // Route was given node Name by hand
	notePolicy   = "policy"   // Route was given strategy Name by hand
	noteLock     = "lock"     // Route's exit was locked (On) or let go
	noteMode     = "mode"     // the mode was set to Name
	noteTakeover = "takeover" // taking over went on by Name ("sys", "tun" or "both"), or off; From the ways before
	noteProvider = "provider" // provider Name was updated: Added and Removed nodes; Bad: it failed, From why
)

// Note is one line of 最近事件. It holds what happened, not the words, which
// follow the interface's language (noteWords).
type Note struct {
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"`
	Route   string    `json:"route,omitempty"`
	Name    string    `json:"name,omitempty"`
	From    string    `json:"from,omitempty"`
	On      bool      `json:"on,omitempty"`
	Bad     bool      `json:"bad,omitempty"`
	Added   int       `json:"added,omitempty"`
	Removed int       `json:"removed,omitempty"`
}

const (
	maxNotes = 40 // kept
	// noteTries is how long a change to one thing replaces the last one to
	// it: trying out five nodes is one line, the one chosen.
	noteTries = time.Minute
	// noteOwn is how long after a change by hand the node a group lands on
	// is that change's doing, not a switch of its own.
	noteOwn = 10 * time.Second
)

// notedProvider is a provider as the journal last saw it.
type notedProvider struct {
	at    time.Time
	err   string
	nodes []string
	fresh bool // updated, its new nodes not listed by the core yet
}

// journal is what the notes are told by; App.mu guards it.
type journal struct {
	look     sync.Mutex // held by noteChanges, taken before App.mu
	notes    []Note     // newest first
	settings *settings.Settings
	provs    map[string]notedProvider
}

// addNote keeps n; a.mu is held. A change by hand to what the last note by
// hand was about, soon after it, takes its place.
func (a *App) addNote(n Note) {
	if n.Time.IsZero() {
		n.Time = time.Now()
	}
	j := &a.journal
	if n.Kind != noteSwitch && n.Kind != noteProvider {
		j.notes = slices.DeleteFunc(j.notes, func(o Note) bool {
			return o.Kind == n.Kind && o.Route == n.Route && n.Time.Sub(o.Time) < noteTries
		})
	}
	j.notes = slices.Insert(j.notes, 0, n)
	if len(j.notes) > maxNotes {
		j.notes = j.notes[:maxNotes]
	}
}

// noteChanges tells what changed in the settings and the providers since it
// last looked. The first look only remembers.
func (a *App) noteChanges() {
	if a.settings == nil || a.providers == nil {
		return // a test's app
	}
	j := &a.journal
	j.look.Lock() // each look compares with the one before it
	defer j.look.Unlock()
	s := a.settings.Get()
	provs := a.providers.List()
	a.mu.Lock()
	defer a.mu.Unlock()
	if j.settings == nil {
		j.settings, j.provs = &s, map[string]notedProvider{}
		for _, p := range provs {
			j.provs[p.ID] = notedProvider{at: p.UpdatedAt, err: p.Error, nodes: a.provNodes[p.ID]}
		}
		return
	}
	old := *j.settings
	j.settings = &s
	for _, n := range settingsNotes(old, s) {
		if n.Kind == noteNode {
			n.Name = a.label(a.provNodes, n.Name)
		}
		a.addNote(n)
	}

	seen := map[string]bool{}
	for _, p := range provs {
		seen[p.ID] = true
		was, known := j.provs[p.ID]
		now := was
		now.at, now.err = p.UpdatedAt, p.Error
		nodes := a.provNodes[p.ID]
		switch {
		case !known:
			now.nodes = nodes
		case p.Error != "" && p.Error != was.err:
			a.addNote(Note{Kind: noteProvider, Name: p.Name, From: p.Error, Bad: true})
		case p.UpdatedAt.After(was.at):
			a.addNote(Note{Kind: noteProvider, Name: p.Name})
			now.fresh = true
		}
		// The core lists the new nodes a little after: the note says then how
		// many came and went.
		if known && len(nodes) > 0 && !slices.Equal(nodes, was.nodes) {
			added, removed := nodesDiff(was.nodes, nodes)
			now.nodes = nodes
			if now.fresh && len(was.nodes) > 0 {
				if i := slices.IndexFunc(j.notes, func(n Note) bool { return n.Kind == noteProvider && n.Name == p.Name && !n.Bad }); i >= 0 {
					j.notes[i].Added, j.notes[i].Removed = added, removed
				}
			}
			now.fresh = false
		}
		j.provs[p.ID] = now
	}
	for id := range j.provs {
		if !seen[id] {
			delete(j.provs, id)
		}
	}
}

// nodesDiff is how many of now were not in old, and of old are not in now.
func nodesDiff(old, now []string) (added, removed int) {
	was := make(map[string]bool, len(old))
	for _, n := range old {
		was[n] = true
	}
	for _, n := range now {
		if was[n] {
			delete(was, n)
		} else {
			added++
		}
	}
	return added, len(was)
}

// takeoverWay is how s takes over: "sys", "tun", "both", or "" for not.
func takeoverWay(s settings.Settings) string {
	switch {
	case s.Paused:
	case s.SystemProxy && s.Tun:
		return "both"
	case s.SystemProxy:
		return "sys"
	case s.Tun:
		return "tun"
	}
	return ""
}

// settingsNotes are the notes of what changed from old to now.
func settingsNotes(old, now settings.Settings) []Note {
	var out []Note
	if w := takeoverWay(now); w != takeoverWay(old) {
		out = append(out, Note{Kind: noteTakeover, Name: w, From: takeoverWay(old), On: w != ""})
	}
	if old.Mode != now.Mode {
		out = append(out, Note{Kind: noteMode, Name: now.Mode})
	}
	if routingSource(now) != routingSource(old) || now.ImportedRouting != old.ImportedRouting {
		return out // the groups are other ones
	}
	was := map[string]routes.Route{}
	for _, r := range routes.Build(old.Routing, nil) {
		was[r.ID] = r
	}
	for _, r := range routes.Build(now.Routing, nil) {
		o, ok := was[r.ID]
		if !ok || !routes.ChoosesExit(r.ID) {
			continue
		}
		p, q := o.Policy, r.Policy
		kind := func(p routes.Policy, follows bool) string {
			switch {
			case p.Direct:
				return "direct"
			case follows:
				return "follow"
			}
			return cmp.Or(p.Mode, routes.ModeAuto)
		}
		switch k := kind(q, r.Follows()); {
		case k == routes.ModeFixed && q.Fixed != "" && (p.Fixed != q.Fixed || k != kind(p, o.Follows())):
			out = append(out, Note{Kind: noteNode, Route: r.ID, Name: q.Fixed})
		case k != kind(p, o.Follows()):
			out = append(out, Note{Kind: notePolicy, Route: r.ID, Name: k})
		}
		if o.Locked != r.Locked {
			out = append(out, Note{Kind: noteLock, Route: r.ID, On: r.Locked})
		}
	}
	return out
}

// noteSwitched tells that route moved by itself; a.mu is held. failed says
// the node it left no longer answers.
func (a *App) noteSwitched(route, from, to string, failed bool) {
	now := time.Now()
	for _, n := range a.journal.notes {
		if now.Sub(n.Time) > noteOwn {
			break
		}
		if n.Route == route && (n.Kind == notePolicy || n.Kind == noteNode) {
			return
		}
	}
	a.addNote(Note{Time: now, Kind: noteSwitch, Route: route, Name: a.label(a.provNodes, to), From: a.label(a.provNodes, from), Bad: failed})
}

// notes are the lines of 最近事件, newest first: the journal's and the
// dials that failed, each app and host once, as of its last time. routeOf is
// routeOfGroup.
func (a *App) notes(evs []monitor.Event, routeOf func(group, rule string) string) []Note {
	a.mu.Lock()
	out := slices.Clone(a.journal.notes)
	a.mu.Unlock()
	type key struct{ app, host string }
	seen := map[key]bool{}
	for _, e := range evs {
		k := key{e.App, e.Host}
		if !e.Failed || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, Note{Time: e.Time, Kind: noteFail, Route: routeOf(lastOf(e.Chains), "x"), Name: e.Host, From: e.App, Bad: true})
	}
	slices.SortStableFunc(out, func(x, y Note) int { return y.Time.Compare(x.Time) })
	return out[:min(len(out), maxNotes)]
}

// lastOf is the last of a connection's chains: the group it went through.
func lastOf(chains []string) string {
	if len(chains) == 0 {
		return ""
	}
	return chains[len(chains)-1]
}
