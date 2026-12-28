package recorder

import (
	"encoding/json"
	"os"
	"time"
)

// Status is an instrument's status.json, rewritten every few seconds while
// the recorder runs and once more when it stops. TH5's UI reads it; its
// fields are documented in docs/recorder.md.
type Status struct {
	Instrument string    `json:"instrument"`
	Updated    time.Time `json:"updated"`
	Started    time.Time `json:"started"`
	PID        int       `json:"pid"`
	// Running is false in the last status written at a clean stop.
	Running        bool      `json:"running"`
	Connected      bool      `json:"connected"`
	ConnectedSince time.Time `json:"connected_since,omitzero"`
	MarketOpen     bool      `json:"market_open"`
	// HoursKnown is false when the trade sessions could not be read: the
	// market then counts as always open.
	HoursKnown bool   `json:"hours_known"`
	HoursNote  string `json:"hours_note,omitempty"`
	LastTick   *Tick  `json:"last_tick,omitempty"`
	// Day is the UTC day TicksToday and GapsToday count.
	Day        string               `json:"day"`
	TicksToday int64                `json:"ticks_today"`
	GapsToday  int                  `json:"gaps_today"`
	LastCandle map[string]time.Time `json:"last_candle"`
	// OpenGap is the hole going on now (its End is the status time).
	OpenGap     *Gap      `json:"open_gap,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	LastErrorAt time.Time `json:"last_error_at,omitzero"`
}

// writeStatus writes v as JSON through a temp file and a rename, so a
// reader never sees half a file. If the rename is refused (a reader holds
// the file open on Windows), it writes in place instead.
func writeStatus(path string, v Status) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return os.WriteFile(path, b, 0o644)
	}
	return nil
}

// ReadStatus reads an instrument's status.json under a data dir.
func ReadStatus(data, instrument string) (Status, error) {
	var s Status
	b, err := os.ReadFile(StatusPath(data, instrument))
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}
