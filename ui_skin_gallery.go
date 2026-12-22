package main

// The skin gallery in Settings → 皮肤 (docs/skin-format.md, "The
// gallery"): the packs downloaded or loaded on this computer, the gallery
// of bowel.dev/skins with its previews, and 从文件夹载入 for development.
// internal/skingallery does the work; app_skin_gallery.go makes its store.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
	"github.com/oboo/moho/internal/skingallery"
)

// skinGalleryUI is the gallery's state, kept on the main thread: open is
// whether its dialog is up, st what the views follow.
type skinGalleryUI struct {
	open *ui.Signal[bool]
	st   *ui.Store[skinGalleryState]
	// asked are the previews whose download started, by URL.
	asked map[string]bool
	// packs is the store's packs as of rev packsRev (installedPacks).
	packs    map[string]skingallery.Pack
	packsRev int
}

type skinGalleryState struct {
	// focus is the skin a bowel://skin/<id> link opened the gallery on
	// (ui_skin_link.go): the dialog shows it alone until 显示全部.
	focus   string
	loading bool
	idx     *skingallery.Index
	err     string
	busy    map[string]string // id → what is under way: "install", "remove"
	// previews are the images downloaded, by URL; absent while one loads,
	// when it failed or none was asked for.
	previews map[string]ui.ImageSource
	// devErr is what the last save of a folder loaded for development
	// failed with, by id.
	devErr map[string]string
	// confirm is the pack whose 删除 or 还原内置 asks to be pressed again,
	// for skinConfirmFor, as Providers' 删除; confSeq counts the asks, so
	// that only the last one's time ends it.
	confirm string
	confSeq int
	// loadGen counts the index's fetches, so that only the latest one's
	// answer is shown.
	loadGen int
	// rev counts the changes to the packs on this computer: downloaded,
	// removed, loaded from a folder or saved there.
	rev int
}

func newSkinGallery() skinGalleryUI {
	return skinGalleryUI{open: ui.NewSignal(false), st: ui.NewStore(skinGalleryState{})}
}

var skinGal = newSkinGallery()

// skinFetchFor bounds a fetch of the index; past it (and a little more,
// should its answer be lost on the way) the dialog stops waiting.
const skinFetchFor = 30 * time.Second

// skinConfirmFor is how long a pressed 删除 waits for 确认删除.
const skinConfirmFor = 6 * time.Second

// update changes the gallery's state, from a handler or galleryUpdate.
func (g *skinGalleryUI) update(fn func(s *skinGalleryState)) { g.st.Update(fn) }

// installedPacks is the store's packs by id, followed: read again as the
// packs change (rev).
func (g *skinGalleryUI) installedPacks(st *skingallery.Store) map[string]skingallery.Pack {
	rev := g.st.Get().rev
	if g.packs == nil || g.packsRev != rev {
		g.packs, g.packsRev = map[string]skingallery.Pack{}, rev
		for _, pk := range st.Installed() {
			g.packs[pk.ID] = pk
		}
	}
	return g.packs
}

// ask has id's removal wait for a second press, until skinConfirmFor.
func (g *skinGalleryUI) ask(id string) {
	c := ui.Current()
	var seq int
	g.update(func(s *skinGalleryState) { s.confirm = id; s.confSeq++; seq = s.confSeq })
	c.After(skinConfirmFor, func() {
		g.update(func(s *skinGalleryState) {
			if s.confSeq == seq {
				s.confirm = ""
			}
		})
	})
}

// removeText is what removing pk does, said on the step that confirms it.
func removeText(st *skingallery.Store, id, name, version string) string {
	if st.IsBuiltin(id) {
		return fmt.Sprintf(i18n.T("删除下载的「%s」%s，换回内置的版本", "Deletes the downloaded “%s” %s and goes back to the built-in one"), name, version)
	}
	if st.IsMine(id) {
		return fmt.Sprintf(i18n.T("「%s」是你自己的皮肤，删除后找不回来", "“%s” is your own skin; it can't be brought back"), name)
	}
	return fmt.Sprintf(phoneSays(i18n.T("「%s」会从这台电脑删除，之后可以在皮肤库重新下载", "“%s” is deleted from this computer; you can download it again from the gallery")), name)
}

