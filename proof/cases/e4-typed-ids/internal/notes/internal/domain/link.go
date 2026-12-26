package domain

type str = string

type Link struct {
	From      NoteID
	ToID      string
	Weight    int
	OwnerID   str
	ParentIDs []string
}

func Linked(from NoteID, userID int64) Link {
	return Link{From: from, Weight: int(userID)}
}

func ParseRef(id string) (NoteID, error) {
	return ParseNoteID(id)
}
