# Route groups and nodes

Bowel sorts traffic by purpose into route groups, and each group has its own node: AI services can go out through one exit and streaming through another, while sites in mainland China go direct.

<img src="../../site/shots/routes-en.webp" width="880" alt="Route groups">

## The built-in groups

| Group | What it holds |
| --- | --- |
| AI | OpenAI, Claude, Gemini, Perplexity and more |
| Streaming | YouTube, Netflix, Spotify, Disney+ and more |
| Dev | GitHub, npm, Docker, PyPI, Go and more |
| Direct | Mainland China sites and the LAN, never through a node |
| Block | Connections matching its rules are refused |
| Other | Traffic no rule matched |

Groups are matched in order, top to bottom, and only Other stays last. Drag a group's handle in the route group list to move it (on a phone, Reorder at the bottom of the list, then the up and down arrows; [without the window](#without-the-window), `bowel route move`): with Block at the top, for instance, its rules win over equally specific rules in other groups. You can add groups of your own.

On a phone, open a group, tap **Rename**, enter the new name and tap **Done** above the keyboard.

Addresses on the LAN, Tailscale and company VPNs go direct whatever the groups say, in global mode too; [developer networks](../dev-network.md) says which and why.

## Choosing a node

Click a group on the home page and choose its exit. Its node strategy is one of:

- **Fixed node**: the node you picked, and no other. If it stops working, the group can't connect until you pick another.
- **Fastest**: Bowel tests the nodes and uses the one with the lowest delay on the group's main test site. You can narrow the candidates by region, source, and individual node. In the node picker, **Only these** keeps just the picked nodes and **All but these** excludes the picked nodes. Both modes apply the region and source filters. Existing picks still use **Only these**. **All** clears the node picks and resets the node filter to **Only these**.
- **Fallback**: the nodes in the order you set, the first that works.

Two more choices use none of the group's own nodes. Its node strategy is kept and comes back when you switch back:

- **Same as Other**: the exit Other uses now. When Other changes node, so does this group; when Other goes direct, so does this group. Other itself doesn't have this choice, and neither does a group whose exit is locked.
- **Direct**: no node, through this machine's network.

Test all, in the node list, measures every node again.

### Block QUIC

A group that goes by a node has a Block QUIC switch under its strategy, off by default. On, the group's QUIC (UDP 443, which HTTP/3 uses) is refused, and sites and apps fall back to TCP, still through the group's node. When a node throttles or drops UDP, or carries none, this is often steadier.

- It is this group's alone: other groups' QUIC, and direct QUIC, are untouched.
- Some voice, video call and other real-time features use UDP 443 and may be affected.
- Only UDP 443 counts; QUIC on another port is not among it.
- While the group goes direct (or follows an Other that goes direct) it does nothing: the switch is hidden and the setting kept. Direct and Block have no such switch, and neither does a Provider config's own routing.
- It goes with the exit lock: the lock refuses the UDP the node can't carry, this the group's QUIC.
- From the command line: `bowel route quic <group> on`; agents use `blockQuic` of `set_route_strategy`.

## Test sites

Delay depends on where it is measured, so each group has test sites of its own. Open Test sites in the group's node list:

- The first is the **main** target: the node list's delays and Fastest go by it. To change it, click Make main beside another site.
- The others are only tested through the current node, for reference.
- Add a site by its address, or Reset to the defaults.

A group of an imported config has a test URL instead: see [a test URL for one group](providers.md#a-test-url-for-one-group).

### Why a node shows Denied

The APIs of OpenAI and Anthropic answer 403 to exits they don't serve, before they ask for a key. So the AI group's default test sites are `api.openai.com/v1/models` and `api.anthropic.com/v1/models` (no key is needed, and nothing about your account is sent), and a node that gets 403 there shows **Denied** instead of a delay. Fastest and Fallback leave it out; Timeout means nothing answered at all.

- Fastest goes by the main site alone, OpenAI by default. To choose by Claude, make Anthropic's site main.
- Gemini has no signal that tells without a key, so it is only tested for an answer.
- A 403 can also mean that one address is flagged, so Bowel says Denied, not why.
- A group on a fixed node is only told, not switched.

## Download test

A low delay says a node answers a small request quickly, not that it downloads fast. Downloads, beside the search box in Choose exit, takes the five nodes with the lowest delay on the group's main site among those the node list shows (Fastest's scope, or the region picked above it for Fixed node and Fallback, and only what the search finds when there is one), and the node in use, and downloads a test file through each, one after another: up to 5 seconds or 50 MB each. The rates show in a column of the node list.

