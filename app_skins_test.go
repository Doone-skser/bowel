package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/cli"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/skinpack"
)

// skinsApp is cliApp with a skin store of its own and drawing faked. frost
// is a pack's folder, as an agent would write it.
func skinsApp(t *testing.T) (a *App, asks *int, run func(agent string, args ...string) (int, string, string), frost string) {
	t.Helper()
	oldStore, oldDraw := skinStoreP, drawSkin
	skinStoreOnce, skinStoreP = sync.Once{}, nil
	t.Cleanup(func() {
		for _, id := range []string{"frost", "mist"} {
			skinpack.Unregister(id)
		}
		skins = makeSkins()
		skinStoreOnce, skinStoreP, drawSkin = sync.Once{}, oldStore, oldDraw
	})
	drawSkin = func(_ context.Context, dir, surface, look string) ([]byte, error) {
		return []byte("PNG " + surface + " " + look), nil
	}
	a, asks, run = cliApp(t)
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Language = "en" }); err != nil {
		t.Fatal(err)
	}
	i18n.Set("en")
	a.loadSkins()
	dir := t.TempDir()
	if err := skinCLI([]string{"new", "frost", "--dir", dir}, io.Discard); err != nil {
		t.Fatal(err)
	}
	return a, asks, run, filepath.Join(dir, "frost")
}

func editSkin(t *testing.T, dir string, fn func(m map[string]any)) {
	t.Helper()
	p := filepath.Join(dir, "skin.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	fn(m)
	b, _ = json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestOwnSkin: a folder is kept and worn with one command, is still there
// after a restart without the folder, takes an edit under the same id, and
// gives way to the look before it.
func TestOwnSkin(t *testing.T) {
	a, asks, run, frost := skinsApp(t)
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Skin, s.Accent = "sakura", "#123456" }); err != nil {
		t.Fatal(err)
	}
	editSkin(t, frost, func(m map[string]any) { m["accent"] = "#336699" })
	if code, out, errOut := run("", "skin", "use", frost); code != 0 || !strings.Contains(out, "frost") {
		t.Fatalf("use: %d %q %q", code, out, errOut)
	}
	if s := a.settings.Get(); s.Skin != "frost" || s.Accent != "#336699" {
		t.Fatalf("wearing %s %s", s.Skin, s.Accent)
	}
	if *asks != 0 {
		t.Error("the user's own command was asked about")
	}

	// An edit, put on again: what was before stays the way back.
	editSkin(t, frost, func(m map[string]any) { m["accent"], m["version"] = "#993366", "0.2.0" })
	if code, _, errOut := run("", "skin", "use", frost); code != 0 {
		t.Fatal(errOut)
	}
	if s := a.settings.Get(); s.Accent != "#993366" || skinpack.Get("frost").Version != "0.2.0" {
		t.Fatalf("the edit is not worn: %s %s", s.Accent, skinpack.Get("frost").Version)
	}

	// A restart, the folder gone.
	os.RemoveAll(frost)
	skinpack.Unregister("frost")
	skins = makeSkins()
	skinStoreOnce, skinStoreP = sync.Once{}, nil
	a.loadSkins()
	if a.settings.Get().Skin != "frost" || skinpack.Get("frost") == nil {
		t.Fatal("the skin is gone after a restart")
	}
	if err := a.updateSettings(func(s *settings.Settings) { s.LargeText = true }); err != nil {
		t.Fatalf("another setting can't be saved in it: %v", err)
	}
	code, out, _ := run("", "skin", "list", "--json")
	if code != 0 || !strings.Contains(out, `"mine"`) || !strings.Contains(out, `"previous": "sakura"`) {
		t.Errorf("list: %s", out)
	}

	if code, _, errOut := run("", "skin", "back"); code != 0 {
		t.Fatal(errOut)
	}
	if s := a.settings.Get(); s.Skin != "sakura" || s.Accent != "#123456" {
		t.Errorf("back to %s %s", s.Skin, s.Accent)
	}
	// Export, then remove while worn: paper takes its place.
	dir := t.TempDir()
	if err := skinCLI([]string{"export", "frost", "--dir", dir}, io.Discard); err != nil || !exists(filepath.Join(dir, "frost", "skin.json")) {
		t.Errorf("export: %v", err)
	}
	run("", "skin", "use", "frost")
	if code, _, errOut := run("", "skin", "remove", "frost"); code != 0 {
		t.Fatal(errOut)
	}
	if a.settings.Get().Skin != "paper" || skinpack.Get("frost") != nil || exists(filepath.Join(a.dataDir, mySkinsDir, "frost")) {
		t.Errorf("after remove: %s", a.settings.Get().Skin)
	}
	if code, _, _ := run("", "skin", "back"); code == 0 {
		t.Error("back to a skin that is gone")
	}
}

