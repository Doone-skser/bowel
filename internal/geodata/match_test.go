package geodata

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oboo/moho/internal/routes"
)

// domain is a GeoSite list's domain of type kind, marked with attrs.
func domain(kind int, value string, attrs ...string) []byte {
	d := cat(field(1, kind), field(2, value))
	for _, a := range attrs {
		d = append(d, field(3, cat(field(1, a), field(2, 1)))...)
	}
	return field(2, d)
}

func TestHasDomain(t *testing.T) {
	path := filepath.Join(t.TempDir(), SiteFile)
	write := func(b []byte, mod time.Time) {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, mod, mod)
	}
	now := time.Now()
	write(cat(
		field(1, cat(field(1, "OTHER"), domain(suffix, "other.com"))),
		field(1, cat(field(1, "YOUTUBE"), domain(suffix, "YouTube.com"), domain(full, "yt.be"),
			domain(plain, "ytimg"), domain(regex, `^r\d+\.gvt1\.com$`), domain(suffix, "youtube.cn", "cn"))),
	), now)
	for _, c := range []struct {
		list, host string
		want       bool
	}{
		{"youtube", "www.youtube.com", true},
		{"youtube", "YouTube.com.", true},
		{"youtube", "notyoutube.com", false},
		{"youtube", "yt.be", true},
		{"youtube", "www.yt.be", false},
		{"youtube", "i.ytimg.com", true},
		{"youtube", "r12.gvt1.com", true},
		{"youtube", "rx.gvt1.com", false},
		{"youtube", "other.com", false},
		{"youtube@cn", "www.youtube.cn", true},
		{"youtube@cn", "www.youtube.com", false},
		{"youtube", "", false},
	} {
		if has, ok := hasDomain(path, c.list, c.host); !ok || has != c.want {
			t.Errorf("%s has %q: %v %v, want %v", c.list, c.host, has, ok, c.want)
		}
	}
	if _, ok := hasDomain(path, "none", "other.com"); ok {
		t.Error("a list that isn't there can tell")
	}
	if _, ok := hasDomain(path+"x", "youtube", "other.com"); ok {
		t.Error("a file that isn't there can tell")
	}
	write(field(1, cat(field(1, "YOUTUBE"), domain(suffix, "new.com"))), now.Add(time.Minute))
	if has, _ := hasDomain(path, "youtube", "www.youtube.com"); has {
		t.Error("the list wasn't read again after the file changed")
	}
}

func TestHasAddr(t *testing.T) {
	path := filepath.Join(t.TempDir(), IPFile)
	v6 := make([]byte, 16)
	v6[0], v6[1] = 0x24, 0x08
	cidr := func(ip []byte, bits int) []byte { return field(2, cat(field(1, ip), field(2, bits))) }
	if err := os.WriteFile(path, field(1, cat(field(1, "CN"), cidr([]byte{1, 0, 1, 0}, 24), cidr(v6, 16))), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		list, ip string
		want     bool
	}{
		{"CN", "1.0.1.9", true}, {"CN", "::ffff:1.0.1.9", true}, {"CN", "1.0.2.9", false}, {"CN", "2408::1", true},
		{"lan", "192.168.1.1", true}, {"lan", "1.0.1.9", false},
	} {
		if has, ok := hasAddr(path, c.list, c.ip); !ok || has != c.want {
			t.Errorf("%s has %s: %v %v, want %v", c.list, c.ip, has, ok, c.want)
		}
	}
}

// TestExplainGeoBeforeSet (#677): a GeoSite rule of a group above takes a
// host before a rule set of a group below, as at the core.
func TestExplainGeoBeforeSet(t *testing.T) {
	old, oldHolds := routes.GeoLists, routes.GeoHolds
	t.Cleanup(func() { routes.GeoLists, routes.GeoHolds = old, oldHolds })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, SiteFile), field(1, cat(field(1, "YOUTUBE"), domain(suffix, "youtube.com"))), 0o644); err != nil {
		t.Fatal(err)
	}
	Use(dir)
	all := []routes.Route{
		{ID: "media", Rules: []string{"GEOSITE,youtube"}},
		{ID: "abroad", Services: []routes.Service{{ID: "gfw", Group: "abroad", Source: "https://example.com/gfw.txt"}}},
		{ID: routes.Default},
	}
	set := func(id, host, ip string) (string, bool) { return "+." + host, true }
	if r, rule, in, _, sure := routes.ExplainSets("www.youtube.com", nil, all, set); r != "media" || rule != "GEOSITE,youtube" || in != "" || !sure {
		t.Errorf("www.youtube.com: %q by %q of %q, sure %v; want media by GEOSITE,youtube", r, rule, in, sure)
	}
	if r, _, in, _, sure := routes.ExplainSets("www.example.org", nil, all, set); r != "abroad" || in != "gfw" || !sure {
		t.Errorf("www.example.org: %q of %q, sure %v; want abroad of gfw", r, in, sure)
	}
}
