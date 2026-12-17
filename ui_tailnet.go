package main

// 设置 › Tailscale, on Android: the core's own node of a tailnet
// (app_tailnet.go), as the Flutter app's Tailscale page had it — the
// switch, the node's name, control server, MagicDNS domain and auth key,
// logging in through the browser, logging out, logging in by itself with
// the VPN, the subnet routes it accepts (issue 474), and what the core
// said of the node.
//
// The file's name sorts after ui_settings.go and ui_phone_settings.go on
// purpose: its init adds to settingsSections, which ui_settings.go's init
// assigns, and edits settingsGroups after ui_phone_settings.go's.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
)

func init() {
	phonePage("/settings/tailnet", func(u *UI, p *pal, r *ui.Route) {
		u.phoneSettingsPage(p, r, "tailnet")
	})
	if canTailnet {
		tailnetRegister()
		return
	}
	// settingsGroups lists the page for Android: elsewhere there is none.
	for i := range settingsGroups {
		settingsGroups[i].ids = slices.DeleteFunc(slices.Clone(settingsGroups[i].ids), func(id string) bool { return id == "tailnet" })
	}
}

// tailnetRegister adds the page to the settings, after 开发者网络.
func tailnetRegister() {
	if slices.ContainsFunc(settingsSections, func(s settingsSection) bool { return s.id == "tailnet" }) {
		return
	}
	sec := settingsSection{"tailnet", "Tailscale", "Tailscale", tailnetIcon, (*UI).tailnetSection}
	at := len(settingsSections)
	if i := slices.IndexFunc(settingsSections, func(s settingsSection) bool { return s.id == "devnet" }); i >= 0 {
		at = i + 1
	}
	settingsSections = slices.Insert(settingsSections, at, sec)
}

var tailnetIcon = icon(`<circle cx="5" cy="5" r="1.6"/><circle cx="12" cy="5" r="1.6"/><circle cx="19" cy="5" r="1.6"/><circle cx="5" cy="12" r="1.6"/><circle cx="12" cy="12" r="1.6"/><circle cx="19" cy="12" r="1.6"/><circle cx="12" cy="19" r="1.6"/>`)

// tailnetUI is the page's own state; the main thread's alone.
type tailnetUI struct {
	busy    *ui.Signal[bool]   // a login under way
	copy    *ui.Signal[string] // a link to copy, the browser not having opened it
	confirm *ui.Signal[bool]   // 退出登录's sheet (phoneActions)
	logOpen *ui.Signal[bool]   // the log shown whole
}

// tailnetNow is the node as the page shows it: under the settings shown,
// with the core as the snapshot has it, and what the core said of it
// (settingsRedraw). Followed in a binding.
func (u *UI) tailnetNow(t settings.Tailnet) tailnetStatus {
	u.settingsOutside()
	return tailnetStatusOf(t, u.snap.Get().Core.State == "running", tnet.status())
}

// tailnetStateWord says st in a few words.
func tailnetStateWord(st tailnetStatus, coreUp bool) string {
	switch st.State {
	case "off":
		return i18n.T("未开启", "Off")
	case "idle":
		if coreUp {
			return i18n.T("访问 tailnet 时启动", "Starts when the tailnet is used")
		}
		return i18n.T("VPN 开启后可用", "Available once VPN is on")
	case "starting":
		return i18n.T("连接中", "Connecting")
	case "login":
		return i18n.T("需要登录", "Needs login")
	case "on":
		return i18n.T("已登录", "Logged in")
	case "error":
		return i18n.T("出错了", "Failed")
	}
	return ""
}

