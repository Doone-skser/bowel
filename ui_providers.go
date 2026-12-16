package main

// Provider: where nodes come from. The add bar on top takes whatever is
// pasted (a subscription URL, node links, Clash YAML) and says at its end
// what it will become. Under it, the sources in a list on the left, each
// with how long it has left and how many of its nodes answer, and the one
// chosen on the right: its name and quota, its actions (删除, 更新, 测速,
// 分享, 启用) and its nodes in a table to filter, sort, group and tick.
//
// Design: prototype/groups.html (#providers).

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/geo"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/qr"
	"github.com/oboo/moho/internal/routes"
)

type providersUI struct {
	input *ui.Signal[string] // the add bar's text
	// field is the add bar's text area while it shows; focus asks the next
	// one made to take the focus (provFill).
	field ui.Element
	focus bool

	open       *ui.Signal[string]  // the provider shown on the right; the first listed when "" or gone
	offer      *ui.Signal[string]  // the provider just added whose config brings a routing: it is asked about once
	sideW      *ui.Signal[float32] // the desktop list's width, kept between runs
	widthDir   string              // where that local preference is saved
	widthSaved bool                // whether widthDir supplied sideW

	renaming *ui.Signal[string] // the provider being renamed
	detail   ui.Element         // the source shown, for a remote to go into
	newName  *ui.Signal[string]

	// The node table: what it shows of the chosen provider.
	q       *ui.Signal[string]          // keywords, comma separated: a node matching any shows
	states  *ui.Signal[map[string]bool] // the states shown; none means all
	regions *ui.Signal[map[string]bool] // the countries shown (their codes, "" unknown); none means all
	stOpen  *ui.Signal[bool]            // the states' options are open
	regOpen *ui.Signal[bool]            // the regions'
	sortCol *ui.Signal[string]          // the column the rows are sorted by, "" their source's order
	sortDir *ui.Signal[int]             // 1 up, -1 down
	group   *ui.Signal[string]          // "", "place", "proto" or "ms"
	// The phone's nodes as they were last shown, what they were sorted and
	// filtered by, and whether a finger is on them: while it is, a sort by
	// delay keeps their order as the tests come in (holdOrder).
	held    []provNode
	heldSig string
	hold    *ui.Signal[bool]
	shut    *ui.Signal[map[string]bool] // the groups folded, by group and key
	tid     *ui.Signal[string]          // the route whose main target the delays are of; "" the default
	gauge   *ui.Signal[bool]            // the quota's details are open

	delOpen *ui.Signal[bool] // 删除 asks, in a dialog, what it takes with it
	delID   string           // of which provider

	useOpen *ui.Signal[bool] // 使用其提供配置 asks, in a dialog, to pause the rules
	useID   string           // of which provider

	// The camera's dialog: scanning for a code to add.
	camOpen  *ui.Signal[bool]
	cam      *qr.Camera // open while the dialog shows
	camGen   int        // which opening the camera's goroutine serves
	camFrame *ui.Signal[*ui.Bitmap]
	camErr   *ui.Signal[string]
	// A phone's own camera (phoneCamera), while the dialog shows: its
	// picture, and what stops it.
	camView, camStop func()

	// The share dialog: a provider's code, its link, copy and save, made
	// before it opens (provShareOpen).
	shareOpen *ui.Signal[bool]
	shareID   string
	shareText string
	shareCode *image.Gray
	shareBmp  *ui.Bitmap
	shareErr  string

	// The dialog that changes a subscription's link
	// (ui_providers_source.go): which one, the link as edited, why the
	// last one wouldn't do, and whether one is being checked.
	srcOpen *ui.Signal[bool]
	srcID   string
	srcText *ui.Signal[string]
	srcErr  *ui.Signal[string]
	srcBusy *ui.Signal[bool]

	// The composite node dialog (ui_composite.go).
	chain chainForm

	// detect tells what pasted text is; nil uses the app's (or the
	// provider package's, without an app).
	detect func(string) (string, error)
	// share gives what shares a provider; nil uses the app's.
	share func(id string) (string, error)
	// setSource changes a subscription's link; nil uses the app's.
	setSource func(id, src string) error
}

const (
	provSideMinW = 200
	provSideMaxW = 480
)

func provSideDefaultW(p *pal) float32 {
	if flat(p) {
		return sideListW + 2*padGutter
	}
	return sideListW
}

// provSideWidthFile is the desktop list's width, a local window preference.
const provSideWidthFile = "provider-side-width"

// loadProvSideWidth reads the list's saved width, or its default.
func loadProvSideWidth(dataDir string) (float32, bool) {
	w := float32(sideListW)
	if dataDir == "" {
		return w, false
	}
	b, err := os.ReadFile(filepath.Join(dataDir, provSideWidthFile))
	if err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 32); err == nil && v > 0 {
			return max(provSideMinW, min(provSideMaxW, float32(v))), true
		}
	}
	return w, false
}

// saveProvSideWidth keeps the list's width for the next run.
func saveProvSideWidth(dataDir string, w float32) {
	if dataDir == "" {
		return
	}
	path := filepath.Join(dataDir, provSideWidthFile)
	text := strconv.FormatFloat(float64(w), 'f', 2, 32)
	if os.WriteFile(path+".tmp", []byte(text), 0o600) == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

func newProvidersUI(a *App) providersUI {
	var dataDir string
	if a != nil {
		dataDir = a.dataDir
	}
	sets := func() *ui.Signal[map[string]bool] {
		return ui.NewSignalFunc(map[string]bool(nil), func(a, b map[string]bool) bool { return reflect.DeepEqual(a, b) })
	}
	sideW, widthSaved := loadProvSideWidth(dataDir)
	return providersUI{
		input:      ui.NewSignal(""),
		open:       ui.NewSignal(""),
		offer:      ui.NewSignal(""),
		sideW:      ui.NewSignal(sideW),
		widthDir:   dataDir,
		widthSaved: widthSaved,
		renaming:   ui.NewSignal(""),
		newName:    ui.NewSignal(""),
		q:          ui.NewSignal(""),
		states:     sets(),
		regions:    sets(),
		stOpen:     ui.NewSignal(false),
		regOpen:    ui.NewSignal(false),
		sortCol:    ui.NewSignal(""),
		sortDir:    ui.NewSignal(0),
		group:      ui.NewSignal(""),
		hold:       ui.NewSignal(false),
		shut:       sets(),
		tid:        ui.NewSignal(""),
		gauge:      ui.NewSignal(false),
		delOpen:    ui.NewSignal(false),
		srcOpen:    ui.NewSignal(false),
		srcText:    ui.NewSignal(""),
		srcErr:     ui.NewSignal(""),
		srcBusy:    ui.NewSignal(false),
		useOpen:    ui.NewSignal(false),
		camOpen:    ui.NewSignal(false),
		camFrame:   ui.NewSignal[*ui.Bitmap](nil),
		camErr:     ui.NewSignal(""),
		shareOpen:  ui.NewSignal(false),
		chain:      newChainForm(),
	}
}

// provFill puts s in the add bar and gives it the focus: now, if it shows,
// or as it is made.
func (u *UI) provFill(s string) {
	pr := &u.prov
	pr.input.Set(s)
	if !pr.field.Valid() {
		pr.focus = true
		return
	}
	if focusUnasked() {
		pr.field.Focus()
	}
}

// provDetect tells what the add bar's text will be added as.
func (u *UI) provDetect(s string) (string, error) {
	switch {
	case u.prov.detect != nil:
		return u.prov.detect(s)
	case u.app != nil:
		return u.app.detectProvider(s)
	}
	k, err := provider.Detect(s)
	return string(k), err
}

// provKindWord is a provider kind in the interface's language.
func provKindWord(kind string) string {
	switch kind {
	case "subscription":
		return i18n.T("订阅", "Subscription")
	case "link":
		return i18n.T("节点链接", "Node links")
	case "file":
		return i18n.T("本地文件", "Local file")
	case "composite":
		return i18n.T("复合节点", "Composite node")
	}
	return ""
}

// provRowMotion is how a source comes into the list and leaves it: it
// opens to its height, and closes.
func provRowMotion() style.Attr {
	return style.Of(ui.Animate(&ui.Transition{Animation: motion, Size: true}),
		style.Enter(style.Collapse(true)), style.Exit(style.Collapse(true)))
}

// provDialogs are the providers' dialogs: scanning, sharing, a
// subscription's link, a chain, deleting, using a config's routing.
func (u *UI) provDialogs(p *pal) {
	u.provCameraDialog(p)
	u.provShareDialog(p)
	u.provSourceDialog(p)
	u.provChainDialog(p)
	u.provDeleteDialog(p)
	u.provUseDialog(p)
}

// provNarrowW is the least width of a source's detail, beside the
// navigation rail: its table's columns and the filters over them.
const provNarrowW = 600

// provTight is whether a tablet's detail is too narrow for all the table's
// columns, and for the source's buttons beside its name.
func (u *UI) provTight() bool {
	sz := ui.Current().Size().Get()
	w := sz.Width - railRoom()
	if !sideStrip() {
		w -= u.prov.sideW.Get() + 2*padGutter
	}
	return tabletAt(sz.Width, sz.Height) && w < 720
}

func (u *UI) providersPage(p *pal) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Show(func() bool { return u.onPage("providers") }, u.provPaste)
		// On a phone, one column: the list, the details a page pushed
		// (ui_phone_providers.go).
		ui.Show(onPhone, func() { u.provPhoneList(p) }, func() { u.provDesk(p) })
	})
	// On a phone a source's page pushed over this one would cover them:
	// that page has them then (provPhoneDetail).
	ui.Show(func() bool { return !onPhone() || !u.phoneRouter().CanGoBack() }, func() { u.provDialogs(p) })
}

