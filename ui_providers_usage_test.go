package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestProviderUsageWords: a subscription whose server sent no usage says
// it isn't known, not that it is unlimited and never expires; a node link,
// which has no usage, says nothing about it; a server that sent the header
// with neither a total nor an expiry is unlimited. What is left comes as
// data first, then days, in the list and in the head.
func TestProviderUsageWords(t *testing.T) {
	u, tt := provParts(t, 1060, 760, func(u *UI, p *pal) {
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			u.provSide(p, false, false)
			provHeadParts(u, p)
		})
	})
	u.prov.open.Set("a")
	tt.Frame()
	tt.Advance(time.Second)
	for _, s := range []string{"69.0 GB · 48 天", "69.0 GB", "48 天", "12.0 GB", "5 天"} {
		if !tt.HasText(s) {
			t.Errorf("lacks %q: %q", s, tt.Texts())
		}
	}

	u.editSnap(func(s *Snapshot) { s.Providers[1].Usage = nil })
	u.prov.open.Set("b")
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("不限流量 · 不过期") || hasTextPart(tt, "不过期") {
		t.Errorf("a subscription with no usage says unlimited: %q", tt.Texts())
	}
	if !tt.HasText("用量未知") || !hasTextPart(tt, "用量未知") {
		t.Errorf("a subscription with no usage doesn't say so: %q", tt.Texts())
	}

	u.prov.open.Set("d")
	tt.Frame()
	tt.Advance(time.Second)
	if hasTextPart(tt, "不限流量") {
		t.Errorf("a node link claims unlimited data: %q", tt.Texts())
	}

	u.editSnap(func(s *Snapshot) { s.Providers[1].Usage = &Usage{} })
	u.prov.open.Set("b")
	tt.Frame()
	tt.Advance(time.Second)
	if !hasTextPart(tt, "不限流量 · 不过期") {
		t.Errorf("a header with no total or expiry isn't unlimited: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// TestProviderCopyLink: a subscription's link is copied from the head,
// without going through 更多 › 分享; 更多's source line copies it too.
func TestProviderCopyLink(t *testing.T) {
	const sub = "https://sub.example-a.com/api/v1/client/subscribe?token=abc"
	u, tt := provParts(t, 1060, 760, provHeadParts)
	u.prov.share = func(id string) (string, error) { return sub, nil }
	u.prov.open.Set("a")
	tt.Frame()
	if err := tt.Click("复制订阅链接"); err != nil {
		t.Fatalf("no 复制订阅链接 in the head: %q", tt.Texts())
	}
	tt.Advance(time.Second)
	if got := tt.Clipboard(); got != sub {
		t.Errorf("clipboard = %q", got)
	}
	if u.prov.shareOpen.Peek() {
		t.Errorf("copying opened the share dialog")
	}

	tt.SetClipboard("")
	const source = "订阅 · https://sub.example-a.com/…"
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := tt.Menu(); !slices.Contains(m, source) {
		t.Fatalf("更多: %q", m)
	}
	if err := tt.ChooseMenuItem(source); err != nil {
		t.Fatalf("the source line can't be chosen: %v", err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if got := tt.Clipboard(); got != sub {
		t.Errorf("source line: clipboard = %q", got)
	}
	noUntracked(t, tt)
}

// TestProviderUsageShots are the page on a computer and a phone, light and
// dark, with a long name, for the pull request's before and after.
func TestProviderUsageShots(t *testing.T) {
	long := func(u *UI) {
		u.editSnap(func(s *Snapshot) {
			s.Providers[0].Name = "服务商 A · 香港日本新加坡美国 IPLC 专线 Premium Plus"
			s.Providers[1].Usage = nil
		})
	}
	for _, dark := range []bool{false, true} {
		suffix := map[bool]string{false: "", true: "-dark"}[dark]
		u := providersUIFixture(t)
		long(u)
		tt := ui.NewTesterWith(u.view, 1060, 760, ui.TesterOptions{Dark: dark})
		tt.Advance(time.Second)
		shot(t, tt, "usage-desktop"+suffix)
		u.prov.open.Set("b")
		tt.Frame()
		tt.Advance(time.Second)
		shot(t, tt, "usage-desktop-unknown"+suffix)

		u = fixtureUI()
		provFixture(u)
		long(u)
		tt = ui.NewTesterWith(u.view, phoneW, phoneH, ui.TesterOptions{Dark: dark})
		tt.SetInsets(32, 0, 16, 0)
		phoneSettle(tt)
		shot(t, tt, "usage-phone"+suffix)
		if err := tt.Click(u.snap.Peek().Providers[0].Name); err != nil {
			t.Fatal(err)
		}
		phoneSettle(tt)
		shot(t, tt, "usage-phone-detail"+suffix)
	}
}

// TestPhoneProviderUsage: on a phone, the list says data left, then days,
// and a subscription's page copies its link in one tap.
func TestPhoneProviderUsage(t *testing.T) {
	const sub = "https://sub.example-a.com/api/v1/client/subscribe?token=abc"
	u := fixtureUI()
	provFixture(u)
	u.prov.share = func(id string) (string, error) { return sub, nil }
	u.editSnap(func(s *Snapshot) { s.Providers[1].Usage = nil })
	tt := ui.NewTester(u.view, phoneW, phoneH)
	tt.SetInsets(32, 0, 16, 0)
	phoneSettle(tt)
	if !tt.HasText("69.0 GB · 48 天") || !tt.HasText("用量未知") {
		t.Errorf("phone list: %q", tt.Texts())
	}
	if err := tt.Click("服务商 A"); err != nil {
		t.Fatal(err)
	}
	phoneSettle(tt)
	if err := tt.Click("复制订阅链接"); err != nil {
		t.Fatalf("no 复制订阅链接 on the page: %q", tt.Texts())
	}
	phoneSettle(tt)
	if got := tt.Clipboard(); got != sub {
		t.Errorf("clipboard = %q", got)
	}
}
