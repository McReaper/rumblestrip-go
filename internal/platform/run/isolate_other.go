//go:build !windows

package run

import (
	"os/exec"
	"syscall"
)

// WHY: the change's program may start others, which exec's kill at the
// deadline would leave running: in a group of its own, they die with it.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