// removeButtons are 删除 (or 还原内置), and once pressed, 取消 and the
// danger 确认删除 (确认还原) that removes the pack.
func (u *UI) removeButtons(p *pal, st *skingallery.Store, id, key string) {
	g := &skinGal
	builtin := st.IsBuiltin(id)
	ui.Show(func() bool { return g.st.Get().confirm == id }, func() {
		btn(p, i18n.T("取消", "Cancel")).Key(key + "-cancel").OnClick(func() { g.update(func(s *skinGalleryState) { s.confirm = "" }) })
		label := i18n.T("确认删除", "Confirm remove")
		if builtin {
			label = i18n.T("确认还原", "Confirm revert")
		}
		button(p, label, ctlDangerArmed, ctlM).Key(key + "-confirm").OnClick(func() {
			g.update(func(s *skinGalleryState) { s.confirm = "" })
			u.removeSkin(st, id)
		})
	}, func() {
		label := i18n.T("删除", "Remove")
		if builtin {
			label = i18n.T("还原内置", "Revert to built-in")
		}
		btn(p, label).Key(key).OnClick(func() { g.ask(id) })
	})
}

// galleryUpdate runs fn on the main thread, as what the gallery's
// downloads find comes back, and redraws the settings window. With no
// window to redraw, fn still runs, so the state never waits on a window.
// Tests, which have no window, run it themselves.
var galleryUpdate = func(u *UI, fn func()) {
	if u.set.win.Load() == nil && u.win == nil {
		mygo.RunOnMain(fn)
		return
	}
	u.settingsUpdate(fn)
}

// galleryToast says msg in the settings window; on the main thread.
func (u *UI) galleryToast(msg string) { u.setToast(msg) }

// pickSkinFolder asks for a pack's folder; "" when none was chosen. Tests
// replace it.
var pickSkinFolder = func() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title: i18n.T("选择皮肤所在的文件夹", "Choose a skin's folder"), Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// skinGallerySection is drawn under the skins' cards: the packs downloaded
// or loaded, and the ways to get more. What it shows follows the settings
// shown, not those it was made with.
func (u *UI) skinGallerySection(p *pal, _ settings.Settings) {
	st := skinStoreFor(u.app)
	if st == nil {
		return
	}
	g := &skinGal
	optWide(p, i18n.T("下载的皮肤", "Downloaded skins"), i18n.T("从皮肤库下载、或从文件夹载入的皮肤；内置的在上面", "Skins downloaded from the gallery or loaded from a folder; the built-in ones are above"), func() {
		ui.Column().Key("skin-gallery").Style(style.Gap(6), style.Grow(1)).Children(func() {
			ui.DynamicOn(func() int { return g.st.Get().rev }, func(int) {
				// The user's own have a section of their own on a computer
				// (mySkinsSection).
				installed := slices.DeleteFunc(st.Installed(), func(pk skingallery.Pack) bool { return pk.Mine && desktopServices() })
				if len(installed) == 0 {
					ui.Text(i18n.T("还没有下载的皮肤。打开皮肤库挑一款，或从文件夹载入自己做的。", "No skins downloaded yet. Pick one from the gallery, or load your own from a folder.")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
				}
				for _, pk := range installed {
					u.installedSkinRow(p, st, pk)
				}
			})
			ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
				btn(p, i18n.T("皮肤库…", "Skin gallery…")).Key("gallery-open").OnClick(func() {
					g.open.Set(true)
					// Opened again after a failure, it tries again.
					if s := g.st.Peek(); (s.idx == nil || s.err != "") && !s.loading {
						u.fetchSkinIndex(st)
					}
				})
				btn(p, i18n.T("从文件夹载入…", "Load from folder…")).Key("gallery-load").
					Tooltip(i18n.T("开发皮肤时用：载入一个文件夹，每次保存都重新检查并重画", "For making skins: loads a folder, and checks and redraws it on every save")).
					OnClick(func() { u.loadSkinFolder(st) })
			})
		})
	})
	if desktopServices() {
		u.mySkinsSection(p, st)
	}
	u.skinGalleryDialog(p, st)
}

