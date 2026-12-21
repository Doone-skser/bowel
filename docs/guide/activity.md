# Home, Log and the menu bar

This page covers the places used most from day to day: the cards on the home page, the connections and the core log on the Log page, the menu bar panel, and the global shortcut.

## The home page

On a computer, the window's Proxy page is a board of cards. Click a card and it grows in place while the others shrink to summaries; × (Collapse) puts it back.

<img src="../../site/shots/home-en.webp" width="880" alt="The home page">

- **Current exit**: the node Other traffic leaves through now, its delay, its place, which provider it comes from, and whether it was picked by hand or is the auto-picked fastest. Opened, it has Change node and Auto-pick fastest. Its menu, Show another route group, shows another group's exit instead.
- **The map**: a line from You to each route group's exit; thicker lines carry more traffic, and dots are downloads flying from the exit to You: closer together the faster the download, quicker the lower the delay, and none without traffic. The darker side of the map is where it is night now. Opened, drag to pan, pinch to zoom, tap to close. Before takeover, or with no nodes yet, it says so.
- **Mode**: rule, global or direct.
- **Takeover**: whether the system proxy or TUN is in effect, the port, and whether the LAN may connect; see [Takeover, TUN and the exit lock](takeover.md).
- **By rule**: the node each route group uses now.
- **Speed now**: the live download rate, under it the upload rate and today's download.
- **Who's using it**: the app downloading the most now; opened, the next few.
- **Just now**: the latest connections, which app went where, by which route group.

In a large window (about 1320×780 and up, such as full screen) the page has a wide layout: the nodes to choose from are listed under Current exit, the group exits are a full table, and Apps and Recent events show more; in a larger window still, text and controls are drawn larger too. Click a route group in the table and its nodes show at the left. Opening another card folds the table to a strip and leaves Current exit where it is.

<img src="../../site/shots/map-en.webp" width="880" alt="The exit map">

## Log

The Log page on a computer, and the Activity tab on Android, list every connection through Bowel, and the core's log. The head shows the number of connections, the download and upload rates now, and today's traffic.

<img src="../../site/shots/activity-en.webp" width="880" alt="Log">

While Bowel is not taking over, only apps pointed at its port show up here, and the page offers Turn on in Proxy →.

### Connections

**Filters.** On a computer:

- The search box looks through domains, IPs, apps, nodes and rules; `app:`, `route:`, `node:` and `host:` search one of them only.
- The status: Active, Closed, Failed, Blocked or All, each with its count.
- The route group: All routes or one group.
- The App and Network (TCP, UDP) menus on the right.

On a phone, the search box is at the bottom, within the thumb's reach, and takes the same words. Filter beside it opens a sheet with the status and the fields (node, route group, rule, app, source, network, host), each value with its count; a field can be turned into "is not". The conditions chosen show above the search, and a tap removes one.

**Sorting.** On a computer, click a column's title: app, target, rule, route · exit, rate, down, up and time all sort, numbers largest first. On a phone, choose Sort and Order (descending or ascending) in the Filter sheet.

**Pausing.** While it updates live the head says Live; ❙❙ Pause holds the moment so you can read it, and ▶ Resume goes on. On a phone, tap Live at the bottom to pause, and again to resume.

**Closing.** An active connection has a close button at the end of its row. Close filtered (on a phone, the button in the line above the list) closes every active connection the filters show, after a second click.

**Details.** Click a connection to open it: process, target and target IP, network, start time, the rule it met, the chain, the exit and the traffic; for a failed one, the error; and for a blocked one, why.

- **Rule**: which rule it met, marked Yours when it is one of your own. View goes to where that rule is on the Routes page.
- **Chain**: app → route group → the groups and nodes it went through. For a failed connection the last step is red, so you can see where it broke; a proxy chain's entry and landing show here too, see [Proxy chains](chain.md).
- **Why it was blocked**: a blocked connection is listed under the route group it belongs to, with the reason, such as AI · Block QUIC: the group blocks QUIC; its exit is locked and the node carries no UDP, or takeover is off; it has no usable node; Block STUN is on; or the gateway device is set to be blocked. One that only says Block met a rule of the Block group. The core log says the same.
- **Copy domain**: copies the connection's domain, or its IP when it has none.
- **Related logs**: goes to the core log, searching for that domain.

### Sending a site by another route group

Send via… in a connection's details adds a rule there and then:

