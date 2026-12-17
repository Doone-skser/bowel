package main

// Composite nodes in Provider (#152): 复合节点… next to the add bar opens a
// dialog that makes one of a landing (a link pasted in, or another
// provider's node) and an entry (one node of a provider, or its fastest).
// A composite node's row says what it is made of and which entry it goes
// out through now, and opens to the same dialog to change it.

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
)

// chainForm is the composite node dialog's state.
type chainForm struct {
	open      *ui.Signal[bool]
	id        string             // the composite node changed, "" for a new one
	from      *ui.Signal[string] // the landing's provider, "" for a link pasted in
	link      *ui.Signal[string]
	landing   *ui.Signal[string] // the landing node's name in from's file
	entryFrom *ui.Signal[string]
	entry     *ui.Signal[string] // the entry node's name; "" the fastest
	hadLink   bool               // the node changed has a link pasted in: left empty, it stays
	linkKind  string             // and that link's kind (ss, hysteria2, …)
	err       *ui.Signal[string]
}

func newChainForm() chainForm {
	return chainForm{open: ui.NewSignal(false), from: ui.NewSignal(""), link: ui.NewSignal(""), landing: ui.NewSignal(""),
		entryFrom: ui.NewSignal(""), entry: ui.NewSignal(""), err: ui.NewSignal("")}
}

// chainSegments are the providers a composite node can take a segment
// from: plain ones that are on and have nodes, by id, and their nodes.
// Those only the core has read (FromConfig) are none of them.
func chainSegments(snap Snapshot) (ids []string, nodes map[string][]NodeView) {
	nodes = map[string][]NodeView{}
	for _, n := range snap.Nodes {
		if !n.FromConfig {
			nodes[n.Provider] = append(nodes[n.Provider], n)
		}
	}
	for _, pv := range snap.Providers {
		if pv.Chain == nil && pv.Enabled && len(nodes[pv.ID]) > 0 {
			ids = append(ids, pv.ID)
		}
	}
	return ids, nodes
}

// provChainOpen opens the dialog: for composite node pv, or with pv nil
// for a new one, whose entry is the fastest of the first subscription.
func (u *UI) provChainOpen(pv *ProviderView) {
	f := &u.prov.chain
	id, from, landing, entryFrom, entry := "", "", "", "", ""
	f.hadLink, f.linkKind = false, ""
	if pv != nil && pv.Chain != nil {
		ch := pv.Chain
		id, from, landing, entryFrom, entry = pv.ID, ch.LandingFrom, ch.Landing, ch.EntryFrom, ch.Entry
		f.hadLink = ch.LandingFrom == ""
		if f.hadLink {
			f.linkKind = ch.LandingKind
		}
	} else {
		snap := u.snap.Peek()
		ids, _ := chainSegments(snap)
		for _, id := range ids {
			if provByID(snap.Providers, id).Kind == "subscription" {
				entryFrom = id
				break
			}
		}
		if entryFrom == "" && len(ids) > 0 {
			entryFrom = ids[0]
		}
	}
	f.id = id
	f.from.Set(from)
	f.link.Set("")
	f.landing.Set(landing)
	f.entryFrom.Set(entryFrom)
	f.entry.Set(entry)
	f.err.Set("")
	f.open.Set(true)
}

// providerView is the provider id as the snapshot has it; read in a
// binding, it follows it.
func (u *UI) providerView(id string) ProviderView {
	return provByID(u.snap.Get().Providers, id)
}

// provByID is the provider id of ps, the zero one if none is.
func provByID(ps []ProviderView, id string) ProviderView {
	for _, pv := range ps {
		if pv.ID == id {
			return pv
		}
	}
	return ProviderView{}
}

// provChainBtn is 复合节点…, which opens the dialog for a new one.
func (u *UI) provChainBtn(p *pal, h float32) {
	onGround(button(p, i18n.T("创建复合节点…", "Create composite node…"), ctlPlain, h), p).Key("chain-new").
		Tooltip(i18n.T("先经过一个节点（入口），再从另一个节点（落地）出去", "Go through one node (the entry), then out by another (the landing)")).
		OnClick(func() { u.provChainOpen(nil) })
}

// chainLine is what composite node ch is made of, in a line.
func chainLine(ch *ChainView) string {
	entry := i18n.T("自动最快", "fastest")
	if ch.Entry != "" {
		entry = ch.Entry
	}
	return fmt.Sprintf(i18n.T("入口 %s · %s → 落地 %s", "Entry %s · %s → landing %s"), ch.EntryName, entry, ch.Landing)
}

// provChainCell is a composite node row's column where a subscription's
// usage goes: the entry it goes out through now.
func provChainCell(p *pal, pv ProviderView, nodes []NodeView) {
	ui.Column().Style(s.Width(172), s.Gap(4)).Children(func() {
		ui.Text(i18n.T("当前入口", "Current entry")).Style(s.FontSize(textLabel), s.TextColor(p.mute))
		now := "—"
		for _, n := range nodes {
			if n.Entry != "" {
				now = n.Entry
			}
		}
		ui.Text(now).Style(s.FontSize(textMeta), s.FontWeight(600), s.TextColor(p.ink), s.MaxLines(1)).
			Tooltip(i18n.T("新连接从这个节点进；已经打开的连接还走它们打开时的入口", "New connections go in by this node; open ones keep the entry they were opened with"))
	})
}

