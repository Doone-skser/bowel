package monitor

import (
	"sort"
	"time"
)

// The ledger adds up what the polls and the log saw, by time: the bytes
// downloaded by group and by host, and the dials refused or failed. It
// keeps 10-second buckets for the last 10 minutes and minute buckets for
// the last 24 hours, in memory: a range reaches back no further than the
// monitor was made (Usage.Since says how far).
const (
	fineStep    = 10 * time.Second
	fineKeep    = 60 // 10 minutes
	coarseStep  = time.Minute
	coarseKeep  = 24 * 60
	bucketHosts = 60 // the busiest hosts a bucket keeps once it is full
)

// HostKey is a destination as the ledger counts it: the host, the program
// that went there, and the group it went through.
type HostKey struct{ Host, App, Group string }

type bucket struct {
	start   time.Time
	groups  map[string]int64
	hosts   map[HostKey]int64
	missed  int64 // bytes of connections too short for a poll to see
	blocked int
	failed  int
}

type ring struct {
	step time.Duration
	keep int
	b    []*bucket // oldest first
}

// at is the bucket now falls in, a new one when it is past the last.
func (r *ring) at(now time.Time) *bucket {
	start := now.Truncate(r.step)
	if n := len(r.b); n > 0 {
		if last := r.b[n-1]; !start.After(last.start) {
			return last // a clock that went back counts in the last one
		}
		r.b[n-1].trim()
	}
	b := &bucket{start: start, groups: map[string]int64{}, hosts: map[HostKey]int64{}}
	r.b = append(r.b, b)
	if len(r.b) > r.keep {
		r.b = append(r.b[:0], r.b[len(r.b)-r.keep:]...)
	}
	return b
}

// trim keeps a finished bucket's busiest hosts: a minute of many
// connections should not keep every host it saw for a day.
func (b *bucket) trim() {
	if len(b.hosts) <= bucketHosts {
		return
	}
	type kv struct {
		k HostKey
		v int64
	}
	all := make([]kv, 0, len(b.hosts))
	for k, v := range b.hosts {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v })
	b.hosts = make(map[HostKey]int64, bucketHosts)
	for _, e := range all[:bucketHosts] {
		b.hosts[e.k] = e.v
	}
}

type ledger struct {
	since        time.Time // when it started counting
	fine, coarse ring
}

func newLedger(now time.Time) ledger {
	return ledger{since: now, fine: ring{step: fineStep, keep: fineKeep}, coarse: ring{step: coarseStep, keep: coarseKeep}}
}

func (l *ledger) addBytes(now time.Time, k HostKey, n int64) {
	if n <= 0 {
		return
	}
	for _, r := range []*ring{&l.fine, &l.coarse} {
		b := r.at(now)
		b.groups[k.Group] += n
		b.hosts[k] += n
	}
}

// addMissed counts bytes whose connection no poll saw: no group, host or
// program is known for them.
func (l *ledger) addMissed(now time.Time, n int64) {
	if n <= 0 {
		return
	}
	l.fine.at(now).missed += n
	l.coarse.at(now).missed += n
}

func (l *ledger) addBlocked(now time.Time) {
	l.fine.at(now).blocked++
	l.coarse.at(now).blocked++
}

func (l *ledger) addFailed(now time.Time) {
	l.fine.at(now).failed++
	l.coarse.at(now).failed++
}

// Usage is what a range of time carried.
type Usage struct {
	// Since is where the range starts: d before now, or when the monitor
	// started counting if that is later.
	Since   time.Time
	Groups  map[string]int64 // bytes downloaded, by group (chains[len-1])
	Hosts   []HostUse        // busiest first, at most the n asked for
	Missed  int64            // bytes downloaded that no group or host is known for
	Blocked int              // dials a rule refused
	Failed  int              // dials that failed
}

// HostUse is a destination's bytes in a range.
type HostUse struct {
	HostKey
	Bytes int64
}

// Usage adds up the last d (at most 24 hours), with its n busiest hosts
// (all of them for n < 0).
// Up to 10 minutes it counts 10-second buckets, beyond that minutes.
func (m *Monitor) Usage(d time.Duration, n int) Usage {
	return m.usageAt(time.Now(), d, n)
}

func (m *Monitor) usageAt(now time.Time, d time.Duration, n int) Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := &m.ledger.coarse
	if d <= fineStep*fineKeep {
		r = &m.ledger.fine
	}
	from := now.Add(-d)
	u := Usage{Since: from, Groups: map[string]int64{}}
	if m.ledger.since.After(from) {
		u.Since = m.ledger.since
	}
	// A bucket counts if it starts in the range: a minute is the last six
	// 10-second buckets, the one under way among them.
	hosts := map[HostKey]int64{}
	for _, b := range r.b {
		if b.start.Before(from) {
			continue
		}
		for g, v := range b.groups {
			u.Groups[g] += v
		}
		if n != 0 {
			for k, v := range b.hosts {
				hosts[k] += v
			}
		}
		u.Missed += b.missed
		u.Blocked += b.blocked
		u.Failed += b.failed
	}
	for k, v := range hosts {
		u.Hosts = append(u.Hosts, HostUse{k, v})
	}
	sort.Slice(u.Hosts, func(i, j int) bool {
		if u.Hosts[i].Bytes != u.Hosts[j].Bytes {
			return u.Hosts[i].Bytes > u.Hosts[j].Bytes
		}
		return u.Hosts[i].Host < u.Hosts[j].Host
	})
	if n >= 0 && len(u.Hosts) > n {
		u.Hosts = u.Hosts[:n]
	}
	return u
}