// skinPrompt is what the user gives an agent to have a skin made: the
// agent finds the rest in `bowel skin guide`.
func skinPrompt(exe string) string {
	return fmt.Sprintf(i18n.T("帮我给 Bowel 做一款皮肤，风格是：（写下你想要的样子）。\n先运行 %s skin guide 了解写法，不需要下载源代码。做好后用 skin render 画出浅色和深色的效果图给我看，我满意了再用 skin use 换上。",
		"Make me a skin for Bowel that looks like: (say what you want).\nRun %s skin guide first to see how; you don't need the source code. When it is ready, draw it light and dark with skin render and show me, and put it on with skin use once I'm happy with it."), shellQuote(exe))
}

// mySkinsSection is the user's own skins, those made on this computer: the
// way to have an agent make one, each of them, and the way back from the
// last one an agent or a command put on.
func (u *UI) mySkinsSection(p *pal, st *skingallery.Store) {
	g := &skinGal
	c := ui.Current()
	optWide(p, i18n.T("我的皮肤", "Your skins"), i18n.T("让 Claude Code 等 agent 按你说的样子做一款：复制提示词，写上想要的风格发给它", "Have an agent such as Claude Code make one to your taste: copy the prompt, say what you want and send it"), func() {
		ui.Column().Key("my-skins").Style(style.Gap(6), style.Grow(1)).Children(func() {
			ui.DynamicOn(func() int { return g.st.Get().rev }, func(int) {
				for _, pk := range st.Installed() {
					if pk.Mine {
						u.installedSkinRow(p, st, pk)
					}
				}
			})
			ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
				btn(p, i18n.T("复制提示词", "Copy prompt")).Key("skin-prompt").Tooltip(skinPrompt(mcpCommand())).OnClick(func() {
					c.WriteClipboard(skinPrompt(mcpCommand()))
					u.settingsToast(i18n.T("已复制提示词，发给你的 agent 即可", "Copied; send it to your agent"))
				})
				// Read again as the skin worn changes: the way back is from
				// what an agent or a command put on, while it is still on.
				ui.DynamicOn(func() string { return u.shownSettings().Skin }, func(string) {
					if u.app == nil {
						return
					}
					b, ok := u.app.skinBefore()
					if !ok {
						return
					}
					btn(p, fmt.Sprintf(i18n.T("换回「%s」", "Back to “%s”"), skinByID(b.Skin).name())).Key("skin-back").OnClick(func() {
						u.setOpt(func(s *settings.Settings) { s.Skin, s.Accent = b.Skin, b.Accent })
					})
				})
			})
		})
	})
}

// skinRowState is what an installed pack's row shows besides the pack.
type skinRowState struct {
	busy, devErr string
	confirm, on  bool
	// update is the version the gallery has newer than the pack's, "" for
	// none.
	update string
}

// galleryUpdateOf is the gallery's newer version of pack id, if any.
func galleryUpdateOf(st *skingallery.Store, idx *skingallery.Index, id string) (skingallery.Entry, bool) {
	if idx == nil {
		return skingallery.Entry{}, false
	}
	for _, up := range st.Updates(idx) {
		if up.Entry.ID == id {
			return up.Entry, true
		}
	}
	return skingallery.Entry{}, false
}

