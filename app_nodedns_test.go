package main

import "testing"

// TestFailureKind: a failed test is "dns" when its node's server name did
// not resolve and "tcp" when it did; a pass, a refusal, an untested node
// and a cause not yet looked up say nothing.
func TestFailureKind(t *testing.T) {
	failed := NodeTest{Tested: true}
	for _, c := range []struct {
		name  string
		t     NodeTest
		check nameCheck
		known bool
		want  string
	}{
		{"not resolved", failed, nameCheck{resolves: false}, true, failDNS},
		{"resolved", failed, nameCheck{resolves: true}, true, failTCP},
		{"not looked up", failed, nameCheck{}, false, ""},
		{"passed", NodeTest{Tested: true, Delay: 80}, nameCheck{}, true, ""},
		{"refused", NodeTest{Tested: true, Refused: true}, nameCheck{}, true, ""},
		{"untested", NodeTest{}, nameCheck{}, true, ""},
	} {
		if got := failureKind(c.t, c.check, c.known); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestNamesUnresolved: a provider is pointed at its own DNS when at least
// 80% of its failed nodes, and two or more, failed on their names.
func TestNamesUnresolved(t *testing.T) {
	node := func(p string, delay int, tested bool, why string) NodeView {
		return NodeView{Provider: p, Delay: delay, Tested: tested, Error: why}
	}
	nodes := []NodeView{
		// a: 4 of 5 failures are names, and passes and untested don't count.
		node("a", 0, true, failDNS), node("a", 0, true, failDNS), node("a", 0, true, failDNS), node("a", 0, true, failDNS),
		node("a", 0, true, failTCP), node("a", 90, true, ""), node("a", 0, false, ""),
		// b: 3 of 4 is under 80%.
		node("b", 0, true, failDNS), node("b", 0, true, failDNS), node("b", 0, true, failDNS), node("b", 0, true, ""),
		// c: one node alone is no pattern.
		node("c", 0, true, failDNS), node("c", 50, true, ""),
		// d: refusals are the site's doing, not the node's.
		node("d", 0, true, failDNS), node("d", 0, true, failDNS), {Provider: "d", Tested: true, Refused: true},
		// e: the config's own subscriptions' nodes can't say why they failed.
		node("e", 0, true, failDNS), node("e", 0, true, failDNS), {Provider: "e", Tested: true, FromConfig: true},
	}
	for p, want := range map[string]bool{"a": true, "b": false, "c": false, "d": true, "e": true, "none": false} {
		if got := namesUnresolved(nodes, p); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}

// TestHostsPattern: the names an entry of the core's hosts stands for.
func TestHostsPattern(t *testing.T) {
	for _, c := range []struct {
		pattern, host string
		want          bool
	}{
		{"a.example", "A.example", true},
		{"a.example", "b.a.example", false},
		{"+.example", "example", true},
		{"+.example", "b.a.example", true},
		{"+.example", "anexample", false},
		{".example", "example", false},
		{".example", "b.a.example", true},
		{"*.example", "a.example", true},
		{"*.example", "b.a.example", false},
	} {
		if got := hostsPattern(c.pattern, c.host); got != c.want {
			t.Errorf("%s for %s: %v, want %v", c.pattern, c.host, got, c.want)
		}
	}
}
