// Package pack reads service packs and group packs: the files people share
// to add a service, or a route group and the services in it, to Bowel
// (docs/product-ia.md §9.8, docs/pack-format.md §2).
//
// A pack is data. It names sites, rule sets and applications and may
// recommend an exit policy; it never holds nodes, DNS servers, ports or
// scripts. Check reads a file and says everything wrong with it; Parse is
// Check for importing, which refuses a file with any error in it.
package pack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Format is the version of the file format this package reads.
const Format = 1

// The limits of a pack (docs/pack-format.md §2.3).
const (
	MaxSize     = 256 << 10 // bytes in the file
	MaxServices = 32        // services in a group pack
	MaxSites    = 500       // entries of one service's domains
	MaxRuleSets = 8         // rule sets of one service
	MaxApps     = 16        // applications of one service on one platform
	MaxTags     = 8         // the gallery's words for a pack
)

// Kind is the shape of a pack.
type Kind string

const (
	KindService Kind = "service" // one service (§9.8)
	KindGroup   Kind = "group"   // a route group and the services in it
)

// Pack is a pack file read.
type Pack struct {
	Format   int
	ID       string // "" when the file has none; a pack from the gallery always has one
	Version  string
	MinApp   string
	Names    Text // a §9.8 file's name is Names["zh"]
	Notes    Text
	Author   string
	Homepage string
	Tags     []string // the gallery's words for it: ai, games, social…

	// Policy is a service pack's recommended policy; nil when it has none,
	// and always nil for a group pack, whose group has the policy.
	Policy *Policy
	// Group is a group pack's group; nil for a service pack.
	Group *Group
	// Services are what the pack adds: a service pack's one service, which
	// has the pack's ID and Names, or a group pack's services.
	Services []Service
}

// Kind says which shape p has.
func (p *Pack) Kind() Kind {
	if p.Group != nil {
		return KindGroup
	}
	return KindService
}

// Find is service id of a group pack; "" is a service pack's one service.
func (p *Pack) Find(id string) (Service, bool) {
	if p.Kind() == KindService {
		return p.Services[0], id == ""
	}
	i := slices.IndexFunc(p.Services, func(s Service) bool { return s.ID == id && id != "" })
	if i < 0 {
		return Service{}, false
	}
	return p.Services[i], true
}

// Text is a word or a sentence by language: zh, en, ja or zh-Hant.
type Text map[string]string

// Langs are the languages of Text.
var Langs = []string{"zh", "en", "ja", "zh-Hant"}

// In is t in lang, else in English, else in Chinese (§2.1).
func (t Text) In(lang string) string {
	for _, l := range []string{lang, "en", "zh"} {
		if s := t[l]; s != "" {
			return s
		}
	}
	return ""
}

// Service is one service: what recognises it.
type Service struct {
	ID       string
	Names    Text
	Domains  []string // as written: a domain, full:, keyword:, an IP prefix, geo:, geoip:
	RuleSets []string // HTTPS links, GitHub's and gist's pages already made raw
	Apps     Apps
	URL      string // what a dedicated window opens (Policy.Entry "window")
}

// Rules are the service's domains as mihomo writes rules, without a
// target, in the order written.
func (s Service) Rules() []string {
	out := make([]string, 0, len(s.Domains))
	for _, d := range s.Domains {
		if r, err := Rule(d); err == nil {
			out = append(out, r)
		}
	}
	return out
}

// Apps are a service's applications, by platform. Each means all of that
// application's traffic.
type Apps struct {
	Windows []string // program names: ChatGPT.exe
	MacOS   []MacApp
	Linux   []string // program names
	Android []string // package names: com.openai.chatgpt
}

// MacApp is an application on macOS: a bundle's name (ChatGPT.app) or a
// program's, and the bundle's id when given, which finds the app when it
// is renamed or its name is localised.
type MacApp struct {
	Name string
	ID   string
}

