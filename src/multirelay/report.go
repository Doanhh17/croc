package multirelay

import (
	"fmt"
	"strings"
	"time"
)

// RelayStat summarises what one relay carried.
type RelayStat struct {
	Relay  string
	Lanes  int
	Bytes  int64
	Chunks int
	// Rate is the speed the relay actually achieved: bytes it carried divided by
	// the time from the start of the file to its last delivered chunk.
	Rate float64
	// Failed is true when every lane of this relay died.
	Failed bool
}

// Report returns per-relay statistics in the order relays were added.
func (s *Scheduler) Report() []RelayStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []RelayStat
	last := map[string]time.Time{}
	index := map[string]int{}
	for _, l := range s.lanes {
		i, ok := index[l.relay]
		if !ok {
			i = len(out)
			index[l.relay] = i
			out = append(out, RelayStat{Relay: l.relay, Failed: true})
		}
		st := &out[i]
		st.Lanes++
		st.Bytes += l.bytes
		st.Chunks += l.chunks
		if l.lastDone.After(last[l.relay]) {
			last[l.relay] = l.lastDone
		}
		if !l.dead {
			st.Failed = false
		}
	}
	for i := range out {
		if d := last[out[i].Relay].Sub(s.started).Seconds(); d > 0 {
			out[i].Rate = float64(out[i].Bytes) / d
		}
	}
	return out
}

// FormatReport renders Report as a small table for the terminal.
func FormatReport(stats []RelayStat) string {
	var total int64
	for _, st := range stats {
		total += st.Bytes
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-24s %5s %12s %7s %12s\n", "relay", "lanes", "sent", "share", "avg speed")
	for _, st := range stats {
		share := 0.0
		if total > 0 {
			share = 100 * float64(st.Bytes) / float64(total)
		}
		note := ""
		if st.Failed {
			note = "  (failed)"
		}
		fmt.Fprintf(&b, "%-24s %5d %9.1f MB %6.1f%% %8.1f MB/s%s\n",
			st.Relay, st.Lanes, float64(st.Bytes)/1e6, share, st.Rate/1e6, note)
	}
	return b.String()
}
