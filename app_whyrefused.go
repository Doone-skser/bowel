package main

import (
	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/monitor"
	"github.com/oboo/moho/internal/routes"
)

// whyRefused says whose a refused connection was, and why it was refused
// (core.Why…), by the config the core was last given: monitor.Monitor.Why.
// An imported config's refusals are its own rules' and groups'.
func (a *App) whyRefused(group, rule, payload string) (route, why string) {
	refused := a.refusals.Load()
	if group != monitor.Reject { // a group whose way out is REJECT
		route = a.routeOfGroup(group, rule)
		if refused == nil || route == "" {
			return route, core.WhyRule
		}
		return route, core.WhyNode
	}
	if refused != nil {
		if r, ok := refused.Find(rule, payload); ok {
			return r.Route, r.Why
		}
	}
	return routes.Reject, core.WhyRule
}

// whyWord is why a connection was refused, in a few words for a row; ""
// where 拦截 says it all.
func whyWord(why string) string {
	switch why {
	case core.WhyQUIC:
		return i18n.T("拦下 QUIC", "Block QUIC")
	case core.WhyUDP:
		return i18n.T("节点不支持 UDP", "Node has no UDP")
	case core.WhyOff:
		return i18n.T("接管已关闭", "Takeover is off")
	case core.WhyNode:
		return i18n.T("没有可用节点", "No usable node")
	case core.WhySTUN:
		return i18n.T("禁用 STUN", "Block STUN")
	case core.WhyDevice:
		return i18n.T("设备已拦截", "Device blocked")
	}
	return ""
}

// whySay is the same in a sentence, for a connection's detail.
func whySay(why string) string {
	switch why {
	case core.WhyQUIC:
		return i18n.T("这个路由组打开了「拦下 QUIC」，应用会改用 TCP 走节点", "This route group has Block QUIC on; apps switch to TCP through the node")
	case core.WhyUDP:
		return i18n.T("出口已锁定，当前节点不支持 UDP，所以没有改走别处", "The exit is locked and the current node carries no UDP, so it wasn't sent another way")
	case core.WhyOff:
		return i18n.T("出口已锁定，接管关闭时不会改走直连", "The exit is locked: with takeover off it isn't sent direct")
	case core.WhyNode:
		return i18n.T("这个路由组没有可用节点，也不会改走直连", "This route group has no usable node, and isn't sent direct")
	case core.WhySTUN:
		return i18n.T("设置里打开了「禁用 STUN」", "Block STUN is on in Settings")
	case core.WhyDevice:
		return i18n.T("这台设备设成了拦截", "This device is set to be blocked")
	}
	return i18n.T("命中了一条拦截规则", "A blocking rule matched")
}
