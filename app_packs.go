package main

// Packs at run time (docs/pack-format.md §3–4): the files (internal/pack),
// the services and groups that name them (settings.Routing), and updates. A
// pack's service is built as a built-in is (routes.Packs): its apps and
// sites reach the core as the routing's lines, with the user's rules, and
// its rule sets are rule sets like any other, in the rule-set store, which
// the core reads and Bowel updates daily. A group pack is several such
// services and the group they came with. Nothing here is a
// second way into the core.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// PackView is what is known of an installed pack, for its service's page,
// or its group's.
type PackView struct {
	// Name is a group pack's, its group's; "" for a service pack.
	Name      string    `json:"name,omitempty"`
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updatedAt"`
	Error     string    `json:"error,omitempty"`
	// Pending are the apps, on every platform, an update added that the
	// user hasn't agreed to; the service's Pending are this platform's.
	Pending []string `json:"pending,omitempty"`
	// Waiting are the services an update added to a group pack, not in use
	// until the user agrees (agreePackServices).
	Waiting []PackWaiting `json:"waiting,omitempty"`
}

// PackWaiting is a service of a group pack waiting for the user's yes.
type PackWaiting struct {
	ID    string   `json:"id"` // in the pack
	Name  string   `json:"name"`
	Sites int      `json:"sites"`
	Sets  int      `json:"sets,omitempty"`
	Apps  []string `json:"apps,omitempty"` // on this platform
}

// usePacks has the routing read the installed packs.
func (a *App) usePacks() {
	routes.Packs = a.packDef
	routes.PackInfo = func(id string) (routes.PackAbout, bool) {
		p, m, ok := a.packs.Get(id)
		if !ok || p.Kind() != pack.KindGroup {
			return routes.PackAbout{}, false
		}
		return routes.PackAbout{Name: packName(p), Source: m.Source, Gallery: m.Gallery}, true
	}
}

// packName is what pack p is called here: a group pack goes by its group.
func packName(p *pack.Pack) string {
	if p.Kind() == pack.KindGroup {
		return p.Group.Names.In(i18n.Lang())
	}
	return p.Names.In(i18n.Lang())
}

// packDef is the service at key (routes.Packs) of an installed pack as the
// routing reads it.
func (a *App) packDef(key string) (routes.PackDef, bool) {
	id, service, _ := strings.Cut(key, "/")
	p, m, ok := a.packs.Get(id)
	if !ok {
		return routes.PackDef{}, false
	}
	return packDefOf(p, m, id, service)
}

// packDefOf is service ("" for a service pack's) of pack id, p and m, as
// the routing reads it: its apps on this platform, those the user hasn't
// agreed to apart.
func packDefOf(p *pack.Pack, m pack.Meta, id, service string) (routes.PackDef, bool) {
	sv, ok := p.Find(service)
	if !ok {
		return routes.PackDef{}, false
	}
	d := routes.PackDef{Name: packServiceName(p, sv), Sites: sv.Rules(), Sources: slices.Clone(sv.RuleSets)}
	agreed, _ := m.AgreedIn(service)
	for _, app := range sv.Apps.On(pack.Platform) {
		if agreed.Has(pack.Platform, app) {
			d.Apps = append(d.Apps, app)
		} else {
			d.Pending = append(d.Pending, app)
		}
	}
	for _, set := range servicePackSets(packSID(id, service), sv) {
		d.Sets = append(d.Sets, set.ID)
	}
	return d, true
}

// packServiceName is what service sv of p is called: a service pack's one
// goes by the pack.
func packServiceName(p *pack.Pack, sv pack.Service) string {
	if p.Kind() == pack.KindGroup {
		return sv.Names.In(i18n.Lang())
	}
	return packName(p)
}

// packSID is the plan's id of service ("" for a service pack's) of pack id.
func packSID(id, service string) string {
	if service == "" {
		return routes.PackServiceID(id)
	}
	return routes.PackPartID(id, service)
}

// servicePackSets are the rule sets of sv, service sid in the plan.
func servicePackSets(sid string, sv pack.Service) []packSet {
	var out []packSet
	for i, src := range sv.RuleSets {
		out = append(out, packSet{ID: routes.PackSetID(sid, i), Source: src})
	}
	return out
}

