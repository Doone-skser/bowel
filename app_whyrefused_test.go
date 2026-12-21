package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/core"
)

// TestActivityRefusedWhy: a connection its group refused shows the group and
// why, in the list, its detail and the log; on a phone, in its row and sheet.
func TestActivityRefusedWhy(t *testing.T) {
	now := time.Now()
	conn := Conn{ID: "blocked-1", App: "Arc", Host: "chatgpt.com", Port: 443, Network: "udp", Rule: "DomainSuffix", Payload: "chatgpt.com",
		Route: "ai", Chain: []string{"AI 服务"}, Start: now, End: now, Status: "blocked", Why: core.WhyQUIC}
	line := LogLine{Seq: 900, Time: now, Level: "info", Route: "ai", Why: core.WhyQUIC,
		Text: "[UDP] 127.0.0.1:5000(Arc) --> chatgpt.com:443 match AND(((Network,udp) && (DstPort,443) && (DomainSuffix,chatgpt.com))) using REJECT"}
	u := actUI(t)
	u.act.apply([]Conn{conn}, []LogLine{line})
	tt := ui.NewTester(u.view, 1060, 760)
	tt.Advance(time.Second)
	if err := tt.Click("已拦截 1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !hasTextPart(tt, " · 拦下 QUIC") {
		t.Errorf("the row lacks why: %q", tt.Texts())
	}
	u.act.open.Set(conn.ID)
	tt.Advance(time.Second)
	shot(t, tt, "activity-refused-why")
	if !hasTextPart(tt, whySay(core.WhyQUIC)) {
		t.Errorf("the detail lacks why: %q", tt.Texts())
	}
	u.act.open.Set("")
	u.act.tab.Set(actTabLogs)
	u.act.level.Set(0)
	tt.Advance(time.Second)
	shot(t, tt, "activity-refused-log")
	if !hasTextPart(tt, " · 拦下 QUIC") {
		t.Errorf("the log lacks why: %q", tt.Texts())
	}
	noUntracked(t, tt)

	u = actPhoneUI(t)
	u.act.apply([]Conn{conn}, []LogLine{line})
	u.act.status.Set(slices.Index(actStatuses, "blocked"))
	tt = ui.NewTester(u.view, 360, 780)
	actPhoneSettle(tt)
	if !hasTextPart(tt, " · 拦下 QUIC") {
		t.Errorf("the phone's row lacks why: %q", tt.Texts())
	}
	u.act.open.Set(conn.ID)
	actPhoneSettle(tt)
	shot(t, tt, "activity-phone-refused-why")
	if !hasTextPart(tt, whySay(core.WhyQUIC)) {
		t.Errorf("the phone's sheet lacks why: %q", tt.Texts())
	}
}
