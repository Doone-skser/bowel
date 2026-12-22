package main

// The test URL of a group of a provider's own routing, over its members, and
// the dialog that changes it (app_imported_url.go).

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
)

// importedNamed is group name of the config in use. Read in a binding, it
// follows the snapshot.
func (u *UI) importedNamed(name string) (GroupView, bool) {
	return importedIn(u.snap.Get().config(), RouteView{Group: name})
}

// groupURLRow says what group name is tested against, with the test and the
// way to change it.
func (u *UI) groupURLRow(p *pal, name string) {
	ui.Show(func() bool { _, ok := u.importedNamed(name); return ok }, func() {
		ui.Row().Key("test-url").Style(s.Gap(space2), s.Align(s.Center), s.Padding(4, 10, 8, 10), s.NoShrink(true)).Children(func() {
			ui.Text(i18n.T("测速地址", "Test URL")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
			url := func() string {
				if g, _ := u.importedNamed(name); g.TestURL != "" {
					return g.TestURL
				}
				return i18n.T("默认", "default")
			}
			ui.Text(url).Style(s.FontSize(textMeta), s.TextColor(p.ink2), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0)).Tooltip(url)
			ui.DynamicOn(func() bool { return u.pending("test-group:" + name) }, func(busy bool) {
				label := i18n.T("测速", "Test")
				if busy {
					label = i18n.T("测速中…", "Testing…")
				}
				btn(p, label).Key("test-group").Style(s.NoShrink(true)).Disabled(busy).OnClick(func() {
					if u.app != nil {
						u.do(func() error { return u.app.testGroup(bg(), name) })
					}
				})
			})
			btn(p, i18n.T("修改…", "Change…")).Key("change-url").Style(s.NoShrink(true)).OnClick(func() { u.groupURLOpen(name) })
		})
	})
}

func (u *UI) groupURLOpen(name string) {
	st := &u.routes
	g, _ := importedIn(u.snap.Peek().config(), RouteView{Group: name})
	st.urlOf.Set(name)
	st.urlNew.Set(g.TestURL)
	st.urlErr.Set("")
	st.urlOpen.Set(true)
}

// groupURLDialog is where the test URL of the group it was opened for is
// typed. It is tried before it is saved, and the dialog stays while it is.
func (u *UI) groupURLDialog(p *pal) {
	st := &u.routes
	ui.Dialog(st.urlOpen, func(panel ui.Element) {
		panel.Key("group-url")
		name := st.urlOf.Peek()
		g, _ := importedIn(u.snap.Peek().config(), RouteView{Group: name})
		busy := func() bool { return u.pending("group-url:" + name) }
		save := func(url string) {
			if u.app == nil || ui.Untrack(busy) {
				return
			}
			st.urlErr.Set("")
			go func() {
				err := u.app.setGroupURL(name, url)
				if u.win == nil {
					return
				}
				u.win.Update(func() {
					if st.urlOf.Peek() != name {
						return // closed, and open for another by now
					}
					if err != nil {
						st.urlErr.Set(err.Error())
						return
					}
					st.urlOpen.Set(false)
				})
			}()
		}
		typed := func() { // empty is not a way back: 恢复默认 is
			if strings.TrimSpace(st.urlNew.Peek()) != "" {
				save(st.urlNew.Peek())
			}
		}
		dialogBox(panel, p, 440, func() {
			dialogTitle(p, fmt.Sprintf(i18n.T("%s 的测速地址", "Test URL of %s"), name))
			text := i18n.T("填一个这个组的节点能访问的网址，收到任何 HTTP 响应都算连通。只影响这个组，不会改动配置文件。", "Enter an address this group's nodes can reach. Any HTTP response counts as up. It applies to this group only, and the config file isn't changed.")
			if g.Kind != "select" {
				text += i18n.T("内核在这个组里选节点时也按它测。", " The core also goes by it when it chooses this group's node.")
			}
			dialogText(p, text)
			label := i18n.T("网址，比如 http://10.0.0.2/", "An address, like http://10.0.0.2/")
			ctlField(ui.TextInput(st.urlNew).Placeholder(label).OnSubmit(typed).Key("group-url-new").Label(label), p, ctlM)
			ui.Show(func() bool { return st.urlErr.Get() != "" }, func() {
				ui.Text(st.urlErr).Style(s.FontSize(textMeta), s.TextColor(p.warn))
			})
			dialogFoot(func() {
				if g.TestURL != "" {
					button(p, i18n.T("恢复默认", "Reset"), ctlPlain, ctlM).Key("url-reset").Disabled(busy).OnClick(func() { save("") })
				}
				ui.Box().Style(s.Grow(1))
				ui.Show(busy, func() {
					ui.Text(i18n.T("测试中…", "Trying…")).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.NoWrap(true))
				})
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("url-no").OnClick(func() { st.urlOpen.Set(false) })
				button(p, i18n.T("保存", "Save"), ctlPrimary, ctlM).Key("url-yes").Disabled(func() bool { return busy() || strings.TrimSpace(st.urlNew.Get()) == "" }).OnClick(typed)
			})
		})
	})
}
