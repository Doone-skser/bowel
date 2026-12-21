package geodata

import (
	"encoding/binary"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The types of a domain in a GeoSite list (router.Domain_Type).
const (
	plain  = 0 // a part of the name
	regex  = 1
	suffix = 2 // the domain and every name under it
	full   = 3
)

// list is one list of the data, as far as matching needs it. cn alone has
// over 100,000 domains, so they stay in one piece of memory, gone through
// from the start: a list is asked about one typed address at a time.
type list struct {
	size int64
	mod  time.Time

	// domains are the domains but the patterns, in lower case: each its
	// type, its length as a uvarint, and its value.
	domains  []byte
	patterns []*regexp.Regexp
	nets     []netip.Prefix
}

var (
	listMu sync.Mutex
	lists  = map[string]*list{} // by the file and the list's name
)

// hasDomain says whether the GeoSite list name ("google", or "google@cn"
// for those of its domains marked cn) in the file at path has host, as the
// core matches it; ok is false when that can't be told.
func hasDomain(path, name, host string) (has, ok bool) {
	l, err := load(path, name, readDomains)
	if err != nil {
		return false, false
	}
	return l.hasDomain(strings.ToLower(strings.TrimSuffix(host, "."))), true
}

// hasAddr is hasDomain for an address and a GeoIP list.
func hasAddr(path, name, ip string) (has, ok bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false, false
	}
	a = a.Unmap().WithZone("")
	if strings.EqualFold(name, "lan") { // the core's own, with no data
		return a.IsPrivate() || a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() || a.IsLinkLocalUnicast(), true
	}
	l, err := load(path, name, readNets)
	if err != nil {
		return false, false
	}
	return slices.ContainsFunc(l.nets, func(p netip.Prefix) bool { return p.Contains(a) }), true
}

func (l *list) hasDomain(host string) bool {
	if host == "" {
		return false
	}
	for b := l.domains; len(b) > 0; {
		n, w := binary.Uvarint(b[1:])
		end := 1 + w + int(n)
		kind, v := b[0], b[1+w:end]
		b = b[end:]
		switch kind {
		case plain:
			if strings.Contains(host, string(v)) {
				return true
			}
		case suffix:
			if d := len(host) - len(v); d >= 0 && host[d:] == string(v) && (d == 0 || host[d-1] == '.') {
				return true
			}
		case full:
			if host == string(v) {
				return true
			}
		}
	}
	return slices.ContainsFunc(l.patterns, func(re *regexp.Regexp) bool { return re.MatchString(host) })
}

// load reads the list name from the file at path with read, which is given
// the entry after its name and the attributes asked for (google@cn). It is
// read again only when the file changes.
func load(path, name string, read func(l *list, entry []byte, attrs []string) error) (*list, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	name = strings.ToLower(name)
	key := path + "\x00" + name
	listMu.Lock()
	defer listMu.Unlock()
	if l := lists[key]; l != nil && l.size == fi.Size() && l.mod.Equal(fi.ModTime()) {
		return l, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	parts := strings.Split(name, "@")
	attrs := slices.DeleteFunc(parts[1:], func(a string) bool { return a == "" })
	var l *list
	r := &streamReader{rs: f, size: fi.Size()}
	err = walk(r, func(n string, end int64) (bool, error) {
		if !strings.EqualFold(n, parts[0]) {
			return true, nil
		}
		entry, err := r.readString(end - r.pos)
		if err != nil {
			return false, err
		}
		l = &list{size: fi.Size(), mod: fi.ModTime()}
		return false, read(l, []byte(entry), attrs)
	})
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, os.ErrNotExist
	}
	lists[key] = l
	return l, nil
}

// readDomains reads the domains (field 2) of a GeoSite: each a type, a
// value and its attributes, by their keys.
func readDomains(l *list, entry []byte, attrs []string) error {
	err := fields(entry, func(num int, _ uint64, d []byte) error {
		if num != 2 || d == nil {
			return nil
		}
		kind, value := uint64(plain), ""
		var marks []string
		err := fields(d, func(num int, v uint64, b []byte) error {
			switch {
			case num == 1:
				kind = v
			case num == 2:
				value = string(b)
			case num == 3 && len(attrs) > 0:
				return fields(b, func(num int, _ uint64, key []byte) error {
					if num == 1 {
						marks = append(marks, strings.ToLower(string(key)))
					}
					return nil
				})
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, a := range attrs {
			if !slices.Contains(marks, a) {
				return nil
			}
		}
		switch kind {
		case regex:
			re, err := regexp.Compile(value)
			if err != nil {
				return err
			}
			l.patterns = append(l.patterns, re)
		case plain, suffix, full:
			value = strings.ToLower(value)
			l.domains = append(l.domains, byte(kind))
			l.domains = binary.AppendUvarint(l.domains, uint64(len(value)))
			l.domains = append(l.domains, value...)
		default:
			return errFormat
		}
		return nil
	})
	l.domains = slices.Clip(l.domains)
	return err
}

// readNets reads the ranges (field 2) of a GeoIP: each an address's bytes
// and the length of its prefix.
func readNets(l *list, entry []byte, _ []string) error {
	return fields(entry, func(num int, _ uint64, d []byte) error {
		if num != 2 || d == nil {
			return nil
		}
		var ip []byte
		var bits uint64
		err := fields(d, func(num int, v uint64, b []byte) error {
			switch num {
			case 1:
				ip = b
			case 2:
				bits = v
			}
			return nil
		})
		if err != nil {
			return err
		}
		a, ok := netip.AddrFromSlice(ip)
		if !ok || bits > uint64(a.BitLen()) {
			return errFormat
		}
		l.nets = append(l.nets, netip.PrefixFrom(a, int(bits)))
		return nil
	})
}

// fields goes through the fields of a message: a number's value is v, and
// what has a length is b, never nil.
func fields(m []byte, visit func(num int, v uint64, b []byte) error) error {
	for len(m) > 0 {
		tag, n := binary.Uvarint(m)
		if n <= 0 {
			return errFormat
		}
		m = m[n:]
		var v uint64
		var b []byte
		switch tag & 7 {
		case 0, 2:
			if v, n = binary.Uvarint(m); n <= 0 {
				return errFormat
			}
			m = m[n:]
			if tag&7 == 2 {
				if v > uint64(len(m)) {
					return errFormat
				}
				b, m, v = m[:v:v], m[v:], 0
			}
		case 1, 5:
			w := 8
			if tag&7 == 5 {
				w = 4
			}
			if len(m) < w {
				return errFormat
			}
			m = m[w:]
			continue
		default:
			return errFormat
		}
		if err := visit(int(tag>>3), v, b); err != nil {
			return err
		}
	}
	return nil
}
