package main

// The marks of 分组规则: what kind of rule a line is, and where a service's
// rules come from. Drawn as icon's are, on a 24 grid with a 1.8 stroke, so
// they sit with the lock and the arrows; muted, the words they stand for
// are their tooltips and what assistive technology reads.

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/routes"
)

var (
	// 域名及子域名: the globe, the domain and all under it.
	suffixIcon = icon(`<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17"/><path d="M12 3.5c2.6 2.4 3.8 5.2 3.8 8.5s-1.2 6.1-3.8 8.5c-2.6-2.4-3.8-5.2-3.8-8.5s1.2-6.1 3.8-8.5z"/>`)
	// 仅此域名: a target, this one and no other.
	domainIcon = icon(`<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="3"/>`)
	// 关键词: a letter, text found anywhere in the name.
	keywordIcon = icon(`<path d="M5.5 6.5h13"/><path d="M12 6.5v12"/><path d="M9 18.5h6"/>`)
	// IP 段: a network.
	ipIcon = icon(`<rect x="9" y="3.5" width="6" height="5" rx="1.2"/><rect x="3.5" y="15.5" width="6" height="5" rx="1.2"/><rect x="14.5" y="15.5" width="6" height="5" rx="1.2"/><path d="M12 8.5v3.5"/><path d="M6.5 15.5V12h11v3.5"/>`)
	// 应用: a window.
	appIcon = icon(`<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M3.5 9h17"/><path d="M6.6 6.8h.01"/><path d="M9.2 6.8h.01"/>`)
	// GeoSite 域名库: layers, a list of many domains.
	geoSiteIcon = icon(`<path d="M12 3.5 3.5 8l8.5 4.5L20.5 8z"/><path d="M3.5 12l8.5 4.5 8.5-4.5"/><path d="M3.5 16l8.5 4.5 8.5-4.5"/>`)
	// GeoIP 地址库: a place.
	geoIPIcon = icon(`<path d="M12 21s-6.5-5.6-6.5-11a6.5 6.5 0 0 1 13 0c0 5.4-6.5 11-6.5 11z"/><circle cx="12" cy="10" r="2.3"/>`)
	// 端口: a plug.
	portIcon = icon(`<path d="M9 3.5v4.5"/><path d="M15 3.5v4.5"/><path d="M6.5 8h11v3a5.5 5.5 0 0 1-11 0z"/><path d="M12 16.5v4"/>`)
	// 自动识别: a spark, the kind worked out from what is typed.
	detectIcon = icon(`<path d="M12 3.5l1.9 5.1 5.1 1.9-5.1 1.9L12 17.5l-1.9-5.1-5.1-1.9 5.1-1.9z"/><path d="M18.5 16v4"/><path d="M16.5 18h4"/>`)

	// A service's source: built in, a rule set's link, the user's own
	// service, and 我添加的.
	builtinIcon = icon(`<path d="M20.5 7.8 12 3.5 3.5 7.8v8.4l8.5 4.3 8.5-4.3z"/><path d="M3.5 7.8 12 12l8.5-4.2"/><path d="M12 12v8.5"/>`)
	ruleSetIcon = icon(`<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>`)
	customIcon  = icon(`<path d="M4.5 19.5h4l10.5-10.5-4-4L4.5 15.5z"/><path d="M13.5 6.5l4 4"/>`)
	mineIcon    = icon(`<circle cx="12" cy="8.5" r="3.8"/><path d="M4.8 20a7.2 7.2 0 0 1 14.4 0"/>`)
)

// kindIcon is the mark of a rule of kind ("" for 自动识别).
func kindIcon(kind string) *ui.SVG {
	switch kind {
	case "":
		return detectIcon
	case routes.KindDomain:
		return domainIcon
	case routes.KindKeyword:
		return keywordIcon
	case routes.KindIP:
		return ipIcon
	case routes.KindApp:
		return appIcon
	case routes.KindGeo:
		return geoSiteIcon
	case routes.KindGeoIP:
		return geoIPIcon
	case routes.KindPort:
		return portIcon
	}
	return suffixIcon
}

