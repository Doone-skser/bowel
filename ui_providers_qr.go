package main

// Provider's QR codes: 扫码 in the add bar reads one (the camera, the
// screen, a picture or the clipboard) into the add bar, where it shows
// what it will be added as before 添加; a provider's 二维码 shows its
// subscription link or node links as a code to scan, copy or save.

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/qr"
)

// provCopyWord is a provider's copy button.
func provCopyWord(kind string) string {
	if kind == "link" {
		return i18n.T("复制节点链接", "Copy links")
	}
	return i18n.T("复制订阅链接", "Copy link")
}

// provCopyWhat is what the copy button copied, for its toast.
func provCopyWhat(kind string) string {
	if kind == "link" {
		return i18n.T("节点链接", "the node links")
	}
	return i18n.T("订阅链接", "the subscription link")
}

// provShares is whether a provider of kind has a link to share and copy.
func provShares(kind string) bool { return kind == "subscription" || kind == "link" }

// provCopy copies the link or links that share pv, as 分享's copy button
// does, without opening it.
func (u *UI) provCopy(c *ui.Context, pv ProviderView) {
	text, err := u.provShareText(pv.ID)
	if err != nil {
		u.toasts.Update(func(m []string) []string { return append(m, err.Error()) })
		return
	}
	c.Clipboard().SetText(text)
	u.toasts.Update(func(m []string) []string { return append(m, i18n.T("已复制", "Copied ")+provCopyWhat(pv.Kind)) })
}

// provShareText is what shares a provider.
func (u *UI) provShareText(id string) (string, error) {
	switch {
	case u.prov.share != nil:
		return u.prov.share(id)
	case u.app != nil:
		return u.app.providerShare(id)
	}
	return "", errors.New(i18n.T("无法分享", "Cannot share"))
}

// ---- Reading a code ----

// provScanBtn is 扫码: the ways to read a code.
func (u *UI) provScanBtn(p *pal) ui.Element {
	return selectBtn(p, i18n.T("扫码", "Scan QR"), ctlM, false).Key("scan-btn").Menu(u.provScanMenu)
}

// provScanIcon is 扫码 as an icon, in front of the add bar's field.
func (u *UI) provScanIcon(p *pal, h float32) {
	b := ui.ButtonBase().Key("scan").Label(i18n.T("扫码", "Scan QR")).Tooltip(i18n.T("扫码", "Scan QR"))
	col := ctlFrame(b, p, ctlPlain, h)
	b.Style(style.Width(h), style.Padding(0))
	if flat(p) {
		onGround(b, p).Style(style.Width(padPill), style.Padding(0))
	}
	b.Children(func() {
		ui.Icon(scanIcon).Style(style.Width(17), style.Height(17), style.TextColor(col))
	})
	b.Menu(u.provScanMenu)
}

// provScanMenu are the ways to read a code.
func (u *UI) provScanMenu(m *ui.Menu) {
	m.Item(i18n.T("用摄像头扫描", "Scan with the camera")).
		Subtitle(i18n.T("对准手机或纸上的二维码", "Hold up a code on a phone or paper")).OnClick(u.provCameraOpen)
	if !onMobile { // a tablet has no other displays to read
		m.Item(i18n.T("扫描屏幕上的二维码", "Scan the screen")).
			Subtitle(i18n.T("读取所有显示器上露出的二维码，读到的会框出来", "Reads codes in view on every display, and frames the one it read")).OnClick(func() {
			if u.app != nil {
				u.provQRScreen()
			}
		})
	}
	m.Separator()
	m.Item(i18n.T("从图片读取…", "From a picture…")).OnClick(func() {
		if u.app != nil {
			u.provQR(u.app.qrImageFile)
		}
	})
	m.Item(i18n.T("从剪贴板里的图片读取", "From a picture on the clipboard")).OnClick(func() {
		if u.app == nil {
			return
		}
		u.provQR(func(context.Context) (string, error) {
			s, ok, err := u.app.qrClipboard()
			if !ok && err == nil {
				err = errors.New(i18n.T("剪贴板里没有图片", "There is no picture on the clipboard"))
			}
			return s, err
		})
	})
	if onAndroid && !tvMode() {
		u.tvScanMenu(m) // an Android tablet's 从手机发送链接 (ui_tv.go)
	}
}