// provDesk is the page at a desktop's width: the add bar, and under it the
// list and the source chosen, or, with none, what can be added.
func (u *UI) provDesk(p *pal) {
	pr := &u.prov
	empty := func() bool { return len(u.snap.Get().Providers) == 0 }
	// Nothing to list: the add bar is the page.
	ui.Watch(empty, func(v, _ bool) {
		if v {
			u.provFill(pr.input.Peek())
		}
	})
	// The one shown is the one chosen, or the first listed: chosen, so
	// that its filters start empty.
	ui.Watch(func() string { return u.provCur().ID }, func(id, _ string) {
		if id != "" && id != pr.open.Peek() {
			u.provSelect(id)
		}
	})
	var saveWidth func()
	defaultW := provSideDefaultW(p)
	if !pr.widthSaved {
		ui.Current().Post(func() { pr.sideW.Set(defaultW) })
	}
	ui.Watch(pr.sideW.Get, func(_, _ float32) {
		if pr.widthDir == "" {
			return
		}
		if saveWidth != nil {
			saveWidth()
		}
		saveWidth = ui.Current().After(300*time.Millisecond, func() {
			saveProvSideWidth(pr.widthDir, pr.sideW.Peek())
		})
	})
	ui.OnCleanup(func() {
		if saveWidth != nil {
			saveWidth()
		}
	})
	pageFrame(ui.Column().Key("providers-page"), p).Children(func() {
		u.provAddBar(p)
		ui.Show(empty, func() {
			ui.ScrollView().Style(style.Grow(1), style.Padding(0, paneX, 18, paneX)).Children(func() { u.provEmpty(p) })
		}, func() {
			cur := ui.NewMemoFunc(u.provCur, func(a, b ProviderView) bool { return reflect.DeepEqual(a, b) })
			ui.DynamicOn(func() [2]bool { return [2]bool{sideStrip(), u.provTight()} }, func(l [2]bool) {
				over := l[0]
				if over {
					pagePanes(true).Children(func() {
						u.provSide(p, true, false)
						pr.detail = ui.Column().Style(style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() { u.provDetail(p, cur) })
					})
					return
				}
				ui.Split(pr.sideW, func() { u.provSide(p, false, true) }, func() { u.provBeside(p, cur) }).
					Reset(defaultW).Gap(0).Limits(ui.SplitLimits{FirstMin: provSideMinW, FirstMax: provSideMaxW, SecondMin: 360}).
					Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Align(style.Stretch))
			})
		})
	})
}

// provBeside is the source chosen, beside the list.
func (u *UI) provBeside(p *pal, cur *ui.Memo[ProviderView]) {
	pr := &u.prov
	// Beside the navigation rail, in a window as narrow as a phone
	// on its side, the source's columns would run into each other:
	// it keeps a table's width and scrolls sideways instead.
	ui.Show(func() bool { return railShown() && ui.Current().Size().Get().Width < 1100 }, func() {
		sc := remoteRegion(ui.ScrollView(), ui.FocusRegion{Flow: true}).Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.Basis(0), style.MinWidth(0)).Key("main-x")
		pr.detail = sc
		room := sc.Size()
		sc.Children(func() {
			// As wide as the room there is, when that is wide enough.
			ui.Column().Style(style.Width(func() float32 { return max(provNarrowW, room.Get().Width) }), style.Height(style.Fill)).Children(func() {
				u.provDetail(p, cur)
			})
		})
	}, func() {
		d := remoteRegion(ui.Column(), ui.FocusRegion{Flow: true}).Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			u.provDetail(p, cur)
		})
		pr.detail = d
	})
}

// provPaste is ⌘V anywhere on the page, outside a text field: into the add
// bar, or, for a picture, a QR code copied or screenshotted.
func (u *UI) provPaste() {
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyV, func() {
		if c.FocusTakesText() {
			return
		}
		if s := strings.TrimSpace(c.Clipboard().Text()); s != "" {
			u.provFill(s)
		} else if u.app != nil {
			u.provQR(func(context.Context) (string, error) {
				s, ok, err := u.app.qrClipboard()
				if !ok && err == nil {
					return "", nil
				}
				return s, err
			})
		}
	})
}

// ---- Add bar ----

// provAddBar is the field, what to add from (a code, a composite node, a
// file), 添加, and 全部更新 for the subscriptions.
func (u *UI) provAddBar(p *pal) {
	// 扫码 in front of the field, 选择文件 at its end, 添加, and past a
	// line 创建复合节点…; 全部更新 heads the list.
	h := barCtl(p)
	pageBar(p, "providers-bar", func() {
		u.provScanIcon(p, h)
		box := ui.Box().Key("field").Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		box.Children(func() {
			in := u.provField(p, u.provAdd)
			in.Lines(1, 5)
			// A placeholder breaks onto a line the field doesn't grow for:
			// where the long one would (a tablet upright), the short one.
			size := box.Size()
			in.Placeholder(func() string {
				if w := size.Get().Width; w > 0 && w < 360 {
					return i18n.T("粘贴订阅或节点链接", "Paste a link")
				}
				return provFieldHint()
			})
			// One line of it is as tall as the buttons beside it.
			pad := (h - 20) / 2
			fieldState(in.Style(style.Width(style.Fill), style.MinHeight(h), style.Padding(pad, 42, pad, 12), style.Radius(p.r(ctlR)), controlEdge(p), style.FontSize(ctlWordSize())).FocusRing(false), p)
			if flat(p) { // a pill, as the buttons beside it; more lines make it taller
				in.Style(style.Background(cardGround(p)), style.Radius(p.r(padPill/2)), style.Padding(pad-.5, 44, pad-.5, space4-2))
			}
			u.provHint(p, h)
			u.provFileIcon(p, u.toast).Style(style.Position(style.Absolute), style.Top((h-28)/2), style.Right(6))
		})
		u.provAddBtn(p, h, nil, func() { u.provAdd(u.prov.input.Peek()) })
		ui.Show(tvMode, func() { u.tvSendBtn(p) }) // a TV's, once it has providers (ui_tv.go)
		if !flat(p) {
			ui.Box().Style(style.Width(1), style.Height(h-16), style.Margin(8, 0), style.Background(p.hair))
		}
		u.provChainBtn(p, h)
	})
}

// provUpdateAll is 全部更新, at the top of the list, while there are
// subscriptions to update; icon is only its glyph, in the strip.
func (u *UI) provUpdateAll(p *pal, icon bool) {
	type state struct {
		subs int
		busy bool
	}
	ui.DynamicOn(func() state {
		subs := 0
		for _, pv := range u.snap.Get().Providers {
			if pv.Kind == "subscription" && pv.Enabled {
				subs++
			}
		}
		return state{subs, u.pending("providers")}
	}, func(st state) {
		if st.subs == 0 {
			return
		}
		label := i18n.T("全部更新", "Update all")
		if st.busy {
			label = i18n.T("正在更新…", "Updating…")
		}
		b := ui.ButtonBase().Label(i18n.T("全部更新", "Update all")).Tooltip(fmt.Sprintf(i18n.T("更新全部 %d 个订阅", "Update all %d subscriptions"), st.subs))
		col := ctlFrame(b, p, ctlQuiet, ctlS)
		if icon { // at the end of the strip, for a thumb
			b.Style(style.Width(ctlTouch), style.Height(ctlTouch), style.Margin(0, space2))
		}
		b.Key("update-all").Style(style.Padding(0, 8), style.NoShrink(true)).OnClick(func() {
			if u.app != nil && !u.pending("providers") {
				u.do(func() error { return u.app.updateAll(bg()) })
			}
		}).Children(func() {
			if icon {
				ic := ui.Icon(refreshIcon).Style(style.Width(18), style.Height(18), style.NoShrink(true), style.TextColor(col))
				if st.busy {
					ic.Style(style.Opacity(.4))
				}
				return
			}
			ui.Icon(refreshIcon).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(col))
			shimmer(ctlWord(p, label, col, 500).Style(ctlQuietWord(p)), st.busy, p)
		})
	})
}

// provHint says, at the end of the add bar's first line, what its text
// will be added as, or why it can't: over a fade, so it takes no line of
// its own.
func (u *UI) provHint(p *pal, h float32) {
	ui.DynamicOn(func() string { return strings.TrimSpace(u.prov.input.Get()) }, func(text string) {
		if text == "" {
			return // the placeholder says what goes in
		}
		ground := p.card // the field's
		if flat(p) {
			ground = p.paper.Mix(p.ink, focusWash)
		}
		kind, err := u.provDetect(text)
		ui.Row().Key("hint").Style(style.Position(style.Absolute), style.Top(1), style.Right(1), style.Height(h-4), style.Padding(0, 12, 0, 44), style.Gap(5), style.Align(style.Center), style.MaxWidth(style.Percent(70)),
			ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{{Color: ground.Alpha(0), At: 0}, {Color: ground, At: .2}, {Color: ground, At: 1}}}), style.Radius(0, p.r(ctlR), 0, 0)).IgnoreInput(true).
			Children(func() {
				if err != nil {
					ui.Text(err.Error()).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.warn), style.SingleLine(true), style.Shrink(1))
					return
				}
				ui.Text(provKindWord(kind)).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true), style.NoShrink(true))
				ui.Text("· "+provHintDetail(kind, provider.Unwrap(text))).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.Shrink(1))
			})
	})
}

// provHintDetail is provDetectDetail, short enough for the end of a line.
func provHintDetail(kind, text string) string {
	switch kind {
	case "subscription":
		return fmt.Sprintf(i18n.T("%s，回车添加", "%s, Enter to add"), provHost(text))
	case "link":
		return provDetectDetail(kind, text) + i18n.T("，回车添加", ", Enter to add")
	case "file":
		return i18n.T("Clash 配置，回车添加", "Clash config, Enter to add")
	}
	return ""
}

