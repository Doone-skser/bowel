// Package provider keeps where nodes come from: subscriptions, node links
// and local files. Each provider's content is stored as-is in a file that
// mihomo reads as a `type: file` proxy-provider; mihomo understands Clash
// YAML, Base64 subscriptions and plain node links (vmess://, trojan://, …).
package provider

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/robustio"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type Kind string

const (
	Subscription Kind = "subscription" // a URL Moho downloads and updates
	Link         Kind = "link"         // one or more node links pasted in
	File         Kind = "file"         // a local file or pasted YAML
	Composite    Kind = "composite"    // one node reached through another (composite.go)
)

// Usage is what a subscription's subscription-userinfo header tells.
type Usage struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"` // unix seconds, 0 for none
}

type Provider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    Kind   `json:"kind"`
	Source  string `json:"source,omitempty"` // the URL, or the file it came from
	Enabled bool   `json:"enabled"`
	// AutoUpdate is hours between updates of a subscription; 0 never. It
	// is what builds before AutoUpdateMinutes read, so it stays written:
	// the interval in whole hours, rounded up.
	AutoUpdate int `json:"autoUpdate"`
	// AutoUpdateMinutes is the same interval in minutes, and the one that
	// counts when it is set; 0 leaves it to AutoUpdate, as in a file an
	// older build saved. Read both through Interval.
	AutoUpdateMinutes int       `json:"autoUpdateMinutes,omitempty"`
	UpdatedAt         time.Time `json:"updatedAt"`
	Usage             *Usage    `json:"usage,omitempty"`
	// Error is the last update's failure, "" after a success.
	Error string `json:"error,omitempty"`
	// Hidden are the names of nodes the user removed, as the provider's
	// content has them. They are left out each time the content is read,
	// so a subscription that still lists one after an update doesn't bring
	// it back; a name the content no longer has stays here, harmlessly,
	// until it is restored.
	Hidden []string `json:"hidden,omitempty"`
	// Site is the provider's own website as its subscription's
	// profile-web-page-url header gives it, "" when it gives none.
	Site string `json:"site,omitempty"`
	// Chain, for a composite node, is what it is made of.
	Chain *Chain `json:"chain,omitempty"`
}

// Store keeps providers in a directory: index.json and one file each.
// MinInterval is the shortest auto-update interval: a shorter one asks a
// subscription's server more often than its content changes.
const MinInterval = 15 * time.Minute

// retryAfter is how long a subscription whose update failed waits before
// Due lists it again, however often Due is asked.
const retryAfter = 10 * time.Minute

// Interval is how often a subscription updates by itself, 0 for never:
// AutoUpdateMinutes when set, else AutoUpdate's hours, and no less than
// MinInterval.
func (p Provider) Interval() time.Duration {
	d := time.Duration(p.AutoUpdate) * time.Hour
	if p.AutoUpdateMinutes > 0 {
		d = time.Duration(p.AutoUpdateMinutes) * time.Minute
	}
	if d <= 0 {
		return 0
	}
	return max(d, MinInterval)
}

// IntervalMinutes is Interval in minutes, as the views give it.
func (p Provider) IntervalMinutes() int { return int(p.Interval() / time.Minute) }

type Store struct {
	dir       string
	mu        sync.Mutex
	userAgent string
	items     []Provider
	// Vet, if set, sees what an update downloaded before it replaces the
	// provider's file. An error keeps the last good file and is the
	// update's failure.
	Vet func(id string, data []byte) error
	// sites remembers namedSite's answers, under mu.
	sites map[string]siteSeen
	// failed is when each subscription's update last failed, under mu;
	// a success forgets it. It is not saved.
	failed map[string]time.Time
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, userAgent: DefaultUserAgent}
	if b, err := os.ReadFile(s.index()); err == nil {
		_ = json.Unmarshal(b, &s.items)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) index() string { return filepath.Join(s.dir, "index.json") }

const DefaultUserAgent = "clash.meta/v1.19.35"

// SetUserAgent changes the User-Agent used by future subscription downloads.
func (s *Store) SetUserAgent(userAgent string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(userAgent) == "" {
		s.userAgent = DefaultUserAgent
		return
	}
	s.userAgent = userAgent
}

func (s *Store) userAgentValue() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.userAgent
}

