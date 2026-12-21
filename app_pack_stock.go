package main

// Opening from the pack gallery what is here already (routes.Stock,
// docs/pack-format.md §6): a route group or service Bowel ships, or an
// installed pack. As with a configuration from a nearby Bowel, it is merged
// in or takes the place of what is here, for that group or service alone.

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"

	"github.com/oboo/moho/internal/backup"
	"github.com/oboo/moho/internal/configmerge"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// packStock is what was opened, and how it differs from what is here.
type packStock struct {
	routes.Stock
	routes.Drift
	Name string
	Pack string // an installed pack's id; "" for what Bowel ships
	// New are the services the gallery's version of an installed group pack
	// has and this one lacks, which merging adds: their ids in the pack and
	// their names.
	New, NewNames []string
}

// missing says whether merging adds anything.
func (st packStock) missing() bool { return st.Missing() || len(st.New) > 0 }

// same says that neither choice would change anything.
func (st packStock) same() bool { return !st.missing() && !st.Changed() }

// stockOf compares st with the routing in s.
func stockOf(s settings.Settings, st routes.Stock) packStock {
	out := packStock{Stock: st, Drift: s.Routing.Drift(s.Rules, st)}
	all := routes.Build(s.Routing, s.Rules)
	if st.Grouped {
		if g, ok := groupOf(all, st.Group); ok {
			out.Name = routes.Title(g)
			return out
		}
		if rec, ok := s.Routing.Deleted(st.Group); ok {
			out.Name = rec.Title()
			return out
		}
		for _, t := range routes.Template() {
			if t.ID == st.Group {
				out.Name = routes.Title(t)
			}
		}
		return out
	}
	for _, sid := range st.Services {
		if sv, ok := serviceOf(all, sid); ok {
			out.Name = routes.ServiceTitle(sv)
		}
	}
	return out
}

// packStockOf is stockOf for installed pack id, opened again as f.
func packStockOf(s settings.Settings, id string, f *pack.Fetched) (packStock, bool) {
	st, ok := s.Routing.PackStock(id)
	if !ok {
		return packStock{}, false
	}
	out := stockOf(s, st)
	out.Pack = id
	if st.Grouped && f != nil && f.Pack != nil && f.Pack.Kind() == pack.KindGroup {
		for _, sv := range f.Pack.Services {
			if !slices.Contains(st.Services, packSID(id, sv.ID)) {
				out.New, out.NewNames = append(out.New, sv.ID), append(out.NewNames, sv.Names.In(i18n.Lang()))
			}
		}
	}
	return out, true
}

// meetPack merges st in, or with mode Overwrite has it take the place of
// what is here (routes.Plan.Meet). The configuration as it was is kept
// first, for undoImport, as an import keeps it.
func (a *App) meetPack(ctx context.Context, st packStock, mode configmerge.Mode) error {
	before, err := a.configBundle()
	if err != nil {
		return err
	}
	undo := a.undoImportPath()
	if err := backup.WriteFile(undo+".new", before, ""); err != nil {
		return err
	}
	defer os.Remove(undo + ".new")
	if st.Pack != "" && len(st.New) > 0 {
		if err := a.updatePack(ctx, st.Pack); err != nil {
			return err
		}
		if err := a.agreePackServices(ctx, st.Pack, st.New...); err != nil {
			return err
		}
	}
	live := liveNodes(a.snapshot())
	here := true
	err = a.updateSettings(func(s *settings.Settings) {
		now := st.Stock
		if st.Pack != "" { // with the services just added
			if now, here = s.Routing.PackStock(st.Pack); !here {
				return
			}
		}
		s.Rules = s.Routing.Meet(s.Rules, now, mode == configmerge.Overwrite, live)
	})
	if !here {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	if err != nil {
		return err
	}
	if err := os.Rename(undo+".new", undo); err != nil {
		log.Println("pack: keeping what was there:", err)
	}
	log.Printf("pack gallery: %s, %s", st.ID, mode)
	go a.rerouteBy(func(host, ip string) bool { return a.packTakes(st.Services, host, ip) }, st.Group)
	a.emit()
	return nil
}