func (u *UI) tailnetSection(p *pal, _ settings.Settings) {
	c := ui.Current()
	tn := &u.set.tn
	ui.Watch(tn.copy.Get, func(link, _ string) {
		if link == "" {
			return
		}
		c.WriteClipboard(link)
		tn.copy.Set("")
		c.Toast(i18n.T("没有可用的浏览器，链接已复制", "No browser to open it: the link is copied"))
	})
	t := func() settings.Tailnet { return u.shownSettings().Tailnet }
	coreUp := func() bool { return u.snap.Get().Core.State == "running" }
	sectionNote(p, i18n.T("不装官方 App 也能访问 tailnet：100.x 地址和 *.ts.net 名字在所有模式下都走 Bowel 内置的 Tailscale 节点，其余流量照旧。Android 同时只能有一个 VPN，开启前请关掉官方 Tailscale App。",
		"Reach your tailnet without the Tailscale app: 100.x addresses and *.ts.net names go by Bowel's built-in Tailscale node in every mode, and the rest as before. Android allows one VPN at a time, so turn the Tailscale app off first."))
	optGroup(p, "", func() {
		u.optSwitch(p, "tn-on", i18n.T("内置 Tailscale", "Built-in Tailscale"), func() string { return tailnetStateWord(u.tailnetNow(t()), coreUp()) },
			func() bool { return t().On }, func(s *settings.Settings, on bool) { s.Tailnet.On = on })
		optShow(func() bool { return t().On }, func() {
			optRow(p, i18n.T("设备名", "Device name"), i18n.T("留空用 bowel-android。已登录时改名会同步到 tailnet。", "Empty is bowel-android. Renaming while logged in renames it on the tailnet."), func() {
				u.optText(p, "tn-host", i18n.T("设备名", "Device name"), func() string { return t().Hostname }, 170, func(v string) {
					v = strings.TrimSpace(v)
					u.setOpt(func(s *settings.Settings) { s.Tailnet.Hostname = v })
				}, fieldOpts{placeholder: tailnetHostname})
			})
			optWide(p, i18n.T("控制服务器", "Control server"), i18n.T("留空用 Tailscale 官方的服务器。改了会退出登录，之后要在新的服务器上重新登录。", "Empty is Tailscale's own server. Changing it logs out: you then log in anew on the new server."), func() {
				u.optText(p, "tn-control", i18n.T("控制服务器", "Control server"), func() string { return t().ControlURL }, 0, u.tailnetSetControl, fieldOpts{placeholder: "https://headscale.example.com"})
			})
			optShow(func() bool { return t().ControlURL != "" }, func() {
				optWide(p, i18n.T("MagicDNS 域名", "MagicDNS domain"), i18n.T("Headscale 配置里的 base_domain。这个域名下的名字在所有模式下都走内置节点；不填的话只能用 100.x 地址访问。", "Headscale's base_domain. Names under it go by the built-in node in every mode; without it, only 100.x addresses reach the tailnet."), func() {
					u.optText(p, "tn-domain", i18n.T("MagicDNS 域名", "MagicDNS domain"), func() string { return t().Domain }, 0, func(v string) {
						v = strings.TrimSpace(v)
						u.setOpt(func(s *settings.Settings) { s.Tailnet.Domain = v })
					}, fieldOpts{placeholder: "tail.example.com"})
				})
			})
			keyHint := func() string {
				if t().ControlURL != "" {
					return "hskey-auth-…"
				}
				return "tskey-auth-…"
			}
			optWide(p, "Auth key", i18n.T("可选：不用浏览器登录。只在第一次登录时用；之后登录状态保存在 Bowel 里。建议用一次性的 key。", "Optional: log in without a browser. Used only for the first login; after that Bowel keeps the login. A one-off key is best."), func() {
				u.optText(p, "tn-key", "Auth key", func() string { return t().AuthKey }, 0, func(v string) {
					v = strings.TrimSpace(v)
					u.setOpt(func(s *settings.Settings) { s.Tailnet.AuthKey = v })
				}, fieldOpts{hint: keyHint, password: true})
			})
			if !searching() {
				u.tailnetLoginBlock(p)
			}
			u.optSwitch(p, "tn-auto", i18n.T("自动登录", "Log in automatically"), i18n.T("开 VPN 时自动连上 tailnet，不用每次点登录", "Brings the tailnet up with the VPN, so Log in is not needed each time"), func() bool { return t().AutoLogins() }, func(s *settings.Settings, on bool) {
				s.Tailnet.AutoLogin = &on
			})
			u.optSwitch(p, "tn-routes", i18n.T("接受子网路由", "Accept subnet routes"), i18n.T("通过 tailnet 里的子网路由器访问它后面的局域网设备", "Reach the LAN devices behind the tailnet's subnet routers"), func() bool { return t().AcceptRoutes }, func(s *settings.Settings, on bool) {
				s.Tailnet.AcceptRoutes = on
			})
			optSub(p, func() bool { return t().AcceptRoutes }, func() {
				optWide(p, i18n.T("子网", "Subnets"), i18n.T("子网路由器发布、并在后台批准了的 IPv4 网段，如 192.168.50.0/24。Bowel 读不到批准了哪些，所以要在这里填。这些网段在所有模式下都走内置节点，优先于局域网直连；其余流量照旧。", "IPv4 networks the subnet routers advertise and the admin approved, as 192.168.50.0/24. Bowel can't read which were approved, so list them here. They go by the built-in node in every mode, ahead of the LAN's direct connections; the rest goes as before."), func() {
					u.optList(p, "tn-subnets", i18n.T("子网", "Subnets"), func() []string { return t().Subnets }, func(v []string) {
						u.setOpt(func(s *settings.Settings) { s.Tailnet.Subnets = settings.TidySubnets(v) })
					})
				})
			})
			if !searching() {
				u.tailnetLogBlock(p)
			}
		})
	})
}

