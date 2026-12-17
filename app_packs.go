package main

// Service packs at run time (docs/pack-format.md §3–4): the files
// (internal/pack), the services that name them (settings.Routing), and
// updates. A pack's service is built as a built-in is (routes.Packs): its
// apps and sites reach the core as the routing's lines, with the user's
// rules, and its rule sets are rule sets like any other, in the rule-set
// store, which the core reads and Bowel updates daily. Nothing here is a
// second way into the core.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// PackView is what is known of an installed pack, for its service's page.
type PackView struct {
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updatedAt"`
	Error     string    `json:"error,omitempty"`
	// Pending are the apps, on every platform, an update added that the
	// user hasn't agreed to; the service's Pending are this platform's.
	Pending []string `json:"pending,omitempty"`
}

// usePacks has the routing read the installed packs.
func (a *App) usePacks() {
	routes.Packs = a.packDef
}

// packDef is installed pack id as the routing reads it: its apps on this
// platform, those the user hasn't agreed to apart.
func (a *App) packDef(id string) (routes.PackDef, bool) {
	p, m, ok := a.packs.Get(id)
	if !ok {
		return routes.PackDef{}, false
	}
	sv := p.Services[0]
	d := routes.PackDef{Name: p.Names.In(i18n.Lang()), Sites: sv.Rules()}
	for _, app := range sv.Apps.On(pack.Platform) {
		if m.Agreed.Has(pack.Platform, app) {
			d.Apps = append(d.Apps, app)
		} else {
			d.Pending = append(d.Pending, app)
		}
	}
	sid := routes.PackServiceID(id)
	for i := range sv.RuleSets {
		d.Sets = append(d.Sets, routes.PackSetID(sid, i))
	}
	return d, true
}

// packsChanged is for a pack's file, or the apps agreed to, that changed:
// the routing is built again, as it is for a change of the settings.
func (a *App) packsChanged() {
	a.routesMu.Lock()
	a.routesNow = nil
	a.routesMu.Unlock()
}

// packSet is a rule set of an installed pack.
type packSet struct {
	ID, Source string
	Off        bool // its service is off
}

// packSets are the rule sets of s's packs.
func (a *App) packSets(s settings.Settings) []packSet {
	var out []packSet
	for _, sv := range s.Routing.Services {
		if sv.Pack == "" {
			continue
		}
		p, _, ok := a.packs.Get(sv.Pack)
		if !ok {
			continue
		}
		for i, src := range p.Services[0].RuleSets {
			out = append(out, packSet{ID: routes.PackSetID(sv.ID, i), Source: src, Off: sv.Off})
		}
	}
	return out
}

// packIDs are the packs s's services name.
func packIDs(s settings.Settings) map[string]bool {
	ids := map[string]bool{}
	for _, sv := range s.Routing.Services {
		if sv.Pack != "" {
			ids[sv.Pack] = true
		}
	}
	return ids
}

// keepPacks clears out the packs no service names any more.
func (a *App) keepPacks() {
	a.packs.Keep(packIDs(a.settings.Get()))
	a.packsChanged()
}

func (a *App) packViews(s settings.Settings) map[string]PackView {
	out := map[string]PackView{}
	for id := range packIDs(s) {
		p, m, ok := a.packs.Get(id)
		if !ok {
			continue
		}
		out[id] = PackView{Source: m.Source, UpdatedAt: m.FetchedAt, Error: m.Error, Pending: m.Agreed.AddedAnywhere(p.Services[0].Apps)}
	}
	return out
}

// checkPack fetches a source and checks it as a pack, saving nothing.
func (a *App) checkPack(ctx context.Context, source string) (*pack.Fetched, error) {
	return pack.Fetch(ctx, a.http, source)
}