// provQR reads a code off the main thread and puts what it says in the
// add bar; "" (a canceled dialog) changes nothing.
func (u *UI) provQR(read func(context.Context) (string, error)) {
	u.do(func() error {
		s, err := read(bg())
		if err != nil || s == "" || u.win == nil {
			return err
		}
		u.win.Update(func() { u.provQRRead(s) })
		return nil
	})
}

// provQRScreen reads the codes on the screen and frames where they were,
// so that the user sees which code went into the add bar.
func (u *UI) provQRScreen() {
	u.do(func() error {
		s, spots, err := u.app.qrScreen(bg())
		if u.win == nil {
			return err
		}
		u.win.Update(func() {
			for _, sp := range spots {
				u.qrHintShow(sp, err == nil)
			}
			if err == nil && s != "" {
				u.provQRRead(s)
			}
		})
		return err
	})
}

func (u *UI) provQRRead(s string) {
	if u.takeRuleLink(s) {
		return
	}
	u.provFill(s)
	u.toasts.Update(func(m []string) []string {
		return append(m, i18n.T("已读取二维码，确认后按添加", "QR code read: check it, then Add"))
	})
}

// phoneCamera is a phone's camera reading QR codes by itself, each told to
// onCode on the main thread: show draws its picture where it is called,
// stop ends it. iOS's alone (ui_scan_ios.go); nil where the app reads the
// camera's frames (the desktops) or opens the system's scanner (Android).
// A test sets it.
var phoneCamera func(w *mygo.Window, onCode func(text string)) (show func(), stop func(), err error)

// provCameraOpen opens the camera's dialog and the camera. Frames show
// as they come; every fifth of a second one is searched for a code, and
// the first that reads closes the dialog.
func (u *UI) provCameraOpen() {
	pr := &u.prov
	if phoneCamera != nil && !pr.camOpen.Peek() {
		// iOS: the camera reads the codes, and its picture is the dialog's.
		pr.camGen++
		pr.camFrame.Set(nil)
		pr.camErr.Set("")
		view, stop, err := phoneCamera(u.win, u.provCameraCode)
		if err != nil {
			pr.camErr.Set(err.Error())
		}
		pr.camView, pr.camStop = view, stop
		pr.camOpen.Set(true)
		return
	}
	if u.app == nil || u.win == nil {
		return
	}
	if onAndroid { // no frames to read here: the system's scanner (ui_phone_scan.go)
		u.provScanPhone()
		return
	}
	pr.camGen++
	gen := pr.camGen
	pr.camErr.Set("")
	pr.camFrame.Set(nil)
	pr.camOpen.Set(true)
	go func() {
		cam, err := u.app.openCamera(bg())
		u.win.Update(func() {
			switch {
			case gen != pr.camGen || !pr.camOpen.Peek():
				if cam != nil {
					go cam.Close()
				}
			case err != nil:
				pr.camErr.Set(err.Error())
			default:
				pr.cam = cam
			}
		})
		if err != nil {
			return
		}
		var searched time.Time
		for frame := range cam.Frames() {
			u.win.Update(func() {
				if gen != pr.camGen {
					return
				}
				if b := pr.camFrame.Peek(); b != nil {
					b.Update(frame) // repaints the image showing it
				} else {
					pr.camFrame.Set(ui.NewBitmap(frame))
				}
			})
			if time.Since(searched) < 200*time.Millisecond {
				continue
			}
			searched = time.Now()
			texts, err := qr.Decode(frame)
			if err != nil {
				continue
			}
			s, err := provider.FromQR(texts)
			u.win.Update(func() {
				switch {
				case gen != pr.camGen:
				case err != nil:
					pr.camErr.Set(err.Error()) // a code, but not one of nodes: keep looking
				default:
					pr.camOpen.Set(false)
					u.provQRRead(s)
				}
			})
			if err == nil {
				return
			}
		}
	}()
}

