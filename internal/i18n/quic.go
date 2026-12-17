package i18n

// The strings of 拦下 QUIC (routes.Policy.BlockQUIC), kept apart from the
// main tables so that work on other parts merges cleanly.

func init() {
	for k, v := range jaQUIC {
		jaTable[k] = v
	}
	for k, v := range hantQUIC {
		hantTable[k] = v
	}
}

var jaQUIC = map[string]string{
	"拦下 QUIC": "QUIC をブロック",
	"这个路由组的 QUIC（UDP 443）改用 TCP 走节点；部分语音、实时功能可能受影响":              "このルートグループの QUIC（UDP 443）は TCP に切り替えてノード経由で通信します。音声やリアルタイム機能の一部に影響することがあります",
	"拦下路由组的 QUIC（UDP 443），网页改用 TCP 走节点；部分语音、实时功能可能受影响。直接连接时不起作用": "ルートグループの QUIC（UDP 443）をブロックし、サイトは TCP でノード経由にします。音声やリアルタイム機能の一部に影響することがあります。直接接続中は効果がありません",
	"开：QUIC 改用 TCP 走节点":         "オン：QUIC は TCP でノード経由",
	"开（直接连接时不起作用）":              "オン（直接接続中は効果なし）",
	"不再拦下 QUIC":                 "QUIC のブロックを解除しました",
	"已拦下 QUIC；它现在直接连接，改回走节点后生效": "QUIC をブロックしました。今は直接接続のため、ノード経由に戻すと有効になります",
	"已拦下 QUIC，网页改用 TCP 走节点":     "QUIC をブロックしました。サイトは TCP でノード経由になります",
	"这条路由直接连接，拦下 QUIC 不起作用":     "このルートは直接接続のため、QUIC のブロックは効果がありません",
}

var hantQUIC = map[string]string{
	"拦下 QUIC": "攔下 QUIC",
	"这个路由组的 QUIC（UDP 443）改用 TCP 走节点；部分语音、实时功能可能受影响":              "這個路由組的 QUIC（UDP 443）改用 TCP 走節點；部分語音、即時功能可能受影響",
	"拦下路由组的 QUIC（UDP 443），网页改用 TCP 走节点；部分语音、实时功能可能受影响。直接连接时不起作用": "攔下路由組的 QUIC（UDP 443），網頁改用 TCP 走節點；部分語音、即時功能可能受影響。直接連線時不起作用",
	"开：QUIC 改用 TCP 走节点":         "開：QUIC 改用 TCP 走節點",
	"开（直接连接时不起作用）":              "開（直接連線時不起作用）",
	"不再拦下 QUIC":                 "不再攔下 QUIC",
	"已拦下 QUIC；它现在直接连接，改回走节点后生效": "已攔下 QUIC；它現在直接連線，改回走節點後生效",
	"已拦下 QUIC，网页改用 TCP 走节点":     "已攔下 QUIC，網頁改用 TCP 走節點",
	"这条路由直接连接，拦下 QUIC 不起作用":     "這條路由直接連線，攔下 QUIC 不起作用",
}
