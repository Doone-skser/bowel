package cli

// bowel skin: half of it is the loop of whoever writes a skin pack, which
// runs in this process with no Bowel running (check, render, new, guide,
// export: Env.Local), and half works on the running Bowel (list, use, back,
// remove). submit does its work here and asks the user first.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/oboo/moho/internal/i18n"
)

// SkinSubmission is what `bowel skin submit` is about to publish, for the
// user to agree to.
type SkinSubmission struct {
	Name     string
	Detail   string   // what, where and as whom, in lines
	Previews []string // PNG files, absolute paths
}

type skinRow struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
	InUse   bool   `json:"inUse"`
}

func skinKind(k string) string {
	switch k {
	case "builtin":
		return i18n.T("内置", "Built in")
	case "gallery":
		return i18n.T("已下载", "Downloaded")
	case "mine":
		return i18n.T("我的皮肤", "Yours")
	case "folder":
		return i18n.T("开发中", "In development")
	}
	return k
}

func runSkin(c *Ctx) error {
	// The command is raw, for the flags of the ones that run here.
	args := slices.DeleteFunc(slices.Clone(c.args), func(a string) bool { return a == "--json" })
	asJSON := len(args) < len(c.args)
	if len(args) == 0 {
		return runLocalSkin(c, c.args)
	}
	one := func() (string, error) {
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			return "", usagef(c.path, i18n.T("用法：%s", "Usage: %s"), "bowel skin "+args[0]+" <id>")
		}
		return args[1], nil
	}
	none := func() error {
		if len(args) != 1 {
			return usagef(c.path, i18n.T("多余的参数：%s", "Too many arguments: %s"), strings.Join(args[1:], " "))
		}
		return nil
	}
	switch args[0] {
	case "list", "ls":
		if err := none(); err != nil {
			return err
		}
		c.json = asJSON
		return skinList(c)
	case "use":
		id, err := one()
		if err != nil {
			return err
		}
		c.json = asJSON
		return skinUse(c, id)
	case "back":
		if err := none(); err != nil {
			return err
		}
		c.json = asJSON
		var out struct{ InUse string }
		raw, err := c.get("use_skin", map[string]any{"previous": true}, &out)
		if err != nil {
			return err
		}
		c.done(raw, fmt.Sprintf(i18n.T("已换回 %s", "Back to %s"), out.InUse))
		return nil
	case "remove", "rm":
		id, err := one()
		if err != nil {
			return err
		}
		c.json = asJSON
		raw, err := c.call("remove_skin", map[string]any{"id": id})
		if err != nil {
			return err
		}
		c.done(raw, fmt.Sprintf(i18n.T("已删除 %s", "Removed %s"), id))
		return nil
	case "submit":
		if c.env.SubmitSkin == nil {
			return errors.New("skin submit: not available")
		}
		return c.env.SubmitSkin(c.env.Context, args[1:], c.confirmSkin)
	}
	return runLocalSkin(c, c.args)
}

func runLocalSkin(c *Ctx, args []string) error {
	run := c.env.Local["skin"]
	if run == nil {
		return errors.New("skin: not available")
	}
	return run(args)
}

func skinList(c *Ctx) error {
	var out struct {
		Skins    []skinRow `json:"skins"`
		Previous string    `json:"previous"`
	}
	raw, err := c.get("list_skins", nil, &out)
	if err != nil {
		return err
	}
	if c.json {
		c.printJSON(raw, false)
		return nil
	}
	var rows [][]cell
	for _, s := range out.Skins {
		on := ""
		if s.InUse {
			on = "●"
		}
		rows = append(rows, []cell{t(on), t(s.ID), t(s.Name), t(s.Version), t(skinKind(s.Kind))})
	}
	c.table([]string{"", "ID", i18n.T("名称", "Name"), i18n.T("版本", "Version"), i18n.T("来源", "From")}, rows)
	return nil
}

// skinUse puts on a skin Bowel has, by id, or one in a folder. A name with
// a separator is a folder; a bare one is a folder only when it holds a
// skin.json, as after `bowel skin new frost`.
func skinUse(c *Ctx, what string) error {
	args := map[string]any{"id": what}
	_, err := os.Stat(filepath.Join(what, "skin.json"))
	if err == nil || strings.ContainsAny(what, `/\`) || what == "." {
		abs, err := filepath.Abs(what)
		if err != nil {
			return err
		}
		args = map[string]any{"path": abs}
	}
	var out struct {
		InUse    string   `json:"inUse"`
		Version  string   `json:"version"`
		Dir      string   `json:"dir"`
		Warnings []string `json:"warnings"`
	}
	raw, err := c.get("use_skin", args, &out)
	if err != nil {
		return err
	}
	if !c.json {
		for _, w := range out.Warnings {
			c.warn(w)
		}
	}
	msg := fmt.Sprintf(i18n.T("正在使用 %s", "Using %s"), out.InUse)
	if out.Dir != "" {
		msg = fmt.Sprintf(i18n.T("正在使用 %s %s，已保存到我的皮肤", "Using %s %s, saved to your own skins"), out.InUse, out.Version)
	}
	c.done(raw, msg)
	return nil
}

// confirmSkin has the user agree to s being published: at their terminal,
// when it is a person's and no agent runs the command, or else in a dialog
// of the running Bowel. The policy for agents has no say in it: what is
// published can't be taken back.
func (c *Ctx) confirmSkin(s SkinSubmission) error {
	if Agent(c.env.Getenv) == "" {
		ask := c.env.Ask
		if ask == nil {
			ask = askLine
		}
		answer, err := ask(s.Detail + "\n" + strings.Join(s.Previews, "\n") + "\n" + i18n.T("提交后任何人都能看到。输入 submit 确认：", "Anyone can see it once it is submitted. Type submit to confirm: "))
		if !errors.Is(err, ErrNoTerminal) {
			if err != nil {
				return err
			}
			if !strings.EqualFold(strings.TrimSpace(answer), "submit") {
				return errors.New(i18n.T("已取消，没有提交", "Cancelled: nothing was submitted"))
			}
			return nil
		}
	}
	fmt.Fprintln(c.errw, i18n.T("正在 Bowel 里询问用户…", "Asking the user in Bowel…"))
	raw, err := c.call("confirm_skin_submit", map[string]any{"name": s.Name, "detail": s.Detail, "previews": append([]string{}, s.Previews...)})
	if err != nil {
		return err
	}
	// Anything but the answer it gives is not a yes.
	if !strings.Contains(string(raw), `"confirmed": true`) && !strings.Contains(string(raw), `"confirmed":true`) {
		return errors.New(i18n.T("用户没有同意提交这款皮肤。", "The user did not agree to publish this skin."))
	}
	return nil
}
