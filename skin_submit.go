package main

// bowel skin submit: publishes one of the user's own skins as a pull request
// to the gallery's repository, with the user's own gh and no copy of the
// source (internal/skinsubmit). Here it is found, checked and drawn; the
// user sees the drawings and agrees before anything leaves the computer
// (internal/cli's confirmSkin).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/cli"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/skingallery"
	"github.com/oboo/moho/internal/skinsubmit"
	skinfiles "github.com/oboo/moho/skins"
)

func submitSkin(ctx context.Context, args []string, confirm func(cli.SkinSubmission) error) error {
	return submitSkinTo(ctx, args, confirm, os.Stdout, nil)
}

// submitSkinTo is submitSkin, saying to out, with gh as the GitHub CLI; nil
// is the real one.
func submitSkinTo(ctx context.Context, args []string, confirm func(cli.SkinSubmission) error, out io.Writer, gh func(context.Context, []byte, ...string) ([]byte, error)) error {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: bowel skin submit <id|dir>")
	}
	from, err := ownSkinDir(args[0])
	if err != nil {
		return err
	}
	// What is drawn, agreed to and sent is one copy: the folder may be
	// saved to in the meantime.
	tmp, err := os.MkdirTemp("", "bowel-submit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	raw, err := readSkinJSON(from)
	if err != nil {
		return err
	}
	var id struct{ ID string }
	if err := json.Unmarshal(raw, &id); err != nil {
		return fmt.Errorf("skin.json: %w", err)
	}
	if !skingallery.ValidID(id.ID) {
		return fmt.Errorf("id: %q: [a-z0-9-], 2-32 characters", id.ID)
	}
	dir := filepath.Join(tmp, id.ID)
	if err := skingallery.CopyPack(from, dir); err != nil {
		return err
	}
	schema, err := skingallery.CompileSchema(skinfiles.Schema)
	if err != nil {
		return err
	}
	m, found := skingallery.Check(dir, id.ID, schema, skinGalleryCheck)
	if len(found) > 0 {
		return found
	}
	if missing := skinsubmit.Ready(m); len(missing) > 0 {
		return errors.New(i18n.T("皮肤库还需要这些：", "The gallery needs more:") + "\n" + strings.Join(missing, "\n"))
	}
	// The drawings stay when this ends: the user may still be looking.
	shots, err := os.MkdirTemp("", "bowel-previews-")
	if err != nil {
		return err
	}
	var previews []string
	for _, look := range []string{"light", "dark"} {
		if (look == "light" && len(m.Light) == 0) || (look == "dark" && len(m.Dark) == 0) {
			continue
		}
		b, err := drawSkin(ctx, dir, "app", look)
		if err != nil {
			return err
		}
		p := filepath.Join(shots, m.ID+"-"+look+".png")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
		previews = append(previews, p)
		fmt.Fprintln(out, p)
	}
	url, err := skinsubmit.Submit(ctx, skinsubmit.Options{Dir: dir, Meta: m, AppVersion: mygo.App.Version(), GH: gh,
		Confirm: func(_ context.Context, s skinsubmit.Submission) error {
			return confirm(cli.SkinSubmission{Name: skingallery.Pack{Meta: m}.Name(i18n.Lang()), Detail: submissionText(s), Previews: previews})
		}})
	if errors.Is(err, skinsubmit.ErrNoGH) {
		return fmt.Errorf(i18n.T("没有找到已登录的 GitHub 命令行工具 gh。可以安装后运行 `gh auth login` 再提交一次，或者打开 %s，把这个文件夹拖进去：%s",
			"The GitHub CLI, gh, isn't here or isn't signed in. Install it, run `gh auth login` and submit again, or open %s and drop this folder there: %s"), skinsubmit.UploadURL, from)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, url)
	return nil
}

// ownSkinDir is the folder what names: a folder with a skin.json, or the id
// of one of the user's own skins. Those of the gallery and the built-in
// ones are there already.
func ownSkinDir(what string) (string, error) {
	if _, err := os.Stat(filepath.Join(what, "skin.json")); err == nil {
		return filepath.Abs(what)
	}
	if skingallery.ValidID(what) {
		data, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			return "", err
		}
		dir := filepath.Join(data, mySkinsDir, what)
		if _, err := os.Stat(filepath.Join(dir, "skin.json")); err == nil {
			return dir, nil
		}
	}
	return "", fmt.Errorf(i18n.T("我的皮肤里没有 %s，它也不是一个皮肤文件夹", "%s is neither one of your own skins nor a skin's folder"), what)
}

// submissionText says what s publishes, a line each.
func submissionText(s skinsubmit.Submission) string {
	how := i18n.T("新皮肤", "A new skin")
	if s.Update {
		how = fmt.Sprintf(i18n.T("更新，皮肤库里现在是 %s", "An update; the gallery has %s"), s.OldVersion)
	}
	lines := []string{
		fmt.Sprintf("%s (%s) %s · %s", s.Name, s.ID, s.Version, how),
		fmt.Sprintf(i18n.T("作者：%s，许可证：%s", "Author: %s, license: %s"), s.Author, s.License),
		fmt.Sprintf(i18n.T("以 GitHub 帐号 %s 向 %s 提交一个公开的 PR", "A public pull request to %[2]s, as the GitHub account %[1]s"), s.Login, s.Repo),
		fmt.Sprintf(i18n.T("文件：%s", "Files: %s"), strings.Join(s.Files, ", ")),
	}
	if s.PullRequest != "" {
		lines = append(lines, fmt.Sprintf(i18n.T("更新已有的 PR：%s", "Updates the open pull request: %s"), s.PullRequest))
	}
	return strings.Join(lines, "\n")
}
