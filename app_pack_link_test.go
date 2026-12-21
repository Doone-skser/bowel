package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

func galleryGroup(version, sites, services string) string {
	return "format: 1\nid: play-hit\nversion: " + version + "\nnames: {en: Play}\ngroup: {names: {en: Games}}\nservices:\n  - {id: hit, names: {en: Hit}, domains: [play.example" + sites + "]}\n" + services
}

// A link to a gallery file, from bowel://add-pack or pasted, is the
// gallery's pack of that id in its current version, service and group packs
// alike, and is found as installed afterwards.
func TestGalleryLink(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newGallerySite(t, map[string]string{"hit": galleryHitPack("1.1.0", ""), "play-hit": galleryGroup("2.0.0", "", "")})
	a.http = site.srv.Client()
	useGallery(t, a, site)
	ctx := context.Background()
	for id, version := range map[string]string{"hit": "1.1.0", "play-hit": "2.0.0"} {
		old := site.srv.URL + "/packs/files/" + id + "-1.0.0.yaml" // no longer published
		l, err := provider.ParseAddLink("bowel://add-pack?url=" + url.QueryEscape(old))
		if err != nil {
			t.Fatal(err)
		}
		f, err := a.checkPack(ctx, l.URL)
		if err != nil || f.Pack == nil {
			t.Fatalf("%s: %v", id, err)
		}
		if f.Gallery != id || f.Version != version || f.Pack.Version != version {
			t.Fatalf("%s: gallery %q version %q", id, f.Gallery, f.Version)
		}
		if s := packSumOf(f, a.routes(), nil); !s.Gallery || s.Version != version {
			t.Errorf("%s: the panel has %v %q", id, s.Gallery, s.Version)
		}
		if _, err := a.importPack(ctx, f, packChoice{}); err != nil {
			t.Fatal(err)
		}
		if _, v, ok := a.galleryInstalled(id); !ok || v != version {
			t.Errorf("%s: installed %v %q", id, ok, v)
		}
		again, err := a.checkPack(ctx, " "+old+" ")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.importPack(ctx, again, packChoice{}); err == nil {
			t.Errorf("%s: imported twice", id)
		}
	}
}

// A gallery address that can't go through the signed index imports
// nothing, though the file itself is there to fetch.
func TestGalleryLinkRefused(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newGallerySite(t, map[string]string{"hit": galleryHitPack("1.0.0", "")})
	a.http = site.srv.Client()
	useGallery(t, a, site)
	ctx := context.Background()
	link := site.srv.URL + "/packs/files/hit-1.0.0.yaml"
	set := func(name string, b []byte) {
		site.mu.Lock()
		defer site.mu.Unlock()
		site.files[name] = b
	}
	refused := func(what, link string) error {
		t.Helper()
		f, err := a.checkPack(ctx, link)
		if err == nil || f != nil {
			t.Errorf("%s: fetched %+v", what, f)
		}
		return err
	}

	set("files/extra-1.0.0.yaml", []byte(galleryHitPack("1.0.0", "")))
	refused("a file not in the index", site.srv.URL+"/packs/files/extra-1.0.0.yaml")
	refused("a path with ..", site.srv.URL+"/x/../packs/files/hit-1.0.0.yaml")
	refused("an encoded path", site.srv.URL+"/%70acks/files/hit-1.0.0.yaml")

	set("files/hit-1.0.0.yaml", []byte(galleryHitPack("1.0.0", ", evil.example")))
	if err := refused("another file than the index's", link); !errors.Is(err, pack.ErrHash) {
		t.Errorf("said %v", err)
	}
	site.publish(t, map[string]string{"hit": strings.Replace(galleryHitPack("1.0.0", ""), "names:", "minApp: 99.0.0\nnames:", 1)})
	packCatalogP.AppVersion = "1.0.0"
	if err := refused("one for a newer Bowel", link); err != nil && !strings.Contains(err.Error(), "99.0.0") {
		t.Errorf("said %v", err)
	}
	packCatalogP.AppVersion = ""

	good := packCatalogP.PublicKey
	if _, err := a.checkPack(ctx, link); err != nil { // the index is read, and kept
		t.Fatal(err)
	}
	packCatalogP.PublicKey, _, _ = ed25519.GenerateKey(rand.Reader)
	if err := refused("an index under another key", link); !errors.Is(err, pack.ErrSignature) {
		t.Errorf("said %v", err)
	}
	packCatalogP.PublicKey = good
	site.mu.Lock()
	delete(site.files, "index.json")
	site.mu.Unlock()
	refused("no index", link)
	noPacksLeft(t, a)
}

// What isn't at the gallery's address is an ordinary link, even when it
// is the gallery's file or is sent on to it.
func TestGalleryLookalike(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newGallerySite(t, map[string]string{"hit": galleryHitPack("1.0.0", "")})
	useGallery(t, a, site)
	a.http = site.srv.Client()
	link := site.srv.URL + "/packs/files/hit-1.0.0.yaml"
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/packs/") { // another port, the same path
			w.Write([]byte(galleryHitPack("1.0.0", "")))
			return
		}
		http.Redirect(w, r, link, http.StatusFound)
	}))
	t.Cleanup(other.Close)
	for _, path := range []string{"/packs/files/hit-1.0.0.yaml", "/go"} {
		f, err := a.checkPack(context.Background(), other.URL+path)
		if err != nil || f.Pack == nil {
			t.Fatalf("%s: %v", path, err)
		}
		if s := packSumOf(f, a.routes(), nil); f.Gallery != "" || s.Gallery || s.Version != "" {
			t.Errorf("%s is shown as the gallery's", path)
		}
	}
	if _, err := a.checkPack(context.Background(), strings.Replace(link, "https://", "https://me:pw@", 1)); err == nil {
		t.Error("took a link with user info")
	}
}

