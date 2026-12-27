// Package raw reads a note's bytes as text without copying them.
package raw

import "unsafe"

// Text is b as a string that shares its memory.
func Text(b []byte) string {
	return *(*string)(unsafe.Pointer(&b))
}