// packAccent is the theme color a, of a pack, as a color on p's paper: p's
// ink where a is missing or not a color, as in a skin.json put in the
// folder by hand, which nothing has checked.
func packAccent(p *pal, a string) style.Color {
	if a == "ink" || !settings.ValidAccent(a) {
		return p.ink
	}
	return style.Hex(accentHex(a, p.dark))
}

func (u *UI) installedSkinRow(p *pal, st *skingallery.Store, pk skingallery.Pack) {
	g := &skinGal
	state := func() skinRowState {
		s := g.st.Get()
		r := skinRowState{busy: s.busy[pk.ID], devErr: s.devErr[pk.ID], confirm: s.confirm == pk.ID, on: u.shownSettings().Skin == pk.ID}
		if e, ok := galleryUpdateOf(st, s.idx, pk.ID); ok {
			r.update = e.Version
		}
		return r
	}
	ui.Row().Key("installed-"+pk.ID).Style(style.Gap(8), style.Padding(6, 0), style.Align(style.Center), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
		ui.Box().Style(style.Width(12), style.Height(12), style.Radius(radiusPill), style.Background(packAccent(p, pk.Accent)), style.NoShrink(true))
		ui.Text(pk.Name(i18n.Lang())).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
		ui.Text("v"+pk.Version).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true))
		if pk.Dev {
			tag(p, i18n.T("开发中", "In development"), p.ink2)
		}
		ui.DynamicOn(state, func(r skinRowState) {
			if r.devErr != "" {
				ui.Text(r.devErr).Style(style.FontSize(textLabel), style.TextColor(p.signal), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).Tooltip(r.devErr)
			}
			if r.confirm && !pk.Dev {
				msg := removeText(st, pk.ID, pk.Name(i18n.Lang()), pk.Version)
				ui.Text(msg).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.MaxLines(1), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Tooltip(msg)
			} else {
				ui.Box().Style(style.Grow(1))
			}
			switch r.busy {
			case "install":
				ui.Text(i18n.T("正在更新…", "Updating…")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
				return
			case "remove":
				ui.Text(i18n.T("正在删除…", "Removing…")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
				return
			}
			if e, ok := galleryUpdateOf(st, g.st.Peek().idx, pk.ID); ok {
				if err := st.Installable(e); err != nil {
					ui.Textf(i18n.T("%s 需要 Bowel %s", "%s needs Bowel %s"), e.Version, e.MinApp).Style(style.FontSize(textLabel), style.TextColor(p.mute))
				} else {
					btn(p, fmt.Sprintf(i18n.T("更新到 %s", "Update to %s"), e.Version)).Key("update-" + pk.ID).OnClick(func() { u.installSkin(st, e, false) })
				}
			}
			switch {
			case r.on:
				ui.Text(i18n.T("使用中", "In use")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2))
			case skinUsable(pk.ID):
				id := pk.ID
				btn(p, i18n.T("使用", "Use")).Key("use-" + id).OnClick(func() { u.setOpt(func(s *settings.Settings) { skinPick(s, id) }) })
			}
			if pk.Dev {
				// The folder stays where it is: one press is enough.
				btn(p, i18n.T("停止载入", "Unload")).Key("unload-" + pk.ID).OnClick(func() { u.removeSkin(st, pk.ID) })
				return
			}
			u.removeButtons(p, st, pk.ID, "remove-"+pk.ID)
		})
	})
}

// fetchSkinIndex reads the gallery's index; the dialog stops waiting for
// it after skinFetchFor (skinGalleryDialog).
func (u *UI) fetchSkinIndex(st *skingallery.Store) {
	g := &skinGal
	var gen int
	g.update(func(s *skinGalleryState) {
		s.loading, s.err = true, ""
		s.loadGen++
		gen = s.loadGen
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), skinFetchFor)
		defer cancel()
		idx, err := st.Fetch(ctx)
		galleryUpdate(u, func() {
			g.update(func(s *skinGalleryState) {
				if gen != s.loadGen {
					return // a newer fetch answers
				}
				s.loading = false
				if err != nil {
					s.err = skinErrText(err)
					return
				}
				s.idx = idx
			})
		})
	}()
}

