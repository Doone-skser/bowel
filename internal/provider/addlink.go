package provider

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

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
	// Name is what a clash:// link calls the subscription, "" for none. It
	// is the page's word: shown before it is used.
	Name string
	// Plain says the address is http, which only a clash:// link may have:
	// neither it nor what it answers is encrypted.
	Plain bool
}

// linkWords are the errors that name what the link's url is.
type linkWords struct {
	malformed, missing, https, web, user string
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
		web:       i18n.T("只接受 http 或 https 开头的订阅地址", "Only subscription addresses starting with http or https are taken"),
		user:      i18n.T("订阅地址里不能带用户名或密码", "The subscription address can't carry a user name or password"),
	}
}

// ruleWords are linkWords for a rule set.
func ruleWords() linkWords {
	return linkWords{
		malformed: i18n.T("链接里的规则集地址写错了", "The rule set address in the link is malformed"),
		missing:   i18n.T("链接里没有规则集地址", "The link has no rule set address"),
		web:       i18n.T("只接受 http 或 https 开头的规则集地址", "Only rule set addresses starting with http or https are taken"),
		user:      i18n.T("规则集地址里不能带用户名或密码", "The rule set address can't carry a user name or password"),
	}
}

// linkAction is what a link asks for, in lower case. bowel://add-provider?…
// has it as its host; bowel:add-provider?… as its opaque part.
func linkAction(u *url.URL) string {
	action := u.Host
	if action == "" {
		action = strings.TrimPrefix(u.Opaque, "//")
	}
	if action == "" {
		action = strings.Trim(u.Path, "/")
	}
	return strings.ToLower(strings.TrimSuffix(action, "/"))
}

// linkQuery is the address in a link's url parameter, and its parameters.
func linkQuery(u *url.URL, w linkWords) (string, url.Values, error) {
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", nil, errors.New(w.malformed)
	}
	return strings.TrimSpace(q.Get("url")), q, nil
}

// linkedAddress checks the address src a link brought: https, or http where
// plain says so, with a host and nothing that hides it.
func linkedAddress(src string, w linkWords, plain bool) (*url.URL, error) {
	if src == "" {
		return nil, errors.New(w.missing)
	}
	s, err := url.Parse(src)
	if err != nil || s.Host == "" || s.Hostname() == "" {
		return nil, errors.New(w.malformed)
	}
	if !strings.EqualFold(s.Scheme, "https") && !(plain && strings.EqualFold(s.Scheme, "http")) {
		if plain {
			return nil, errors.New(w.web)
		}
		return nil, errors.New(w.https)
	}
	// https://bank.example@evil.example/ reads as the first and goes to the
	// second: the host the confirmation names has to be the one fetched.
	if s.User != nil {
		return nil, errors.New(w.user)
	}
	// Loon's web address for its own links is another address in disguise,
	// which Add would fetch in its place (Unwrap).
	if _, web := loonWebLink(s); web || strings.ContainsAny(src, " \t\r\n") {
		return nil, errors.New(w.malformed)
	}
	return s, nil
}

// ClashScheme is the scheme of the one-click import links on subscription
// sites. It is Clash clients' in common: Bowel registers it only when the
// user asks (the app's clashLinks).
const ClashScheme = "clash"

// IsClashLink says whether raw is a clash: link, whatever it asks for.
func IsClashLink(raw string) bool {
	s, _, ok := strings.Cut(strings.TrimSpace(raw), ":")
	return ok && strings.EqualFold(s, ClashScheme)
}

// ParseClashLink reads a clash://install-config link opened from outside,
// as ParseAddLink does a bowel:// one and as strictly, but for http: many
// sites have no other address. Nothing else clash:// can say is taken.
func ParseClashLink(raw string) (AddLink, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, ClashScheme) || linkAction(u) != "install-config" {
		return AddLink{}, errors.New(i18n.T("Bowel 只接收 clash://install-config 链接，这一条不是", "Bowel takes only clash://install-config links, and this isn't one"))
	}
	w := wordsFor(LinkProvider)
	src, q, err := linkQuery(u, w)
	if err != nil {
		return AddLink{}, err
	}
	s, err := linkedAddress(src, w, true)
	if err != nil {
		return AddLink{}, err
	}
	return AddLink{URL: src, Host: strings.ToLower(s.Hostname()), Name: linkedName(q.Get("name")), Plain: strings.EqualFold(s.Scheme, "http")}, nil
}

// linkedName is a name from a link, fit to show: on one line, without the
// characters that turn or hide the text around them, and not too long.
func linkedName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == utf8.RuneError || !unicode.IsPrint(r) && r != '\u200d': // U+200D joins emoji
			return -1
		}
		return r
	}, s)
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 60 {
		r = append(r[:60], '…')
	}
	return strings.Trim(string(r), "\u200d ")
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
	var kind LinkKind
	switch linkAction(u) {
	case "add-provider":
		kind = LinkProvider
	case "add-pack":
		kind = LinkPack
	default:
		return AddLink{}, errors.New(i18n.T("这个版本的 Bowel 不认得这个链接", "This version of Bowel doesn't know this link"))
	}
	w := wordsFor(kind)
	src, _, err := linkQuery(u, w)
	if err != nil {
		return AddLink{}, err
	}
	s, err := linkedAddress(src, w, false)
	if err != nil {
		return AddLink{}, err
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
