# Takeover, TUN and the exit lock

Takeover is how traffic gets into Bowel. On the desktop there are two ways, switched in the takeover card on the home page (Use system proxy, Use TUN), and from the command line with `bowel on` and `bowel tun on`. On Android, takeover is the system VPN.

## System proxy or TUN

- **System proxy**: Bowel points the system's proxy settings at itself. Browsers and most apps follow it. Command-line tools, SDKs, Docker and many games don't. On Linux the backend is picked by availability (GNOME's `org.gnome.system.proxy` or KDE's), not by desktop name — Hyprland and other WM sessions that carry the GNOME proxy schema (such as Omarchy) work too; see [Known limits](limits.md).
- **TUN**: a virtual network device that catches traffic from programs that ignore the system proxy. Use it when something still goes direct with the system proxy on.

On macOS and Linux, Developer tools also sets up Docker, the terminal and Git one by one: Bowel lists which aren't connected, writes their own config in one click, and removes it cleanly when you undo.

On the home page this card is called Modes and takeover: the two ways and the rule, global and direct modes on top; LAN, gateway, developer tools, download sources and developer networks folded under Developer setup below it, one click to unfold. Folded, it says which of them are on, and when a developer tool isn't connected or a download source can't be reached. Folded, the card is only as tall as what it shows, and the main panel above it gets the rest.

TUN's stack, strict route, MTU and DNS takeover are set in Settings › TUN; see the [settings reference](settings.md#tun).

### What TUN asks for

On macOS and Linux, TUN asks for an administrator the first time you turn it on: macOS in its own dialog, Linux through polkit (`pkexec`). It asks again after a Bowel update that changes the core.

On Windows, every start of TUN's core shows a User Account Control (UAC) prompt, including when Bowel opens at login with TUN on. [Limits](limits.md#tuns-authorization) explains why.

On Linux with systemd-resolved, that authorization also leaves a polkit rule letting your user point the resolver at the TUN device, which the core does every time TUN starts. Without it (polkit older than 0.106, which reads no such rules) the desktop asks for a password three times at each start.

### Linux

The system proxy on Linux is GNOME's, which Cinnamon, MATE, Budgie and others share, or KDE's. On another desktop use TUN, or point your applications at the mixed port, 7899 by default.

### Block STUN

With TUN on, Takeover has a "Block STUN" switch under TUN. It is off by default; `bowel settings set blockStun true` turns it on too. On, in rule mode it blocks the STUN requests pages use to probe your exit address: when a page goes through a proxy but STUN leaves from this machine, a site can see two different addresses through WebRTC.

- It blocks UDP to the common STUN names (such as `stun.l.google.com` and `global.stun.twilio.com`) and to ports 3478, 5349 and 19302–19309. TCP to them goes by your rules as before. STUN on port 443 and the like, and TURN over TCP/TLS, get through
- It holds in rule mode alone. In direct mode a page leaves from this machine anyway, and in global mode STUN and the page take the same exit
- STUN and TURN servers on the LAN and the tailnet (your own coturn or Jitsi) are left alone. As a gateway, only this machine's own traffic is blocked: connections from the LAN the gateway serves are left alone (every private range, when that LAN can't be read), and STUN names keep their real addresses, so game consoles' NAT tests still pass
- Calls that need STUN may fail or go through a relay; turn it off when that happens

## Exit lock

Some traffic should never leave from your own address, even for a moment: an AI service that refuses your region, for instance. Lock a route group's exit from its page on the board, and its traffic only goes through a node. When it can't, its connections are cut rather than sent over this machine's network:

- **With takeover off**: everything else goes direct as usual, and only the locked group is refused. The system proxy stays pointed at Bowel for that.
- **When no node can be reached**: the group is refused, not sent direct. The group says so, with the way out: pick a node that works, or unlock it.
- **In global or direct mode**: the locked group still goes by its own node.

Once Bowel quits, nothing is refused.

From the command line:

```bash
bowel route lock ai
```

### What the lock can hold

Without TUN, the exit lock only holds programs that follow the system proxy; command-line tools, SDKs and apps that ignore it still go direct. To hold everything, keep TUN on.

With only TUN on and TUN not working, the system proxy points at Bowel for the time being, so the locked group is still held. If that fails too, the lock turns red and says it is not holding now, and what to do.

In the Docker image there is no system proxy. There the lock holds what comes in by Bowel's ports and by TUN, whether takeover is on or off, and the rest isn't sent direct. A port of a locked group holds everything that uses it: see [Egress for other containers](../docker.md#egress-for-other-containers).

On Android the switch is in the group's detail too. With the VPN off the phone can't refuse anything. To hold traffic while the VPN is down, turn on Always-on VPN and Block connections without VPN for Bowel in Android's own VPN settings (Settings › Background & VPN › Always-on VPN opens them). That holds every app on the phone, not only the locked group, whenever the VPN is down.

## Gateway mode

On macOS, Linux and Windows, one computer can also take over for the TVs, consoles and phones on the LAN: [Gateway mode](../gateway.md).
