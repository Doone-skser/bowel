package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
)

// runPackCheck is bowel pack check: the findings of a pack file, one a
// line, errors first. It runs here, with no bowel running, and fails when
// there is an error among them.
func runPackCheck(c *Ctx) error {
	data, err := os.ReadFile(c.arg(0))
	if err != nil {
		return err
	}
	mode := pack.Import
	if c.has("gallery") {
		mode = pack.Gallery
	}
	p, fs := pack.Check(data, mode)
	if c.json {
		type finding struct {
			Path    string `json:"path"`
			Message string `json:"message"`
			Warning bool   `json:"warning,omitempty"`
		}
		out := struct {
			Kind     pack.Kind `json:"kind,omitempty"`
			Findings []finding `json:"findings"`
		}{Findings: []finding{}}
		if p != nil {
			out.Kind = p.Kind()
		}
		for _, f := range fs {
			out.Findings = append(out.Findings, finding{f.Path, f.Msg, f.Warn})
		}
		b, _ := json.Marshal(out)
		c.printJSON(b, false)
	} else {
		for _, f := range fs {
			line := f.String()
			if f.Warn {
				line = c.paint(yellow, line)
			} else {
				line = c.paint(red, line)
			}
			fmt.Fprintln(c.out, line)
		}
	}
	if n := fs.Errors(); n > 0 {
		return fmt.Errorf(i18n.T("%s：%d 个错误", "%s: %d error(s)"), c.arg(0), n)
	}
	switch {
	case c.json:
	case p.Kind() == pack.KindGroup:
		fmt.Fprintf(c.out, i18n.T("%s：没有错误，是分组包，有 %d 个服务", "%s: no errors: a group pack of %d services")+"\n", c.arg(0), len(p.Services))
	default:
		fmt.Fprintf(c.out, i18n.T("%s：没有错误，是服务包", "%s: no errors: a service pack")+"\n", c.arg(0))
	}
	return nil
}