// tailnetHead is a heading inside the page.
func tailnetHead(p *pal, s string) {
	p.word(s).Style(style.FontSize(textBody), style.FontWeight(500), style.TextColor(p.mute), style.Padding(20, 0, 6, 0))
}

// tailnetLoginBlock is 登录: the link to open when the node waits for one,
// what went wrong, and the buttons; made anew as they change.
func (u *UI) tailnetLoginBlock(p *pal) {
	c := ui.Current()
	tn := &u.set.tn
	type at struct {
		st            tailnetStatus
		own, up, busy bool
	}
	now := func() at {
		t := u.shownSettings().Tailnet
		return at{u.tailnetNow(t), t.ControlURL != "", u.snap.Get().Core.State == "running", tn.busy.Get()}
	}
	tailnetHead(p, i18n.T("登录", "Login"))
	ui.Column().Key("tn-login").Style(style.Gap(8), style.Padding(0, 0, 10, 0), style.BorderColor(p.hair2), ruleB(p)).Children(func() {
		ui.DynamicOn(now, func(k at) {
			st := k.st
			ui.Text(tailnetStateWord(st, k.up)).Style(style.FontSize(textRow), style.FontWeight(600), style.TextColor(p.ink))
			link := st.State == "login" && st.LoginURL != ""
			if link {
				note := i18n.T("在浏览器里打开下面的链接，批准这台设备加入 tailnet。", "Open this link in a browser and approve this device on the tailnet.")
				if k.own {
					note = i18n.T("在浏览器里打开下面的链接，按页面上说的在控制服务器上注册这台设备。", "Open this link in a browser and register this device on the control server as the page says.")
				}
				ui.Text(note).Style(style.FontSize(textBody), style.TextColor(p.mute))
				ui.Text(st.LoginURL).Style(style.FontSize(textBody), style.TextColor(p.ink2), style.Font("SF Mono, Menlo"), style.MaxLines(3), style.Ellipsis("…"))
			}
			if st.State == "error" && st.Error != "" {
				ui.Text(st.Error).Style(style.FontSize(textBody), style.TextColor(p.signal), style.MaxLines(4), style.Ellipsis("…"))
			}
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				switch {
				case link:
					phoneBtn(p, i18n.T("打开登录链接", "Open the login link"), true).Key("tn-open").OnClick(func() { u.tailnetOpen(st.LoginURL) })
					phoneBtn(p, i18n.T("复制链接", "Copy the link"), false).Key("tn-copy").OnClick(func() {
						c.WriteClipboard(st.LoginURL)
						c.Toast(i18n.T("已复制", "Copied"))
					})
				case st.State != "on":
					label := i18n.T("登录", "Log in")
					if k.busy {
						label = i18n.T("正在登录…", "Logging in…")
					}
					b := phoneBtn(p, label, true).Key("tn-login-btn")
					if k.busy {
						b.Disabled(true)
					} else {
						b.OnClick(u.tailnetLogin)
					}
				}
				phoneBtn(p, i18n.T("退出登录", "Log out"), false).Key("tn-logout").OnClick(func() { tn.confirm.Set(true) })
			})
		})
	})
	body := func() string {
		if u.shownSettings().Tailnet.ControlURL != "" {
			return i18n.T("这台设备会忘掉登录状态，下次要重新登录。控制服务器上还留着它，需要的话在那里删除。", "This device forgets its login and will log in anew. It stays on the control server: remove it there if you want.")
		}
		return i18n.T("这台设备会忘掉登录状态，下次要重新登录。在 Tailscale 后台还能看到它，需要的话在那里删除。", "This device forgets its login and will log in anew. It stays in the Tailscale admin console: remove it there if you want.")
	}
	// Made again when the control server is another kind: the sheet's
	// sentence is a value.
	ui.DynamicOn(body, func(body string) {
		phoneActions(p, tn.confirm, i18n.T("退出 Tailscale 登录", "Log out of Tailscale"), body, func() []phoneAction {
			return []phoneAction{{label: i18n.T("退出", "Log out"), danger: true, run: u.tailnetLogout}}
		})
	})
}