// groupServices are services as the plan adds them.
func groupServices(services []pack.Service) []routes.PackService {
	var out []routes.PackService
	for _, sv := range services {
		out = append(out, routes.PackService{ID: sv.ID, Name: sv.Names.In(i18n.Lang())})
	}
	return out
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
	for _, cf := range s.Routing.Services {
		if cf.Pack == "" {
			continue
		}
		p, _, ok := a.packs.Get(cf.Pack)
		if !ok {
			continue
		}
		_, service, _ := strings.Cut(routes.PackKey(cf), "/")
		sv, ok := p.Find(service)
		if !ok {
			continue
		}
		for _, set := range servicePackSets(cf.ID, sv) {
			set.Off = cf.Off
			out = append(out, set)
		}
	}
	return out
}

// packIDs are the packs s's services and groups name.
func packIDs(s settings.Settings) map[string]bool {
	ids := map[string]bool{}
	for _, sv := range s.Routing.Services {
		if sv.Pack != "" {
			ids[sv.Pack] = true
		}
	}
	for _, g := range s.Routing.Groups { // with every service of it gone, too
		if g.Pack != "" {
			ids[g.Pack] = true
		}
	}
	return ids
}

// keepPacks clears out the packs nothing names any more.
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
		v := PackView{Source: m.Source, UpdatedAt: m.FetchedAt, Error: m.Error}
		if p.Kind() == pack.KindGroup {
			v.Name = packName(p)
		}
		for _, sv := range p.Services {
			service := sv.ID
			if v.Name == "" {
				service = "" // a service pack's own
			}
			if agreed, ok := m.AgreedIn(service); ok {
				v.Pending = append(v.Pending, agreed.AddedAnywhere(sv.Apps)...)
			}
		}
		for _, sv := range m.Waiting(p) {
			v.Waiting = append(v.Waiting, PackWaiting{ID: sv.ID, Name: sv.Names.In(i18n.Lang()), Sites: len(sv.Domains), Sets: len(sv.RuleSets), Apps: sv.Apps.On(pack.Platform)})
		}
		out[id] = v
	}
	return out
}

