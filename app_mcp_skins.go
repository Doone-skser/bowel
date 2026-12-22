package main

// Skins for agents and the command line: how to write one, those there are,
// a drawing of one, and putting one on. An agent needs nothing but these:
// the guide and the schema come with the app, and a pack is data, so what
// it writes is drawn at once, with no source code and no build.
//
// Reading and drawing change nothing and are free. Keeping, wearing and
// removing one follow the user's policy, as every change does. Publishing
// one is not the policy's to allow: confirm_skin_submit always asks.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/skingallery"
	"github.com/oboo/moho/internal/skinpack"
	skinfiles "github.com/oboo/moho/skins"
)

// indentJSON is b indented, nil when it isn't JSON.
func indentJSON(b []byte) []byte {
	var out bytes.Buffer
	if json.Indent(&out, b, "", "  ") != nil {
		return nil
	}
	out.WriteByte('\n')
	return out.Bytes()
}

// skinView is a skin as list_skins gives it.
type skinView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Note    string `json:"note,omitempty"`
	Version string `json:"version"`
	Author  string `json:"author,omitempty"`
	// Kind: builtin, gallery (downloaded), mine (made here) or folder
	// (loaded from a folder until Bowel quits).
	Kind  string `json:"kind"`
	InUse bool   `json:"inUse"`
	Light bool   `json:"light"`
	Dark  bool   `json:"dark"`
	Dir   string `json:"dir,omitempty"`
}

func (a *App) skinViews() []skinView {
	here := map[string]skingallery.Pack{}
	if st := skinStoreFor(a); st != nil {
		for _, p := range st.Installed() {
			here[p.ID] = p
		}
	}
	using := a.settings.Get().Skin
	var out []skinView
	for _, p := range skinpack.All() {
		v := skinView{ID: p.ID, Name: p.Name(i18n.Lang()), Note: p.Note(i18n.Lang()), Version: p.Version, Kind: "builtin",
			InUse: p.ID == using, Light: p.Light != nil, Dark: p.Dark != nil}
		if h, ok := here[p.ID]; ok {
			v.Dir, v.Author, v.Kind = h.Dir, h.Author, "gallery"
			switch {
			case h.Dev:
				v.Kind = "folder"
			case h.Mine:
				v.Kind = "mine"
			}
		}
		out = append(out, v)
	}
	return out
}

// givenSkin is what preview_skin and use_skin are given: one of the three.
type givenSkin struct {
	ID   string          `json:"id"`
	Path string          `json:"path"`
	Skin json.RawMessage `json:"skin"`
}

// written says whether it is a pack to read, not one Bowel has.
func (g givenSkin) written() bool { return g.Path != "" || len(g.Skin) > 0 }

func (g givenSkin) one() error {
	n := 0
	for _, on := range []bool{g.ID != "", g.Path != "", len(g.Skin) > 0} {
		if on {
			n++
		}
	}
	if n != 1 {
		return errors.New("give one of id, path and skin")
	}
	if g.Path != "" && !filepath.IsAbs(g.Path) {
		return errors.New("path must be absolute")
	}
	return nil
}

// dir is the folder of the pack it names; done is called after.
func (g givenSkin) dir(a *App) (dir string, done func(), err error) {
	switch {
	case g.Path != "":
		return filepath.Clean(g.Path), func() {}, nil
	case len(g.Skin) > 0:
		return writtenSkin(g.Skin)
	}
	return a.skinDir(g.ID)
}

var skinInput = map[string]any{
	"id":   str("A skin Bowel has, from list_skins."),
	"path": str("The folder of a skin you wrote (it holds skin.json and its images), an absolute path on the computer Bowel runs on."),
	"skin": map[string]any{"type": "object", "description": "A whole skin.json, when you can't write files there. No images then."},
}

// skinArgs is skinInput with more.
func skinInputWith(more map[string]any) map[string]any {
	m := map[string]any{}
	for k, v := range skinInput {
		m[k] = v
	}
	for k, v := range more {
		m[k] = v
	}
	return obj(m)
}

