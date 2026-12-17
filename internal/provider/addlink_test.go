package provider

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseAddLink(t *testing.T) {
	sub := "https://Sub.Example.com/api/v1/client/subscribe?token=x&flag=meta"
	q := url.QueryEscape(sub)
	for _, in := range []string{
		"bowel://add-provider?url=" + q,
		"BOWEL://Add-Provider?url=" + q,
		"bowel://add-provider/?url=" + q,
		"bowel:add-provider?url=" + q,
		"bowel://add-provider?name=x&url=" + q,
		"  bowel://add-provider?url=" + q + "\n",
	} {
		got, err := ParseAddLink(in)
		if err != nil {
			t.Errorf("ParseAddLink(%q): %v", in, err)
			continue
		}
		if got.URL != sub || got.Host != "sub.example.com" {
			t.Errorf("ParseAddLink(%q) = %+v; want %s from sub.example.com", in, got, sub)
		}
	}
	// Unencoded, the subscription's own & starts the link's next parameter:
	// what is left is still the subscription's address, only shorter.
	if got, err := ParseAddLink("bowel://add-provider?url=https://a.example/s?token=x&flag=meta"); err != nil || got.URL != "https://a.example/s?token=x" {
		t.Errorf("unencoded url = %+v, %v", got, err)
	}
	if got, err := ParseAddLink("bowel://add-provider?url=https://a.example:8443/s"); err != nil || got.Host != "a.example" {
		t.Errorf("a port = %+v, %v; want the host without it", got, err)
	}
	for _, in := range []string{
		"",
		"https://sub.example.com/s",
		"clash://install-config?url=" + q,
		"bowel://",
		"bowel://add-provider",
		"bowel://add-provider?url=",
		"bowel://remove-provider?url=" + q,
		"bowel://add-provider?url=http%3A%2F%2Fsub.example.com%2Fs",
		"bowel://add-provider?url=ftp%3A%2F%2Fsub.example.com%2Fs",
		"bowel://add-provider?url=javascript%3Aalert(1)",
		"bowel://add-provider?url=file%3A%2F%2F%2Fetc%2Fpasswd",
		"bowel://add-provider?url=https%3A%2F%2F",
		"bowel://add-provider?url=https%3A%2F%2F%3A443%2Fs",
		"bowel://add-provider?url=sub.example.com%2Fs",
		"bowel://add-provider?url=https%3A%2F%2Fbank.example%40evil.example%2Fs",
		"bowel://add-provider?url=https%3A%2F%2Fa.example%2Fs%0Ab",
		"bowel://add-provider?url=https%3A%2F%2Fa.example%2Fs%20b",
		"bowel://add-provider?url=%zz",
		"bowel://add-provider?url=https%3A%2F%2Fa.example%2F%;x",
	} {
		if got, err := ParseAddLink(in); err == nil {
			t.Errorf("ParseAddLink(%q) = %+v; should be refused", in, got)
		}
	}
}

func TestParseAddPackLink(t *testing.T) {
	for _, c := range []struct{ in, url, host string }{
		{"bowel://add-pack?url=" + url.QueryEscape("https://packs.example.com/ai/claude.yaml"), "https://packs.example.com/ai/claude.yaml", "packs.example.com"},
		{"BOWEL:Add-Pack?url=" + url.QueryEscape("https://Packs.Example.com/p.yaml"), "https://Packs.Example.com/p.yaml", "packs.example.com"},
		// A GitHub page is made the raw file, and the host shown is raw's.
		{"bowel://add-pack?url=" + url.QueryEscape("https://github.com/someone/packs/blob/main/ai/claude.yaml"), "https://raw.githubusercontent.com/someone/packs/main/ai/claude.yaml", "raw.githubusercontent.com"},
		{"bowel://add-pack?url=" + url.QueryEscape("https://gist.github.com/someone/0123abcd"), "https://gist.githubusercontent.com/someone/0123abcd/raw", "gist.githubusercontent.com"},
		{"bowel://add-pack?url=" + url.QueryEscape("https://raw.githubusercontent.com/someone/packs/main/p.yaml"), "https://raw.githubusercontent.com/someone/packs/main/p.yaml", "raw.githubusercontent.com"},
	} {
		got, err := ParseAddLink(c.in)
		if err != nil {
			t.Errorf("ParseAddLink(%q): %v", c.in, err)
			continue
		}
		if got.Kind != LinkPack || got.URL != c.url || got.Host != c.host {
			t.Errorf("ParseAddLink(%q) = %+v; want a pack %s from %s", c.in, got, c.url, c.host)
		}
	}
	if got, err := ParseAddLink("bowel://add-provider?url=" + url.QueryEscape("https://github.com/someone/subs/blob/main/s.yaml")); err != nil || got.Kind != LinkProvider || got.Host != "github.com" {
		t.Errorf("a provider link is rewritten: %+v, %v", got, err)
	}
	for _, in := range []string{
		"bowel://add-pack",
		"bowel://add-pack?url=",
		"bowel://add-pack?url=http%3A%2F%2Fpacks.example.com%2Fp.yaml",
		"bowel://add-pack?url=https%3A%2F%2Fbank.example%40evil.example%2Fp.yaml",
		"bowel://add-pack?url=https%3A%2F%2Fgithub.com%40evil.example%2Fa%2Fb%2Fblob%2Fmain%2Fp.yaml",
		"bowel://add-pack?url=https%3A%2F%2F",
		"bowel://add-pack?url=%zz",
		"bowel://add-pack?url=https%3A%2F%2Fa.example%2Fp%20b",
		"bowel://add-pack?url=" + url.QueryEscape("https://gist.github.com/someone/0123abcd#file-rules-yaml"),
	} {
		if got, err := ParseAddLink(in); err == nil {
			t.Errorf("ParseAddLink(%q) = %+v; should be refused", in, got)
		}
	}
	// A pack link's errors name a service pack, not a subscription.
	for in, want := range map[string]string{
		"bowel://add-pack?url=http%3A%2F%2Fpacks.example.com%2Fp.yaml":          "服务包",
		"bowel://add-pack?url=https%3A%2F%2Fu%3Ap%40packs.example.com%2Fp.yaml": "服务包",
		"bowel://add-pack?url=":                                            "服务包",
		"bowel://add-pack?url=%zz":                                         "服务包",
		"bowel://add-provider?url=http%3A%2F%2Fsub.example.com%2Fs":        "订阅",
		"bowel://remove-pack?url=https%3A%2F%2Fpacks.example.com%2Fp.yaml": "不认得",
	} {
		_, err := ParseAddLink(in)
		if err == nil || !strings.Contains(err.Error(), want) || want == "服务包" && strings.Contains(err.Error(), "订阅") {
			t.Errorf("ParseAddLink(%q) error = %v; want it to say %s", in, err, want)
		}
	}
}
