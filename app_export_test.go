package main

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"

	"github.com/oboo/moho/internal/backup"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/qr"
)

// aDocument is where Android's picker says a copy went.
const aDocument = "content://com.android.providers.downloads.documents/document/msf%3A1000001234"

// pickedFile is what a phone's picker was given: the file's name there and what
// it held.
type pickedFile struct {
	name string
	data []byte
}

// asPicker answers a phone's picker with to and err, and checks that the
// file it is given is the user's alone.
func asPicker(t *testing.T, to string, err error) *[]pickedFile {
	t.Helper()
	var got []pickedFile
	saved := saveCopy
	t.Cleanup(func() { saveCopy = saved })
	saveCopy = func(path, name string) (string, error) {
		for p, want := range map[string]fs.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			if st, err := os.Stat(p); err != nil {
				t.Error(err)
			} else if st.Mode().Perm() != want {
				t.Errorf("%s is %v while the picker is open, want %v", p, st.Mode().Perm(), want)
			}
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Error(rerr)
		}
		got = append(got, pickedFile{name, data})
		return to, err
	}
	return &got
}

// noExports fails t if an export left a file in the app's folder.
func noExports(t *testing.T, a *App) {
	t.Helper()
	_ = filepath.WalkDir(exportsDir(a.dataDir), func(path string, d fs.DirEntry, err error) error {
		if err == nil && path != exportsDir(a.dataDir) {
			t.Errorf("left behind: %s", path)
		}
		return nil
	})
}

// A file the app made goes out through the system's picker on a phone's
// system, whose apps have no path into another's folders.
func TestPhoneExportsByACopy(t *testing.T) {
	if exportsByCopy() {
		t.Errorf("a computer exports by a copy")
	}
	asIOS(t)
	if !exportsByCopy() {
		t.Errorf("an iPhone does not export by a copy")
	}
}

// 导出配置 on a phone hands the picker a file that imports again, under its
// own name, sealed when there is a password.
func TestPhoneExportsConfig(t *testing.T) {
	a, _ := backupApp(t)
	asIOS(t)
	for _, password := range []string{"", "pw"} {
		got := asPicker(t, aDocument, nil)
		path, err := a.exportConfigDialog(context.Background(), password)
		if err != nil || path != aDocument {
			t.Fatalf("password %q: (%q, %v)", password, path, err)
		}
		if len(*got) != 1 || !strings.HasPrefix((*got)[0].name, "bowel-") || !strings.HasSuffix((*got)[0].name, "."+backup.Ext) {
			t.Fatalf("password %q: the picker got %+v", password, *got)
		}
		file := filepath.Join(t.TempDir(), "c."+backup.Ext)
		if err := os.WriteFile(file, (*got)[0].data, 0o600); err != nil {
			t.Fatal(err)
		}
		if c, err := readImport(file, password, a.settings.Get()); err != nil || len(c.providers) != 1 {
			t.Errorf("password %q: reads back %d providers, %v", password, len(c.providers), err)
		}
		if _, err := readImport(file, "", a.settings.Get()); (password != "") != errors.Is(err, backup.ErrNeedPassword) {
			t.Errorf("password %q: read without one: %v", password, err)
		}
		noExports(t, a)
	}
}

// 存储图片 on a phone hands the picker a PNG that reads back.
func TestPhoneExportsQR(t *testing.T) {
	const link = "https://sub.example/a?token=b"
	code, err := qr.Encode(link)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dataDir: t.TempDir()}
	asIOS(t)
	got := asPicker(t, aDocument, nil)
	if err := a.saveQR(context.Background(), "a/b", code); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || (*got)[0].name != "a-b 二维码.png" {
		t.Fatalf("the picker got %d files, %+v", len(*got), *got)
	}
	if texts, err := qr.DecodeBytes((*got)[0].data); err != nil || len(texts) != 1 || texts[0] != link {
		t.Errorf("the picture reads %q, %v", texts, err)
	}
	noExports(t, a)
}

// The file made for the picker goes when the user closes the picker, when
// the picker fails, and when the file cannot be made, which shows none.
func TestPhoneExportLeavesNothing(t *testing.T) {
	asIOS(t)
	a := &App{dataDir: t.TempDir()}
	full, refused := errors.New("no space"), errors.New("no picker")
	for _, c := range []struct {
		name            string
		write, pick     error
		wantErr         error
		pickers, writes int
	}{
		{"cancelled", nil, nil, nil, 1, 1},
		{"the picker fails", nil, refused, refused, 1, 1},
		{"the file fails", full, nil, full, 0, 1},
	} {
		got, writes := asPicker(t, "", c.pick), 0
		path, err := a.exportFile(mygo.SaveDialogOptions{DefaultPath: "a.txt"}, func(path string) error {
			writes++
			// As backup.WriteFile does when it fails halfway.
			_ = os.WriteFile(path+".tmp", []byte("part"), 0o600)
			_ = os.WriteFile(path, []byte("all"), 0o644)
			return c.write
		})
		if path != "" || !errors.Is(err, c.wantErr) {
			t.Errorf("%s: (%q, %v), want (\"\", %v)", c.name, path, err, c.wantErr)
		}
		if len(*got) != c.pickers || writes != c.writes {
			t.Errorf("%s: %d pickers, %d writes", c.name, len(*got), writes)
		}
		noExports(t, a)
	}
}

