package pack

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const chatPack = `name: ChatGPT
domains: [chatgpt.com, openai.com]
rulesets: [https://example.com/openai.list]
apps:
  windows: [ChatGPT.exe]
  macos: [{name: ChatGPT.app, id: com.openai.chat}]
policy: {group: ai}
`

// served is a pack server whose file can change.
type served struct {
	mu   sync.Mutex
	body string
	code int
}

func serve(t *testing.T, body string) (*served, *httptest.Server) {
	t.Helper()
	s := &served{body: body, code: 200}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.WriteHeader(s.code)
		_, _ = w.Write([]byte(s.body))
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *served) set(body string, code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body, s.code = body, code
}

func TestLocate(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/u/r/blob/main/packs/chat.yaml": "https://raw.githubusercontent.com/u/r/main/packs/chat.yaml",
		"https://gist.github.com/u/abc":                    "https://gist.githubusercontent.com/u/abc/raw",
		"https://example.com/p.yaml":                       "https://example.com/p.yaml",
		"/home/me/p.yaml":                                  "/home/me/p.yaml",
	} {
		if got, err := Locate(in); err != nil || got != want {
			t.Errorf("Locate(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"http://example.com/p.yaml", "p.yaml", "https://a@example.com/p.yaml", "https://gist.github.com/u/abc#file-a-yaml"} {
		if _, err := Locate(in); err == nil {
			t.Errorf("Locate(%q) took it", in)
		}
	}
}

func TestBaseID(t *testing.T) {
	p, _ := Parse([]byte(chatPack))
	for src, want := range map[string]string{
		"https://example.com/packs/ChatGPT_Plus.yaml":  "chatgpt-plus",
		"https://gist.githubusercontent.com/u/abc/raw": "abc",
		"/home/me/x.yaml": "chatgpt", // too short: the name
	} {
		if got := BaseID(p, src); got != want {
			t.Errorf("BaseID(%q) = %q, want %q", src, got, want)
		}
	}
	p.ID = "given"
	if got := BaseID(p, "/x/y.yaml"); got != "given" {
		t.Errorf("a pack's own id: %q", got)
	}
}

// Install, read back after a restart, update: the file changes, the apps
// agreed to don't, and an app the update adds is told apart.
func TestStoreInstallAndUpdate(t *testing.T) {
	ctx := context.Background()
	srv, ts := serve(t, chatPack)
	dir := filepath.Join(t.TempDir(), "packs")
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Fetch(ctx, ts.Client(), ts.URL+"/chat.yaml")
	if err != nil || f.Pack == nil {
		t.Fatalf("fetch: %v %v", err, f.Findings)
	}
	id := s.FreeID(BaseID(f.Pack, f.Raw), f.Raw, nil)
	if id != "chat" {
		t.Fatalf("id %q", id)
	}
	if err := s.Install(id, f); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pack.yaml", "meta.json"} {
		if _, err := os.Stat(filepath.Join(dir, id, name)); err != nil {
			t.Fatal(err)
		}
	}
	if other := s.FreeID("chat", "https://elsewhere.example/chat.yaml", nil); other != "chat-2" {
		t.Fatalf("another source's id: %q", other)
	}

	s, _ = OpenStore(dir) // a restart
	p, m, ok := s.Get(id)
	if !ok || p.Names.In("en") != "ChatGPT" || m.Source != f.Raw || m.SHA256 != Sum([]byte(chatPack)) {
		t.Fatalf("after a restart: %v %+v", ok, m)
	}
	if s.Stale(id, time.Now()) || !s.Stale(id, time.Now().Add(UpdateEvery)) {
		t.Fatal("stale after a day only")
	}

	next := strings.Replace(chatPack, "windows: [ChatGPT.exe]", "windows: [ChatGPT.exe, codex.exe]", 1)
	next = strings.Replace(next, "openai.com]", "openai.com, sora.com]", 1)
	srv.set(next, 200)
	changed, err := s.Update(ctx, ts.Client(), id)
	if err != nil || !changed {
		t.Fatalf("update: %v %v", changed, err)
	}
	p, m, _ = s.Get(id)
	if len(p.Services[0].Domains) != 3 {
		t.Fatalf("the new file is in use: %v", p.Services[0].Domains)
	}
	if got := m.Agreed.Added(p.Services[0].Apps, "windows"); !slices.Equal(got, []string{"codex.exe"}) {
		t.Fatalf("added apps %v", got)
	}
	if got := m.Agreed.Added(p.Services[0].Apps, "macos"); len(got) != 0 {
		t.Fatalf("nothing added on macOS: %v", got)
	}
	if err := s.Agree(id); err != nil {
		t.Fatal(err)
	}
	if _, m, _ = s.Get(id); len(m.Agreed.Added(p.Services[0].Apps, "windows")) != 0 {
		t.Fatal("agreed")
	}

	// A failing update keeps the last good file, and says why.
	srv.set("not: [a pack", 200)
	if _, err := s.Update(ctx, ts.Client(), id); err == nil {
		t.Fatal("a broken file was taken")
	}
	p, m, _ = s.Get(id)
	if len(p.Services[0].Domains) != 3 || m.Error == "" {
		t.Fatalf("kept: %v %q", p.Services[0].Domains, m.Error)
	}
	srv.set("", 404)
	if _, err := s.Update(ctx, ts.Client(), id); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404: %v", err)
	}
	if changed, err := func() (bool, error) { srv.set(next, 200); return s.Update(ctx, ts.Client(), id) }(); err != nil || changed {
		t.Fatalf("the same file again: %v %v", changed, err)
	}
	if _, m, _ = s.Get(id); m.Error != "" {
		t.Fatalf("the error clears: %q", m.Error)
	}
}

