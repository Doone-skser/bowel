package skingallery

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Registry is the skin engine: what draws a pack once it is on disk
// (skinpack.Register / Unregister on the desktop). Register is called
// again for a pack that changed.
type Registry interface {
	Register(dir string) error
	Unregister(id string)
}

// Fallback is the pack the app falls back to when the one selected is gone.
const Fallback = "paper"

// Store is the packs of one app: its folder of installed packs and the
// gallery it installs them from.
type Store struct {
	Dir        string            // <config>/skins
	Mine       string            // <config>/my-skins, the user's own (mine.go); "" for none
	IndexURL   string            // DefaultIndexURL when empty
	PublicKey  ed25519.PublicKey // ReleaseKey's when nil
	AppVersion string            // "" (a development build) installs anything
	Builtin    []string          // ids the app always has; never removed
	// BuiltinVersion is the version of a built-in pack the app bundles, ""
	// when it can't tell. A built-in can be updated from the gallery to a
	// newer version than that; removing the update goes back to it.
	BuiltinVersion func(id string) string
	Client         *http.Client
	Schema         *jsonschema.Schema // skins/schema.json; nil skips it
	Engine         Checker            // the engine's check; nil skips it
	Registry       Registry           // nil: nothing is told

	mu  sync.Mutex
	dev map[string]*devPack // folders loaded for development, by id
}

// Pack is a pack on this computer.
type Pack struct {
	Meta
	Dir     string
	Builtin bool
	Dev     bool // loaded from a folder for development, not installed
	Mine    bool // the user's own, kept in Store.Mine
}

// Name is the pack's name in lang, falling back to English.
func (p Pack) Name(lang string) string {
	if s := pick(p.Names, lang); s != "" {
		return s
	}
	return p.ID
}

// Errors that the interface tells apart.
var (
	ErrTooNew  = errors.New("needs a newer Bowel")
	ErrBuiltin = errors.New("a built-in skin can't be removed")
	// ErrBuiltinCurrent is a gallery entry no newer than the built-in.
	ErrBuiltinCurrent = errors.New("the app's own copy is as new")
	ErrHash           = errors.New("the download does not match the signed index")
)

const (
	maxIndex = 8 << 20
	maxSig   = 4 << 10
	maxZip   = MaxPack + 512<<10 // a zip of a pack within budget is smaller
)

func (s *Store) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (s *Store) indexURL() string {
	if s.IndexURL != "" {
		return s.IndexURL
	}
	return DefaultIndexURL
}

func (s *Store) key() ed25519.PublicKey {
	if s.PublicKey != nil {
		return s.PublicKey
	}
	k, _ := ParseKey(ReleaseKey)
	return k
}

func (s *Store) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: larger than %d KB", u, limit>>10)
	}
	return b, nil
}

// resolve makes ref, from the index, absolute against the index's URL.
func (s *Store) resolve(ref string) (string, error) {
	base, err := url.Parse(s.indexURL())
	if err != nil {
		return "", err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(r).String(), nil
}

// Preview is the absolute URL of an entry's preview, "" when it has none.
func (s *Store) Preview(e Entry, name string) string {
	ref := e.Previews[name]
	if ref == "" {
		return ""
	}
	u, err := s.resolve(ref)
	if err != nil {
		return ""
	}
	return u
}

// Fetch downloads the index and its signature, index.json.sig beside it,
// and answers the index only when the release key signed it.
func (s *Store) Fetch(ctx context.Context) (*Index, error) {
	body, err := s.get(ctx, s.indexURL(), maxIndex)
	if err != nil {
		return nil, err
	}
	sig, err := s.get(ctx, s.indexURL()+".sig", maxSig)
	if err != nil {
		return nil, err
	}
	if err := Verify(s.key(), body, string(sig)); err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("the skin index: %w", err)
	}
	if idx.Format > IndexFormat {
		return nil, fmt.Errorf("the skin index is format %d; this app reads %d", idx.Format, IndexFormat)
	}
	idx.Packs = slices.DeleteFunc(idx.Packs, func(e Entry) bool { return !ValidID(e.ID) })
	return &idx, nil
}

