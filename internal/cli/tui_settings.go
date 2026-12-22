package cli

// The settings page keeps the keys and values the tools use, but names the
// rows in the interface's language. The selected row's key and this short
// description are the detail below the table.
type settingText struct {
	name  words
	about words
}

var settingTexts = map[string]settingText{
	"language": {
		name:  words{"语言", "Language"},
		about: words{"界面使用的语言", "The language of the interface"},
	},
	"accent": {
		name:  words{"主题色", "Theme color"},
		about: words{"按钮、开关和选中项的颜色", "The color of buttons, switches and what is selected"},
	},
	"appearance": {
		name:  words{"外观", "Appearance"},
		about: words{"浅色、深色，或跟随系统", "Light, dark, or follow the system"},
	},
	"borders": {
		name:  words{"边框", "Borders"},
		about: words{"首页各块之间的线：笔直，或像 logo 一样弯曲", "The lines between the home board's blocks: straight, or bending like the logo's"},
	},
	"skin": {
		name:  words{"皮肤", "Skin"},
		about: words{"整个界面的颜色、字体、圆角与质感", "The whole interface's colors, type, corners and texture"},
	},
	"largeText": {
		name:  words{"字号", "Text size"},
		about: words{"将桌面文字放大到 125%", "Enlarge desktop text to 125%"},
	},
	"skinStill": {
		name:  words{"皮肤静止", "Still skin"},
		about: words{"关闭皮肤里的飘雪和闪烁等动效", "Hold skin decorations still, such as falling snow and twinkling lights"},
	},
	"heroRoute": {
		name:  words{"首页路由", "Home route"},
		about: words{"首页第一张卡片展示的路由组", "The route group shown by the home board's first card"},
	},
	"gateway": {
		name:  words{"网关模式", "Gateway mode"},
		about: words{"让局域网其他设备经这台电脑上网", "Other LAN devices go out through this computer"},
	},
	"tunKeepSystemDns": {
		name:  words{"保留系统 DNS", "Keep system DNS"},
		about: words{"TUN 开着时仍使用系统原来的 DNS 服务器", "Keep the system's own DNS servers while TUN is on"},
	},
	"gatewayAuto": {
		name:  words{"自动分配", "Assign automatically"},
		about: words{"网关自己给局域网设备分配 IP 地址", "Let the gateway assign IP addresses to LAN devices itself"},
	},
	"gatewayAutoLan": {
		name:  words{"网关局域网", "Gateway LAN"},
		about: words{"自动分配生效的局域网、路由器和硬件地址", "The LAN, router and hardware address automatic assignment is for"},
	},
	"gatewayDevices": {
		name:  words{"网关设备", "Gateway devices"},
		about: words{"网关局域网里带有独立路由的设备", "Devices on the gateway's LAN with a route of their own"},
	},
	"mixedPort": {
		name:  words{"混合端口", "Mixed port"},
		about: words{"HTTP 和 SOCKS5 共用一个端口，系统代理指向它", "One port for both HTTP and SOCKS5; the system proxy points at it"},
	},
	"allowLan": {
		name:  words{"允许局域网连接", "Allow LAN connections"},
		about: words{"同一网络里的设备可以把 Bowel 当代理用", "Devices on the same network can use Bowel as their proxy"},
	},
	"bypass": {
		name:  words{"不走代理", "Bypass"},
		about: words{"系统代理跳过这些域名和网段", "Domains and networks the system proxy skips"},
	},
	"logLevel": {
		name:  words{"日志级别", "Log level"},
		about: words{"「日志」页里内核日志的详细程度", "How detailed the core's log on the Log page is"},
	},
	"testUrl": {
		name:  words{"测速地址", "Test URL"},
		about: words{"Provider 健康检查用的地址", "The address provider health checks use"},
	},
	"downloadUrl": {
		name:  words{"下载测速文件", "Download test file"},
		about: words{"「测下载」经节点下载的文件", "The file Downloads fetches through each node"},
	},
	"webdavKeepBackups": {
		name:  words{"保留备份数量", "Backups to keep"},
		about: words{"WebDAV 上只留最近几份带时间的备份；null 是 20 份，0 是全部保留", "How many timestamped WebDAV backups stay, the newest; null keeps 20, 0 keeps them all"},
	},
	"subscriptionUserAgent": {
		name:  words{"订阅 User-Agent", "Subscription User-Agent"},
		about: words{"下载订阅时发送的客户端标识；有的服务商会按它放行", "The client identity sent when downloading subscriptions; some services use it to allow access"},
	},
	"subscriptionViaProxy": {
		name:  words{"通过 Bowel 的代理下载订阅", "Download subscriptions through Bowel"},
		about: words{"没有接管时也经代理下载，去向由当前模式和规则决定；代理用不了时改为直连", "Goes through the proxy even with takeover off, by the current mode and rules; connects directly when the proxy doesn't work"},
	},
	"routeTargets": {
		name:  words{"路由测速站点", "Route test sites"},
		about: words{"各路由组自定义的测速站点", "Test sites customized for each route group"},
	},
	"importedTestUrls": {
		name:  words{"导入路由组的测速地址", "Imported groups' test URLs"},
		about: words{"为导入配置里的路由组单独设置的测速地址", "Test URLs set for single route groups of an imported config"},
	},
	"routing": {
		name:  words{"路由配置", "Routing"},
		about: words{"路由组、节点策略、范围和服务的设置", "Route groups, node policies, ranges and services"},
	},
	"commonRegions": {
		name:  words{"常用地区", "Common regions"},
		about: words{"每个路由组「地区」行先显示的国家代码", "Country codes shown first in every route group's Regions row"},
	},
	"startHidden": {
		name:  words{"静默启动", "Start hidden"},
		about: words{"开机启动时只留在菜单栏，不打开窗口", "When opened at login, stay in the menu bar without a window"},
	},
	"lightweight": {
		name:  words{"轻量模式", "Lightweight mode"},
		about: words{"关闭窗口后释放界面占用的内存，代理照常运行；再打开时重新载入界面", "Closing the window frees the memory the interface uses while the proxy keeps running; opening it loads the interface again"},
	},
	"traySpeed": {
		name:  words{"在菜单栏显示网速", "Show network speed in the menu bar"},
		about: words{"接管时，实时的下载和上传速度显示在图标旁边", "While taken over, the live download and upload rates stand beside the icon"},
	},
	"traySpeedTwoLines": {
		name:  words{"网速分两行显示", "Show the speed on two lines"},
		about: words{"上传在上、下载在下，在菜单栏里占的宽度更窄", "Upload on top and download below, which takes less room in the menu bar"},
	},
	"vpnOnDemand": {
		name:  words{"断线后自动接管", "Reconnect automatically"},
		about: words{"iPhone 和 iPad 上，网络恢复或切换后 VPN 自动重连", "On an iPhone or iPad, the VPN reconnects when the network returns or changes"},
	},
	"toggleShortcut": {
		name:  words{"全局快捷键", "Global shortcut"},
		about: words{"显示或隐藏主窗口的系统快捷键", "The system-wide shortcut that shows or hides the main window"},
	},
	"mcpPolicy": {
		name:  words{"agent 变更时", "When an agent makes a change"},
		about: words{"读取总是允许；修改时先问你、直接允许，或一律拒绝", "Reading is always allowed; a change asks you first, goes through, or is refused"},
	},
	"nearby": {
		name:  words{"附近的 Bowel", "Nearby Bowel"},
		about: words{"附近的其他 Bowel 看到的这台机器的名字", "The name other Bowels on this network see"},
	},
	"vpnExcluded": {
		name:  words{"不走 Bowel 的 App", "Apps that skip Bowel"},
		about: words{"Android 上这些 App 的流量不进 VPN", "On Android, these apps' traffic stays out of the VPN"},
	},
	"hideFromRecents": {
		name:  words{"在最近任务中隐藏", "Hide from recent apps"},
		about: words{"Android 上不在最近任务列表里显示 Bowel", "On Android, keep Bowel out of the recent apps"},
	},
	"noBootStart": {
		name:  words{"开机不自动连接", "Don't connect at boot"},
		about: words{"Android 重启后不自动打开 VPN", "On Android, leave the VPN off after a restart"},
	},
	"noNotifySpeed": {
		name:  words{"通知里不显示网速", "No speeds in the notification"},
		about: words{"Android 上 VPN 的通知只说正在接管", "On Android, the VPN's notification only says it is taking over"},
	},
	"tailnet": {
		name:  words{"内置 Tailscale", "Built-in Tailscale"},
		about: words{"不装官方 App 也能加入 tailnet", "Join a tailnet without the official app"},
	},

	// The core's options are embedded in Settings, so their keys are here
	// beside Bowel's own.
	"httpPort": {
		name:  words{"HTTP 端口", "HTTP port"},
		about: words{"只收 HTTP 代理的端口，0 不开", "A port for HTTP proxying only; 0 is off"},
	},
	"socksPort": {
		name:  words{"SOCKS 端口", "SOCKS port"},
		about: words{"只收 SOCKS5 的端口，0 不开", "A port for SOCKS5 only; 0 is off"},
	},
	"authentication": {
		name:  words{"认证", "Authentication"},
		about: words{"用户名:密码；局域网设备要先登录，本机不用", "user:password; LAN devices sign in first, this Mac never does"},
	},
	"lanAllowedIps": {
		name:  words{"允许的地址", "Allowed addresses"},
		about: words{"只有这些网段的设备能连，如 192.168.0.0/16", "Only devices in these networks may connect, as 192.168.0.0/16"},
	},
	"extraPorts": {
		name:  words{"额外端口", "Extra ports"},
		about: words{"每个端口固定走一个路由组", "Ports that always leave by one route group"},
	},
	"ipv6": {
		name:  words{"IPv6", "IPv6"},
		about: words{"何时解析和连接 IPv6 地址", "When to resolve and connect to IPv6 addresses"},
	},
	"unifiedDelay": {
		name:  words{"统一延迟", "Unified delay"},
		about: words{"测速时扣掉握手，不同协议的延迟可以直接比较", "Leave out the handshake when testing, so delays of different protocols compare"},
	},
	"tcpConcurrent": {
		name:  words{"TCP 并发", "TCP concurrent"},
		about: words{"一个域名有多个 IP 时同时连，用最先连上的", "When a domain has several IPs, dial them all and use the first to connect"},
	},
	"findProcess": {
		name:  words{"进程匹配", "Process matching"},
		about: words{"找出连接来自哪个 App；strict 只在规则用到时找", "Find the app behind a connection; strict only when a rule needs it"},
	},
	"interface": {
		name:  words{"出站网卡", "Outbound interface"},
		about: words{"流量从哪块网卡出去，如 en0；留空自动", "The interface traffic leaves by, as en0; empty picks it"},
	},
	"keepAliveInterval": {
		name:  words{"保活间隔", "Keep-alive interval"},
		about: words{"TCP keep-alive 探测的间隔", "How often TCP keep-alive probes"},
	},
	"disableKeepAlive": {
		name:  words{"关闭保活", "Disable keep-alive"},
		about: words{"省电，但空闲连接可能被中间设备断开", "Saves power, but idle connections may be dropped on the way"},
	},
	"fingerprint": {
		name:  words{"TLS 指纹", "TLS fingerprint"},
		about: words{"所有节点的 TLS 握手模仿的浏览器", "The browser every node's TLS handshake imitates"},
	},
	"urlTestInterval": {
		name:  words{"自动测速间隔", "Test interval"},
		about: words{"「自动」多久测一次所有节点", "How often Auto tests every node"},
	},
	"urlTestTolerance": {
		name:  words{"切换容差", "Tolerance"},
		about: words{"别的节点快过这么多，「自动」才换过去", "How much faster another node must be before Auto switches"},
	},
	"healthInterval": {
		name:  words{"健康检查间隔", "Health check interval"},
		about: words{"Provider 多久检查一次节点是否可用", "How often providers check that their nodes work"},
	},
	"dns": {
		name:  words{"内置 DNS", "Built-in DNS"},
		about: words{"不开 TUN 时也由 mihomo 解析域名，而不是系统", "Let mihomo resolve domains instead of the system, even without TUN"},
	},
	"dnsMode": {
		name:  words{"增强模式", "Enhanced mode"},
		about: words{"fake-ip 更快；redir-host 返回真实 IP，兼容性更好", "fake-ip is faster; redir-host returns real IPs and is more compatible"},
	},
	"nameservers": {
		name:  words{"上游服务器", "Upstream servers"},
		about: words{"DoH、DoT 链接或 IP", "DoH or DoT links, or IPs"},
	},
	"defaultNameservers": {
		name:  words{"引导服务器", "Bootstrap servers"},
		about: words{"用于解析上游 DNS 服务器域名的 IP 地址", "IP addresses used to resolve the upstream DNS servers’ names"},
	},
	"fallback": {
		name:  words{"备用服务器", "Fallback servers"},
		about: words{"上游的结果不可信时改问它们；可留空", "Asked when the upstream answer looks wrong; may be empty"},
	},
	"proxyNameservers": {
		name:  words{"节点域名服务器", "Servers for node names"},
		about: words{"只用来解析节点的地址；可留空", "Only resolve the nodes' addresses; may be empty"},
	},
	"proxyNameserverPolicy": {
		name:  words{"节点域名策略", "Policy for node names"},
		about: words{"域名=服务器，只用来解析这些节点的地址", "domain=server, only for these nodes' addresses"},
	},
	"directNameservers": {
		name:  words{"直连域名服务器", "Servers for direct connections"},
		about: words{"解析走直连的域名；留空用上游服务器", "Resolve names that connect directly; empty uses the upstream servers"},
	},
	"nameserverPolicy": {
		name:  words{"域名策略", "Nameserver policy"},
		about: words{"域名=服务器，如 +.corp.example=10.0.0.53", "domain=server, as +.corp.example=10.0.0.53"},
	},
	"fakeIpRange": {
		name:  words{"Fake-IP 网段", "Fake-IP range"},
		about: words{"分给域名的假地址从这里取", "Where the fake addresses for domains come from"},
	},
	"fakeIpRangeV6": {
		name:  words{"IPv6 Fake-IP 网段", "IPv6 Fake-IP range"},
		about: words{"IPv6 开着时，AAAA 查询从这里拿假地址；留空只用 IPv4 假地址", "With IPv6 on, AAAA queries get fake addresses from here; empty uses IPv4 fake addresses alone"},
	},
	"fakeIpFilter": {
		name:  words{"Fake-IP 过滤", "Fake-IP filter"},
		about: words{"这些域名拿真实 IP，如 +.lan、time.*.com", "These domains get real IPs, as +.lan or time.*.com"},
	},
	"hosts": {
		name:  words{"Hosts", "Hosts"},
		about: words{"域名=IP，如 router.lan=192.168.1.1", "domain=IP, as router.lan=192.168.1.1"},
	},
	"respectRules": {
		name:  words{"遵循规则", "Respect rules"},
		about: words{"DNS 查询也按分流规则走代理；要先填节点域名服务器", "DNS queries follow the routing rules too; needs servers for node names"},
	},
	"useHosts": {
		name:  words{"使用 Hosts", "Use hosts"},
		about: words{"优先查询自定义 Hosts 记录", "Look up custom Hosts records first"},
	},
	"useSystemHosts": {
		name:  words{"使用系统 Hosts", "Use the system's hosts"},
		about: words{"也查 /etc/hosts", "Look up /etc/hosts too"},
	},
	"preferH3": {
		name:  words{"优先 HTTP/3", "Prefer HTTP/3"},
		about: words{"DoH 服务器支持时用 HTTP/3", "Use HTTP/3 with DoH servers that support it"},
	},
	"tunStack": {
		name:  words{"协议栈", "Stack"},
		about: words{"mixed：TCP 用 system，UDP 用 gVisor；mips：内核自己的协议栈", "mixed: system for TCP, gVisor for UDP; mips: the core's own stack"},
	},
	"strictRoute": {
		name:  words{"严格路由", "Strict route"},
		about: words{"不让流量绕过 TUN；可能影响访问局域网", "Keep traffic from going around TUN; may affect reaching the LAN"},
	},
	"tunDevice": {
		name:  words{"网卡名", "Device"},
		about: words{"TUN 网卡的名字，如 utun1024；留空由系统分配", "The TUN device's name, as utun1024; empty lets the system pick"},
	},
	"tunMtu": {
		name:  words{"MTU", "MTU"},
		about: words{"一个包最大多少字节", "The largest packet, in bytes"},
	},
	"autoDetectInterface": {
		name:  words{"自动选择网卡", "Detect interface"},
		about: words{"出站跟着系统的默认网卡走", "Send traffic out by the system's default interface"},
	},
	"dnsHijack": {
		name:  words{"DNS 劫持", "DNS hijack"},
		about: words{"发到这些地址的 DNS 查询交给 mihomo，如 any:53", "DNS queries to these addresses go to mihomo, as any:53"},
	},
	"endpointIndependentNat": {
		name:  words{"端点独立 NAT", "Endpoint-independent NAT"},
		about: words{"改善游戏和语音通话的 UDP；略增开销", "Better UDP for games and calls, at a little cost"},
	},
	"blockStun": {
		name:  words{"拦截 STUN", "Block STUN"},
		about: words{"拦常见的 STUN 域名和 UDP 端口，局域网、tailnet 除外", "Block common STUN domains and UDP ports, except on the LAN and tailnet"},
	},
	"sniff": {
		name:  words{"域名嗅探", "Sniffing"},
		about: words{"读 HTTP 的 Host、TLS 和 QUIC 的 SNI", "Read HTTP's Host, and TLS's and QUIC's SNI"},
	},
	"sniffHttp": {
		name:  words{"HTTP 嗅探端口", "HTTP sniffing ports"},
		about: words{"在这些端口上嗅探 HTTP，如 443 或 8080-8880", "Sniff HTTP on these ports, as 443 or 8080-8880"},
	},
	"sniffTls": {
		name:  words{"TLS 嗅探端口", "TLS sniffing ports"},
		about: words{"在这些端口上嗅探 TLS，如 443 或 8080-8880", "Sniff TLS on these ports, as 443 or 8080-8880"},
	},
	"sniffQuic": {
		name:  words{"QUIC 嗅探端口", "QUIC sniffing ports"},
		about: words{"在这些端口上嗅探 QUIC，如 443 或 8080-8880", "Sniff QUIC on these ports, as 443 or 8080-8880"},
	},
	"sniffOverride": {
		name:  words{"覆盖目标地址", "Override destination"},
		about: words{"用嗅到的域名替换连接的目标，而不只用来匹配规则", "Connect to the sniffed domain, not only match rules with it"},
	},
	"sniffForceDnsMapping": {
		name:  words{"强制 DNS 映射", "Force DNS mapping"},
		about: words{"经 DNS 映射来的连接也嗅探", "Sniff connections mapped by DNS too"},
	},
	"sniffParsePureIp": {
		name:  words{"嗅探纯 IP", "Sniff pure IPs"},
		about: words{"直接连 IP 的连接也嗅探", "Sniff connections made straight to an IP"},
	},
	"sniffSkip": {
		name:  words{"跳过", "Skip"},
		about: words{"这些域名不嗅探，如 +.push.apple.com", "Domains never sniffed, as +.push.apple.com"},
	},
	"devNetOff": {
		name:  words{"关闭开发者网络直连", "Disable developer network bypass"},
		about: words{"关闭本地开发、局域网、容器和 VPN 的自动直连", "Turn off automatic direct access for local development, LAN, containers and VPNs"},
	},
	"devNetOffScenarios": {
		name:  words{"关闭的开发者场景", "Disabled developer scenarios"},
		about: words{"不再自动直连的开发者网络场景", "Developer network scenarios no longer kept direct"},
	},
	"devNetExtra": {
		name:  words{"我的内网", "My internal networks"},
		about: words{"公司的域名后缀或网段，如 corp.example、10.8.0.0/16", "Your company's domain suffixes or networks, as corp.example or 10.8.0.0/16"},
	},
	"geoAutoUpdate": {
		name:  words{"自动更新", "Update automatically"},
		about: words{"按更新间隔重新下载 GeoData", "Download GeoData again at the update interval"},
	},
	"geoUpdateInterval": {
		name:  words{"更新间隔", "Interval"},
		about: words{"多久下载一次 GeoData", "How often to download GeoData"},
	},
	"geoipUrl": {
		name:  words{"GeoIP", "GeoIP"},
		about: words{"GeoIP 的下载链接", "Where GeoIP downloads from"},
	},
	"geositeUrl": {
		name:  words{"GeoSite", "GeoSite"},
		about: words{"GeoSite 的下载链接", "Where GeoSite downloads from"},
	},
	"mmdbUrl": {
		name:  words{"MMDB", "MMDB"},
		about: words{"MMDB 的下载链接", "Where MMDB downloads from"},
	},
	"extController": {
		name:  words{"地址", "Address"},
		about: words{"如 127.0.0.1:9090；留空关闭", "As 127.0.0.1:9090; empty is off"},
	},
	"extSecret": {
		name:  words{"密钥", "Secret"},
		about: words{"面板连接时要填的密钥", "What dashboards enter to connect"},
	},
}

func settingName(key string) string {
	if s, ok := settingTexts[key]; ok {
		return s.name.String()
	}
	return key
}

func settingAbout(key string) string {
	if s, ok := settingTexts[key]; ok {
		return s.about.String()
	}
	return ""
}

// settingTitle names an editor and keeps the key visible beside the name.
func settingTitle(key string) string {
	if _, ok := settingTexts[key]; !ok {
		return key
	}
	return settingName(key) + " (" + key + ")"
}
