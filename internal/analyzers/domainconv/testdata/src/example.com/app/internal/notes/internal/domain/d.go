package domain

import "errors"

type NoteID string

type Count int

type Done bool

type Note struct {
	ID    NoteID
	Count Count
	Done  Done
}

type ID = NoteID

const Untitled NoteID = "untitled"

const MaxCount = 10

func ParseNoteID(s string) (NoteID, error) {
	if s == "" {
		return "", errors.New("empty id")
	}
	return NoteID(s), nil
}
