package m4plumb

import "golang.org/x/sys/unix"

// Alive reports whether the process pid still runs.
func Alive(pid int) bool {
	return unix.Kill(pid, 0) == nil
}
