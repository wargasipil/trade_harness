// Package sim is the simulated broker: virtual accounts with Exness's
// real costs, the only broker.Broker implementation in trade_harness.
//
// It has two modes (docs/broker.md):
//
//   - Candle mode (CandleSim, Replay) wraps san_backtest's Live engine, so a
//     playbook (a san_backtest Strategy) gives exactly san_backtest.Run's
//     trades, fills, costs and balance. Its orders come from the playbook.
//   - Tick mode (TickSim) fills market orders on bid/ask ticks after a
//     latency, with a slippage model, SL/TP checked on every tick, swap at
//     each rollover, a margin check and a stop-out.
//
// Accounts persist under <data>/sim/<account>/ (Store): account.json plus
// trades.jsonl, fills.jsonl, equity.jsonl and runs.jsonl.
//
// Nothing here talks to a real broker.
package sim
