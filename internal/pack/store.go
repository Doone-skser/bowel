package pack

// Installed service packs (docs/pack-format.md §3): each in a directory of
// its own, <dir>/<id>/, holding the file as it was fetched (pack.yaml) and
// what is known of it (meta.json): where it came from, when, its hash, and
// the apps the user agreed to. The routing (routes.ServiceConf.Pack) says
// which packs are in use; their rule sets live with the other rule sets
// (internal/ruleset), where the core reads them.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/robustio"
)

// UpdateEvery is how often a pack from a link is fetched again: as often
// as a rule set (ruleset.UpdateEvery).
const UpdateEvery = 24 * time.Hour

const fetchTimeout = 30 * time.Second

// Meta is what is known of an installed pack, apart from its file.
type Meta struct {
	Source    string    `json:"source"`    // the https link, raw, or the local file
	FetchedAt time.Time `json:"fetchedAt"` // of the file in use
	SHA256    string    `json:"sha256"`    // of the file in use
	Error     string    `json:"error,omitempty"`
	// Agreed are the apps the user agreed to: those of the pack when it
	// was imported, and those of an update once agreed. An app an update
	// adds is not used until then (§9.8).
	Agreed Apps `json:"agreed"`
}

// Fetched is a pack fetched and read, not yet installed.
type Fetched struct {
	Source   string // as asked for
	Raw      string // what was fetched: Source, GitHub's and gist's pages made raw
	Data     []byte
	Pack     *Pack // nil when Findings has an error
	Findings Findings
}

// Local says whether a source is a file on this machine.
func Local(source string) bool {
	return !strings.HasPrefix(source, "http://") && !strings.HasPrefix(source, "https://")
}

// Host is a source as the confirmation names it: a link's host, "" for a
// file.
func Host(source string) string {
	if Local(source) {
		return ""
	}
	if u, err := url.Parse(source); err == nil {
		return strings.ToLower(u.Hostname())
	}
	return ""
}