// Snapshot and Replace carry the packs through a backup; Keep and Delete
// leave nothing behind.
func TestStoreSnapshotReplaceKeep(t *testing.T) {
	ctx := context.Background()
	_, ts := serve(t, chatPack)
	s, _ := OpenStore(t.TempDir())
	f, err := Fetch(ctx, ts.Client(), ts.URL+"/a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Install("a", f); err != nil {
		t.Fatal(err)
	}
	if err := s.Install("b", f); err != nil {
		t.Fatal(err)
	}
	meta, files := s.Snapshot(map[string]bool{"a": true})
	if len(meta) != 1 || string(files["a"]) != chatPack {
		t.Fatalf("snapshot %v", meta)
	}
	other, _ := OpenStore(t.TempDir())
	if err := other.Install("c", f); err != nil {
		t.Fatal(err)
	}
	files["bad"], meta["bad"] = []byte("domains: [x"), Meta{}
	if err := other.Replace(meta, files); err != nil {
		t.Fatal(err)
	}
	if got := other.IDs(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("replaced: %v", got)
	}
	if _, err := os.Stat(filepath.Join(other.Dir(), "c")); !os.IsNotExist(err) {
		t.Fatal("c's directory is left")
	}
	s.Keep(map[string]bool{"b": true})
	if got := s.IDs(); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("kept %v", got)
	}
	s.Delete("b")
	if entries, _ := os.ReadDir(s.Dir()); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