// Path is the file mihomo reads for a provider.
func (s *Store) Path(id string) string { return filepath.Join(s.dir, id+".txt") }

func (s *Store) saveLocked() error {
	b, _ := json.MarshalIndent(s.items, "", "  ")
	// Whole or not at all: a restart may come in the middle of a save.
	tmp := s.index() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.index())
}

func (s *Store) List() []Provider {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.items)
}

func (s *Store) Get(id string) (Provider, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.items, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return s.items[i], true
}

func (s *Store) update(id string, fn func(*Provider)) (Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			fn(&s.items[i])
			return s.items[i], s.saveLocked()
		}
	}
	return Provider{}, fmt.Errorf(i18n.T("没有这个 Provider: %s", "No such Provider: %s"), id)
}

var linkScheme = regexp.MustCompile(`(?i)^(vmess|vless|trojan|ss|ssr|hysteria|hysteria2|hy2|tuic|wireguard|wg|anytls|socks5?|https?|mieru|snell)://`)

// Detect tells what pasted text is: a subscription URL, node links or YAML.
// A client's install link counts as the subscription URL inside it.
func Detect(input string) (Kind, error) {
	if l, ok, err := readLoon(input); ok {
		switch {
		case err != nil:
			return "", err
		case l.rules:
			return "", errLoonRules()
		}
		return Subscription, nil
	}
	t := Unwrap(strings.TrimSpace(input))
	if t == "" {
		return "", errors.New(i18n.T("内容为空", "The content is empty"))
	}
	first := strings.TrimSpace(strings.SplitN(t, "\n", 2)[0])
	if u, err := url.Parse(first); err == nil && (u.Scheme == "http" || u.Scheme == "https") && !strings.Contains(t, "\n") {
		return Subscription, nil
	}
	if linkScheme.MatchString(first) {
		return Link, nil
	}
	if strings.Contains(t, "proxies:") || strings.Contains(t, "proxy-providers:") {
		return File, nil
	}
	return "", errors.New(i18n.T("无法识别：请粘贴订阅链接、节点链接或 Clash 配置", "Not recognized: paste a subscription link, node links or a Clash config"))
}

// Add creates a provider from pasted text. Subscriptions are downloaded.
func (s *Store) Add(ctx context.Context, client *http.Client, input string) (Provider, error) {
	return s.AddNamed(ctx, client, input, "")
}

// AddNamed is Add under name, "" for the one that what is added has.
func (s *Store) AddNamed(ctx context.Context, client *http.Client, input, name string) (Provider, error) {
	t := Unwrap(strings.TrimSpace(input))
	kind, err := Detect(t)
	if err != nil {
		return Provider{}, err
	}
	p := Provider{Kind: kind, Enabled: true}
	var data []byte
	switch kind {
	case Subscription:
		f, err := fetch(ctx, client, t, s.userAgentValue())
		if err != nil {
			return Provider{}, err
		}
		if err := looksLikeNodes(f.data); err != nil {
			return Provider{}, err
		}
		u, _ := url.Parse(t)
		p.Source, p.Usage, p.Site, p.AutoUpdate, data = t, f.usage, f.site, 12, f.data
		p.Name = firstNonEmpty(f.filename, u.Host)
	case Link:
		data = []byte(t)
		p.Name = linkName(t)
	case File:
		data = []byte(t)
		if err := noNodes(data); err != nil {
			return Provider{}, err
		}
		p.Name = s.unusedName(i18n.T("粘贴的配置", "Pasted config"))
	}
	p.Name = firstNonEmpty(name, p.Name)
	return s.create(p, data)
}

// unusedName is name, or name with the first number from 2 on that no
// provider is called yet. For a name that isn't taken from what is added:
// every one of the kind would get the same otherwise.
func (s *Store) unusedName(name string) string {
	out := name
	for n := 2; slices.ContainsFunc(s.List(), func(p Provider) bool { return p.Name == out }); n++ {
		out = fmt.Sprintf("%s %d", name, n)
	}
	return out
}

// AddFile copies a local file in.
func (s *Store) AddFile(path string) (Provider, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Provider{}, err
	}
	if err := looksLikeNodes(data); err != nil {
		return Provider{}, err
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return s.create(Provider{Kind: File, Name: name, Source: path, Enabled: true}, data)
}

