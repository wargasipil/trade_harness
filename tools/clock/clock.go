// Package clock is a trivial read-only agent tool that returns the current
// time in UTC and WIB (Western Indonesia Time, UTC+7, no daylight saving).
package clock

import (
	"context"
	"encoding/json"
	"time"

	"github.com/wargasipil/trade_harness/agent"
)

// WIB is UTC+7. A fixed zone needs no tzdata on the machine.
var WIB = time.FixedZone("WIB", 7*60*60)

// Now is what the tool returns.
type Now struct {
	UTC        string `json:"utc"`         // RFC 3339
	WIB        string `json:"wib"`         // RFC 3339 with +07:00
	WIBClock   string `json:"wib_clock"`   // "15:04:05"
	WIBDate    string `json:"wib_date"`    // "2006-01-02"
	WIBWeekday string `json:"wib_weekday"` // "Monday"
	Unix       int64  `json:"unix"`
}

// At returns Now for t.
func At(t time.Time) Now {
	w := t.In(WIB)
	return Now{
		UTC:        t.UTC().Format(time.RFC3339),
		WIB:        w.Format(time.RFC3339),
		WIBClock:   w.Format("15:04:05"),
		WIBDate:    w.Format("2006-01-02"),
		WIBWeekday: w.Weekday().String(),
		Unix:       t.Unix(),
	}
}

// Tool returns the clock tool. now may be nil (time.Now).
func Tool(now func() time.Time) agent.Tool {
	if now == nil {
		now = time.Now
	}
	return agent.Tool{
		Name:        "clock",
		Description: "Returns the current time in UTC and in WIB (UTC+7). Takes no arguments.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		ReadOnly:    true,
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			return At(now()), nil
		},
	}
}
