// Package risk is the risk engine: hard limits in plain code between
// anything that wants to trade (the fast loop, an agent tool, the UI) and
// the broker.
//
// Guard wraps a broker.Broker. Every entry (Market) and every
// modification (Modify) is checked against the Config, the current
// Permission of the track and the kill switch; a refusal is a *Refusal
// with a reason code. Closes are always allowed. Every check is written
// to the audit log (<dir>/decisions.jsonl), and the counters the rules
// need (the day's starting equity, per-session trades) to <dir>/state.json.
//
// The limits come from <dir>/config.json, which a human edits. The engine
// only reads it, and the package has no function that writes the config
// or clears the kill switch: a tripped kill switch is cleared only by the
// `trade_harness risk reset` command, with a typed confirmation. No agent
// tool may get write access to <dir>. See docs/risk.md.
package risk