// provHost is the host of a URL.
func provHost(s string) string {
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	s, _, _ = strings.Cut(s, "/")
	return s
}

// provFieldHint is the add bar's placeholder: what goes in.
func provFieldHint() string {
	return i18n.T("粘贴订阅链接、节点链接或 Clash 配置", "Paste a subscription link, node links or a Clash config")
}

// provField is the text area that takes what is pasted, for the add bar
// and the first run to dress. Enter submits it to add.
func (u *UI) provField(p *pal, add func(string)) *ui.TextAreaElement {
	pr := &u.prov
	in := ui.TextAreaBase(pr.input).
		Placeholder(provFieldHint()).
		OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 {
				add(k.Text())
				return true
			}
			return false // Shift+Enter breaks the line
		})
	in.Key("add").Label(i18n.T("添加提供商", "Add provider")).Ref(&pr.field)
	if pr.focus {
		pr.focus = false
		if focusUnasked() {
			in.AutoFocus()
		}
	}
	return in
}

// provFileBtn is 选择文件…; fail hears what went wrong.
func (u *UI) provFileBtn(p *pal, fail func(string)) ui.Element {
	return button(p, i18n.T("选择文件…", "Choose file…"), ctlPlain, ctlM).OnClick(func() { u.provPickFile(fail) })
}

// provFileIcon is 选择文件… as an icon at the end of the add bar's field.
func (u *UI) provFileIcon(p *pal, fail func(string)) ui.Element {
	b := ui.ButtonBase().Key("file").Group().Style(style.Width(28), style.Height(28), style.Justify(style.Center), style.Align(style.Center), style.Radius(p.r(ctlR))).
		Label(i18n.T("选择文件…", "Choose file…")).Tooltip(i18n.T("上传 Clash 配置或节点文件", "Upload a Clash config or a file of nodes"))
	return b.OnClick(func() { u.provPickFile(fail) }).Children(func() {
		ui.Icon(uploadIcon).Style(style.Width(16), style.Height(16), style.TextColor(p.mute))
	})
}

// provPickFile asks for a file and adds it; fail hears what went wrong.
func (u *UI) provPickFile(fail func(string)) {
	if u.app == nil || u.pending("add") {
		return
	}
	go func() {
		pv, err := u.app.addProviderFile(bg())
		switch {
		case err != nil:
			fail(err.Error())
		case pv != nil && u.win != nil:
			added := *pv
			u.win.Update(func() { u.provAdded(added) })
		}
	}()
}

// provAddBtn is 添加, h tall, which shimmers while it adds; with nothing
// to add it can't be pressed.
func (u *UI) provAddBtn(p *pal, h float32, ref *ui.Element, click func()) {
	const (
		ready = iota
		adding
		empty
	)
	ui.DynamicOn(func() int {
		switch {
		case u.pending("add"):
			return adding
		case strings.TrimSpace(u.prov.input.Get()) == "":
			return empty
		}
		return ready
	}, func(st int) {
		label := i18n.T("添加", "Add")
		if st == adding {
			label = i18n.T("添加中…", "Adding…")
		}
		b := ui.ButtonBase().Key("add-btn").Label(i18n.T("添加", "Add")).Style(style.MinWidth(84))
		if ref != nil {
			b.Ref(ref)
		}
		fg := ctlFrame(b, p, ctlPrimary, h)
		switch {
		case st == adding:
			// Busy: the toolkit's dimming would fade the shimmer that says so.
			b.Disabled(true).DimDisabled(false).Busy(true)
		case st == empty && p.console:
			// A dim block of a red theme color reads as an error: an outline.
			b.AccessDisabled(true).Style(style.Background(style.Transparent), style.BorderColor(p.hair))
			fg = fixedColor(p.mute)
		case st == empty:
			fg = ctlOff(b, p)
			onGround(b, p)
		}
		if flat(p) { // a pill, as the field beside it
			b.Style(style.Height(padPill), style.Radius(p.r(padPill/2)))
		}
		b.OnClick(click).Children(func() {
			shimmer(ctlWord(p, label, fg, 600), st == adding, p).Style(style.TextColor(fg))
		})
	})
}

// provDetectLine says what the add bar's text will be added as, on a line
// of its own: the first run's field, which has the room.
func (u *UI) provDetectLine(p *pal) {
	ui.Row().Style(style.Gap(6), style.Align(style.Baseline)).Children(func() {
		ui.DynamicOn(func() string { return strings.TrimSpace(u.prov.input.Get()) }, func(text string) {
			if text == "" {
				return // the placeholder says what goes in
			}
			kind, err := u.provDetect(text)
			if err != nil {
				ui.Text(err.Error()).Style(style.FontSize(textMeta), style.TextColor(p.warn))
				return
			}
			// The words keep their line; the description gives up its room
			// on a phone's width, cut short.
			ui.Text(i18n.T("将添加为", "Will add as")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoShrink(true), style.NoWrap(true))
			ui.Text(provKindWord(kind)).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink), style.NoShrink(true), style.NoWrap(true))
			ui.Text("· "+provDetectDetail(kind, provider.Unwrap(text))).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
	})
}

func provDetectDetail(kind, text string) string {
	switch kind {
	case "subscription":
		return fmt.Sprintf(i18n.T("下载 %s 的节点，之后按设定自动更新", "Downloads the nodes from %s, then updates them on schedule"), provHost(text))
	case "link":
		n, schemes := 0, []string{}
		for _, l := range strings.Split(text, "\n") {
			l = strings.TrimSpace(l)
			s, _, ok := strings.Cut(l, "://")
			if !ok || l == "" {
				continue
			}
			n++
			s = strings.ToLower(s)
			if !slices.Contains(schemes, s) {
				schemes = append(schemes, s)
			}
		}
		return nodesCount(n) + fmt.Sprintf(i18n.T("（%s）", " (%s)"), strings.Join(schemes, " · "))
	case "file":
		return i18n.T("Clash / mihomo 配置里的 proxies", "The proxies in a Clash / mihomo config")
	}
	return ""
}

func (u *UI) provAdd(input string) { u.provSubmit(input, u.toast) }

// provSubmit adds what was pasted; fail hears what went wrong.
func (u *UI) provSubmit(input string, fail func(string)) {
	input = strings.TrimSpace(input)
	if input == "" || u.app == nil || u.pending("add") {
		return
	}
	go func() {
		pv, err := u.app.addProvider(bg(), input)
		if err != nil {
			fail(err.Error())
			return
		}
		if u.win != nil {
			u.win.Update(func() {
				if strings.TrimSpace(u.prov.input.Peek()) == input {
					u.prov.input.Set("")
				}
				u.provAdded(pv)
			})
		}
	}()
}

// provAdded shows the provider just added. One whose config brings a
// routing of its own is asked about there and then: it is the moment
// someone knows what they added, and the line under the name is easy to
// miss.
func (u *UI) provAdded(pv ProviderView) {
	u.provSelect(pv.ID)
	if pv.Routing.Groups > 0 && pv.Routing.Problem == "" && !pv.Routing.InUse {
		u.prov.offer.Set(pv.ID)
	}
}

// provSelect shows provider id, its table as it comes: no filter.
func (u *UI) provSelect(id string) {
	pr := &u.prov
	if pr.open.Peek() == id {
		return
	}
	pr.open.Set(id)
	pr.q.Set("")
	pr.states.Set(nil)
	pr.regions.Set(nil)
	pr.renaming.Set("")
	pr.gauge.Set(false)
	pr.stOpen.Set(false)
	pr.regOpen.Set(false)
}

// ---- The list of sources ----

// provListed are the providers in the list's order: the enabled ones that
// bring nodes by themselves, then 本地节点 (node links and composite
// nodes), then the disabled ones; each part in the providers' own order.
func provListed(ps []ProviderView) (main, local, off []ProviderView) {
	for _, pv := range ps {
		switch {
		case !pv.Enabled:
			off = append(off, pv)
		case pv.Kind == "link" || pv.Kind == "composite":
			local = append(local, pv)
		default:
			main = append(main, pv)
		}
	}
	return
}

// provSections are provListed's parts.
func provSections(ps []ProviderView) [3][]ProviderView {
	main, local, off := provListed(ps)
	return [3][]ProviderView{main, local, off}
}

func provIDs(ps []ProviderView) []string {
	ids := make([]string, len(ps))
	for i, pv := range ps {
		ids[i] = pv.ID
	}
	return ids
}

// provCur is the provider shown: the one chosen, or the first listed. It
// follows both where it is read in a binding or a memo.
func (u *UI) provCur() ProviderView {
	ps := u.snap.Get().Providers
	open := u.prov.open.Get()
	for _, pv := range ps {
		if pv.ID == open {
			return pv
		}
	}
	main, local, off := provListed(ps)
	if all := append(append(slices.Clone(main), local...), off...); len(all) > 0 {
		return all[0]
	}
	return ProviderView{}
}

// provListItem is a line of the list of sources: a source, or a part's
// heading ("local", "off").
type provListItem struct {
	kind string
	pv   ProviderView
}

func (it provListItem) key() string {
	if it.kind == "prov" {
		return "p:" + it.pv.ID
	}
	return it.kind
}

// provListItems are the list's lines.
func provListItems(ps []ProviderView) []provListItem {
	main, local, off := provListed(ps)
	var out []provListItem
	add := func(pvs []ProviderView) {
		for _, pv := range pvs {
			out = append(out, provListItem{kind: "prov", pv: pv})
		}
	}
	add(main)
	if len(local) > 0 {
		out = append(out, provListItem{kind: "local"})
		add(local)
	}
	if len(off) > 0 {
		out = append(out, provListItem{kind: "off"})
		add(off)
	}
	return out
}

