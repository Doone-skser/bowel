package monitor

import (
	"testing"
	"time"

	"github.com/oboo/moho/internal/mihomo"
)

// Bytes of connections that came and went between two polls are in the
// core's totals alone. They count in the rates and, as nobody's, in the
// ledger.
func TestShortConnectionsCount(t *testing.T) {
	m := New("")
	m.SkipGroup = "PROBE"
	y, mo, d := time.Now().Date()
	t0 := time.Date(y, mo, d, 12, 0, 0, 0, time.Local)
	m.ledger = newLedger(t0)
	start := t0.Add(-time.Minute)
	at := func(sec int, down, up int64, cs ...mihomo.Connection) Snapshot {
		t.Helper()
		m.apply(mihomo.Snapshot{DownloadTotal: down, UploadTotal: up, Connections: cs}, t0.Add(time.Duration(sec)*time.Second))
		return m.Now()
	}
	missed := func(sec int) int64 { return m.usageAt(t0.Add(time.Duration(sec)*time.Second), time.Minute, -1).Missed }

	// What went before the first poll is history.
	if s := at(0, 9000, 900, fakeConn("a", 1000, 100, start, "n", "Proxy")); s.Down != 0 || s.Up != 0 || missed(0) != 0 {
		t.Fatalf("first poll: %+v, missed %d", s, missed(0))
	}
	// Nothing to see, and 2000 bytes went by.
	if s := at(1, 11000, 1100, fakeConn("a", 1000, 100, start, "n", "Proxy")); s.Down != 2000 || s.Up != 200 || s.ByGroup["Proxy"] != 0 || missed(1) != 2000 {
		t.Errorf("short connections: %+v, missed %d", s, missed(1))
	}
	// A listed connection's bytes are its group's and not counted twice.
	if s := at(2, 14000, 1100, fakeConn("a", 4000, 100, start, "n", "Proxy")); s.Down != 3000 || s.ByGroup["Proxy"] != 3000 || missed(2) != 2000 {
		t.Errorf("a listed connection: %+v, missed %d", s, missed(2))
	}
	// The last bytes of one that closed are in no list either.
	if s := at(3, 14500, 1100); s.Down != 500 || missed(3) != 2500 {
		t.Errorf("a closed connection's end: %+v, missed %d", s, missed(3))
	}
	// The app's own connections are in the totals, and nobody's traffic.
	if s := at(4, 24500, 1100, fakeConn("p", 10000, 0, start, "n", "PROBE")); s.Down != 0 || missed(4) != 2500 {
		t.Errorf("the app's own: %+v, missed %d", s, missed(4))
	}
	if s := at(5, 25500, 1100, fakeConn("p", 11000, 0, start, "n", "PROBE")); s.Down != 0 || missed(5) != 2500 {
		t.Errorf("the app's own, going on: %+v, missed %d", s, missed(5))
	}
	// A new core counts from zero.
	if s := at(6, 700, 70); s.Down != 700 || missed(6) != 3200 {
		t.Errorf("a new core: %+v, missed %d", s, missed(6))
	}
}

// The list and the totals are read a moment apart. A long download whose
// bytes run ahead of the totals on one poll and behind on the next has
// missed nothing, however many polls there are.
func TestReadingApartAddsUpToNothing(t *testing.T) {
	m := New("")
	t0 := time.Now().Truncate(time.Minute)
	m.ledger = newLedger(t0)
	for i := range 40 {
		total := int64(i) * 1000
		conn := total
		if i%2 == 1 {
			conn += 300 // read after the totals
		}
		m.apply(mihomo.Snapshot{DownloadTotal: total, Connections: []mihomo.Connection{fakeConn("a", conn, 0, t0, "n", "Proxy")}}, t0.Add(time.Duration(i)*time.Second))
	}
	if u := m.usageAt(t0.Add(40*time.Second), 10*time.Minute, -1); u.Missed > 300 {
		t.Errorf("missed %d of a download seen whole", u.Missed)
	}
}
