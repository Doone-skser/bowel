package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/oboo/moho/internal/configmerge"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// Overwriting a shipped group reaches the core's config, and undoing the
// import brings back what the user had.
func TestMeetShippedInTheCore(t *testing.T) {
	a, _ := routingApp(t, nil)
	ctx := context.Background()
	mine := routes.UserRule{Kind: routes.KindSuffix, Value: "mine.example", Route: "ai"}
	if err := a.updateSettings(func(s *settings.Settings) {
		s.Rules = append(s.Rules, mine)
		s.Routing.ToggleService("openai")
		s.Routing.MoveService(s.Rules, "claude", "media")
	}); err != nil {
		t.Fatal(err)
	}
	was := a.settings.Get()
	ai, _ := routes.ShippedAs("ai")
	st := stockOf(was, ai)
	if !st.Changed() || st.missing() {
		t.Fatalf("stock: %+v", st)
	}
	if err := a.meetPack(ctx, st, configmerge.Overwrite); err != nil {
		t.Fatal(err)
	}
	now := a.settings.Get()
	if st := stockOf(now, ai); !st.same() {
		t.Errorf("still differs: %+v", st)
	}
	if err := a.undoImport(); err != nil {
		t.Fatal(err)
	}
	back := a.settings.Get()
	if !reflect.DeepEqual(back.Rules, was.Rules) || !reflect.DeepEqual(stockOf(back, ai).Drift, st.Drift) {
		t.Errorf("not undone: %+v", stockOf(back, ai).Drift)
	}
}

// An installed group pack whose gallery version has a new service: merging
// adds it and leaves what the user changed.
func TestMeetInstalledGroupPack(t *testing.T) {
	a, _ := routingApp(t, nil)
	site := newGallerySite(t, map[string]string{"play-hit": galleryGroup("1.0.0", "", "")})
	useGallery(t, a, site)
	ctx := context.Background()
	link := packCatalogP.IndexURL[:len(packCatalogP.IndexURL)-len("index.json")] + "files/play-hit-1.0.0.yaml"
	f, err := a.checkPack(ctx, link)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.importPack(ctx, f, packChoice{}); err != nil {
		t.Fatal(err)
	}
	sv, _, ok := a.galleryInstalled("play-hit")
	if !ok {
		t.Fatal("not installed")
	}
	st, ok := packStockOf(a.settings.Get(), sv.Pack, f)
	if !ok || !st.same() || !st.Grouped {
		t.Fatalf("just imported: %+v", st)
	}
	first := st.Services[0]
	if err := a.updateSettings(func(s *settings.Settings) { s.Routing.ToggleService(first) }); err != nil {
		t.Fatal(err)
	}
	site.publish(t, map[string]string{"play-hit": galleryGroup("1.1.0", "", "  - {id: newer, names: {en: Newer}, domains: [newer.example]}\n")})
	if f, err = a.checkPack(ctx, link); err != nil {
		t.Fatal(err)
	}
	st, _ = packStockOf(a.settings.Get(), sv.Pack, f)
	if len(st.New) != 1 || st.New[0] != "newer" || len(st.Off) != 1 {
		t.Fatalf("stock: %+v", st)
	}
	if err := a.meetPack(ctx, st, configmerge.Compatible); err != nil {
		t.Fatal(err)
	}
	st, _ = packStockOf(a.settings.Get(), sv.Pack, f)
	if st.missing() || len(st.Off) != 1 {
		t.Errorf("merged: %+v", st)
	}
	if err := a.meetPack(ctx, st, configmerge.Overwrite); err != nil {
		t.Fatal(err)
	}
	if st, _ = packStockOf(a.settings.Get(), sv.Pack, f); !st.same() {
		t.Errorf("overwritten: %+v", st)
	}
}
