package i18n

// The strings of the IPv6 Fake-IP range (core.Options.FakeIPRangeV6, #683),
// kept apart from the main tables so that work on other parts merges cleanly.

func init() {
	for k, v := range jaFakeIP6 {
		jaTable[k] = v
	}
	for k, v := range hantFakeIP6 {
		hantTable[k] = v
	}
}

var jaFakeIP6 = map[string]string{
	"IPv6 Fake-IP 网段": "IPv6 Fake-IP 範囲",
	"IPv6 开着时，AAAA 查询从这里拿假地址；留空只用 IPv4 假地址":                 "IPv6 がオンのとき、AAAA クエリはここから偽アドレスを受け取ります。空欄なら IPv4 の偽アドレスだけを使います",
	"IPv6 Fake-IP 网段要写成 IPv6 网段，如 fdfe:dcba:9877::1/64: %s": "IPv6 Fake-IP 範囲は IPv6 のプレフィックスで指定してください（例: fdfe:dcba:9877::1/64）: %s",
}

var hantFakeIP6 = map[string]string{
	"IPv6 Fake-IP 网段": "IPv6 Fake-IP 網段",
	"IPv6 开着时，AAAA 查询从这里拿假地址；留空只用 IPv4 假地址":                 "IPv6 開著時，AAAA 查詢從這裡拿假位址；留空只用 IPv4 假位址",
	"IPv6 Fake-IP 网段要写成 IPv6 网段，如 fdfe:dcba:9877::1/64: %s": "IPv6 Fake-IP 網段要寫成 IPv6 網段，如 fdfe:dcba:9877::1/64: %s",
}