// provSide is the list of sources: beside the one open, or the strip under
// it.
func (u *UI) provSide(p *pal, strip, split bool) {
	items := ui.NewMemoFunc(func() []provListItem {
		return provListItems(remoteSorted(u, "providers", u.snap.Get().Providers, func(pv ProviderView) string { return pv.ID }))
	},
		func(a, b []provListItem) bool { return reflect.DeepEqual(a, b) })
	side := remoteRegion(ui.Column().Key("side"), ui.FocusRegion{Flow: true}).Role(ui.RoleGroup).Label(i18n.T("提供商", "Providers"))
	if strip {
		pageStrip(side, p, func() {
			ui.For(items, provListItem.key, func(it provListItem) {
				if it.kind == "prov" {
					u.provCard(p, it.pv)
				} else {
					stripBreak(p)
				}
			})
		}, func() { u.provUpdateAll(p, true) })
		return
	}
	list := sideList(side, p)
	if split {
		list = list.Style(style.Width(style.Fill), style.Height(style.Fill))
	}
	list.Children(func() {
		pageSideHead(p, func() {
			kicker(p, i18n.T("提供商", "Providers")).Style(style.NoWrap(true), style.NoShrink(true))
			infoTip(p, "prov-order-info", i18n.T("节点按提供商的顺序排列。拖动可以调整顺序。", "Nodes are listed in their providers' order. Drag to reorder.")).Style(style.Margin(0, 0, 0, -2))
			ui.Spacer()
			u.provUpdateAll(p, false)
		})
		listCard(ui.ScrollView().Key("list").Style(style.Grow(1), style.Basis(0), style.MinHeight(0)), p).Children(func() {
			ui.For(items, provListItem.key, func(it provListItem) { u.provListRow(p, it) })
		})
	})
}

// provCard is a source in the strip: its light and name, then how many of
// its nodes answer and what it has left.
func (u *UI) provCard(p *pal, pv ProviderView) {
	id := pv.ID
	counts := ui.NewMemo(func() provCount { return provCounts(u.provNodesOf(id), u.prov.tid.Get(), nil) })
	var shift func(int)
	if len(ui.Untrack(u.snap.Get).Providers) > 1 {
		shift = func(by int) { u.shiftProvider(id, by) }
	}
	stripCard(p, id, func() bool { return u.prov.open.Get() == id }, shift, func() {
		ui.Box().Style(style.Width(7), style.Height(7), style.NoShrink(true), style.Radius(p.r(radiusPill)), style.Background(func() style.Color { return u.provDot(p, pv, counts.Get()) }))
	}, func() {
		ui.DynamicOn(func() bool { return u.provBusy(pv) }, func(busy bool) {
			name := stripName(p, pv.Name)
			if !pv.Enabled {
				name.Style(style.TextColor(p.mute))
			}
			shimmer(name, busy, p)
		})
	}, func() {
		ui.Text(func() string { return u.provCountWord(pv, counts.Get()) }).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
		if pv.Enabled {
			ui.DynamicOn(counts.Get, func(n provCount) { provStrip(p, n, true) })
		}
		if left, _, col := provLeftLines(p, pv); left != "" {
			ui.Text(left).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true), style.NoShrink(true))
		}
	}).Label(pv.Name).OnClick(func() { u.provSelect(id) })
}

// provCountWord is how many of source pv's nodes answer, over all.
func (u *UI) provCountWord(pv ProviderView, n provCount) string {
	total := n.total()
	switch {
	case !pv.Enabled:
		return nodesCount(max(pv.Nodes, len(u.provNodesOf(pv.ID))))
	case total == 0:
		return "—"
	case n.untested == total:
		return provStateWord(stUntested)
	}
	return fmt.Sprintf("%d/%d", n.good+n.slow, total)
}

// provListRow is a line of the list: a part's title, or a source.
func (u *UI) provListRow(p *pal, it provListItem) {
	switch it.kind {
	case "local":
		sideSection(p, i18n.T("本地节点", "Local nodes"), paneX)
	case "off":
		sideSection(p, i18n.T("已停用", "Disabled"), paneX)
	default:
		u.provItem(p, it.pv)
	}
}

// provNodesOf are provider id's nodes in the snapshot, in its order. It
// follows the snapshot where it is read in a binding or a memo.
func (u *UI) provNodesOf(id string) []NodeView {
	return provNodesIn(u.snap.Get().Nodes, id)
}

// provNodesIn are provider id's nodes among nodes.
func provNodesIn(all []NodeView, id string) []NodeView {
	var nodes []NodeView
	for _, n := range all {
		if n.Provider == id {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// provBusy says whether provider pv is being updated or read.
func (u *UI) provBusy(pv ProviderView) bool {
	return u.pending("provider:"+pv.ID) || u.pending("providers") && pv.Kind == "subscription" && pv.Enabled
}

// provItem is a source in the list: its name and how long it has left,
// then how many of its nodes answer, over all, and a strip of them. On a
// TV, whose remote cannot drag it, ↑ and ↓ beside it (tvMoves).
func (u *UI) provItem(p *pal, pv ProviderView) {
	if !tvNative() {
		u.provEntry(p, pv).Style(provRowMotion())
		return
	}
	ui.Row().Key("tv:"+pv.ID).Style(style.Gap(4), style.Align(style.Center), provRowMotion()).Children(func() {
		u.provEntry(p, pv).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		// A phone's 上移 and 下移 (provPhoneMore): next to the one before
		// or after in the order, whichever part of the list it is in.
		at := func() (int, []ProviderView) {
			list := u.snap.Peek().Providers
			return slices.IndexFunc(list, func(o ProviderView) bool { return o.ID == pv.ID }), list
		}
		ui.DynamicOn(func() [2]bool {
			list := u.snap.Get().Providers
			i := slices.IndexFunc(list, func(o ProviderView) bool { return o.ID == pv.ID })
			return [2]bool{i > 0, i >= 0 && i < len(list)-1}
		}, func(can [2]bool) {
			var up, down func()
			if can[0] {
				up = func() {
					if i, list := at(); i > 0 {
						u.moveProvider(pv.ID, list[i-1].ID)
					}
				}
			}
			if can[1] {
				down = func() {
					if i, list := at(); i >= 0 && i < len(list)-1 {
						u.moveProvider(pv.ID, list[i+1].ID)
					}
				}
			}
			u.tvMoves(p, "prov:"+pv.ID, pv.Name, up, down)
		})
	})
}

// sortsProv makes provider id's row b the place of another dragged to it
// (sortsRow).
func (u *UI) sortsProv(p *pal, b ui.Element, id string) (mark func()) {
	at := func(id string) int {
		return slices.IndexFunc(u.snap.Peek().Providers, func(o ProviderView) bool { return o.ID == id })
	}
	sortsByKey(b, func(by int) { u.shiftProvider(id, by) })
	return sortsRow(p, b, func(d provDrag) bool { return string(d) != id }, func(d provDrag) bool { return at(string(d)) < at(id) },
		func(d provDrag) { u.moveProvider(string(d), id) })
}

// provEntry is provItem's own: the item, dragged to reorder.
func (u *UI) provEntry(p *pal, pv ProviderView) ui.Element {
	pr := &u.prov
	id := pv.ID
	on := func() bool { return pr.open.Get() == id }
	b := sideRowOn(sideRow(p, id), on, p).Label(pv.Name)
	counts := ui.NewMemo(func() provCount { return provCounts(u.provNodesOf(id), pr.tid.Get(), nil) })
	busy := ui.NewMemo(func() bool { return u.provBusy(pv) })
	mark := u.sortsProv(p, b, id)
	dot := func() style.Color { return u.provDot(p, pv, counts.Get()) }
	remoteFollows(b, func() {
		if pr.open.Peek() != id {
			u.provSelect(id)
		}
	}).FocusStart(on)
	u.remoteMoves(b, "providers", id, pv.Name, func() []string {
		// Among those of its part of the list.
		for _, part := range provSections(u.snap.Get().Providers) {
			if ids := provIDs(part); slices.Contains(ids, id) {
				return ids
			}
		}
		return nil
	}, func(to string) { u.moveProvider(id, to) })
	choose := func() {
		u.provSelect(id)
		if remoteUI() {
			ui.Current().EnterFocusRegion(pr.detail)
		}
	}
	b.OnClick(choose).Children(func() {
		mark()
		ui.Row().Style(style.Width(sideMarkW), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(p.r(radiusPill)), style.Background(dot))
		})
		ui.Show(func() bool { return gripsNow() && len(u.snap.Get().Providers) > 1 }, func() { dragGrip(p, b, provDrag(id), sideGripW, sideGripIn).OnClick(choose) })
		left, days, col := provLeftLines(p, pv)
		ui.Column().Style(style.Gap(5), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.DynamicOn(busy.Get, func(busy bool) {
				name := ui.Text(pv.Name).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.MinWidth(0)).Tooltip(pv.Name)
				if !pv.Enabled {
					name.Style(style.TextColor(p.mute))
				}
				shimmer(name, busy, p)
			})
			// How many of its nodes answer, over all, and a strip of them.
			ui.Row().Style(style.Gap(space2), style.Align(style.Center), style.Height(14)).Children(func() {
				ui.Text(func() string {
					return u.provCountWord(pv, counts.Get())
				}).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true), style.NoShrink(true))
				if pv.Enabled {
					ui.DynamicOn(counts.Get, func(n provCount) { provStrip(p, n, true) })
				}
			})
		})
		ui.Column().Style(style.MinWidth(sideNumberW), style.NoShrink(true), style.Gap(3), style.Align(style.End)).Children(func() {
			ui.Text(left).Style(style.FontSize(textMeta), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true))
			if days != "" {
				ui.Text(days).Style(style.FontSize(textLabel), style.FontFeatures("tnum"), style.TextColor(col), style.NoWrap(true))
			}
		})
	})
	return b
}

