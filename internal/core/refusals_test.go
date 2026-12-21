package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/routes"
)

// The real core names every line that refuses as Refusals has it: each kind
// of rule a group holds, by QUIC, by the lock's hold, and the rest.
func TestRefusalsAsTheCoreNamesThem(t *testing.T) {
	bin, geo := bundledMihomo(t)
	users := append(quicUsers(),
		routes.UserRule{Kind: routes.KindSuffix, Value: "Ads.example", Route: routes.Reject},
		routes.UserRule{Kind: routes.KindPort, Value: "udp:5000", Route: routes.Reject},
		routes.UserRule{Kind: routes.KindSuffix, Value: "wiki.example", Route: routes.Default})
	for _, guard := range []bool{false, true} {
		t.Run(fmt.Sprintf("guard=%v", guard), func(t *testing.T) {
			t.Parallel()
			dir := coreDir(t, geo)
			p := quicPlan("ai", "media", routes.Default)
			p.SetLocked("ai", true)
			id := p.AddRuleSet(users, "ai", "list", "https://x.example/a.yaml")
			if err := os.WriteFile(filepath.Join(dir, "set.yaml"), []byte("payload:\n  - DOMAIN-SUFFIX,set.bowel-test.dev\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			in := devInput("rule", devnet.Overlay{})
			in.Routes, in.UserRules, in.Guard, in.Refused = routes.Build(p, users), users, guard, Refusals{}
			in.RuleSets = []RuleSetRef{{ID: id, Path: "set.yaml", Behavior: "classical"}}
			if !guard {
				in.Devices = []DeviceRoute{{IP: "192.168.1.50", Route: "media"}, {IP: "192.168.1.60", Route: "ai"}, {IP: "192.168.1.70", Route: routes.Reject}}
			}
			api, err := FreePort()
			if err != nil {
				t.Fatal(err)
			}
			in.Finish = func(cfg map[string]any) error {
				cfg["external-controller"] = fmt.Sprintf("127.0.0.1:%d", api)
				// The STUN lines, without a TUN to open.
				var stun []string
				tun := in
				tun.Tun, tun.BlockSTUN = true, true
				for _, line := range stunLines(tun, tun.Options) {
					stun = append(stun, line)
					in.Refused.add(line, Refusal{"", WhySTUN})
				}
				cfg["rules"] = append(stun, cfg["rules"].([]string)...)
				return nil
			}
			_, log := runCore(t, bin, dir, in)
			var got struct {
				Rules []struct{ Type, Payload, Proxy string }
			}
			cl := &http.Client{Timeout: 5 * time.Second}
			for range 30 {
				if res, err := cl.Get(fmt.Sprintf("http://127.0.0.1:%d/rules", api)); err == nil {
					err = json.NewDecoder(res.Body).Decode(&got)
					res.Body.Close()
					if err == nil && len(got.Rules) > 0 {
						break
					}
				}
				time.Sleep(100 * time.Millisecond)
			}
			seen := map[string]int{}
			for _, r := range got.Rules {
				if r.Proxy != "REJECT" {
					continue
				}
				why, ok := in.Refused.Find(r.Type, r.Payload)
				if !ok {
					t.Errorf("no reason for %s(%s)", r.Type, r.Payload)
				}
				seen[why.Why]++
				if why.Why == WhyQUIC || why.Why == WhyUDP {
					if rule, payload := OwnRule(why.Why, r.Type, r.Payload); rule == "AND" || rule == "Network" || rule != "Match" && payload == "" {
						t.Errorf("%s(%s) is the group's own %s(%s)", r.Type, r.Payload, rule, payload)
					}
				}
			}
			want := []string{WhyRule, WhyQUIC, WhySTUN}
			if guard {
				want = []string{WhyOff, WhySTUN} // 拦截 goes direct with the rest
			} else {
				want = append(want, WhyUDP, WhyDevice)
			}
			for _, w := range want {
				if seen[w] == 0 {
					t.Errorf("no line refused for %q: %v\n%s", w, seen, log.String())
				}
			}
		})
	}
}

// Two switches can write the same line: the first in the list, which is the
// one the core takes, says why.
func TestRefusalsFirstHolds(t *testing.T) {
	users := []routes.UserRule{{Kind: routes.KindPort, Value: "udp:443", Route: routes.Reject}}
	in := Input{Routes: routes.Build(quicPlan(routes.Default), users), UserRules: users, Mode: "rule", Refused: Refusals{}}
	lockConfig(t, in)
	if got, ok := in.Refused.Find("AND", "((Network,udp) && (DstPort,443))"); !ok || got != (Refusal{routes.Reject, WhyRule}) {
		t.Errorf("a rule of 拦截's for UDP 443: %+v %v", got, ok)
	}
	in.UserRules, in.Refused = nil, Refusals{}
	in.Routes = routes.Build(quicPlan(routes.Default), nil)
	lockConfig(t, in)
	if got, ok := in.Refused.Find("AND", "((Network,udp) && (DstPort,443))"); !ok || got != (Refusal{routes.Default, WhyQUIC}) {
		t.Errorf("the default route's QUIC: %+v %v", got, ok)
	}
	if rule, payload := OwnRule(WhyQUIC, "AND", "((Network,udp) && (DstPort,443))"); rule != "Match" || payload != "" {
		t.Errorf("its own rule: %s(%s)", rule, payload)
	}
}
