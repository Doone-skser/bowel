package core

import (
	"reflect"
	"testing"
)

// A group given a test URL is tested on it where the core chooses by its
// tests, without the statuses that were for the URL before; a select group,
// and every group given none, goes to the core as written.
func TestImportedGroupURLs(t *testing.T) {
	const src = `proxies: [{name: A, type: direct}]
proxy-groups:
  - {name: Auto, type: url-test, proxies: [A], url: "http://old/204", interval: 60, expected-status: 204}
  - {name: Back, type: fallback, proxies: [A], url: "http://old/204", interval: 60, expected-status: 204}
  - {name: Hand, type: select, proxies: [Auto, A], url: "http://old/204"}
rules: ["MATCH,Hand"]
`
	const mesh = "http://10.0.0.2/"
	im := mustParse(t, src)
	plain := buildImported(t, Input{Imported: im})
	got := buildImported(t, Input{Imported: im, GroupURLs: map[string]string{"Auto": mesh, "Hand": mesh, "Gone": mesh}})
	auto := groupNamed(t, got, "Auto")
	if auto["url"] != mesh || auto["expected-status"] != nil || auto["interval"] != 60 {
		t.Errorf("Auto = %v", auto)
	}
	for _, name := range []string{"Back", "Hand"} {
		if was, now := groupNamed(t, plain, name), groupNamed(t, got, name); !reflect.DeepEqual(was, now) {
			t.Errorf("%s = %v, want it as written: %v", name, now, was)
		}
	}
	if g, _ := im.GroupOf("Auto"); g["url"] != "http://old/204" || g["expected-status"] != 204 {
		t.Errorf("the config itself changed: %v", g)
	}
	// Under bowel's own groups the same.
	merged := buildImported(t, Input{Below: im, GroupURLs: map[string]string{"Auto": mesh}})
	if g := groupNamed(t, merged, "Auto"); g["url"] != mesh || groupNamed(t, merged, "Back")["url"] != "http://old/204" {
		t.Errorf("merged: %v", g)
	}
}
