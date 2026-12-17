package i18n

// Translations for Tailscale MagicDNS / Split DNS status rows and warnings.

func init() {
	for k, v := range jaTailscaleDNS {
		jaTable[k] = v
	}
	for k, v := range hantTailscaleDNS {
		hantTable[k] = v
	}
}

var jaTailscaleDNS = map[string]string{
	"Tailscale 接管着系统 DNS（Use Tailscale DNS）": "Tailscale がシステム DNS を引き継いでいます（Use Tailscale DNS）",
	"读不到 Tailscale 的 DNS 设置":                 "Tailscale の DNS 設定を読み取れません",
	"Tailscale 已开启接管系统 DNS（Use Tailscale DNS），会导致 TUN 下按域名的分流规则失效。请在 Tailscale 中关闭「Use Tailscale DNS」（或运行 tailscale set --accept-dns=false）；关闭后 Bowel 会继续自动接管 MagicDNS 和 Split DNS 分流": "Tailscale がシステム DNS（Use Tailscale DNS）を引き継いでいるため、TUN 下のドメイン別ルールが効かなくなります。Tailscale で「Use Tailscale DNS」をオフにするか tailscale set --accept-dns=false を実行してください。オフにしても Bowel が MagicDNS と Split DNS を自動で処理します",
	"Bowel 已经设置了各网络服务的 DNS，但系统仍在用 Tailscale DNS（%s）。请在 Tailscale 中关闭「Use Tailscale DNS」（或运行 tailscale set --accept-dns=false），关闭后 Bowel 会继续自动处理 MagicDNS 和 Split DNS。":                 "Bowel は各ネットワークサービスの DNS を設定しましたが、システムはまだ Tailscale DNS（%s）を使っています。Tailscale で「Use Tailscale DNS」をオフにするか tailscale set --accept-dns=false を実行してください。オフにしても Bowel が MagicDNS と Split DNS を自動で処理します。",
	"未接管系统 DNS，MagicDNS 由 Bowel 经 Tailscale 网卡解析":    "システム DNS は引き継がれておらず、MagicDNS は Bowel が Tailscale 経由で解決します",
	"从 Tailscale 探测到的 Split DNS，已自动生成 DNS 分流":        "Tailscale から検出された Split DNS です。DNS 振り分けを自動生成しています",
	"从 Tailscale 探测到的 Split DNS（Tailscale 和组网场景已关闭）": "Tailscale から検出された Split DNS です（Tailscale とメッシュネットワークが無効です）",
	"已开启": "オン",
	"未开启": "オフ",
	"未知":  "不明",
}

var hantTailscaleDNS = map[string]string{
	"Tailscale 接管着系统 DNS（Use Tailscale DNS）": "Tailscale 正接管系統 DNS（Use Tailscale DNS）",
	"读不到 Tailscale 的 DNS 设置":                 "讀不到 Tailscale 的 DNS 設定",
	"Tailscale 已开启接管系统 DNS（Use Tailscale DNS），会导致 TUN 下按域名的分流规则失效。请在 Tailscale 中关闭「Use Tailscale DNS」（或运行 tailscale set --accept-dns=false）；关闭后 Bowel 会继续自动接管 MagicDNS 和 Split DNS 分流": "Tailscale 已開啟接管系統 DNS（Use Tailscale DNS），會導致 TUN 下按網域的分流規則失效。請在 Tailscale 中關閉「Use Tailscale DNS」（或執行 tailscale set --accept-dns=false）；關閉後 Bowel 會繼續自動接管 MagicDNS 和 Split DNS 分流",
	"Bowel 已经设置了各网络服务的 DNS，但系统仍在用 Tailscale DNS（%s）。请在 Tailscale 中关闭「Use Tailscale DNS」（或运行 tailscale set --accept-dns=false），关闭后 Bowel 会继续自动处理 MagicDNS 和 Split DNS。":                 "Bowel 已經設定了各網路服務的 DNS，但系統仍在用 Tailscale DNS（%s）。請在 Tailscale 中關閉「Use Tailscale DNS」（或執行 tailscale set --accept-dns=false），關閉後 Bowel 會繼續自動處理 MagicDNS 和 Split DNS。",
	"未接管系统 DNS，MagicDNS 由 Bowel 经 Tailscale 网卡解析":    "未接管系統 DNS，MagicDNS 由 Bowel 經 Tailscale 介面卡解析",
	"从 Tailscale 探测到的 Split DNS，已自动生成 DNS 分流":        "從 Tailscale 偵測到的 Split DNS，已自動產生 DNS 分流",
	"从 Tailscale 探测到的 Split DNS（Tailscale 和组网场景已关闭）": "從 Tailscale 偵測到的 Split DNS（Tailscale 和組網場景已關閉）",
	"已开启": "已開啟",
	"未开启": "未開啟",
	"未知":  "未知",
}
