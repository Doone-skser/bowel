package pack

// The route groups and services Bowel ships are in the gallery too
// (routes.Shipped), beside the packs. They have no file there: every copy
// has them, and what one opens is its own. Their address is their card on
// the gallery's page, which a version from before this can't import as a
// pack, rather than a file it would install beside its own.

import (
	"net/url"
	"strings"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

// ShippedSince is the first version that opens ShippedLink.
const ShippedSince = "0.5.9"

// ShippedLink is the address in the gallery of the route group or service
// Bowel ships as id.
func (g *Catalog) ShippedLink(id string) string {
	return strings.TrimSuffix(g.indexURL(), "index.json") + "#" + id
}

// Shipped is the route group or service Bowel ships that link is the
// address of (ShippedLink).
func (g *Catalog) Shipped(link string) (routes.Stock, bool) {
	link = strings.TrimSpace(link)
	if _, in := g.In(link); !in {
		return routes.Stock{}, false
	}
	u, err := url.Parse(link)
	base, err2 := url.Parse(g.indexURL())
	if err != nil || err2 != nil || u.EscapedPath() != base.Path[:strings.LastIndex(base.Path, "/")+1] {
		return routes.Stock{}, false
	}
	return routes.ShippedAs(u.Fragment)
}

// ShippedEntry is one of them as the gallery's page shows it.
type ShippedEntry struct {
	ID    string `json:"id"`
	Kind  Kind   `json:"kind"`
	Names Text   `json:"names"`
	// Services are a group's, by their ids.
	Services []string `json:"services,omitempty"`
	// Sites are a service's, as a pack writes them.
	Sites []string `json:"sites,omitempty"`
}

// ShippedEntries are routes.Shipped in every language. It changes the
// interface's language while it runs: only a command may call it.
func ShippedEntries() []ShippedEntry {
	defer i18n.Set(i18n.Lang())
	var out []ShippedEntry
	for _, lang := range i18n.Languages {
		i18n.Set(lang)
		all := routes.Build(routes.Plan{}, nil)
		for i, st := range routes.Shipped() {
			if i == len(out) {
				out = append(out, ShippedEntry{ID: st.ID, Kind: KindService, Names: Text{}})
				if st.Grouped {
					out[i].Kind, out[i].Services = KindGroup, st.Services
				}
			}
			for _, g := range all {
				if st.Grouped && g.ID == st.ID {
					out[i].Names[lang] = routes.Title(g)
				}
				for _, s := range g.Services {
					if st.Grouped || s.ID != st.ID {
						continue
					}
					out[i].Names[lang] = routes.ServiceTitle(s)
					if len(out[i].Sites) == 0 {
						for _, r := range s.Rules {
							out[i].Sites = append(out[i].Sites, entryFor(r))
						}
					}
				}
			}
		}
	}
	return out
}

// entryFor is r as a pack's domains have it: what Rule reads back.
func entryFor(r routes.Rule) string {
	switch r.Kind {
	case routes.KindGeo:
		return "geo:" + r.Value
	case routes.KindGeoIP:
		return "geoip:" + r.Value
	case routes.KindDomain:
		return "full:" + r.Value
	case routes.KindKeyword:
		return "keyword:" + r.Value
	}
	return r.Value
}