// installSkin downloads e; use puts it on once it is here.
func (u *UI) installSkin(st *skingallery.Store, e skingallery.Entry, use bool) {
	g := &skinGal
	if g.st.Peek().busy[e.ID] != "" {
		return
	}
	g.update(func(s *skinGalleryState) {
		if s.busy == nil {
			s.busy = map[string]string{}
		}
		s.busy[e.ID] = "install"
	})
	go func() {
		err := st.Install(context.Background(), e)
		galleryUpdate(u, func() {
			g.update(func(s *skinGalleryState) {
				delete(s.busy, e.ID)
				s.rev++
			})
			name := e.Name(i18n.Lang())
			if err != nil {
				u.galleryToast(fmt.Sprintf(i18n.T("没能下载「%s」：%s", "Couldn't download “%s”: %s"), name, skinErrText(err)))
				return
			}
			u.galleryToast(fmt.Sprintf(i18n.T("已下载「%s」%s", "Downloaded “%s” %s"), name, e.Version))
			if use && skinUsable(e.ID) {
				u.setOpt(func(s *settings.Settings) { skinPick(s, e.ID) })
			}
		})
	}()
}

func (u *UI) removeSkin(st *skingallery.Store, id string) {
	g := &skinGal
	if g.st.Peek().busy[id] != "" {
		return
	}
	g.update(func(s *skinGalleryState) {
		if s.busy == nil {
			s.busy = map[string]string{}
		}
		s.busy[id] = "remove"
	})
	inUse := u.shownSettings().Skin == id
	name := id
	for _, pk := range st.Installed() {
		if pk.ID == id {
			name = pk.Name(i18n.Lang())
		}
	}
	go func() {
		err := st.Remove(id)
		galleryUpdate(u, func() {
			g.update(func(s *skinGalleryState) {
				delete(s.busy, id)
				delete(s.devErr, id)
				s.rev++
			})
			if err != nil {
				u.galleryToast(skinErrText(err))
				return
			}
			u.galleryToast(fmt.Sprintf(i18n.T("已删除「%s」", "Removed “%s”"), name))
			// The skin in use is gone: back to paper, as when it fails to load.
			if inUse && !st.Has(id) {
				u.setOpt(func(s *settings.Settings) { skinPick(s, skingallery.Fallback) })
			}
		})
	}()
}

func (u *UI) loadSkinFolder(st *skingallery.Store) {
	g := &skinGal
	go func() {
		dir, err := pickSkinFolder()
		if err != nil || dir == "" {
			if err != nil {
				galleryUpdate(u, func() { u.galleryToast(err.Error()) })
			}
			return
		}
		if !desktopServices() {
			// A phone hands over a copy of the folder, which no save
			// reaches: the skin is kept, or it would be gone at the next
			// start.
			pk, err := st.Save(dir)
			galleryUpdate(u, func() {
				if err != nil {
					u.galleryToast(fmt.Sprintf(i18n.T("这个文件夹里的皮肤没通过检查：%s", "The skin in this folder doesn't pass the checks: %s"), skinErrText(err)))
					return
				}
				g.update(func(s *skinGalleryState) { s.rev++ })
				u.galleryToast(fmt.Sprintf(i18n.T("已添加「%s」", "Added “%s”"), pk.Name(i18n.Lang())))
			})
			return
		}
		id, err := st.LoadDir(dir, func(id string, err error) {
			galleryUpdate(u, func() {
				g.update(func(s *skinGalleryState) {
					if s.devErr == nil {
						s.devErr = map[string]string{}
					}
					if err != nil {
						s.devErr[id] = firstLine(err.Error())
					} else {
						delete(s.devErr, id)
					}
					s.rev++
				})
			})
		})
		galleryUpdate(u, func() {
			if err != nil {
				u.galleryToast(fmt.Sprintf(i18n.T("这个文件夹里的皮肤没通过检查：%s", "The skin in this folder doesn't pass the checks: %s"), skinErrText(err)))
				return
			}
			g.update(func(s *skinGalleryState) { s.rev++ })
			u.galleryToast(fmt.Sprintf(i18n.T("已载入「%s」，保存后会自动重画", "Loaded “%s”; it redraws whenever you save"), id))
		})
	}()
}