func (a *App) skinTools() []mcp.Tool {
	return []mcp.Tool{
		{
			Name: "get_skin_guide", Title: "How to write a skin", ReadOnly: true,
			Description: "How to write or change a Bowel skin: the format with worked examples, the limits and the common mistakes. Read it before writing one. part schema is the JSON Schema of skin.json, which describes every field.",
			Input:       obj(map[string]any{"part": str("guide when left out.", "guide", "schema")}),
			Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
				var p struct{ Part string }
				if err := mcp.Args(raw, &p); err != nil {
					return nil, err
				}
				if p.Part == "schema" {
					return string(skinfiles.Schema), nil
				}
				return skinfiles.Guide, nil
			},
		},
		{
			Name: "list_skins", Title: "Skins", ReadOnly: true,
			Description: "The skins Bowel has, with the one in use, and the one use_skin's previous would go back to. kind: builtin; gallery, downloaded; mine, made on this computer; folder, loaded from a folder until Bowel quits.",
			Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
				out := map[string]any{"skins": a.skinViews(), "inUse": a.settings.Get().Skin}
				if b, ok := a.skinBefore(); ok {
					out["previous"] = b.Skin
				}
				return out, nil
			},
		},
		{
			Name: "read_skin", Title: "Read a skin", ReadOnly: true,
			Description: "A skin's skin.json, to start your own from. Give yours an id, names and a version of its own; keep the author and license of what you build on, or say whose it was in the notes.",
			Input:       obj(map[string]any{"id": skinInput["id"]}, "id"),
			Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := mcp.Args(raw, &p); err != nil {
					return nil, err
				}
				b, err := a.readSkin(p.ID)
				if err != nil {
					return nil, err
				}
				return string(b), nil
			},
		},
		{
			Name: "preview_skin", Title: "Draw a skin", ReadOnly: true,
			Description: "Checks a skin and draws Bowel's window in it, on sample data, as a PNG. Changes nothing. Look at both appearances before you put a skin on. Give one of id, path and skin.",
			Input: skinInputWith(map[string]any{
				"appearance": str("Which to draw; both that the skin has when left out.", "light", "dark"),
				"surface":    str("app is the window; app-map, with the map open; the others are the skin's surfaces alone. app when left out.", "app", "app-map", "window", "map", "card", "adorn"),
			}),
			Run: a.previewSkin,
		},
		{
			Name: "use_skin", Title: "Put a skin on", Destructive: true,
			Description: "Puts a skin on. One given by path or skin is checked, copied to the user's own skins (in place of an earlier one of its id) and stays there: after another edit, call it again. previous goes back to the skin before the last use_skin. Give one of id, path, skin and previous.",
			Input:       skinInputWith(map[string]any{"previous": map[string]any{"type": "boolean"}}),
			Run:         a.useSkin,
		},
		{
			Name: "remove_skin", Title: "Remove a skin", Destructive: true,
			Description: "Deletes a downloaded skin, or one of the user's own, which can't be downloaded again. The built-in ones stay.",
			Input:       obj(map[string]any{"id": skinInput["id"]}, "id"),
			Run:         a.removeSkinTool,
		},
	}
}

// readSkin is the skin.json of the pack id.
func (a *App) readSkin(id string) ([]byte, error) {
	dir, done, err := a.skinDir(id)
	if err != nil {
		return nil, err
	}
	defer done()
	return readSkinJSON(dir)
}

