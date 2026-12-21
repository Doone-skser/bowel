package pack

// The gallery of packs (docs/pack-format.md §6), built as the skin
// gallery is (docs/skin-format.md, "The gallery"): packs/<id>/pack.yaml in
// the repository, checked on every pull request; on main, CI writes
// index.json listing each with its file's hash, signs it with the release
// key, and publishes it, the files and the schema under bowel.dev/packs/.
// The app trusts only an index that key signed, and a file only when its
// hash is the index's: a pack from the gallery is signed from end to end,
// apart from the rule sets it links to, which the confirmation lists.

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/skingallery"
)

// IndexFormat is the version of index.json this package reads and writes.
const IndexFormat = 1

// DefaultIndexURL is where CI publishes the index.
const DefaultIndexURL = "https://bowel.dev/packs/index.json"

// ReleaseKey is the key that signs the index: the release key, which
// signs app updates and the skin gallery too.
const ReleaseKey = skingallery.ReleaseKey

// IndexTTL is how long the app uses an index it fetched before fetching
// it again, unless asked to.
const IndexTTL = time.Hour

const (
	maxIndex = 4 << 20
	maxSig   = 4 << 10
)

// Index is index.json: every pack the gallery offers.
type Index struct {
	Format    int     `json:"format"`
	Generated string  `json:"generated,omitempty"` // RFC 3339
	Packs     []Entry `json:"packs"`
}

