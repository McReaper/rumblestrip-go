package edit

import "example.com/app/internal/notes/internal/domain"

const draft = "draft"

const typed domain.NoteID = "typed" // want `E4: NoteID is built by conversion outside the domain`

func save(domain.NoteID) {}

func Literal() domain.Note {
	return domain.Note{ID: "Not A Valid ID"} // want `E4: NoteID is built by conversion outside the domain`
}

func Literals(n domain.Note) []domain.Note {
	save(draft)                      // want `E4: NoteID is built by conversion outside the domain`
	var id domain.NoteID = "a" + "b" // want `E4: NoteID is built by conversion outside the domain`
	save(id)
	save(("x"))              // want `E4: NoteID is built by conversion outside the domain`
	save(domain.NoteID("y")) // want `E4: NoteID is built by conversion outside the domain`
	return []domain.Note{
		{ID: typed, Count: -2}, // want `E4: Count is built by conversion outside the domain`
		{ID: domain.Untitled, Count: domain.MaxCount},
		{ID: n.ID + "-copy", Count: n.Count + 1},
	}
}

func NotBuilt(n domain.Note) (domain.NoteID, error) {
	if n.ID == "x" || n.Count > 3 {
		return "", nil
	}
	switch n.ID {
	case "draft":
		n.Count += 2
	}
	m := map[domain.NoteID]bool{"k": true} // want `E4: NoteID is built by conversion outside the domain`
	_ = m
	return n.ID, nil
}