// chainSelect is one of the dialog's selects: vals, read as words, into
// cur. A value of cur none of them shows as —.
func chainSelect(p *pal, key, label string, cur *ui.Signal[string], vals, words []string) {
	shown := func() string {
		if i := slices.Index(vals, cur.Get()); i >= 0 {
			return words[i]
		}
		return "—"
	}
	// The system's menu scrolls a subscription's many nodes itself.
	selectBtn(p, shown, ctlM, false).Key(key).Label(label).
		Menu(func(m *ui.Menu) { radioItems(m, cur, vals, words) })
}

// chainNodeOpts are a provider's nodes for a select: their names in its
// file, read as people read them.
func chainNodeOpts(nodes []NodeView) (vals, words []string) {
	for _, n := range nodes {
		vals = append(vals, display(n.Name))
		words = append(words, n.Display)
	}
	return vals, words
}

// chainLandingKind is the kind of the landing the form has: the link's
// scheme, or the chosen node's type. It follows the form.
func chainLandingKind(f *chainForm, nodes map[string][]NodeView) string {
	from, link := f.from.Get(), strings.TrimSpace(f.link.Get())
	if from == "" {
		if link == "" && f.hadLink {
			return f.linkKind // the link it has stays
		}
		scheme, _, ok := strings.Cut(link, "://")
		if !ok {
			return ""
		}
		return strings.ToLower(scheme)
	}
	landing := f.landing.Get()
	for _, n := range nodes[from] {
		if display(n.Name) == landing {
			return strings.ToLower(n.Type)
		}
	}
	return ""
}

// chainNote is what the form says of UDP through its entry, "" for
// nothing: a landing that goes by UDP alone needs an entry that carries
// it, and through an entry that doesn't, UDP gets nowhere. It follows the
// form, read in a binding.
func chainNote(f *chainForm, nodes map[string][]NodeView) (string, bool) {
	kind := chainLandingKind(f, nodes)
	udpOnly := provider.AllUDP(kind)
	entry := f.entry.Get()
	if entry == "" {
		if udpOnly {
			return fmt.Sprintf(i18n.T("%s 落地只走 UDP：只在支持 UDP 的节点里选最快的", "A %s landing goes by UDP alone: the fastest is picked among the nodes that carry UDP"), kind), false
		}
		return "", false
	}
	for _, n := range nodes[f.entryFrom.Get()] {
		if display(n.Name) != entry || n.UDP {
			continue
		}
		if udpOnly {
			return fmt.Sprintf(i18n.T("这个入口不支持 UDP，而 %s 落地只走 UDP：这样什么都连不上", "This entry doesn't carry UDP, and a %s landing goes by UDP alone: nothing would get through"), kind), true
		}
		return i18n.T("这个入口不支持 UDP：游戏、语音通话这类 UDP 流量会走不通", "This entry doesn't carry UDP: games, calls and other UDP traffic won't get through"), false
	}
	return "", false
}

