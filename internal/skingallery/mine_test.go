package skingallery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const ownSkin = `{"format":1,"id":"frost","version":"0.1.0","names":{"zh":"霜","en":"Frost"}}`

func ownPack(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestSave: the user's own pack is copied under its id from a folder of any
// name, without dot files, and never over a pack that isn't theirs.
func TestSave(t *testing.T) {
	root := t.TempDir()
	s := &Store{Dir: filepath.Join(root, "skins"), Mine: filepath.Join(root, "my-skins"), Builtin: []string{"paper"}}
	p, err := s.Save(ownPack(t, map[string]string{"skin.json": ownSkin, ".DS_Store": "x"}))
	if err != nil || p.ID != "frost" || !p.Mine {
		t.Fatalf("%+v %v", p, err)
	}
	if fileExists(filepath.Join(p.Dir, ".DS_Store")) {
		t.Error("a dot file was kept")
	}
	if in := s.Installed(); len(in) != 1 || !in[0].Mine {
		t.Errorf("installed: %+v", in)
	}
	if up := s.Updates(&Index{Packs: []Entry{{ID: "frost", Version: "9.0.0"}}}); len(up) != 0 {
		t.Error("the gallery offers to update the user's own")
	}
	if err := s.Install(context.Background(), Entry{ID: "frost", Version: "9.0.0"}); !errors.Is(err, ErrMine) {
		t.Errorf("a download over it: %v", err)
	}
	if _, err := s.Save(ownPack(t, map[string]string{"skin.json": `{"format":1,"id":"paper","version":"1.0.0","names":{"zh":"纸","en":"Paper"}}`})); !errors.Is(err, ErrTaken) {
		t.Errorf("a built-in's id: %v", err)
	}
	// A bad edit leaves the one kept as it was.
	if _, err := s.Save(ownPack(t, map[string]string{"skin.json": ownSkin, "run.sh": "x"})); err == nil {
		t.Error("a script was taken")
	}
	link := ownPack(t, map[string]string{"skin.json": ownSkin})
	if os.Symlink("/etc/hosts", filepath.Join(link, "LICENSE")) == nil {
		if _, err := s.Save(link); err == nil {
			t.Error("a link was followed")
		}
	}
	if m, err := readMeta(p.Dir); err != nil || m.ID != "frost" || fileExists(filepath.Join(p.Dir, "run.sh")) {
		t.Errorf("the one kept: %+v %v", m, err)
	}
	if ents, _ := os.ReadDir(s.Mine); len(ents) != 1 {
		t.Errorf("left behind: %v", ents)
	}
	if err := s.Remove("frost"); err != nil || len(s.Installed()) != 0 {
		t.Errorf("remove: %v", err)
	}
}
