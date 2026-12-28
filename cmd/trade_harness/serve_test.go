package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wargasipil/trade_harness/risk"
)

// lockedBuffer is a bytes.Buffer safe to read while serve writes to it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestServe(t *testing.T) {
	data := t.TempDir()
	var out, errb lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- app(strings.NewReader(""), &out, &errb).Run(ctx, []string{"trade_harness", "--data=" + data, "serve", "--addr", "127.0.0.1:0"})
	}()
	urlRe := regexp.MustCompile(`http://(127\.0\.0\.1:\d+)/`)
	var base string
	for i := 0; i < 100 && base == ""; i++ {
		if m := urlRe.FindStringSubmatch(out.String()); m != nil {
			base = "http://" + m[1]
		}
		time.Sleep(20 * time.Millisecond)
	}
	if base == "" {
		cancel()
		t.Fatalf("no URL printed: %s %s", out.String(), errb.String())
	}
	post := func(path, body string) (int, string) {
		resp, err := http.Post(base+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := post("/trade_harness.v1.HarnessService/GetInfo", "{}"); code != 200 || !strings.Contains(body, `"web":"placeholder"`) {
		t.Fatalf("GetInfo %d %s", code, body)
	}
	if code, body := post("/trade_harness.v1.RiskService/TripKillSwitch", `{"reason":"cli test"}`); code != 200 || !strings.Contains(body, `"tripped":true`) {
		t.Fatalf("TripKillSwitch %d %s", code, body)
	}
	if k, _ := risk.ReadKill(risk.Dir(data)); !k.Tripped || k.By != "ui" {
		t.Fatalf("kill.json %+v", k)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func TestServeRefuses(t *testing.T) {
	data := t.TempDir()
	run := func(args ...string) (string, error) {
		var out, errb bytes.Buffer
		err := app(strings.NewReader(""), &out, &errb).Run(context.Background(), append([]string{"trade_harness", "--data=" + data, "serve"}, args...))
		return out.String() + errb.String(), err
	}
	for _, a := range []string{"0.0.0.0:7496", ":7496"} {
		if _, err := run("--addr", a); err == nil || !strings.Contains(err.Error(), "--allow-remote") {
			t.Errorf("--addr %s: %v", a, err)
		}
	}
	empty := t.TempDir()
	if _, err := run("--addr", "127.0.0.1:0", "--web", empty); err == nil || !strings.Contains(err.Error(), "index.html") {
		t.Errorf("--web without index.html: %v", err)
	}

	// The port is taken and no other may be tried.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	if _, err := run("--addr", busy.Addr().String(), "--port-tries", "0"); err == nil || !strings.Contains(err.Error(), "no free port") {
		t.Errorf("busy port: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "risk")); !os.IsNotExist(err) {
		t.Error("a refused serve wrote into the data dir")
	}
}
