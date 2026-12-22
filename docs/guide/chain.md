# Proxy chains (composite nodes)

A proxy chain sends traffic to one node first (the **entry**) and out by another (the **landing**). In Bowel a node put together this way is a **composite node**.

What people use it for:

- A home line or VPS that can't be reached directly from where you are, or only slowly: go through a node of your subscription first, then on to it
- Letting AI services and other sites see your own home line's or VPS's IP rather than a subscription's shared exit
- A shared exit that keeps getting Cloudflare challenges: leave by a cleaner one

Once made, a composite node is a node like any other: pick it by hand, put it in a route group, let a group pick it as the fastest, test it.

## Making one

1. Open Provider and click 「Composite node…」 next to the add bar. On a phone, tap ＋ (「More ways to add」) in the add bar at the bottom, then 「Create composite node…」.
2. **Landing**: one of
   - **Paste a node link** (recommended): `ss://`, `vmess://`, `trojan://`, `hysteria2://` and the like, one link, with a name (the part after `#`). The composite node takes that name.
   - **Pick an existing node** from another provider. When its subscription updates and the node's password or port changes, the composite node follows.
3. **Entry**: press it to open the list of every provider's nodes, with their ping, delay and recent tests. Search by node or provider, narrow it to a provider or region, sort it, and press 「Test」 to test the nodes listed
   - **The fastest node, picked by itself** (recommended, the default), one for each provider: the fastest of that provider's nodes; a dead entry is replaced on its own.
   - **One fixed node**: always go in by that node.
4. Click 「Create」. The composite node shows up in the provider list, named after the landing; you can rename it.

Its row says what it is made of, such as 「Entry 服务商 A · fastest → landing 家宽」, and 「Current entry」 is the node new connections go in by now. Connections already open keep the entry they were opened with. To change the entry or the landing, open the row and click 「Change entry and landing」.

On a phone, tap the composite node in the Provider tab: its page has 「Change entry and landing」 beside 「More」.

## UDP

A composite node carries UDP only if its entry does:

- **A landing that goes by UDP alone (hysteria2, tuic, wireguard)** gets nothing through an entry without UDP. So with the fastest entry, Bowel picks only among nodes that carry UDP, and the dialog warns about a fixed entry that doesn't.
- **Other landings (ss, vmess, trojan, …)**: through an entry without UDP, web pages and other TCP traffic work, but games, calls and other UDP traffic don't, and nothing says so.

Bowel can only go by what the subscription says (`udp: true`). A node listed with UDP whose server doesn't have it on can't be told apart; if UDP works only some of the time, try fixing the entry to a node you know carries UDP.

## Delay and ping

- **Delay** is tested as usual, along the whole way through the entry to the landing.
- **Ping** isn't, and its column shows 「—」: a ping goes straight to the landing's server, which isn't the way the traffic goes.

## When something is wrong

When the entry or the landing can't be used, the composite node's row says in red which one and why, for example:

- The landing node 家宽 is no longer in 我的 VPS (the subscription renamed or dropped it)
- 服务商 A, which has the entry, is turned off
- 服务商 A has no node that carries UDP, and a hysteria2 landing goes by UDP alone

Until then it takes no traffic; the other nodes and route groups go on as they were. Fix the segment (restore the node, turn the provider back on, or pick another with 「Change entry and landing」) and it comes back.

While the entry's subscription hasn't loaded yet (just after a start or a reload), connections through the composite node are refused: this computer never connects to the landing directly.

## Limits

- Two segments: one entry, one landing. Longer chains aren't supported.
- Both are plain nodes: a composite node can't be another one's entry or landing, and the entry is never a route group. So a chain can't lead back to itself.
- When the landing's server is a hostname, the entry resolves it for TCP, and this computer resolves it for UDP and for protocols such as hysteria2. A home line's DDNS name usually resolves the same on both; if only the entry's side gets it right, UDP won't work.
- Composite nodes are made in the desktop window and on Android, and a backup restored on either side keeps them working. The command line and MCP can't make them yet.

## `dialer-proxy` in your own config

If your Clash / mihomo config already gives nodes a `dialer-proxy`, you don't need composite nodes:

- Add the config as a provider and choose 「Route by this config」: `dialer-proxy` works as written.
- Without its routing, Bowel uses its own route groups, the group `dialer-proxy` names isn't there, and those nodes can't connect. The provider row says how many nodes connect through which group and that they only work while the config's routing is in use, and the node table marks them in red with 「via …」.
- mihomo removed the `relay` group type. A config with a `relay` group doesn't load, and its provider row says why. Write it with `dialer-proxy` instead, or use a composite node.

## How it works

For the curious: each composite node is a proxy-provider with a single node, and a hidden entry group.

```yaml
proxy-providers:
  p-<id>:
    type: file
    path: <id>.txt                      # the link pasted in, or a copy of the landing's provider file
    filter: ^(?:家宽)$                  # only the landing node
    override:
      additional-suffix: "·<id>"
      dialer-proxy: bowel-entry-<id>    # go through the entry first
proxy-groups:
  - name: bowel-entry-<id>
    hidden: true
    type: url-test                      # select for a fixed entry
    use: [p-<the entry's provider>]
    filter: ^(?:HK 01·air|JP 02·air)$
```

This is mihomo's `dialer-proxy`; its old `relay` group has been removed.