func expand(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

// Locate checks a source as given and says what will be fetched: an https
// link, GitHub's and gist's pages made raw, or a file.
func Locate(source string) (string, error) {
	source = strings.TrimSpace(source)
	if Local(source) {
		if strings.HasPrefix(source, "~/") || filepath.IsAbs(source) {
			return source, nil
		}
		return "", errors.New(i18n.T("不是链接或文件路径", "Not a link or a file path"))
	}
	u, err := url.Parse(source)
	if err != nil || u.Hostname() == "" {
		return "", errors.New(i18n.T("不是链接或文件路径", "Not a link or a file path"))
	}
	if u.Scheme != "https" {
		return "", errors.New(i18n.T("服务包只能从 https 链接或本地文件导入", "A service pack is imported only from an https link or a local file"))
	}
	if u.User != nil { // https://bank.example@evil.example reads as the first
		return "", errors.New(i18n.T("链接里不能带用户名或密码", "The link can't carry a user name or password"))
	}
	raw, _, err := RawLink(source)
	if err != nil {
		return "", errors.New(i18n.T("这是 gist 页面上一个文件的链接，请用这个文件的 Raw 链接", "This links to one file on a gist's page; use that file's Raw link"))
	}
	return raw, nil
}

// withoutLink is err without the link Go quotes in it.
func withoutLink(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// Fetch gets a source and checks it as a pack to import. Nothing is
// saved. The error is for a source that can't be read; what is wrong with
// the pack is in Findings.
func Fetch(ctx context.Context, client *http.Client, source string) (*Fetched, error) {
	raw, err := Locate(source)
	if err != nil {
		return nil, err
	}
	data, err := read(ctx, client, raw)
	if err != nil {
		return nil, err
	}
	f := &Fetched{Source: strings.TrimSpace(source), Raw: raw, Data: data}
	p, fs := Check(data, Import)
	f.Findings = fs
	if fs.Errors() == 0 {
		f.Pack = p
	}
	return f, nil
}

func read(ctx context.Context, client *http.Client, source string) ([]byte, error) {
	var r io.Reader
	if Local(source) {
		f, err := os.Open(expand(source))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	} else {
		ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil {
			return nil, withoutLink(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, withoutLink(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		r = resp.Body
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, fmt.Errorf(i18n.T("文件超过 %d KB，不是服务包", "The file is over %d KB: not a service pack"), MaxSize>>10)
	}
	return data, nil
}

// Sum is the sha256 of a pack's file, as Meta keeps it.
func Sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

var nonID = regexp.MustCompile(`[^a-z0-9]+`)

// BaseID is the id of a pack that has none, from where it came from
// (§2.1): the file's name, in the letters an id takes.
func BaseID(p *Pack, source string) string {
	if p != nil && p.ID != "" {
		return p.ID
	}
	base := source
	if u, err := url.Parse(source); err == nil && !Local(source) {
		base = u.Path
		if strings.HasSuffix(base, "/raw") { // a gist's
			base = strings.TrimSuffix(base, "/raw")
		}
	}
	base = strings.TrimRight(base, `/\`)
	base = base[strings.LastIndexAny(base, `/\`)+1:]
	base = strings.TrimSuffix(base, filepath.Ext(base))
	id := strings.Trim(nonID.ReplaceAllString(strings.ToLower(base), "-"), "-")
	if len(id) > 32 {
		id = strings.Trim(id[:32], "-")
	}
	if len(id) < 2 {
		if p != nil {
			id = strings.Trim(nonID.ReplaceAllString(strings.ToLower(p.Names.In("en")), "-"), "-")
		}
		if len(id) < 2 || len(id) > 32 {
			id = "pack"
		}
	}
	return id
}

// Store keeps the installed packs, each in a directory of its own.
type Store struct {
	mu    sync.Mutex
	dir   string
	meta  map[string]Meta
	packs map[string]*Pack
}

// OpenStore reads the directory, making it if need be.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, meta: map[string]Meta{}, packs: map[string]*Pack{}}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		id := e.Name()
		b, err := os.ReadFile(s.metaPath(id))
		if err != nil {
			continue
		}
		var m Meta
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		data, err := os.ReadFile(s.Path(id))
		if err != nil {
			continue
		}
		p, fs := Check(data, Import)
		if fs.Errors() > 0 || p.Kind() != KindService {
			continue
		}
		s.meta[id], s.packs[id] = m, p
	}
	return s, nil
}

// validID says whether id can name a pack's directory.
func validID(id string) bool { return dirID.MatchString(id) }

var dirID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Dir is where the packs are.
func (s *Store) Dir() string { return s.dir }

// Path is pack id's file.
func (s *Store) Path(id string) string { return filepath.Join(s.dir, id, "pack.yaml") }

func (s *Store) metaPath(id string) string { return filepath.Join(s.dir, id, "meta.json") }

// Get is installed pack id and what is known of it.
func (s *Store) Get(id string) (*Pack, Meta, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.packs[id]
	return p, s.meta[id], ok
}

// IDs are the installed packs.
func (s *Store) IDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for id := range s.packs {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// FreeID is base, numbered if a pack of another source has it.
func (s *Store) FreeID(base, source string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := base
	for i := 2; ; i++ {
		m, taken := s.meta[id]
		if !taken || m.Source == source {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

// writeFile replaces path whole: a crash never leaves half of one.
func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := robustio.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Store) saveLocked(id string, data []byte, m Meta) error {
	if !validID(id) {
		return fmt.Errorf("pack id %q", id)
	}
	if err := os.MkdirAll(filepath.Join(s.dir, id), 0o700); err != nil {
		return err
	}
	if data != nil {
		if err := writeFile(s.Path(id), data); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(s.metaPath(id), b)
}

// Install saves a fetched pack as id: its apps as they are now count as
// agreed to, since the user saw them in the confirmation.
func (s *Store) Install(id string, f *Fetched) error {
	if f.Pack == nil || f.Pack.Kind() != KindService {
		return errors.New(i18n.T("这不是服务包", "This isn't a service pack"))
	}
	m := Meta{Source: f.Raw, FetchedAt: time.Now(), SHA256: Sum(f.Data), Agreed: f.Pack.Services[0].Apps}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.saveLocked(id, f.Data, m); err != nil {
		return err
	}
	s.meta[id], s.packs[id] = m, f.Pack
	return nil
}

// Update fetches pack id again. Only its file changes: the apps agreed to
// stay as they were, so that an app the new file adds waits for the user
// (Pending). A file that fails to fetch or to check leaves the last good
// one in use, and the error to show. changed says whether the file is
// another one now.
func (s *Store) Update(ctx context.Context, client *http.Client, id string) (changed bool, err error) {
	s.mu.Lock()
	m, ok := s.meta[id]
	s.mu.Unlock()
	if !ok {
		return false, errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	fail := func(err error) (bool, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m := s.meta[id]
		m.Error = err.Error()
		s.meta[id] = m
		_ = s.saveLocked(id, nil, m)
		return false, err
	}
	data, err := read(ctx, client, m.Source)
	if err != nil {
		return fail(err)
	}
	p, fs := Check(data, Import)
	if err := fs.Err(); err != nil {
		return fail(err)
	}
	if p.Kind() != KindService {
		return fail(errors.New(i18n.T("来源现在是分组包，不是服务包", "The source is a group pack now, not a service pack")))
	}
	sum := Sum(data)
	m.FetchedAt, m.Error = time.Now(), ""
	changed = sum != m.SHA256
	m.SHA256 = sum
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.saveLocked(id, data, m); err != nil {
		return false, err
	}
	s.meta[id], s.packs[id] = m, p
	return changed, nil
}

// Stale says whether pack id, from a link, is due for fetching.
func (s *Store) Stale(id string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.meta[id]
	return ok && !Local(m.Source) && now.Sub(m.FetchedAt) >= UpdateEvery
}

// Agree makes pack id's apps as they are now the agreed ones.
func (s *Store) Agree(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.packs[id]
	if !ok {
		return errors.New(i18n.T("没有这个服务包", "No such service pack"))
	}
	m := s.meta[id]
	m.Agreed = p.Services[0].Apps
	if err := s.saveLocked(id, nil, m); err != nil {
		return err
	}
	s.meta[id] = m
	return nil
}

// Delete forgets pack id.
func (s *Store) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteLocked(id)
}

func (s *Store) deleteLocked(id string) {
	delete(s.meta, id)
	delete(s.packs, id)
	if validID(id) {
		_ = os.RemoveAll(filepath.Join(s.dir, id))
	}
}

// Keep forgets every pack but those of ids: what a crash, a cancelled
// import or a settings file restored from elsewhere left behind.
func (s *Store) Keep(ids map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if e.IsDir() && !ids[e.Name()] {
			s.deleteLocked(e.Name())
		}
	}
	for id := range s.meta {
		if !ids[id] {
			s.deleteLocked(id)
		}
	}
}

// Snapshot is what is known of the packs of ids and each one's file: what
// an export holds, and what Replace takes back.
func (s *Store) Snapshot(ids map[string]bool) (map[string]Meta, map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	meta, files := map[string]Meta{}, map[string][]byte{}
	for id, m := range s.meta {
		if !ids[id] {
			continue
		}
		if b, err := os.ReadFile(s.Path(id)); err == nil {
			meta[id], files[id] = m, b
		}
	}
	return meta, files
}

// Replace makes the store hold the packs of meta and nothing else, each
// with its file from files. A pack without a file, or whose file is no
// service pack, is left out.
func (s *Store) Replace(meta map[string]Meta, files map[string][]byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.meta {
		if _, keep := meta[id]; !keep {
			s.deleteLocked(id)
		}
	}
	for id, m := range meta {
		b, ok := files[id]
		if !ok || !validID(id) {
			continue
		}
		p, fs := Check(b, Import)
		if fs.Errors() > 0 || p.Kind() != KindService {
			continue
		}
		if err := s.saveLocked(id, b, m); err != nil {
			return err
		}
		s.meta[id], s.packs[id] = m, p
	}
	return nil
}

// ---- Apps by platform ----

// Platform is the platform whose apps a pack's rules take here.
var Platform = func() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}()

// On are the apps of a for platform (windows, macos, linux, android), as
// rules name them: a program's name, a macOS bundle's, a package's.
func (a Apps) On(platform string) []string {
	switch platform {
	case "windows":
		return slices.Clone(a.Windows)
	case "linux":
		return slices.Clone(a.Linux)
	case "android":
		return slices.Clone(a.Android)
	case "macos":
		var out []string
		for _, m := range a.MacOS {
			out = append(out, m.Name)
		}
		return out
	}
	return nil
}

// Count is how many apps a has on every platform.
func (a Apps) Count() int { return len(a.Windows) + len(a.MacOS) + len(a.Linux) + len(a.Android) }

// Has says whether a has app on platform, in any case.
func (a Apps) Has(platform, app string) bool {
	return slices.ContainsFunc(a.On(platform), func(s string) bool { return strings.EqualFold(s, app) })
}

// Added are the apps of next, on platform, that a hasn't.
func (a Apps) Added(next Apps, platform string) []string {
	var out []string
	for _, app := range next.On(platform) {
		if !a.Has(platform, app) {
			out = append(out, app)
		}
	}
	return out
}

// AddedAnywhere are the apps of next, on any platform, that a hasn't.
func (a Apps) AddedAnywhere(next Apps) []string {
	var out []string
	for _, pl := range []string{"windows", "macos", "linux", "android"} {
		out = append(out, a.Added(next, pl)...)
	}
	return out
}

// Shared says whether app carries many products' traffic (§9.10): a
// browser, a host of other programs, a super app.
func Shared(app string) bool {
	return slices.ContainsFunc(shared, func(s string) bool { return strings.EqualFold(s, app) })
}

// WholeCountry says whether a site entry takes a whole country's sites or
// addresses: geo:cn, geoip:CN.
func WholeCountry(entry string) bool {
	r, err := parseEntry(entry)
	return err == nil && wholeCountry(r)
}
