package approved

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghactions"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// Edits writes what each commit the owner approved does to each file, as
// rumblestrip review --approved-edits reads them: in Dir, a file named by
// each commit, a "<change id> <path>" line for each file it changes
// against Base (see git.ChangeID). API reads them from Repo, owner/name;
// Notice says which commit approves nothing anymore.
type Edits struct {
	API    ghapi.API
	Repo   string
	Base   string
	Dir    string
	Notice io.Writer
}

type comparison struct {
	Files []struct {
		Filename string `json:"filename"`
		Patch    string `json:"patch"`
	} `json:"files"`
}

// WHY: GitHub lists at most 300 files of a comparison.
const maxFiles = 300

// WHY: a commit is named by its hash alone, which no path can hide in.
var commitName = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Write writes each commit's edits, from GitHub's comparison of the commit
// with Base, so a commit a rebase left behind still counts. A commit
// GitHub no longer gives, its 404, approves nothing: no file, and a
// notice. A file GitHub shows no diff of, binary or too big, or leaves out
// of a long list, is left out, so it stays the owner's to approve. Any
// other failure stops here, so it never stands for an approval withdrawn.
func (e Edits) Write(ctx context.Context, commits []string) error {
	if err := os.MkdirAll(e.Dir, 0o750); err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	root, err := os.OpenRoot(e.Dir)
	if err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	for _, sha := range commits {
		if err = e.write(ctx, root, sha); err != nil {
			break
		}
	}
	return errors.Join(err, root.Close())
}

func (e Edits) write(ctx context.Context, root *os.Root, sha string) error {
	if !commitName.MatchString(sha) {
		return fmt.Errorf("approved: %q names no commit", sha)
	}
	out, err := e.API.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/compare/%s...%s", e.Repo, e.Base, sha)})
	if he, ok := errors.AsType[*ghapi.HTTPError](err); ok && he.Status == http.StatusNotFound {
		return e.say("GitHub gives no diff of approved commit " + sha + ": what it approved holds no longer")
	}
	if err != nil {
		return fmt.Errorf("approved: the diff of %s: %w", sha, err)
	}
	var got comparison
	if err := json.Unmarshal(out, &got); err != nil {
		return fmt.Errorf("approved: the diff of %s: %w", sha, err)
	}
	if len(got.Files) >= maxFiles {
		err = e.say("GitHub lists only part of what approved commit " + sha + " changes: a file it leaves out isn't approved")
	}
	if err != nil {
		return err
	}
	return root.WriteFile(sha, []byte(got.edits()), 0o600)
}

// WHY: GitHub's diff of a file holds its hunks alone, which a file's
// header makes a patch git reads.
func (got comparison) edits() string {
	var b strings.Builder
	for _, f := range got.Files {
		p, err := git.ParsePatch("--- " + f.Filename + "\n+++ " + f.Filename + "\n" + f.Patch)
		if f.Patch != "" && err == nil {
			fmt.Fprintf(&b, "%s %s\n", git.ChangeID(p.Gone[f.Filename], p.Added[f.Filename]), f.Filename)
		}
	}
	return b.String()
}

func (e Edits) say(notice string) error {
	if _, err := io.WriteString(e.Notice, ghactions.Command("notice", "", notice)); err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	return nil
}
