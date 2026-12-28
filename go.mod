module github.com/wargasipil/trade_harness

go 1.26.0

replace github.com/wargasipil/san_backtest => ../../golang/packages/san_backtest

replace github.com/wargasipil/san_exness => ../../golang/packages/san_exness

replace github.com/wargasipil/san_research => ../../golang/packages/san_research

require (
	connectrpc.com/connect v1.21.1
	github.com/coder/websocket v1.8.15
	github.com/urfave/cli/v3 v3.14.0
	github.com/wargasipil/san_backtest v0.0.0
	github.com/wargasipil/san_exness v0.0.0
	github.com/wargasipil/san_research v0.0.0
	golang.org/x/sys v0.49.0
	google.golang.org/protobuf v1.36.12
)

require golang.org/x/image v0.45.0 // indirect
