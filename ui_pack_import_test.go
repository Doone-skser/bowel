package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
)

const uiPack = `name: ChatGPT
author: Someone
domains: [chatgpt.com, openai.com, sora.com]
rulesets: [https://lists.example.net/openai.list]
apps:
  windows: [ChatGPT.exe]
  macos: [{name: ChatGPT.app, id: com.openai.chat}]
  linux: [chatgpt]
  android: [com.openai.chatgpt]
policy:
  group: new
  lock: true
  quic: block
  udp: true
  entry: tun
`

// fetchedPack is data fetched from source, checked.
func fetchedPack(t *testing.T, source, data string) *pack.Fetched {
	t.Helper()
	p, fs := pack.Check([]byte(data), pack.Import)
	f := &pack.Fetched{Source: source, Raw: source, Data: []byte(data), Findings: fs}
	if fs.Errors() == 0 {
		f.Pack = p
	}
	return f
}

// packUI is a window whose pack confirmation fetches data and records
// what it would import.
func packUI(t *testing.T, data string) (*UI, chan packChoice) {
	u := snapUI()
	got := make(chan packChoice, 1)
	u.pack.fetch = func(_ context.Context, src string) (*pack.Fetched, error) { return fetchedPack(t, src, data), nil }
	u.pack.imp = func(_ context.Context, _ *pack.Fetched, c packChoice) (string, error) {
		got <- c
		return routes.PackServiceID("chatgpt"), nil
	}
	return u, got
}