// provCameraCode is a code a phone's camera read (phoneCamera): what is a
// subscription or nodes fills the add bar and closes the dialog; anything
// else is said, and the camera keeps looking.
func (u *UI) provCameraCode(text string) {
	pr := &u.prov
	if !pr.camOpen.Peek() {
		return
	}
	s, err := provider.FromQR([]string{text})
	if err != nil {
		pr.camErr.Set(err.Error())
		return
	}
	pr.camOpen.Set(false)
	u.provQRRead(s)
}

// provCameraClose closes the camera once its dialog has closed.
func (u *UI) provCameraClose() {
	pr := &u.prov
	if stop := pr.camStop; stop != nil {
		pr.camView, pr.camStop = nil, nil
		stop()
	}
	if pr.cam == nil {
		return
	}
	cam := pr.cam
	pr.cam = nil
	pr.camFrame.Set(nil)
	pr.camGen++
	go cam.Close() // stopRunning waits for the camera
}

func (u *UI) provCameraDialog(p *pal) {
	pr := &u.prov
	ui.Watch(pr.camOpen.Get, func(open, _ bool) {
		if !open {
			u.provCameraClose()
		}
	})
	ui.Dialog(pr.camOpen, func(panel ui.Element) {
		panel.Key("camera")
		w := dialogW(520)
		ui.Column().Style(style.Gap(12), style.Width(w)).Children(func() {
			dialogTitle(p, i18n.T("用摄像头扫描二维码", "Scan a QR code with the camera"))
			ui.Box().Style(style.Width(w), style.Height(func() float32 { return w() * 292 / 520 }), style.Radius(p.r(radiusCard)), style.Background(style.Hex("#000000")), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				if phoneCamera != nil { // fixed for the process: the camera's own picture, as it is opened
					ui.DynamicOn(pr.camOpen.Get, func(open bool) {
						if view := pr.camView; open && view != nil {
							view()
							ui.Box().Style(style.Width(180), style.Height(180), style.Radius(p.r(radiusLarge)), style.BorderWidth(2), style.BorderColor(style.RGBA(255, 255, 255, .85)))
						}
					})
					return
				}
				ui.Show(func() bool { return pr.camFrame.Get() != nil }, func() {
					// Mirrored, as a mirror shows you: the code moves the way
					// your hand does. It is read as the camera sees it.
					ui.Image(func() ui.ImageSource { return pr.camFrame.Get() }).Fit(ui.Cover).
						Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.ScaleX(-1))
					ui.Box().Style(style.Width(180), style.Height(180), style.Radius(p.r(radiusLarge)), style.BorderWidth(2), style.BorderColor(style.RGBA(255, 255, 255, .85)))
				}, func() {
					ui.Show(func() bool { return pr.camErr.Get() == "" }, func() {
						ui.Text(i18n.T("正在打开摄像头…", "Opening the camera…")).Style(style.FontSize(textBody), style.TextColor(style.RGBA(255, 255, 255, .7)))
					})
				})
			})
			failed := func() bool { return pr.camErr.Get() != "" }
			ui.Text(func() string {
				if e := pr.camErr.Get(); e != "" {
					return e
				}
				if phoneCamera != nil {
					// The camera's plugin shows nothing, and says nothing, when it is refused.
					return i18n.T("把二维码放进框里，读到后会填入添加栏。没有画面的话，在系统设置里允许 Bowel 使用相机", "Hold the code in the frame: once read, it goes into the add bar. With no picture, allow Bowel the camera in the system's Settings")
				}
				return i18n.T("把二维码放进框里，读到后会填入添加栏", "Hold the code in the frame: once read, it goes into the add bar")
			}).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.When(failed, style.TextColor(p.warn)))
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("cam-cancel").OnClick(func() { pr.camOpen.Set(false) })
			})
		})
	})
}

