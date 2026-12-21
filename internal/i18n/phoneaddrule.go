package i18n

// The strings of adding a rule from the phone's home, kept apart from the
// main tables so that work on other parts merges cleanly.

func init() {
	for k, v := range jaPhoneAddRule {
		jaTable[k] = v
	}
	for k, v := range hantPhoneAddRule {
		hantTable[k] = v
	}
}

var jaPhoneAddRule = map[string]string{
	"＋ 加规则":   "＋ ルールを追加",
	"加到哪个路由组": "追加先のルートグループ",
	"你的规则暂停中": "自分のルールは一時停止中",
	"现在按「%s」的配置分流，你自己的规则暂停，这时加的也不会生效。到提供商把它的使用方式改成「合并」，两边的规则就都生效。": "今は「%s」の設定で振り分けているため、自分のルールは一時停止しています。今追加しても有効になりません。プロバイダで使い方を「統合」にすると、両方のルールが有効になります。",
	"去提供商": "プロバイダへ",
}

var hantPhoneAddRule = map[string]string{
	"＋ 加规则":   "＋ 加規則",
	"加到哪个路由组": "加到哪個路由組",
	"你的规则暂停中": "你的規則暫停中",
	"现在按「%s」的配置分流，你自己的规则暂停，这时加的也不会生效。到提供商把它的使用方式改成「合并」，两边的规则就都生效。": "現在按「%s」的設定分流，你自己的規則暫停，這時加的也不會生效。到供應商把它的使用方式改成「合併」，兩邊的規則就都生效。",
	"去提供商": "去供應商",
}
