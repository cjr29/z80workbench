package devices

import (
	"math"
	"sync/atomic"
	"time"
)

// ClockRate publishes completed active wall-time samples to both displays.
type ClockRate struct{ bits atomic.Uint64 }

func (r *ClockRate) MHz() float64 { return math.Float64frombits(r.bits.Load()) }
func (r *ClockRate) Idle()        { r.bits.Store(0) }
func (r *ClockRate) Update(base, current uint64, elapsed time.Duration) {
	if current < base || elapsed <= 0 {
		r.Idle()
		return
	}
	r.bits.Store(math.Float64bits(float64(current-base) / elapsed.Seconds() / 1e6))
}
