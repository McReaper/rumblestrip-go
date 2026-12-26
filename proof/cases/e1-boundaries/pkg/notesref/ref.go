// Package notesref points at the notes module.
package notesref

import "github.com/McReaper/rumblestrip-go/template/internal/notes"

// Open says whether m is open.
func Open(m *notes.Module) bool {
	return m != nil
}
