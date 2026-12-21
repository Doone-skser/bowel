package main

// The 设置 window's rows for exporting and importing the configuration
// (app_backup.go), in the backup section.

import (
	"errors"
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/backup"
	"github.com/oboo/moho/internal/configmerge"
	"github.com/oboo/moho/internal/i18n"
)

func (u *UI) backupRows(p *pal) {
	pass := u.set.field("backup-pass")
	optRow(p, i18n.T("配置文件密码", "Configuration file password"),
		i18n.T("可选。填了，导出的文件就用它加密，导入加密的文件时也填在这里；不填，导出的文件不加密，里面有订阅链接和节点信息",
			"Optional. With one, an exported file is encrypted with it, and it opens an encrypted file on import; without, an exported file is not encrypted and holds your subscription links and nodes"), func() {
			in := ui.TextInput(pass.text).
				Placeholder(i18n.T("不加密", "No encryption")).Password(true).Key("backup-pass").Label(i18n.T("配置文件密码", "Configuration file password"))

			ctlField(in, p, ctlM).Style(s.Font("SF Mono, Menlo"), s.Width(170))
		})
	optRow(p, i18n.T("导出配置", "Export configuration"),
		phoneSays(i18n.T("把设置、Provider、规则和规则集存成一个文件，换电脑或重装时用；端口、局域网、TUN 等本机设置不在里面",
			"Saves the settings, Providers, rules and rule sets as one file, for another computer or a reinstall; this machine's own settings (ports, LAN, TUN…) are left out")), func() {
			u.backupAction(p, "config-export", i18n.T("导出…", "Export…"), func(v map[string]string) (string, error) {
				return u.exportConfigAct(v["backup-pass"])
			})
		})
	optRow(p, i18n.T("导入配置（兼容）", "Import configuration (merge)"),
		i18n.T("用文件里本机没有的 Provider；不覆盖、不删除本机已有的，设置和规则集都不动",
			"Adds only the Providers this machine lacks; nothing here is replaced or deleted, and the settings and rule sets stay"), func() {
			u.backupAction(p, "config-import-merge", i18n.T("导入…", "Import…"), func(v map[string]string) (string, error) {
				path, err := u.app.importConfigDialog(bg(), v["backup-pass"], configmerge.Compatible)
				switch {
				case errors.Is(err, backup.ErrNeedPassword):
					return "", errors.New(i18n.T("这个文件设了密码，请先填上面的「配置文件密码」再导入", "This file has a password: fill in “Configuration file password” above, then import again"))
				case err != nil || path == "":
					return "", err
				}
				return i18n.T("已导入（兼容：只补了本机没有的 Provider）；本机的端口、局域网和接管设置没有变", "Imported (merge: only the Providers this machine lacked were added); this machine's ports, LAN and takeover settings are as they were"), nil
			})
		})
	optRow(p, i18n.T("导入配置（覆盖）", "Import configuration (overwrite)"),
		i18n.T("用文件里的配置替换现在的 Provider、规则和规则集；本机设置保持不变，导入后可以撤销",
			"Replaces this machine's Providers, rules and rule sets with a file's; its own settings stay, and the import can be undone"), func() {
			optShow(func() bool { return u.snap.Get().CanUndoImport }, func() {
				u.backupAction(p, "config-undo", i18n.T("撤销上次导入", "Undo last import"), func(v map[string]string) (string, error) {
					return i18n.T("已撤销上次导入", "Undid the last import"), u.app.undoImport()
				})
			})
			u.backupAction(p, "config-import", i18n.T("导入…", "Import…"), func(v map[string]string) (string, error) {
				path, err := u.app.importConfigDialog(bg(), v["backup-pass"], configmerge.Overwrite)
				switch {
				case errors.Is(err, backup.ErrNeedPassword):
					return "", errors.New(i18n.T("这个文件设了密码，请先填上面的「配置文件密码」再导入", "This file has a password: fill in “Configuration file password” above, then import again"))
				case err != nil || path == "":
					return "", err
				}
				return i18n.T("已导入；本机的端口、局域网和接管设置没有变", "Imported; this machine's ports, LAN and takeover settings are as they were"), nil
			})
		})
}

// exportConfigAct exports the configuration where the user chooses, and is
// what to say of it: nothing when they chose nowhere.
func (u *UI) exportConfigAct(password string) (string, error) {
	path, err := u.app.exportConfigDialog(bg(), password)
	if err != nil || path == "" {
		return "", err
	}
	return configExported(path, password != ""), nil
}

// configExported says that the configuration went to path. A phone's picker
// does not say what the user called the file there.
func configExported(path string, sealed bool) string {
	switch name := filepath.Base(path); {
	case exportsByCopy() && sealed:
		return i18n.T("已导出（已加密）", "Exported (encrypted)")
	case exportsByCopy():
		return i18n.T("已导出（未加密）", "Exported (not encrypted)")
	case sealed:
		return fmt.Sprintf(i18n.T("已导出到 %s（已加密）", "Exported to %s (encrypted)"), name)
	default:
		return fmt.Sprintf(i18n.T("已导出到 %s（未加密）", "Exported to %s (not encrypted)"), name)
	}
}

// backupAction is optAction for an action that may come to nothing, a
// dialog the user closed: it then says nothing. The values it reads, run
// reads from the fields as it starts: run goes on off the main thread.
func (u *UI) backupAction(p *pal, key, label string, run func(v map[string]string) (string, error)) {
	busy := func() bool { return u.set.busy.Get()[key] }
	actionBtn(p, label, busy).Key(key).OnClick(func() {
		if u.app == nil || u.set.busy.Peek()[key] {
			return
		}
		u.setBusy(key, true)
		v := u.set.texts()
		go func() {
			msg, err := run(v)
			if err != nil {
				msg = err.Error()
			}
			u.settingsUpdate(func() {
				u.setBusy(key, false)
				if msg != "" {
					u.setToast(msg)
				}
			})
		}()
	})
}