// provLeftLines is provLeft on the two lines of a source's row: what is
// left, and under it the days to go.
func provLeftLines(p *pal, pv ProviderView) (left, days string, col style.Color) {
	left, col = provLeft(p, pv)
	if data, d, ok := strings.Cut(left, " · "); ok {
		return data, d, col
	}
	return left, "", col
}

// shiftProvider moves provider id by one place, up or down, in its part of
// the list.
func (u *UI) shiftProvider(id string, by int) {
	main, local, off := provListed(u.snap.Peek().Providers)
	for _, part := range [][]ProviderView{main, local, off} {
		i := slices.IndexFunc(part, func(pv ProviderView) bool { return pv.ID == id })
		if i >= 0 && i+by >= 0 && i+by < len(part) {
			u.moveProvider(id, part[i+by].ID)
		}
	}
}

// provDot is a source's light: red for an error or no node answering,
// amber for a warning about its quota or slow nodes, green otherwise.
func (u *UI) provDot(p *pal, pv ProviderView, n provCount) style.Color {
	switch {
	case !pv.Enabled:
		return p.faint
	case pv.Error != "" || pv.Warn == provider.Expired || pv.Warn == provider.Spent:
		return p.signal
	case n.total() > 0 && n.good+n.slow == 0 && n.bad > 0:
		return p.signal
	case pv.Warn != "":
		return p.warn
	}
	return p.good
}

// provLeft is what a source has left: its data, then the days until it
// expires, in a color that says how soon. A subscription whose server sent
// no usage doesn't know it; a source of another kind has none, "".
func provLeft(p *pal, pv ProviderView) (string, style.Color) {
	us := pv.Usage
	switch {
	case !pv.Enabled:
		return i18n.T("已停用", "Disabled"), p.faint
	case pv.Warn == provider.Expired:
		return i18n.T("已到期", "Expired"), p.signal
	case pv.Warn == provider.Spent:
		return i18n.T("流量用完", "Used up"), p.signal
	case us == nil && pv.Kind == "subscription":
		return i18n.T("用量未知", "Usage unknown"), p.mute
	case us == nil:
		return "", p.mute
	}
	days, col := provDaysLeft(p, pv)
	switch {
	case us.Total <= 0 && days == "":
		return i18n.T("不过期", "Never expires"), p.mute
	case us.Total <= 0:
		return days, col
	}
	data := fmtBytes(max(0, us.Total-us.Upload-us.Download))
	if days == "" {
		return data, col
	}
	return data + " · " + days, col
}

// provDaysLeft is how long a source has left until it expires, "" when its
// usage has no expiry, in a color that says how soon.
func provDaysLeft(p *pal, pv ProviderView) (string, style.Color) {
	us := pv.Usage
	col := p.mute
	if pv.Warn == provider.Expire || pv.Warn == provider.Quota {
		col = p.warn
	}
	if us == nil || us.Expire <= 0 {
		return "", col
	}
	d := time.Until(time.Unix(us.Expire, 0))
	switch {
	case d <= 0:
		return i18n.T("已到期", "Expired"), p.signal
	case d < 24*time.Hour:
		return i18n.T("今天到期", "Expires today"), p.warn
	}
	return provDays(int((d + 12*time.Hour).Hours() / 24)), col
}

// provDays is "n 天", "n days".
func provDays(n int) string {
	if i18n.En() && n == 1 {
		return "1 day"
	}
	return fmt.Sprintf(i18n.T("%d 天", "%d days"), n)
}

// provStrip is a source's nodes in a thin bar: how many answer, are slow,
// fail, or are yet to be tested, in that order.
func provStrip(p *pal, n provCount, enabled bool) {
	ui.Row().Style(style.Height(3), style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(1), style.Radius(p.r(radiusMark)), style.Overflow(style.ClipX), style.Background(p.hair2)).Children(func() {
		if !enabled {
			return
		}
		for i, part := range []struct {
			n   int
			col style.Color
		}{{n.good, p.good}, {n.slow, p.warn}, {n.bad, p.signal}, {n.untested, p.hair}} {
			if part.n > 0 {
				ui.Box().Key(i).Style(style.Grow(float32(part.n)), style.Basis(0), style.Height(style.Fill), style.Background(part.col))
			}
		}
	})
}

// provDrag is a provider being dragged to another's place, by its id.
type provDrag string

// moveProvider gives provider id to's place: in the list at once, and in
// the app, whose next snapshot has their nodes in the new order too.
func (u *UI) moveProvider(id, to string) {
	list := u.snap.Peek().Providers
	from := slices.IndexFunc(list, func(pv ProviderView) bool { return pv.ID == id })
	at := slices.IndexFunc(list, func(pv ProviderView) bool { return pv.ID == to })
	if from < 0 || at < 0 || from == at {
		return
	}
	pv := list[from]
	u.editSnap(func(s *Snapshot) {
		s.Providers = slices.Insert(slices.Delete(slices.Clone(list), from, from+1), at, pv)
	})
	if u.app != nil {
		u.do(func() error { return u.app.moveProvider(id, to) })
	}
}

// ---- The source shown ----

// provDetail is the source cur, its head and its table, made anew for
// another source.
func (u *UI) provDetail(p *pal, cur *ui.Memo[ProviderView]) {
	ui.DynamicOn(func() string { return cur.Get().ID }, func(id string) {
		pagePane(ui.Column().Key("main:"+id).Style(style.Grow(1), style.Basis(0), style.MinHeight(0)), p).Children(func() {
			u.provHeader(p, cur)
			padCard(ui.Column().Key("body").Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.BorderColor(p.hair), ruleT(p)), p).Children(func() {
				u.provTable(p, cur)
			})
		})
	})
}

// provHeader is the source's name, quota and when it was updated, its
// actions, and under them what it is and what needs saying about it.
func (u *UI) provHeader(p *pal, cur *ui.Memo[ProviderView]) {
	pr := &u.prov
	busy := ui.NewMemo(func() bool { return u.provBusy(cur.Get()) })
	nodes := ui.NewMemoFunc(func() []NodeView { return u.provNodesOf(cur.Get().ID) }, func(a, b []NodeView) bool { return reflect.DeepEqual(a, b) })
	ui.Column().Style(style.Gap(6), style.Padding(pageHeadTop, paneX, space3, paneX)).Children(func() {
		ui.Dynamic(func() {
			pv, busy := cur.Get(), busy.Get()
			renaming := pr.renaming.Get() == pv.ID
			// Where the buttons would leave the name no room, they go under it.
			under := ui.Untrack(u.provTight)
			ui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
				// The name and what is left, over when it was updated: a route
				// group's head has its exit there.
				ui.Column().Style(style.Gap(space1), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
					pageTitle(ui.Row()).Style(style.Gap(space2), style.MinWidth(0)).Children(func() {
						if renaming {
							u.provRenameField(p, pv)
						} else {
							name := ui.ButtonBase().Key("name").Group().Label(i18n.T("重命名", "Rename")).Tooltip(i18n.T("点击重命名", "Click to rename")).Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0), style.MaxWidth(340))
							name.OnClick(func() { u.provRenameStart(pv) }).Children(func() {
								shimmer(disp(ui.Text(pv.Name), p).Style(style.FontSize(textTitle), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), busy, p)
								ui.Icon(editIcon).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.mute))
							})
						}
						u.provGauge(p, pv)
					})
					if !flat(p) {
						u.provMeta(p, pv, busy)
					}
				})
				if flat(p) {
					return
				}
				if !under {
					pageTitle(u.provActions(p, pv, busy)) // on the name's line
				}
			})
			if flat(p) { // what it is and what can be done, a card under its name
				padCard(ui.Column().Key("about").Style(style.Margin(space1, -paneX, space1, -paneX), style.Padding(space2, paneX)), p).Children(func() {
					if under {
						u.provMeta(p, pv, busy)
						u.provActions(p, pv, busy)
						return
					}
					ui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						u.provMeta(p, pv, busy)
						u.provActions(p, pv, busy)
					})
				})
				return
			}
			if under {
				u.provActions(p, pv, busy).Style(style.MarginTop(6))
			}
		})
		ui.Dynamic(func() { u.provLines(p, cur.Get(), nodes.Get()) })
	})
}

// provRenameStart turns the name of pv, the source shown, into a field.
func (u *UI) provRenameStart(pv ProviderView) {
	u.prov.newName.Set(pv.Name)
	u.prov.renaming.Set(pv.ID)
}

// provRenameField is the source's name as a small input, while it is
// renamed: Enter keeps the name, as moving the focus away does; Escape
// goes back.
func (u *UI) provRenameField(p *pal, pv ProviderView) {
	pr := &u.prov
	id := pv.ID
	keep := func() {
		if pr.renaming.Peek() == id {
			u.provRename(id, pr.newName.Peek())
		}
	}
	in := ui.TextInput(pr.newName).OnSubmit(keep)
	in.Key("rename").Style(style.Width(260), style.Padding(3, 8), style.Radius(p.r(ctlR)), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.ink), style.FontSize(textSection), style.FontWeight(600)).
		Label(i18n.T("名称", "Name")).AutoFocus().OnFocusLeave(keep).
		OnShortcut(0, ui.KeyEscape, func() { pr.renaming.Set("") })
	ui.Text(i18n.T("回车保存 · Esc 取消", "Enter to save · Esc to cancel")).Style(style.FontSize(textLabel), style.TextColor(p.mute), style.NoWrap(true))
}

