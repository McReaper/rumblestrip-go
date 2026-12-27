package infra

import (
	"errors"
	"os"
	"strings"
)

// Export writes each title to the file at path, a line each.
func Export(path string, titles []string) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	oneLine := strings.NewReplacer("\r", " ", "\n", " ")
	for _, t := range titles {
		if _, err := oneLine.WriteString(f, t+"\n"); err != nil {
			return err
		}
	}
	return nil
}
