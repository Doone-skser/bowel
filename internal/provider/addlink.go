package provider

import (
	"errors"
	"net/url"
	"strings"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
)

// LinkScheme is the scheme of Bowel's own links, which the apps register
// with the system: bowel://add-provider?url=<subscription link> and
// bowel://add-pack?url=<service pack link>.
const LinkScheme = "bowel"

// LinkKind is what a bowel:// link adds.
type LinkKind int

const (
	// LinkProvider is bowel://add-provider: a subscription.
	LinkProvider LinkKind = iota
	// LinkPack is bowel://add-pack: a service pack.
	LinkPack
)

// AddLink is what a bowel://add-provider or bowel://add-pack link asks
// for: to add the subscription or import the service pack at URL, which
// Host names for the confirmation.
type AddLink struct {
	Kind LinkKind
	URL  string
	Host string
}

// linkWords are the errors that name what the link's url is.
type linkWords struct {
	malformed, missing, https, user string
}

func wordsFor(k LinkKind) linkWords {
	if k == LinkPack {
		return linkWords{
			malformed: i18n.T("链接里的服务包地址写错了", "The service pack address in the link is malformed"),
			missing:   i18n.T("链接里没有服务包地址", "The link has no service pack address"),
			https:     i18n.T("只接受 https 开头的服务包地址", "Only service pack addresses starting with https are taken"),
			user:      i18n.T("服务包地址里不能带用户名或密码", "The service pack address can't carry a user name or password"),
		}
	}
	return linkWords{
		malformed: i18n.T("链接里的订阅地址写错了", "The subscription address in the link is malformed"),
		missing:   i18n.T("链接里没有订阅地址", "The link has no subscription address"),
		https:     i18n.T("只接受 https 开头的订阅地址", "Only subscription addresses starting with https are taken"),
		user:      i18n.T("订阅地址里不能带用户名或密码", "The subscription address can't carry a user name or password"),
	}
}

// ParseAddLink reads a bowel:// link. Any web page can open one, so it
// only says what the link asks for; the add itself waits for the user to
// confirm it. Only add-provider and add-pack with an https address are
// taken. A pack's GitHub or gist page is made the file's raw link, and Host
// is the host of the address that will be fetched.
func ParseAddLink(raw string) (AddLink, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, LinkScheme) {
		return AddLink{}, errors.New(i18n.T("这不是 Bowel 的链接", "This isn't a Bowel link"))
	}
	// bowel://add-provider?… has the action as its host; bowel:add-provider?…
	// as its opaque part.
	action := u.Host
	if action == "" {
		action = strings.TrimPrefix(u.Opaque, "//")
	}
	if action == "" {
		action = strings.Trim(u.Path, "/")
	}
	var kind LinkKind
	switch strings.ToLower(strings.TrimSuffix(action, "/")) {
	case "add-provider":
		kind = LinkProvider
	case "add-pack":
		kind = LinkPack
	default:
		return AddLink{}, errors.New(i18n.T("这个版本的 Bowel 不认得这个链接", "This version of Bowel doesn't know this link"))
	}
	w := wordsFor(kind)
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return AddLink{}, errors.New(w.malformed)
	}
	src := strings.TrimSpace(q.Get("url"))
	if src == "" {
		return AddLink{}, errors.New(w.missing)
	}
	s, err := url.Parse(src)
	if err != nil || s.Host == "" || s.Hostname() == "" {
		return AddLink{}, errors.New(w.malformed)
	}
	if !strings.EqualFold(s.Scheme, "https") {
		return AddLink{}, errors.New(w.https)
	}
	// https://bank.example@evil.example/ reads as the first and goes to the
	// second: the host the confirmation names has to be the one fetched.
	if s.User != nil {
		return AddLink{}, errors.New(w.user)
	}
	if strings.ContainsAny(src, " \t\r\n") {
		return AddLink{}, errors.New(w.malformed)
	}
	if kind == LinkPack {
		// github.com/…/blob/… is a page; the pack is its raw file, on
		// another host, which is the one the confirmation names.
		r, changed, err := pack.RawLink(src)
		if err != nil {
			return AddLink{}, errors.New(i18n.T("这是 gist 页面里一个文件的链接，请改用这个文件的 Raw 链接", "This links to one file on a gist's page: use that file's Raw link instead"))
		}
		if changed {
			if s, err = url.Parse(r); err != nil || !strings.EqualFold(s.Scheme, "https") || s.User != nil || s.Hostname() == "" {
				return AddLink{}, errors.New(w.malformed)
			}
			src = r
		}
	}
	return AddLink{Kind: kind, URL: src, Host: strings.ToLower(s.Hostname())}, nil
}
