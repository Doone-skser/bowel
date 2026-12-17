package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/provider"
)

// A bowel:// link opens a dialog naming where the subscription is from,
// and adds nothing until 添加 is pressed.
func TestLinkAsksBeforeAdding(t *testing.T) {
	sub := "https://sub.example.com/api/v1/client/subscribe?token=secret"
	l, err := provider.ParseAddLink("bowel://add-provider?url=https%3A%2F%2Fsub.example.com%2Fapi%2Fv1%2Fclient%2Fsubscribe%3Ftoken%3Dsecret")
	if err != nil {
		t.Fatal(err)
	}
	u := snapUI()
	added := make(chan string, 1)
	u.askLink(l, nil)
	u.link.add = func(_ context.Context, src string) (ProviderView, error) {
		added <- src
		return ProviderView{Name: "服务商 A"}, nil
	}
	tt := dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "sub.example.com") || !hasTextPart(tt, "添加订阅") {
		t.Fatalf("the dialog doesn't name the source: %q", tt.Texts())
	}
	if hasTextPart(tt, "secret") {
		t.Errorf("the dialog shows the token: %q", tt.Texts())
	}
	select {
	case src := <-added:
		t.Fatalf("added %s before it was confirmed", src)
	default:
	}
	shot(t, tt, "link-ask")
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	select {
	case src := <-added:
		if src != sub {
			t.Errorf("added %s, want %s", src, sub)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("添加 added nothing")
	}
	tt.Advance(time.Second)
	if u.link.open.Peek() || u.page.Peek() != "providers" {
		t.Errorf("after 添加: open %v, page %s", u.link.open.Peek(), u.page.Peek())
	}
	noUntracked(t, tt)
}

func TestLinkCancel(t *testing.T) {
	l, _ := provider.ParseAddLink("bowel://add-provider?url=https%3A%2F%2Fsub.example.com%2Fs")
	u := snapUI()
	u.askLink(l, nil)
	u.link.add = func(context.Context, string) (ProviderView, error) {
		t.Error("取消 added the subscription")
		return ProviderView{}, nil
	}
	tt := dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Advance(time.Second)
	if u.link.open.Peek() || hasTextPart(tt, "添加订阅") || hasTextPart(tt, "打不开这个链接") {
		t.Errorf("the dialog stayed open: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// A link that can't be taken says why, and offers nothing to add.
func TestLinkRefused(t *testing.T) {
	_, err := provider.ParseAddLink("bowel://add-provider?url=http%3A%2F%2Fsub.example.com%2Fs")
	if err == nil {
		t.Fatal("http should be refused")
	}
	u := snapUI()
	u.askLink(provider.AddLink{}, err)
	tt := dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "打不开这个链接") || !hasTextPart(tt, "https") {
		t.Fatalf("no reason given: %q", tt.Texts())
	}
	if hasTextPart(tt, "添加订阅") {
		t.Errorf("a refused link offers to add: %q", tt.Texts())
	}
	if err := tt.Click("知道了"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.link.open.Peek() || hasTextPart(tt, "添加订阅") || hasTextPart(tt, "打不开这个链接") {
		t.Errorf("the dialog stayed open: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

// dialogParts is a dialog of the window on its own, over nothing: the
// window's other files need not be ported for it.
func dialogParts(dialog func(p *pal)) *ui.Tester {
	return ui.NewTester(func() { dialog(palette()) }, 1060, 760)
}

func TestLinkWhere(t *testing.T) {
	if got := linkWhere("https://a.example:8443/api/sub/?token=x"); got != "a.example:8443/api/sub" {
		t.Errorf("linkWhere = %q", got)
	}
}

// A bowel://add-pack link goes to the pack import, never to the
// subscription dialog; a bowel://add-provider link still does.
func TestLinkDispatchByKind(t *testing.T) {
	pk, err := provider.ParseAddLink("bowel://add-pack?url=https%3A%2F%2Fpacks.example.com%2Fp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	u := snapUI()
	u.openAddLink(pk, nil)
	u.link.add = func(context.Context, string) (ProviderView, error) {
		t.Error("a pack link added a subscription")
		return ProviderView{}, nil
	}
	tt := dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if hasTextPart(tt, "添加订阅") || u.link.link.URL == pk.URL {
		t.Errorf("a pack link opened the subscription dialog: %q", tt.Texts())
	}
	if hasTextPart(tt, "添加") && tt.Click("添加") == nil {
		t.Error("a pack link offers 添加")
	}

	sub, err := provider.ParseAddLink("bowel://add-provider?url=https%3A%2F%2Fsub.example.com%2Fs")
	if err != nil {
		t.Fatal(err)
	}
	u = snapUI()
	u.openAddLink(sub, nil)
	tt = dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "添加订阅") || !hasTextPart(tt, "sub.example.com") {
		t.Errorf("a subscription link didn't ask to add it: %q", tt.Texts())
	}

	// A refused link says why, whatever it asked for.
	_, err = provider.ParseAddLink("bowel://add-pack?url=http%3A%2F%2Fpacks.example.com%2Fp.yaml")
	u = snapUI()
	u.openAddLink(provider.AddLink{}, err)
	tt = dialogParts(u.linkDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "打不开这个链接") || !hasTextPart(tt, "服务包") {
		t.Errorf("a refused pack link gave no reason: %q", tt.Texts())
	}
}
