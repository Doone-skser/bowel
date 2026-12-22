# Providers

A provider is where nodes come from: a service's subscription link, node links you paste, or a Clash / mihomo config file. The nodes of all providers together are what the route groups pick from (see [Route groups and nodes](routes.md)).

On a computer it is the window's Provider page. On Android it is the Provider tab: at the bottom on a phone held upright; on a tablet or a phone on its side, in the rail at the left, where the page is the computer's one, as below.

<img src="../../site/shots/providers-en.webp" width="880" alt="Providers">

## Adding one

### On a computer

The add bar at the top of the page takes whatever you paste. Press Enter or click Add:

- **A subscription link**: an `https://` subscription address. Bowel downloads its nodes, then updates them on schedule.
- **Node links**: links such as `vless://`, `hy2://` or `trojan://`, one per line; several lines can be pasted at once.
- **A Clash config**: the YAML itself can be pasted too.

Under the bar, "Will add as" says what it becomes, such as "Subscription · Downloads the nodes from sub.example.com, then updates them on schedule", or why it can't be read. With the focus outside a text field, ⌘V (Ctrl+V on Windows and Linux) pastes into the add bar too.

Other ways:

- **Choose file…**: pick a local Clash / mihomo config file.
- **Drop a file on the window**: a `.yaml`, `.yml`, `.txt` or `.conf` file is added as a provider named after the file, as Choose file… does. A `.bowel` backup dropped there asks for its password and imports the backup instead.
- **Scan QR**:
  - Scan with the camera: hold up a code on a phone or paper; once read, it goes into the add bar. Only macOS has this for now.
  - Scan the screen: reads codes in view on every display, and frames the one it read.
  - From a picture…: choose an image.
  - From a picture on the clipboard: a screenshot or a copied code. With a picture on the clipboard, ⌘V does the same.

  What is read goes into the add bar first; check it, then click Add.
- **A composite node**: in by one node and out by another, see [Proxy chains](chain.md).

### On Android

On a phone held upright, paste a subscription or node link into the field at the bottom of the page and tap Add. Beside it:

- Scan QR (while the field is empty): scan with the camera, read a picture, or read a picture on the clipboard.
- ＋, More ways to add: Paste from the clipboard, Send a link from a phone (scan a code on another phone and paste the link there instead of typing it here), the same three ways to read a QR code, Choose file… and Create composite node….

Update all, at the top right of the tab, updates every subscription.

## The list and the details

On a computer the page has two columns: the list of providers on the left, and the one selected on the right, or the first in the list when none is. Drag the divider between them to resize the list, or double-click it to restore the default width. Bowel keeps the width for the next launch.

The list on the left:

- At the top, Update all, with the number of enabled subscriptions.
- One item per provider: a dot, **its name** and **its usage**, the data left first, then the days, as "69.0 GB · 48 days"; a subscription whose server sends no usage says "Usage unknown". Under them, how many nodes are up as "N/M", and a bar of the nodes' states; before a test it says "Not tested". The dot is green when all is well, amber when the plan is about to expire or run out of data, and red for an error, an expired plan, no data left or no node up.
- Node links and composite nodes are listed under LOCAL NODES, disabled providers under DISABLED, their names greyed.

At the top on the right, the provider selected:

- **Its name**, with a pencil beside it: click it to rename the provider, see Rename under Managing them below.
- **Its usage**: a ring with the data left and the days; click it for the total, the data used, the expiry date and the time left. When the subscription's server sends no usage, there is no ring and "Usage unknown" follows the update time; when it sends usage with neither a total nor an expiry, it says "Unlimited · never expires". Node links and local files have no usage.
- **When it was updated**, and Auto-update for a subscription.
- The buttons: Update (Reload for a local file), Test, Copy link (Copy links for node links), Change entry and landing for a composite node, More, and last the Enabled switch.
- When there is something to say, a line under them: an error, the routing a config brings (see below), nodes that can't connect, node names that didn't resolve.