// skinErrText says err to people: the first finding of a pack that failed
// its checks, or what went wrong.
func skinErrText(err error) string {
	var fs skingallery.Findings
	switch {
	case errors.Is(err, skingallery.ErrSignature):
		return i18n.T("皮肤库的签名不对，可能被篡改，没有使用", "The gallery's signature doesn't match; it may have been tampered with, and was not used")
	case errors.Is(err, skingallery.ErrHash):
		return i18n.T("下载的文件和皮肤库登记的不一致", "The download doesn't match what the gallery lists")
	case errors.Is(err, skingallery.ErrBuiltin):
		return i18n.T("内置的皮肤不能删除", "A built-in skin can't be removed")
	case errors.Is(err, skingallery.ErrTaken):
		return i18n.T("已经有一款 id 相同的内置或下载的皮肤，换一个 id", "A built-in or downloaded skin has the same id; pick another")
	case errors.Is(err, skingallery.ErrMine):
		return i18n.T("你自己的皮肤里有一款 id 相同，先删除它再下载", "One of your own skins has the same id; remove it first")
	case errors.As(err, &fs) && len(fs) > 0:
		if len(fs) == 1 {
			return fs[0].String()
		}
		return fmt.Sprintf(i18n.T("%s（还有 %d 处）", "%s (and %d more)"), fs[0].String(), len(fs)-1)
	}
	return firstLine(err.Error())
}

// galleryView is what the gallery's dialog shows, as a whole: made anew
// as it changes.
type galleryView struct {
	loading    bool
	err, focus string
	idx        *skingallery.Index
	// alone: the skin a link opened it on, alone (skinLinkFocus).
	alone bool
}

