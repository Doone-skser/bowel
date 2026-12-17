package main

// 设置 > 开发者网络: what stays off the proxy, and what was found of this
// machine's networks.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/settings"
)

func (u *UI) devnetSection(p *pal, s settings.Settings) {
	sectionNote(p, i18n.T("让本地开发、局域网、容器、Tailscale 和公司 VPN 不受代理影响", "Keeps local development, the LAN, containers, Tailscale and company VPNs clear of the proxy"))
	dev := func() DevNet { return u.snap.Get().Dev }
	optGroup(p, "", func() {
		u.optSwitch(p, "devnet", i18n.T("自动放行开发者网络", "Keep developer networks direct"), i18n.T("全局模式下也生效；你自己写的规则优先", "Works in global mode too; your own rules come first"), func() bool { return !u.shownSettings().DevOff },
			func(s *settings.Settings, on bool) { s.DevOff = !on })

		ui.For(func() []string { return dev().Warnings }, func(w string) string { return w }, func(w string) {
			ui.Text(w).Style(style.FontSize(textMeta), style.TextColor(p.accentLine), style.Padding(9, 0, 0, 0))
		})
	})
	optGroup(p, phoneSays(i18n.T("这台 Mac 上的网络", "Networks on this Mac")), func() {
		devFact(p, "Tailscale", i18n.T("每 20 秒看一次，变了自动更新", "Checked every 20 seconds and updated as it changes"), func() string { return tailscaleWord(dev().Env.Tailscale) })
		ui.Show(func() bool {
			ts := dev().Env.Tailscale
			return ts.Iface != "" || ts.MagicDNS || ts.DNSKnown
		}, func() {
			// What to do about it is the warning's, shown under TUN only.
			devFact(p, "Tailscale MagicDNS", func() string {
				ts := dev().Env.Tailscale
				switch {
				case ts.AcceptDNS:
					return i18n.T("Tailscale 接管着系统 DNS（Use Tailscale DNS）", "Tailscale is taking over system DNS (Use Tailscale DNS)")
				case ts.DNSKnown:
					return i18n.T("未接管系统 DNS，MagicDNS 由 Bowel 经 Tailscale 网卡解析", "System DNS untouched; Bowel routes MagicDNS lookups through Tailscale")
				}
				return i18n.T("读不到 Tailscale 的 DNS 设置", "Tailscale's DNS settings can't be read")
			}, func() string { return tailscaleMagicDNSWord(dev().Env.Tailscale) })
		})
		ui.Show(func() bool { return len(dev().Env.Tailscale.SplitDNS) > 0 }, func() {
			devFact(p, "Tailscale Split DNS", func() string {
				cur := u.shownSettings()
				if cur.DevOff || slices.Contains(cur.DevOffScenarios, devnet.Mesh) {
					return i18n.T("从 Tailscale 探测到的 Split DNS（Tailscale 和组网场景已关闭）", "Split DNS detected from Tailscale (Tailscale and mesh networks scenario is off)")
				}
				return i18n.T("从 Tailscale 探测到的 Split DNS，已自动生成 DNS 分流", "Split DNS detected from Tailscale; DNS routing rules generated automatically")
			}, func() string {
				var routes []string
				for _, sd := range dev().Env.Tailscale.SplitDNS {
					routes = append(routes, fmt.Sprintf("%s → %s", sd.Domain, strings.Join(sd.Servers, ", ")))
				}
				return strings.Join(routes, ", ")
			})
		})
		ui.Show(func() bool { return len(dev().Env.VPNs) > 0 }, func() {
			devFact(p, i18n.T("其他 VPN", "Other VPNs"), i18n.T("这些网段从 VPN 自己的网卡出去", "These networks leave by the VPN's own interface"), func() string {
				var names []string
				for _, t := range dev().Env.VPNs {
					names = append(names, fmt.Sprintf(i18n.T("%s（%d 个网段）", "%s (%d networks)"), t.Iface, len(t.Prefixes)))
				}
				return strings.Join(names, ", ")
			})
		})
		ui.Show(func() bool { return len(dev().Env.Resolvers) > 0 }, func() {
			devFact(p, i18n.T("分流 DNS", "Split DNS"), i18n.T("这些域名继续问系统指定的 DNS", "These domains keep asking the DNS the system names for them"), func() string {
				var names []string
				for _, r := range dev().Env.Resolvers {
					names = append(names, r.Domain)
				}
				return strings.Join(names, ", ")
			})
		})
	})
	optGroup(p, i18n.T("场景", "Scenarios"), func() {
		for _, sc := range devnet.Scenarios() {
			id := sc.ID
			u.optSwitch(p, "dev-"+id, sc.Name(), sc.Desc(), func() bool { return !slices.Contains(u.shownSettings().DevOffScenarios, id) }, func(s *settings.Settings, on bool) {
				s.DevOffScenarios = slices.DeleteFunc(s.DevOffScenarios, func(x string) bool { return x == id })
				if !on {
					s.DevOffScenarios = append(s.DevOffScenarios, id)
				}
			}, func() bool { return u.shownSettings().DevOff })
		}
	})
	optGroup(p, i18n.T("更多", "More"), func() {
		optWide(p, i18n.T("我的内网", "My internal networks"), i18n.T("公司的域名后缀或网段，如 corp.example、10.8.0.0/16，同时用于系统代理、DNS、规则和 TUN", "Your company's domain suffixes or networks, as corp.example or 10.8.0.0/16; used by the system proxy, DNS, rules and TUN alike"), func() {
			u.optList(p, "devextra", i18n.T("我的内网", "My internal networks"), func() []string { return u.shownSettings().DevExtra }, func(v []string) {
				u.setOpt(func(s *settings.Settings) { s.DevExtra = v })
			})
		})
		// The two snippets, made again when what they say changes.
		ui.DynamicOn(func() [2]string { return [2]string{dev().Exports, dev().Unsets} }, func(x [2]string) {
			if x[0] == "" || !corePorts() { // no port on iOS for a terminal to point at
				return
			}
			on, off := i18n.T("命令行工具不看系统代理。贴到终端里，内网地址会自动跳过代理", "Command-line tools ignore the system proxy. Paste this into a terminal; internal addresses skip the proxy"),
				i18n.T("贴到同一个终端窗口里，恢复不走代理；关掉窗口也一样", "Paste it into the same terminal window to stop using the proxy. Closing the window does the same")
			if onAndroid { // a phone's terminal is an app such as Termux
				on = i18n.T("在 Termux 等终端 App 里用：贴进去，命令行工具就走代理，内网地址自动跳过", "For a terminal app such as Termux: paste this in and command-line tools use the proxy; internal addresses skip it")
				off = i18n.T("贴到同一个终端 App 里，恢复不走代理；退出那个会话也一样", "Paste it into the same terminal app to stop using the proxy. Ending that session does the same")
			}
			u.cmdSnippet(p, "devexports", i18n.T("终端代理", "Terminal proxy"), on, x[0])
			u.cmdSnippet(p, "devunsets", i18n.T("关闭终端代理", "Turn off the terminal proxy"), off, x[1])
		})
	})
}