- The first choices, "Send openai.com via:", cover the whole site: a connection to `api.openai.com` gets a rule for `openai.com` and the names under it. Each route group shows its exit now.
- "Only api.openai.com via…" covers that one name.
- "Everything from Safari via…" makes a rule for the app (offered when the core can tell which app connected). On macOS a rule for Safari doesn't reach its pages, and the menu says so.
- When a rule of yours already covers the connection, Remove this rule is there.
- Manage rules… opens the Routes page.

A connection with no domain gets a rule for its IP. Once the rule is added, the old connections are closed and reconnect the new way. These rules go into the group's Added by me service, where the Routes page can change or remove them; see [Route groups and nodes](routes.md#rules).

On a phone, tap a connection: the same details, Send via… included, open in a sheet from the bottom.

While a provider's own config routes the traffic there is no Send via…; see [Providers](providers.md#a-complete-config-its-routing-or-only-its-nodes).

### The core log

On a computer, the Core log tab is the output of the mihomo core, the last 2,000 lines. It can be searched, and narrowed to Debug, Info, Warning or Error. That choice only filters what is shown; how much the core writes is Log level under Settings › Core.

On a phone, switch to Log at the top of Activity. Filter chooses the level (All, Debug, Info, Warning, Error); Export these N lines saves what is listed, to attach when asking for help; tap a line to see it whole and copy it.

### Devices

With gateway mode on, the Log page has a Devices tab: the devices going through this computer, their addresses and traffic; see [Gateway mode](../gateway.md).

## The menu bar panel

On macOS and Windows, a click on the menu bar (tray) icon opens the panel, a double click the main window, and a right click the menu. On Linux a click opens the main window, and the tray icon has the menu.

<img src="../../site/shots/panel-en.webp" width="440" alt="The menu bar panel">

The panel has:

- The state and the Takeover switch; when something needs attention (a plan about to end, say), a line under it with a button.
- The download and upload rates now, and today's traffic.
- Node: the nodes of Other traffic, Auto (fastest + failover) and the fastest few, one click to switch; All nodes… opens the window.
- Mode: rule, global, direct.
- Copy terminal proxy command: copies a line that puts a terminal on the proxy, such as `export http_proxy=http://127.0.0.1:7890 https_proxy=… no_proxy="localhost,127.0.0.1,::1" …`, with Bowel's mixed port; with fish it is written with `set -gx`. Paste it into a terminal window and the commands in that window go through Bowel. To have every new terminal do so on macOS and Linux, use the developer tools; see [System proxy or TUN](takeover.md#system-proxy-or-tun).
- Open Bowel (⌘O) and Quit Bowel (⌘Q).

The menu has the Takeover, System proxy and TUN switches, the Provider submenu (tick to enable or disable, see [Providers](providers.md#managing-them)), the nodes, the mode, Open Bowel, Settings… and Quit Bowel.

### Network speed in the menu bar

Turn on Show network speed in the menu bar under Settings › General, and while taken over the live download and upload rates stand beside the icon. On macOS, Show the speed on two lines puts upload on top and download below, which takes less room.

- On Windows it is Show network speed on the tray icon: a tray icon has no text beside it, so the rates show when you hover over it.
- On Linux it is Show network speed beside the tray icon; some desktops' panels don't show that text.

## The global shortcut

Global shortcut under Settings › General sets a shortcut that works anywhere and shows or hides Bowel's window. Click Click to record, then press the keys:

- Hold ⌘, ⌃ or ⌥ with it (Ctrl, Alt or Super on Linux, Ctrl, Alt or Win on Windows); a function key can stand alone.
- Escape stops recording; × (Clear the shortcut) takes it away.
- When another program holds the keys, Bowel says it can't use the shortcut.

## Backup and restore

Settings › Backup & restore exports the settings, providers, rules and rule sets as one `.bowel` file, to import on a new computer or after a reinstall; this machine's ports, LAN and TUN settings are not in it. With a Configuration file password, the file is encrypted with it. There are two imports: Import configuration (merge) only adds the providers this machine lacks, and Import configuration (overwrite) replaces the providers, rules and rule sets, with Undo last import afterwards. A `.bowel` file dropped on the window is imported too, after asking for its password. The same page sets up WebDAV, to keep the backup on your own server.

Every option is described in the [settings reference](settings.md#backup--restore).
