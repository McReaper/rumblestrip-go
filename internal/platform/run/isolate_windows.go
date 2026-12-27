package run

import "os/exec"

// WHY: Windows has no process group one signal kills: exec kills the
// program, and WaitDelay stops waiting for what it started. The checks
// run on Linux.
func isolate(*exec.Cmd) {}
