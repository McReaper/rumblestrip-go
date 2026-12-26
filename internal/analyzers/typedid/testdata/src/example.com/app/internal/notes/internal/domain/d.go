package domain

type NoteID string

type str = string

type UserID int64

type Note struct {
	ID              NoteID
	UserID          string // want `E4: UserID is a bare string`
	Ref             int
	OwnerID         str              // want `E4: OwnerID is a bare string`
	ParentIDs       []string         // want `E4: ParentIDs holds a bare string`
	LinkID          *int64           // want `E4: LinkID holds a bare int64`
	ChildIDs        map[NoteID][]str // want `E4: ChildIDs holds a bare string`
	SeenIDs         map[string]bool  // want `E4: SeenIDs holds a bare string`
	TitleByID       map[NoteID]string
	TitleByNoteID   map[NoteID]string
	CountByUserID   map[UserID]int
	NotesByOwnerIDs map[NoteID][]string
	NamesByID       map[string]string // want `E4: NamesByID holds a bare string`
	NumIDs          int
	maxIDs          int
	ids             string
	TagIDs          [4]uint8        // want `E4: TagIDs holds a bare uint8`
	RankByID        map[uint]string // want `E4: RankByID holds a bare uint`
	KidIDs          []NoteID
	Tags            []string
}

func Find(id string, ownerId int64) (parentID NoteID) { // want `E4: id is a bare string` `E4: ownerId is a bare int64`
	return NoteID(id)
}

func Valid(identity string, kids int) bool {
	return identity != "" && kids >= 0
}

func ParseRef(id string) (NoteID, error) {
	return NoteID(id), nil
}

func parseLink(linkID int64) (refID string) { // want `E4: refID is a bare string`
	_ = linkID
	return ""
}

func Count(ids []string, numIDs int) int { // want `E4: ids holds a bare string`
	return len(ids) + numIDs
}
