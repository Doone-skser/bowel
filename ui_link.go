package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/nearby"
	"github.com/oboo/moho/internal/provider"
)

// linkAsk is a bowel:// or clash:// link waiting for the user: what it would add, or
// why it can't be taken.
type linkAsk struct {
	open *ui.Signal[bool]
	// asked counts the links asked about: the dialog's content is made
	// again for each, so a link that comes while it shows is the one it
	// names and adds.
	asked *ui.Signal[int]
	link  provider.AddLink
	err   string
	// add adds the subscription once confirmed; nil uses the app's, which
	// is the add bar's.
	add func(ctx context.Context, src string) (ProviderView, error)
}

// onOpenURL takes a bowel:// or clash:// link the system opened Bowel with, at launch
// or while it runs. Any web page can open one, so nothing is added here:
// the window comes up and asks first. On the main thread.
func (a *App) onOpenURL(raw string) {
	if a.leaving || a.isQuitting() {
		return
	}
	if id, ok := skinLinkID(raw); ok {
		log.Println("link: open skin", id)
		if u := a.interfaceUp(); u != nil {
			u.openSkinLink(id) // ui_skin_link.go
		}
		return
	}
	// A Bowel's code, https://bowel.dev/s#<address>, the camera scanned.
	if addr, ok := nearby.ParseLink(raw); ok {
		log.Println("link: send to the Bowel at", addr)
		a.showWindow()
		if u := a.uiRef(); u != nil {
			u.openNearbyLink(addr) // ui_link_nearby.go
		}
		return
	}
	l, err := a.readLink(raw)
	// The link is not logged: a subscription's address carries its token.
	switch {
	case err != nil:
		log.Println("link:", err)
	case l.Kind == provider.LinkPack:
		log.Println("link: import a service pack from", l.Host)
	default:
		log.Println("link: add a subscription from", l.Host)
	}
	a.showWindow()
	if u := a.uiRef(); u != nil {
		u.openAddLink(l, err)
	}
}

// readLink reads a bowel:// link, or a clash:// one where the user lets
// Bowel take them.
func (a *App) readLink(raw string) (provider.AddLink, error) {
	switch {
	case !provider.IsClashLink(raw):
		return provider.ParseAddLink(raw)
	case !a.clashRecord().On:
		return provider.AddLink{}, errClashOff()
	}
	return provider.ParseClashLink(raw)
}

// openAddLink asks about what ParseAddLink read: a service pack goes to
// the pack import's confirmation, the rest to the link dialog.
func (u *UI) openAddLink(l provider.AddLink, err error) {
	if err == nil && l.Kind == provider.LinkPack {
		u.askPack(l.URL)
		return
	}
	u.askLink(l, err)
}

func newLinkAsk() linkAsk { return linkAsk{open: ui.NewSignal(false), asked: ui.NewSignal(0)} }

// askLink opens the dialog for a link.
func (u *UI) askLink(l provider.AddLink, err error) {
	set := func() {
		k := &u.link
		k.link, k.err, k.add = l, "", nil
		if err != nil {
			k.err = err.Error()
		}
		k.asked.Set(k.asked.Peek() + 1)
		k.open.Set(true)
	}
	if u.win == nil {
		set()
		return
	}
	u.win.Update(set)
}

// linkWhere is a subscription's address as the dialog shows it: host and
// path, without the query, which most often holds the token.
func linkWhere(raw string) string {
	s, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(s.Host+s.EscapedPath(), "/")
}

// linkDialog asks before a link opened from outside adds anything. Its
// content is made for each link askLink kept, as it opens or while it
// shows, and adds the link it names.
func (u *UI) linkDialog(p *pal) {
	k := &u.link
	ui.Dialog(k.open, func(panel ui.Element) {
		panel.Key("link-ask")
		ui.DynamicOn(k.asked.Get, func(int) { u.linkAsked(p, panel, k.link, k.err) })
	})
}

// linkAsked is linkDialog's content for l, or for why a link can't be
// taken.
func (u *UI) linkAsked(p *pal, panel ui.Element, l provider.AddLink, why string) {
	k := &u.link
	dialogBox(panel, p, 420, func() {
		if why != "" {
			dialogTitle(p, i18n.T("打不开这个链接", "Can't open this link"))
			ui.Text(why).Style(style.FontSize(textBody), style.TextColor(p.ink2))
			dialogFoot(func() {
				button(p, i18n.T("知道了", "OK"), ctlPlain, ctlM).Key("link-ok").OnClick(func() { k.open.Set(false) })
			})
			return
		}
		dialogTitle(p, i18n.T("添加订阅", "Add a subscription"))
		ui.Textf(i18n.T("一个链接要添加来自 %s 的订阅。", "A link asks to add a subscription from %s."), l.Host).Style(style.FontSize(textBody), style.TextColor(p.ink2))
		ui.Text(linkWhere(l.URL)).Style(style.FontSize(textMeta), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…"))
		if l.Name != "" {
			ui.Textf(i18n.T("添加后叫「%s」，这个名字是链接给的。", "It will be called “%s”, the name the link gives."), l.Name).Style(style.FontSize(textBody), style.TextColor(p.ink2))
		}
		if l.Plain {
			ui.Text(i18n.T("这个地址是 http，没有加密：途经的网络能看到它，也能改动下载的节点。", "This address is http, so it isn't encrypted: networks on the way can see it and change the nodes you download.")).Style(style.FontSize(textBody), style.FontWeight(600), style.TextColor(p.warn))
		}
		ui.Text(i18n.T("网页也能打开这种链接。只在你认得这个来源时添加：添加后 Bowel 会下载它的节点，并按设定自动更新。", "Any web page can open such a link. Add it only if you know this source: Bowel then downloads its nodes and keeps them updated.")).Style(style.FontSize(textBody), style.TextColor(p.ink2))
		dialogFoot(func() {
			button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("link-cancel").OnClick(func() { k.open.Set(false) })
			pill(p, i18n.T("添加", "Add"), true).Key("link-add").AutoFocus().OnClick(func() {
				src, add := l.URL, k.add
				k.open.Set(false)
				u.page.Set("providers")
				if add == nil {
					add = func(ctx context.Context, src string) (ProviderView, error) {
						return u.app.addProviderNamed(ctx, src, l.Name)
					}
				}
				go func() {
					v, err := add(context.Background(), src)
					if err != nil {
						u.toast(err.Error())
						return
					}
					u.toast(fmt.Sprintf(i18n.T("已添加 %s", "Added %s"), v.Name))
				}()
			})
		})
	})
}
