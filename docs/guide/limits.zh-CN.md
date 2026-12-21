# 已知限制

这一页列出 Bowel 目前做不到的事，以及各平台缺少的功能和测试到了什么程度。各系统底下具体怎么实现，见 [platform parity](../platform-parity.md)（英文）。

## 各平台缺少的功能

| 功能 | 哪里没有 |
| --- | --- |
| 网关模式 | Windows、Android。Windows 上要按网卡分别打开转发、给防火墙加规则，都需要在 Windows 上试过再做，所以界面上不提供 |
| 开发工具（终端、Git、Docker） | Windows、Android。Windows 上「下载源」（npm、pip、Go、Cargo）可以用，其余不显示。Linux 上 Docker 只支持 Colima，系统自己的 dockerd 还不支持 |
| 测下载 | 命令行没有自己点的「测下载」；见[测下载](routes.zh-CN.md#测下载) |
| MCP 服务器、命令行和 `bowel daemon` | Android |
| 用摄像头扫描二维码 | Windows、Linux。扫描屏幕上的二维码和读取图片文件可以代替 |
| 扫描屏幕上的二维码 | Android。Linux 上需要装有 grim、spectacle、gnome-screenshot、maim、scrot 或 ImageMagick 中的一个 |
| 按 App 分流（「应用」规则） | Android 8 和 9：系统不提供查询连接属于哪个 App 的办法。从电脑上带过来的这类规则会保留和显示，可以删除，但不生效 |
| 不走 Bowel 的 App（排除列表） | 只有 Android 有。电脑上没有 |

Android 上也没有「只代理选中的 App」的模式。

## 各平台测试到了什么程度

- **macOS**：在上面开发和运行。
- **Linux**：自动测试在没有桌面的 Ubuntu 24.04 上运行。需要桌面的部分（polkit 授权对话框、GNOME 和 KDE 的代理设置、系统托盘、截屏工具）和在真实网络上以 root 运行的部分（TUN 网卡本身、转发）没有在真机上运行过。网关模式除外，它在容器里以 root 跑过完整的流程。有用户在 Fedora 45 和 KDE 上报告过 TUN 的授权和网卡启动正常。
- **Windows**：在其他系统上交叉编译和检查，不依赖 Windows 接口的逻辑在其他系统上测试。**我们这边没有在 Windows 上运行过任何部分**，真机上的表现来自用户的报告。
- **iOS**：暂未发布。

遇到问题请[提 issue](https://github.com/21stware/bowel/issues)，写上系统和版本。

## Linux 的系统代理

Linux 上 Bowel 按后端可用性设置系统代理，而不是按桌面名称：装了 `gsettings` 且 `org.gnome.system.proxy` 可读（GNOME、Cinnamon、MATE、Budgie 共用，**Omarchy 这类 Hyprland 会话通常也通过间接依赖带有它**），就设置 GNOME 的；KDE 会话设置 KDE 的。两者都没有的桌面（sway、没有 GSettings 的 Xfce 等）没有可写的设置，Bowel 会提示改用 TUN；也可以让应用自己连混合端口（默认 7899），或者用「开发工具」给终端设置代理环境变量。注意后端可写不代表应用会读取它：只需代理个别应用时，显式连混合端口往往比开 TUN 更省事。

开着 TUN 时，没有 systemd-resolved 的 Linux 上 Bowel 不会改系统的 DNS：`/etc/resolv.conf` 属于 root，常常还由别的程序管理。如果它写的服务器是 TUN 不接管的地址（比如路由器），系统查询会绕过 TUN，按域名写的规则对不走代理端口的流量不生效，Bowel 会在状态里提示。

## TUN 的授权

- **macOS**：第一次开启时，系统对话框要一次管理员授权。Bowel 更新后，如果内核换了，会再要一次。
- **Linux**：第一次开启时，通过 polkit（`pkexec`）要一次授权。Bowel 没有安装自己的 polkit 策略，所以对话框里只有运行 `/bin/sh` 的通用说明，不说是为了什么。Bowel 更新后内核换了，也会再要一次。使用 systemd-resolved 时还会留下一条 polkit 规则；polkit 早于 0.106 时不读这类规则，每次启动 TUN 都会连问三次密码。
- **Windows**：每次启动 TUN 内核都会弹一次用户账户控制（UAC）提示，包括开着 TUN 启动 Bowel、崩溃后和更新后。TUN 运行中关掉再打开不会再问。原因是：让程序不经询问就以管理员身份运行，需要注册计划任务，而 Windows Defender 会拦截没有代码签名的程序这样做。
  - 提示等待回答时，经过 Bowel 的网络会一直等着。大约两分钟没人回答，Windows 会当作拒绝，这时 Bowel 改用不带 TUN 的内核，并在 TUN 那一项里说明。
  - 没有人在桌面前时回答不了提示，所以在 Windows 上通过 SSH 运行的 `bowel daemon` 用不了 TUN。

见[接管、TUN 与出口锁定](takeover.zh-CN.md)。

## 导入的配置里哪些不用

导入一份自带路由组和规则的完整 Clash 或 mihomo 配置、选择按它的路由分流时，Bowel 用的是它的节点、路由组、规则，以及这些用到的节点来源（`proxy-providers`）、规则集（`rule-providers`）和子规则（`sub-rules`）。

**不用的部分**：`dns`、`hosts`、`sniffer`、`tun`、`listeners`、`tunnels`、`mixed-port`、`port`、`socks-port`、`redir-port`、`tproxy-port`。这些按 Bowel 自己的设置；配置里开着其中哪几项，路由组页面上会列出来。日志级别、外部控制器、密钥这类设置也不用。在电脑上，可以选择把配置里的 DNS 服务器等几项复制到「设置 › DNS」。

**会拒绝的配置**，Bowel 会说明原因：

- 有 `relay` 类型的路由组：内核已经不支持，请在节点上改用 `dialer-proxy`（见[链式代理](chain.zh-CN.md#自己在配置里写-dialer-proxy)）
- 有路由组但没有规则；路由组没有成员；路由组或规则引用了不存在的节点、路由组、节点来源、规则集或子规则；`filter` 或 `exclude-filter` 不是有效的正则表达式
- 节点或路由组没有名字，或者叫 `MOHO-PROBE`（Bowel 自己用的名字）
- 节点来源或规则集的类型不是 `http`、`inline` 或 `file`

**本地文件**：配置里写的文件路径不会被读取，它只在写配置的那台机器上有意义。`type: file` 的节点来源，要在 Bowel 里添加一个同名的本地文件 Provider 才能用；`type: file` 的规则集读不到，请改成链接或内联内容。`http` 类型的下载位置由 Bowel 决定，不按配置里的 `path`。

**用「覆盖」的方式使用一份配置期间**：你自己的规则和规则集会暂停，改回 Bowel 路由后恢复；新建路由组、改规则和测试一个地址都不可用；要让它们继续生效，选[合并](providers.zh-CN.md#合并)。从这份配置的 Provider 里删掉的节点，也会从它的路由组里去掉，直接指向这些节点的规则改为拦截。

## 链式代理

只支持一个入口加一个落地的两段链，入口和落地都只能是普通节点，命令行和 MCP 还不能新建；UDP 能不能通取决于入口。详见[链式代理](chain.zh-CN.md#限制)。
