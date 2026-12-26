package edit

import "example.com/app/internal/notes/internal/domain"

type id = domain.NoteID

func Alias(s string) domain.NoteID {
	return id(s) // want `E4: NoteID is built by conversion outside the domain`
}

func DomainAlias(s string) domain.NoteID {
	return domain.ID(s) // want `E4: NoteID is built by conversion outside the domain`
}