func (s *Store) create(p Provider, data []byte) (Provider, error) {
	p.ID = newID()
	p.UpdatedAt = time.Now()
	if err := os.WriteFile(s.Path(p.ID), data, 0o600); err != nil {
		return Provider{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, p)
	return p, s.saveLocked()
}

// Content is what provider id's file holds.
func (s *Store) Content(id string) ([]byte, error) { return os.ReadFile(s.Path(id)) }

// Update downloads a subscription again. Other kinds are left as they are.
func (s *Store) Update(ctx context.Context, client *http.Client, id string) (Provider, error) {
	p, _, err := s.UpdateChanged(ctx, client, id)
	return p, err
}

// UpdateChanged is Update, and reports whether the provider's content is
// now different from what it was: an update that downloaded the same
// bytes leaves nothing for the core to load again. The time of the update
// and the usage are recorded either way.
func (s *Store) UpdateChanged(ctx context.Context, client *http.Client, id string) (Provider, bool, error) {
	p, ok := s.Get(id)
	if !ok {
		return p, false, fmt.Errorf(i18n.T("没有这个 Provider: %s", "No such Provider: %s"), id)
	}
	if p.Kind != Subscription {
		return p, false, nil
	}
	f, err := s.fetchVetted(ctx, client, id, p.Source)
	if err != nil {
		s.setFailed(id, time.Now())
		p, _ = s.update(id, func(p *Provider) { p.Error = err.Error() })
		return p, false, err
	}
	changed, err := s.replace(id, f.data)
	if err != nil {
		return p, false, err
	}
	s.setFailed(id, time.Time{})
	p, err = s.update(id, func(p *Provider) {
		p.UpdatedAt, p.Usage, p.Site, p.Error = time.Now(), f.usage, f.site, ""
	})
	return p, changed, err
}

// SetSource points subscription id at another address. What the new one
// downloads is checked as an update is; only if it will do does it replace
// the content, and the address, usage and site with it. The id, name,
// hidden nodes and every other setting stay, so what refers to the
// subscription by id still does. If the new address won't do, nothing
// changes: the old address and content go on being used.
func (s *Store) SetSource(ctx context.Context, client *http.Client, id, src string) (Provider, error) {
	p, ok := s.Get(id)
	if !ok {
		return p, fmt.Errorf(i18n.T("没有这个 Provider: %s", "No such Provider: %s"), id)
	}
	if p.Kind != Subscription {
		return p, errors.New(i18n.T("只有订阅可以修改链接", "Only a subscription's link can be changed"))
	}
	t := Unwrap(strings.TrimSpace(src))
	if _, ok, _ := readLoon(t); ok { // one Unwrap left as it is
		_, err := Detect(t)
		return p, err
	}
	if kind, err := Detect(t); err != nil || kind != Subscription {
		return p, errors.New(i18n.T("请输入订阅链接（http:// 或 https://）", "Enter a subscription link (http:// or https://)"))
	}
	f, err := s.fetchVetted(ctx, client, id, t)
	if err != nil {
		return p, err
	}
	if _, err := s.replace(id, f.data); err != nil {
		return p, err
	}
	s.setFailed(id, time.Time{})
	return s.update(id, func(p *Provider) {
		p.Source, p.UpdatedAt, p.Usage, p.Site, p.Error = t, time.Now(), f.usage, f.site, ""
	})
}

// fetchVetted downloads src for provider id and checks that it is nodes,
// and that Vet takes it.
func (s *Store) fetchVetted(ctx context.Context, client *http.Client, id, src string) (fetched, error) {
	f, err := fetch(ctx, client, src, s.userAgentValue())
	if err == nil {
		err = looksLikeNodes(f.data)
	}
	if err == nil && s.Vet != nil {
		err = s.Vet(id, f.data)
	}
	return f, err
}

// replace makes data provider id's content, written beside the old file
// and swapped in; it reports whether the content changed.
func (s *Store) replace(id string, data []byte) (bool, error) {
	old, rerr := os.ReadFile(s.Path(id))
	if rerr == nil && bytes.Equal(old, data) {
		return false, nil
	}
	tmp := s.Path(id) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return false, err
	}
	return true, robustio.Rename(tmp, s.Path(id))
}

