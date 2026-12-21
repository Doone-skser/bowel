package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oboo/moho/internal/pack"
)

// gallerySite serves a gallery built from packs (id → pack.yaml) and
// signed with its own key, which can be published again.
type gallerySite struct {
	mu    sync.Mutex
	files map[string][]byte
	srv   *httptest.Server
	pub   ed25519.PublicKey
	priv  ed25519.PrivateKey
}

func newGallerySite(t *testing.T, packs map[string]string) *gallerySite {
	t.Helper()
	g := &gallerySite{}
	g.pub, g.priv, _ = ed25519.GenerateKey(rand.Reader)
	g.publish(t, packs)
	g.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		b, ok := g.files[strings.TrimPrefix(r.URL.Path, "/packs/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gallerySite) publish(t *testing.T, packs map[string]string) {
	t.Helper()
	root := t.TempDir()
	for id, body := range packs {
		os.MkdirAll(filepath.Join(root, id), 0o755)
		if err := os.WriteFile(filepath.Join(root, id, pack.GalleryFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := pack.BuildIndex(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files = map[string][]byte{"index.json": b.JSON, "index.json.sig": []byte(pack.Sign(g.priv, b.JSON))}
	for name, f := range b.Files {
		g.files[name] = f
	}
}

// useGallery points the app's pack gallery at site.
func useGallery(t *testing.T, a *App, site *gallerySite) {
	saved := packCatalogP
	packCatalogP = &pack.Catalog{IndexURL: site.srv.URL + "/packs/index.json", PublicKey: site.pub, Client: site.srv.Client()}
	a.packCatalog() // the Once is spent on the test's
	t.Cleanup(func() {
		if packCatalogP = saved; saved == nil {
			packCatalogOnce = sync.Once{} // made again when wanted
		}
	})
}

func galleryHitPack(version, more string) string {
	return "format: 1\nid: hit\nversion: " + version + "\nnames: {en: Hit}\ndomains: [" + hitHost + more + "]\n"
}

// TestGalleryPackInTheCore: a pack from the gallery decides connections
// in the real core as one from a link does; it is found as installed by
// its gallery id, and updating it takes the gallery's newer version, not
// its link, with the user's group kept.
func TestGalleryPackInTheCore(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newGallerySite(t, map[string]string{"hit": galleryHitPack("1.0.0", "")})
	a.http = site.srv.Client()
	useGallery(t, a, site)
	ctx := context.Background()

	idx, err := a.galleryPacks(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := idx.Find("hit")
	if !ok {
		t.Fatalf("index %+v", idx)
	}
	f, err := a.fetchGalleryPack(ctx, e)
	if err != nil || f.Pack == nil {
		t.Fatalf("fetch: %v %+v", err, f)
	}
	sid, err := a.importPack(ctx, f, packChoice{Group: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if rule, payload := hitOf(t, a); !strings.EqualFold(rule, "DomainSuffix") || payload != hitHost {
		t.Fatalf("the core matched %s %s", rule, payload)
	}
	sv, v, ok := a.galleryInstalled("hit")
	if !ok || sv.ID != sid || v != "1.0.0" {
		t.Fatalf("galleryInstalled = %+v %s %v", sv, v, ok)
	}
	// The same entry again is refused: it is there already.
	if _, err := a.importPack(ctx, f, packChoice{}); err == nil {
		t.Error("imported the gallery's pack twice")
	}

	// Nothing newer: an update keeps it as it is.
	if err := a.updatePack(ctx, sv.Pack); err != nil {
		t.Fatal(err)
	}
	if _, v, _ := a.galleryInstalled("hit"); v != "1.0.0" {
		t.Errorf("version %s", v)
	}

	// 1.1.0 adds a site; the update takes it, in the group the user chose.
	site.publish(t, map[string]string{"hit": galleryHitPack("1.1.0", ", more.example")})
	if err := a.updatePack(ctx, sv.Pack); err != nil {
		t.Fatal(err)
	}
	sv2, v, _ := a.galleryInstalled("hit")
	if v != "1.1.0" || sv2.Group != "dev" {
		t.Errorf("after the update: %s in %s", v, sv2.Group)
	}
	built, _ := serviceOf(a.routes(), sid)
	if !slices.Contains(liveTexts(built), "DOMAIN-SUFFIX,more.example") {
		t.Errorf("rules after the update: %v", liveTexts(built))
	}

	// An index signed with another key is refused, and said on the pack.
	good := site.pub
	site.pub, _, _ = ed25519.GenerateKey(rand.Reader)
	useGallery(t, a, site)
	if err := a.updatePack(ctx, sv.Pack); err == nil {
		t.Error("updated from an index under another key")
	}
	if pv := a.packViews(a.settings.Get())[sv.Pack]; pv.Error == "" {
		t.Error("the error isn't on the pack")
	}

	// By itself, the app tries again soon, not a day later.
	packGalleryChecked = time.Time{}
	t.Cleanup(func() { packGalleryChecked = time.Time{} })
	a.autoUpdateGalleryPacks()
	if next := time.Until(packGalleryChecked.Add(pack.UpdateEvery)); next > packGalleryRetry {
		t.Errorf("tries again in %v", next)
	}

	// Once the index reads again, the error goes, with nothing newer too.
	site.pub = good
	useGallery(t, a, site)
	if err := a.updatePack(ctx, sv.Pack); err != nil {
		t.Fatal(err)
	}
	if pv := a.packViews(a.settings.Get())[sv.Pack]; pv.Error != "" {
		t.Errorf("the error stays: %s", pv.Error)
	}
}
