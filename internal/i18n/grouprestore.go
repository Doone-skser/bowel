package i18n

// The strings of bringing back deleted route groups with their settings
// (routes.Plan.Removed): the desktop's menu, the phone's and the TV's
// 恢复分组, and the plan's check.

func init() {
	for k, v := range jaGroupRestore {
		jaTable[k] = v
	}
	for k, v := range hantGroupRestore {
		hantTable[k] = v
	}
}

var jaGroupRestore = map[string]string{
	"删除记录有误: %q":        "削除の記録が正しくありません: %q",
	"按默认设置恢复":           "既定の設定で復元",
	"%s 删除，节点策略和设置一起恢复": "%s に削除。ノード戦略と設定も復元します",
	"恢复「%s」并移回 %d 条规则":  "「%s」を復元し、ルール %d 件を戻す",
	"删除时移到「%s」的规则一起移回来": "削除時に「%s」へ移したルールも戻します",
	"恢复分组":              "グループを復元",
	"删除的内置分组":           "削除した内蔵グループ",
	"删除的内置分组：%s":        "削除した内蔵グループ：%s",
}

var hantGroupRestore = map[string]string{
	"删除记录有误: %q":        "刪除記錄有誤: %q",
	"按默认设置恢复":           "以預設設定恢復",
	"%s 删除，节点策略和设置一起恢复": "%s 刪除，節點策略和設定一併恢復",
	"恢复「%s」并移回 %d 条规则":  "恢復「%s」並移回 %d 條規則",
	"删除时移到「%s」的规则一起移回来": "刪除時移到「%s」的規則一併移回來",
	"恢复分组":              "恢復分組",
	"删除的内置分组":           "刪除的內建分組",
	"删除的内置分组：%s":        "刪除的內建分組：%s",
}