// setFailed notes that id's update failed at t, or with the zero time that
// it has succeeded since.
func (s *Store) setFailed(id string, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.IsZero() {
		delete(s.failed, id)
		return
	}
	if s.failed == nil {
		s.failed = map[string]time.Time{}
	}
	s.failed[id] = t
}

// Reload reads a local file's provider again: from path, or from the file
// it last came from when path is "". What it reads is checked as an update
// is; if it won't do, the copy Moho has stays as it is.
func (s *Store) Reload(id, path string) (Provider, error) {
	p, ok := s.Get(id)
	if !ok {
		return p, fmt.Errorf(i18n.T("没有这个 Provider: %s", "No such Provider: %s"), id)
	}
	if p.Kind != File {
		return p, nil
	}
	if path == "" {
		path = p.Source
	}
	if path == "" {
		return p, errors.New(i18n.T("不知道这个 Provider 来自哪个文件", "There is no telling which file this Provider came from"))
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = looksLikeNodes(data)
	}
	if err == nil && s.Vet != nil {
		err = s.Vet(id, data)
	}
	if err != nil {
		p, _ = s.update(id, func(p *Provider) { p.Error = err.Error() })
		return p, err
	}
	tmp := s.Path(id) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return p, err
	}
	if err := robustio.Rename(tmp, s.Path(id)); err != nil {
		return p, err
	}
	return s.update(id, func(p *Provider) { p.Source, p.UpdatedAt, p.Error = path, time.Now(), "" })
}

// Due lists subscriptions whose auto-update interval has passed. One whose
// update just failed is left out for retryAfter, so that asking often does
// not ask its server as often.
func (s *Store) Due(now time.Time) []string {
	var ids []string
	for _, p := range s.List() {
		d := p.Interval()
		if p.Kind != Subscription || !p.Enabled || d <= 0 || now.Sub(p.UpdatedAt) < d {
			continue
		}
		s.mu.Lock()
		at, failed := s.failed[p.ID]
		s.mu.Unlock()
		if failed && now.Sub(at) < retryAfter && !now.Before(at) {
			continue
		}
		ids = append(ids, p.ID)
	}
	return ids
}

func (s *Store) SetEnabled(id string, on bool) (Provider, error) {
	return s.update(id, func(p *Provider) { p.Enabled = on })
}

func (s *Store) Rename(id, name string) (Provider, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Provider{}, errors.New(i18n.T("名称不能为空", "The name can't be empty"))
	}
	return s.update(id, func(p *Provider) { p.Name = name })
}

// Move gives provider id the place of provider to, the ones between
// shifting by one: the order their nodes are listed and offered in. It
// reports whether anything moved.
func (s *Store) Move(id, to string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := slices.IndexFunc(s.items, func(p Provider) bool { return p.ID == id })
	at := slices.IndexFunc(s.items, func(p Provider) bool { return p.ID == to })
	if id == to || from < 0 || at < 0 {
		return false, nil
	}
	p := s.items[from]
	before := s.items
	s.items = slices.Insert(slices.Delete(slices.Clone(s.items), from, from+1), at, p)
	if err := s.saveLocked(); err != nil {
		s.items = before
		return false, err
	}
	return true, nil
}

// SetAutoUpdate sets how often a subscription updates by itself, in hours;
// 0 never.
func (s *Store) SetAutoUpdate(id string, hours int) (Provider, error) {
	return s.SetAutoUpdateMinutes(id, max(0, hours)*60)
}

// SetAutoUpdateMinutes is SetAutoUpdate in minutes, no fewer than
// MinInterval's. The hours a build before it reads are written too,
// rounded up: there half an hour updates each hour, not never.
func (s *Store) SetAutoUpdateMinutes(id string, minutes int) (Provider, error) {
	if minutes > 0 {
		minutes = max(minutes, int(MinInterval/time.Minute))
	}
	minutes = max(0, minutes)
	return s.update(id, func(p *Provider) {
		p.AutoUpdateMinutes, p.AutoUpdate = minutes, (minutes+59)/60
	})
}

