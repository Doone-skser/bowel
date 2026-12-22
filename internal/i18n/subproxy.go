package i18n

// The strings of downloading subscriptions through the core (#701), kept
// apart from the main tables so that work on other parts merges cleanly.

func init() {
	for k, v := range jaSubProxy {
		jaTable[k] = v
	}
	for k, v := range hantSubProxy {
		hantTable[k] = v
	}
}

var jaSubProxy = map[string]string{
	"通过 Bowel 的代理下载订阅": "Bowel のプロキシ経由でサブスクリプションを取得",
	"没有接管时也经代理下载，去向由当前模式和规则决定；代理用不了时改为直连": "テイクオーバーがオフでもプロキシ経由で取得し、行き先は現在のモードとルールで決まります。プロキシが使えないときは直接接続します",
	"经 Bowel 的代理没有下载成功（%v），不经过它也失败: %w":   "Bowel のプロキシ経由では取得できず（%v）、経由しない接続も失敗しました: %w",
}

var hantSubProxy = map[string]string{
	"通过 Bowel 的代理下载订阅": "透過 Bowel 的代理下載訂閱",
	"没有接管时也经代理下载，去向由当前模式和规则决定；代理用不了时改为直连": "沒有接管時也經代理下載，去向由目前模式和規則決定；代理無法使用時改為直連",
	"经 Bowel 的代理没有下载成功（%v），不经过它也失败: %w":   "經 Bowel 的代理沒有下載成功（%v），不經過它也失敗: %w",
}
