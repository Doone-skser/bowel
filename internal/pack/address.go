package pack

// A link to one of the gallery's own files, as the page at bowel.dev/packs/
// opens (bowel://add-pack?url=https://bowel.dev/packs/files/<id>-<version>.yaml):
// it stands for the gallery's pack of that id, which is then read through
// the signed index, whatever version the link names.

import (
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/idna"
)

// fileName is where a pack's file is in the gallery, relative to the index.
func fileName(id, version string) string { return "files/" + id + "-" + version + ".yaml" }

// isFileOf says whether rel is the file of some version of pack id. An id
// may hold hyphens, and no id a dot: only one id fits a file.
func isFileOf(rel, id string) bool {
	rest, ok := strings.CutPrefix(rel, "files/"+id+"-")
	if !ok {
		return false
	}
	version, ok := strings.CutSuffix(rest, ".yaml")
	return ok && semverRe.MatchString(version)
}

// origin is the host and port of https link u as they are dialled.
func origin(u *url.URL) (host, port string) {
	host = strings.ToLower(u.Hostname())
	if a, err := idna.Lookup.ToASCII(host); err == nil { // as net/http does: ｂowel.dev is bowel.dev
		host = a
	}
	port = u.Port()
	if port == "" {
		port = "443"
	}
	return strings.TrimSuffix(host, "."), port
}

// In says whether link leads into the gallery's directory, the index's, at
// its https origin. Such a link is never fetched as any other is: what it
// names comes through the signed index or not at all. That holds however
// the link is written; rel, the path under the directory, is "" unless it
// is written plainly, with no "..", encoded part or the like.
func (g *Catalog) In(link string) (rel string, in bool) {
	base, err := url.Parse(g.indexURL())
	if err != nil || base.Scheme != "https" {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return "", false
	}
	bh, bp := origin(base)
	if h, p := origin(u); h != bh || p != bp {
		return "", false
	}
	dir := base.Path[:strings.LastIndex(base.Path, "/")+1]
	clean := path.Clean("/" + strings.ReplaceAll(u.Path, `\`, "/"))
	if !strings.HasPrefix(clean+"/", dir) {
		return "", false
	}
	if clean != u.Path || u.EscapedPath() != u.Path || !strings.EqualFold(u.Hostname(), base.Hostname()) {
		return "", true
	}
	return strings.TrimPrefix(clean, dir), true
}

// IsFileOf says whether link is the gallery's file of pack id, of any
// version.
func (g *Catalog) IsFileOf(link, id string) bool {
	rel, _ := g.In(link)
	return isFileOf(rel, id)
}

// At is the entry of idx whose file link is, of any version.
func (g *Catalog) At(idx *Index, link string) (Entry, bool) {
	if idx == nil {
		return Entry{}, false
	}
	rel, _ := g.In(link)
	for _, e := range idx.Packs {
		if isFileOf(rel, e.ID) {
			return e, true
		}
	}
	return Entry{}, false
}