func (a *App) previewSkin(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
	var p struct {
		givenSkin
		Appearance string `json:"appearance"`
		Surface    string `json:"surface"`
	}
	if err := mcp.Args(raw, &p); err != nil {
		return nil, err
	}
	if err := p.one(); err != nil {
		return nil, err
	}
	dir, done, err := p.dir(a)
	if err != nil {
		return nil, err
	}
	defer done()
	if p.written() {
		if _, err := skinStoreFor(a).CheckOwn(dir); err != nil && !errors.Is(err, skingallery.ErrTaken) {
			return nil, err
		}
	}
	pk, err := skinpack.LoadDir(dir)
	if err != nil {
		return nil, err
	}
	if p.Surface == "" {
		p.Surface = "app"
	}
	looks := []string{"light", "dark"}
	if p.Appearance != "" {
		looks = []string{p.Appearance}
	}
	out := mcp.Pictures{}
	drawn := []string{}
	for _, look := range looks {
		if pk.Palette(look == "dark") == nil {
			if p.Appearance == "" {
				continue
			}
			return nil, fmt.Errorf("%s has no %s palette", pk.ID, look)
		}
		b, err := drawSkin(ctx, dir, p.Surface, look)
		if err != nil {
			return nil, err
		}
		drawn = append(drawn, look)
		out.Images = append(out.Images, mcp.Image{MIME: "image/png", Data: b})
	}
	out.Value = map[string]any{"id": pk.ID, "surface": p.Surface, "drawn": drawn, "warnings": skinWarnings(dir)}
	return out, nil
}