// TestPhoneKeepsLoadedSkin: a phone hands over a copy of the folder picked,
// in its cache, so a skin loaded from one is kept: it is there, and worn,
// after a restart with the copy gone, and can be removed.
func TestPhoneKeepsLoadedSkin(t *testing.T) {
	a, _, _, frost := skinsApp(t)
	asIOS(t)
	st := skinStoreFor(a)
	u, _, pump := galleryParts(t, st)
	defer func(f func() (string, error)) { pickSkinFolder = f }(pickSkinFolder)
	pickSkinFolder = func() (string, error) { return frost, nil }

	rev := skinGal.st.Peek().rev
	u.loadSkinFolder(st)
	pump("the folder", func() bool { return skinGal.st.Peek().rev != rev })
	if pk := skinGal.installedPacks(st)["frost"]; !pk.Mine || pk.Dev {
		t.Fatalf("not kept: %+v", pk)
	}
	if err := a.wearSkin("frost", ""); err != nil {
		t.Fatal(err)
	}

	// A restart, the copy gone.
	os.RemoveAll(frost)
	skinpack.Unregister("frost")
	skins = makeSkins()
	skinStoreOnce, skinStoreP = sync.Once{}, nil
	a.loadSkins()
	if a.settings.Get().Skin != "frost" || skinpack.Get("frost") == nil {
		t.Fatalf("the skin is gone after a restart: wearing %s", a.settings.Get().Skin)
	}

	// It is in the list, the only one a phone has, and can be removed.
	st = skinStoreFor(a)
	tt := ui.NewTesterWith(func() { u.skinGallerySection(palette(), settings.Settings{}) }, 900, 900, ui.TesterOptions{ReduceMotion: true})
	tt.Advance(time.Second)
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Confirm remove"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	pump("the removal", func() bool { return !st.IsMine("frost") && skinGal.st.Peek().busy["frost"] == "" })
	if skinpack.Get("frost") != nil {
		t.Error("still drawn after it was removed")
	}
}

// TestSkinGoneAtStart: a skin that is no longer here gives way to paper,
// so that the settings can be saved.
func TestSkinGoneAtStart(t *testing.T) {
	a, _, _, _ := skinsApp(t)
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Skin = "mist" }); err != nil {
		t.Fatal(err)
	}
	a.loadSkins()
	if got := a.settings.Get().Skin; got != "paper" {
		t.Errorf("wearing %s", got)
	}
}

