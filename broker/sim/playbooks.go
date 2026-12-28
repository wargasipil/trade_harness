package sim

import (
	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/san_backtest/examples"
	research "github.com/wargasipil/san_research"
)

// Playbooks is the registry of playbooks a candle-mode replay can run:
// san_research's approaches (RegisterAll: the M15/H1 approaches, the
// trend chains and dip_fade_m1, the scalp rule that came closest in the
// earlier study) and san_backtest's examples (big_trend,
// breakout_retest, moving_average). They are research subjects and
// samples, not proven strategies: the earlier studies found no rule that
// passed their fixed pass rule.
func Playbooks() *bt.Registry {
	r := bt.NewRegistry()
	research.RegisterAll(r)
	have := map[string]bool{}
	for _, n := range r.Names() {
		have[n] = true
	}
	ex := bt.NewRegistry()
	examples.Register(ex)
	for _, n := range ex.Names() {
		if !have[n] {
			name := n
			r.Register(name, func() bt.Strategy { s, _ := ex.New(name); return s })
		}
	}
	return r
}
