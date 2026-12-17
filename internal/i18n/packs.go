package i18n

// The strings of service packs and group packs (bowel pack), kept apart
// from the main tables so that work on other parts merges cleanly.

func init() {
	for k, v := range jaPacks {
		jaTable[k] = v
	}
	for k, v := range hantPacks {
		hantTable[k] = v
	}
}

var jaPacks = map[string]string{
	"写服务包和分组包用":                          "サービスパックとグループパックの作成用",
	"检查一个包文件：格式、上限、规则写法":                 "パックファイルを検査：形式・上限・ルールの書き方",
	"按图库的要求检查：要有 id 和版本，不收整国的规则库和过短的关键词": "ギャラリーの基準で検査：id とバージョンが必須、国全体のリストや短すぎるキーワードは不可",
	"%s：%d 个错误":             "%s：エラー %d 件",
	"%s：没有错误，是服务包":          "%s：エラーなし。サービスパックです",
	"%s：没有错误，是分组包，有 %d 个服务": "%s：エラーなし。サービス %d 個のグループパックです",
}

var hantPacks = map[string]string{
	"写服务包和分组包用":                          "撰寫服務包和分組包用",
	"检查一个包文件：格式、上限、规则写法":                 "檢查一個包檔案：格式、上限、規則寫法",
	"按图库的要求检查：要有 id 和版本，不收整国的规则库和过短的关键词": "依圖庫的要求檢查：須有 id 和版本，不收整個國家的規則庫和過短的關鍵字",
	"%s：%d 个错误":             "%s：%d 個錯誤",
	"%s：没有错误，是服务包":          "%s：沒有錯誤，是服務包",
	"%s：没有错误，是分组包，有 %d 个服务": "%s：沒有錯誤，是分組包，有 %d 個服務",
}