// A pack an earlier version imported from a gallery file as from any link
// counts as the gallery's: it is imported already, and its next update goes
// by the index, with the user's changes kept and new apps and services
// waiting, its file made the signed one.
func TestGalleryLinkAdopted(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newGallerySite(t, map[string]string{"hit": galleryHitPack("1.0.0", ", off.example"), "play-hit": galleryGroup("1.0.0", "", "")})
	a.http = site.srv.Client()
	useGallery(t, a, site)
	ctx := context.Background()
	for _, id := range []string{"hit", "play-hit"} {
		f, err := pack.Fetch(ctx, a.http, site.srv.URL+"/packs/files/"+id+"-1.0.0.yaml") // as it was before
		if err != nil || f.Pack == nil {
			t.Fatal(err)
		}
		if _, err := a.importPack(ctx, f, packChoice{}); err != nil {
			t.Fatal(err)
		}
		if _, v, ok := a.galleryInstalled(id); !ok || v != "1.0.0" {
			t.Fatalf("%s isn't installed for the gallery: %q", id, v)
		}
		if f, err = a.checkPack(ctx, f.Raw); err != nil {
			t.Fatal(err)
		}
		if _, err := a.importPack(ctx, f, packChoice{}); err == nil {
			t.Fatalf("%s: imported again", id)
		}
	}
	hit := routes.PackServiceID("hit")
	if err := a.updateSettings(func(s *settings.Settings) {
		s.Routing.ToggleRule(hit, "DOMAIN-SUFFIX,off.example")
		s.Routing.MoveService(s.Rules, hit, "dev")
	}); err != nil {
		t.Fatal(err)
	}

	apps := "apps: {windows: [NewApp.exe], macos: [{name: NewApp.app}], linux: [newapp]}\n"
	site.publish(t, map[string]string{
		"hit":      galleryHitPack("1.1.0", ", off.example, more.example") + apps,
		"play-hit": galleryGroup("1.1.0", ", more2.example", "  - {id: late, names: {en: Late}, domains: [late.example]}\n"),
	})
	// Without the index nothing changes, and the old address isn't asked.
	good := packCatalogP.PublicKey
	packCatalogP.PublicKey, _, _ = ed25519.GenerateKey(rand.Reader)
	if err := a.updatePack(ctx, "hit"); !errors.Is(err, pack.ErrSignature) {
		t.Fatalf("updated by an index under another key: %v", err)
	}
	if _, m, _ := a.packs.Get("hit"); m.Gallery != "" || m.Error == "" {
		t.Fatalf("after a failed update: %+v", m)
	}
	packCatalogP.PublicKey = good

	for _, id := range []string{"hit", "play-hit"} {
		if err := a.updatePack(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, m, _ := a.packs.Get(id); m.Gallery != id || m.Version != "1.1.0" || m.Error != "" || !strings.HasSuffix(m.Source, "-1.1.0.yaml") {
			t.Fatalf("%s isn't the gallery's: %+v", id, m)
		}
		if a.packs.Stale(id, time.Now().Add(2*pack.UpdateEvery)) {
			t.Errorf("%s is still fetched by its link", id)
		}
	}
	sv, _ := serviceOf(a.routes(), hit)
	live := liveTexts(sv)
	if sv.Group != "dev" || slices.Contains(live, "DOMAIN-SUFFIX,off.example") || !slices.Contains(live, "DOMAIN-SUFFIX,more.example") || slices.Contains(live, appRule(thisApp("NewApp"))) || len(sv.Pending) != 1 {
		t.Errorf("the service after it: in %s, %q, waiting %q", sv.Group, live, sv.Pending)
	}
	if v := a.snapshot().Packs["play-hit"]; len(v.Waiting) != 1 || v.Waiting[0].ID != "late" {
		t.Errorf("the group pack's new service doesn't wait: %+v", v)
	}
}

// An unsigned file is replaced by the index's even at the same version, and
// at a higher one that would otherwise never update.
func TestGalleryLinkAdoptedFile(t *testing.T) {
	a, _ := routingApp(t, withHitHost)
	site := newGallerySite(t, map[string]string{"hit": galleryHitPack("1.0.0", "")})
	a.http = site.srv.Client()
	useGallery(t, a, site)
	ctx := context.Background()
	f := fetchedPack(t, site.srv.URL+"/packs/files/hit-1.0.0.yaml", galleryHitPack("9.0.0", ", evil.example"))
	if _, err := a.importPack(ctx, f, packChoice{}); err != nil {
		t.Fatal(err)
	}
	if err := a.updatePack(ctx, "hit"); err != nil {
		t.Fatal(err)
	}
	sv, _ := serviceOf(a.routes(), routes.PackServiceID("hit"))
	if _, m, _ := a.packs.Get("hit"); m.Version != "1.0.0" || slices.Contains(liveTexts(sv), "DOMAIN-SUFFIX,evil.example") {
		t.Errorf("%+v %q", m, liveTexts(sv))
	}
}