- A dialog first lists the nodes and the most traffic it may use. Mind it on a metered subscription; some providers don't allow speed tests.
- Nothing is switched to: you choose.
- Fastest can also choose by download speed: set By to Download speed, and every 6, 12 or 24 hours a round tests the five nodes in scope with the lowest delay (and the one in use), 20 MB at most each, and moves to the fastest download; the node in use stays if it came within a fifth of it. Downloads then reads Test round now: it runs the round at once and switches by its result, and the next round is counted from then. Rounds run with takeover off too, since apps pointed at Bowel's port go by the groups all the same.
- When three or more nodes come out within a fifth of each other, your own line is likely the limit.
- The test file is Cloudflare's by default; change it under Settings › Testing › Download test file.
- On a phone it is the same Test menu above the node list. The command line has no test you start yourself. Choosing by download speed can be set from the command line too: `bowel route strategy <group> --by download --every 12`.

## Without the window

A Bowel with no window, under `bowel daemon` or in Docker, is set up the same way from the command line, the full-screen `bowel tui` or an agent: groups are made, ordered and named, and given a strategy, a range, a way of choosing and test sites.

```bash
bowel route new Work --at 1                       # a group of your own, tried first
bowel rules add corp.example Work                 # what it takes
bowel route order Work "🇯🇵 Tokyo 02" "🇸🇬 Singapore 01"   # Fallback, first preferred
bowel route scope Work --regions JP,SG            # Fastest's range, for when it's on Fastest
bowel route sites Work https://intranet.corp.example   # its main test site
bowel route show Work                             # all of it
```

