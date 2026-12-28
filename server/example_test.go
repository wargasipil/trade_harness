package server_test

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/wargasipil/trade_harness/server"
	"github.com/wargasipil/trade_harness/web"
)

// Serve the API and the web app on 127.0.0.1 until Ctrl+C, the way
// `trade_harness serve` does.
func Example() {
	srv, err := server.New(server.Config{Data: "/path/to/data", Web: web.FS(), WebKind: web.Kind()})
	if err != nil {
		panic(err)
	}
	ln, _, err := server.Listen("127.0.0.1:7496", false, 10) // a taken port moves up to 10 ports on
	if err != nil {
		panic(err)
	}
	fmt.Printf("http://%s/\n", ln.Addr())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := srv.Serve(ctx, ln); err != nil {
		panic(err)
	}
}