// A group pack's services, and the apps of each, count as agreed to when
// installed. One an update adds waits, one it leaves out is forgotten, and
// PutBack takes the update back.
func TestStoreGroupPack(t *testing.T) {
	ctx := context.Background()
	data, err := os.ReadFile("testdata/ok-games-voice.yaml")
	if err != nil {
		t.Fatal(err)
	}
	srv, ts := serve(t, string(data))
	dir := t.TempDir()
	s, _ := OpenStore(dir)
	f, err := Fetch(ctx, ts.Client(), ts.URL+"/games.yaml")
	if err != nil || f.Pack == nil {
		t.Fatalf("fetch: %v", err)
	}
	if id := s.FreeID("games", f.Raw, func(id string) bool { return id == "games" }); id != "games-2" {
		t.Fatalf("a deleted pack's id was given away: %s", id)
	}
	const id = "games-voice"
	if err := s.Install(id, f); err != nil {
		t.Fatal(err)
	}
	s, _ = OpenStore(dir) // a restart
	p, m, ok := s.Get(id)
	if !ok || p.Kind() != KindGroup || len(m.Waiting(p)) != 0 {
		t.Fatalf("installed: %v %+v", ok, m)
	}
	if apps, ok := m.AgreedIn("discord"); !ok || !apps.Has("windows", "Discord.exe") {
		t.Fatalf("agreed %+v %v", apps, ok)
	}
	if _, ok := p.Find(""); ok {
		t.Fatal("a group pack has no service of its own")
	}

	was, ok := s.Saved(id)
	if !ok {
		t.Fatal("not saved")
	}
	next := strings.Replace(string(data), "[Discord.exe]", "[Discord.exe, DiscordPTB.exe]", 1)
	next = next[:strings.Index(next, "  - id: steam-store")] + "  - {id: epic, names: {en: Epic}, domains: [epicgames.com], apps: {windows: [Epic.exe]}}\n"
	srv.set(next, 200)
	if changed, err := s.Update(ctx, ts.Client(), id); err != nil || !changed {
		t.Fatalf("update: %v %v", changed, err)
	}
	p, m, _ = s.Get(id)
	if w := m.Waiting(p); len(w) != 1 || w[0].ID != "epic" {
		t.Fatalf("waiting %+v", w)
	}
	if _, ok := m.AgreedIn("steam-store"); ok {
		t.Fatal("a service left out is still agreed to")
	}
	sv, _ := p.Find("discord")
	if apps, _ := m.AgreedIn("discord"); !slices.Equal(apps.Added(sv.Apps, "windows"), []string{"DiscordPTB.exe"}) {
		t.Fatalf("the new app isn't told apart: %+v", apps)
	}
	if err := s.Agree(id, "epic", "nope"); err == nil {
		t.Fatal("agreed to a service that isn't there")
	}
	if err := s.Agree(id, "epic"); err != nil {
		t.Fatal(err)
	}
	if _, m, _ = s.Get(id); len(m.Waiting(p)) != 0 {
		t.Fatal("agreed, still waiting")
	}
	if apps, _ := m.AgreedIn("discord"); apps.Has("windows", "DiscordPTB.exe") {
		t.Fatal("agreeing to Epic agreed to Discord's app")
	}
	if err := s.PutBack(id, was); err != nil {
		t.Fatal(err)
	}
	s, _ = OpenStore(dir)
	p, m, _ = s.Get(id)
	if _, ok := m.AgreedIn("steam-store"); !ok || len(p.Services) != 2 || m.SHA256 != Sum(data) {
		t.Fatalf("not put back: %+v", m)
	}

	// A source that turns into a service pack is refused.
	srv.set(chatPack, 200)
	if _, err := s.Update(ctx, ts.Client(), id); err == nil {
		t.Fatal("a group pack became a service pack")
	}
	meta, files := s.Snapshot(map[string]bool{id: true})
	other, _ := OpenStore(t.TempDir())
	if err := other.Replace(meta, files); err != nil || len(other.IDs()) != 1 {
		t.Fatalf("in a backup: %v %v", err, other.IDs())
	}
}

func TestAppsOn(t *testing.T) {
	p, _ := Parse([]byte(chatPack))
	a := p.Services[0].Apps
	if got := a.On("macos"); !slices.Equal(got, []string{"ChatGPT.app"}) {
		t.Fatal(got)
	}
	if a.On("ios") != nil || a.Count() != 2 || !Shared("chrome.exe") || !WholeCountry("geoip:CN") || WholeCountry("openai.com") {
		t.Fatal("helpers")
	}
}