// tailnetLogBlock is what the core said of the node, newest last; made
// anew as it says more (settingsRedraw).
func (u *UI) tailnetLogBlock(p *pal) {
	c := ui.Current()
	tn := &u.set.tn
	tailnetHead(p, i18n.T("日志", "Log"))
	type at struct {
		said int
		open bool
	}
	ui.DynamicOn(func() at { return at{u.set.outside.Get(), tn.logOpen.Get()} }, func(k at) {
		lines := tnet.Lines()
		if len(lines) == 0 {
			ui.Text(i18n.T("内核还没有说起 Tailscale 节点", "The core has said nothing of the node yet")).Style(style.FontSize(textBody), style.TextColor(p.mute))
			return
		}
		shown := lines
		if !k.open && len(shown) > 8 {
			shown = shown[len(shown)-8:]
		}
		cardFrame(ui.Column().Key("tn-log"), p).Style(style.Gap(4), style.Padding(10, 12)).Children(func() {
			for i, l := range shown {
				ui.Text(tailnetLogText(l)).Key(i).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.Font("SF Mono, Menlo"), style.MaxLines(4), style.Ellipsis("…"))
			}
		})
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
			if len(lines) > 8 {
				label := i18n.T("显示全部", "Show all")
				if k.open {
					label = i18n.T("只看最近", "Latest only")
				}
				phoneBtn(p, label, false).Key("tn-log-all").OnClick(func() { tn.logOpen.Set(!tn.logOpen.Peek()) })
			}
			phoneBtn(p, i18n.T("复制日志", "Copy the log"), false).Key("tn-log-copy").OnClick(func() {
				c.WriteClipboard(strings.Join(lines, "\n"))
				c.Toast(i18n.T("已复制", "Copied"))
			})
		})
	})
}

// tailnetLogText is a line of the core's as the page shows it: its level
// and what it says of the node.
func tailnetLogText(line string) string {
	level := ""
	if _, rest, ok := strings.Cut(line, "level="); ok {
		level, _, _ = strings.Cut(rest, " ")
	}
	_, msg, ok := strings.Cut(line, "[Tailscale](")
	if !ok {
		return line
	}
	if _, rest, ok := strings.Cut(msg, ") "); ok {
		msg = rest
	}
	msg = strings.TrimSuffix(msg, `"`)
	if level != "" && level != "info" {
		return level + " · " + msg
	}
	return msg
}

// tailnetSetControl changes the control server: another one logs out
// (tailnetMoved), the old node's state then removed.
func (u *UI) tailnetSetControl(v string) {
	v = strings.TrimSpace(v)
	id := newTailnetStateID()
	moved := false
	u.setOptThen(func(s *settings.Settings) {
		was := s.Tailnet
		s.Tailnet.ControlURL = v
		moved = tailnetMoved(was, &s.Tailnet, id)
	}, func() {
		if moved && u.app != nil {
			u.app.tailnetForget(id)
		}
	})
}

// tailnetLogin starts the node and opens the login link it gives.
func (u *UI) tailnetLogin() {
	if u.app == nil {
		return
	}
	if u.snap.Peek().Core.State != "running" {
		u.setToast(i18n.T("先开启 VPN", "Turn the VPN on first"))
		return
	}
	u.set.tn.busy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		d, err := u.app.tailnetLogin(ctx)
		u.settingsUpdate(func() { u.set.tn.busy.Set(false) })
		switch {
		case err != nil:
			u.settingsToast(err.Error())
		case d.LoginURL != "":
			u.tailnetOpen(d.LoginURL)
		case d.State == "on":
			u.settingsToast(i18n.T("已登录", "Logged in"))
		}
	}()
}

// tailnetOpen opens the login link in the browser, or copies it when
// there is none. The login page of a self-hosted server may be http.
func (u *UI) tailnetOpen(link string) {
	go func() {
		if err := openURL(link); err != nil {
			u.settingsUpdate(func() { u.set.tn.copy.Set(link) })
		}
	}()
}

// tailnetLogout forgets the node, as App.tailnetLogout does, through the
// page's own way of changing settings, so that the page shows it at once.
func (u *UI) tailnetLogout() {
	id := newTailnetStateID()
	u.setOptThen(func(s *settings.Settings) { s.Tailnet.AuthKey, s.Tailnet.StateID = "", id }, func() {
		u.app.tailnetForget(id)
		u.settingsToast(i18n.T("已退出登录", "Logged out"))
	})
}