Every command is in [the command line page](../cli.md#route-groups). While a Provider's own config routes the traffic, its groups are used and these commands refuse (`bowel route sites` still sets [one group's test URL](providers.md#a-test-url-for-one-group)); `bowel routing bowel` goes back to Bowel's own.

## Rules

A rule sends matching connections to a route group: by a domain, a keyword, an IP range, a GeoSite / GeoIP list, or an app. Rules live on the Routes page (on a phone, open a group from the Route groups cell on the Control tab): each route group holds **services**, such as OpenAI and Claude in the AI group, and a service is a set of rules. Open a service to add a rule (choosing its Match), or to edit, turn off or delete one. Deleting a rule, or a service of your own (from More, which names it), asks first and shows what goes: the whole rule, or how many rules the service takes with it; Cancel leaves everything as it was.

Rules made with Send via… on the Log page go into that group's Added by me service; see [Sending a site by another route group](activity.md#sending-a-site-by-another-route-group).

### Testing an address

Test an address, at the top of the Routes page: type a domain or an IP, and Bowel says which route group, service and rule it meets and where it leaves now; View goes to that rule. It looks inside GeoSite and GeoIP lists and rule sets too. In rule mode, if no rule matches, it shows the fallback; rules for apps, or for the IP a name resolves to, are only decided when the connection opens. On a phone, tap Test at the bottom of the Activity tab.

From the command line:

```bash
bowel rules add openai.com ai     # send openai.com to the AI group
bowel rules test api.openai.com   # which rule and group an address meets
```

In the Log, each connection shows its app, destination, rule, exit and speed, and can be sent to another group from there: see [Home, Log and the menu bar](activity.md#log).

### Managing services

Open a route group; on a service you can:

- **Move to…**: hand the whole service to another route group, say GitHub from Dev to the AI group's nodes.
- **Move a service here…**: bring another group's service into this one.
- **Own group**: split the service off into a new route group, so it can have a node of its own. Offered when the group has two services or more.
- **Turn off / Turn on**: off, its traffic goes back to Other, and its rules are kept.
- **Reset**: puts back the rules of a built-in service you changed.
- **Renaming and Delete**: only for services of your own (＋ New service). Built-in services can't be renamed or deleted; turn off one you don't want.

### Rule sets

＋ Import rule set (on a phone, at the top of a group's services) brings in rules someone else maintains, whole, as one service: paste a link to a rule set, or Choose file… for a local `.yaml` or `.list` file. Bowel downloads and checks it first, and says how many rules it has and how many unsupported ones it skipped; one already imported is pointed out, with its group.

- Matching traffic goes by the group it is in, tried where it stands like the group's other rules: groups above go first.
- A rule set from a link updates daily, or with Update; a local file doesn't update by itself, and has Read again. When an update fails, the last rules stay in use.
- It moves, turns off and goes like any other service; only its rules are kept by the source and can't be edited one by one.

### Service packs

A service pack is one service written down by someone else: its sites, its rule sets, the apps whose traffic is all of it, and what exit it needs. ＋ Import service pack (next to ＋ Import rule set) takes a link or a local `.yaml` / `.json` file; GitHub and gist page links work too. A service pack pasted into Import rule set, or dropped on the window, is recognised and offered as a pack.

The same dialog lists the **pack gallery** first: packs reviewed in the [Bowel repository](https://github.com/21stware/bowel/tree/main/packs) and published at `bowel.dev/packs/`. Bowel checks the gallery's signature and the file's hash before showing the confirmation, so a pack from it is exactly what was reviewed. Anyone can add one with a pull request; `packs/README.md` says how.

Type in **Search packs** to narrow the list. It looks in names and descriptions in every language, tags and ids; the name of a built-in service, such as Netflix, finds the route group it comes in. Packs you haven't imported are listed first.

Nothing is added before you confirm. The panel shows where the pack comes from, the group it goes into (one named in the pack, a new group named after the service, or one you pick), the apps on each platform with what an app means (all of its traffic, wherever it connects), how many sites and rule sets and where the rule sets come from, and which rules now in other services it takes over, such as "chatgpt.com and 4 more are now in OpenAI and will be here after import". The exit it asks for (a region, the exit lock, blocking QUIC) is filled in and can be changed; it applies to the whole group. Settings this version doesn't support yet are listed as ignored. Cancel leaves nothing behind.

- After import it is a service like the built-in ones: turn rules off one by one, move it, turn it off. Its apps are tried first, before rule sets and site rules.
- It updates daily, or with Update; a pack from the gallery updates when the gallery has a higher version. An update changes only the rules; the exit settings and your changes stay. Apps an update adds don't take effect until you agree on the service.
- Delete service pack removes its file, rules and rule sets, and gives rules it took over back to the services they came from.
- While routing comes from an imported config, packs are installed but paused, like the rest of Bowel's routing; with [Merge](providers.md#merge) they apply.
- Backups carry service packs.

#### Group packs

A group pack is a route group and the services in it. It is imported from the same places and confirmed the same way as a service pack. The panel lists the new group, its exit settings (which you can change), the rules it takes over from other services, and each service with its sites, rule sets and apps. Confirming makes the group and its services at once; the group goes by the pack's name unless you give it yours.

- Its services can be moved to other groups and turned off, and their rules turned off one by one, but they can't be deleted one at a time.
- An update changes only the rules and keeps your changes. A service an update adds shows at the top of the group's Rules, and an app it adds on its service; neither takes effect until you agree. A service the pack drops is removed; one you had moved to another group stays there as your own.
- When you delete the group, "Also delete the group pack" is ticked: every service of the pack goes, rules it took over go back to the services they came from, and your own rules and services go to the group you choose. Unticked, the pack's services go there too, and keep updating.
- Restore groups brings it back within 90 days. If the pack was deleted with it, Bowel reads the pack again and asks you to confirm, with the exit settings from before filled in.

### Order, and rules that never match

The list on the Routes page is the order rules are tried in: Developer networks at the top (Tailscale, VPNs and dev setups, always first, fixed), then the route groups. The first group with a rule that matches a connection takes it, however specific another group's rule is.

So a rule can never match: say you add `www.youtube.com` to Dev, while Streaming, above it, already takes everything under `youtube.com`. The page then says "N of your rules never match: a group above takes them first" and lists them; a rule just added says so under its field. Drag their group up, or change the rule in the way. A rule of yours for an address inside the developer networks goes before them, and the page notes that too.

Other is last and only takes what no rule matched, so it has no rules or services of its own; to send a site out by its exit, let no group above know it.

### Common regions

The region menu shows the code and the name in your interface language, for example `NG · Nigeria`.

A route group on Fastest has a Where row in its range: click All or some regions, and Fastest picks only among their nodes. By default, the menu lists the six regions with the most nodes first, then the remaining codes in alphabetical order. Edit common lets you choose your own: click a region to add or drop it, use the arrow to move it earlier, Reset to go back to counting nodes, Done to finish. Common regions only decide what the row shows, not the range. Desktop only for now.

### Routing by app

An App rule hands all of one app's connections to a group, and pinning that group to a fixed node sends the app through one node. It works on macOS, Windows, Linux and Android 10 or later. On macOS, a rule for Safari misses its pages: they are loaded by the system's WebKit network process, and Bowel offers to use that process instead.

On Android, search by app name or package name. Bowel saves the package name, so the rule still matches if the app changes its display name.

On Android, Settings › Background & VPN › Apps that skip Bowel is something else: an app on that list stays outside the VPN and connects directly, where no rule reaches it. Bowel has no mode that proxies only the apps you select.
