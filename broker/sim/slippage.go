package sim

import (
	"math"
	"time"
)

// Slippage is the tick-mode slippage model: on every fill that takes the
// market (market opens, close requests, stop-losses, stop-outs; not
// take-profits, which fill at the tick's price like a limit), the price
// moves against the trader by
//
//	Fixed + VolFactor * (mean |change of the mid| over the last VolTicks ticks)
//
// Both parts are guesses until calibrated against real fills
// (docs/broker.md, "Calibrating").
type Slippage struct {
	// Fixed is a price amount (0.05 = 5 cents on XAUUSD) per fill.
	Fixed float64 `json:"fixed"`
	// VolFactor scales the recent tick volatility; 0 = off.
	VolFactor float64 `json:"vol_factor,omitempty"`
	// VolTicks is the window of the volatility part (default 20).
	VolTicks int `json:"vol_ticks,omitempty"`
}

// DefaultVolTicks is Slippage.VolTicks's default.
const DefaultVolTicks = 20

// vol keeps the last n absolute mid changes of one instrument.
type vol struct {
	last  float64
	moves []float64
	next  int
	full  bool
	sum   float64
}

func (v *vol) add(mid float64, n int) {
	if n <= 0 {
		n = DefaultVolTicks
	}
	if v.moves == nil {
		v.moves = make([]float64, n)
	}
	if v.last != 0 {
		d := math.Abs(mid - v.last)
		v.sum += d - v.moves[v.next]
		v.moves[v.next] = d
		v.next++
		if v.next == len(v.moves) {
			v.next, v.full = 0, true
		}
	}
	v.last = mid
}

// mean is the mean absolute mid change in the window (0 before any).
func (v *vol) mean() float64 {
	n := v.next
	if v.full {
		n = len(v.moves)
	}
	if n == 0 {
		return 0
	}
	return math.Max(0, v.sum) / float64(n)
}

func (s Slippage) amount(v *vol) float64 {
	x := s.Fixed
	if s.VolFactor > 0 && v != nil {
		x += s.VolFactor * v.mean()
	}
	return math.Max(0, x)
}

// LatencyNone is TickConfig.Latency for fills on the very tick an order
// is sent (no delay at all; optimistic).
const LatencyNone time.Duration = -1

// DefaultLatency is TickConfig.Latency's default: 300 ms from sending an
// order to the broker filling it. It is a guess until measured against
// real order acknowledgements (docs/broker.md, "Calibrating").
const DefaultLatency = 300 * time.Millisecond
