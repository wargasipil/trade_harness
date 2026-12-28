package claudecli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// run starts the CLI in dir with the prompt on stdin, waits for it, and on
// ctx cancel or timeout kills its whole process tree.
func run(ctx context.Context, command string, args []string, dir, stdin string, env []string) (stdout, stderr []byte, err error) {
	cmd := exec.Command(command, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb capped
	out.max, errb.max = maxOutput, 1<<20
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.Env = append(os.Environ(), env...)
	// A grandchild that keeps our pipes open must not hang Wait.
	cmd.WaitDelay = 2 * time.Second
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		return nil, nil, fmt.Errorf("%w: start: %v", ErrCLI, err)
	}
	kill := killTree(cmd)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
		kill() // ends anything the CLI left running
	case <-ctx.Done():
		kill()
		<-done
		err = ctx.Err()
	}
	return out.Bytes(), errb.Bytes(), err
}

// capped is a buffer that drops bytes past max.
type capped struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *capped) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf.Bytes()...)
}