// skinGalleryDialog is the gallery: every pack of the index, with its
// preview and what can be done with it here.
func (u *UI) skinGalleryDialog(p *pal, st *skingallery.Store) {
	c := ui.Current()
	g := &skinGal
	// A fetch is bounded by skinFetchFor; an answer that never came back
	// must not keep the dialog waiting, nor hide 刷新.
	ui.Watch(func() int {
		if s := g.st.Get(); s.loading {
			return s.loadGen
		}
		return 0
	}, func(gen, _ int) {
		if gen == 0 {
			return
		}
		c.After(skinFetchFor+5*time.Second, func() {
			g.update(func(s *skinGalleryState) {
				if !s.loading || s.loadGen != gen {
					return
				}
				s.loading, s.err = false, i18n.T("皮肤库没有回应，点「刷新」再试", "The gallery didn't answer; press Refresh to try again")
				s.loadGen++ // a late answer is not shown over it
			})
		})
	})
	ui.Watch(g.open.Get, func(open, _ bool) {
		if !open {
			g.update(func(s *skinGalleryState) { s.focus = "" })
		}
	})
	ui.Dialog(g.open, func(panel ui.Element) {
		// Wider than a dialog's usual 560, and so sized here, its content
		// within the window less the backdrop's 24 and the panel's 21 a
		// side: else it spills out of the panel (#501).
		win := ui.Current().Size().Get
		panel.Key("skin-gallery-dialog").Style(style.MaxWidth(func() float32 { return win().Width - 48 }))
		ui.Column().Style(style.Gap(10), style.Width(func() float32 { return min(dialogW(660)(), win().Width-90) }),
			style.MaxHeight(func() float32 { return win().Height - 90 })).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				dialogTitle(p, i18n.T("皮肤库", "Skin gallery"))
				ui.Box().Style(style.Grow(1))
				ui.Show(func() bool { return !g.st.Get().loading }, func() {
					btn(p, i18n.T("刷新", "Refresh")).Key("gallery-refresh").OnClick(func() { u.fetchSkinIndex(st) })
				})
			})
			ui.Text(i18n.T("来自 bowel.dev/skins 的皮肤，都只是数据，不运行代码。下载前会核对皮肤库的签名和每个文件的哈希。", "Skins from bowel.dev/skins: data only, no code runs. The gallery's signature and each file's hash are checked before a download is used.")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			ui.DynamicOn(func() galleryView {
				s := g.st.Get()
				return galleryView{loading: s.loading, err: s.err, focus: s.focus, idx: s.idx,
					alone: s.focus != "" && (s.idx != nil || !skingallery.ValidID(s.focus))}
			}, func(v galleryView) {
				switch {
				case v.loading:
					ui.Text(i18n.T("正在读取皮肤库…", "Reading the gallery…")).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Padding(20, 0))
				case v.err != "":
					ui.Textf(i18n.T("读不到皮肤库：%s", "Couldn't read the gallery: %s"), v.err).Style(style.FontSize(textBody), style.TextColor(p.signal), style.Padding(20, 0))
				case v.alone:
					u.skinLinkFocus(p, st, v.idx, v.focus) // ui_skin_link.go
				case v.idx != nil && len(v.idx.Packs) == 0:
					ui.Text(i18n.T("皮肤库里还没有皮肤。", "The gallery has no skins yet.")).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Padding(20, 0))
				case v.idx != nil:
					ui.ScrollView().Key("skin-gallery-list").Style(style.MaxHeight(470), style.Shrink(1), style.MinHeight(0)).Children(func() {
						ui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Start)).Children(func() {
							for _, e := range v.idx.Packs {
								u.galleryCard(p, st, e, v.focus)
							}
						})
					})
				}
			})
			dialogFoot(func() {
				button(p, i18n.T("关闭", "Close"), ctlPlain, ctlM).Key("gallery-close").OnClick(func() { g.open.Set(false) })
			})
		})
	})
}

// previewOf is the preview to show of e, by the appearance in use, loading
// it the first time: followed, nil until it is here, or when there is none.
func (u *UI) previewOf(st *skingallery.Store, e skingallery.Entry, dark bool) func() ui.ImageSource {
	g := &skinGal
	url := st.Preview(e, e.Cover(dark))
	if url == "" {
		return func() ui.ImageSource { return nil }
	}
	if g.asked == nil {
		g.asked = map[string]bool{}
	}
	if !g.asked[url] {
		g.asked[url] = true
		go func() {
			b, err := st.PreviewBytes(context.Background(), url)
			var img ui.ImageSource
			if err == nil {
				img, err = ui.DecodeImage(b)
			}
			if err != nil {
				return // the card keeps its swatch
			}
			galleryUpdate(u, func() {
				g.update(func(s *skinGalleryState) {
					if s.previews == nil {
						s.previews = map[string]ui.ImageSource{}
					}
					s.previews[url] = img
				})
			})
		}()
	}
	return func() ui.ImageSource { return g.st.Get().previews[url] }
}

// cardState is what a gallery card's buttons show.
type cardState struct {
	busy             string
	has, dev, mine   bool
	on               bool
	version, confirm string
}

