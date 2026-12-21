package main

import (
	"encoding/json"
	"fmt"

	"github.com/oboo/moho/internal/pack"
)

// contentsFile is what the gallery's page, site/packs/packs.js, reads beside
// the index to show a pack's sites, apps and rule sets. It is made here, by
// the parser the app reads packs with, so that the page needs no YAML parser
// of its own and can't read a file differently. It is not signed and the app
// never reads it: the app goes by the index and the files.
const contentsFile = "contents.json"

type service struct {
	Names    pack.Text           `json:"names"`
	Sites    []string            `json:"sites,omitempty"` // as the pack writes them
	Apps     map[string][]string `json:"apps,omitempty"`  // by platform: windows, macos, linux, android
	RuleSets []string            `json:"rulesets,omitempty"`
}

// contents is contents.json for b: each pack's services by the name of its
// file in the index, which changes with the version, so that a page holding
// an older index never shows another version's contents.
func contents(b *pack.Build) ([]byte, error) {
	out := map[string][]service{}
	for name, data := range b.Files {
		p, fs := pack.Check(data, pack.Gallery)
		if err := fs.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		var list []service
		for _, sv := range p.Services {
			s := service{Names: sv.Names, Sites: sv.Domains, Apps: map[string][]string{}, RuleSets: sv.RuleSets}
			add := func(platform string, apps []string) {
				if len(apps) > 0 {
					s.Apps[platform] = apps
				}
			}
			var mac []string
			for _, a := range sv.Apps.MacOS {
				mac = append(mac, a.Name)
			}
			add("windows", sv.Apps.Windows)
			add("macos", mac)
			add("linux", sv.Apps.Linux)
			add("android", sv.Apps.Android)
			list = append(list, s)
		}
		out[name] = list
	}
	j, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return append(j, '\n'), nil
}

// shippedFile is the route groups and services Bowel ships
// (pack.ShippedEntries), which the page lists with the packs. Unsigned and
// for the page alone, as contentsFile is: the app opens its own.
const shippedFile = "shipped.json"

func shipped() ([]byte, error) {
	j, err := json.Marshal(map[string]any{"minApp": pack.ShippedSince, "packs": pack.ShippedEntries()})
	if err != nil {
		return nil, err
	}
	return append(j, '\n'), nil
}
