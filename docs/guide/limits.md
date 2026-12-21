# Known limits

This page lists what Bowel can't do yet, what each platform lacks, and how far each has been tested. How each system does things underneath is in [platform parity](../platform-parity.md).

## What each platform lacks

| Feature | Where it is missing |
| --- | --- |
| Gateway mode | Windows, Android. On Windows forwarding has to be switched per adapter and the firewall needs rules, and each needs trying on Windows before it is written, so the interface doesn't offer it |
| Developer tools (terminal, Git, Docker) | Windows, Android. On Windows, Download sources (npm, pip, Go, Cargo) work and the rest isn't shown. On Linux, Docker means Colima only; the system's own dockerd isn't supported yet |
| Download test | The command line has no download test you start yourself; see [Download test](routes.md#download-test) |
| MCP server, command line and `bowel daemon` | Android |
| Scanning QR codes with the camera | Windows, Linux. Scanning the screen and reading a picture file do the same meanwhile |
| Scanning QR codes on the screen | Android. On Linux it needs one of grim, spectacle, gnome-screenshot, maim, scrot or ImageMagick |
| Routing by app ("App" rules) | Android 8 and 9: the system gives no way to ask which app owns a connection. Such a rule brought over from a computer is kept and shown and can be deleted, but doesn't match |
| Apps that skip Bowel (exclusion list) | Only on Android. Computers have none |

Android has no mode that proxies only chosen apps either.

## How far each platform is tested

- **macOS**: developed and run on.
- **Linux**: the automated tests run on Ubuntu 24.04 with no desktop. What needs a desktop (polkit's authorization dialog, GNOME's and KDE's proxy settings, the tray, the screenshot tools) and what runs as root on a real network (the TUN device itself, forwarding) has not been run on hardware. Gateway mode is the exception: it has run end to end as root in containers. A user on Fedora 45 with KDE has reported TUN's authorization and the device coming up working.
- **Windows**: cross-compiled and checked on other systems, where the logic that needs no Windows API is also tested. **Nothing has run on Windows on our side**; how it behaves on a real machine is known from users' reports.
- **iOS**: not released.

If you run into a problem, [open an issue](https://github.com/21stware/bowel/issues) with your system and its version.

## The system proxy on Linux

On Linux, Bowel picks the system-proxy backend by availability, not by desktop name: if `gsettings` exists and `org.gnome.system.proxy` is readable (GNOME, Cinnamon, MATE, Budgie share it, and **Hyprland sessions such as Omarchy usually carry it through an indirect dependency**), Bowel sets GNOME's; in a Plasma session it sets KDE's. Desktops with neither (sway, Xfce without GSettings and the like) have no setting to write; Bowel says so and points at TUN. Applications can also connect to the mixed port themselves (7899 by default), or the terminal can get proxy environment variables from Developer tools. A writable backend does not mean applications follow it: when only a few apps need the proxy, pointing them at the mixed port explicitly is often easier than turning on TUN.

With TUN on, on a Linux without systemd-resolved, Bowel doesn't change the system's DNS: `/etc/resolv.conf` belongs to root and is often managed by another program. If it names a server TUN leaves out (such as the router), the system's lookups go around TUN, and rules by domain don't apply to traffic that doesn't use the proxy port; Bowel says so in its status.

## TUN's authorization

- **macOS**: the first time TUN is turned on, the system's dialog asks for an administrator once. After an update of Bowel that changes the core, it asks once more.
- **Linux**: the first time, polkit (`pkexec`) asks once. Bowel installs no polkit policy of its own, so the dialog only shows a generic line about running `/bin/sh`, without saying what for. After an update of Bowel that changes the core, it asks once more. With systemd-resolved it also leaves a polkit rule; polkit older than 0.106 doesn't read such rules, and then every start of TUN brings three password dialogs.
- **Windows**: every start of TUN's core shows a User Account Control (UAC) prompt, including starting Bowel with TUN on, after a crash and after an update. Turning TUN off and on while it runs doesn't ask again. The reason: running a program as administrator without asking means registering a scheduled task, which Windows Defender blocks in a program without a code signature.
  - While the prompt waits, the network through Bowel waits with it. Unanswered for about two minutes, Windows takes it as a refusal; Bowel then runs its core without TUN and says so on the TUN entry.
  - Nobody at the desktop means nobody to answer the prompt, so `bowel daemon` run over SSH on Windows has no TUN.

See [Takeover, TUN and the exit lock](takeover.md).

## What an imported config doesn't bring

When you import a complete Clash or mihomo config with route groups and rules of its own and choose to route by it, Bowel uses its nodes, route groups and rules, and the node providers (`proxy-providers`), rule sets (`rule-providers`) and sub-rules (`sub-rules`) they use.

**Not used**: `dns`, `hosts`, `sniffer`, `tun`, `listeners`, `tunnels`, `mixed-port`, `port`, `socks-port`, `redir-port`, `tproxy-port`. These follow Bowel's own settings; the route groups page lists the ones the config has switched on. Settings such as its log level, external controller and secret aren't used either. On a computer, you can choose to copy the config's DNS servers and a few related entries into Settings › DNS.

**Configs that are refused**, with the reason shown:

- a `relay` route group: the core no longer supports it; use `dialer-proxy` on the nodes instead (see [Proxy chains](chain.md#dialer-proxy-in-your-own-config))
- route groups but no rules; a route group with no members; a route group or rule that names a node, route group, provider, rule set or sub-rule that isn't there; a `filter` or `exclude-filter` that isn't a valid regular expression
- a node or route group with no name, or named `MOHO-PROBE` (a name Bowel uses itself)
- a node provider or rule set whose type isn't `http`, `inline` or `file`

**Local files**: the file paths a config names are never read, since they mean something only on the machine the config was written on. A `type: file` node provider works once you add a local file Provider of the same name in Bowel; a `type: file` rule set can't be read, so use a link or inline content. Where an `http` one is downloaded to is Bowel's choice, not the config's `path`.

**With Overwrite, when a config brings its own rules**: your own rules and rule sets are paused, and come back when you return to Bowel's routing; new route groups, rule changes and testing an address aren't available; to keep them, choose [Merge](providers.md#merge). Nodes you remove from the config's Provider also leave its route groups, and rules that send traffic straight to one block it instead.

## Proxy chains

Only two-hop chains, one entry and one landing, both plain nodes; the command line and MCP can't make one yet; and whether UDP gets through depends on the entry. See [Proxy chains](chain.md#limits).
