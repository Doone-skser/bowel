package core

import (
	"strings"

	"github.com/oboo/moho/internal/routes"
)

// Why a connection was refused (Refusal.Why).
const (
	WhyRule   = "rule"   // a rule of 拦截's
	WhyQUIC   = "quic"   // its group refuses QUIC (拦下 QUIC)
	WhyUDP    = "udp"    // the exit lock: the node carries no UDP
	WhyOff    = "off"    // the exit lock: takeover is off
	WhyNode   = "node"   // its group has no node to go by
	WhySTUN   = "stun"   // 禁用 STUN
	WhyDevice = "device" // the gateway's device is blocked
)

// Refusal is what a line of the rules that refuses is there for.
type Refusal struct {
	Route string // the route group whose traffic it refuses; "" for none
	Why   string
}

// Refusals are a config's refusing lines, by what the core's log calls them
// (Find). The core names the rule alone, and a rule's text says neither
// whose it is nor, where two switches write the same line, which of them it
// is from: only what wrote it knows.
type Refusals map[string]Refusal

// add notes what line, a rule with its target, is there for. Of two the
// same the first holds, as it does in the core.
func (r Refusals) add(line string, why Refusal) {
	line = strings.TrimSuffix(line, ",no-resolve")
	line, ok := strings.CutSuffix(line, ",REJECT")
	if !ok || r == nil {
		return
	}
	key := strings.ToLower(asLogged(line))
	if _, taken := r[key]; !taken {
		r[key] = why
	}
}

// Find is what the line is there for that the core's log gives as rule and
// payload ("DomainSuffix", "openai.com").
func (r Refusals) Find(rule, payload string) (Refusal, bool) {
	why, ok := r[strings.ToLower(rule+","+payload)]
	return why, ok
}

// asLogged is a rule of the config, without its target, in the form the
// core writes it in its log, but for case: "DOMAIN-SUFFIX,x.example" is
// "DOMAINSUFFIX,x.example", and the parts of a logic rule are joined by the
// core's own signs (its rules/logic: "((Network,udp) && (DstPort,443))").
func asLogged(rule string) string {
	kind, value, _ := strings.Cut(rule, ",")
	switch kind {
	case "AND", "OR", "NOT":
		var parts []string
		for _, sub := range subRules(value) {
			parts = append(parts, "("+asLogged(sub)+")")
		}
		switch kind {
		case "NOT":
			return "NOT,(!" + strings.Join(parts, "") + ")"
		case "OR":
			return "OR,(" + strings.Join(parts, " || ") + ")"
		}
		return "AND,(" + strings.Join(parts, " && ") + ")"
	case "IP-CIDR6":
		kind = "IP-CIDR"
	}
	return strings.ReplaceAll(kind, "-", "") + "," + strings.TrimSuffix(value, ",no-resolve")
}

// subRules are the rules in a logic rule's value: "((a),(b))" has a and b.
func subRules(value string) []string {
	value = strings.TrimSuffix(strings.TrimPrefix(value, "("), ")")
	var out []string
	depth, start := 0, 0
	for i, c := range value {
		switch c {
		case '(':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case ')':
			depth--
			if depth == 0 {
				out = append(out, value[start:i])
			}
		}
	}
	return out
}

// OwnRule is the group's own rule in a line that refuses part of what the
// rule takes (WhyQUIC, WhyUDP), as the log has the line: the last part of
// the logic rule. The default route's has none, as MATCH has no rule.
func OwnRule(why, rule, payload string) (string, string) {
	if why != WhyQUIC && why != WhyUDP || !strings.EqualFold(rule, "AND") {
		return rule, payload
	}
	parts := subRules(payload)
	if len(parts) == 0 {
		return rule, payload
	}
	if why == WhyQUIC && len(parts) == 2 {
		return "Match", ""
	}
	rule, payload, _ = strings.Cut(parts[len(parts)-1], ",")
	return rule, payload
}

// refusedWhy is why route id's rule is refused where it is sent to REJECT.
func refusedWhy(all []routes.Route, id string, guard bool) Refusal {
	switch {
	case id == routes.Reject || !isLocked(all, id):
		return Refusal{id, WhyRule}
	case guard:
		return Refusal{id, WhyOff}
	}
	return Refusal{id, WhyNode}
}
