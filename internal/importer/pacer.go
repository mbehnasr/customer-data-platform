package importer

import "time"

// pacer throttles cumulative throughput to a target events/sec, so a large
// backfill stays under the gateway's per-tenant rate limit and plan quota. A
// non-positive rate means unlimited.
type pacer struct {
	perSec float64
	start  time.Time
	sent   int
}

func newPacer(perSec float64) *pacer {
	return &pacer{perSec: perSec}
}

// wait blocks long enough that the total number of events sent stays at or below
// perSec on average since the first call.
func (p *pacer) wait(n int) {
	if p.perSec <= 0 {
		return
	}
	if p.start.IsZero() {
		p.start = time.Now()
	}
	p.sent += n
	target := time.Duration(float64(p.sent) / p.perSec * float64(time.Second))
	if ahead := target - time.Since(p.start); ahead > 0 {
		time.Sleep(ahead)
	}
}