// Group is a group pack's route group.
type Group struct {
	Names  Text
	Policy Policy // never with Group: a group pack always makes its own group
}

// Policy is the exit a pack recommends (§9.8's table). It is applied only
// when first imported, after the user confirms it.
type Policy struct {
	Group    string    // "new", or a built-in group's id; "" when not given
	Lock     *bool     // 出口锁定
	Strategy *Strategy // nil when not given
	UDP      *bool     // only nodes that carry UDP
	DNS      string    // "node" or ""
	IPv6     string    // "refuse" or ""
	QUIC     string    // "allow", "block" or ""
	Entry    string    // "tun", "window" or ""
}

// Strategy is how nodes are chosen, by region, since a pack can't know the
// user's nodes: a node picked in one region (fixed), the fastest in some
// (region), or one in each, in order (order).
type Strategy struct {
	Mode    string   // "fixed", "region" or "order"
	Regions []string // country codes, in capitals; one for fixed
}

// Mode is how strictly Check reads a pack.
type Mode int

const (
	// Import is for a pack imported from a link or a file.
	Import Mode = iota
	// Gallery is for a pack in the gallery: it also needs an id and a
	// version, and may not take whole countries (geo:cn, geoip:CN) or
	// keywords shorter than 4 characters, which Import only warns of.
	Gallery
)

// Finding is one thing Check found, at a field of the pack: an error,
// which keeps it from being imported, or a warning.
type Finding struct {
	Path string // services[2].apps.macos[0].id; "" for the whole file
	Msg  string
	Warn bool
}

func (f Finding) String() string {
	p := f.Path
	if p == "" {
		p = "pack"
	}
	if f.Warn {
		return p + ": warning: " + f.Msg
	}
	return p + ": " + f.Msg
}

// Findings are what Check found, errors first.
type Findings []Finding

// Errors counts the errors among fs.
func (fs Findings) Errors() int {
	n := 0
	for _, f := range fs {
		if !f.Warn {
			n++
		}
	}
	return n
}

// Err is fs's errors as one error, nil when there are none.
func (fs Findings) Err() error {
	var errs []error
	for _, f := range fs {
		if !f.Warn {
			errs = append(errs, errors.New(f.String()))
		}
	}
	return errors.Join(errs...)
}

// Parse reads a pack to import it: nil and the errors when it has any.
// Check has the warnings as well.
func Parse(data []byte) (*Pack, error) {
	p, fs := Check(data, Import)
	if err := fs.Err(); err != nil {
		return nil, err
	}
	return p, nil
}

// Check reads a pack and checks it in mode m. The pack is nil when the
// file can't be read as one at all, and only to be used when the findings
// have no error.
func Check(data []byte, m Mode) (*Pack, Findings) {
	raw, err := decode(data)
	if err != nil {
		return nil, Findings{{Msg: err.Error()}}
	}
	c := &checker{mode: m}
	p := c.pack(raw)
	// Errors first, each kind in the order found.
	var out Findings
	for _, warn := range []bool{false, true} {
		for _, f := range c.out {
			if f.Warn == warn {
				out = append(out, f)
			}
		}
	}
	return p, out
}

// decode reads data as YAML, or as JSON when it is an object, into a
// mapping of plain values.
func decode(data []byte) (map[string]any, error) {
	if len(data) > MaxSize {
		return nil, fmt.Errorf("the file is %d KB, more than a pack's %d KB", (len(data)+1023)>>10, MaxSize>>10)
	}
	var v any
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '{' {
		// JSON is YAML, but a JSON file indented with tabs is not, and
		// json reports a mistake in it better.
		d := json.NewDecoder(bytes.NewReader(t))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			return nil, fmt.Errorf("not JSON: %v", err)
		}
		if d.More() {
			return nil, errors.New("not JSON: more after the object")
		}
	} else if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("not YAML: %s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if v == nil {
		return nil, errors.New("the file is empty")
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not a pack: the file must be a mapping of fields (name, domains, apps…)")
	}
	return o, nil
}