// ---- Where a code on the screen was ----

// qrHint is a display's frames around the codes read off it, shown for a
// moment over everything, the mouse going through.
type qrHint struct {
	spots qrSpots
	ok    bool // the codes were nodes: they went into the add bar
	shown *ui.Signal[bool]
}

const (
	qrHintIn   = 280 * time.Millisecond
	qrHintStay = 1800 * time.Millisecond
	qrHintOut  = 320 * time.Millisecond
)

// qrHintShow frames the codes on one display: a panel over all apps, the
// size of the display, that fades in, stays and fades out. Main thread.
func (u *UI) qrHintShow(sp qrSpots, ok bool) {
	if u.app == nil {
		return
	}
	h := &qrHint{spots: sp, ok: ok, shown: ui.NewSignal(false)}
	b := sp.Display
	look := ui.Untrack(u.shownSettings)
	var w *mygo.Window
	w = mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("二维码位置", "Where the code is"), X: b.X, Y: b.Y, Width: b.Width, Height: b.Height,
		Frameless: true, Transparent: true, Panel: true, Hidden: true,
		DisableShadow: true, DisableResize: true, DisableMove: true, SkipTaskbar: true,
		Content: ui.View(func() {
			useLook(look)
			u.qrHintView(h)
		}),
	})
	w.SetBounds(b) // X and Y of zero would center it
	w.SetIgnoreMouseEvents(true)
	w.ShowInactive()
	// The first frame draws it faded out; from there it fades in.
	time.AfterFunc(30*time.Millisecond, func() { w.Update(func() { h.shown.Set(true) }) })
	time.AfterFunc(qrHintIn+qrHintStay, func() { w.Update(func() { h.shown.Set(false) }) })
	time.AfterFunc(qrHintIn+qrHintStay+qrHintOut, w.Close)
}

// qrHintView dims the display but for the code, and frames it with the
// accent; one word above it says what became of it. The look is the one
// drawn next (useLook).
func (u *UI) qrHintView(h *qrHint) {
	c := ui.Current()
	c.DisableAnimations()
	p := palette()
	c.Root().Style(style.Background(style.Transparent))
	a := ui.AnimateTo(func() float32 {
		if h.shown.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: qrHintIn})
	edge, ink := p.accent, p.onAccent
	word := i18n.T("已读取这个二维码", "Read this code")
	if !h.ok {
		edge, ink, word = p.warn, style.Hex("#ffffff"), i18n.T("读到了，但不是节点二维码", "Read, but not a code of nodes")
	}
	rs := h.spots.Rects
	ui.Box().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Opacity(a.Get)).Children(func() {
		for i, r := range rs {
			x, y, w, hh := float32(r.X), float32(r.Y), float32(r.Width), float32(r.Height)
			const pad = 10
			if len(rs) == 1 {
				// A shadow wide enough to cover the display dims all but the code.
				ui.Box().Key(i).Style(style.Position(style.Absolute), style.Left(x-pad), style.Top(y-pad), style.Width(w+2*pad), style.Height(hh+2*pad), style.Radius(p.r(radiusLarge)),
					style.Shadow(style.BoxShadow{Spread: 6000, Color: style.RGBA(0, 0, 0, .32)}))
			}
			ui.Box().Key(100+i).Style(style.Position(style.Absolute), style.Left(x-pad), style.Top(y-pad), style.Width(w+2*pad), style.Height(hh+2*pad), style.Radius(p.r(radiusLarge)),
				style.BorderWidth(3), style.BorderColor(edge), style.Shadow(style.BoxShadow{Blur: 22, Spread: 2, Color: edge.Alpha(.55)}),
				style.Origin(.5, .5), style.Scale(func() float32 { return 1.18 - .18*a.Get() })) // closes in on the code as it shows
			ty := y - pad - 38
			if ty < 8 {
				ty = y + hh + pad + 10 // no room above: below
			}
			ui.Row().Key(200+i).Style(style.Position(style.Absolute), style.Left(x-pad), style.Top(ty), style.Height(30), style.Padding(0, 13), style.Radius(p.r(radiusPill)), style.Align(style.Center), style.Gap(6),
				style.Background(edge), style.Shadow(shadowPop)).Children(func() {
				ui.Text(word).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(ink), style.MaxLines(1))
			})
		}
	})
}