// pickPackFile asks for a pack's file; "" if none was chosen.
func (a *App) pickPackFile(ctx context.Context) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: i18n.T("导入服务包", "Import service pack"),
		Filters: []mygo.FileFilter{{Name: i18n.T("服务包", "Service pack"), Extensions: []string{"yaml", "yml", "json"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// packChoice is what the user confirmed: where the pack's service goes and
// what of its policy to apply to that group.
type packChoice struct {
	// Group is the group it goes in; "" makes one named after it.
	Group string
	// Policy is the group's node strategy as the user left it, nil to
	// leave the group's as it is.
	Policy *routes.Policy
	// Lock and QUIC are the exit lock and 拦下 QUIC to set, nil to leave.
	Lock, QUIC *bool
}

// installedPack is the service of the pack fetched from raw, if there is one.
func (a *App) installedPack(raw string) (routes.ServiceConf, bool) {
	for _, sv := range a.settings.Get().Routing.Services {
		if sv.Pack == "" {
			continue
		}
		if _, m, ok := a.packs.Get(sv.Pack); ok && m.Source == raw {
			return sv, true
		}
	}
	return routes.ServiceConf{}, false
}

// importPack installs a fetched service pack, makes it a service as the
// user chose, and applies the policy they confirmed. Nothing is written
// until then, and a failure takes back what was. It returns the service's
// id.
func (a *App) importPack(ctx context.Context, f *pack.Fetched, c packChoice) (string, error) {
	if f.Pack == nil || f.Pack.Kind() != pack.KindService {
		return "", errors.New(i18n.T("这个版本的 Bowel 只能导入服务包", "This version of Bowel can only import service packs"))
	}
	if sv, dup := a.installedPack(f.Raw); dup {
		return "", fmt.Errorf(i18n.T("已经导入到「%s」了", "Already imported to %s"), a.routeTitle(sv.Group))
	}
	id := a.packs.FreeID(pack.BaseID(f.Pack, f.Raw), f.Raw)
	sid := routes.PackServiceID(id)
	name := f.Pack.Names.In(i18n.Lang())
	// The files first: the config may only name what is there.
	if err := a.packs.Install(id, f); err != nil {
		return "", err
	}
	var sets []string
	for i, src := range f.Pack.Services[0].RuleSets {
		set := routes.PackSetID(sid, i)
		sets = append(sets, set)
		if err := a.ruleSets.Update(ctx, a.http, set, src); err != nil {
			// Its rules are missed until the next update gets it.
			log.Printf("pack %s: rule set %d: %v", id, i+1, err)
		}
	}
	undo := func() {
		a.packs.Delete(id)
		for _, set := range sets {
			a.ruleSets.Delete(set)
		}
		a.packsChanged()
	}
	a.packsChanged()
	group := c.Group
	err := a.updateSettings(func(s *settings.Settings) {
		if group == "" {
			group = s.Routing.AddGroup(s.Rules, name)
		}
		s.Routing.AddPack(s.Rules, id, name, group)
		if c.Policy != nil {
			q := *c.Policy
			s.Routing.ChangePolicy(group, func(p *routes.Policy) {
				p.Mode, p.Regions, p.Fixed, p.Order = q.Mode, q.Regions, q.Fixed, q.Order
			})
		}
		if c.Lock != nil {
			s.Routing.SetLocked(group, *c.Lock)
		}
		if c.QUIC != nil {
			s.Routing.SetBlockQUIC(group, *c.QUIC)
		}
	})
	if err != nil {
		undo()
		return "", err
	}
	go a.rerouteBy(func(host, ip string) bool { return a.packTakes(sid, host, ip) }, group)
	a.emit()
	return sid, nil
}

// packTakes says whether service sid, a pack's, takes a connection to host
// at ip by one of its sites or rule sets.
func (a *App) packTakes(sid, host, ip string) bool {
	for _, r := range a.routes() {
		for _, s := range r.Services {
			if s.ID != sid {
				continue
			}
			for _, l := range s.Live() {
				if (routes.UserRule{Kind: l.Kind, Value: l.Value}).Matches(host, ip) {
					return true
				}
			}
			for _, set := range s.Sets {
				if _, ok := a.ruleSets.Match(set, host, ip); ok {
					return true
				}
			}
		}
	}
	return false
}

// updatePack fetches pack id again. Only its rules change: its policy and
// what the user changed are the settings', and an app it adds waits for
// the user (agreePackApps). A failure leaves the last good file in use and
// shows on the service.
func (a *App) updatePack(ctx context.Context, id string) error {
	done := a.begin("pack:" + id)
	defer done()
	defer a.emit()
	conf, ok := a.settings.Get().Routing.PackOf(id)
	if !ok {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	changed, err := a.packs.Update(ctx, a.http, id)
	if err != nil {
		return err
	}
	p, _, _ := a.packs.Get(id)
	for i, src := range p.Services[0].RuleSets {
		set := routes.PackSetID(conf.ID, i)
		if _, have := a.ruleSets.Get(set); changed || !have {
			if err := a.ruleSets.Update(ctx, a.http, set, src); err != nil {
				log.Printf("pack %s: rule set %d: %v", id, i+1, err)
			}
		}
	}
	if !changed {
		return nil
	}
	a.keepRuleSets() // a set the pack no longer has
	a.packsChanged()
	if conf.Off {
		return nil
	}
	return a.applyConfig()
}

// agreePackApps lets the apps an update added to pack id be used.
func (a *App) agreePackApps(id string) error {
	if err := a.packs.Agree(id); err != nil {
		return err
	}
	a.packsChanged()
	defer a.emit()
	return a.applyConfig()
}

// removePack takes out the service of a pack, sid, and then its files.
func (a *App) removePack(sid string) error {
	var id string
	for _, sv := range a.settings.Get().Routing.Services {
		if sv.ID == sid {
			id = sv.Pack
		}
	}
	if id == "" {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	err := a.updateSettings(func(s *settings.Settings) { s.Rules = s.Routing.RemovePack(s.Rules, sid) })
	if err != nil {
		return err
	}
	a.dropGone(sid)
	return nil
}

// dropGone deletes the files of services the settings no longer name: a
// rule set's, a pack's and its rule sets'. Called once the core no longer
// reads them.
func (a *App) dropGone(ids ...string) {
	for _, id := range ids {
		a.ruleSets.Delete(id)
	}
	a.keepPacks()
	a.keepRuleSets()
	a.emit()
}

// autoUpdatePacks fetches the packs from links that are due.
func (a *App) autoUpdatePacks() {
	now := time.Now()
	for id := range packIDs(a.settings.Get()) {
		if !a.packs.Stale(id, now) {
			continue
		}
		if err := a.updatePack(context.Background(), id); err != nil {
			log.Println("pack:", id, err)
		}
	}
}

// ruleSetSource is where rule set id, a service's or a pack's, comes from,
// and whether its service is off.
func (a *App) ruleSetSource(s settings.Settings, id string) (source string, off, ok bool) {
	for _, sv := range s.Routing.Services {
		if sv.ID == id && sv.Source != "" {
			return sv.Source, sv.Off, true
		}
	}
	for _, ps := range a.packSets(s) {
		if ps.ID == id {
			return ps.Source, ps.Off, true
		}
	}
	return "", false, false
}

// mcpPacks are the installed packs as an agent reads them.
func (a *App) mcpPacks() []map[string]any {
	out := []map[string]any{}
	for _, r := range a.routes() {
		for _, sv := range r.Services {
			if sv.Pack == "" {
				continue
			}
			p := map[string]any{"name": sv.Name, "route": r.ID, "off": sv.Off, "rules": len(sv.Live()), "ruleSets": len(sv.Sets)}
			if _, m, ok := a.packs.Get(sv.Pack); ok {
				p["source"], p["updatedAt"] = hideInLinks(m.Source), m.FetchedAt
				if m.Error != "" {
					p["lastError"] = hideInLinks(m.Error)
				}
			}
			if len(sv.Pending) > 0 {
				p["appsWaiting"] = sv.Pending
			}
			out = append(out, p)
		}
	}
	return out
}

// packWhere is a pack's source in a word or two: a link's host, or 本地文件.
func packWhere(source string) string {
	if h := pack.Host(source); h != "" {
		return h
	}
	return i18n.T("本地文件", "Local file")
}