// Entry is one pack in the index: what the gallery shows of it before it
// is downloaded, and where its file is, relative to the index.
type Entry struct {
	ID       string   `json:"id"`
	Version  string   `json:"version"`
	MinApp   string   `json:"minApp,omitempty"`
	Kind     Kind     `json:"kind"`
	Names    Text     `json:"names"`
	Notes    Text     `json:"notes,omitempty"`
	Author   string   `json:"author,omitempty"`
	Homepage string   `json:"homepage,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	File     string   `json:"file"`
	SHA256   string   `json:"sha256"`
	Size     int      `json:"size"`
	// What it adds, for the gallery's line about it.
	Services int      `json:"services"`        // 1 for a service pack
	Sites    int      `json:"sites"`           // entries of domains, every service's
	Apps     int      `json:"apps"`            // on every platform, every service's
	Hosts    []string `json:"hosts,omitempty"` // of the rule sets it links to
}

// Name is the entry's name in lang (Text.In).
func (e Entry) Name(lang string) string { return e.Names.In(lang) }

// Note is the entry's note in lang (Text.In).
func (e Entry) Note(lang string) string { return e.Notes.In(lang) }

// Terms are what a search looks in: the entry's id, its names and notes in
// every language, and its tags.
func (e Entry) Terms() []string {
	out := append([]string{e.ID}, e.Tags...)
	for _, l := range Langs {
		out = append(out, e.Names[l], e.Notes[l])
	}
	return out
}

// entryOf is what the index says of p, whose file is data at file.
func entryOf(p *Pack, data []byte, file string) Entry {
	e := Entry{
		ID: p.ID, Version: p.Version, MinApp: p.MinApp, Kind: p.Kind(),
		Names: p.Names, Notes: p.Notes, Author: p.Author, Homepage: p.Homepage, Tags: p.Tags,
		File: file, SHA256: Sum(data), Size: len(data), Services: len(p.Services),
	}
	for _, sv := range p.Services {
		e.Sites += len(sv.Domains)
		e.Apps += sv.Apps.Count()
		for _, src := range sv.RuleSets {
			if h := Host(src); h != "" && !slices.Contains(e.Hosts, h) {
				e.Hosts = append(e.Hosts, h)
			}
		}
	}
	return e
}

// ---- Building it (CI) ----

// GalleryFile is the name of a pack's file in its folder of the gallery.
const GalleryFile = "pack.yaml"

// Build is what BuildIndex makes.
type Build struct {
	Index Index
	JSON  []byte            // index.json as published
	Files map[string][]byte // name → file, relative to the index
}

// BuildIndex reads every root/<id>/pack.yaml, checks it as the gallery
// does (Check in Gallery mode, and the schema), and lists it. The folder
// must be named as the pack's id. It refuses the whole build when any pack
// fails, naming each.
func BuildIndex(root string, now time.Time) (*Build, error) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	b := &Build{Index: Index{Format: IndexFormat, Generated: now.UTC().Format(time.RFC3339)}, Files: map[string][]byte{}}
	var bad []string
	for _, d := range ents {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, d.Name(), GalleryFile))
		if errors.Is(err, os.ErrNotExist) {
			bad = append(bad, fmt.Sprintf("%s: no %s", d.Name(), GalleryFile))
			continue
		}
		if err != nil {
			return nil, err
		}
		p, fs := CheckGallery(data)
		if p != nil && p.ID != "" && p.ID != d.Name() {
			fs = append(Findings{{Path: "id", Msg: fmt.Sprintf("%q, but the folder is %s: name the folder as the id", p.ID, d.Name())}}, fs...)
		}
		if _, taken := routes.ShippedAs(d.Name()); taken {
			fs = append(Findings{{Path: "id", Msg: fmt.Sprintf("%q is a route group or service Bowel ships: choose another id", d.Name())}}, fs...)
		}
		if fs.Errors() > 0 {
			bad = append(bad, fmt.Sprintf("%s:\n  %s", d.Name(), strings.ReplaceAll(fs.Err().Error(), "\n", "\n  ")))
			continue
		}
		name := fileName(p.ID, p.Version)
		b.Files[name] = data
		b.Index.Packs = append(b.Index.Packs, entryOf(p, data, name))
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("packs that don't pass the checks:\n%s", strings.Join(bad, "\n"))
	}
	sort.Slice(b.Index.Packs, func(i, j int) bool { return b.Index.Packs[i].ID < b.Index.Packs[j].ID })
	b.JSON, err = json.MarshalIndent(b.Index, "", "  ")
	if err != nil {
		return nil, err
	}
	b.JSON = append(b.JSON, '\n')
	return b, nil
}

// CheckGallery is what the gallery checks of a pack: Check in Gallery
// mode, then the schema, whose findings come after Check's errors.
func CheckGallery(data []byte) (*Pack, Findings) {
	p, fs := Check(data, Gallery)
	if fs.Errors() == 0 {
		fs = append(SchemaFindings(data), fs...)
	}
	return p, fs
}

// Write puts the build under out: index.json, index.json.sig when sig is
// not empty, the files, and schema.json, which editors read by the $id
// a pack's $schema names.
func (b *Build) Write(out, sig string) error {
	write := func(rel string, body []byte) error {
		p := filepath.Join(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return os.WriteFile(p, body, 0o644)
	}
	for name, f := range b.Files {
		if err := write(name, f); err != nil {
			return err
		}
	}
	if err := write("schema.json", Schema); err != nil {
		return err
	}
	if sig != "" {
		if err := write("index.json.sig", []byte(sig+"\n")); err != nil {
			return err
		}
	}
	return write("index.json", b.JSON)
}

// Sign signs index.json as skingallery.Sign does: what index.json.sig holds.
func Sign(key ed25519.PrivateKey, index []byte) string { return skingallery.Sign(key, index) }

// ErrSignature is an index not signed with the key the app trusts.
var ErrSignature = errors.New("the pack index is not signed with the release key")

// ErrHash is a download that isn't what the signed index says.
var ErrHash = errors.New("the download does not match the signed index")

// ErrTooNew is a pack that needs a newer Bowel.
var ErrTooNew = errors.New("needs a newer Bowel")

// Verify checks sig, the text of index.json.sig, against index.
func Verify(pub ed25519.PublicKey, index []byte, sig string) error {
	if skingallery.Verify(pub, index, sig) != nil {
		return ErrSignature
	}
	return nil
}

// ---- Using it (the app) ----

// Catalog is the gallery as an app reads it.
type Catalog struct {
	IndexURL   string            // DefaultIndexURL when empty
	PublicKey  ed25519.PublicKey // ReleaseKey's when nil
	AppVersion string            // "" (a development build) takes any pack
	Client     *http.Client

	mu  sync.Mutex
	idx *Index
	at  time.Time
}

func (g *Catalog) indexURL() string {
	if g.IndexURL != "" {
		return g.IndexURL
	}
	return DefaultIndexURL
}

func (g *Catalog) key() ed25519.PublicKey {
	if g.PublicKey != nil {
		return g.PublicKey
	}
	k, _ := skingallery.ParseKey(ReleaseKey)
	return k
}

func (g *Catalog) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (g *Catalog) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, withoutLink(err)
	}
	resp, err := g.client().Do(req)
	if err != nil {
		return nil, withoutLink(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("larger than %d KB", limit>>10)
	}
	return b, nil
}

// URL is ref, from the index, made absolute against the index's address.
func (g *Catalog) URL(ref string) (string, error) {
	base, err := url.Parse(g.indexURL())
	if err != nil {
		return "", err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(r).String(), nil
}

// Index is the gallery's index: the one fetched within IndexTTL, unless
// fresh, else fetched again with its signature, index.json.sig beside it.
// Entries whose id can't name a pack are left out.
func (g *Catalog) Index(ctx context.Context, fresh bool) (*Index, error) {
	g.mu.Lock()
	if !fresh && g.idx != nil && time.Since(g.at) < IndexTTL {
		idx := g.idx
		g.mu.Unlock()
		return idx, nil
	}
	g.mu.Unlock()
	body, err := g.get(ctx, g.indexURL(), maxIndex)
	if err != nil {
		return nil, err
	}
	sig, err := g.get(ctx, g.indexURL()+".sig", maxSig)
	if err != nil {
		return nil, err
	}
	if err := Verify(g.key(), body, string(sig)); err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("the pack index: %w", err)
	}
	if idx.Format > IndexFormat {
		return nil, errors.New(i18n.T("服务包库的格式比这个版本的 Bowel 新，请更新 Bowel", "The gallery is newer than this version of Bowel reads: update Bowel"))
	}
	idx.Packs = slices.DeleteFunc(idx.Packs, func(e Entry) bool { return !idRe.MatchString(e.ID) })
	g.mu.Lock()
	g.idx, g.at = &idx, time.Now()
	g.mu.Unlock()
	return &idx, nil
}

// Installable says whether this app can use e: nil, or ErrTooNew.
func (g *Catalog) Installable(e Entry) error {
	if g.AppVersion != "" && e.MinApp != "" && skingallery.Compare(e.MinApp, g.AppVersion) > 0 {
		return fmt.Errorf("%w (%s)", ErrTooNew, e.MinApp)
	}
	return nil
}

// Fetch downloads e's file and checks it against the index and as the
// gallery checks a pack. Nothing is saved: the result is imported as a
// pack from a link is, and Meta remembers it came from the gallery.
func (g *Catalog) Fetch(ctx context.Context, e Entry) (*Fetched, error) {
	if err := g.Installable(e); err != nil {
		return nil, err
	}
	u, err := g.URL(e.File)
	if err != nil {
		return nil, err
	}
	data, err := g.get(ctx, u, MaxSize)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(Sum(data), e.SHA256) {
		return nil, fmt.Errorf("%s: %w", e.ID, ErrHash)
	}
	f := &Fetched{Source: u, Raw: u, Data: data, Gallery: e.ID}
	p, fs := Check(data, Gallery)
	f.Findings = fs
	if fs.Errors() > 0 {
		return f, nil
	}
	if p.ID != e.ID || p.Version != e.Version {
		return nil, fmt.Errorf("%s: the file says %s %s: %w", e.ID, p.ID, p.Version, ErrHash)
	}
	f.Pack, f.Version = p, p.Version
	return f, nil
}

// Find is the entry of pack id in idx.
func (idx *Index) Find(id string) (Entry, bool) {
	if idx == nil {
		return Entry{}, false
	}
	i := slices.IndexFunc(idx.Packs, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return Entry{}, false
	}
	return idx.Packs[i], true
}

// Newer says whether version a is newer than b.
func Newer(a, b string) bool { return skingallery.Compare(a, b) > 0 }
