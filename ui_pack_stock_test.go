package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/configmerge"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// stockUI is a window whose AI group the user changed, and the mode a
// confirmation there was answered with.
func stockUI(t *testing.T) (*UI, chan configmerge.Mode) {
	t.Helper()
	u := snapUI()
	got := make(chan configmerge.Mode, 1)
	u.pack.meet = func(_ context.Context, st packStock, m configmerge.Mode) error { got <- m; return nil }
	u.changeRouting(func(s *settings.Settings) {
		s.Routing, s.Rules = routes.Plan{}, []routes.UserRule{{Kind: routes.KindSuffix, Value: "mine.example", Route: "ai"}}
		s.Routing.ToggleService("grok")
		s.Routing.MoveService(s.Rules, "poe", "media")
		s.Routing.ToggleRule("openai", "DOMAIN-SUFFIX,sora.com")
	}, nil)
	return u, got
}

// A group Bowel ships, opened from the gallery's page, is compared with the
// one here: nothing is fetched, and merging is what is chosen at first.
func TestPackStockAsk(t *testing.T) {
	u, got := stockUI(t)
	u.askPack("https://bowel.dev/packs/#ai")
	view := func() { u.packDialog(palette()) }
	packLooks(t, view, 1060, 760, "pack-stock", func(tt *ui.Tester) {
		wantParts(t, tt, "AI 服务", "这是 Bowel 自带的路由组。", "你改过的", "已停用：Grok", "移到了别的路由组：Poe", "关闭或改过的规则：1 条",
			"你自己加的规则：1 条", "合并", "没有要添加的", "覆盖", "并删除你加的 1 条规则", "节点和出口设置、你自己建的服务都不变。")
		if hasTextPart(tt, "你没有的") {
			t.Error("nothing is missing")
		}
		noUntracked(t, tt)
	})
	tt := ui.NewTester(view, 390, 800)
	tt.Advance(time.Second)
	shot(t, tt, "pack-stock-phone")

	tt = dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if err := tt.Click("导入"); err != nil { // merging: there is nothing to add
		t.Fatal(err)
	}
	select {
	case m := <-got:
		t.Errorf("merging nothing changed the settings: %s", m)
	default:
	}
	if u.pack.open.Peek() {
		t.Error("still open")
	}

	u.askPack("https://bowel.dev/packs/#ai")
	tt = dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if err := tt.Click("覆盖"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m != configmerge.Overwrite {
		t.Errorf("mode %s", m)
	}
}

func TestPackStockSame(t *testing.T) {
	u, _ := stockUI(t)
	u.askPack("https://bowel.dev/packs/#media") // Poe is in it, and isn't its
	packLooks(t, func() { u.packDialog(palette()) }, 1060, 760, "pack-stock-same", func(tt *ui.Tester) {
		wantParts(t, tt, "流媒体", "你的和服务包库里的一样", "查看")
		if hasTextPart(tt, "覆盖") {
			t.Error("asks how to bring in what is the same")
		}
	})
}

func TestPackStockDeleted(t *testing.T) {
	u, got := stockUI(t)
	u.changeRouting(func(s *settings.Settings) { s.Routing.DeleteGroup(s.Rules, "dev", routes.Default) }, nil)
	u.askPack("https://bowel.dev/packs/#dev")
	packLooks(t, func() { u.packDialog(palette()) }, 1060, 760, "pack-stock-deleted", func(tt *ui.Tester) {
		wantParts(t, tt, "开发", "你没有的", "这个路由组已经删除")
		if hasTextPart(tt, "覆盖") {
			t.Error("asks for a choice that makes no difference")
		}
	})
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m != configmerge.Compatible {
		t.Errorf("mode %s", m)
	}
}
