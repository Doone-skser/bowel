# Android

The Android app is the desktop's app built for Android: the same mihomo core, the same route groups, rules and pages, and the same backup file. Phones, tablets and TVs each get a layout of their own. This page covers what is different on Android: the system VPN, the Quick Settings tile, apps that skip Bowel, TVs, and where things are. What Android doesn't have is in [Known limits](limits.md).

A new version installs over the one you have and keeps its settings, Providers, rules and rule sets.

## The system VPN

On Android, takeover is the system VPN. Turn on Take over on the Control tab, or VPN at the top of the Settings tab, or use the Quick Settings tile. The first time, the system asks whether Bowel may set up a VPN connection; it connects once you allow it.

- While the VPN is on, Bowel has a notification with the download and upload speeds of proxied and direct traffic, and the mode (Rules, Global or Direct) beside its title. Its buttons switch to the next mode and Disconnect. Tap the notification to return to Bowel. The speeds don't refresh while the screen is off, and Settings › General › "Show network speed in the notification" turns them off.
- Android allows one VPN at a time. When another VPN app (the Tailscale app included) connects, the system takes the VPN away from Bowel and takeover turns off; turn it on in Bowel again afterwards. To reach a tailnet from Bowel, use its built-in Tailscale: see [Mesh networks and VPNs](headscale.md#on-android).

### Keeping it running

The VPN runs in a small process of its own. When Android needs memory and ends Bowel's interface, the VPN and its open connections carry on, and the interface's process comes back by itself. Some phones stop the whole app when they clear the background, like Force stop in the system settings, and that ends the VPN too.

Settings › Background & VPN keeps Bowel and its VPN up:

- **Unrestricted battery use**: says whether Android's battery optimization still applies to Bowel; Open asks the system to lift it.
- **Allow starting in the background**: shown on phones whose maker adds its own manager of background apps; Open goes there, where Bowel should be allowed to start and run in the background.
- **Always-on VPN**: opens the system's VPN settings, where you pick Bowel and turn Always-on VPN on; the system then brings the VPN back when it stops. The system settings usually also have "Block connections without VPN", which keeps every other app offline while the VPN isn't connected; choose as you need.
- **Restore the VPN after a restart**: on by default. If the VPN was on when the phone turned off, it connects again after the phone starts. After an update of Bowel it connects again too.
- **Hide from recent apps**: some phones stop the VPN when Recents is cleared. With this on, Bowel no longer shows in Recents, so clearing them doesn't take it along. Return to Bowel from its home screen icon or from the notification.

## The Quick Settings tile

Add the "Bowel" tile to the Quick Settings panel you pull down (edit the panel and drag it in). The tile is lit while the VPN runs.

- **Tap**: turns the VPN on or off. On a locked phone it asks you to unlock first. If Bowel has not yet been allowed to run a VPN, a tap opens Bowel to give that permission in the app.
- **Long-press**: opens Bowel.

## Apps that skip Bowel

Settings › Background & VPN › "Apps that skip Bowel" is an exclusion list: apps turned off there bypass the VPN entirely and connect directly, where none of Bowel's rules reach them. You can search the apps by name.

- A change applies the next time the VPN connects; while the VPN is on, it reconnects at once.
- The list doesn't choose a node for an app. To send an app through a route group or node of your choice, add an "App" rule to that route group, which needs Android 10 or later; see [Routing by app](routes.md#routing-by-app). An app already on the list can't be given an "App" rule; for an app with a rule that is put on the list afterwards, Bowel says the rule no longer matches.
- Bowel has no mode that proxies only chosen apps.
- The system's Wi-Fi sign-in page, which hotels and airports use, always skips Bowel, so you can sign in to such a network with the VPN on. It isn't on the list and doesn't need to be added.
- The list shows the apps with an icon on the launcher. To leave out an app without one, such as a system app, import its package name (below).

### Import and export

On the list's page, "Export" copies the excluded package names to the clipboard, one per line, and "Import" reads them back. On import you choose "Add to the current ones" or "Replace the current ones". Apps not installed on this device are kept too, and apply once installed.

Import picks package names out of text with any separators, another client's JSON included. Note that the list other clients usually export is of apps to proxy, which means the opposite here: the apps on it would skip Bowel.

## TVs

Bowel runs on Android TVs and TV boxes: it has an entry on the TV's launcher, and on a TV it opens a window of its own, made for the remote. A 32-bit box takes the `-armv7.apk`; see [Install](install.md#install).

Under **Settings › About**, check for updates with the remote. Download the release for this TV, then choose Install to open Android’s confirmation screen. If Android asks whether Bowel may install apps, allow that source, return to Bowel and choose Install again. Backing out of the installer keeps the download. Do not uninstall the old version: installing over it keeps subscriptions and route groups.

- Four pages along the top: **Home** (one control card with the takeover, where traffic leaves and the mode, today's numbers beside it, and the route groups as cards under them; OK on a card opens its nodes, OK on a node picks it, Back closes them), **Activity** (who is using Bowel, and what just went out), **Providers** (each source of nodes, OK updates it; while a subscription is on, Update all at the top right updates every enabled one) and **Settings**.
- The arrows move the focus from row to row, and the focused element lifts: a lighter surface with a rim in the theme color, and a shadow. OK presses it, Back goes back.
- Each page ends with a way to the full page behind it (All connections and the log, All groups and rules, Manage providers, All settings), so everything the app can do stays in reach of the remote.
- Settings has Set up from a phone, VPN (the same switch as the takeover on Home), Share with LAN, Appearance (skin, light and dark, text size, theme color), Nearby Bowels and All settings.
- Text size is Standard or Large. Standard, the default, fits more route groups and nodes on a screen; Large is the size every TV had before. It changes at once and stays on this TV after a restart. The desktop pages behind "All groups and rules", "All connections and the log" and "Manage providers" keep their own size.

Typing with a remote is slow, so links and settings for the TV can be sent from a phone. The phone must be on the same network as the TV, and the TV on Wi-Fi or a wired network.

### Send a link from a phone

While the TV has no Provider yet, its Providers page shows "Add your first Provider from a phone"; after that, "Send a link from a phone" is a row under the sources. The TV shows a QR code and an address: scan it with a phone or open the address in the phone's browser, paste a subscription or node link, and send it.

- Receiving stops once a link is added. It also stops after 5 minutes with nothing sent, when the window is closed or you leave Bowel, or after too many wrong requests; "Start again" gives a new address.
- The address carries a random part that only someone who can see the TV's screen knows.

On an Android device that isn't a TV, the same thing is under "More ways to add" on the Provider tab.

### Set up from a phone

On the TV, Settings starts with Phone › "Set up from a phone". Scanning its code opens a settings page in the phone's browser, where you can:

- add Providers (subscription or node links, one a line, several node links at once) and rename the ones there
- add rules and import rule sets
- change Tailscale's device name, control server, MagicDNS domain and auth key
- edit the apps that skip Bowel (one package name a line)
- change the theme color and the core options

Each save is stored on the TV at once. The page stops working once its window on the TV is closed, or after 10 minutes unused.

## Backup and restore

Settings › "Backup & restore" is the desktop's: the settings, Providers, rules and rule sets as a `.bowel` file, or on your WebDAV server, and either can restore the other. See [Backup & restore](settings.md#backup--restore).

## Tailscale

Android allows one VPN at a time, so Bowel carries a Tailscale node of its own and reaches a tailnet without the Tailscale app, a self-hosted Headscale included. Set it up under Settings › Tailscale; the steps are in [Mesh networks and VPNs](headscale.md#on-android).

## Where things are

On a phone, four tabs are along the bottom:

| Tab | What it holds |
| --- | --- |
| Control | The home board, its cells one under another: the exit map, Route groups, Who's using it and Just now, with the takeover switch, the mode and the exit at the bottom. Tap a cell to open it in place |
| Activity | Connections, the log and devices |
| Provider | Adding and managing Providers |
| Settings | Takeover, then the settings' pages, grouped as on the desktop, with Background & VPN and Tailscale added; see [Settings reference](settings.md#android) |

- Route groups and their rules are in the Route groups cell on the Control tab: open it, then a group. To add a rule straight from the home, tap "＋ Add rule", choose a route group, and you are in its "Added by me".
- The other ways to add a Provider (paste from the clipboard, send a link from a phone, read a QR code with the camera, from a picture or from a picture on the clipboard, choose a file, create a composite node) are under the ＋ beside the add field, with Scan QR as the button next to it.
- A Provider's own page has Update and Test, and under More: Rename, Move up, Move down, Share and Delete.
- To reorder route groups on a phone, tap Reorder at the bottom of the list, then the up and down arrows. Providers move up and down from their More.

On a tablet, or a phone turned on its side, the tabs become a rail down the left and the pages beside it are the desktop's. There, route groups and Providers are dragged into order by their grip, as on the desktop. The dot at the top of the rail is the state light of the desktop's title bar; tap it to see every issue, and the update when there is one.
