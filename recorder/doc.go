// Package recorder saves the live market of Exness instruments to files,
// read-only, with the time each tick arrived on this computer, so later
// phases can replay it without lookahead and the simulator can fill on
// real ticks.
//
// A Recorder (New, Run) keeps one ticks stream open with reconnect and
// backoff, writes
//
//	<data>/market/<instrument>/ticks/YYYY-MM-DD.jsonl     one tick per line (UTC day of arrival)
//	<data>/market/<instrument>/ticks/YYYY-MM-DD.jsonl.gz  finished days, compressed at rollover
//	<data>/market/<instrument>/candles/<TF>/YYYY-MM.csv   closed M1, M15 and H1 candles, bid and ask
//	<data>/market/<instrument>/gaps.jsonl                 every hole while the market was open
//	<data>/market/<instrument>/status.json                rewritten every few seconds
//
// and backfills candles since the last stored one on start. A closed market
// (the weekend, the daily break, from the instrument's trade sessions) is
// never counted as a gap.
//
// Store (Open) reads the files back as iterators and handles compressed
// days transparently. docs/recorder.md describes the formats and rules.
//
// The recorder never trades: it only reads instrument conditions and
// candles and subscribes to ticks.
package recorder
