package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/oboo/moho/internal/pack"
)

// The page shows what contents.json says: it has to be everything the file
// takes, for a service pack and a group pack alike.
func TestContents(t *testing.T) {
	root := t.TempDir()
	write := func(id, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, id, pack.GalleryFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("one", `
id: one
version: 1.2.0
names: {en: One}
domains: [one.example, "full:api.one.example"]
rulesets: [https://github.com/someone/lists/blob/main/one.yaml]
apps:
  windows: [One.exe]
  macos: [{name: One.app, id: example.one}]
  linux: [one]
  android: [example.one]
`)
	write("pair", `
id: pair
version: 1.0.0
names: {en: Pair}
group: {names: {en: Pair}}
services:
  - {id: aa, names: {en: A}, domains: [a.example]}
  - {id: bb, names: {en: B}, domains: [b.example]}
`)
	b, err := pack.BuildIndex(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	j, err := contents(b)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string][]service
	if err := json.Unmarshal(j, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string][]service{
		"files/one-1.2.0.yaml": {{
			Names:    pack.Text{"en": "One"},
			Sites:    []string{"one.example", "full:api.one.example"},
			Apps:     map[string][]string{"windows": {"One.exe"}, "macos": {"One.app"}, "linux": {"one"}, "android": {"example.one"}},
			RuleSets: []string{"https://raw.githubusercontent.com/someone/lists/main/one.yaml"},
		}},
		"files/pair-1.0.0.yaml": {
			{Names: pack.Text{"en": "A"}, Sites: []string{"a.example"}},
			{Names: pack.Text{"en": "B"}, Sites: []string{"b.example"}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("contents:\n got %+v\nwant %+v", got, want)
	}
	for _, e := range b.Index.Packs {
		if len(got[e.File]) != e.Services {
			t.Errorf("%s: %d services in the contents, %d in the index", e.File, len(got[e.File]), e.Services)
		}
	}
}
