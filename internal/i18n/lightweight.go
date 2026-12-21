package i18n

// The strings of 轻量模式 (#655), kept apart from the main tables so that
// work on other parts merges cleanly.

func init() {
	for k, v := range jaLightweight {
		jaTable[k] = v
	}
	for k, v := range hantLightweight {
		hantTable[k] = v
	}
}

var jaLightweight = map[string]string{
	"轻量模式": "軽量モード",
	"关闭窗口后释放界面占用的内存，代理照常运行；再打开时重新载入界面": "ウインドウを閉じると画面が使うメモリを解放します。プロキシはそのまま動き、次に開くと画面を読み込み直します",
}

var hantLightweight = map[string]string{
	"轻量模式": "輕量模式",
	"关闭窗口后释放界面占用的内存，代理照常运行；再打开时重新载入界面": "關閉視窗後釋放介面占用的記憶體，代理照常執行；再開啟時重新載入介面",
}
