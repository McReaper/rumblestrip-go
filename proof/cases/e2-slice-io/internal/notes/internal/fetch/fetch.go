// Package fetch reaches the world itself, where an adapter of the infra should.
package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"

	"github.com/google/go-cmp/cmp"
)

// Digest names data by its SHA-256.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Status is the text of an HTTP status code.
func Status(code int) string {
	return http.StatusText(code)
}

// Missing reports whether err says a file doesn't exist.
func Missing(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}

// Same reports whether two lists hold the same tags.
func Same(a, b []string) bool {
	return cmp.Equal(a, b)
}