Under that are its nodes. Above them: a keyword filter (several keywords separated by commas), filters by state and region, and Group by: No groups, By exit location, By protocol or By delay. The columns are node, exit location, protocol, last 12 tests, ping, delay and "In use by" (the route groups using that node now). Click a column's name to sort by it, again to reverse it, and a third time to go back to the provider's own order.

On a phone, tap a provider to open its page: its data left and days, when it was updated, Update (Reload for a file), Test, the copy icon (Copy link), More and the Enabled switch, then its nodes, with a keyword filter, status, region, grouping and sort.

## Managing them

| Action | On a computer | On a phone (the provider's page) |
| --- | --- | --- |
| Rename | Select it in the list, then click its name or the pencil beside it at the top on the right, or choose More › Rename: the name becomes a field; Enter saves, Escape cancels | More › Rename |
| Change a subscription's link | More › Change link…: its name, hidden nodes, auto-update and the route groups using it stay. The new link is downloaded and checked first; if it won't do, the old one stays in use | More › Change link…, the same |
| Disable / enable | The Enabled switch at the top on the right | The Enabled switch |
| Reorder | In the list, drag an item by its left edge, where the dot is (with two providers or more) | More › Move up, Move down |
| Auto-update interval | Auto-update next to the name: off, every 30 min, every 1, 6, 12 or 24 h | Auto-update on a subscription's page, with the same choices |
| Update | Update; Update all at the top of the list updates every enabled subscription | Update; Update all at the top of the Provider tab |
| Reload | Reload, for a local file | Reload |
| Test | Test: choose what to test on (Check connectivity, or a route group's availability), then the ping and delay of every node of this source are tested | Test |
| Share | Copy link (Copy links for node links) next to Test, or the source line under More; More › Share for the QR code | The copy icon next to Test; More › Share: the QR code and copy button |
| Delete | More › Delete, then Delete in the dialog that asks | More › Delete, confirmed |

The menu of the menu bar icon (right-click it on macOS and Windows; on Linux, the tray icon's menu) has a Provider submenu, one item per provider: untick one to disable it, tick it to enable it again.

Some notes:

- **Disable**: its nodes leave every route group, while the provider stays in the list with all its settings; enabling it brings them back. Disabling the provider whose config's routing is in use goes back to Bowel's routing, which returns when you enable it again.
- **Order**: the providers' order is the order of the nodes everywhere, the route groups' node lists too.
- **Share**: what is shared is the subscription link or the node links themselves; Bowel, Clash Meta, Shadowrocket and others can add them from the code. A subscription link works like the account for that subscription, so only send it to people you trust. The QR code window can also Save image…. Local files and composite nodes can't be shared.
- **Delete**: it can't be undone, and its nodes go with it.

## Removing a single node

For a node you don't want, untick the box at the start of its row (Take out of use), on a computer as on a phone. It doesn't ask first:

- It stays removed when the subscription updates.
- Route groups that picked it by hand are named in the message, and need another node.
- It stays in the list of nodes, greyed; tick it again (Bring back into use) to bring it back.
- On a computer, the box in the table's head does this for every node listed, and with the nodes grouped, the box before a group's name for that group.

## Usage, expiry and renewal reminders

When a subscription sends its usage and expiry, Bowel shows them and warns:

- Over 90% of the data used: "almost out of data".
- Ending within 7 days: "expires in N days" or "expires today".
- Ended or out of data: "has expired", "is out of data". Its nodes no longer connect then; renew, then update the subscription.

The reminder shows in the window's title bar after the tabs and at the top of the menu bar panel, for enabled providers only. When Bowel knows the provider's website (one the subscription names, an entry like "官网：example.com" among the nodes, or the subscription's own host), its button is Renew; otherwise View, which opens the Provider page. Renew while the nodes still work: once a plan lapses, its site may not open.

## A complete config: its routing, or only its nodes

When a subscription or file is a complete config with route groups and rules of its own, there are three ways to use it:

- **Merge**: keeps your rules in Bowel, and what they don't match goes by its rules and route groups.
- **Overwrite**: goes by its rules and route groups alone. Your rules stop applying but aren't deleted; change back any time.
- **Use its nodes only**: takes its nodes; route groups and rules are Bowel's.

Choosing and changing:

- Just after you add it, a dialog says how many route groups and rules it brings and asks which, with Merge chosen; click OK to apply. Cancel changes nothing and uses only its nodes. If another config's rules are already in use, Use its nodes only is chosen instead; choosing another way replaces that config.
- You can change it at any time: select the provider, click More, then How it's used…, which shows the current one. A provider that is turned off doesn't have it. On a phone it is under More as well.
- With Overwrite, the top of the Routes page says which config the routing is from, with Back to Bowel's routing. The page shows this config's groups instead, in the config's order; new route groups, rule changes and testing an address aren't available, and your rules and rule sets don't apply until you go back.
- In all three, DNS, TUN and local ports follow Bowel's own settings. With Merge or Overwrite, the config's DNS can be copied into Settings › DNS once, with Copy its DNS into settings… on the Routes page.
- Updates of the subscription keep its routing in use. Deleting the provider goes back to Bowel's routing.
- When a config has route groups that can't be used, a line under its name says why; if what it lacks is a local file it refers to, Choose file… there adds it.

### Merge

Choose Merge to keep the subscription's own route groups and rules and add some of yours. Its rules aren't copied into your configuration, only placed after yours: an update of the subscription replaces only its part; your rules, route groups and service packs stay as they are.

- The rules, rule sets, service packs and route groups you added all apply, ahead of the subscription's rules. When both have a rule for a site, yours decides.
- Bowel's built-in services (AI, streaming and so on) stay out by default, and their traffic goes by the subscription's rules; turn on the ones you want on their pages. Built-in services you moved to another group, and Local network, apply as before.
- Other now stands for the subscription's rules: they decide where traffic goes that none of yours matched. The Routes page lists the subscription's groups at the bottom, under Route groups from its name, where you can change the member of a select group.
- Testing an address can only tell about your own rules; for the rest, Activity shows which rule a connection matched.
- A subscription's group with the same name as one of yours stays separate: Bowel gives its own another name in the core.
- The subscription's rules and groups are read-only in Bowel. Nodes its config downloads from further links (`proxy-providers`) aren't counted when a group picks nodes by region or provider, or in a backup order.
- Only one provider's routing can be used at a time. Turning that provider off goes back to Bowel's own routing until you turn it on again.

### A test URL for one group

Bowel tests a config's groups on the Test URL in Settings. A group whose nodes only reach a private network, such as an EasyTier mesh, can't open it and shows as down while it works. Give that group an address its nodes can reach: open it on the Routes page, click Change… beside Test URL, type the address and save. **Test** there tests the group's members now.

- Any HTTP response counts as up, 401 and 404 included. Write `http://` in front of an address that only speaks http; an https address needs a valid certificate.
- The address is tried through the group's nodes first, and isn't saved if none gets an answer.
- The group's delays, tests and Node down notice go by it. In a group where the core chooses the node (`url-test`, `fallback`, `load-balance`), the core tests on it too, in place of the config's `url` and `expected-status`. Groups inside this group keep their own.
- Other groups stay as they are, and the config file isn't changed.
- It is kept by the provider and the group's name, so updates of the subscription don't lose it. If the group is renamed or removed, the address is unused until a group of that name is back; set it again for the new name. Deleting the provider deletes it.

From the command line: `bowel route sites MESH http://10.0.0.2/`, and `--reset` for the default.

### Switching from the command line

From the command line, `bowel routing <provider>` uses a config's routing in place of yours, `--merge` merges the two, and `bowel routing bowel` goes back; see [the command line page](../cli.md#route-groups).
