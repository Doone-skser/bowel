package main

// Files the app makes for the user to keep elsewhere: the configuration,
// a log, a QR code.

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// exportsByCopy is whether a file the app made goes out through the
// system's picker, which takes a copy (mygo.Dialog.SaveCopy): on a phone's
// system, Files on iOS and the storage access framework on Android.
func exportsByCopy() bool { return onMobile }

// saveCopy is the system's picker, a var for tests.
var saveCopy = mygo.Dialog.SaveCopy

// exportsDir is where files wait for a phone's picker to take its copy.
func exportsDir(data string) string { return filepath.Join(data, "exports") }

// exportFile has the user choose where a file goes, and write make it at the
// path it is given. It returns where the file went, "" when the user chose
// nowhere: on Android a content URI, which does not say the file's name.
func (a *App) exportFile(o mygo.SaveDialogOptions, write func(path string) error) (string, error) {
	if !exportsByCopy() {
		path, err := mygo.Dialog.Save(o)
		if err != nil || path == "" {
			return "", err
		}
		return path, write(path)
	}
	// A phone's app has no path into another's folders, and Dialog.Save only
	// gives one inside bowel's own: the file is made there, and the picker
	// takes a copy. It may hold subscription links, so it is the user's
	// alone, in a folder that goes whatever comes of it, with anything write
	// left beside it.
	if err := os.MkdirAll(exportsDir(a.dataDir), 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(exportsDir(a.dataDir), "") // 0700
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "export")
	if err := os.WriteFile(tmp, nil, 0o600); err != nil { // write keeps its mode
		return "", err
	}
	if err := write(tmp); err != nil {
		return "", err
	}
	return saveCopy(tmp, o.DefaultPath)
}

// dropExports removes what an export left when the system ended the app with
// its picker open.
func dropExports(data string) {
	if exportsByCopy() {
		_ = os.RemoveAll(exportsDir(data))
	}
}
