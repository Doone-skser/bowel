package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The pages that tell people which macOS Bowel needs say the version the
// app bundle asks for (LSMinimumSystemVersion): mygo.json's
// macos.minimumSystemVersion, or else MyGo's default, the oldest macOS Go's
// programs run on. When they said an older one, Intel Macs on it installed
// an app that didn't open.
func TestDocsMacOSMinimum(t *testing.T) {
	want := macOSMinimum(t)
	if i := strings.IndexByte(want, '.'); i >= 0 {
		want = want[:i]
	}
	said := regexp.MustCompile(`macOS (\d+)(?: or later| 或更新版本| 或以上版本| veya üzeri| 以降| 이상)`)
	for _, f := range []string{
		"README.md", "README.zh-CN.md", "README.tr.md",
		"docs/guide/install.md", "docs/guide/install.zh-CN.md",
		"site/index.html", "site/download/index.html", "scripts/site-i18n.json",
	} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m := said.FindAllStringSubmatch(string(b), -1)
		if len(m) == 0 {
			t.Errorf("%s: no macOS version found", f)
		}
		for _, v := range m {
			if v[1] != want {
				t.Errorf("%s: %q, the app needs macOS %s", f, v[0], want)
			}
		}
	}
}

func macOSMinimum(t *testing.T) string {
	b, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		MacOS struct {
			MinimumSystemVersion string `json:"minimumSystemVersion"`
		} `json:"macos"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if v := c.MacOS.MinimumSystemVersion; v != "" {
		return v
	}
	f, err := parser.ParseFile(token.NewFileSet(), "third_party/mygo/cmd/mygo/config.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if o := f.Scope.Lookup("minMacOS"); o != nil {
		if s, ok := o.Decl.(*ast.ValueSpec); ok && len(s.Values) == 1 {
			if l, ok := s.Values[0].(*ast.BasicLit); ok {
				if v, err := strconv.Unquote(l.Value); err == nil {
					return v
				}
			}
		}
	}
	t.Fatal("third_party/mygo/cmd/mygo/config.go: no minMacOS constant")
	return ""
}