// Installable says whether this app can draw e: nil, or ErrTooNew.
func (s *Store) Installable(e Entry) error {
	if s.AppVersion != "" && e.MinApp != "" && Compare(e.MinApp, s.AppVersion) > 0 {
		return fmt.Errorf("%s %s: %w (%s)", e.ID, e.Version, ErrTooNew, e.MinApp)
	}
	return nil
}

// Install downloads e's zip, checks it against the index, checks the pack
// and puts it in Dir/<id>, in place of the version there. The pack is
// registered with the engine once in place.
func (s *Store) Install(ctx context.Context, e Entry) error {
	if !ValidID(e.ID) {
		return fmt.Errorf("%q is not a skin id", e.ID)
	}
	if s.isBuiltin(e.ID) && !s.BuiltinUpdate(e) {
		return fmt.Errorf("%s %s: %w", e.ID, e.Version, ErrBuiltinCurrent)
	}
	if s.IsMine(e.ID) {
		return fmt.Errorf("%s: %w", e.ID, ErrMine)
	}
	if err := s.Installable(e); err != nil {
		return err
	}
	u, err := s.resolve(e.Zip)
	if err != nil {
		return err
	}
	body, err := s.get(ctx, u, maxZip)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sha(body), e.ZipSHA) {
		return fmt.Errorf("%s: %w", e.ID, ErrHash)
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(s.Dir, ".install-"+e.ID+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	pack := filepath.Join(stage, e.ID)
	if err := unzip(body, pack, e.Files); err != nil {
		return fmt.Errorf("%s: %w", e.ID, err)
	}
	m, fs := Check(pack, e.ID, s.Schema, s.Engine)
	if len(fs) > 0 {
		return fmt.Errorf("%s does not pass the checks:\n%w", e.ID, fs)
	}
	if m.Version != e.Version {
		return fmt.Errorf("%s: skin.json says version %s, the index %s: %w", e.ID, m.Version, e.Version, ErrHash)
	}
	return s.put(s.Dir, pack, e.ID)
}

// put moves the checked pack at from into root/id (root is Dir or Mine),
// replacing what is there, and registers it.
func (s *Store) put(root, from, id string) error {
	dst := filepath.Join(root, id)
	old := ""
	if _, err := os.Lstat(dst); err == nil {
		old = filepath.Join(filepath.Dir(from), "old")
		if err := os.Rename(dst, old); err != nil {
			return err
		}
	}
	if err := os.Rename(from, dst); err != nil {
		if old != "" {
			os.Rename(old, dst)
		}
		return err
	}
	if s.Registry != nil {
		if err := s.Registry.Register(dst); err != nil {
			// The engine refused what the checks let by: keep the old one.
			os.RemoveAll(dst)
			if old != "" {
				os.Rename(old, dst)
				s.Registry.Register(dst)
			}
			return fmt.Errorf("%s: %w", id, err)
		}
	}
	return nil
}

// unzip writes body's files into dir. The zip must hold exactly the files
// listed, each with its hash, as plain files under dir.
func unzip(body []byte, dir string, want map[string]string) error {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return err
	}
	if len(zr.File) > MaxFiles+len(want) {
		return fmt.Errorf("%d files in the zip", len(zr.File))
	}
	got := map[string]bool{}
	var total int64
	for _, f := range zr.File {
		name := f.Name
		if strings.HasSuffix(name, "/") && f.FileInfo().IsDir() {
			continue
		}
		if !safeName(name) {
			return fmt.Errorf("%q: not a path inside the pack", name)
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("%q: not a plain file", name)
		}
		hash, ok := want[name]
		if !ok {
			return fmt.Errorf("%q is in the zip, not in the index", name)
		}
		if got[name] {
			return fmt.Errorf("%q is in the zip twice", name)
		}
		got[name] = true
		rc, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(rc, MaxPack+1-total))
		rc.Close()
		if err != nil {
			return err
		}
		total += int64(len(b))
		if total > MaxPack {
			return fmt.Errorf("the pack unpacks to more than %d KB", MaxPack>>10)
		}
		if !strings.EqualFold(sha(b), hash) {
			return fmt.Errorf("%s: %w", name, ErrHash)
		}
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	for name := range want {
		if !got[name] {
			return fmt.Errorf("%q is in the index, not in the zip", name)
		}
	}
	return nil
}

