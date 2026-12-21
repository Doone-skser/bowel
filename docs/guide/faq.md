# Questions

## Coming from another Clash client

From Clash Verge Rev, Mihomo Party, FlClash, ClashX Meta or Clash for Windows: add the same subscription link under Providers, or import the config file. When a subscription or a file is a complete config with route groups and rules of its own, Bowel asks whether to route by them or only use its nodes.

Only one client should take over the system proxy or TUN at a time, so quit the old one first.

## Which protocols does it support?

Those of the mihomo core: Shadowsocks, ShadowsocksR, VMess, VLESS (with Reality), Trojan, Hysteria and Hysteria2, TUIC, WireGuard, AnyTLS, Snell, Mieru, SOCKS5 and HTTP, from a subscription, a Clash config or node links such as `vless://`, `hy2://` and `trojan://`.

## Does it work with Tailscale, WireGuard or a company VPN?

Yes. On a computer, keep their clients running: the networks of mesh networks and VPNs and the DNS split for them are found by themselves and stay off the proxy nodes. Android has one VPN at a time, so Tailscale goes by Bowel's built-in node and WireGuard is imported as a node. See [Mesh networks and VPNs](headscale.md).

## The fastest node can't open ChatGPT or Claude

A node that answers fast can still be one the service refuses. The AI group tests against OpenAI's and Anthropic's APIs, marks a node they refuse as Denied, and leaves it out of the automatic choice; to choose by Claude rather than OpenAI, make Anthropic's site the main test site. See [Why a node shows Denied](routes.md#why-a-node-shows-denied).

## A node has a low delay but downloads slowly