// Hide removes node name (as the content has it) from provider id, or with
// hide false, brings it back. The list is replaced, never changed in place:
// the Providers that List, Get and Snapshot have handed out share it.
func (s *Store) Hide(id, name string, hide bool) (Provider, error) {
	if name == "" {
		return Provider{}, errors.New(i18n.T("节点名为空", "The node has no name"))
	}
	return s.update(id, func(p *Provider) {
		var next []string
		for _, n := range p.Hidden {
			if n != name {
				next = append(next, n)
			}
		}
		if hide {
			next = append(next, name)
			slices.Sort(next)
		}
		p.Hidden = next
	})
}

// hidden is provider id's Hidden.
func (s *Store) hidden(id string) []string {
	p, _ := s.Get(id)
	return p.Hidden
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = slices.DeleteFunc(s.items, func(p Provider) bool { return p.ID == id })
	_ = robustio.Remove(s.Path(id))
	return s.saveLocked()
}

// Snapshot is every provider and its file's content by id, as they are now:
// what an export holds, and what Replace takes back.
func (s *Store) Snapshot() ([]Provider, map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files := map[string][]byte{}
	for _, p := range s.items {
		if b, err := os.ReadFile(s.Path(p.ID)); err == nil {
			files[p.ID] = b
		}
	}
	return slices.Clone(s.items), files
}

// Replace makes the store hold items and nothing else, each with its
// content from files. Every item needs content; nothing is changed if one
// has none. Files are replaced whole, as the core may be reading them.
func (s *Store) Replace(items []Provider, files map[string][]byte) error {
	seen := map[string]bool{}
	for _, p := range items {
		if _, ok := files[p.ID]; !ok || p.ID == "" || p.ID != filepath.Base(p.ID) || seen[p.ID] {
			return fmt.Errorf(i18n.T("Provider %s 的内容不完整", "Provider %s is incomplete"), firstNonEmpty(p.Name, p.ID))
		}
		seen[p.ID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range items {
		tmp := s.Path(p.ID) + ".tmp"
		if err := os.WriteFile(tmp, files[p.ID], 0o600); err != nil {
			return err
		}
		if err := robustio.Rename(tmp, s.Path(p.ID)); err != nil {
			return err
		}
	}
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".txt"); ok && !seen[id] {
			_ = robustio.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
	s.items = slices.Clone(items)
	return s.saveLocked()
}

// configNodes counts what a Clash config has to give nodes: its own
// `proxies`, and the `proxy-providers` it would have the core download. ok
// is false for anything else (node links, Base64). A template whose every
// node line is still a comment has both keys and nothing under them.
func configNodes(data []byte) (own, remote int, ok bool) {
	var doc map[string]any
	if yaml.Unmarshal(data, &doc) != nil {
		return 0, 0, false
	}
	_, has := doc["proxies"]
	_, groups := doc["proxy-groups"]
	if !has && !groups {
		return 0, 0, false
	}
	list, _ := doc["proxies"].([]any)
	providers, _ := doc["proxy-providers"].(map[string]any)
	return len(list), len(providers), true
}

// noNodes refuses a config that has nothing to give nodes at all.
func noNodes(data []byte) error {
	if own, remote, ok := configNodes(data); ok && own == 0 && remote == 0 {
		return errors.New(i18n.T("这份配置里一个节点都没有：proxies 和 proxy-providers 都是空的，或者还被注释着。先在文件里填上节点或订阅链接，再添加", "This config has no nodes at all: its proxies and proxy-providers are both empty, or still commented out. Put nodes or a subscription link in the file, then add it"))
	}
	return nil
}

// OwnNodes says whether provider id's file has nodes for the core to read
// from it. A config whose nodes all come from its own proxy-providers has
// none: the core would refuse such a file ("file must have a `proxies`
// field") each time it loads.
func (s *Store) OwnNodes(id string) bool {
	b, err := os.ReadFile(s.Path(id))
	if err != nil {
		return true // the core's to report
	}
	own, _, ok := configNodes(b)
	return !ok || own > 0
}

// looksLikeNodes rejects content mihomo would read as zero nodes: an HTML
// error page, an empty answer.
func looksLikeNodes(data []byte) error {
	t := strings.TrimSpace(string(data))
	if t == "" {
		return errors.New(i18n.T("内容为空", "The content is empty"))
	}
	if err := noNodes(data); err != nil {
		return err
	}
	if strings.Contains(t, "proxies:") || strings.Contains(t, "proxy-providers:") || linkScheme.MatchString(t) {
		return nil
	}
	if dec, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(t), "")); err == nil && strings.Contains(string(dec), "://") {
		return nil
	}
	if dec, err := base64.RawStdEncoding.DecodeString(strings.Join(strings.Fields(t), "")); err == nil && strings.Contains(string(dec), "://") {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(t), "<!doctype") || strings.HasPrefix(strings.ToLower(t), "<html") {
		return errors.New(i18n.T("订阅地址返回的是网页，不是节点列表", "The subscription link returned a web page, not a node list"))
	}
	if loonNode.MatchString(t) {
		return errors.New(i18n.T("这个订阅返回的是 Loon 自己的节点格式，Bowel 读不了。请到服务商那里换用 Clash 或 mihomo 的订阅链接", "This subscription answers in Loon's own node format, which Bowel can't read. Use your provider's Clash or mihomo subscription link instead"))
	}
	return errors.New(i18n.T("没有找到节点：内容既不是 Clash 配置，也不是节点链接或 Base64 订阅", "No nodes found: the content is not a Clash config, node links or a Base64 subscription"))
}