func (a *App) useSkin(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
	var p struct {
		givenSkin
		Previous bool `json:"previous"`
	}
	if err := mcp.Args(raw, &p); err != nil {
		return nil, err
	}
	st := skinStoreFor(a)
	what := words{"换皮肤", "Change the skin"}
	using := a.settings.Get().Skin
	name := func(id string) string {
		if pk := skinpack.Get(id); pk != nil {
			return fmt.Sprintf("%s (%s)", pk.Name(i18n.Lang()), id)
		}
		return id
	}
	if p.Previous {
		if p.ID != "" || p.written() {
			return nil, errors.New("give one of id, path, skin and previous")
		}
		b, ok := a.skinBefore()
		if !ok {
			return nil, errNoSkinBefore()
		}
		_, err := a.changeOnly(ctx, s, what, name(using)+" → "+name(b.Skin), func() error {
			_, err := a.skinBack()
			return err
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"inUse": b.Skin}, nil
	}
	if err := p.one(); err != nil {
		return nil, err
	}
	if !p.written() {
		if skinpack.Get(p.ID) == nil {
			return nil, fmt.Errorf(i18n.T("没有这款皮肤: %s", "No such skin: %s"), p.ID)
		}
		if using == p.ID {
			return map[string]any{"inUse": p.ID}, nil
		}
		if _, err := a.changeOnly(ctx, s, what, name(using)+" → "+name(p.ID), func() error { return a.wearSkin(p.ID, "") }); err != nil {
			return nil, err
		}
		return map[string]any{"inUse": p.ID}, nil
	}

	dir, done, err := p.dir(a)
	if err != nil {
		return nil, err
	}
	defer done()
	m, err := st.CheckOwn(dir)
	if errors.Is(err, skingallery.ErrTaken) {
		return nil, fmt.Errorf(i18n.T("已经有一款叫 %s 的内置或下载的皮肤，换一个 id", "A built-in or downloaded skin is called %s already; give yours another id"), m.ID)
	}
	if err != nil {
		return nil, err
	}
	title := skingallery.Pack{Meta: m}.Name(i18n.Lang())
	detail := fmt.Sprintf("%s → %s (%s) %s\n", name(using), title, m.ID, m.Version)
	if using == m.ID {
		detail = fmt.Sprintf("%s (%s) %s\n", title, m.ID, m.Version)
	}
	detail += i18n.T("保存到「我的皮肤」。皮肤只是数据，不运行代码。", "Saved to your own skins. A skin is data only and runs no code.")
	var kept skingallery.Pack
	_, err = a.changeOnly(ctx, s, what, detail, func() error {
		var err error
		if kept, err = st.Save(dir); err != nil {
			return err
		}
		defer a.skinsRedrawn()
		if kept.ID != m.ID {
			return fmt.Errorf("id: changed from %q to %q while you were asked", m.ID, kept.ID)
		}
		return a.wearSkin(kept.ID, "")
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"inUse": kept.ID, "version": kept.Version, "dir": kept.Dir, "warnings": skinWarnings(kept.Dir)}, nil
}

func (a *App) removeSkinTool(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
	var p struct{ ID string }
	if err := mcp.Args(raw, &p); err != nil {
		return nil, err
	}
	var v skinView
	for _, k := range a.skinViews() {
		if k.ID == p.ID {
			v = k
		}
	}
	switch {
	case v.ID == "":
		return nil, fmt.Errorf(i18n.T("没有这款皮肤: %s", "No such skin: %s"), p.ID)
	case v.Kind == "builtin":
		return nil, errors.New(i18n.T("内置的皮肤不能删除", "A built-in skin can't be removed"))
	}
	detail := fmt.Sprintf("%s (%s) %s", v.Name, v.ID, v.Version)
	if v.Kind == "mine" {
		detail += "\n" + i18n.T("这是你自己的皮肤，删除后不能重新下载。", "This is one of your own skins; it can't be downloaded again.")
	}
	st := skinStoreFor(a)
	_, err := a.changeOnly(ctx, s, words{"删除皮肤", "Remove a skin"}, detail, func() error {
		defer a.skinsRedrawn()
		// Off first: the settings must never name a skin that is gone.
		if v.InUse && !st.IsBuiltin(v.ID) {
			if err := a.wearSkin(skingallery.Fallback, ""); err != nil {
				return err
			}
		}
		return st.Remove(v.ID)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"removed": v, "inUse": a.settings.Get().Skin}, nil
}

// askPublish asks the user whether client may publish a skin as title and
// detail say. Unlike askAgent it offers no way not to be asked again: each
// publication is its own. Tests replace it.
var askPublish = func(ctx context.Context, client, title, detail string) (bool, error) {
	askMu.Lock()
	defer askMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	type answer struct {
		r   mygo.MessageResult
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		mygo.App.Focus()
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:          mygo.MessageQuestion,
			Message:       fmt.Sprintf(i18n.T("%s 想把皮肤「%s」公开提交到 GitHub", "%s wants to publish the skin “%s” on GitHub"), client, title),
			Detail:        detail,
			Buttons:       []string{i18n.T("提交", "Publish"), i18n.T("取消", "Cancel")},
			DefaultButton: 1, CancelButton: 1,
		})
		ch <- answer{r, err}
	}()
	select {
	case ans := <-ch:
		return ans.err == nil && ans.r.Button == 0, ans.err
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// openPreview shows an image in the desktop's viewer. Tests replace it.
var openPreview = func(path string) error { return mygo.Shell.OpenPath(path) }

// confirmSubmitTool is how `bowel skin submit` asks the user, when it has no
// person's terminal to ask at: an agent runs it, most of the time. It is on
// the command line's socket alone.
func (a *App) confirmSubmitTool() mcp.Tool {
	return mcp.Tool{
		Name: "confirm_skin_submit", Title: "Ask to publish a skin",
		Description: "Asks the user whether a skin may be published, whatever the policy for agents is.",
		Input: obj(map[string]any{"name": str("The skin."), "detail": str("What is published, where and as whom."),
			"previews": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}, "name", "detail"),
		Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
			var p struct {
				Name, Detail string
				Previews     []string
			}
			if err := mcp.Args(raw, &p); err != nil {
				return nil, err
			}
			what := words{"提交皮肤到 GitHub", "Publish a skin on GitHub"}
			if !isLocal(s) && a.settings.Get().Policy() == "deny" {
				return nil, a.approve(ctx, s, what, p.Name) // says why, and notes it
			}
			if a.headless {
				return nil, errors.New(i18n.T("这里没有窗口可以询问：请用户在自己的终端里运行 `bowel skin submit`。", "There is no window to ask in here: the user can run `bowel skin submit` at a terminal of their own."))
			}
			for _, f := range p.Previews {
				if filepath.IsAbs(f) && strings.EqualFold(filepath.Ext(f), ".png") {
					if err := openPreview(f); err != nil {
						log.Println("skins:", err)
					}
				}
			}
			ok, err := askPublish(ctx, s.Name(), p.Name, p.Detail)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errors.New(i18n.T("用户没有同意提交这款皮肤。", "The user did not agree to publish this skin."))
			}
			return map[string]any{"confirmed": true}, nil
		},
	}
}