// checkPack fetches a source and checks it as a pack, saving nothing. A
// link into the gallery is read through its signed index, and only so.
func (a *App) checkPack(ctx context.Context, source string) (*pack.Fetched, error) {
	raw, err := pack.Locate(source)
	if err != nil {
		return nil, err
	}
	if _, in := a.packCatalog().In(raw); in {
		return a.fetchGalleryLink(ctx, raw)
	}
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
// what of its policy to apply to that group. A group pack brings its group.
type packChoice struct {
	// Group is the group it goes in; "" makes one named after it.
	Group string
	// Policy is the group's node strategy as the user left it, nil to
	// leave the group's as it is.
	Policy *routes.Policy
	// Lock and QUIC are the exit lock and 拦下 QUIC to set, nil to leave.
	Lock, QUIC *bool
	// Restore brings a group pack's deleted group back; nil imports anew.
	Restore *packRestore
}

// packRestore is the deleted group a group pack is imported again for.
type packRestore struct {
	Group    string // its id
	Keep     bool   // with the exit settings it had when deleted
	MoveBack bool   // and the user's rules that were in its 我添加的
}

// installedPack is where the pack fetched from raw is, if it is installed
// (routes.Plan.PackOf).
func (a *App) installedPack(raw string) (routes.ServiceConf, bool) {
	s := a.settings.Get()
	for id := range packIDs(s) {
		if _, m, ok := a.packs.Get(id); ok && m.Source == raw {
			return s.Routing.PackOf(id)
		}
	}
	return routes.ServiceConf{}, false
}

// importPack installs a fetched pack, makes it a service, or a group with
// its services, as the user chose, and applies the policy they confirmed.
// Nothing is written until then, and a failure takes back what was. It
// returns the service's id, or for a group pack the group's.
func (a *App) importPack(ctx context.Context, f *pack.Fetched, c packChoice) (string, error) {
	if f.Pack == nil {
		return "", errors.New(i18n.T("这不是服务包", "This isn't a service pack"))
	}
	grouped := f.Pack.Kind() == pack.KindGroup
	if sv, dup := a.installedPack(f.Raw); dup {
		return "", fmt.Errorf(i18n.T("已经导入到「%s」了", "Already imported to %s"), a.routeTitle(sv.Group))
	}
	if f.Gallery != "" {
		if sv, _, dup := a.galleryInstalled(f.Gallery); dup {
			return "", fmt.Errorf(i18n.T("已经导入到「%s」了", "Already imported to %s"), a.routeTitle(sv.Group))
		}
	}
	plan := a.settings.Get().Routing
	// A deleted group comes back with its pack's id, so another pack may
	// not take that.
	id := a.packs.FreeID(pack.BaseID(f.Pack, f.Raw), f.Raw, func(id string) bool {
		return slices.ContainsFunc(plan.Removed, func(r routes.RemovedGroup) bool {
			same := r.Source == f.Raw
			if f.Gallery != "" || r.Gallery != "" {
				same = r.Gallery == f.Gallery || r.Gallery == "" && a.packCatalog().IsFileOf(r.Source, f.Gallery)
			}
			return r.Group.Pack == id && !same
		})
	})
	if c.Restore != nil {
		rec, ok := plan.Deleted(c.Restore.Group)
		if !ok || !grouped || !plan.Uninstalled(c.Restore.Group) {
			return "", errors.New(i18n.T("这个路由组没有被删除，或已经恢复了", "This route group isn't deleted, or is back already"))
		}
		id = rec.Group.Pack
	}
	name := packName(f.Pack)
	var sids []string
	var sets []packSet
	for _, sv := range f.Pack.Services {
		service := sv.ID
		if !grouped {
			service = ""
		}
		sid := packSID(id, service)
		sids = append(sids, sid)
		sets = append(sets, servicePackSets(sid, sv)...)
	}
	// The files first: the config may only name what is there.
	if err := a.packs.Install(id, f); err != nil {
		return "", err
	}
	a.fetchPackSets(ctx, sets, true)
	undo := func() {
		a.packs.Delete(id)
		for _, set := range sets {
			a.ruleSets.Delete(set.ID)
		}
		a.packsChanged()
	}
	a.packsChanged()
	live := liveNodes(a.snapshot())
	group := c.Group
	var failed error
	err := a.updateSettings(func(s *settings.Settings) {
		switch {
		case c.Restore != nil:
			group = c.Restore.Group
			if !s.Routing.RestorePack(s.Rules, group, id, groupServices(f.Pack.Services), routes.Restore{Node: live, MoveBack: c.Restore.MoveBack, Fresh: !c.Restore.Keep}) {
				failed = errors.New(i18n.T("这个路由组没有被删除，或已经恢复了", "This route group isn't deleted, or is back already"))
				return
			}
		case grouped:
			group = s.Routing.AddGroupPack(s.Rules, id, name, groupServices(f.Pack.Services))
		default:
			if group == "" {
				group = s.Routing.AddGroup(s.Rules, name)
			}
			s.Routing.AddPack(s.Rules, id, name, group)
		}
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
	if err = cmp.Or(failed, err); err != nil {
		undo()
		return "", err
	}
	go a.rerouteBy(func(host, ip string) bool { return a.packTakes(sids, host, ip) }, group)
	a.emit()
	if grouped {
		return group, nil
	}
	return sids[0], nil
}

// fetchPackSets downloads sets, several at once; with force even those
// there are. One that fails is missed until the next update gets it.
func (a *App) fetchPackSets(ctx context.Context, sets []packSet, force bool) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, set := range sets {
		if _, have := a.ruleSets.Get(set.ID); have && !force {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if err := a.ruleSets.Update(ctx, a.http, set.ID, set.Source); err != nil {
				log.Printf("pack rule set %s: %v", set.ID, err)
			}
		}()
	}
	wg.Wait()
}

// packTakes says whether one of services sids, a pack's, takes a connection
// to host at ip by one of its sites or rule sets.
func (a *App) packTakes(sids []string, host, ip string) bool {
	for _, r := range a.routes() {
		for _, s := range r.Services {
			if !slices.Contains(sids, s.ID) {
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
// what the user changed are the settings', and an app or a service it adds
// waits for the user (agreePackApps, agreePackServices). A failure leaves
// the last good file in use and shows on the service.
func (a *App) updatePack(ctx context.Context, id string) error {
	done := a.begin("pack:" + id)
	defer done()
	defer a.emit()
	if !a.settings.Get().Routing.HasPack(id) {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	was, _ := a.packs.Saved(id)
	if a.followsGallery(was.Meta) {
		idx, err := a.galleryPacks(ctx, true)
		if err == nil {
			err = a.upgradeGalleryPack(ctx, idx, id)
		}
		if err != nil {
			a.packs.Failed(id, err)
		}
		return err
	}
	changed, err := a.packs.Update(ctx, a.http, id)
	if err != nil {
		return err
	}
	if err := a.packFileChanged(ctx, id, changed, was); err != nil {
		a.packs.Failed(id, err)
		return err
	}
	return nil
}

// packFileChanged has pack id's rule sets fetched where they changed or
// are missing, and the routing built again when the file changed. The
// services a group pack's new file leaves out go first
// (routes.Plan.DropPackParts); should that fail, the pack is put back as it
// was.
func (a *App) packFileChanged(ctx context.Context, id string, changed bool, was pack.Saved) error {
	s := a.settings.Get()
	if !s.Routing.HasPack(id) {
		return nil
	}
	if changed {
		a.packsChanged()
	}
	p, _, ok := a.packs.Get(id)
	if !ok {
		return nil
	}
	if p.Kind() == pack.KindGroup {
		if err := a.dropPackParts(id, p, was); err != nil {
			if changed {
				err = errors.Join(err, a.packs.PutBack(id, was))
				a.packsChanged()
			}
			return err
		}
	}
	var sets []packSet
	off := true
	for _, cf := range a.settings.Get().Routing.Services {
		if cf.Pack != id {
			continue
		}
		off = off && cf.Off
		_, service, _ := strings.Cut(routes.PackKey(cf), "/")
		if sv, ok := p.Find(service); ok {
			sets = append(sets, servicePackSets(cf.ID, sv)...)
		}
	}
	a.fetchPackSets(ctx, sets, changed)
	if !changed {
		return nil
	}
	a.keepRuleSets() // a set the pack no longer has
	a.packsChanged()
	if off {
		return nil
	}
	return a.applyConfig()
}

// dropPackParts takes out the services of group pack id that p, its file as
// it is now, lacks; was is the pack before. Those the user moved away stay
// as theirs, with the rules they had.
func (a *App) dropPackParts(id string, p *pack.Pack, was pack.Saved) error {
	var keep []string
	for _, sv := range p.Services {
		keep = append(keep, sv.ID)
	}
	if !slices.ContainsFunc(a.settings.Get().Routing.Services, func(cf routes.ServiceConf) bool {
		pk, service, part := routes.PackPart(cf.ID)
		return part && pk == id && !slices.Contains(keep, service)
	}) {
		return nil
	}
	old := func(service string) (routes.PackDef, bool) {
		if was.Pack == nil {
			return routes.PackDef{}, false
		}
		return packDefOf(was.Pack, was.Meta, id, service)
	}
	var made []string
	var copyErr error
	err := a.updateSettings(func(s *settings.Settings) {
		var moved map[string]string
		s.Rules, moved = s.Routing.DropPackParts(s.Rules, id, keep, old)
		// Before the config is written: it may only name a file that's there.
		for from, to := range moved {
			meta, files := a.ruleSets.Snapshot(map[string]bool{from: true})
			if b, ok := files[from]; ok {
				made = append(made, to)
				copyErr = errors.Join(copyErr, a.ruleSets.Restore(to, meta[from], b))
			}
		}
	})
	if err = errors.Join(err, copyErr); err != nil {
		for _, set := range made {
			a.ruleSets.Delete(set)
		}
	}
	return err
}

// agreePackApps lets the apps an update added to the service at key
// (routes.PackKey) be used.
func (a *App) agreePackApps(key string) error {
	id, service, _ := strings.Cut(key, "/")
	if err := a.packs.Agree(id, service); err != nil {
		return err
	}
	a.packsChanged()
	defer a.emit()
	return a.applyConfig()
}

// agreePackServices adds services an update added to group pack id, with
// their apps, to the pack's group. A failure leaves them waiting.
func (a *App) agreePackServices(ctx context.Context, id string, services ...string) error {
	done := a.begin("pack:" + id)
	defer done()
	defer a.emit()
	was, ok := a.packs.Saved(id)
	if !ok || was.Pack.Kind() != pack.KindGroup || !a.settings.Get().Routing.HasPack(id) {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	var add []pack.Service
	var sids []string
	var sets []packSet
	for _, sv := range was.Meta.Waiting(was.Pack) {
		if slices.Contains(services, sv.ID) {
			sid := packSID(id, sv.ID)
			add, sids, sets = append(add, sv), append(sids, sid), append(sets, servicePackSets(sid, sv)...)
		}
	}
	if len(add) == 0 {
		return nil // agreed to already
	}
	if err := a.packs.Agree(id, services...); err != nil {
		return err
	}
	a.packsChanged()
	a.fetchPackSets(ctx, sets, true)
	err := a.updateSettings(func(s *settings.Settings) {
		for _, sv := range groupServices(add) {
			s.Routing.AddPackPart(s.Rules, id, sv)
		}
	})
	if err != nil {
		err = errors.Join(err, a.packs.PutBack(id, was))
		for _, set := range sets {
			a.ruleSets.Delete(set.ID)
		}
		a.packsChanged()
		return err
	}
	go a.rerouteBy(func(host, ip string) bool { return a.packTakes(sids, host, ip) }, "")
	return nil
}

// removePack takes out the service of a pack, sid, and then its files. One
// of a group pack's takes the whole pack with it: one service alone can be
// switched off, not deleted.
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
	if _, _, part := routes.PackPart(sid); part {
		return a.removeGroupPack(id)
	}
	err := a.updateSettings(func(s *settings.Settings) { s.Rules = s.Routing.RemovePack(s.Rules, sid) })
	if err != nil {
		return err
	}
	a.dropGone(sid)
	return nil
}

// removeGroupPack takes out group pack id, its services and its group,
// which can be restored (§5.2), and then its files.
func (a *App) removeGroupPack(id string) error {
	if !a.settings.Get().Routing.HasPack(id) {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	err := a.updateSettings(func(s *settings.Settings) {
		for _, g := range s.Routing.Groups {
			if g.Pack == id {
				delete(s.RouteTargets, g.ID)
			}
		}
		s.Rules, _ = s.Routing.RemoveGroupPack(s.Rules, id)
	})
	if err != nil {
		return err
	}
	a.dropGone()
	return nil
}

// fetchRemovedPack fetches again the pack of rec, a group pack's group
// deleted with its pack, for the confirmation: from the gallery if it came
// from there, else from its source.
func (a *App) fetchRemovedPack(ctx context.Context, rec routes.RemovedGroup) (*pack.Fetched, error) {
	if rec.Gallery == "" {
		return a.checkPack(ctx, rec.Source)
	}
	idx, err := a.galleryPacks(ctx, true)
	if err != nil {
		return nil, err
	}
	e, ok := idx.Find(rec.Gallery)
	if !ok {
		return nil, errors.New(i18n.T("服务包库里已经没有这个包了", "The gallery no longer has this pack"))
	}
	return a.fetchGalleryPack(ctx, e)
}

// dropGone deletes the files of services the settings no longer name: a
// rule set's, a pack's and its rule sets'. Called once the core no longer
// reads them.
func (a *App) dropGone(ids ...string) {
	for _, id := range ids {
		if _, _, part := routes.PackPart(id); !part { // no file is called that
			a.ruleSets.Delete(id)
		}
	}
	a.keepPacks()
	a.keepRuleSets()
	a.emit()
}

// autoUpdatePacks fetches the packs from links that are due, and the
// gallery's newer versions of the packs from it.
func (a *App) autoUpdatePacks() {
	defer a.autoUpdateGalleryPacks()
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
			if pk, m, ok := a.packs.Get(sv.Pack); ok {
				if pk.Kind() == pack.KindGroup {
					p["groupPack"] = packName(pk)
					var waiting []string
					for _, w := range m.Waiting(pk) {
						waiting = append(waiting, w.Names.In(i18n.Lang()))
					}
					if len(waiting) > 0 {
						p["servicesWaiting"] = waiting
					}
				}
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