// withoutLink is err without the link Go quotes in it. A subscription's
// link holds its token, and the error is shown in the window and the
// terminal and kept for the provider's row.
func withoutLink(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// fetched is what downloading a subscription brings.
type fetched struct {
	data     []byte
	usage    *Usage
	filename string // from Content-Disposition
	site     string // from profile-web-page-url, as SiteURL accepts it
}

func fetch(ctx context.Context, client *http.Client, u, userAgent string) (fetched, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fetched{}, withoutLink(err)
	}
	// Providers answer Clash Meta clients with a Clash profile, and some
	// answer one without a version, or below 1.19, with a single node that
	// says to upgrade (#519). The version is the core bowel ships
	// (scripts/fetch-core.sh), as the core itself would send it.
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return fetched{}, fmt.Errorf(i18n.T("下载订阅失败: %w", "Downloading the subscription failed: %w"), withoutLink(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fetched{}, fmt.Errorf(i18n.T("下载订阅失败: %s", "Downloading the subscription failed: %s"), resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fetched{}, err
	}
	return fetched{data: data, usage: parseUsage(resp.Header.Get("Subscription-Userinfo")),
		filename: filenameOf(resp.Header.Get("Content-Disposition")),
		site:     SiteURL(resp.Header.Get("Profile-Web-Page-Url"))}, nil
}

// parseUsage reads "upload=1; download=2; total=3; expire=4".
func parseUsage(h string) *Usage {
	if h == "" {
		return nil
	}
	u := &Usage{}
	for _, part := range strings.Split(h, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		switch strings.TrimSpace(k) {
		case "upload":
			u.Upload = n
		case "download":
			u.Download = n
		case "total":
			u.Total = n
		case "expire":
			u.Expire = n
		}
	}
	return u
}

// filenameOf names a subscription after its Content-Disposition. Panels
// send the name in many ways, and a name shown as it came is often
// garbled (#384): filename* (RFC 5987) comes first, whichever order the
// parameters are in, and a plain filename is percent-decoded, decoded
// from an RFC 2047 word, or read as GB18030 when it is not UTF-8.
func filenameOf(cd string) string {
	if _, params, err := mime.ParseMediaType(cd); err == nil {
		// ParseMediaType already prefers filename* to filename.
		if s := cleanFilename(params["filename"]); s != "" {
			return s
		}
	}
	// A header ParseMediaType refuses, as one with raw UTF-8 or spaces in
	// an unquoted filename: read it by hand, filename* first.
	var star, plain string
	for _, part := range strings.Split(cd, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "filename*":
			if _, enc, ok := strings.Cut(strings.Trim(v, `"`), "''"); ok {
				if s, err := url.PathUnescape(enc); err == nil {
					star = s
				}
			}
		case "filename":
			plain = strings.Trim(v, `"`)
		}
	}
	if s := cleanFilename(star); s != "" {
		return s
	}
	return cleanFilename(plain)
}

// cleanFilename decodes what a plain filename may still carry, and gives
// "" for a name that is no text, so that the host names the subscription.
func cleanFilename(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "=?") {
		if d, err := new(mime.WordDecoder).DecodeHeader(s); err == nil {
			s = d
		}
	}
	if strings.Contains(s, "%") {
		if d, err := url.PathUnescape(s); err == nil {
			s = d
		}
	}
	if !utf8.ValidString(s) {
		d, err := simplifiedchinese.GB18030.NewDecoder().String(s)
		if err != nil || !utf8.ValidString(d) || strings.ContainsRune(d, utf8.RuneError) {
			return ""
		}
		s = d
	}
	return strings.TrimSpace(s)
}

