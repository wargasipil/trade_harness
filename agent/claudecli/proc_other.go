//go:build !windows

package claudecli

import (
	"os/exec"
	"sync"
	"syscall"
)

// hideWindow starts the CLI in its own process group, so killTree can end
// it together with anything it started.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killTree kills the CLI's process group.
func killTree(cmd *exec.Cmd) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Process.Kill()
		})
	}
}
