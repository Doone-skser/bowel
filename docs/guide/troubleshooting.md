# When something goes wrong

This page is ordered by the messages Bowel shows: copy the line you see and search for it here. Each entry gives the message as shown, what it means and what to do. A "…" stands for the part that changes, such as a node's name, a port or the reason the core gave.

## Where messages show

- **The desktop window**: in the title bar, right of the tabs. Only the most pressing one shows at a time; hover over it for the details. Some come with a button, such as Take over again, Authorize or Change node.
- **The tray or menu bar**: the grayed line in the menu.
- **The command line**: at the end of the first line of `bowel status`; `bowel status --json` has `text` and `detail` under `issue`.
- **A provider's error**: on that provider's row on the Providers page.
- **Android**: on a phone, a chip on the controls at the bottom of the Control tab, with how many more there are; tap it for the list and their buttons. On a tablet or a phone on its side, the light at the top of the rail.

## Subscriptions and providers

An error while adding or updating a subscription shows as a message, and stays on the provider's row on the Providers page. **When an update fails, Bowel keeps the copy it last downloaded**, so one failed update doesn't take the nodes away.

### Downloading the subscription failed: …

Bowel couldn't download the subscription link. After the colon is why: no connection, a timeout (30 seconds), or a status from the server such as `404 Not Found` or `403 Forbidden`. The message never carries the link, which holds your token.

- `404`, `403`: the link has expired or was reset. Copy a new subscription link from the provider's site.
- No connection or a timeout: open the same link in a browser. Some providers' subscription addresses can't be reached from some networks; try another network, or update again while the nodes work. With working nodes, you can turn on Download subscriptions through Bowel under Settings › Core › Testing.

### The subscription link returned a web page, not a node list

The link opens, but what comes back is a web page (HTML), not nodes. Usually the link copied was the provider's home page or account page rather than the subscription link; the provider may also have answered with an error or a verification page just then. Copy the subscription link marked Clash or mihomo from the provider's site.

### No nodes found: the content is not a Clash config, node links or a Base64 subscription

Something was downloaded, but no nodes could be read from it. Bowel reads Clash configs (with `proxies:` or `proxy-providers:`), node links one to a line, and node links encoded as Base64. Providers usually offer the subscription in several formats; use the Clash one.

### The content is empty

The pasted text, the chosen file or the subscription's answer is empty. If it is a subscription's answer, check on the provider's site that the subscription is still valid.

### Not recognized: paste a subscription link, node links or a Clash config

What was pasted is not a single link starting with `http://` or `https://`, not node links such as `vless://` or `hy2://`, and not a Clash config with `proxies:`. Check that nothing was left out or copied along with it.

### This config has no nodes at all: its proxies and proxy-providers are both empty, or still commented out. Put nodes or a subscription link in the file, then add it

The full Clash config being added has no nodes: `proxies` is empty, and `proxy-providers` is empty too or commented out with `#`. Config templates from the web often come like this, with a `YOUR_URL` placeholder to fill in. Remove the `#` at the start of that line, put in your own subscription link, and add it again.

### Not added: with this Provider, the core refuses the new config. The config check failed: …

