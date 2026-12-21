package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// Every shipped thing has a link that comes back to it, and nothing else in
// the gallery, or that looks like it, does.
func TestShippedLink(t *testing.T) {
	g := &Catalog{}
	if got := g.ShippedLink("ai"); got != "https://bowel.dev/packs/#ai" {
		t.Errorf("link: %s", got)
	}
	for _, want := range routes.Shipped() {
		link := g.ShippedLink(want.ID)
		if raw, err := Locate(link); err != nil || raw != link {
			t.Errorf("%s is located as %s: %v", link, raw, err)
		}
		if got, ok := g.Shipped(link); !ok || got.ID != want.ID || got.Grouped != want.Grouped {
			t.Errorf("%s: %+v %v", link, got, ok)
		}
	}
	for _, link := range []string{
		"https://bowel.dev/packs/", "https://bowel.dev/packs/#", "https://bowel.dev/packs/#notion", "https://bowel.dev/packs/#AI",
		"https://bowel.dev/packs/files/notion-1.0.0.yaml#ai", "https://bowel.dev/packs/../packs/#ai", "https://bowel.dev/#ai",
		"https://evil.example/packs/#ai", "http://bowel.dev/packs/#ai", "https://bowel.dev.evil.example/packs/#ai",
	} {
		if st, ok := g.Shipped(link); ok {
			t.Errorf("%s: %+v", link, st)
		}
	}
}

func TestShippedEntries(t *testing.T) {
	i18n.Set("zh")
	es := ShippedEntries()
	if i18n.Lang() != "zh" {
		t.Error("the language is left changed")
	}
	if len(es) != len(routes.Shipped()) {
		t.Fatalf("%d entries", len(es))
	}
	by := map[string]ShippedEntry{}
	for _, e := range es {
		by[e.ID] = e
		for _, lang := range i18n.Languages {
			if e.Names[lang] == "" {
				t.Errorf("%s has no name in %s", e.ID, lang)
			}
		}
		if (e.Kind == KindGroup) != (len(e.Services) > 0) || (e.Kind == KindService) != (len(e.Sites) > 0) {
			t.Errorf("%s holds: %+v", e.ID, e)
		}
		for _, s := range e.Sites {
			if _, err := Rule(s); err != nil {
				t.Errorf("%s: %s: %v", e.ID, s, err)
			}
		}
	}
	if by["ai"].Names["en"] != "AI" || by["ai"].Names["zh"] != "AI 服务" || by["bahamut"].Names["en"] != "Bahamut" {
		t.Errorf("names: %v %v", by["ai"].Names, by["bahamut"].Names)
	}
	if got := strings.Join(by["cn"].Sites, " "); got != "geo:cn geoip:CN" {
		t.Errorf("cn: %s", got)
	}
}

func TestIndexRefusesShippedID(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "openai"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openai", GalleryFile), []byte("id: openai\nversion: 1.0.0\nnames: {en: OpenAI}\ndomains: [openai.com]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildIndex(root, time.Now()); err == nil || !strings.Contains(err.Error(), "ships") {
		t.Errorf("err: %v", err)
	}
}