// What the app says of an export on a phone: that it went out, and nothing
// when the user closed the picker.
func TestPhoneExportSays(t *testing.T) {
	a, _ := backupApp(t)
	asIOS(t)
	u := &UI{app: a}
	lines := []LogLine{{Time: time.Now(), Level: "info", Text: "one"}, {Time: time.Now(), Level: "error", Text: "two"}}
	for to, want := range map[string][2]string{"": {"", ""}, aDocument: {"已导出（未加密）", "已导出 2 行"}} {
		got := asPicker(t, to, nil)
		if msg, err := u.exportConfigAct(""); err != nil || msg != want[0] {
			t.Errorf("the configuration to %q: (%q, %v), want %q", to, msg, err, want[0])
		}
		if msg, err := u.exportLogs(lines); err != nil || msg != want[1] {
			t.Errorf("the log to %q: (%q, %v), want %q", to, msg, err, want[1])
		}
		if len(*got) != 2 || !strings.HasPrefix((*got)[1].name, "bowel-log-") || strings.Count(string((*got)[1].data), "\n") != 2 {
			t.Errorf("to %q: the picker got %d files", to, len(*got))
		}
		noExports(t, a)
	}
}

// What an export left, when the system ended the app with the picker open,
// goes at the next start; a computer has no such folder to clear.
func TestDropExports(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(exportsDir(dir), "1", "export")
	if err := os.MkdirAll(filepath.Dir(left), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(left, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dropExports(dir)
	if !exists(left) {
		t.Error("a computer cleared the folder")
	}
	asIOS(t)
	dropExports(dir)
	if exists(exportsDir(dir)) {
		t.Error("the folder is still there")
	}
}

// What is said once a file went out names it on a computer alone: a phone's
// picker answers with no name, or one the user changed.
func TestExportedWords(t *testing.T) {
	t.Cleanup(func() { i18n.Set("zh") })
	check := func(path string, want map[string][3]string) {
		t.Helper()
		for lang, w := range want {
			i18n.Set(lang)
			got := [3]string{configExported(path, false), configExported(path, true), logExported(path, 3)}
			if got != w {
				t.Errorf("%s: %q, want %q", lang, got, w)
			}
		}
	}
	check("/tmp/a.bowel", map[string][3]string{
		"zh": {"已导出到 a.bowel（未加密）", "已导出到 a.bowel（已加密）", "已导出 3 行到 a.bowel"},
		"en": {"Exported to a.bowel (not encrypted)", "Exported to a.bowel (encrypted)", "Exported 3 lines to a.bowel"},
	})
	asIOS(t)
	check(aDocument, map[string][3]string{
		"zh": {"已导出（未加密）", "已导出（已加密）", "已导出 3 行"},
		"en": {"Exported (not encrypted)", "Exported (encrypted)", "Exported 3 lines"},
	})
}

// On a computer an export asks where in the save dialog and writes there
// itself, as ever: no copy, and nothing in the app's folder.
func TestDesktopExports(t *testing.T) {
	if !onDesk(t) {
		return
	}
	a, _ := backupApp(t)
	saved := saveCopy
	t.Cleanup(func() { saveCopy = saved })
	saveCopy = func(string, string) (string, error) { t.Error("a computer exports by a copy"); return "", nil }
	dir := t.TempDir()

	apptest.Reset()
	file := filepath.Join(dir, "mine."+backup.Ext)
	apptest.AnswerSave(file)
	if path, err := a.exportConfigDialog(context.Background(), ""); err != nil || path != file {
		t.Fatalf("the configuration: (%q, %v), want %q", path, err, file)
	}
	if _, err := readImport(file, "", a.settings.Get()); err != nil {
		t.Errorf("the configuration reads back: %v", err)
	}
	picture := filepath.Join(dir, "mine.png")
	apptest.AnswerSave(picture)
	if err := a.saveQR(context.Background(), "one", image.NewGray(image.Rect(0, 0, 4, 4))); err != nil || !exists(picture) {
		t.Errorf("the picture: %v, written %v", err, exists(picture))
	}
	// Closed: nothing is written, and no error.
	apptest.AnswerSave("")
	if path, err := a.exportConfigDialog(context.Background(), ""); err != nil || path != "" {
		t.Errorf("cancelled: (%q, %v)", path, err)
	}

	ds := apptest.Dialogs()
	if len(ds) != 3 {
		t.Fatalf("%d dialogs, want 3", len(ds))
	}
	for i, title := range []string{"导出配置", "存储二维码", "导出配置"} {
		if ds[i].Save == nil || ds[i].Save.Title != title {
			t.Errorf("dialog %d: %+v, want the save dialog of %s", i, ds[i], title)
		}
	}
	if exists(exportsDir(a.dataDir)) {
		t.Error("a computer made the folder for a phone's picker")
	}
}
