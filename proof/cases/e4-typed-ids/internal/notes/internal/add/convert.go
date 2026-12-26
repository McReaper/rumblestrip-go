package add

import "github.com/McReaper/rumblestrip-go/template/internal/notes/internal/domain"

type id = domain.NoteID

func FromString(s string) domain.NoteID {
	return domain.NoteID(s)
}

func FromAlias(s string) domain.NoteID {
	return id(s)
}

func conv[T ~string](s string) T {
	return T(s)
}

func FromGeneric(s string) domain.NoteID {
	return conv[domain.NoteID](s)
}

func FromLiteral() domain.Note {
	return domain.Note{ID: "Not A Valid ID"}
}

func FromSuffix(id domain.NoteID) domain.NoteID {
	return id + "/../x"
}
