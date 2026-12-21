// Package geodata reads which lists the core's GeoSite and GeoIP data
// hold, so that a rule naming one can be checked before the core sees it:
// mihomo refuses a whole config over one GEOSITE or GEOIP rule whose list
// isn't there (config.parseRules, v1.19.33).
package geodata

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/routes"
)

// The files the core reads, next to its config.
const (
	SiteFile = "GeoSite.dat"
	IPFile   = "GeoIP.dat"
)

// Use makes rules check GeoSite and GeoIP lists against the data in dir,
// the core's (routes.GeoLists), has routes.Explain look in them
// (routes.GeoHolds), and reads their names in the background, so that
// the first rule typed doesn't wait for it.
func Use(dir string) {
	routes.GeoLists = func(kind string) ([]string, bool) {
		f := SiteFile
		if kind == routes.KindGeoIP {
			f = IPFile
		}
		names, err := Lists(filepath.Join(dir, f))
		return names, err == nil
	}
	routes.GeoHolds = func(kind, list, host, ip string) (bool, bool) {
		if kind == routes.KindGeoIP {
			return hasAddr(filepath.Join(dir, IPFile), list, ip)
		}
		return hasDomain(filepath.Join(dir, SiteFile), list, host)
	}
	go func() {
		for _, f := range []string{SiteFile, IPFile} {
			_, _ = Lists(filepath.Join(dir, f))
		}
	}()
}

type cached struct {
	size  int64
	mod   time.Time
	names []string
}

var (
	mu    sync.Mutex
	cache = map[string]cached{}
)

// Lists are the names of the lists in a GeoSite.dat or a GeoIP.dat, in
// lower case, as the core looks them up, and sorted. A file is read again
// only when it changes.
func Lists(path string) ([]string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	c, ok := cache[path]
	mu.Unlock()
	if ok && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
		return c.names, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := parseStream(f, fi.Size())
	if err != nil {
		return nil, err
	}
	mu.Lock()
	cache[path] = cached{fi.Size(), fi.ModTime(), names}
	mu.Unlock()
	return names, nil
}

var errFormat = errors.New("geodata: not a GeoSite or GeoIP file")

// streamReader scans a GeoSite/GeoIP protobuf file with a small fixed buffer
// and seeks past domain/CIDR payloads instead of reading tens of megabytes
// into memory at startup.
type streamReader struct {
	rs   io.ReadSeeker
	size int64
	pos  int64 // logical offset of next unread byte
	buf  [4096]byte
	i, n int
}

func (r *streamReader) readByte() (byte, error) {
	if r.i >= r.n {
		if r.pos >= r.size {
			return 0, io.EOF
		}
		n, err := r.rs.Read(r.buf[:])
		if n == 0 {
			if err == nil {
				err = io.EOF
			}
			return 0, err
		}
		r.i, r.n = 0, n
	}
	b := r.buf[r.i]
	r.i++
	r.pos++
	return b, nil
}

func (r *streamReader) uvarint(limit int64) (uint64, error) {
	var x uint64
	var s uint
	for i := 0; i < binary.MaxVarintLen64; i++ {
		if r.pos >= limit {
			return 0, errFormat
		}
		b, err := r.readByte()
		if err != nil {
			return 0, errFormat
		}
		if b < 0x80 {
			if i == binary.MaxVarintLen64-1 && b > 1 {
				return 0, errFormat
			}
			return x | uint64(b)<<s, nil
		}
		x |= uint64(b&0x7f) << s
		s += 7
	}
	return 0, errFormat
}

func (r *streamReader) skipTo(target int64) error {
	if target < r.pos || target > r.size {
		return errFormat
	}
	d := target - r.pos
	if d == 0 {
		return nil
	}
	if d <= int64(r.n-r.i) {
		r.i += int(d)
		r.pos = target
		return nil
	}
	if _, err := r.rs.Seek(target, io.SeekStart); err != nil {
		return err
	}
	r.i, r.n, r.pos = 0, 0, target
	return nil
}

func (r *streamReader) skipWire(wire int, limit int64) error {
	switch wire {
	case 0:
		_, err := r.uvarint(limit)
		return err
	case 1:
		if r.pos+8 > limit {
			return errFormat
		}
		return r.skipTo(r.pos + 8)
	case 5:
		if r.pos+4 > limit {
			return errFormat
		}
		return r.skipTo(r.pos + 4)
	}
	return errFormat
}

func (r *streamReader) readString(n int64) (string, error) {
	if n < 0 || r.pos+n > r.size {
		return "", errFormat
	}
	out := make([]byte, n)
	got := int64(0)
	for got < n {
		if r.i < r.n {
			k := copy(out[got:], r.buf[r.i:r.n])
			r.i += k
			r.pos += int64(k)
			got += int64(k)
			continue
		}
		k, err := r.rs.Read(out[got:])
		r.pos += int64(k)
		got += int64(k)
		if err != nil {
			if got == n && errors.Is(err, io.EOF) {
				break
			}
			return "", errFormat
		}
		if k == 0 {
			return "", errFormat
		}
	}
	return string(out), nil
}

// parseStream reads the names out of a GeoSiteList or a GeoIPList without
// buffering the whole file in memory.
func parseStream(rs io.ReadSeeker, size int64) ([]string, error) {
	var names []string
	err := walk(&streamReader{rs: rs, size: size}, func(name string, _ int64) (bool, error) {
		names = append(names, strings.ToLower(name))
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// walk goes through the entries (field 1) of a list of lists, each with its
// name first (field 1, country_code) and then its domains or ranges, which
// are sought past. visit is given the name, with r just after it, and where
// the entry ends; it says whether to go on.
func walk(r *streamReader, visit func(name string, end int64) (bool, error)) error {
	for r.pos < r.size {
		v, err := r.uvarint(r.size)
		if err != nil {
			return errFormat
		}
		field, wire := v>>3, int(v&7)
		if wire != 2 {
			if err := r.skipWire(wire, r.size); err != nil {
				return errFormat
			}
			continue
		}
		n, err := r.uvarint(r.size)
		if err != nil || n > uint64(r.size-r.pos) {
			return errFormat
		}
		end := r.pos + int64(n)
		if field == 1 {
			name, ok, err := entryName(r, end)
			if err != nil {
				return err
			}
			if ok {
				if more, err := visit(name, end); err != nil || !more {
					return err
				}
			}
		}
		if err := r.skipTo(end); err != nil {
			return errFormat
		}
	}
	return nil
}

func entryName(r *streamReader, limit int64) (string, bool, error) {
	for r.pos < limit {
		v, err := r.uvarint(limit)
		if err != nil {
			return "", false, errFormat
		}
		field, wire := v>>3, int(v&7)
		if wire != 2 {
			if err := r.skipWire(wire, limit); err != nil {
				return "", false, errFormat
			}
			continue
		}
		n, err := r.uvarint(limit)
		if err != nil || n > uint64(limit-r.pos) {
			return "", false, errFormat
		}
		if field == 1 {
			s, err := r.readString(int64(n))
			return s, err == nil, err
		}
		if err := r.skipTo(r.pos + int64(n)); err != nil {
			return "", false, errFormat
		}
	}
	return "", false, nil
}