// provGauge is the quota as a ring of what is left and the days to go;
// pressed, it opens the numbers.
func (u *UI) provGauge(p *pal, pv ProviderView) {
	us := pv.Usage
	if us == nil || us.Total <= 0 && us.Expire <= 0 {
		return
	}
	pr := &u.prov
	used := us.Upload + us.Download
	frac := float32(1)
	if us.Total > 0 {
		frac = max(0, 1-float32(used)/float32(us.Total))
	}
	col := p.good
	switch pv.Warn {
	case provider.Expired, provider.Spent:
		col = p.signal
	case provider.Quota, provider.Expire:
		col = p.warn
	}
	left, lcol := provLeft(p, pv)
	b := ui.ButtonBase().Key("gauge").Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Padding(3, 8, 3, 4), style.Radius(p.r(radiusPill)), style.NoShrink(true),
		style.When(pr.gauge.Get, style.Background(p.hover))).
		Label(i18n.T("剩余流量", "Data left")).Tooltip(i18n.T("剩余流量和到期时间", "Data left and expiry"))
	b.OnClick(func() { pr.gauge.Set(!pr.gauge.Peek()) }).Children(func() {
		if us.Total > 0 {
			ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
				cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, r.W/2-2
				var ring, arc ui.Path
				ring.Circle(cx, cy, rad)
				pt.StrokePath(&ring, 3, p.hair)
				if frac > 0 {
					arc.Circle(cx, cy, rad)
					arc.Trim(0, frac)
					arc.Cap(ui.RoundCap)
					pt.StrokePath(&arc, 3, col)
				}
			})
		}
		ui.Text(left).Style(style.FontSize(textBody), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(lcol), style.NoWrap(true))
	})
	ui.PopoverBase(b, pr.gauge, func(panel ui.Element) {
		popFrame(panel, p)
		panel.Key("gauge-pop").Style(style.Padding(14, 16), style.Width(250))
		ui.Column().Style(style.Gap(10)).Children(func() {
			if us.Total > 0 {
				ui.Row().Style(style.Gap(4), style.Align(style.Baseline)).Children(func() {
					disp(ui.Text(fmtBytes(max(0, us.Total-used))), p).Style(style.FontSize(textTitle), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
					ui.Text("/ "+fmtBytes(us.Total)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
				})
				meter(p, frac, col, 4)
			}
			kv := func(k, v string, vc style.Color) {
				ui.Row().Style(style.Gap(12)).Children(func() {
					ui.Text(k).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
					ui.Spacer()
					ui.Text(v).Style(style.FontSize(textMeta), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(vc), style.NoWrap(true))
				})
			}
			if us.Total > 0 {
				kv(i18n.T("剩余", "Left"), fmt.Sprintf("%d%%", int(frac*100+.5)), p.ink)
				kv(i18n.T("已用", "Used"), fmtBytes(used), p.ink)
			} else {
				kv(i18n.T("流量", "Data"), i18n.T("不限流量", "Unlimited"), p.ink)
			}
			if us.Expire > 0 {
				t := time.Unix(us.Expire, 0)
				days, dcol := provDaysLeft(p, pv)
				kv(i18n.T("到期", "Expires"), t.Format("2006-01-02"), p.ink)
				kv(i18n.T("还剩", "Time left"), days, dcol)
			} else {
				kv(i18n.T("到期", "Expires"), i18n.T("不过期", "Never expires"), p.ink)
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Offset: 6})
}

// provMeta is when a subscription was updated and how often it updates by
// itself; what the others are needs no line.
func (u *UI) provMeta(p *pal, pv ProviderView, busy bool) {
	// On a tablet or a TV the buttons beside it leave less than its width:
	// the schedule then goes under when it was updated.
	ui.Row().Style(style.Wrap(true), style.GapX(6), style.GapY(space1), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		// A binding: how long ago goes on counting (agoNow).
		meta := func() string {
			var meta string
			switch {
			case busy:
				meta = i18n.T("正在更新…", "Updating…")
			case pv.Kind == "subscription" || !pv.UpdatedAt.IsZero():
				meta = i18n.T("更新于 ", "Updated ") + agoNow(pv.UpdatedAt)
			}
			if w := provUsageWord(pv); w != "" {
				if meta != "" {
					meta += " · "
				}
				meta += w
			}
			return meta
		}
		if ui.Untrack(meta) != "" {
			shimmer(ui.Text(meta).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true)), busy, p)
		}
		if pv.Kind == "subscription" {
			ui.Text("·").Style(style.FontSize(textMeta), style.TextColor(p.faint), style.NoShrink(true))
			u.provAuto(p, pv)
		}
	})
}

// provUsageWord is what the meta line says of a source's quota when the
// gauge has nothing to show: a subscription whose server sent no usage
// doesn't know it, one that sent it with neither a total nor an expiry is
// unlimited; a source of another kind has no quota, "".
func provUsageWord(pv ProviderView) string {
	switch us := pv.Usage; {
	case us == nil && pv.Kind == "subscription":
		return i18n.T("用量未知", "Usage unknown")
	case us != nil && us.Total <= 0 && us.Expire <= 0:
		return i18n.T("不限流量 · 不过期", "Unlimited · never expires")
	}
	return ""
}

// provAutoMinutes are the auto-update intervals offered, in minutes; 0 is
// off.
var provAutoMinutes = []int{0, 30, 60, 6 * 60, 12 * 60, 24 * 60}

// provAutoWord says an interval of m minutes.
func provAutoWord(m int) string {
	switch {
	case m <= 0:
		return i18n.T("关闭", "Off")
	case m%60 != 0:
		return fmt.Sprintf(i18n.T("每 %d 分钟", "Every %d min"), m)
	}
	return fmt.Sprintf(i18n.T("每 %d 小时", "Every %d h"), m/60)
}

// provAutoOptions are the intervals a subscription's menu offers, with its
// own when that is none of provAutoMinutes, and the words for them.
func provAutoOptions(pv ProviderView) (mins []int, words []string) {
	mins = provAutoMinutes
	if !slices.Contains(mins, max(0, pv.AutoUpdateMinutes)) {
		mins = append(slices.Clone(mins), pv.AutoUpdateMinutes)
	}
	words = make([]string, len(mins))
	for i, m := range mins {
		words[i] = provAutoWord(m)
	}
	return mins, words
}

// provAutoSet sets subscription id's auto-update interval to the one
// words[i] says, of mins.
func (u *UI) provAutoSet(id string, mins []int, words []string, word string) {
	h := 0
	if i := slices.Index(words, word); i >= 0 {
		h = mins[i]
	}
	if u.app != nil {
		u.do(func() error { return u.app.setAutoUpdate(id, h) })
	}
}

// provAuto is the auto-update interval of a subscription.
func (u *UI) provAuto(p *pal, pv ProviderView) {
	cur := provAutoWord(pv.AutoUpdateMinutes)
	mins, opts := provAutoOptions(pv)
	b := ui.ButtonBase().Key("auto").Label(i18n.T("自动更新", "Auto update"))
	col := ctlFrame(b, p, ctlPlain, ctlS)
	b.Style(style.PaddingRight(ctlPadX(ctlS) - 2))
	b.Children(func() {
		ui.Text(i18n.T("自动更新", "Auto-update")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
		ctlWord(p, cur, col, 600)
		chevron(p.mute, false)
	})
	b.Menu(func(m *ui.Menu) {
		for _, w := range opts {
			m.Item(w).Radio(w == cur).OnClick(func() {
				if w != cur {
					u.provAutoSet(pv.ID, mins, opts, w)
				}
			})
		}
	})
}

// provActions are 更新 (or 重新读取), 测速, 复制订阅链接 (节点链接), for a
// composite node 修改入口和落地, 更多 (with 分享 and 删除); then 启用,
// which off is 停用.
func (u *UI) provActions(p *pal, pv ProviderView, busy bool) ui.Element {
	c := ui.Current()
	id := pv.ID
	return hangs(ui.Row(), p, true, false).Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if pv.Enabled {
			switch pv.Kind {
			case "subscription":
				u.provBtn(p, i18n.T("更新", "Update"), false).Key("update").OnClick(func() {
					if u.app != nil && !busy {
						u.do(func() error { return u.app.updateProvider(bg(), id) })
					}
				})
			case "file":
				u.provBtn(p, i18n.T("重新读取", "Reload"), false).Key("reload").OnClick(func() {
					if u.app != nil && !busy {
						u.do(func() error { return u.app.reloadProvider(bg(), id) })
					}
				})
			}
		}
		if pv.Enabled && pv.Nodes > 0 {
			u.provTestBtn(p, pv)
		}
		if provShares(pv.Kind) {
			u.provBtn(p, provCopyWord(pv.Kind), false).Key("copy").OnClick(func() { u.provCopy(c, pv) })
		}
		if pv.Chain != nil {
			u.provBtn(p, i18n.T("修改入口和落地", "Change entry and landing"), false).Key("chain").OnClick(func() { u.provChainOpen(&pv) })
		}
		u.provMore(p, pv)
		on := ui.NewSignal(pv.Enabled)
		ui.Watch(on.Get, func(on, _ bool) {
			if on == pv.Enabled {
				return
			}
			if !on && pv.Routing.InUse {
				u.toast(i18n.T("这份配置的路由已停用，现在用的是 Bowel 路由。重新启用后恢复", "This config's routing has stopped and Bowel's is in use. It comes back when you enable the Provider"))
			}
			if u.app != nil {
				u.do(func() error { return u.app.setProviderEnabled(id, on) })
			}
		})
		ui.Row().Key("enabled").Style(style.Gap(7), style.Align(style.Center), style.Margin(0, 0, 0, 4)).
			Tooltip(i18n.T("关掉就是停用：节点不参与路由组，设置都保留", "Off disables it: its nodes leave the route groups, its settings stay")).
			Children(func() {
				toggle(p, on).Label(i18n.T("启用", "Enabled"))
				word := i18n.T("启用", "Enabled")
				if !pv.Enabled {
					word = i18n.T("已停用", "Disabled")
				}
				ui.Text(word).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true))
			})
	})
}

