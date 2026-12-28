package sim

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	bt "github.com/wargasipil/san_backtest"
)

// DefaultInstrument gives built-in conditions for gold (any name starting
// with XAUUSD) when no instrument file is given: contract 100 oz, 3
// digits, lots 0.01-200 in steps of 0.01, margin 100% of notional /
// leverage, no commission (Exness Standard), swap long -471.7 / short 0
// points per lot per night (as read from Exness's conditions in November
// 2026), triple swap on Wednesday, and no session limits (always open).
// These numbers drift: give real conditions with an instrument file
// (san_backtest's Instrument as JSON) for anything that matters.
func DefaultInstrument(name string) (bt.Instrument, error) {
	if !strings.HasPrefix(strings.ToUpper(name), "XAUUSD") {
		return bt.Instrument{}, fmt.Errorf("sim: no built-in conditions for %q: give an instrument file (san_backtest Instrument as JSON)", name)
	}
	return bt.Instrument{
		Name: name, Base: "XAU", Quote: "USD", Digits: 3, ContractSize: 100, MarginPercent: 100,
		LotMin: 0.01, LotMax: 200, LotStep: 0.01,
		SwapLong: -471.7, SwapShort: 0, SwapDays: map[time.Weekday]int{time.Wednesday: 3},
		CommissionCurrency: "USD",
		Notes:              []string{"built-in XAUUSD conditions (sim.DefaultInstrument); give an instrument file for real ones"},
	}, nil
}

// LoadInstrument reads an instrument file: san_backtest's Instrument as
// JSON (the same file san_backtest's CSV source reads as
// <dir>/<instrument>.json).
func LoadInstrument(path string) (bt.Instrument, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return bt.Instrument{}, fmt.Errorf("sim: instrument file: %w", err)
	}
	var in bt.Instrument
	if err := json.Unmarshal(b, &in); err != nil {
		return bt.Instrument{}, fmt.Errorf("sim: instrument file %s: %w", path, err)
	}
	if in.Name == "" || in.ContractSize <= 0 || in.LotStep <= 0 || in.LotMin <= 0 {
		return bt.Instrument{}, fmt.Errorf("sim: instrument file %s: name, contract size, lot min and lot step are required", path)
	}
	return in, nil
}

// conv turns quote-currency money into the account currency at price,
// as san_backtest does: 1 when the quote is the account currency, 1/price
// when the base is.
func conv(in bt.Instrument, ccy string, price float64) float64 {
	if in.Quote == ccy || (ccy == "USD" && usdStable[in.Quote]) {
		return 1
	}
	return 1 / price
}

var usdStable = map[string]bool{"USDT": true, "TET": true, "USDC": true}

func checkCurrency(in bt.Instrument, ccy string) error {
	if in.Quote == ccy || in.Base == ccy || (ccy == "USD" && usdStable[in.Quote]) {
		return nil
	}
	return fmt.Errorf("sim: %s makes profit in %s and the account is in %s: only instruments quoted in or based on the account currency convert",
		in.Name, in.Quote, ccy)
}

// marginFor is the margin of lots at price (san_backtest's formula).
func marginFor(in bt.Instrument, ccy string, lots, price float64, leverage int) float64 {
	return lots * in.ContractSize * price * conv(in, ccy, price) * in.MarginPercent / 100 / float64(leverage)
}

// validLots says whether lots is a whole number of lot steps within the
// instrument's limits.
func validLots(in bt.Instrument, lots float64) bool {
	if math.IsNaN(lots) || lots < in.LotMin-1e-9 || (in.LotMax > 0 && lots > in.LotMax+1e-9) {
		return false
	}
	steps := lots / in.LotStep
	return math.Abs(steps-math.Round(steps)) < 1e-6
}
