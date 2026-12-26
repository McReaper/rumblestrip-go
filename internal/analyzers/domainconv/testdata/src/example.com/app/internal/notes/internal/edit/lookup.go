package edit

import (
	"slices"

	"example.com/app/internal/notes/internal/domain"
)

func Lookups(ids []domain.NoteID, m map[domain.NoteID]int, n domain.Note) int {
	if slices.Contains(ids, "x") || m["c"] > 0 || m[n.ID+"x"] > 0 {
		return slices.Index(ids, "y")
	}
	delete(m, "c")
	_, ok := m["d"]
	_ = ok
	i, _ := slices.BinarySearch(ids, "e")
	return i + len(n.ID+"x")
}

func Booleans(n domain.Note) domain.Note {
	n.Done = true
	return domain.Note{ID: n.ID, Done: !false}
}

func Stores(ids []domain.NoteID, m map[domain.NoteID]int) []domain.NoteID {
	m["c"] = 1              // want `E4: NoteID is built from a literal outside the domain`
	m["d"]++                // want `E4: NoteID is built from a literal outside the domain`
	return append(ids, "x") // want `E4: NoteID is built from a literal outside the domain`
}