// provMore is 更多: where the source comes from, which copies it, whether
// its config's own routing is used (仅使用节点 or 使用其提供配置, the one
// in use ticked), 重命名, 分享 and 删除.
func (u *UI) provMore(p *pal, pv ProviderView) {
	c := ui.Current()
	b := btnChevron(p, i18n.T("更多", "More"), false).Key("more").Label(i18n.T("更多", "More"))
	b.Menu(func(m *ui.Menu) { u.provMoreItems(c, m, pv) })
}

// provMoreItems are 更多's items, for provider pv.
func (u *UI) provMoreItems(c *ui.Context, m *ui.Menu, pv ProviderView) {
	pr := &u.prov
	id := pv.ID
	r := pv.Routing
	m.MaxWidth(360)
	if pv.Source != "" {
		m.Item(provKindWord(pv.Kind) + " · " + pv.Source).Subtitle(i18n.T("点按复制", "Click to copy")).OnClick(func() {
			if provShares(pv.Kind) {
				u.provCopy(c, pv)
				return
			}
			c.Clipboard().SetText(pv.Source)
			u.toasts.Update(func(m []string) []string { return append(m, i18n.T("已复制 ", "Copied ")+pv.Source) })
		})
		m.Separator()
	}
	if r.Problem == "" && r.Groups > 0 && pv.Enabled {
		m.Item(i18n.T("仅使用节点", "Use its nodes only")).Checked(!r.InUse).OnClick(func() {
			if r.InUse {
				u.useRouting("")
			}
		})
		m.Item(i18n.T("使用其提供配置", "Use its config")).
			Subtitle(fmt.Sprintf(i18n.T("%d 个路由组、%d 条规则", "%d route groups, %d rules"), r.Groups, r.Rules)).
			Checked(r.InUse).OnClick(func() {
			if r.InUse {
				return
			}
			if len(u.shownSettings().Rules)+len(u.snap.Get().RuleSets) > 0 {
				pr.useID = id
				pr.useOpen.Set(true)
			} else {
				pr.offer.Set("")
				u.useRouting(id)
			}
		})
		m.Separator()
	}
	m.Item(i18n.T("重命名", "Rename")).OnClick(func() { u.provRenameStart(pv) })
	if pv.Kind == "subscription" {
		m.Item(i18n.T("修改订阅链接…", "Change link…")).Subtitle(i18n.T("名称、节点和路由组不变", "Its name, nodes and route groups stay")).OnClick(func() { u.provSourceOpen(id) })
	}
	if pv.Kind == "subscription" || pv.Kind == "link" {
		m.Item(i18n.T("分享", "Share")).Subtitle(i18n.T("二维码和链接", "QR code and link")).OnClick(func() { u.provShareOpen(id) })
	}
	m.Item(i18n.T("删除", "Delete")).Danger().OnClick(func() {
		pr.delID = id
		pr.delOpen.Set(true)
	})
}

// provClosesGone closes the dialog open stands for once the provider it
// asks about (id) is gone.
func (u *UI) provClosesGone(open *ui.Signal[bool], id *string) {
	ui.Watch(func() bool { return open.Get() && u.providerView(*id).ID == "" }, func(gone, _ bool) {
		if gone {
			open.Set(false)
		}
	})
}

// provUseDialog asks before a config's routing is used, as it pauses the
// user's own rules and rule sets.
func (u *UI) provUseDialog(p *pal) {
	pr := &u.prov
	u.provClosesGone(pr.useOpen, &pr.useID)
	ui.Dialog(pr.useOpen, func(panel ui.Element) {
		panel.Key("use")
		pv := provByID(u.snap.Peek().Providers, pr.useID)
		rules, sets := len(ui.Untrack(u.shownSettings).Rules), len(u.snap.Peek().RuleSets)
		id := pv.ID
		dialogBox(panel, p, 400, func() {
			dialogTitle(p, fmt.Sprintf(i18n.T("使用「%s」提供的配置？", "Use the config of “%s”?"), pv.Name))
			ui.Textf(i18n.T("按它的 %d 个路由组、%d 条规则分流。你的 %d 条规则和 %d 个规则集会暂停，改回「仅使用节点」后恢复。", "Traffic is sorted by its %d route groups and %d rules. Your %d rules and %d rule sets pause until you go back to its nodes only."), pv.Routing.Groups, pv.Routing.Rules, rules, sets).
				Style(style.FontSize(textBody), style.LineHeight(leadText), style.TextColor(p.ink2))
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("use-no").OnClick(func() { pr.useOpen.Set(false) })
				button(p, i18n.T("确认使用", "Use it"), ctlPrimary, ctlM).Key("use-yes").OnClick(func() {
					pr.useOpen.Set(false)
					pr.offer.Set("")
					u.useRouting(id)
				})
			})
		})
	})
}

// provTarget is what 测速 can test the nodes on: a route's main target.
type provTarget struct {
	route, verb, host string
}

// provTargets are the routes' main targets, the default's first, each
// once.
func (u *UI) provTargets() []provTarget {
	var out []provTarget
	var urls []string
	add := func(r RouteView) {
		if r.ID == "" || r.Direct || r.Main.URL != "" && slices.Contains(urls, r.Main.URL) || slices.ContainsFunc(out, func(t provTarget) bool { return t.route == r.ID }) {
			return
		}
		urls = append(urls, r.Main.URL)
		verb := i18n.T("检测连通性", "Check connectivity")
		if r.ID != routes.Default {
			verb = fmt.Sprintf(i18n.T("%s可用性", "%s availability"), r.Name)
		}
		out = append(out, provTarget{route: r.ID, verb: verb, host: provHost(r.Main.URL)})
	}
	add(u.route(routes.Default))
	for _, r := range u.snap.Get().Routes {
		add(r)
	}
	return out
}

// provTestBtn is 测速: a dropdown of what to test the nodes on, which
// while the test runs is 停止.
func (u *UI) provTestBtn(p *pal, pv ProviderView) {
	id := pv.ID
	ui.DynamicOn(func() bool { return u.pending("test-provider:" + id) }, func(testing bool) {
		if testing {
			b := ui.ButtonBase().Key("test").Label(i18n.T("停止", "Stop")).Busy(true)
			ctlFrame(b, p, ctlPlain, ctlS)
			b.OnClick(func() {
				if u.app != nil {
					go u.app.stopProviderTest(id)
				}
			}).Children(func() {
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(p.r(radiusMark)), style.Background(p.signal), style.NoShrink(true))
				shimmer(p.word(i18n.T("停止", "Stop")).Style(style.FontSize(textMeta), style.FontWeight(500), style.TextColor(p.ink), style.NoWrap(true)), true, p)
			})
			return
		}
		b := btnChevron(p, i18n.T("测速", "Test"), false).Key("test").Tooltip(provTestTip(pv))
		b.Menu(func(m *ui.Menu) { u.provTestItems(m, pv) })
	})
}

// provTestItems are 测速's items, for provider pv: the targets, and how
// many nodes a test takes.
func (u *UI) provTestItems(m *ui.Menu, pv ProviderView) {
	pr := &u.prov
	id := pv.ID
	cur := pr.tid.Peek()
	if cur == "" {
		cur = routes.Default
	}
	for _, t := range u.provTargets() {
		route := t.route
		m.Item(t.verb).Subtitle(t.host).Checked(route == cur).OnClick(func() {
			if route == routes.Default {
				pr.tid.Set("")
			} else {
				pr.tid.Set(route)
			}
			if u.app != nil {
				u.do(func() error { return u.app.testProviderOn(bg(), id, route) })
			}
		})
	}
	m.Separator()
	n := fmt.Sprintf(i18n.T("测 %d 个节点", "Tests %d nodes"), pv.Nodes)
	if h := len(pv.Hidden); h > 0 {
		n += fmt.Sprintf(i18n.T("，不使用的 %d 个不测", "; the %d not in use are skipped"), h)
	}
	m.Item(n).Subtitle(i18n.T("列表里看得到的节点会自动测连通性", "Nodes on screen are checked for connectivity by themselves")).Disabled(true)
}

// provLines are what the source is, and what needs saying about it: its
// error, the routing its config brings, nodes that can't connect, names
// that don't resolve, a composite node's entry now.
func (u *UI) provLines(p *pal, pv ProviderView, nodes []NodeView) {
	// Where it comes from is in 更多; a composite node's line says what it
	// is made of and the entry now.
	if pv.Chain != nil {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(provKindWord(pv.Kind)+" · "+chainLine(pv.Chain)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.SingleLine(true), style.Shrink(1))
			now := "—"
			for _, n := range nodes {
				if n.Entry != "" {
					now = n.Entry
				}
			}
			ui.Row().Style(style.Gap(4), style.Align(style.Baseline), style.NoShrink(true)).Tooltip(i18n.T("新连接从这个节点进；已经打开的连接还走它们打开时的入口", "New connections go in by this node; open ones keep the entry they were opened with")).Children(func() {
				ui.Text(i18n.T("当前入口", "Current entry")).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.NoWrap(true))
				ui.Text(now).Style(style.FontSize(textMeta), style.FontWeight(600), style.TextColor(p.ink2), style.NoWrap(true))
			})
		})
	}
	if pv.Error != "" {
		ui.Text(pv.Error).Style(style.FontSize(textMeta), style.TextColor(p.signal), style.MaxLines(2))
	}
	u.provRouting(p, pv, false)
	provDialers(p, pv, nodes)
	if pv.Enabled && pv.NamesUnresolved {
		ui.Text(i18n.T("节点域名未解析", "Node names not resolved")).Key("names").Style(style.FontSize(textMeta), style.TextColor(p.signal), style.NoWrap(true)).
			Tooltip(i18n.T("失败的节点大多是域名没有解析出来，可能要用这个 Provider 自己的 DNS：在 设置 › DNS › 节点域名策略 里为这些域名指定它的服务器",
				"Most of the failed nodes' names did not resolve, so they may need this Provider's own DNS: give them its server in Settings › DNS › Policy for node names"))
	}
}

