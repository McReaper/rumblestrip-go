package staledocs

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"
)

// Rereads are docs to record as reread: as the agent names them, and the
// branch the change goes into, origin's default when empty, whose merge
// base they were reread against.
type Rereads struct {
	Docs []string
	Base string
}

// MarkReread records r's docs, in the repository at dir, as reread today
// against r's base, once each is a doc to reread there, and returns them
// as git names them.
//
// WHY: a doc is named as git lists it, from the repository's root, so
// ./README.md and docs\guide.md name the same lines as README.md and
// docs/guide.md.
func MarkReread(ctx context.Context, dir string, r Rereads) ([]string, error) {
	watched, err := Watched(ctx, dir)
	if err != nil {
		return nil, err
	}
	commit, err := Against(ctx, dir, r.Base)
	if err != nil {
		return nil, err
	}
	docs := make([]string, 0, len(r.Docs))
	for _, a := range r.Docs {
		d := filepath.ToSlash(filepath.Clean(a))
		if !slices.Contains(watched, d) {
			return nil, fmt.Errorf("%s is no doc to reread: a markdown file of the repository, named from its root, that %s doesn't leave out", a, File)
		}
		docs = append(docs, d)
	}
	return docs, Mark(dir, docs, Reread{Date: time.Now().Format(time.DateOnly), Commit: commit})
}
