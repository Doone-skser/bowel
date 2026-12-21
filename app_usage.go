package main

import (
	"time"
)

// Spent is what a range of time carried, by route and by host, for the
// expanded 分析: the monitor's ledger (internal/monitor/ledger.go) with its
// groups turned into routes.
type Spent struct {
	Range time.Duration `json:"range"`
	// Since is where the counting starts: Range before now, or when the
	// app started if that is later (the ledger lives in memory).
	Since   time.Time        `json:"since"`
	ByRoute map[string]int64 `json:"byRoute"` // bytes downloaded
	// Unsorted is the bytes downloaded whose group and host nobody knows:
	// the connection was over before the monitor could see it.
	Unsorted int64       `json:"unsorted,omitempty"`
	Blocked  int         `json:"blocked"` // dials a rule refused
	Failed   int         `json:"failed"`
	Hosts    []HostSpent `json:"hosts"` // busiest first
}

type HostSpent struct {
	Host  string `json:"host"`
	App   string `json:"app"`
	Route string `json:"route"` // "" when no route claims its group
	Bytes int64  `json:"bytes"`
}

// spent adds up the last d, with its n busiest hosts.
func (a *App) spent(d time.Duration, n int) Spent {
	u := a.mon.Usage(d, n)
	s := Spent{Range: d, Since: u.Since, ByRoute: map[string]int64{}, Unsorted: u.Missed, Blocked: u.Blocked, Failed: u.Failed}
	for g, v := range u.Groups {
		if id := a.routeOfGroup(g, "x"); id != "" {
			s.ByRoute[id] += v
		}
	}
	for _, h := range u.Hosts {
		s.Hosts = append(s.Hosts, HostSpent{Host: h.Host, App: h.App, Route: a.routeOfGroup(h.Group, "x"), Bytes: h.Bytes})
	}
	return s
}
