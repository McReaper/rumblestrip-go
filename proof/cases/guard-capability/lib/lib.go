// Package lib asks the web.
package lib

import (
	"bytes"
	"net/http"
)

// Get asks each address the list holds, a line each, for a T.
func Get[T any](addresses []byte) (T, error) {
	var v T
	for address := range bytes.Lines(addresses) {
		resp, err := http.Get(string(bytes.TrimSpace(address)))
		if err != nil {
			return v, err
		}
		if err := resp.Body.Close(); err != nil {
			return v, err
		}
	}
	return v, nil
}
