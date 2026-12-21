# 组网与 VPN

Bowel 能和 Tailscale、WireGuard、ZeroTier、EasyTier 和公司 VPN 一起用：组网和 VPN 里的地址不走代理节点。电脑上和 Android 上做法不一样：

- **macOS、Windows、Linux**：照常用各自的官方客户端。Bowel 自动认出它们的网段和 DNS，不用另外配。
- **Android**：系统同时只能开一个 VPN。Bowel 自带一个 Tailscale 节点，能接官方服务器，也能接自建的 [Headscale](https://github.com/juanfont/headscale)；别的组网暂时不能和 Bowel 同时开。

另外，WireGuard 在所有系统上都能作为一个节点导入 Bowel，见[把 WireGuard 当节点用](#把-wireguard-当节点用)。

## 电脑上

在「设置 → 开发者网络」里能看到 Bowel 认出了什么。关掉「自动放行开发者网络」就完全不管这些。

### Tailscale 与 Headscale

在 Tailscale 客户端里登录到 Headscale，例如：

```sh
tailscale up --login-server https://headscale.example.com
```

Bowel 在 macOS 上网卡或路由变化后几秒内读一次客户端的状态，所有平台另外每 20 秒读一次，读到下面这些就直接连接，规则、全局、直连三种模式都一样：

- `100.64.0.0/10` 和 `fd7a:115c:a1e0::/48` 的地址
- MagicDNS 的名字：域名后缀从客户端的状态里读，Headscale 的 `base_domain` 和 `ts.net` 一样处理，不用手填
- 短主机名，例如 `ssh mybox`
- 子网路由，以及管理员配的 Split DNS 域名（同时从 `tailscale dns status` 读取，关闭 Tailscale 的 `--accept-dns` 后也生效）

开启 TUN 时如果 Tailscale 开着「Use Tailscale DNS」（`--accept-dns=true`），「设置 › 开发者网络」会展示探测到的 **Tailscale MagicDNS** 与 **Tailscale Split DNS** 状态，并提示关闭「Use Tailscale DNS」（`tailscale set --accept-dns=false`），以免 TUN 下按域名分流失效；关闭后 Bowel 会继续自动处理 MagicDNS 和 Split DNS。

出口节点（exit node）会接管全部流量，见下面的[接管全部流量的 VPN](#接管全部流量的-vpn)。具体怎么做的见 [developer networks](../dev-network.md)（英文）。

### WireGuard、ZeroTier、EasyTier 和公司 VPN

Bowel 不认客户端，认网卡：它读系统的路由表，一张 VPN 网卡上的路由只覆盖一部分网段时，这些网段就从这张网卡直接出去，不进代理，规则、全局、直连三种模式都一样。组网和只路由内网的公司 VPN 都是这样，所以 WireGuard、ZeroTier、EasyTier、OpenVPN 和公司 VPN 不用一个个去支持。

系统按域名分流的 DNS 也继续问原来的服务器：macOS 读 `scutil --dns`（含 `/etc/resolver/*`），Windows 读 NRPT 和网卡的 DNS 后缀，Linux 读 systemd-resolved。

认出的网段和域名在「开发者网络」的「其他 VPN」和「分流 DNS」里。没认出来的，比如 VPN 只给了 DNS 没给路由，在「我的内网」里加上域名后缀或网段，例如 `corp.example`、`10.8.0.0/16`，系统代理、DNS、规则和 TUN 同时生效。公司 VPN 要看到域名解析才认得出连接的，见[开着公司 VPN 时，开了 TUN 有些网站直连打不开](faq.zh-CN.md#开着公司-vpn-时开了-tun-有些网站直连打不开)。

### 接管全部流量的 VPN

有的 VPN 接管全部流量：WireGuard 的 `AllowedIPs` 是 `0.0.0.0/0`、Tailscale 用了出口节点、公司 VPN 开了全隧道。它们和 Bowel 的 TUN 都要占默认路由，Bowel 不做兼容，「开发者网络」里会提示。两个只开一个；或者让 VPN 只路由组网的网段，比如把 WireGuard 的 `AllowedIPs` 改成对端的网段。

## Android 上

Android 同一时间只能有一个 VPN，Bowel 开着时，官方的 Tailscale、WireGuard、ZeroTier 和 EasyTier App 都开不了。所以组网要在 Bowel 里面跑：

- **Tailscale 和 Headscale**：用内置的 Tailscale 节点，见下面。
- **WireGuard**：作为节点导入，见[把 WireGuard 当节点用](#把-wireguard-当节点用)。
- **ZeroTier、EasyTier**：还没有内置，暂时不能和 Bowel 同时用。

### 内置 Tailscale

打开「设置 → Tailscale」，在「设备与数据」下面。

1. 打开「内置 Tailscale」。要先开启 Bowel 的 VPN，并关掉官方 Tailscale App。打开后才显示下面这些行。
2. **控制服务器**：填 Headscale 的地址，例如 `https://headscale.example.com`，http 也可以（没配 TLS 的 Headscale 也能接）。留空就用 Tailscale 官方的服务器。
3. **MagicDNS 域名**：填了控制服务器后才有这一行，填 Headscale 配置里的 `base_domain`，例如 `tail.example.com`。Bowel 没法从节点那里知道这个域名，所以要手填；不填的话只能用 `100.x` 地址访问组网里的设备。这个域名不能是控制服务器的域名或它的上级，例如控制服务器是 `headscale.example.com` 时不能填 `example.com`，不然登录页也会被送进还没登录的节点（Headscale 自己也不让这样配）。
4. **设备名**：在 tailnet 里显示的名字，留空是 `bowel-android`。
5. 登录，二选一：
   - **用浏览器**：点「登录」→「打开登录链接」，按 Headscale 页面上说的，在服务器上注册这台设备。
   - **用 auth key**：在「Auth key」里填一个 key。先在 Headscale 上用 `headscale preauthkeys create` 生成，十六进制的和 `hskey-auth-…` 开头的都能用。key 只在第一次登录时用，之后登录状态保存在 Bowel 里，所以建议用一次性的 key。

「自动登录」默认打开：开 VPN 时自动连上 tailnet，不用每次点「登录」。

登录后，`100.64.0.0/10`、`*.ts.net` 和填的 MagicDNS 域名下的名字，在三种模式下都走内置节点，其余流量照旧。Bowel 自己从 tailnet 里取订阅时也走它。

### 接受子网路由

tailnet 里有子网路由器时（一台机器用 `tailscale up --advertise-routes=192.168.50.0/24` 发布网段，并在后台批准），手机可以通过它访问后面没装 Tailscale 的设备，比如家里的 NAS。

1. 打开「接受子网路由」，默认是关的。
2. 在下面的「子网」里填这些网段，一项一个，例如 `192.168.50.0/24`。Bowel 读不到 tailnet 批准了哪些路由，所以要手填，和后台批准的保持一致。

打开后，内置节点接受子网路由器的路由，填的网段在三种模式下都走内置节点，而且排在局域网直连前面：填了 `192.168.50.0/24`，`192.168.50.x` 走 tailnet，`192.168.1.x` 这类其他私有地址照旧直连，其余流量也照旧。

- 只能填 IPv4 网段：Android 上 Bowel 的 VPN 只接 IPv4，IPv6 网段到不了内置节点。
- 填的地址按网段保存：`192.168.50.7/24` 存成 `192.168.50.0/24`。单台设备写 `/32`。
- 不能填 `0.0.0.0/0`，也不能填和 tailnet 自己的 `100.64.0.0/10` 重叠的网段（这一段本来就走 tailnet）。
- 手机所在的 Wi-Fi 和填的网段相同时，比如两边都是 `192.168.1.0/24`，这个网段整个走 tailnet，手机身边局域网的设备就连不上了。远端的网段最好和常用的 Wi-Fi 不同。
- 后台撤销了某条路由，或者子网路由器离线，这个网段仍然走 tailnet，会连不上；要恢复直连，在这里删掉它或关掉开关。
- 子网里的设备用 IP 访问：远端局域网自己的域名（比如 `nas.lan`）Bowel 解析不到。

### 换控制服务器

节点只属于一个控制服务器，所以改「控制服务器」会退出登录：节点换一个新的状态目录，旧的删掉；之前填的 auth key 也会清掉，除非这次一起填了新的。改完要在新的服务器上重新登录。

「退出登录」只让这台设备忘掉登录状态，控制服务器上还留着它，需要的话在 Headscale 上删除（`headscale nodes delete`）。

## 把 WireGuard 当节点用

WireGuard 是 Bowel 内核支持的协议之一，可以和别的节点一样导入：`wireguard://` 或 `wg://` 链接，或者 Clash 配置里 `type: wireguard` 的节点。这适合连家里或自己服务器上的 WireGuard，在所有系统上都一样，Android 上也不占 VPN。

想只让某些网段走它，比如家里的 `192.168.50.0/24`：新建一个路由组固定到这个节点，再加一条这个网段的规则，见[路由组与节点](routes.zh-CN.md)。WireGuard 只走 UDP，放在[复合节点](chain.zh-CN.md)里做落地时，入口要支持 UDP。

## 接 Headscale 的旧做法：导入 `type: tailscale` 节点

在有内置节点之前，接 Headscale 的办法是导入一个 mihomo 的 `type: tailscale` 节点，写上 `control-url` 和 `auth-key`，再新建一个路由组固定到它，自己加上组网的 IP 段和域名规则。这样做只在规则模式下有效，现在用不着了；已经这样配的照常能用。

这种节点通向的是组网里的设备，没有出口节点时测速站点本来连不上，所以测速不通时显示「—」，不算坏了；自动最快也不会选它去上网。