// devFact is a line of what was found, its value on the right, which
// follows what value reads.
func devFact[D string | func() string](p *pal, title string, desc D, value func() string) {
	optRow(p, title, desc, func() {
		ui.Text(value).Style(style.FontSize(textMeta), style.TextColor(p.ink2), style.MaxWidth(320), style.Ellipsis("…"), style.NoWrap(true)).Tooltip(value)
	})
}

// tailscaleMagicDNSWord is whether MagicDNS is on, apart from whether
// Tailscale takes over the system's DNS (the row's description).
func tailscaleMagicDNSWord(ts devnet.Tailscale) string {
	switch {
	case ts.MagicDNS:
		return i18n.T("已开启", "On")
	case ts.DNSKnown:
		return i18n.T("未开启", "Off")
	}
	return i18n.T("未知", "Unknown")
}

func tailscaleWord(ts devnet.Tailscale) string {
	switch {
	case !ts.Installed:
		return i18n.T("未发现", "Not found")
	case ts.Iface != "":
		parts := []string{i18n.T("已连接", "Connected"), ts.Iface}
		if ts.Suffix != "" {
			parts = append(parts, ts.Suffix)
		}
		if n := len(ts.Peers); n > 0 {
			parts = append(parts, fmt.Sprintf(i18n.T("%d 台设备", "%d devices"), n))
		}
		return strings.Join(parts, " · ")
	case ts.State == "NeedsLogin":
		return i18n.T("需要登录", "Needs login")
	}
	return i18n.T("未连接", "Not connected")
}

