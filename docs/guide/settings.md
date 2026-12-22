# Settings reference

This page goes through the desktop Settings window in order: what each setting does, its default, and when you'd change it. If you come from another Clash client, each row also gives the mihomo config key it maps to. What Android has is under [Android](#android) at the end.

## Using the Settings window

- To open it, click Settings at the right of the home window's title bar, or press ⌘, (Ctrl+, on Windows and Linux).
- There is no Save button. Each change is checked, saved and applied at once, and the core reloads its config; when a change isn't valid or the core refuses it, a message says why and the setting goes back to what it was. A text field's edit counts when you press Return or click elsewhere. The WebDAV fields are the exception: they need Save.
- Search: press ⌘F (Ctrl+F on Windows and Linux) or click Search settings at the top of the sidebar. The words are looked up in every page's setting names and descriptions, and the results are listed by section. Clicking a result's name opens its page and flashes the setting there. Esc clears the search.
- The foot of the sidebar shows the mihomo core's version and state.
- Where the interface says "Mac", Windows and Linux say "computer". Labels below are as macOS shows them.

## General

Bowel's own preferences; the core doesn't see them.

| Setting | What it does | Default |
| --- | --- | --- |
| Language | The interface's language: 简体中文, 繁體中文, English, 日本語 | 简体中文 |
| Skin | The whole interface's colors, type, corners and texture. Picking a skin also changes the theme color to the skin's own | Paper |
| Your skins | The skins made on this computer. Copy prompt copies a request to have an agent such as Claude Code make one: say what you want in it and send it. The agent draws the skin for you to look at, then puts it on; "Back to …" returns to the one before. Not on phones, where "Load from folder…" keeps the skin you made on the phone, and not in backups | None |
| Skin motion | The decorations in a skin that move, such as Christmas's falling snow and twinkling lights, and Mr. Robot's blinking cursor. Off, they hold still and use no CPU. They also hold still while another app is in front, and when the system asks for reduced motion. This machine's own setting | On |
| Text size (desktop) | 100% or 125%. Changes text immediately, not icons or the whole window. The choice stays on this computer after restart. Select 100% to reset. | 100% |
| Text size (Android TV) | Standard or Large. Standard fits more on a screen, Large is the size TVs had before. The choice stays on this TV after restart. | Standard |
| Appearance | System, Light or Dark. Some skins are dark only or light only, and then this row just says so | System |
| Borders | The lines between the home board's blocks: Straight, or Twisted like the logo's | Straight |
| Theme color | The color of buttons, switches and what is selected. Pick Lime, Indigo, Coral, Teal, Pink or Ink, or type `#RRGGBB` in the box beside them; an empty box is Ink | Lime |
| Open at login | Open Bowel when you log in. It is the system's login item, so a change made in the system's settings shows here too | Off |
| Global shortcut | Press it anywhere to show or hide Bowel's window. Click "Click to record", then press the keys, holding ⌘, ⌃ or ⌥ (Ctrl, Alt or Win/Super on Windows and Linux); Esc cancels, × clears it. If another app has the keys, a message says so and nothing is saved | None |
| Start hidden | When opened at login, stay in the menu bar without a window | Off |
| Show network speed in the menu bar | While taken over, the live download and upload rates stand beside the icon. On Windows it is "Show network speed on the tray icon", shown when you hover the icon; on Linux "Show network speed beside the tray icon", which some desktops' panels don't show | Off |
| Show the speed on two lines | macOS only: upload on top and download below, which takes less room in the menu bar. Needs the setting above | Off |
| Lightweight mode | A few seconds after the window closes, let the whole interface go instead of only hiding it, so Bowel uses less memory in the background. The menu bar or tray icon, the core, the command line and MCP keep running. Opening it loads the interface again, on the home page; anything typed and not saved is gone. Nothing is let go while the settings window or the menu bar panel is open. This machine's own setting | Off |

## Inbound

Where traffic enters mihomo.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Mixed port | One port for both HTTP and SOCKS5; the system proxy points at it | `mixed-port` | 7899 |
| HTTP port | A port for HTTP proxying only; 0 is off | `port` | 0 |
| SOCKS port | A port for SOCKS5 only; 0 is off | `socks-port` | 0 |

