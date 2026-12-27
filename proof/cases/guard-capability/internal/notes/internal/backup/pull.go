package backup

import (
	"bytes"
	"net/http"
)

// Pull asks each address the list holds, a line each.
func Pull(addresses []byte) error {
	for address := range bytes.Lines(addresses) {
		resp, err := http.Get(string(bytes.TrimSpace(address)))
		if err != nil {
			return err
		}
		if err := resp.Body.Close(); err != nil {
			return err
		}
	}
	return nil
}