// TestSkinTools: an agent learns, reads and draws freely; a skin goes on
// only as the policy says, and nothing is kept when the user says no.
func TestSkinTools(t *testing.T) {
	a, asks, _, _ := skinsApp(t)
	srv, s := a.mcpServer(), &mcp.Session{}
	answer := false
	askAgent = func(context.Context, string, string, string) (bool, bool, error) { *asks++; return answer, false, nil }

	guide, err := callTool(t, srv, s, "get_skin_guide", nil)
	if err != nil || !strings.Contains(guide["text"].(string), "skin.json") {
		t.Fatalf("guide: %v", err)
	}
	if schema, err := callTool(t, srv, s, "get_skin_guide", map[string]any{"part": "schema"}); err != nil || !json.Valid([]byte(schema["text"].(string))) {
		t.Fatalf("schema: %v", err)
	}
	base, err := callTool(t, srv, s, "read_skin", map[string]any{"id": "paper"})
	if err != nil {
		t.Fatal(err)
	}
	var skin map[string]any
	if err := json.Unmarshal([]byte(base["text"].(string)), &skin); err != nil {
		t.Fatal(err)
	}
	if _, err := callTool(t, srv, s, "use_skin", map[string]any{"skin": skin}); err == nil || !strings.Contains(err.Error(), "another id") {
		t.Errorf("a built-in's id: %v", err)
	}
	skin["id"], skin["names"] = "mist", map[string]string{"zh": "雾", "en": "Mist"}

	out, err := srvTool(srv, "preview_skin").Run(context.Background(), s, asJSON(map[string]any{"skin": skin}))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(mcp.Result(out))
	if n := strings.Count(string(b), `"type":"image"`); n != 2 || !strings.Contains(string(b), base64.StdEncoding.EncodeToString([]byte("PNG app dark"))) {
		t.Errorf("preview: %d images: %.300s", n, b)
	}
	if *asks != 0 {
		t.Error("reading and drawing asked the user")
	}

	mine := filepath.Join(a.dataDir, mySkinsDir, "mist")
	if _, err := callTool(t, srv, s, "use_skin", map[string]any{"skin": skin}); err == nil || *asks != 1 || exists(mine) || a.settings.Get().Skin != "paper" {
		t.Fatalf("refused, and yet: %v, %d asks, kept %v, wearing %s", err, *asks, exists(mine), a.settings.Get().Skin)
	}
	answer = true
	if _, err := callTool(t, srv, s, "use_skin", map[string]any{"skin": skin}); err != nil || a.settings.Get().Skin != "mist" {
		t.Fatalf("use: %v, wearing %s", err, a.settings.Get().Skin)
	}
	if _, err := callTool(t, srv, s, "use_skin", map[string]any{"previous": true}); err != nil || a.settings.Get().Skin != "paper" {
		t.Errorf("previous: %v, wearing %s", err, a.settings.Get().Skin)
	}
	for _, bad := range []map[string]any{{}, {"id": "mist", "previous": true}, {"path": "mist"}, {"id": "mist", "path": "/x"}, {"id": "../x"}} {
		if _, err := callTool(t, srv, s, "use_skin", bad); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	skin["light"] = map[string]any{"ink": "red"}
	if _, err := callTool(t, srv, s, "preview_skin", map[string]any{"skin": skin}); err == nil {
		t.Error("a broken skin was drawn")
	}
	setPolicy(t, a, "deny")
	if _, err := callTool(t, srv, s, "use_skin", map[string]any{"id": "mist"}); err == nil {
		t.Error("put on against the policy")
	}
}

func srvTool(srv *mcp.Server, name string) mcp.Tool {
	for _, t := range srv.Tools {
		if t.Name == name {
			return t
		}
	}
	return mcp.Tool{}
}

func asJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

// TestSkinSubmitAsks: publishing is asked about whatever the policy is; an
// agent never answers for the user, and no GitHub write comes before yes.
func TestSkinSubmitAsks(t *testing.T) {
	a, _, _, frost := skinsApp(t)
	setPolicy(t, a, "allow")
	editSkin(t, frost, func(m map[string]any) {
		m["author"], m["license"], m["tags"] = "someone", "MIT", []string{"quiet"}
		m["names"] = map[string]string{"zh": "霜", "en": "Frost"}
		m["notes"] = map[string]string{"zh": "冷白", "en": "Cold white"}
	})
	oldAsk, oldOpen := askPublish, openPreview
	t.Cleanup(func() { askPublish, openPreview = oldAsk, oldOpen })
	asked, opened := "", 0
	openPreview = func(string) error { opened++; return nil }
	askPublish = func(_ context.Context, client, title, detail string) (bool, error) {
		asked = client + title + detail
		return false, nil
	}

	var wrote []string
	gh := func(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		switch {
		case stdin != nil || strings.Contains(line, "POST") || strings.Contains(line, "PATCH"):
			wrote = append(wrote, line)
			return nil, errors.New("no writes here")
		case strings.HasPrefix(line, "auth status"):
			return nil, nil
		case strings.Contains(line, "contents/"):
			return nil, errors.New("gh: Not Found (HTTP 404)")
		case strings.Contains(line, "pulls"):
			return []byte("[]"), nil
		case strings.HasSuffix(line, "user"):
			return []byte(`{"login":"octo"}`), nil
		}
		return []byte("{}"), nil
	}
	submit := func(agent string, ask func(string) (string, error)) (int, string) {
		var out, errOut bytes.Buffer
		code := cli.Run(cli.Env{Args: []string{"skin", "submit", frost}, Stdout: &out, Stderr: &errOut, Socket: cliSocket(a.dataDir), Ask: ask,
			Getenv: func(k string) string { return map[string]string{"BOWEL_AGENT": agent}[k] },
			SubmitSkin: func(ctx context.Context, args []string, confirm func(cli.SkinSubmission) error) error {
				return submitSkinTo(ctx, args, confirm, &out, gh)
			}})
		return code, errOut.String()
	}
	typed := func(s string) func(string) (string, error) { return func(string) (string, error) { return s, nil } }

	// An agent at a terminal is still sent to the window.
	if code, said := submit("Tester", typed("submit")); code == 0 || !strings.Contains(asked, "octo") || opened != 2 || len(wrote) != 0 {
		t.Fatalf("agent: %d %q, asked %q, %d opened, wrote %v", code, said, asked, opened, wrote)
	}
	if code, _ := submit("", typed("")); code == 0 || len(wrote) != 0 {
		t.Fatalf("an empty answer published: %v", wrote)
	}
	// Yes lets it write, to a GitHub that takes nothing here.
	if code, _ := submit("", typed("submit")); code == 0 || len(wrote) == 0 {
		t.Fatal("a yes did not go on to publish")
	}
}
