package main

import (
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
)

// dropState is a backup dropped on the window, waiting for its password:
// open while the dialog asks for it.
type dropState struct {
	open *ui.Signal[bool]
	path *ui.Signal[string]
	pass *ui.Signal[string]
}

func newDropState() dropState {
	return dropState{open: ui.NewSignal(false), path: ui.NewSignal(""), pass: ui.NewSignal("")}
}

// dropFiles takes files dropped on the window. A .bowel backup opens the
// password dialog (empty for an unencrypted one); a Clash config or node list
// is added as a Provider, which is what the same file does from the menu.
func (u *UI) dropFiles(paths []string) {
	for _, path := range paths {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".bowel":
			u.drop.path.Set(path)
			u.drop.pass.Set("")
			u.drop.open.Set(true)
		case ".yaml", ".yml", ".txt", ".conf", ".json":
			// A service pack goes to its confirmation, not to Providers.
			if data, err := os.ReadFile(path); err == nil && len(data) <= pack.MaxSize && isPack(path, data) {
				u.askPack(path)
				continue
			}
			if strings.EqualFold(filepath.Ext(path), ".json") {
				continue
			}
			name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			go func(path, name string) {
				if err := u.app.addFileAs(path, name); err != nil {
					u.toast(err.Error())
				}
			}(path, name)
		}
	}
}

// dropDialog asks for the backup's password and imports it: what the 备份与恢复
// page asks for, without going there first.
func (u *UI) dropDialog(p *pal) {
	d := &u.drop
	ui.Dialog(d.open, func(panel ui.Element) {
		panel.Key("drop-import")
		// Made as it opens, for the file dropped.
		path := d.path.Peek()
		dialogBox(panel, p, 380, func() {
			dialogTitle(p, i18n.T("导入配置备份", "Import a configuration backup"))
			ui.Text(filepath.Base(path)).Style(s.FontSize(textMeta), s.TextColor(p.mute), s.MaxLines(1), s.Ellipsis("…"))
			pass := ui.TextInput(d.pass).Password(true).Placeholder(i18n.T("密码，未加密则留空", "Password; empty if none"))
			ctlField(pass.Label(i18n.T("密码", "Password")).AutoFocus(), p, ctlM)
			dialogFoot(func() {
				button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("drop-cancel").OnClick(func() { d.open.Set(false) })
				button(p, i18n.T("导入", "Import"), ctlPrimary, ctlM).Key("drop-import-go").OnClick(func() {
					pass := d.pass.Peek()
					d.open.Set(false)
					d.pass.Set("")
					go func() {
						if err := u.app.importConfig(path, pass); err != nil {
							u.toast(err.Error())
						}
					}()
				})
			})
		})
	})
}