// kindMark is a rule's kind in front of it: its mark, the kind in words on
// the pointer and to assistive technology.
func kindMark[C style.ColorValue](col C, kind string) ui.Element {
	name := routes.KindName(kind)
	return ui.Icon(kindIcon(kind)).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(col)).Label(name).Tooltip(name)
}

// serviceSource is where service s's rules come from, as a mark and its
// words: built in, a rule set, the user's own service, or 我添加的.
func serviceSource(s routes.Service) (*ui.SVG, string) {
	switch {
	case s.Builtin:
		return builtinIcon, i18n.T("内置", "Built-in")
	case s.Source != "":
		return ruleSetIcon, i18n.T("规则集", "Rule set")
	case packPart(s):
		return ruleSetIcon, i18n.T("分组包", "Group pack")
	case s.Pack != "":
		return ruleSetIcon, i18n.T("服务包", "Service pack")
	case s.Mine:
		return mineIcon, i18n.T("你在「活动」里加的规则", "Rules you added in Activity")
	}
	return customIcon, i18n.T("自定义", "Custom")
}

// sourceMark is serviceSource as a mark, its words on the pointer.
func sourceMark(col style.Color, s routes.Service, size float32) ui.Element {
	glyph, word := serviceSource(s)
	return ui.Icon(glyph).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.TextColor(col)).Label(word).Tooltip(word)
}

// kindSelect chooses a rule's kind into kind, each kind with its mark, as
// the rules list shows them; changed runs after a choice that changes it.
func kindSelect(p *pal, kind *ui.Signal[string], changed func()) ui.Element {
	return kindPicker(p, kind, false, changed)
}

// kindPicker is kindSelect, or, inline, kindLabel: the label at the start
// of a field, its own part of the field's box, without one of its own.
func kindPicker(p *pal, kind *ui.Signal[string], inline bool, changed func()) ui.Element {
	kinds := routeKinds()
	labels := routeKindLabels()
	// A kind it has no choice for is none.
	ui.Watch(func() bool { return slices.Contains(kinds, kind.Get()) }, func(known, _ bool) {
		if !known {
			kind.Set("")
		}
	})
	name := func(k string) string { return labels[max(0, slices.Index(kinds, k))] }
	b := ui.ButtonBase()
	if inline {
		b.Style(style.Direction(style.Horizontal), style.Align(style.Center), style.NoShrink(true), style.Gap(ctlGap), style.Padding(0, 8, 0, 10),
			style.Background(p.hair2), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.hair),
			style.Pressed(style.Background(p.hair)))
	} else {
		ctlFrame(b, p, ctlPlain, ctlM)
		b.Style(style.Width(140), style.PaddingRight(ctlPadX(ctlM)-2))
	}
	b.Label(i18n.T("匹配方式", "Match"))
	b.Children(func() {
		ui.DynamicOn(kind.Get, func(k string) {
			ui.Icon(kindIcon(k)).Style(style.Width(ctlIcon), style.Height(ctlIcon), style.NoShrink(true), style.TextColor(p.ink2))
		})
		w := p.wordOf(func() string { return name(kind.Get()) }).Style(style.FontSize(ctlFont), style.TextColor(p.ink), style.SingleLine(true))
		if inline {
			w.Style(style.NoWrap(true))
		} else {
			w.Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		}
		chevron(p.mute, false)
	})
	// The system's menu, as every menu here.
	b.Menu(func(m *ui.Menu) {
		now := kind.Peek()
		for _, k := range kinds {
			m.Item(name(k)).Radio(k == now).OnClick(func() {
				if k != kind.Peek() {
					kind.Set(k)
					if changed != nil {
						changed()
					}
				}
			})
		}
	})
	return b
}