// provChainDialog is the dialog that makes or changes a composite node.
func (u *UI) provChainDialog(p *pal) {
	f := &u.prov.chain
	ui.Dialog(f.open, func(panel ui.Element) {
		panel.Key("chain")
		// Made as it opens, of the providers there are then.
		id := f.id
		ids, nodes := chainSegments(u.snap.Peek())
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = ui.Untrack(func() string { return u.providerName(id) })
		}
		dialogBox(panel, p, 420, func() {
			title := i18n.T("新建复合节点", "New composite node")
			if id != "" {
				title = i18n.T("修改复合节点", "Change composite node")
			}
			dialogTitle(p, title)
			ui.Text(i18n.T("先连上入口，再从落地节点出去。落地节点在国内直连不上，或者想用自己的家宽、VPS 当出口时用。之后它和别的节点一样，可以选、可以放进路由组。",
				"Connects to the entry first, then goes out by the landing node: for a landing you can't reach directly, or your own home line or VPS as the exit. After that it's a node like any other, to pick or put in a route group.")).
				Style(s.FontSize(textMeta), s.TextColor(p.mute))

			section := func(name string) {
				ui.Text(name).Style(s.FontSize(textLabel), s.FontWeight(600), s.LetterSpacing(trackLabel), s.TextColor(p.mute), s.Margin(4, 0, -6, 0))
			}

			section(i18n.T("落地", "LANDING"))
			chainSelect(p, "chain-from", i18n.T("落地从哪来", "Where the landing comes from"), f.from,
				append([]string{""}, ids...), append([]string{i18n.T("粘贴一条节点链接", "Paste a node link")}, names...))
			// A provider chosen for the landing starts at its first node.
			ui.Watch(f.from.Get, func(from, _ string) {
				vals, _ := chainNodeOpts(nodes[from])
				if from != "" && !slices.Contains(vals, f.landing.Peek()) && len(vals) > 0 {
					f.landing.Set(vals[0])
				}
			})
			ui.DynamicOn(f.from.Get, func(from string) {
				if from == "" {
					hint := i18n.T("落地节点的链接：ss://、vmess://、trojan://、hysteria2:// …", "The landing node's link: ss://, vmess://, trojan://, hysteria2:// …")
					if f.hadLink {
						hint = i18n.T("留空就用原来的链接", "Leave it empty to keep the link it has")
					}
					in := ui.TextAreaBase(f.link).Lines(1, 3).Placeholder(hint).Key("chain-link").Label(i18n.T("落地节点链接", "Landing node link")).
						Style(s.Padding(8, 10), s.Radius(p.r(ctlR)), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.hair), s.FontSize(ctlFont)).FocusRing(false)
					fieldState(in, p)
					return
				}
				vals, words := chainNodeOpts(nodes[from])
				chainSelect(p, "chain-landing", i18n.T("落地节点", "Landing node"), f.landing, vals, words)
			})

			section(i18n.T("入口", "ENTRY"))
			if len(ids) == 0 {
				ui.Text(i18n.T("还没有可以当入口的节点：先添加一个订阅", "No node to be the entry yet: add a subscription first")).Style(s.FontSize(textMeta), s.TextColor(p.warn))
			} else {
				chainSelect(p, "chain-entry-from", i18n.T("入口在哪个提供商", "The entry's provider"), f.entryFrom, ids, names)
				// Another provider for the entry starts at its fastest; an
				// entry that is gone is too.
				opened := true
				ui.Watch(f.entryFrom.Get, func(from, _ string) {
					if !slices.Contains(ids, from) {
						opened = false
						f.entryFrom.Set(ids[0])
						f.entry.Set("")
						return
					}
					vals, _ := chainNodeOpts(nodes[from])
					if e := f.entry.Peek(); !opened || e != "" && !slices.Contains(vals, e) {
						f.entry.Set("")
					}
					opened = false
				})
				ui.DynamicOn(f.entryFrom.Get, func(from string) {
					vals, words := chainNodeOpts(nodes[from])
					chainSelect(p, "chain-entry", i18n.T("入口节点", "Entry node"), f.entry,
						append([]string{""}, vals...), append([]string{i18n.T("自动选最快的节点（推荐）", "The fastest node, picked by itself (recommended)")}, words...))
				})
			}
			type noted struct {
				note string
				bad  bool
			}
			ui.DynamicOn(func() noted { n, bad := chainNote(f, nodes); return noted{n, bad} }, func(n noted) {
				if n.note == "" {
					return
				}
				col := p.mute
				if n.bad {
					col = p.warn
				}
				ui.Text(n.note).Style(s.FontSize(textMeta), s.TextColor(col))
			})
			ui.Show(func() bool { return f.err.Get() != "" }, func() {
				ui.Text(f.err.Get).Style(s.FontSize(textMeta), s.TextColor(p.signal))
			})

			busy := func() bool { return u.pending("add") || id != "" && u.pending("provider:"+id) }
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("chain-cancel").OnClick(func() { f.open.Set(false) })
				label := i18n.T("创建", "Create")
				if id != "" {
					label = i18n.T("保存", "Save")
				}
				ui.DynamicOn(busy, func(busy bool) {
					b := ui.ButtonBase().Key("chain-ok").Label(label)
					fg := ctlFrame(b, p, ctlPrimary, ctlM)
					switch {
					case busy:
						b.Disabled(true).DimDisabled(false).Busy(true)
					case len(ids) == 0:
						fg = ctlOff(b, p)
					}
					b.OnClick(func() {
						if len(ids) > 0 && !busy {
							u.provChainSubmit()
						}
					}).Children(func() { shimmer(ctlWord(p, label, fg, 600), busy, p) })
				})
			})
		})
	})
}

// provChainSubmit makes or changes the composite node the dialog has.
func (u *UI) provChainSubmit() {
	f := &u.prov.chain
	ch := provider.Chain{LandingFrom: f.from.Peek(), EntryFrom: f.entryFrom.Peek(), Entry: f.entry.Peek()}
	if ch.LandingFrom != "" {
		ch.Landing = f.landing.Peek()
	}
	id, link := f.id, f.link.Peek()
	if u.app == nil {
		return
	}
	go func() {
		var err error
		if id == "" {
			var pv ProviderView
			pv, err = u.app.addComposite(ch, link)
			id = pv.ID
		} else {
			err = u.app.editComposite(id, ch, link)
		}
		if u.win == nil {
			return
		}
		u.win.Update(func() {
			if err != nil {
				f.err.Set(err.Error())
				return
			}
			f.open.Set(false)
			f.link.Set("") // a link may hold a password: keep it no longer
			u.prov.open.Set(id)
		})
	}()
}

// provTestTip says what 测速 tests on a provider's row.
func provTestTip(pv ProviderView) string {
	if pv.Chain != nil {
		return i18n.T("测经过入口到落地的延迟", "Test the delay through the entry to the landing")
	}
	return i18n.T("测这个来源每个节点的 Ping 和延迟", "Test the ping and delay of every node of this source")
}