Delay is how fast a node answers a small request. Use Downloads in Choose exit to measure real download speeds, then pick the node yourself: [Download test](routes.md#download-test).

## Some programs still go direct

They don't read the system proxy. Turn on TUN, or on macOS and Linux set them up under Developer tools: [System proxy or TUN](takeover.md#system-proxy-or-tun).

## Windows Store apps lose the network with the system proxy on

Store, Mail, Xbox and other UWP apps run in a sandbox that Windows keeps from connecting to the computer itself, which is where the system proxy points. Under Settings › Inbound › System proxy, Let UWP apps use the proxy adds them all to Windows' loopback exemptions; Windows may ask for an administrator. Undo there takes away only the ones Bowel added. TUN doesn't have this problem: [System proxy or TUN](takeover.md#system-proxy-or-tun).

## Is the order of route groups the order of the rules?

Yes. The order on the route groups page, top to bottom, is the order rules are handled in: the first group with a matching rule decides where a connection goes, however specific the rule and whether or not it is from a rule set (since 0.4.10; before, imported rule sets came ahead of the built-in services' rules). To send ChatGPT through the AI group when a rule set further down also lists `chat.com`, drag the AI group above that group. Rules that a group above takes in full, so that they never match, are pointed out on the page: "… of your rules never match: a group above takes them first".

To send one program (an AI agent, say) out by a node of its own: make a group for it, fix it on that node, add an App rule with the program's process name to the group (open one of its connections on the Log page to see the name under Process), and drag the group to the top. See [Route groups and nodes](routes.md#rules).

## Latency only shows while another proxy app is running

With the other app off, every node times out; with it on, they all have a latency. Usually Bowel can't reach its DNS servers without a proxy, so it can't look up the nodes' names:

1. Update to 0.5.2 or later. 0.5.0 and 0.5.1 used Cloudflare's and Google's DoH by default, which often can't be reached directly from mainland China. Updating puts `doh.pub` and `dns.alidns.com` back if you hadn't changed them.
2. Under Settings › DNS, check that Upstream servers are ones this network reaches without a proxy. If you chose `cloudflare-dns.com` or `dns.google` there yourself, change them. While a Provider is marked Node names not resolved, hover over the mark to see whether the DNS servers gave no answer or the names weren't found.
3. If only one provider's nodes do this, their names may need its own DoH; see the next question.

## My provider resolves its nodes with its own DoH, and its nodes keep going red together

Bowel resolves node names with `doh.pub` and `dns.alidns.com` by default. Some providers' node names resolve properly only through the provider's own DoH; through public DNS every node goes down for a while and then comes back. Under Settings › DNS, add a line to Policy for node names with the domain of that provider's nodes and its DoH, as `+.example.com=https://dns.example/dns-query`. Only those nodes are then resolved by it: your other providers' nodes, and every other lookup, stay as they are. If you'd rather have every node resolved by the provider's DoH, put it in Servers for node names instead, on its own: listed beside a public server, the public server's "no such name" often answers first and wins.

When the subscription is a full config with a `dns:` section, you can also route by its own groups and click Copy its DNS into settings…, which copies its DNS servers, nameserver policies (for node names too) and hosts into Bowel's settings once.

## Send sites with IPv6 to nodes that only have IPv6, and the rest to other nodes

Some nodes, often WireGuard ones, reach the internet over IPv6 only. You can send the sites that have IPv6 addresses to them and leave the others on the nodes they use now:

1. Under Settings › Core, set IPv6 to On. With Auto, IPv6 addresses aren't looked up on a network without IPv6, so these sites never go to the IPv6 nodes.
2. Under Settings › DNS, add a line to Nameserver policy that looks up only IPv6 addresses for these sites, as `geosite:gfw=https://1.1.1.1/dns-query#RULES&disable-ipv4=true`. `#RULES` sends the DNS lookup through the proxy by the routing rules; to ask the server directly, write only `disable-ipv4=true` there.
3. Add a route group that uses the IPv6 nodes, drag it to the top, add the rule `2000::/3` to it, and tick Resolve to match.

Sites with an IPv6 address go to this group, and the route groups below it take the rest. Keep in mind:

- Sites that only have IPv6 go to this group too, whether or not the nameserver policy covers them.
- When a site the policy covers has no IPv6, the core finds no address for it. TCP through a proxy node still works, UDP (QUIC, for example) fails, and through a WireGuard node or directly the site can't be reached. So the groups below should use proxy nodes.
- Leave your nodes' own domains out of this nameserver policy line, or nodes with only IPv4 can't be reached.
- Test an address doesn't look names up, so it says "Depends on DNS result" or shows the fallback for these sites. See where they really go in the [log](activity.md#log).
- Enhanced mode must be fake-ip. With redir-host, apps get no address for these sites and can't open them.

## The same node is slower in Bowel than in FlClash

Both run the same mihomo core; what differs is the settings each gives it. Bowel's IPv6 is Auto by default (on while the network really reaches IPv6), and TCP concurrent is on: together, the core dials a node's IPv4 and IPv6 addresses at once and keeps whichever connects first. So the same node may go over IPv6 in Bowel and always over IPv4 in a client with IPv6 off, and the two paths can differ a lot in speed.

To compare:

1. Read the line under IPv6 in Settings › Core. If it says "On now: IPv6 works on …", set it to Off and test again.
2. If it is still slow, set Process matching on the same page to `strict` and test again.
3. Check that nothing else is limiting it: an accelerator, a traffic manager or security software can make the same node behave differently in different clients.

## How much traffic do speed tests and health checks use?

A delay test is a single request through the node to a test site (such as the default `cp.cloudflare.com/generate_204`, which answers with nothing), so it uses very little; on a metered plan with high multipliers, many of them still count. What runs in the background now:

- For each group on a **fixed node**, one request to its main test site every Test interval (300 seconds by default).
- While traffic passes through a provider's nodes, the core checks that provider's nodes every Health check interval (600 seconds by default); with no traffic it doesn't.
- When the core loads a config (Bowel starting, a setting that changes the config), it tests each provider's nodes once.
- While the window or the menu bar panel is open, only the nodes it shows whose results are out of date are tested.

Only Test all tests every node, at most 8 requests at a time. What really uses data is the [download test](routes.md#download-test): up to 50 MB a node, and up to 20 MB a node each round when Fastest chooses by download speed.

There is no switch to turn tests off. To test less, raise Test interval and Health check interval under Settings › Core, don't choose by download speed, and close the window when you aren't looking at the node list.

## Adding a config fails: "The core can't read this Provider"

That is how versions before 0.4.1 put it. While a full config's own routing was in use, the core first downloaded the config's rule sets directly; when they couldn't be downloaded, loading took so long that Bowel took the wait for a refusal and removed the provider just added. Since 0.4.1 that no longer happens: update first.

When adding fails now, the message is "Not added: with this Provider, the core refuses the new config." followed by the core's reason, or "This config has no nodes at all" (templates from the web often have the subscription line commented out). Deal with the reason; see [When something goes wrong](troubleshooting.md#subscriptions-and-providers).

## No network after turning the proxy and TUN off

When takeover goes off, Bowel puts the system proxy back as it was before and undoes TUN's change of the DNS. If the computer was shut down or Bowel was killed while takeover was on, that didn't happen; Bowel keeps the system proxy settings from before the takeover, and puts them back when you next open Bowel and turn takeover off. If there is still no network, quit Bowel completely (Quit in the tray or menu bar), then check:

- **The system proxy**: whether the system's proxy settings still point at `127.0.0.1:7899` (on Windows, Settings › Network & internet › Proxy). If so, turn it off by hand.
- **DNS**: whether the network adapter's DNS servers are still an address like `198.18.x.x` or the `1.0.0.1` Bowel set. Set them back to automatic and flush the DNS cache (`ipconfig /flushdns` on Windows).
- **Leftover processes**: whether Task Manager or Activity Monitor still shows a process with `mihomo` in its name.

If that doesn't do it, restart the computer. If it happens every time, [open an issue](troubleshooting.md#what-to-attach-to-an-issue) with what you found.

## With a company VPN on, some sites that go direct fail once TUN is on

A company VPN client often needs to see a name being resolved to take over the connections to the company network. With TUN on, programs get a fake address from Bowel (fake-ip) and the core does the resolving itself, so the company VPN doesn't recognize the connections. Under Settings › DNS, add those domains to Fake-IP filter (such as `+.corp.example`), and put `system` in Servers for direct connections, so that they get real addresses, resolved by the system.

## Does Bowel collect any data?

No. It has no telemetry, no analytics and no account. Subscription links, nodes and settings stay in Bowel's data folder on your device, and nothing about them or your traffic is sent to the project. Updates are checked against this repository's releases.

## Is Bowel open source?

Its source is public, and you can read it and build it. Its license, the [PolyForm Noncommercial License 1.0.0](../../LICENSE), is not an OSI open-source license, though: Bowel is free for personal and other noncommercial use, and commercial use, such as work for a company, needs a [commercial license](../../README.md#license).

## Where do I ask?

First look for the message you see in [When something goes wrong](troubleshooting.md). To ask, use [Telegram](https://t.me/+BI3KVgBn7SE3YjVh), or [open an issue](https://github.com/21stware/bowel/issues) on GitHub.
