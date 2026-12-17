package pack

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/oboo/moho/internal/routes"
)

// Rule is an entry of a service's domains as mihomo writes the rule,
// without its target. The entries are written as the built-in services'
// are (routes/services.go): a domain is it and every name under it
// (DOMAIN-SUFFIX), geo:x a GeoSite list, geoip:x a GeoIP list (no-resolve);
// and besides, full:x that name only (DOMAIN), keyword:x any name with x in
// it (DOMAIN-KEYWORD), and an address or a prefix (IP-CIDR or IP-CIDR6,
// no-resolve).
func Rule(entry string) (string, error) {
	r, err := parseEntry(entry)
	if err != nil {
		return "", err
	}
	switch r.Kind {
	case routes.KindSuffix:
		return "DOMAIN-SUFFIX," + r.Value, nil
	case routes.KindIP:
		if p, err := netip.ParsePrefix(r.Value); err == nil && p.Addr().Is6() {
			return "IP-CIDR6," + r.Value + ",no-resolve", nil
		}
	}
	// The rest as a rule of the user's is written.
	return r.Mihomo(), nil
}

// parseEntry reads an entry of domains into the rule of the user's it
// stands for. It refuses what a person may type into the rules page but a
// pack mustn't hold: a link, "*.x", a rule as mihomo writes it, ports.
func parseEntry(entry string) (routes.UserRule, error) {
	if entry == "" {
		return routes.UserRule{}, errors.New("an empty entry")
	}
	if strings.ContainsAny(entry, ", \t\r\n") {
		return routes.UserRule{}, fmt.Errorf("%q: one site an entry, with no commas or spaces", entry)
	}
	if strings.Contains(entry, "://") {
		return routes.UserRule{}, fmt.Errorf("%q: write the domain alone, as example.com", entry)
	}
	kind, value := routes.KindSuffix, entry
	if p, v, ok := strings.Cut(entry, ":"); ok {
		switch p {
		case "geo":
			kind, value = routes.KindGeo, v
		case "geoip":
			kind, value = routes.KindGeoIP, v
		case "full":
			kind, value = routes.KindDomain, v
		case "keyword":
			kind, value = routes.KindKeyword, v
		default:
			if _, err := netip.ParsePrefix(entry); err == nil {
				kind = routes.KindIP
			} else if _, err := netip.ParseAddr(entry); err == nil {
				kind = routes.KindIP
			} else {
				return routes.UserRule{}, fmt.Errorf("%q: unknown prefix %q (known: geo:, geoip:, full:, keyword:)", entry, p+":")
			}
		}
	} else if _, err := netip.ParsePrefix(entry); err == nil {
		kind = routes.KindIP
	} else if _, err := netip.ParseAddr(entry); err == nil {
		kind = routes.KindIP
	}
	if value == "" {
		return routes.UserRule{}, fmt.Errorf("%q: nothing after the prefix", entry)
	}
	switch kind {
	case routes.KindSuffix, routes.KindDomain:
		// routes reads a link, a port and "*.x" out of what is typed.
		if strings.ContainsAny(value, "/*:") || strings.HasPrefix(value, ".") {
			return routes.UserRule{}, fmt.Errorf("%q: write the domain alone, as example.com", entry)
		}
	case routes.KindKeyword, routes.KindGeo, routes.KindGeoIP:
		if strings.Contains(value, ":") {
			return routes.UserRule{}, fmt.Errorf("%q: one prefix an entry", entry)
		}
	}
	r, err := routes.ParseRule(kind, value, "")
	if err != nil {
		return routes.UserRule{}, fmt.Errorf("%q: %v", entry, err)
	}
	if r.Kind != kind { // ParseRule goes by what text says of itself
		return routes.UserRule{}, fmt.Errorf("%q: not a %s", entry, routes.KindName(kind))
	}
	return r, nil
}

// wholeCountry says whether a rule takes a whole country's sites or
// addresses, or all of the world's but one country's: geoip:CN, geo:cn,
// geo:geolocation-!cn, geo:tld-cn.
func wholeCountry(r routes.UserRule) bool {
	v := strings.ToLower(r.Value)
	switch r.Kind {
	case routes.KindGeoIP:
		return len(v) == 2 || strings.HasPrefix(v, "!")
	case routes.KindGeo:
		list, _, _ := strings.Cut(v, "@")
		return len(list) == 2 || strings.HasPrefix(list, "geolocation-") || strings.HasPrefix(list, "tld-")
	}
	return false
}

// MinKeyword is the shortest keyword the gallery takes: a shorter one is
// in too many names.
const MinKeyword = 4

// RawLink is link with GitHub's and gist's pages made the files' raw links
// (§9.8 来源): github.com/<user>/<repo>/blob/<branch>/<path> is
// raw.githubusercontent.com/<user>/<repo>/<branch>/<path>, and
// gist.github.com/<user>/<id> gist.githubusercontent.com/<user>/<id>/raw,
// which is the gist's file when it has one. changed says whether it was
// rewritten. A gist page's link to one of several files
// (#file-rules-yaml) can't be: the anchor doesn't say the file's name.
func RawLink(link string) (raw string, changed bool, err error) {
	u, err := url.Parse(link)
	if err != nil {
		return link, false, err
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "www.github.com":
		// <user>/<repo>/(blob|raw)/<branch>/<path…>
		if len(parts) >= 5 && (parts[2] == "blob" || parts[2] == "raw") {
			u.Host = "raw.githubusercontent.com"
			u.Path = "/" + strings.Join(append(parts[:2:2], parts[3:]...), "/")
			u.RawPath, u.RawQuery = "", "" // ?plain=1 is the page's
			return u.String(), true, nil
		}
	case "gist.github.com":
		if strings.HasPrefix(u.Fragment, "file-") {
			return link, false, errors.New("a link to one file of a gist's page: use the file's Raw link")
		}
		switch {
		case len(parts) == 2:
			u.Path = "/" + parts[0] + "/" + parts[1] + "/raw"
		case len(parts) >= 3 && parts[2] == "raw":
		default:
			return link, false, nil
		}
		u.Host = "gist.githubusercontent.com"
		u.RawPath, u.RawQuery, u.Fragment = "", "", ""
		return u.String(), true, nil
	}
	return link, false, nil
}
