package edit

import "example.com/app/internal/notes/internal/domain"

func Concat(n domain.Note, other domain.NoteID) []domain.Note {
	n.ID = n.ID + "/../x"                  // want `E4: NoteID is built by concatenation outside the domain: call the domain's ParseNoteID`
	n.ID += "/../x"                        // want `E4: NoteID is built by concatenation outside the domain`
	save((n.ID + other))                   // want `E4: NoteID is built by concatenation outside the domain`
	var id domain.NoteID = "a" + "b" + "c" // want `E4: NoteID is built by concatenation outside the domain`
	save(id)
	save(domain.NoteID(n.ID + "x")) // want `E4: NoteID is built by conversion outside the domain`
	return []domain.Note{
		{ID: domain.Untitled + "-copy", Count: n.Count + 1}, // want `E4: NoteID is built by concatenation outside the domain`
	}
}

func Counted(n domain.Note, other domain.NoteID) bool {
	n.Count += 1
	n.Count = n.Count*2 - 1
	return n.ID+"x" == other && n.Count > 0
}
