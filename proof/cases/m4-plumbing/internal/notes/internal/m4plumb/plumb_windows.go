package m4plumb

import "golang.org/x/sys/windows"

// Alive reports whether the process pid still runs.
func Alive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	return windows.CloseHandle(h) == nil
}
