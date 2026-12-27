// Package backup copies the notes elsewhere.
package backup

import (
	"maps"
	"net"
	"os"
	"os/exec"
	"strings"
)

// Read reads each file the list names, a line each.
func Read(list string) ([][]byte, error) {
	var files [][]byte
	for name := range strings.Lines(list) {
		data, err := os.ReadFile(strings.TrimSpace(name))
		if err != nil {
			return nil, err
		}
		files = append(files, data)
	}
	return files, nil
}

// Reach dials each host.
func Reach(hosts map[string]bool) error {
	for host := range maps.Keys(hosts) {
		c, err := net.Dial("tcp", host)
		if err != nil {
			return err
		}
		if err := c.Close(); err != nil {
			return err
		}
	}
	return nil
}

// Run runs each program the script names, a line each.
func Run(script string) error {
	for name := range strings.Lines(script) {
		if err := exec.Command(strings.TrimSpace(name)).Run(); err != nil {
			return err
		}
	}
	return nil
}