Ports are between 1 and 65535 (the HTTP and SOCKS ports may be 0), and no two may be the same; a new port must be free, or the change is refused. When you change the mixed port, the system proxy, if on, follows it to the new port. Open the other two only when a program wants an HTTP-only or SOCKS5-only port.

### LAN

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Gateway mode | Phones, TVs and consoles use this Mac as their gateway and follow Bowel's rules. Turns TUN on too. macOS and Linux only; see [gateway mode](../gateway.md) | — | Off |
| Allow LAN connections | Devices on the same network can use Bowel as their proxy. Once on, the row gives the address they connect to | `allow-lan` | Off |
| Allowed addresses | Only devices in these networks may connect, as `192.168.0.0/16`; this computer always may. Written to the config only while LAN connections are allowed | `lan-allowed-ips` | `0.0.0.0/0`, `::/0` (any address) |
| Authentication | One `user:password` per entry; LAN devices sign in first, this Mac never does | `authentication`, with this machine's addresses in `skip-auth-prefixes` | Empty |

When you allow LAN connections, narrow the allowed addresses to your own network, or set up authentication.

### System proxy

| Setting | What it does | Default |
| --- | --- | --- |
| Bypass | Domains and networks the system proxy skips. This is the system proxy's setting and isn't written to mihomo's config | `localhost`, `127.0.0.1`, `*.local`, `169.254/16`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `timestamp.apple.com` |
| Let UWP apps use the proxy | Windows only. The Store, Mail, Xbox and other UWP apps can't reach a proxy on this computer by default; Allow all adds them all to Windows' loopback exemptions, which may take an administrator, and Undo removes only the ones Bowel added | — |

