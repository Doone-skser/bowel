package main

// Rule sets at run time: the files (internal/ruleset), the services that
// name them (settings.Routing), and telling the core when a file changes.
// A new file needs no reload: the core reads a rule-provider again on its
// own, so an update closes no connection.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/ruleset"
	"github.com/oboo/moho/internal/settings"
)

// keepRuleSets clears out the files of sets no service or pack names any
// more.
func (a *App) keepRuleSets() {
	a.ruleSets.Keep(a.ruleSetIDs(a.settings.Get()))
}

// ruleSetIDs are the rule sets s's services name, a pack's among them.
func (a *App) ruleSetIDs(s settings.Settings) map[string]bool {
	ids := map[string]bool{}
	for _, sv := range s.Routing.Services {
		if sv.Source != "" {
			ids[sv.ID] = true
		}
	}
	for _, ps := range a.packSets(s) {
		ids[ps.ID] = true
	}
	return ids
}

// ruleSetRefs are the sets the core should load.
func (a *App) ruleSetRefs(s settings.Settings) []core.RuleSetRef {
	var out []core.RuleSetRef
	for _, sv := range s.Routing.Services {
		if sv.Source == "" || sv.Off {
			continue
		}
		if m, ok := a.ruleSets.Get(sv.ID); ok {
			out = append(out, core.RuleSetRef{ID: sv.ID, Path: a.ruleSets.Path(sv.ID), Behavior: m.Behavior})
		}
	}
	for _, ps := range a.packSets(s) {
		if m, ok := a.ruleSets.Get(ps.ID); ok && !ps.Off {
			out = append(out, core.RuleSetRef{ID: ps.ID, Path: a.ruleSets.Path(ps.ID), Behavior: m.Behavior})
		}
	}
	return out
}

func (a *App) ruleSetViews(s settings.Settings) map[string]RuleSetView {
	out := map[string]RuleSetView{}
	for id := range a.ruleSetIDs(s) {
		if m, ok := a.ruleSets.Get(id); ok {
			out[id] = RuleSetView{Count: m.Count, Skipped: m.Skipped, UpdatedAt: m.UpdatedAt, Error: m.Error, Preview: a.ruleSets.Preview(id)}
		}
	}
	return out
}

func (a *App) matchRuleSet(id, host, ip string) (string, bool) {
	return a.ruleSets.Match(id, host, ip)
}

// checkRuleSet fetches a source and reads it, saving nothing. A service
// pack, pasted where a rule set is asked for, is told apart (errIsPack).
func (a *App) checkRuleSet(ctx context.Context, source string) (*ruleset.Checked, error) {
	data, err := ruleset.FetchData(ctx, a.http, source)
	if err != nil {
		return nil, err
	}
	if isPack(source, data) {
		return nil, errIsPack
	}
	return ruleset.Read(source, data)
}

// errIsPack says a source given as a rule set is a service pack.
var errIsPack = errors.New(i18n.T("这是一个服务包，不是规则集", "This is a service pack, not a rule set"))

// isPack says whether data, from source, is a service pack without a
// mistake: no rule list or config is, as a pack has none of their fields.
func isPack(source string, data []byte) bool {
	if _, target := ruleset.Target(source); target != "" {
		return false
	}
	p, fs := pack.Check(data, pack.Import)
	return p != nil && fs.Errors() == 0 && p.Kind() == pack.KindService
}

// pickRuleSetFile asks for a file; "" if none was chosen.
func (a *App) pickRuleSetFile(ctx context.Context) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: i18n.T("导入规则集", "Import rule set"),
		Filters: []mygo.FileFilter{{Name: i18n.T("规则集", "Rule set"), Extensions: []string{"yaml", "yml", "list", "txt"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// importRuleSet makes a checked set a service of group, and closes the open
// connections it now sends there, so that it shows at once. It returns the
// service's id.
func (a *App) importRuleSet(c *ruleset.Checked, group string) (string, error) {
	if sv, dup := routes.FindSource(a.routes(), c.Source); dup {
		return "", fmt.Errorf(i18n.T("已经导入到「%s」了", "Already imported to %s"), a.routeTitle(sv.Group))
	}
	var id string
	var saveErr error
	err := a.updateSettings(func(s *settings.Settings) {
		id = s.Routing.AddRuleSet(s.Rules, group, c.Name(), c.Source)
		// Before the config is written: it may only name a file that's there.
		saveErr = a.ruleSets.Save(id, c)
	})
	if err = errors.Join(err, saveErr); err != nil {
		if id != "" {
			a.ruleSets.Delete(id)
		}
		return "", err
	}
	go a.rerouteBy(func(host, ip string) bool { _, ok := a.ruleSets.Match(id, host, ip); return ok }, group)
	return id, nil
}

func (a *App) routeTitle(id string) string {
	for _, r := range a.routes() {
		if r.ID == id {
			return routes.Title(r)
		}
	}
	return id
}

// updateRuleSet fetches a set again. A failure leaves the last good list in
// use and shows on its row.
func (a *App) updateRuleSet(ctx context.Context, id string) error {
	done := a.begin("ruleset:" + id)
	defer done()
	defer a.emit()
	source, off, ok := a.ruleSetSource(a.settings.Get(), id)
	if !ok {
		return errors.New(i18n.T("没有这个规则集", "No such rule set"))
	}
	_, had := a.ruleSets.Get(id)
	if err := a.ruleSets.Update(ctx, a.http, id, source); err != nil {
		return err
	}
	switch {
	case off:
		return nil
	case !had: // the core's config doesn't name it yet
		return a.applyConfig()
	}
	return a.coreCall(5*time.Second, func(ctx context.Context, c *mihomo.Client) error {
		return c.ReloadRuleSet(ctx, routes.RuleSetProvider(id))
	})
}

// autoUpdateRuleSets downloads the sets from links that are due.
func (a *App) autoUpdateRuleSets() {
	now := time.Now()
	for _, sv := range a.settings.Get().Routing.Services {
		if sv.Source == "" || sv.Off || ruleset.Local(sv.Source) || !a.ruleSets.Stale(sv.ID, now) {
			continue
		}
		if err := a.updateRuleSet(context.Background(), sv.ID); err != nil {
			log.Println("rule set:", sv.Name, err)
		}
	}
	for _, ps := range a.packSets(a.settings.Get()) {
		if ps.Off || ruleset.Local(ps.Source) || !a.ruleSets.Stale(ps.ID, now) {
			continue
		}
		if err := a.updateRuleSet(context.Background(), ps.ID); err != nil {
			log.Println("rule set:", ps.ID, err)
		}
	}
}

// mcpRuleSets are the rule sets as an agent reads them.
func (a *App) mcpRuleSets() []map[string]any {
	out := []map[string]any{}
	for _, r := range a.routes() {
		for _, sv := range r.Services {
			if sv.Source == "" {
				continue
			}
			set := map[string]any{"name": sv.Name, "route": r.ID, "source": hideInLinks(sv.Source), "off": sv.Off}
			if m, ok := a.ruleSets.Get(sv.ID); ok {
				set["rules"], set["updatedAt"], set["skipped"] = m.Count, m.UpdatedAt, m.Skipped
				if m.Error != "" {
					set["lastError"] = hideInLinks(m.Error)
				}
			}
			out = append(out, set)
		}
	}
	return out
}