// meshWord is what 直连 says of Tailscale: whether its machines are kept
// direct, and how many there are.
func meshWord(s settings.Settings, ts devnet.Tailscale) string {
	switch {
	case s.DevOff || slices.Contains(s.DevOffScenarios, devnet.Mesh):
		return i18n.T("没有自动直连", "Not kept direct")
	case ts.Iface == "":
		return tailscaleWord(ts)
	}
	if n := len(ts.Peers); n > 0 {
		return fmt.Sprintf(i18n.T("已连接 · %d 台设备", "Connected · %d devices"), n)
	}
	return i18n.T("已连接", "Connected")
}

// openDevnet shows 设置 > 开发者网络.
func (u *UI) openDevnet() {
	u.set.query.Set("")
	u.set.lit = nil
	u.set.section.Set("devnet")
	u.openSettings()
	if onMobile && !u.setup.on.Peek() { // the settings tab, and its page pushed
		u.phonePush("/settings/sec/devnet")
	}
}

// ---- In the 接管 cell ----
//
// The developer networks are what 接管 leaves alone: a row of the cell on
// the board, its switch 设置's 自动放行开发者网络, and a section of the
// cell open, which is that page.

func devnetWord() string { return i18n.T("开发者网络", "Developer networks") }

// devnetState says whether they are kept direct.
func (u *UI) devnetState() string {
	if u.shownSettings().DevOff {
		return i18n.T("没有自动放行", "Not kept direct")
	}
	return i18n.T("自动直连", "Kept direct")
}

// devnetFacts are what was found, a line each: Tailscale, the other VPNs
// and the domains the system's own DNS answers. Read in a binding, they
// follow the snapshot and the settings.
func (u *UI) devnetFacts() [][2]string {
	d := u.snap.Get().Dev
	facts := [][2]string{{"Tailscale", meshWord(u.shownSettings(), d.Env.Tailscale)}}
	if !d.Env.Tailscale.Installed {
		facts[0][1] = tailscaleWord(d.Env.Tailscale)
	}
	vpn := i18n.T("没有", "None")
	if n := len(d.Env.VPNs); n > 0 {
		var names []string
		for _, t := range d.Env.VPNs {
			names = append(names, t.Iface)
		}
		vpn = strings.Join(names, " · ")
	}
	facts = append(facts, [2]string{i18n.T("其他 VPN", "Other VPNs"), vpn})
	var splitNames []string
	for _, sd := range d.Env.Tailscale.SplitDNS {
		if !slices.Contains(splitNames, sd.Domain) {
			splitNames = append(splitNames, sd.Domain)
		}
	}
	for _, r := range d.Env.Resolvers {
		if !slices.Contains(splitNames, r.Domain) {
			splitNames = append(splitNames, r.Domain)
		}
	}
	if len(splitNames) > 0 {
		facts = append(facts, [2]string{i18n.T("分流 DNS", "Split DNS"), strings.Join(splitNames, " · ")})
	}
	return facts
}

// devnetSwitch is 自动放行开发者网络.
func (u *UI) devnetSwitch(p *pal) {
	appSwitch(p, func() bool { return !u.shownSettings().DevOff }, func(on bool) {
		u.setOpt(func(s *settings.Settings) { s.DevOff = !on })
	}).Label(i18n.T("自动放行开发者网络", "Keep developer networks direct")).Style(style.NoShrink(true))
}

// appSwitch is a switch showing what get says of the app's state, and
// telling set when the user turns it. It follows get each time that is
// worked out again, not only when it changes, so that a switch the app
// did not turn (a failure, a refusal) goes back to what holds.
func appSwitch(p *pal, get func() bool, set func(on bool)) ui.Element {
	return appSwitchOf(toggle, p, get, set)
}

// appSwitchOf is appSwitch made by mk, as bigToggle.
func appSwitchOf(mk func(*pal, *ui.Signal[bool]) ui.Element, p *pal, get func() bool, set func(on bool)) ui.Element {
	on := ui.NewSignal(ui.Untrack(get))
	ui.WatchFunc(get, func(v, _ bool) { on.Set(v) }, func(a, b bool) bool { return false })
	sw := mk(p, on)
	return sw.OnChange(func() { set(on.Peek()) })
}