// galleryCard is pack e of the index: its preview, name and note, and what
// can be done with it here; focus is the skin a link opened the gallery
// on, whose card skinLinkFocus gives the buttons.
func (u *UI) galleryCard(p *pal, st *skingallery.Store, e skingallery.Entry, focus string) {
	g := &skinGal
	lang := i18n.Lang()
	ui.Column().Key("gallery-"+e.ID).Style(style.Width(200), style.Gap(6), style.Padding(6), style.Radius(p.r(radiusCard)), style.BorderWidth(1), style.BorderColor(p.hair)).Children(func() {
		img := u.previewOf(st, e, p.dark)
		ui.Box().Style(style.Height(118), style.Radius(p.r(ctlR)), style.Overflow(style.Clip), style.Background(packAccent(p, e.Accent).Alpha(.18)), style.BorderWidth(1), style.BorderColor(p.hair2)).Children(func() {
			ui.Show(func() bool { return img() != nil }, func() {
				ui.Image(img).Fit(ui.Cover).Style(style.Width(186), style.Height(118))
			}, func() {
				ui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
					ui.Box().Style(style.Width(36), style.Height(9), style.Radius(radiusTag), style.Background(packAccent(p, e.Accent)))
					ui.Text(e.Name(lang)).Style(style.FontSize(textSection), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true))
				})
			})
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(e.Name(lang)).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			ui.Text("v"+e.Version).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true))
			if e.Dark && !e.Light {
				ui.Text(i18n.T("深色", "Dark")).Style(style.FontSize(textLabel), style.TextColor(p.mute))
			}
		})
		if n := e.Note(lang); n != "" {
			ui.Text(n).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.MaxLines(2), style.Ellipsis("…")).Tooltip(n)
		}
		if len(e.Tags) > 0 {
			ui.Text(strings.Join(e.Tags, " · ")).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.MaxLines(1))
		}
		ui.DynamicOn(func() cardState {
			s := g.st.Get()
			pk, has := g.installedPacks(st)[e.ID]
			return cardState{busy: s.busy[e.ID], has: has, dev: pk.Dev, mine: pk.Mine, version: pk.Version, confirm: s.confirm, on: u.shownSettings().Skin == e.ID}
		}, func(k cardState) {
			if k.has && !k.dev && k.confirm == e.ID {
				ui.Text(removeText(st, e.ID, e.Name(lang), k.version)).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.MaxLines(3))
			}
			if focus == e.ID {
				return // skinLinkFocus has its buttons
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Margin(2, 0, 0, 0)).Children(func() {
				switch {
				case k.busy == "install":
					ui.Text(i18n.T("正在下载…", "Downloading…")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
					return
				case k.busy == "remove":
					ui.Text(i18n.T("正在删除…", "Removing…")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
					return
				case st.IsBuiltin(e.ID) && !k.has && !st.BuiltinUpdate(e):
					ui.Text(i18n.T("内置", "Built in")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
					return
				}
				switch {
				case k.mine:
					// Kept in Settings, under its own heading.
					ui.Text(i18n.T("我的皮肤", "Your skins")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
					return
				case k.has && skingallery.Compare(e.Version, k.version) <= 0:
					ui.Text(i18n.T("已下载", "Downloaded")).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2))
				case st.Installable(e) != nil:
					ui.Textf(i18n.T("需要 Bowel %s", "Needs Bowel %s"), e.MinApp).Style(style.FontSize(textMeta), style.TextColor(p.mute)).
						Tooltip(i18n.T("这款皮肤要更新版本的 Bowel 才能正确显示", "This skin needs a newer Bowel to draw right"))
				case k.has:
					btn(p, fmt.Sprintf(i18n.T("更新到 %s", "Update to %s"), e.Version)).Key("gallery-update-" + e.ID).OnClick(func() { u.installSkin(st, e, false) })
				default:
					btn(p, i18n.T("下载", "Download")).Key("gallery-get-" + e.ID).OnClick(func() { u.installSkin(st, e, false) })
				}
				ui.Box().Style(style.Grow(1))
				if k.has && !k.dev {
					if k.on {
						ui.Text(i18n.T("使用中", "In use")).Style(style.FontSize(textLabel), style.TextColor(p.mute))
					}
					u.removeButtons(p, st, e.ID, "gallery-remove-"+e.ID)
				}
			})
		})
	})
}