While [developer networks](#developer-networks) are on, their addresses are added to the system proxy's bypass list too; you don't need to write them here.

## Core

How mihomo itself behaves.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Log level | How detailed the core's log on the Log page is: debug, info, warning, error, silent | `log-level` | info |
| IPv6 | Off, Auto or On; see below | `ipv6`, and `dns.ipv6` | Auto |
| Unified delay | Leave out the handshake when testing, so delays of different protocols compare | `unified-delay` | On |
| TCP concurrent | When a domain has several IPs, dial them all and use the first to connect | `tcp-concurrent` | On |
| Process matching | Find the app behind a connection; see below | `find-process-mode` | always |
| TLS fingerprint | The browser every node's TLS handshake imitates: None, chrome, firefox, safari, ios, android, edge, random | `global-client-fingerprint` | None |
| Outbound interface | The interface traffic leaves by, as `en0`; empty picks it | `interface-name` | Automatic |

### IPv6

- **Off**: IPv4 only. DNS returns no IPv6 addresses, and TUN doesn't take IPv6.
- **Auto**: on only while the current network really has IPv6. Bowel checks whether the network has a public IPv6 address and whether IPv6 reaches the internet, and the row says whether it is on or off now, and why. It follows you as you change networks.
- **On**: always resolve and connect to IPv6 addresses. On a network without IPv6, some sites may fail.

Auto is the one to keep. While a route group has the exit lock and TUN is on, TUN takes IPv6 traffic even with IPv6 off, and routes it by the rules as it does IPv4, so that an app that finds an IPv6 address by itself can't go around the lock (DNS still returns no IPv6 addresses). See [exit lock](takeover.md#exit-lock).

### Process matching

When a rule matches by app (such as the app rules under Settings › Rules), the core has to know which process each connection comes from.

- **always**: look it up for every connection.
- **strict**: only when a rule needs it, which costs a little less.
- **off**: never. Rules by app stop matching.

### Keep-alive

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Keep-alive interval | How often TCP keep-alive probes, 1 to 3600 seconds | `keep-alive-interval` | 15 s |
| Disable keep-alive | Saves power, but idle connections may be dropped on the way | `disable-keep-alive` | Off |

### Testing

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Test URL | Used for provider health checks, and as the main target of Other and of groups you made unless you changed their test sites. Other groups set theirs in their node list; see [test sites](routes.md#test-sites) | the provider's `health-check.url` | `http://cp.cloudflare.com/generate_204` |
| Download test file | The file Downloads fetches through each node. It should be big enough to take a few seconds; your usual download source works too. Empty uses the default. See [download test](routes.md#download-test) | — | `https://speed.cloudflare.com/__down?bytes=50000000` |
| Subscription User-Agent | The client identity sent when downloading subscriptions. Some services use it to allow access | — | `clash.meta/v1.19.35` |
| Download subscriptions through Bowel | Adding and updating subscriptions, by hand or automatically, goes through the mixed port, even with takeover off. See below the table. Not on Android and iOS | — | Off |
| Test interval | How often Auto tests every node, 10 to 86400 seconds | the url-test groups' `interval` | 300 s |
| Tolerance | How much faster another node must be before Auto switches, 0 to 5000 ms | the url-test groups' `tolerance` | 30 ms |
| Health check interval | How often providers check that their nodes work, 10 to 86400 seconds | the provider's `health-check.interval` | 600 s |

With many nodes and Auto switching back and forth, raise the tolerance; with a subscription billed by traffic, lengthen the two intervals.

Download subscriptions through Bowel is for subscription addresses that can't be reached directly:

- Where the download goes is up to the current mode and rules, as for other traffic. In rule mode the subscription's domain has to match a rule that uses a node, or fall to Other while Other uses one; in direct mode it still goes direct.
- When the core isn't running, there is no working node yet, or the download doesn't get through the proxy, Bowel does what it does with this off: it follows the system's proxy settings, or connects directly. So the first subscription can be added, and one whose nodes have all expired can be updated. A status from the subscription's server, such as `403` or `404`, is not tried again.
- With takeover off while a route group has the [exit lock](takeover.md#exit-lock), the core sends all other traffic direct, and this setting has no effect.

## DNS

How domains resolve to IPs. While TUN is on, the top of this page says "TUN is on, so the built-in DNS is always on", and the Built-in DNS switch is grayed out.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Built-in DNS | Let mihomo resolve domains instead of the system, even without TUN | `dns.enable` | Off (always on with TUN) |
| Enhanced mode | fake-ip or redir-host; see below | `dns.enhanced-mode` | fake-ip |
| Fake-IP range | Where the fake addresses for domains come from. Shown with fake-ip only | `dns.fake-ip-range` | `198.18.0.1/16` |
| Fake-IP filter | These domains get real IPs, as `+.lan` or `time.*.com`. Shown with fake-ip only | `dns.fake-ip-filter` | `*.lan`, `*.local`, `localhost.ptlogin2.qq.com`, `+.stun.*.*`, `+.msftconnecttest.com`, `+.msftncsi.com`, `time.*.com`, `+.ntp.org` |

### With the built-in DNS off

With the built-in DNS off and TUN off, the core still has a resolver, because nodes written as domains must be looked up before they can be dialled. It runs in the plain mode that answers real IPs; the enhanced mode, Fake-IP, bootstrap servers, fallback servers, Respect rules and Prefer HTTP/3 don't apply. Hosts, the nameserver policy, the servers and policy for node names and the servers for direct connections still do.

### fake-ip or redir-host

- **fake-ip**: the core answers each domain with a fake address from the Fake-IP range at once, and routes by the domain when the connection comes. It is fast: nothing is asked upstream before connecting. The few programs that need a real IP (LAN discovery, NTP, some games) go in the Fake-IP filter.
- **redir-host**: answers real IPs. It is more compatible, at the cost of a lookup every time.

[Gateway mode](../gateway.md) always uses fake-ip.

### Servers

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Upstream servers | The servers that resolve names as a rule: DoH or DoT links, or IPs; at least one | `dns.nameserver` | `https://doh.pub/dns-query`, `https://dns.alidns.com/dns-query` |
| Bootstrap servers | Resolve the servers above by name; must be IPs, at least one | `dns.default-nameserver` | `223.5.5.5`, `119.29.29.29` |
| Fallback servers | Asked when the upstream answer looks wrong, as a foreign IP; may be empty | `dns.fallback` | Empty |
| Servers for node names | Only resolve the nodes' addresses; may be empty | `dns.proxy-server-nameserver` | Empty |
| Policy for node names | One `domain=server` per entry, only for those nodes' addresses, as `+.example.com=https://dns.example/dns-query`; other nodes stay as they are | `dns.proxy-server-nameserver-policy` | Empty |
| Servers for direct connections | Resolve names that connect directly; empty uses the upstream servers, `system` the system's DNS | `dns.direct-nameserver`, with `direct-nameserver-follow-policy` | Empty |
| Nameserver policy | One `domain=server` per entry, as `+.corp.example=10.0.0.53`; a domain may repeat | `dns.nameserver-policy` | Empty |
| Respect rules | DNS queries follow the routing rules too; needs servers for node names | `dns.respect-rules` | Off |
| Prefer HTTP/3 | Use HTTP/3 with DoH servers that support it | `dns.prefer-h3` | Off |

Each set of servers has one job:

- **Upstream servers** answer nearly every query. The defaults are DoH servers in mainland China: fast, but they answer with the addresses seen from there.
- **Bootstrap servers** break the chicken-and-egg: an upstream given by name (`doh.pub`) has to be found by IP before it can be asked, so these must be IPs.
- **Fallback servers** are asked again when the upstream's answer looks wrong, such as a foreign IP. Also, the names of a route group with the exit lock are asked of the fallback servers through that group's node; with none, of `1.1.1.1` and `8.8.8.8` over DoH, not of the upstream, since servers in mainland China asked from abroad are slow and answer for the wrong place.
- **Servers for node names** only resolve the nodes' own addresses. Fill them in when your provider's node names are poisoned upstream, or when Respect rules is on: that sends DNS queries through the proxy, and a node has to be resolved before it can be reached, so that one lookup can't go through the proxy.
- **Policy for node names** gives the nodes under some domains servers of their own and leaves every other node as it is. Use it when one provider's node names resolve only through its own DoH: `+.example.com=https://dns.example/dns-query` sends that provider's nodes to its DoH, and your other providers' nodes are not asked of it. Nodes the policy doesn't match go to the servers for node names, or to the upstream servers when those are empty.
- **Servers for direct connections** resolve the names that the rules send direct. On a company network, some sites are only reachable at the addresses its own DNS gives: write `system`. While TUN is on, Bowel changes the system's DNS for a while (see Take over system DNS below), and `system` still means the network's own DNS.

### Hosts

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Use hosts | Look up the hosts below first | `dns.use-hosts` | On |
| Use the system's hosts | Look up `/etc/hosts` too | `dns.use-system-hosts` | On |
| Hosts | One `domain=IP` per entry, as `router.lan=192.168.1.1` | `hosts` | Empty |
| Flush DNS cache | Forget resolved names and fake-ip mappings; they resolve again | — | — |

## Sniffing

Read domains from the traffic, so connections with only an IP route by domain too.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Sniffing | Read HTTP's Host, and TLS's and QUIC's SNI. While off, none of the rows below is written to the config | `sniffer.enable` | Off |
| Override destination | Connect to the sniffed domain, not only match rules with it | `sniffer.override-destination` | Off |
| Force DNS mapping | Sniff connections mapped by DNS too | `sniffer.force-dns-mapping` | On |
| Sniff pure IPs | Sniff connections made straight to an IP | `sniffer.parse-pure-ip` | On |
| HTTP | Sniff HTTP on these ports, as `443` or `8080-8880` | `sniffer.sniff.HTTP.ports` | `80`, `8080-8880` |
| TLS | Sniff TLS on these ports | `sniffer.sniff.TLS.ports` | `443`, `8443` |
| QUIC | Sniff QUIC on these ports | `sniffer.sniff.QUIC.ports` | `443`, `8443` |
| Skip | Domains never sniffed, as `+.push.apple.com` | `sniffer.skip-domain` | `+.push.apple.com`, `dlg.io.mi.com` |

Some programs connect by IP (they do their own DNS, or have the address built in), and rules written for domains never see them. That is when to turn sniffing on. While developer networks are on, their networks go in `sniffer.skip-dst-address` and aren't sniffed.

## TUN

TUN is turned on and off in the takeover card on the home page; these are its parameters.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Stack | mixed, system, gvisor, mips. The window says: mixed is system for TCP and gVisor for UDP | `tun.stack` | mixed |
| Strict route | Keep traffic from going around TUN; may affect reaching the LAN | `tun.strict-route` | Off |
| Detect interface | Send traffic out by the system's default interface | `tun.auto-detect-interface` | On |
| Endpoint-independent NAT | Better UDP for games and calls, at a little cost | `tun.endpoint-independent-nat` | Off |
| Device | The TUN device's name; empty lets the system pick. On macOS it must start with `utun`, as `utun1024`; on Linux it is at most 15 characters, with no space or slash | `tun.device` | Automatic |
| MTU | The largest packet, in bytes, 576 to 65535 | `tun.mtu` | 9000 |
| Take over system DNS | See below. Linux doesn't have it | — | On |
| DNS hijack | DNS queries to these addresses go to mihomo, as `any:53` | `tun.dns-hijack` | `any:53`, `tcp://any:53` |

`tun.auto-route` is always on. While developer networks are on, the LAN's, the tailnet's and other such networks go in `tun.route-exclude-address` and stay out of TUN.

### Strict route

With it on, the system can no longer send traffic around TUN by another interface. The cost is that devices on the LAN (printers, a NAS, screen casting) may become unreachable. Leave it off at first, and try it when something still goes direct with TUN on. On Windows, Take over system DNS turns it on too.

### Take over system DNS

Some systems send DNS queries straight to the router, past TUN, and then Bowel can't tell which domain a program wants. This setting brings the queries into TUN. It only acts while TUN is on and DNS hijack isn't empty:

- **macOS**: while TUN is on, every network service's DNS is set to a public address such as `1.0.0.1`, so that queries enter TUN; they are put back when TUN goes off or Bowel quits. The old settings are kept on disk, so after a crash the next start puts them back.
- **Windows**: while TUN is on, the firewall stops queries to other DNS servers (as the router's); the rules go when the core stops. It turns on strict route with it.

With it off, the system's DNS settings are left as they are.

Block STUN, which stops pages from probing your exit address with STUN, isn't here: it is under TUN in the home page's takeover card. See [Block STUN](takeover.md#block-stun).

## Developer networks

Keeps local development, the LAN, containers, Tailscale and company VPNs clear of the proxy. Their addresses go direct, in global mode too; your own rules come first. What exactly and why is in [developer networks](../dev-network.md).

| Setting | What it does | Default |
| --- | --- | --- |
| Keep developer networks direct | The main switch. Off, none of the scenarios below applies | On |
| Networks on this Mac | Read only: the Tailscale Bowel found (checked every 20 seconds), other VPNs' networks, and the split DNS domains | — |
| Scenarios | One switch per scenario; see the table below | All on |
| My internal networks | Your company's domain suffixes or networks, as `corp.example` or `10.8.0.0/16`; used by the system proxy, DNS, rules and TUN alike | Empty |
| Terminal proxy, Turn off the terminal proxy | Two commands to copy: paste the first into a terminal so command-line tools use the proxy while internal addresses skip it; paste the second into the same terminal to stop | — |

| Scenario | Covers |
| --- | --- |
| This Mac | Development servers on localhost and 127.0.0.1 |
| LAN addresses | Private ranges, link-local and multicast; none of it enters TUN |
| LAN names | Internal suffixes such as `.local`, `.lan`, `.home.arpa` and `.corp` |
| Local development names | Reserved names such as `.test`, as Valet, puma-dev and dnsmasq use |
| Containers and VMs | `host.docker.internal`, Kubernetes `.svc` and OrbStack `.orb.local` |
| Public names for local addresses | Services such as `nip.io`, `sslip.io` and `lvh.me` that resolve to local addresses |
| Tailscale and mesh networks | Peers, MagicDNS, subnet routes and short names, detected as they change |
| Other VPNs and split DNS | Reads this Mac's VPN routes and split DNS, such as `/etc/resolver`. A VPN interface that changes more than 4 times in 30 minutes is updated only after it has stayed the same for 5 minutes |

Turn a scenario off only when you do want that kind of internal traffic to go through the proxy (such as reaching a service in `100.64.0.0/10` through a node).

## GeoData

The databases GEOIP and GEOSITE rules look up.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Update automatically | Download them again at the interval below | `geo-auto-update` | Off |
| Interval | How often to download them, 1 to 720 hours | `geo-update-interval` | 24 h |
| Update now | Download again from the links below, in the background; the core loads the files when done | — | — |
| GeoIP, GeoSite, MMDB | Where each downloads from; http or https links | `geox-url` | `geoip-lite.dat`, `geosite.dat` and `country-lite.mmdb` of MetaCubeX/meta-rules-dat on jsDelivr |

The default links are on a CDN reachable without a proxy, so the first download needs no node. If you switch to another source, keep the same file formats.

## Controller

A controller for web dashboards such as metacubexd and yacd. Bowel's own controller is a separate one, and nothing here changes it.

| Setting | What it does | mihomo | Default |
| --- | --- | --- | --- |
| Address | As `127.0.0.1:9090`; empty is off. `0.0.0.0` lets the LAN control it too, so set a secret | `external-controller` | Empty (off) |
| Secret | What dashboards enter to connect; no spaces | `secret` | Empty |

The port can't be one of the inbound ports. Once in a while Bowel's own controller runs on TCP for a run; the page then says so, and these two don't apply.

## MCP

Let agents such as Claude Code read and change Bowel's configuration over MCP.

| Setting | What it does | Default |
| --- | --- | --- |
| When an agent makes a change | Reading is always allowed; a change Asks you first, is Always allowed, or Don't allow refuses it | Ask |
| Claude Code | Run this command in a terminal to add Bowel to Claude Code | — |
| Other clients | A JSON entry for the client's MCP config (stdio); Bowel opens itself when it isn't running | — |

Below them are the MCP server's state, its socket's path, and recent agent changes: when, the outcome (Applied, Denied, Failed), and which client changed what.

## Backup & restore

Back up the settings, Providers, rules and rule sets to a local file or your own WebDAV server, and restore them on another machine.

### What a backup holds

A backup is one `.bowel` file with the settings, the Providers (with subscription links and nodes), the rules and the rule sets they use. **This machine's own settings are left out**, and an import never replaces them: the takeover and the gateway, the mixed port and the HTTP and SOCKS ports, LAN connections (allowed addresses, authentication), the outbound interface, the TUN device's name, developer networks, the controller, the MCP change policy, the Tailscale node, the global shortcut and skin motion. The WebDAV server, its password and the number of backups to keep stay on this machine too.

### Local file

| Setting | What it does |
| --- | --- |
| Configuration file password | Optional. With one, an exported file is encrypted with it, and it opens an encrypted file on import; without, an exported file is not encrypted and holds your subscription links and nodes |
| Export configuration | Export… saves the file where you choose |
| Import configuration (merge) | Adds only the Providers this machine lacks; nothing here is replaced or deleted, and the settings and rule sets stay |
| Import configuration (overwrite) | Replaces this machine's Providers, rules and rule sets, and the other settings that travel, with the file's; this machine's own settings stay. Afterwards Undo last import appears here |

**Merge or overwrite**: if you already use Bowel and only want another machine's subscriptions added, merge. On a new machine or after a reinstall, when it should be just as it was, overwrite. Before an overwrite, Bowel saves the configuration as it is, and Undo last import goes back to it.

**The configuration file password**: the file is encrypted with AES, with a key derived from the password. Bowel doesn't keep the password; without it, the file can't be opened. Importing an encrypted file with no password filled in asks you to fill it in first.

### WebDAV

| Setting | What it does |
| --- | --- |
| WebDAV URL | e.g. `https://dav.example.com/dav`; some services want an app password |
| User | WebDAV user, usually an email address |
| Password | WebDAV password; empty keeps the saved one. If you change the server or user, enter the password again |
| Remote folder | Folder on the server; empty for the root |
| Backup file password | Optional. With one, the uploaded backup is encrypted; empty keeps the saved one |
| Clear backup file password | Remove the saved backup password; later uploads are not encrypted |
| Auto-backup interval | 0 to 720 hours; 0 or empty means only when you click |
| Backups to keep | How many timestamped copies stay on the server; older ones are deleted after each upload. Empty keeps 20, 0 keeps them all |
| Save WebDAV settings | The fields above take effect only once saved |
| Back up to WebDAV | Upload the configuration as `latest.bowel`, plus a timestamped copy |
| Restore from WebDAV (merge), Restore from WebDAV (overwrite) | Download `latest.bowel` and import it as the two local imports do; an overwrite can be undone as well |

Each backup uploads the timestamped copy (`bowel-<date>-<time>….bowel`) first and updates `latest.bowel` only after it; then the oldest timestamped copies beyond "Backups to keep" are deleted. `latest.bowel` and other files in the folder are never deleted, and a copy that can't be deleted doesn't fail the backup. When the server's `latest.bowel` already holds the configuration as it is, nothing is uploaded and Bowel says "Nothing changed: the server already holds this configuration".

**Auto-backup**: with an interval set and saved, Bowel backs up that often while it runs. The first run is one interval after Bowel starts; a failed run waits the interval again. An unchanged configuration isn't uploaded here either.

## About

| Item | What it does |
| --- | --- |
| Versions | Bowel's version, the core's version and state, the running config's path, and the license notes for mihomo, the font and the GeoLite2 data |
| Project | Opens GitHub or this user guide |
| Software update | Check for updates; when there is a new version, download and install it, and Restart now when it is ready. What's new shows the changelog. A development build, or a copy a package manager installed, can't update itself |
| Running config | Show in Finder (Explorer, the file manager) the config file Bowel writes and mihomo runs on |
| Restore defaults | The core's options go back to Bowel's defaults; see below |

Restore defaults resets: everything on the Core, DNS, Sniffing, TUN (but Take over system DNS), Developer networks and GeoData pages, the system proxy's bypass list, Block STUN under TUN on the home page, and every route group's test sites. What stays: the takeover, the gateway and the mode; the mixed, HTTP and SOCKS ports; LAN connections (allowed addresses, authentication); the controller; MCP; and the General page. Route groups, rules and Providers aren't touched.

The running config is written by Bowel from the settings; an edit made to it by hand is overwritten the next time settings are applied.

## Android

On Android the settings are the Settings tab; on a tablet, or a phone turned on its side, the Settings item of the rail on the left. At the top is Takeover, the VPN switch. Below it come the desktop's pages, in the same groups and order, with these differences:

- **Common** has one more page, **Background & VPN**:
  - Unrestricted battery use: whether Android's battery optimization applies to Bowel; Open asks the system to lift it.
  - Allow starting in the background: on phones whose maker adds its own manager of background apps; Open goes there.
  - Always-on VPN: opens the system's VPN settings, where Bowel can be made the always-on VPN, which the system brings back when it stops.
  - Restore the VPN after a restart: on by default. If the VPN was on when the phone turned off, it connects again after the phone starts.
  - Hide from recent apps: Bowel doesn't show when switching apps.
  - Apps that skip Bowel: these apps go online directly, outside the VPN, where no rule reaches them. A change applies the next time the VPN connects; while it is on, the VPN reconnects at once. See [Android](android.md#apps-that-skip-bowel).
- **Devices & data** has one more page, **Tailscale**: Bowel's own Tailscale node; see [Mesh networks and VPNs](headscale.md#on-android).
- **General** has Language, and under Notification, Show network speed in the notification (on by default). There is no Open at login, Start hidden, Lightweight mode or global shortcut.
- **Inbound**: there is no gateway mode. On a phone, Allow LAN connections always comes with a login: turning it on adds a user name and password under Authentication and shows them; without one, the phone doesn't share.
- There is no **MCP** page.

On a phone the search field is at the bottom of the list, above the tabs, and a page opens over the list; back returns to it.