// ---- Sharing a provider ----

// provShareOpen makes a provider's code and opens the share dialog.
func (u *UI) provShareOpen(id string) {
	pr := &u.prov
	pr.shareID, pr.shareErr = id, ""
	pr.shareText, pr.shareCode, pr.shareBmp = "", nil, nil
	defer pr.shareOpen.Set(true)
	text, err := u.provShareText(id)
	if err != nil {
		pr.shareErr = err.Error()
		return
	}
	pr.shareText = text
	code, err := qr.Encode(text)
	if err != nil {
		pr.shareErr = err.Error()
		return
	}
	pr.shareCode, pr.shareBmp = code, ui.NewBitmap(code).Pixelated()
}

func (u *UI) provShareDialog(p *pal) {
	c := ui.Current()
	pr := &u.prov
	ui.Watch(pr.shareOpen.Get, func(open, _ bool) {
		if !open {
			pr.shareBmp, pr.shareCode, pr.shareText = nil, nil, "" // the link is a secret: keep it no longer
		}
	})
	ui.Dialog(pr.shareOpen, func(panel ui.Element) {
		panel.Key("share")
		// Made as it opens, for the provider provShareOpen made it for.
		id, text, code, bmp, fail := pr.shareID, pr.shareText, pr.shareCode, pr.shareBmp, pr.shareErr
		pv := provByID(u.snap.Peek().Providers, id)
		kind, name := pv.Kind, pv.Name
		dialogBox(panel, p, 340, func() {
			dialogTitle(p, name)
			ui.Text(provKindWord(kind)).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			if bmp != nil {
				// Black on white in either theme, as scanners expect.
				ui.Box().Style(style.Width(264), style.Height(264), style.Radius(p.r(radiusCard)), style.Background(style.Hex("#ffffff"))).Children(func() {
					ui.Image(bmp).Style(style.Width(style.Fill), style.Height(style.Fill)).Label(i18n.T("二维码", "QR code"))
				})
				ui.Text(i18n.T("用 Bowel、Clash Meta、Shadowrocket 等扫码添加", "Scan it with Bowel, Clash Meta, Shadowrocket, …")).Style(style.FontSize(textMeta), style.TextColor(p.mute))
			}
			if fail != "" {
				ui.Text(fail).Style(style.FontSize(textBody), style.TextColor(p.warn), style.Padding(20, 0))
			}
			if text != "" {
				ui.Text(text).Style(style.Font("SF Mono, Menlo"), style.FontSize(textLabel), style.TextColor(p.ink2), style.MaxLines(3), style.AlignSelf(style.Stretch)).Selectable()
			}
			dialogFoot(func() {
				if text != "" {
					button(p, provCopyWord(kind), ctlPlain, ctlM).Key("share-copy").OnClick(func() {
						c.Clipboard().SetText(text)
						u.toasts.Update(func(m []string) []string { return append(m, i18n.T("已复制", "Copied ")+provCopyWhat(kind)) })
					})
				}
				if code != nil {
					button(p, i18n.T("存储图片…", "Save image…"), ctlPlain, ctlM).Key("share-save").OnClick(func() {
						if u.app != nil {
							u.do(func() error { return u.app.saveQR(bg(), name, code) })
						}
					})
				}
				ui.Box().Style(style.Grow(1))
				button(p, i18n.T("完成", "Done"), ctlPlain, ctlM).Key("share-done").OnClick(func() { pr.shareOpen.Set(false) })
			}).Style(style.AlignSelf(style.Stretch))
		}).Style(style.Align(style.Center))
	})
}