The content was read, but with it added the mihomo core refused the new config, so Bowel took it out again and the config stays as it was. After the colon is the core's own reason, such as a node missing a field or a protocol the core doesn't know. Fix the file as the reason says, or use another format of the subscription. Before 0.4.1 this read "The core can't read this Provider: …"; see [Questions](faq.md#adding-a-config-fails-the-core-cant-read-this-provider).

### The config check failed: …

After a change of settings, a switch of routing or a provider's update, Bowel has the core take the new config; this is what the core refusing it looks like, followed by the core's reason, or "The core gave no answer within 30 seconds" when it said nothing. The core goes on with the config it had, and the network is not affected. The reason usually names the setting or node at fault; change it back. If it makes no sense, [open an issue](#what-to-attach-to-an-issue) with the whole message.

### …: the last update wasn't applied; the routing is unchanged

You are routing by a config's own groups (Merge or Overwrite, in How it's used… under More on the Providers page), and what this update downloaded can't be used: it has no route groups any more, or the core refuses it. Bowel keeps the last one, so the routing doesn't change. Hover over the message for the reason, which starts with "This update wasn't applied; the last one stays:". It is usually a problem in the provider's config; update again later, and if it persists, ask the provider.

### This config's routing can't be read; Bowel's routing is in use

The config in use no longer has route groups that can be read (say the file was replaced by one without `proxy-groups`), so Bowel went back to its own route groups and traffic is still routed. Hover over the message for the reason. Once the config is fixed, select it on the Providers page and choose Merge or Overwrite again in How it's used… under More.

### … of this config's rule sets haven't been downloaded

The config in use names `rule-providers`. The core downloads them itself, directly and not through a node, and these are still empty; the rules that use them match nothing until they arrive. The details list the addresses the core downloads from. Rule sets are often on GitHub, and stay empty when it can't be reached directly from this network: point the config at a mirror that can be, or go back to Bowel's routing.

### This config's subscription … has no nodes yet

As above, but what is empty is one of the config's own `proxy-providers` subscriptions, which the core downloads directly. Check that the address opens from this network.

### No nodes yet; traffic is going direct

There are no nodes at all: no provider has been added, or every provider is disabled. Click Add Provider. With the [exit lock](takeover.md#exit-lock) on, a locked group's connections are refused rather than sent direct, and the details say which groups.

### … has expired / … is out of data

What the provider tells Bowel about the plan in the subscription: it has ended, or all its data is used. Its nodes most likely no longer connect. Renew, then update the subscription on the Providers page. When the provider gave its website, the message has a Renew button.

### … is almost out of data / … expires in … days / … expires today

Over 90% of the data is used, or the plan ends within 7 days. Renew while the nodes still work: once it lapses, the provider's site may not open.

## The core and its port

### The core isn't running

The mihomo core isn't running, and no traffic gets through. The details say why it stopped:

- **The core quit unexpectedly: …**: the core quit by itself; after it come its exit status and the last two lines it logged. Bowel starts it again, waiting longer each time it keeps quitting, up to once a minute. If it keeps happening, see what the [core log](#core-errors-as-mihomo-writes-them) said before it quit.
- **The core took too long to start: …**: the core started but wasn't ready within 15 seconds; after it are its last lines. Quit Bowel and open it again; if it persists, look at the core log.
- **No mihomo core at …; run scripts/fetch-core.sh first**: only in a build of your own from source. Run the script to fetch the core.

### The proxy port can't be opened

The core runs, but its proxy port isn't listening, so nothing answers where the system proxy points. The details are usually:

> Port … is taken by another program or reserved by the system, so the proxy isn't listening. Close that program and restart Bowel, or choose another port

Most often another Clash client is still open on the same port (Bowel's default is 7899). Quit it and restart Bowel, or change Mixed port under Settings › Inbound. If the system has reserved the port, changing it is the only way.

## Takeover, TUN and DNS

### Couldn't take over the system proxy

Bowel couldn't write the system's proxy settings; the details are the system's reason. Click Take over again. If the button is Authorize, the system wants an administrator to change the proxy settings: after one authorization, programs under your account can change the system proxy and the DNS servers without a password.

### Another program changed the system proxy

The system proxy Bowel set was changed by another program, and web traffic isn't going through Bowel now. The details are "Now points at …" (another address) or "The system proxy was turned off". It is usually another proxy client, a VPN or company security software. Quit that program and click Take over again; if it keeps changing it back, use TUN.

### Windows refused the bypass list (ProxyOverride); one with only this machine and local networks is in use

The system proxy is taken over, but Windows refused the Bypass list under Settings › Inbound › System proxy, so Bowel wrote one with only this machine and local networks. The other form, "…the one the system had is unchanged", means the system's own list was kept. What was refused is in the log and in `takeover.written` of `bowel status --json`; remove that entry from Bypass and take over again.

### TUN isn't working

TUN is on, but the core didn't bring the TUN device up, so TUN isn't taking traffic; everything else works. The details read:

> The core didn't bring the TUN device up, so TUN isn't taking traffic: …. Turning TUN off and on tries again

After the colon is the core's reason; without one, search the [core log](#core-errors-as-mihomo-writes-them) for `Start TUN listening error`. Turn TUN off and on once.

### The core TUN runs on didn't start; everything else works: …

TUN uses a core installed on its own with administrator rights. That core didn't start, so Bowel runs the ordinary one in its place and everything else works. After the colon is why; the usual reasons are under [TUN authorization failures](#tun-authorization-failures).

### The TUN core needs updating

This version of Bowel has a newer core and TUN still runs the old one. Click Update and authorize once to replace it; the network drops for a few seconds.

### TUN lacks the authorization to set the system DNS / System DNS isn't pointed at TUN

Only on Linux with systemd-resolved. The TUN device is up, but the system's lookups aren't sent to it, so rules by domain don't apply to traffic that doesn't use the proxy port (what uses the port is not affected).

- If the details say "This installation lacks the authorization that lets TUN set the system DNS (needed since Bowel 0.4.0)": click Authorize to add it; the network drops for a few seconds. With no window, run `bowel tun on`.
- If they say "systemd-resolved has no DNS servers for the TUN device": the system didn't accept the core's request to set them. Turn TUN off and on, and allow it if the system asks.

### System DNS goes around TUN, so rules by domain don't match

TUN is on, but the system's DNS queries go around it, so rules by domain see only an address and don't match. The details are one of these:

- **Couldn't point the system's DNS servers into TUN: …**: Bowel's change of the system's DNS failed. Click Retry; if the button is Authorize, authorize once.
- **The system's DNS server … is on the LAN, so queries don't enter TUN, and “Take over system DNS” is off.**: the system asks a DNS server on the LAN, such as the router's, and TUN leaves traffic to the LAN alone. Click Take over, or turn on Take over system DNS under Settings › TUN.
- **The system's DNS server … is on the LAN, so queries don't enter TUN. Set it to a public address (as 1.0.0.1), or turn on systemd-resolved.**: Bowel can't change it for you on this computer; do as it says.
- **Bowel has set every network service's DNS, yet the system still asks Tailscale DNS (…). Turn off "Use Tailscale DNS" in Tailscale (or run `tailscale set --accept-dns=false`); Bowel will continue handling MagicDNS and Split DNS automatically.**: Tailscale is taking over system DNS and bypassing TUN. Turn off **Use Tailscale DNS** in Tailscale's menu or via CLI; Bowel continues routing MagicDNS and Split DNS through Tailscale.
- **Bowel has set every network service's DNS, yet the system still asks … (a VPN or a profile may set it).**: a VPN or a profile decides which DNS the system uses. Turn that VPN off, or look at which profiles are installed in System Settings.

### ufw or firewalld is on: with the … stack it may drop TCP on TUN that doesn't use the proxy port, which then times out

A note on Linux, not an error. ufw drops incoming packets by default, and with the system and mixed stacks, TCP on TUN that doesn't use the proxy port then times out. Set Stack to `gvisor` under Settings › TUN, or run `bowel settings set tunStack gvisor`. If the firewall already lets the TUN device in, ignore it.

### TUN authorization failures

Turning TUN on for the first time asks for an administrator's authorization once (see [What TUN asks for](takeover.md#what-tun-asks-for)). When that doesn't go through:

- **The authorization was canceled**: the dialog was closed. Turning TUN on asks again.
- **The User Account Control prompt was canceled, or nobody answered it within about 2 minutes; turn TUN off and on to be asked again** (Windows): every start of TUN's core asks UAC, and a prompt left unseen in the taskbar is canceled after about two minutes.
- **The installation didn't finish after the authorization (exit code …): it stopped at …** (Windows): the authorization was given, but the installation failed at one step; after it come that step and what Windows said.
- **Couldn't start TUN's core as administrator: …**, **No core appeared within … seconds of starting it as administrator**, **The core quit as soon as it started (exit code …)** (Windows): the core with administrator rights didn't come up; see the reason and the [core log](#core-errors-as-mihomo-writes-them).
- **pkexec was not found: install polkit, which the authorization goes through** (Linux): install your distribution's polkit package.
- **No polkit agent is running, so the system can't ask for the authorization…** (Linux): usual over SSH, or on a desktop that starts no agent. Start one in the desktop session (polkit-gnome or lxqt-policykit, say) and try again.
- **The file system of … is mounted nosuid, so the core can't get the rights TUN needs there** (Linux): Bowel is on a partition mounted `nosuid`; move it elsewhere.
- **There's no /dev/net/tun** / **Can't open /dev/net/tun** / **Bowel runs as root without NET_ADMIN** (Linux, mostly in a container): run the container with `--device /dev/net/tun` and `--cap-add NET_ADMIN`.
- **Authorization failed: …**: any other reason, in the system's words.

## Nodes

### …: … is down, switched to …

A Fastest or Fallback group found the node it used down, and has moved to another. This tells you what happened and needs nothing from you; View opens the Log page. The message goes once the node it left answers again.

### …: … failed the speed test

The node a group uses failed its last test on the group's main test site. It may be a moment's failure: click Test all in the node list to test again. If it stays down, pick another node. A group with a fixed node doesn't switch by itself.

If the group is an imported config's and its nodes only reach a private network, give it [a test URL of its own](providers.md#a-test-url-for-one-group).

### …: … is refused by …

The node works, but the group's main test site refuses it (OpenAI answers 403 to exits it doesn't serve, for one). See [Why a node shows Denied](routes.md#why-a-node-shows-denied).

### …: its fixed node … is down

The group is fixed on one node, and that node tests as down. A fixed node doesn't switch by itself, so the group can't connect now. Click Change node, or Use all nodes.

### …: every node on its list is down

None of the nodes on the group's fallback list works. Click Edit order to add some, or Use all nodes.

### …: no usable node in its range (…)

A Fastest group picks only within the range you set (in brackets: regions, sources, picked nodes), and every node in it tests as down. A range is never widened on its own, so the group can't connect now. Click Change range, or Use all nodes.

### …: every node is down

A group under the exit lock has no node that works, and its connections are refused rather than sent direct. Click Change node.

Only a node that has been tested counts as down; one not tested yet counts as working, so these don't appear out of nothing. When ", and … more route groups" follows, other groups can't connect either; once this one is dealt with, the next shows.

## Updates

### Update failed

Bowel couldn't download or install the new version; hover over it for why, or see Software update under Settings › About. Click Retry. If it keeps failing, download the installer from [Releases](https://github.com/21stware/bowel/releases) and install it over this one.

### The update did not finish: still on …

The new version was downloaded and installed, but after the restart the old one still runs. Click Dismiss, then Check for updates under Settings › About to try again, or install from Releases by hand.

### Could not check for updates: …

Check for updates under Settings › About didn't succeed; after the colon is why. The check reads this repository's Releases on GitHub; try again later.

### This copy cannot update itself: it is a development build, or its package manager updates it

A development build of your own, or a copy the system's package manager updates, doesn't update itself. Update it the way it was installed.

## Android

When the VPN fails on Android, the message shows where the others do: on a phone, the chip on the Control tab's controls; on a tablet, the light at the top of the rail.

### The VPN permission was not given

Android's dialog asking whether Bowel may set up a VPN was declined. Turn takeover on again and allow it.

Android also has one VPN at a time: when another VPN app (another proxy client or the Tailscale app included) is turned on, the system takes the VPN from Bowel and Bowel's takeover turns off. Turn the other VPN off and turn Bowel's on again.

### Other lines from the core

When the core quits by itself, the message is the last lines it logged; see the next section.

## Core errors as mihomo writes them

Many errors aren't Bowel's words but the mihomo core's, passed on as they are. They look like this:

```text
time="…" level=error msg="…"
```

The reason is in `msg`, such as `dial tcp …: i/o timeout` (the node couldn't be reached), `dns resolve failed` (a name didn't resolve) or `proxy … not found` (the config names a node that isn't there).

The full core log is:

- On the desktop: the Core log tab of the Log page, which filters by level and searches. Set how detailed it is with Log level under Settings › Core; `debug` helps while you look into something.
- On the command line: `bowel logs` shows the last 50 lines, `bowel logs -f` keeps printing, `bowel logs -f --level warning` shows only warnings and errors.
- On Android: Log on the Activity tab.

## What to attach to an issue

When you [open an issue](https://github.com/21stware/bowel/issues) on GitHub or ask in the [Telegram](https://t.me/+BI3KVgBn7SE3YjVh) group, include:

- Bowel's version (`bowel version`, or Settings › About) and the system's;
- the whole message, with the details that show when you hover over it;
- the output of `bowel status --json`;
- the core log around the time it went wrong (`bowel logs -n 200`).

Mask subscription links, tokens, server addresses and passwords before posting.

See also [Questions](faq.md).