// safeName is a relative, clean, slash-separated path with no part that
// climbs out or hides.
func safeName(name string) bool {
	if name == "" || strings.Contains(name, "\\") || strings.Contains(name, ":") || path.IsAbs(name) || path.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || part == "." || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// Installed lists the packs in Dir, the user's own in Mine and those loaded
// for development, by id. A folder that isn't a pack is left out.
func (s *Store) Installed() []Pack {
	out := packsIn(s.Dir, false)
	if s.Mine != "" {
		for _, p := range packsIn(s.Mine, true) {
			out = slices.DeleteFunc(out, func(q Pack) bool { return q.ID == p.ID })
			out = append(out, p)
		}
	}
	s.mu.Lock()
	for _, d := range s.dev {
		if m, err := readMeta(d.dir); err == nil {
			out = slices.DeleteFunc(out, func(p Pack) bool { return p.ID == m.ID })
			out = append(out, Pack{Meta: m, Dir: d.dir, Dev: true})
		}
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func readMeta(dir string) (Meta, error) {
	b, err := os.ReadFile(filepath.Join(dir, "skin.json"))
	if err != nil {
		return Meta{}, err
	}
	var m Meta
	err = json.Unmarshal(b, &m)
	return m, err
}

func (s *Store) isBuiltin(id string) bool { return slices.Contains(s.Builtin, id) }

// IsBuiltin says whether the app bundles id.
func (s *Store) IsBuiltin(id string) bool { return s.isBuiltin(id) }

// BuiltinUpdate says whether e is a newer version of a pack the app
// bundles, one the gallery can update it to.
func (s *Store) BuiltinUpdate(e Entry) bool {
	if !s.isBuiltin(e.ID) || s.BuiltinVersion == nil {
		return false
	}
	v := s.BuiltinVersion(e.ID)
	return v != "" && Compare(e.Version, v) > 0
}

// Has says whether id is built in, installed or loaded.
func (s *Store) Has(id string) bool {
	if s.isBuiltin(id) {
		return true
	}
	return slices.ContainsFunc(s.Installed(), func(p Pack) bool { return p.ID == id })
}

// Resolve is the pack to draw for selected: itself when the app has it,
// else Fallback.
func (s *Store) Resolve(selected string) string {
	if selected != "" && s.Has(selected) {
		return selected
	}
	return Fallback
}

// Update is an installed pack the index has a newer version of.
type Update struct {
	Installed Pack
	Entry     Entry
}

// Updates are the installed packs idx has newer versions of, whether or
// not this app can install them (Installable says).
func (s *Store) Updates(idx *Index) []Update {
	var out []Update
	for _, p := range s.Installed() {
		if p.Dev || p.Mine {
			continue
		}
		for _, e := range idx.Packs {
			if e.ID == p.ID && Compare(e.Version, p.Version) > 0 {
				out = append(out, Update{p, e})
			}
		}
	}
	return out
}

// Remove deletes an installed pack and unregisters it, or stops watching
// a folder loaded for development (its files stay). For a built-in, it
// removes the gallery's update, and the app draws its own copy again.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	_, dev := s.dev[id]
	s.mu.Unlock()
	if s.isBuiltin(id) && !dev && !s.IsMine(id) && !fileExists(filepath.Join(s.Dir, id, "skin.json")) {
		return ErrBuiltin
	}
	if !ValidID(id) {
		return fmt.Errorf("%q is not a skin id", id)
	}
	s.mu.Lock()
	d := s.dev[id]
	delete(s.dev, id)
	s.mu.Unlock()
	root := s.Dir
	if s.IsMine(id) {
		root = s.Mine
	}
	if d != nil {
		d.stop()
	} else if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
		return err
	}
	if s.Registry != nil {
		s.Registry.Unregister(id)
		// A dev folder may have stood in for an installed copy.
		if d != nil {
			if dir := filepath.Join(root, id); fileExists(filepath.Join(dir, "skin.json")) {
				s.Registry.Register(dir)
			}
		}
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// PreviewBytes downloads a preview, by the URL Preview answers.
func (s *Store) PreviewBytes(ctx context.Context, u string) ([]byte, error) {
	return s.get(ctx, u, 4<<20)
}