// provDeleteDialog is 删除's question: what goes with the source, what it
// does to the routes, and that 启用 off only sets it aside.
func (u *UI) provDeleteDialog(p *pal) {
	pr := &u.prov
	u.provClosesGone(pr.delOpen, &pr.delID)
	ui.Dialog(pr.delOpen, func(panel ui.Element) {
		panel.Key("delete")
		snap := u.snap.Peek()
		pv := provByID(snap.Providers, pr.delID)
		id := pv.ID
		dialogBox(panel, p, 400, func() {
			dialogTitle(p, fmt.Sprintf(i18n.T("删除「%s」？", "Delete “%s”?"), pv.Name))
			ui.Textf(i18n.T("它的 %s会一起移除，删除后要重新添加才能找回。只想暂时不用，关掉「启用」就行。", "Its %s go with it, and only adding it again brings them back. To set it aside for now, turn “Enabled” off."), nodesCount(pv.Nodes)).
				Style(style.FontSize(textBody), style.LineHeight(leadText), style.TextColor(p.ink2))
			var hits []string
			for _, r := range snap.Routes {
				if r.Node != "" && providerOf(r.Node) == id {
					hits = append(hits, fmt.Sprintf(i18n.T("「%s」正在用它的 %s，会换到别的节点", "“%s” uses its %s and will move to another node"), r.Name, ui.Untrack(func() string { return u.nodeDisplay(r.Node) })))
				}
			}
			if pv.Routing.InUse {
				hits = append(hits, i18n.T("正在使用它的路由组，删除后改回 Bowel 路由", "Its route groups are in use; deleting goes back to Bowel's routing"))
			}
			ui.Column().Style(style.Gap(5), style.Padding(10, 12), style.Radius(p.r(radiusBox)), style.Background(p.hair2)).Children(func() {
				if len(hits) == 0 {
					ui.Text(i18n.T("没有路由组正在用它的节点，删除不影响现在的流量。", "No route group uses its nodes now; deleting doesn't change current traffic.")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
					return
				}
				ui.Text(i18n.T("会影响", "This affects")).Style(style.FontSize(textLabel), style.FontWeight(600), style.LetterSpacing(trackLabel), style.TextColor(p.mute))
				for i, h := range hits {
					ui.Text(h).Key(i).Style(style.FontSize(textMeta), style.TextColor(p.ink))
				}
			})
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("delete-no").OnClick(func() { pr.delOpen.Set(false) })
				button(p, i18n.T("删除", "Delete"), ctlDangerArmed, ctlM).Key("delete-yes").OnClick(func() {
					pr.delOpen.Set(false)
					if pr.open.Peek() == id {
						pr.open.Set("")
					}
					if pv.Routing.InUse {
						u.toast(i18n.T("已改回 Bowel 路由", "Back on Bowel's routing"))
					}
					if u.app != nil {
						u.do(func() error { return u.app.deleteProvider(id) })
					}
				})
			})
		})
	})
}

// provBtn is btn, or a danger one.
func (u *UI) provBtn(p *pal, label string, danger bool) ui.Element {
	if danger {
		return button(p, label, ctlDangerArmed, ctlS)
	}
	return button(p, label, ctlPlain, ctlS)
}

func (u *UI) provRename(id, name string) {
	u.prov.renaming.Set("")
	name = strings.TrimSpace(name)
	if name == "" || name == u.providerName(id) || u.app == nil {
		return
	}
	u.do(func() error { return u.app.renameProvider(id, name) })
}

// ---- Empty ----

func (u *UI) provEmpty(p *pal) {
	if tvMode() && u.tvEmpty(p) { // a TV: from a phone (ui_tv.go)
		return
	}
	ui.Column().Style(style.Gap(6), style.Padding(30, 0, 0, 0), style.MaxWidth(720)).Children(func() {
		disp(ui.Text(i18n.T("还没有节点来源", "No node sources yet")), p).Style(style.FontSize(textPage), style.FontWeight(600), style.TextColor(p.ink))
		ui.Text(i18n.T("粘贴到上面，回车添加。", "Paste one above and press Enter to add it.")).Style(style.FontSize(textBody), style.TextColor(p.mute))
		ui.Column().Style(style.Margin(18, 0, 0, 0)).Children(func() {
			kinds := [][3]string{
				{i18n.T("订阅", "Subscription"), i18n.T("服务商的订阅链接，自动更新", "A service's subscription link, updated automatically"), "https://sub.example.com/api/v1/client/subscribe?token=…"},
				{i18n.T("节点链接", "Node links"), i18n.T("一行一个", "One per line"), i18n.T("trojan://password@hk.example.com:443#香港 01", "trojan://password@hk.example.com:443#Hong Kong 01")},
				{i18n.T("本地文件", "Local file"), i18n.T("Clash 配置，点「选择文件…」", "A Clash config; click “Choose file…”"), "~/Downloads/clash.yaml"},
			}
			// One column for the three words: in a monospace "Subscription"
			// is wider than the 110 the others' faces need, and breaks.
			kw := float32(110)
			if p.mono() || p.largeText {
				face := p.display
				if face == "" {
					face = p.font
				}
				for _, k := range kinds {
					kw = max(kw, ui.ShapeText(k[0], style.Of(style.Font(face), style.FontSize(p.measureSize(textSection)), style.FontWeight(600)), 0).Width+3)
				}
			}
			for _, k := range kinds {
				ui.Row().Style(style.Gap(18), style.Padding(14, 0), style.BorderColor(p.hair2), style.Align(style.Start), ruleT(p)).Children(func() {
					disp(ui.Text(k[0]), p).Style(style.FontSize(textSection), style.FontWeight(600), style.TextColor(p.ink), style.Width(kw), style.NoShrink(true))
					ui.Column().Style(style.Gap(6), style.Grow(1), style.Basis(0)).Children(func() {
						ui.Text(k[1]).Style(style.FontSize(textBody), style.TextColor(p.ink2))
						ui.Text(k[2]).Style(style.Font("SF Mono, Menlo"), style.FontSize(textMeta), style.TextColor(p.mute))
					})
				})
			}
		})
	})
}

// nodesCount is "n 个节点", or "n node(s)" in English.
func nodesCount(n int) string {
	if !i18n.En() {
		return fmt.Sprintf(i18n.T("%d 个节点", "%d nodes"), n)
	}
	if n == 1 {
		return "1 node"
	}
	return fmt.Sprintf("%d nodes", n)
}

// provExpiry is when a quota expires, in words.
func provExpiry(t time.Time) string {
	d := t.Sub(uiNow())
	switch {
	case d <= 0:
		return i18n.T("已过期", "Expired")
	case d < 24*time.Hour:
		return i18n.T("今天到期", "Expires today")
	case d < 60*24*time.Hour:
		return fmt.Sprintf(i18n.T("%d 天后到期", "Expires in %d days"), int((d+12*time.Hour).Hours()/24))
	}
	return fmt.Sprintf(i18n.T("%s 到期", "Expires %s"), t.Format("2006-01-02"))
}

// provHide takes node (its full name) out of use, or brings it back: route
// groups don't pick a node out of use, and it stays out when the
// subscription updates. Brought back by a tick, so it doesn't ask first.
func (u *UI) provHide(node, shown string) {
	if u.app == nil {
		return
	}
	u.do(func() error {
		picked, err := u.app.hideNode(node, true)
		if err != nil {
			return err
		}
		msg := fmt.Sprintf(i18n.T("已移除 %s，订阅更新后也不会回来", "Removed %s; it stays removed when the subscription updates"), shown)
		if len(picked) > 0 {
			msg += fmt.Sprintf(i18n.T("。手动选了它的路由组：%s", ". Route groups that picked it by hand: %s"), strings.Join(picked, i18n.T("、", ", ")))
		}
		u.toast(msg)
		return nil
	})
}

// provRestore brings back node (its full name) taken out of use.
func (u *UI) provRestore(node string) {
	if u.app != nil {
		u.do(func() error { _, err := u.app.hideNode(node, false); return err })
	}
}

// provHideMany takes nodes out of use or brings them back, together.
func (u *UI) provHideMany(nodes []string, hide bool) {
	if u.app == nil || len(nodes) == 0 {
		return
	}
	u.do(func() error {
		picked, err := u.app.hideNodes(nodes, hide)
		if err != nil {
			return err
		}
		if hide {
			msg := fmt.Sprintf(i18n.T("已移除 %d 个节点，订阅更新后也不会回来", "Removed %d nodes; they stay removed when the subscription updates"), len(nodes))
			if len(picked) > 0 {
				msg += fmt.Sprintf(i18n.T("。手动选了它们的路由组：%s", ". Route groups that picked them by hand: %s"), strings.Join(picked, i18n.T("、", ", ")))
			}
			u.toast(msg)
		}
		return nil
	})
}

// provNodeName is the full name of node name of provider id.
func provNodeName(id, name string) string { return name + core.NodeSep + id }

// provRegionName is a country's name, by its code.
func provRegionName(cc string) string {
	if cc == "" {
		return i18n.T("位置未知", "Unknown location")
	}
	if pl, ok := geo.Country(cc); ok {
		return geo.Display(pl.City)
	}
	return cc
}
