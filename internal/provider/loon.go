package provider

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/oboo/moho/internal/i18n"
)

// Loon's links (https://nsloon.app/docs/Scheme/), read where a subscription
// or a rule set is pasted or scanned; Bowel registers neither loon:// nor
// the web address that stands for it. Two of them name something Bowel has:
// loon://import?nodelist=<subscription> and loon://import?rules=<rule set>.
// The rest change Loon itself, and only get an answer that says what they
// are.

// loonLink is what a Loon link names: a subscription, or with rules a rule
// set.
type loonLink struct {
	url   string
	rules bool
}

// loonWeb are the hosts whose /openloon/… stands for loon://….
var loonWeb = []string{"www.nsloon.com", "nsloon.com"}

// loonWebLink is what follows loon:// in the link u stands for; false for
// any other address.
func loonWebLink(u *url.URL) (action string, ok bool) {
	const at = "/openloon"
	path := strings.ToLower(u.EscapedPath())
	if !slices.Contains(loonWeb, strings.ToLower(u.Hostname())) || path != at && !strings.HasPrefix(path, at+"/") {
		return "", false
	}
	return strings.Trim(path[len(at):], "/"), true
}

// readLoon reads one of Loon's links; ok is false for anything else, and
// err says why one can't be used.
func readLoon(t string) (l loonLink, ok bool, err error) {
	t = strings.TrimSpace(t)
	scheme, rest, found := strings.Cut(t, ":")
	if !found || strings.ContainsAny(t, "\r\n") {
		return l, false, nil
	}
	switch strings.ToLower(scheme) {
	case "loon":
		rest = strings.TrimLeft(rest, "/")
	case "https", "http":
		u, err := url.Parse(t)
		if err != nil {
			return l, false, nil
		}
		action, web := loonWebLink(u)
		if !web {
			return l, false, nil
		}
		rest = action + "?" + u.RawQuery
	default:
		return l, false, nil
	}
	rest, _, _ = strings.Cut(rest, "#")
	action, query, _ := strings.Cut(rest, "?")
	action, _, _ = strings.Cut(strings.ToLower(strings.Trim(action, "/")), "=") // flowmodel=direct
	if action != "import" {
		return l, true, loonRefused(loonActions()[action])
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return l, true, errors.New(i18n.T("这个 Loon 链接写错了", "This Loon link is malformed"))
	}
	imports := loonImports()
	var kinds []string
	for k, v := range q {
		k = strings.ToLower(k)
		if _, known := imports[k]; known || k == "nodelist" || k == "rules" {
			for range v {
				kinds = append(kinds, k)
			}
		}
	}
	switch {
	case len(kinds) == 0:
		return l, true, loonRefused("")
	case len(kinds) > 1:
		return l, true, errors.New(i18n.T("这个 Loon 链接里不止一样东西，Bowel 只接收单独的订阅链接或规则链接", "This Loon link holds more than one thing. Bowel takes only a subscription link or a rule link on its own"))
	case imports[kinds[0]] != "":
		return l, true, loonRefused(imports[kinds[0]])
	}
	l.rules = kinds[0] == "rules"
	w := wordsFor(LinkProvider)
	if l.rules {
		w = ruleWords()
	}
	for k, v := range q {
		if strings.EqualFold(k, kinds[0]) {
			l.url = strings.TrimSpace(v[0])
		}
	}
	if _, err := linkedAddress(l.url, w, true); err != nil {
		return loonLink{}, true, err
	}
	return l, true, nil
}

func loonRefused(what string) error {
	if what == "" {
		return errors.New(i18n.T("Bowel 不支持这个 Loon 链接，只接收 Loon 的订阅链接和规则链接", "Bowel doesn't support this Loon link. It takes only Loon's subscription and rule links"))
	}
	return fmt.Errorf(i18n.T("这是 Loon 的链接，用来%s，Bowel 不支持", "This is a Loon link to %s, which Bowel doesn't support"), what)
}

// loonImports is what loon://import takes that Bowel has no use for.
func loonImports() map[string]string {
	return map[string]string{
		"sub":     i18n.T("导入整份配置", "import a whole configuration"),
		"plugin":  i18n.T("导入插件", "import a plugin"),
		"iconset": i18n.T("导入图标集", "import an icon set"),
		"geoip":   i18n.T("导入 GeoIP 数据库", "import a GeoIP database"),
		"parser":  i18n.T("导入解析器", "import a parser"),
	}
}

// loonActions is what Loon's other links do to Loon.
func loonActions() map[string]string {
	return map[string]string{
		"on":         i18n.T("打开 Loon 的 VPN", "turn Loon's VPN on"),
		"off":        i18n.T("关闭 Loon 的 VPN", "turn Loon's VPN off"),
		"flowmodel":  i18n.T("切换 Loon 的模式", "switch Loon's mode"),
		"proxymode":  i18n.T("切换 Loon 的接管方式", "change how Loon takes traffic"),
		"editconfig": i18n.T("编辑 Loon 的配置", "edit Loon's configuration"),
		"update":     i18n.T("更新 Loon 的订阅", "update Loon's subscriptions"),
	}
}

// LoonRules is the rule set a Loon link names; false for any other text.
func LoonRules(text string) (string, bool) {
	l, ok, err := readLoon(text)
	return l.url, ok && err == nil && l.rules
}

// RuleSetSource is what text, pasted where a rule set's source goes, names:
// the address inside Loon's rule link, or text itself. Another of Loon's
// links is an error that says what it is.
func RuleSetSource(text string) (string, error) {
	text = strings.TrimSpace(text)
	l, ok, err := readLoon(text)
	switch {
	case !ok:
		return text, nil
	case err != nil:
		return "", err
	case !l.rules:
		return "", errors.New(i18n.T("这是 Loon 的订阅链接，不是规则集。请到「提供商」里添加", "This is Loon's subscription link, not a rule set. Add it in Providers"))
	}
	return l.url, nil
}

// errLoonRules answers Loon's rule link where a subscription is asked for.
func errLoonRules() error {
	return errors.New(i18n.T("这是 Loon 的规则链接，不是订阅。请在路由组里「导入规则集」", "This is Loon's rule link, not a subscription. Use Import rule set in a route group"))
}

// loonNode is a node as Loon's own lists write it:
// name = vmess,host,port,…
var loonNode = regexp.MustCompile(`(?im)^[^=\r\n#;]+=\s*(shadowsocks|shadowsocksr|vmess|vless|trojan|hysteria2|wireguard|anytls|socks5|https?)\s*,\s*[^,\s]+\s*,\s*\d+\s*(,|$)`)