// linkName names a provider of links after the first link's #fragment.
func linkName(t string) string {
	lines := strings.Fields(t)
	first := lines[0]
	name := ""
	if _, frag, ok := strings.Cut(first, "#"); ok {
		if s, err := url.QueryUnescape(frag); err == nil {
			name = s
		}
	}
	scheme := strings.ToLower(strings.SplitN(first, "://", 2)[0])
	if name == "" {
		name = scheme + i18n.T(" 节点", " node")
	}
	if len(lines) > 1 {
		name = fmt.Sprintf(i18n.T("%s 等 %d 个节点", "%s and %d nodes in all"), name, len(lines))
	}
	return name
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// FromQR turns what QR codes read into what the add bar takes: one
// subscription URL, or node links one per line. Install links
// (clash://install-config?url=…, and those of mihomo, Clash Meta,
// Stash, Loon and Shadowrocket's sub://) give their subscription URL.
// Loon's rule link is given as it is (LoonRules); another of its links is
// the error, when nothing else was read.
func FromQR(texts []string) (string, error) {
	var subs, links []string
	var rules string
	var loon error
	for _, t := range texts {
		if l, ok, err := readLoon(t); ok && (err != nil || l.rules) {
			if err != nil {
				loon = err
			} else {
				rules = strings.TrimSpace(t)
			}
			continue
		}
		t = Unwrap(strings.TrimSpace(t))
		switch k, _ := Detect(t); k {
		case Subscription:
			if !slices.Contains(subs, t) {
				subs = append(subs, t)
			}
		case Link:
			for _, l := range strings.Fields(t) {
				if linkScheme.MatchString(l) && !slices.Contains(links, l) {
					links = append(links, l)
				}
			}
		case File:
			return t, nil
		}
	}
	switch {
	case len(links) > 0:
		return strings.Join(links, "\n"), nil
	case len(subs) > 0:
		return subs[0], nil
	case rules != "":
		return rules, nil
	case loon != nil:
		return "", loon
	case len(texts) > 0:
		return "", errors.New(i18n.T("二维码里不是订阅链接或节点链接", "The QR code holds no subscription or node link"))
	}
	return "", errors.New(i18n.T("没有找到二维码", "No QR code found"))
}

// Unwrap gives the subscription URL inside a client's install link, or
// the text as it is. Detect and Add unwrap what is pasted, so an install
// link adds wherever a subscription URL does.
func Unwrap(t string) string {
	if l, ok, err := readLoon(t); ok {
		if err == nil && !l.rules {
			return l.url
		}
		return t
	}
	u, err := url.Parse(t)
	if err != nil {
		return t
	}
	switch strings.ToLower(u.Scheme) {
	case "clash", "clashx", "clash-meta", "mihomo", "stash", "clashmi", "flclash":
		if v := u.Query().Get("url"); v != "" {
			return v
		}
	case "sub":
		// Shadowrocket: sub://<base64 of the URL>#name
		raw := strings.TrimPrefix(t[len(u.Scheme)+3:], "/")
		raw, _, _ = strings.Cut(raw, "#")
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if b, err := enc.DecodeString(raw); err == nil {
				if s := strings.TrimSpace(string(b)); strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
					return s
				}
			}
		}
	}
	return t
}

// Share is what shares a provider: a subscription's URL, or the node
// links pasted in. Files have nothing to share.
func (s *Store) Share(id string) (string, error) {
	p, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf(i18n.T("没有这个 Provider: %s", "No such Provider: %s"), id)
	}
	switch p.Kind {
	case Subscription:
		return p.Source, nil
	case Link:
		b, err := os.ReadFile(s.Path(id))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	return "", errors.New(i18n.T("本地文件没有可分享的链接", "A local file has no link to share"))
}