// The confirmation says where the pack is from, where it goes, what it
// recognises, what it takes from OpenAI and what of its policy this
// version leaves out; nothing is imported until 导入.
func TestPackAskShowsWhatItTakes(t *testing.T) {
	u, got := packUI(t, uiPack)
	u.askPack("https://packs.example.com/chatgpt.yaml")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	for _, want := range []string{
		"导入服务包「ChatGPT」", "packs.example.com", "作者：Someone", "新建分组「ChatGPT」",
		"网站 3 个", "规则集 1 个（lists.example.net）", "ChatGPT.exe", "com.openai.chatgpt", "全部流量",
		"*.openai.com 等 3 个现在在「AI 服务 / OpenAI」里，导入后归这里",
		"出口锁定", "拦下 QUIC",
		"只用能走 UDP 的节点：这个版本的 Bowel 还不支持，已忽略",
		"要求打开 TUN：这个版本的 Bowel 还不支持，已忽略",
	} {
		if !hasTextPart(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	select {
	case c := <-got:
		t.Fatalf("imported %+v before 导入", c)
	default:
	}
	shot(t, tt, "pack-ask")
	if err := tt.Click("导入"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	select {
	case c := <-got:
		if c.Group != "" || c.Lock == nil || !*c.Lock || c.QUIC == nil || !*c.QUIC || c.Policy != nil {
			t.Errorf("choice %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("导入 imported nothing")
	}
	tt.Advance(time.Second)
	if u.pack.open.Peek() {
		t.Error("still open after the import")
	}
	noUntracked(t, tt)
}

// 取消 closes the confirmation and imports nothing.
func TestPackCancel(t *testing.T) {
	u, got := packUI(t, uiPack)
	u.askPack("/home/me/chatgpt.yaml")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "来自本地文件 chatgpt.yaml") {
		t.Fatalf("the file isn't named: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if u.pack.open.Peek() || hasTextPart(tt, "导入服务包") {
		t.Errorf("still open: %q", tt.Texts())
	}
	select {
	case c := <-got:
		t.Fatalf("取消 imported %+v", c)
	default:
	}
	noUntracked(t, tt)
}

// A group the pack names that isn't here is the user's to pick: 导入
// does nothing until they have.
func TestPackUnknownGroupIsPicked(t *testing.T) {
	u, got := packUI(t, strings.Replace(uiPack, "group: new", "group: games", 1))
	u.askPack("https://packs.example.com/chatgpt.yaml")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "包要放进的路由组「games」现在没有，请选一个。") || !hasTextPart(tt, "选择路由组…") {
		t.Fatalf("no ask: %q", tt.Texts())
	}
	_ = tt.Click("导入")
	tt.Advance(time.Second)
	select {
	case c := <-got:
		t.Fatalf("imported %+v with no group picked", c)
	default:
	}
	if !u.pack.open.Peek() {
		t.Error("closed with no group picked")
	}
}

// A pack without a policy goes where it was imported from.
func TestPackGoesWhereAsked(t *testing.T) {
	u, got := packUI(t, "name: Docs\ndomains: [docs.example.org]\n")
	u.askPackFor("https://packs.example.com/docs.yaml", "dev")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if hasTextPart(tt, "出口锁定") {
		t.Errorf("exit settings for a pack that asks for none: %q", tt.Texts())
	}
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	if c := <-got; c.Group != "dev" || c.Lock != nil || c.QUIC != nil {
		t.Errorf("choice %+v", c)
	}
}

// What can't be imported says why, and offers nothing to import: a file
// with mistakes, a group pack without a service, a source that can't be read.
func TestPackRefused(t *testing.T) {
	group := "names: {en: Games}\ngroup: {names: {en: Games}}\nservices: []\n"
	for data, want := range map[string]string{
		"name: X\ndomains: [x.example]\nproxies: []\n": "不能导入这个服务包",
		group: "不能导入这个服务包",
	} {
		u, _ := packUI(t, data)
		u.askPack("https://packs.example.com/x.yaml")
		tt := dialogParts(u.packDialog)
		tt.Advance(time.Second)
		if !hasTextPart(tt, want) || hasTextPart(tt, "导入服务包「") {
			t.Errorf("%s: %q", want, tt.Texts())
		}
		if err := tt.Click("知道了"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if u.pack.open.Peek() {
			t.Error("still open")
		}
	}
	u := snapUI()
	u.pack.fetch = func(context.Context, string) (*pack.Fetched, error) { return nil, errors.New("HTTP 404") }
	u.askPack("https://packs.example.com/x.yaml")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "打不开这个服务包") || !hasTextPart(tt, "HTTP 404") {
		t.Errorf("%q", tt.Texts())
	}
}

// 导入服务包 asks for the source first, then goes on to it.
func TestPackSourceInput(t *testing.T) {
	u, _ := packUI(t, uiPack)
	asked := make(chan string, 1)
	inner := u.pack.fetch
	u.pack.fetch = func(ctx context.Context, src string) (*pack.Fetched, error) {
		asked <- src
		return inner(ctx, src)
	}
	u.openPackImport("ai")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "粘贴服务包或分组包的 https 链接") {
		t.Fatalf("%q", tt.Texts())
	}
	u.pack.text.Set("https://github.com/u/r/blob/main/chatgpt.yaml")
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err)
	}
	if src := <-asked; src != "https://github.com/u/r/blob/main/chatgpt.yaml" {
		t.Errorf("asked %q", src)
	}
	tt.Advance(time.Second)
	if !hasTextPart(tt, "导入服务包「ChatGPT」") {
		t.Errorf("%q", tt.Texts())
	}
}

// packSumOf picks out what the panel points at: an app many products use,
// a whole country's list, the policy group, the user's own rules alike.
func TestPackSum(t *testing.T) {
	data := "name: Web\ndomains: [geoip:CN, example.com]\napps: {windows: [chrome.exe], macos: [{name: Arc.app}], android: [com.android.chrome]}\npolicy: {group: media, lock: true, dns: node, ipv6: refuse}\n"
	f := fetchedPack(t, "https://raw.githubusercontent.com/u/r/main/web.yaml", data)
	all := routes.Build(routes.Plan{}, nil)
	users := []routes.UserRule{{Kind: routes.KindSuffix, Value: "example.com", Route: "dev"}}
	s := packSumOf(f, all, users)
	if s.Where != "raw.githubusercontent.com" || s.Group != "media" || s.New || s.Ask != "" {
		t.Errorf("%+v", s)
	}
	if len(s.Shared) != 3 || len(s.Whole) != 1 || len(s.Doubled) != 1 {
		t.Errorf("shared %v whole %v doubled %v", s.Shared, s.Whole, s.Doubled)
	}
	if len(s.Ignored) != 0 { // the lock does DNS and IPv6 already
		t.Errorf("ignored %v", s.Ignored)
	}
	if len(s.Apps) != 3 || !s.Apps[0].Here {
		t.Errorf("this platform's apps first: %+v", s.Apps)
	}
}

func TestPackPolicyOf(t *testing.T) {
	if q := packPolicyOf(&pack.Strategy{Mode: "region", Regions: []string{"JP"}}, nil); q == nil || q.Mode != routes.ModeAuto || q.Regions[0] != "JP" {
		t.Errorf("region: %+v", q)
	}
	if q := packPolicyOf(&pack.Strategy{Mode: "fixed", Regions: []string{"US"}}, []string{""}); q != nil {
		t.Errorf("fixed with no node: %+v", q)
	}
	if q := packPolicyOf(&pack.Strategy{Mode: "order", Regions: []string{"US", "JP"}}, []string{"a", "b"}); q == nil || q.Mode != routes.ModeOrder || len(q.Order) != 2 {
		t.Errorf("order: %+v", q)
	}
}

// galleryIndex is an index of the gallery's packs/: what the first step
// lists.
func galleryIndex(t *testing.T) *pack.Index {
	t.Helper()
	b, err := pack.BuildIndex("packs", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return &b.Index
}

// 导入服务包 lists the gallery above the link; 导入 on a pack fetches it
// from the gallery and goes on to the confirmation, which says it is the
// gallery's, signature checked.
func TestPackGalleryList(t *testing.T) {
	u, _ := packUI(t, uiPack)
	idx := galleryIndex(t)
	u.pack.index = func(context.Context, bool) (*pack.Index, error) { return idx, nil }
	asked := make(chan pack.Entry, 1)
	u.pack.fromGallery = func(_ context.Context, e pack.Entry) (*pack.Fetched, error) {
		asked <- e
		data, err := os.ReadFile(filepath.Join("packs", e.ID, pack.GalleryFile))
		if err != nil {
			return nil, err
		}
		f := fetchedPack(t, "https://bowel.dev/packs/files/"+e.ID+"-"+e.Version+".yaml", string(data))
		f.Gallery, f.Version = e.ID, e.Version
		return f, nil
	}
	u.openPackImport("dev")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	for _, want := range []string{"服务包库", "Notion", "网站 5 个 · 应用 3 个 · 作者 Bowel", "从链接或文件"} {
		if !hasTextPart(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	wantParts(t, tt, "路由组", "AI 服务", "Bowel 自带 · 19 个服务", "已有", "香港银行", "服务")
	shot(t, tt, "pack-gallery")
	size := tt.Image().Bounds()
	err := tt.Click("导入「Notion」")
	for i := 0; err != nil && i < 100; i++ { // the services are below the groups, however many there are
		tt.Scroll(ui.Point{X: float32(size.Dx()) / 2, Y: float32(size.Dy()) * .4}, 0, 100)
		tt.Frame()
		err = tt.Click("导入「Notion」")
	}
	if err != nil {
		t.Fatal(err)
	}
	if e := <-asked; e.ID != "notion" {
		t.Errorf("asked for %s", e.ID)
	}
	tt.Advance(time.Second)
	for _, want := range []string{"导入服务包「Notion」", "来自 Bowel 服务包库，已核对签名。", "版本 1.0.0。"} {
		if !hasTextPart(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	shot(t, tt, "pack-gallery-confirm")
}

// A gallery that can't be read says why and offers 重试; the link still works.
func TestPackGalleryUnreadable(t *testing.T) {
	u, _ := packUI(t, uiPack)
	calls := 0
	u.pack.index = func(context.Context, bool) (*pack.Index, error) {
		calls++
		return nil, pack.ErrSignature
	}
	u.openPackImport("dev")
	tt := dialogParts(u.packDialog)
	tt.Advance(time.Second)
	if !hasTextPart(tt, "读不到服务包库") || !hasTextPart(tt, "粘贴服务包或分组包的 https 链接") {
		t.Fatalf("%q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("index asked %d times", calls)
	}
}
