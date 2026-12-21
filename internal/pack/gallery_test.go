package pack

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const notionPack = `format: 1
id: notion
version: 1.0.0
names: {zh: Notion, en: Notion}
tags: [work, docs]
domains: [notion.so, notion.site]
rulesets: [https://rules.example/notion.list]
apps:
  macos: [{name: Notion.app, id: notion.id}]
`

// galleryDir is a gallery folder holding packs, by id.
func galleryDir(t *testing.T, packs map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for id, body := range packs {
		if err := os.MkdirAll(filepath.Join(root, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, id, GalleryFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestBuildIndex(t *testing.T) {
	b, err := BuildIndex(galleryDir(t, map[string]string{"notion": notionPack}), time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Index.Packs) != 1 {
		t.Fatalf("packs = %+v", b.Index.Packs)
	}
	e := b.Index.Packs[0]
	if e.ID != "notion" || e.Version != "1.0.0" || e.Kind != KindService || e.File != "files/notion-1.0.0.yaml" ||
		e.Sites != 2 || e.Apps != 1 || e.Services != 1 || len(e.Tags) != 2 || len(e.Hosts) != 1 || e.Hosts[0] != "rules.example" {
		t.Errorf("entry = %+v", e)
	}
	if e.SHA256 != Sum([]byte(notionPack)) || e.Size != len(notionPack) {
		t.Errorf("hash and size = %s %d", e.SHA256, e.Size)
	}
	out := t.TempDir()
	if err := b.Write(out, "sig"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.json", "index.json.sig", "schema.json", "files/notion-1.0.0.yaml"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestBuildIndexRefuses(t *testing.T) {
	for name, packs := range map[string]map[string]string{
		"folder not the id": {"other": notionPack},
		"no version":        {"notion": strings.Replace(notionPack, "version: 1.0.0\n", "", 1)},
		"whole country":     {"notion": strings.Replace(notionPack, "notion.site", "geo:cn", 1)},
		"no file":           {"notion": ""},
	} {
		root := galleryDir(t, packs)
		if packs["notion"] == "" {
			os.Remove(filepath.Join(root, "notion", GalleryFile))
		}
		if _, err := BuildIndex(root, time.Now()); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}

// gallerySite serves a built, signed gallery, whose files can be changed
// after it is signed.
type gallerySite struct {
	mu    sync.Mutex
	files map[string][]byte
	srv   *httptest.Server
	key   ed25519.PublicKey
	gets  int
}

func newGallerySite(t *testing.T, packs map[string]string) *gallerySite {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	g := &gallerySite{key: pub}
	g.publish(t, priv, packs)
	g.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.URL.Path == "/packs/index.json" {
			g.gets++
		}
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

func (g *gallerySite) publish(t *testing.T, priv ed25519.PrivateKey, packs map[string]string) {
	t.Helper()
	b, err := BuildIndex(galleryDir(t, packs), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files = map[string][]byte{"index.json": b.JSON, "index.json.sig": []byte(Sign(priv, b.JSON) + "\n")}
	for name, f := range b.Files {
		g.files[name] = f
	}
}

func (g *gallerySite) catalog() *Catalog {
	return &Catalog{IndexURL: g.srv.URL + "/packs/index.json", PublicKey: g.key, Client: g.srv.Client()}
}

func TestCatalogFetch(t *testing.T) {
	site := newGallerySite(t, map[string]string{"notion": notionPack})
	c := site.catalog()
	idx, err := c.Index(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := idx.Find("notion")
	if !ok {
		t.Fatalf("index = %+v", idx)
	}
	f, err := c.Fetch(context.Background(), e)
	if err != nil || f.Pack == nil {
		t.Fatalf("Fetch = %+v, %v", f, err)
	}
	if f.Gallery != "notion" || f.Version != "1.0.0" || !strings.HasSuffix(f.Raw, "/packs/files/notion-1.0.0.yaml") {
		t.Errorf("fetched = %+v", f)
	}
	// The index is used again within IndexTTL, unless fresh.
	c.Index(context.Background(), false)
	if site.gets != 1 {
		t.Errorf("index fetched %d times; want 1", site.gets)
	}
	c.Index(context.Background(), true)
	if site.gets != 2 {
		t.Errorf("index fetched %d times; want 2", site.gets)
	}
}

func TestCatalogRefuses(t *testing.T) {
	site := newGallerySite(t, map[string]string{"notion": notionPack})
	// Another key.
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	c := site.catalog()
	c.PublicKey = other
	if _, err := c.Index(context.Background(), true); !errors.Is(err, ErrSignature) {
		t.Errorf("index under another key: %v", err)
	}
	// A file changed after the index was signed.
	c = site.catalog()
	idx, err := c.Index(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	site.files["files/notion-1.0.0.yaml"] = []byte(strings.Replace(notionPack, "notion.site", "bank.example", 1))
	site.mu.Unlock()
	e, _ := idx.Find("notion")
	if _, err := c.Fetch(context.Background(), e); !errors.Is(err, ErrHash) {
		t.Errorf("a changed file: %v", err)
	}
	// A pack that needs a newer app.
	c.AppVersion = "0.5.0"
	e.MinApp = "0.9.0"
	if _, err := c.Fetch(context.Background(), e); !errors.Is(err, ErrTooNew) {
		t.Errorf("a pack for a newer app: %v", err)
	}
}

func TestStoreUpgrade(t *testing.T) {
	site := newGallerySite(t, map[string]string{"notion": notionPack})
	c := site.catalog()
	idx, _ := c.Index(context.Background(), true)
	e, _ := idx.Find("notion")
	f, err := c.Fetch(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Install("notion", f); err != nil {
		t.Fatal(err)
	}
	if id, m, ok := st.FromGallery("notion"); !ok || id != "notion" || m.Version != "1.0.0" {
		t.Fatalf("FromGallery = %s %+v %v", id, m, ok)
	}
	// Not fetched again by its link: the gallery updates it.
	if st.Stale("notion", time.Now().Add(48*time.Hour)) {
		t.Error("a gallery pack is stale by the clock")
	}
	if _, err := st.Update(context.Background(), site.srv.Client(), "notion"); err == nil {
		t.Error("Update fetched a gallery pack by its link")
	}

	// Version 1.1.0 adds an app, which waits for the user.
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	next := strings.Replace(notionPack, "1.0.0", "1.1.0", 1) + "  windows: [Notion.exe]\n"
	site.publish(t, priv, map[string]string{"notion": next})
	site.key = priv.Public().(ed25519.PublicKey)
	c = site.catalog()
	idx, err = c.Index(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	e, _ = idx.Find("notion")
	if !Newer(e.Version, "1.0.0") {
		t.Fatalf("version %s", e.Version)
	}
	f, err = c.Fetch(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := st.Upgrade("notion", f)
	if err != nil || !changed {
		t.Fatalf("Upgrade = %v, %v", changed, err)
	}
	p, m, _ := st.Get("notion")
	if m.Version != "1.1.0" || !strings.HasSuffix(m.Source, "notion-1.1.0.yaml") {
		t.Errorf("meta = %+v", m)
	}
	if added := m.Agreed.Added(p.Services[0].Apps, "windows"); len(added) != 1 {
		t.Errorf("apps waiting = %v", added)
	}
	// A pack from a link is no gallery pack's upgrade.
	f.Gallery = "figma"
	if _, err := st.Upgrade("notion", f); err == nil {
		t.Error("upgraded with another entry")
	}
}

// TestGalleryPacks: every pack in the repository's packs/ passes the
// gallery's checks, as CI's packindex -check does.
func TestGalleryPacks(t *testing.T) {
	b, err := BuildIndex("../../packs", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Index.Packs) == 0 {
		t.Error("packs/ has no packs")
	}
}
