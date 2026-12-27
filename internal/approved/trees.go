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
)

// Trees writes the trees of commits the owner approved, as rumblestrip
// review --approved-trees reads them: in Dir, a file named by each commit,
// a "<blob> <path>" line for each of its files. API reads them from Repo,
// owner/name; Notice says which commit approves nothing anymore.
type Trees struct {
	API    ghapi.API
	Repo   string
	Dir    string
	Notice io.Writer
}

type tree struct {
	Truncated bool `json:"truncated"`
	Tree      []struct {
		Path string `json:"path"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
	} `json:"tree"`
}

// WHY: a commit is named by its hash alone, which no path can hide in.
var commitName = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Write writes each commit's tree, from GitHub's API, so a commit a rebase
// left behind still counts. A tree GitHub no longer gives, its 404,
// approves nothing: no file, and a notice. Of a tree GitHub cuts short, it
// writes what GitHub gives, and a notice: a file left out stays the
// owner's to approve. Any other failure stops here, so it never stands for
// an approval withdrawn.
func (t Trees) Write(ctx context.Context, commits []string) error {
	if err := os.MkdirAll(t.Dir, 0o750); err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	root, err := os.OpenRoot(t.Dir)
	if err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	for _, sha := range commits {
		if err = t.write(ctx, root, sha); err != nil {
			break
		}
	}
	return errors.Join(err, root.Close())
}

func (t Trees) write(ctx context.Context, root *os.Root, sha string) error {
	if !commitName.MatchString(sha) {
		return fmt.Errorf("approved: %q names no commit", sha)
	}
	out, err := t.API.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/git/trees/%s?recursive=1", t.Repo, sha)})
	if e, ok := errors.AsType[*ghapi.HTTPError](err); ok && e.Status == http.StatusNotFound {
		return t.say("GitHub gives no tree of approved commit " + sha + ": what it approved holds no longer")
	}
	if err != nil {
		return fmt.Errorf("approved: the tree of %s: %w", sha, err)
	}
	var got tree
	if err := json.Unmarshal(out, &got); err != nil {
		return fmt.Errorf("approved: the tree of %s: %w", sha, err)
	}
	if got.Truncated {
		err = t.say("GitHub gives only part of the tree of approved commit " + sha + ": a file it leaves out isn't approved")
	}
	if err != nil {
		return err
	}
	return root.WriteFile(sha, []byte(got.files()), 0o600)
}

func (got tree) files() string {
	var b strings.Builder
	for _, e := range got.Tree {
		if e.Type == "blob" {
			fmt.Fprintf(&b, "%s %s\n", e.SHA, e.Path)
		}
	}
	return b.String()
}

func (t Trees) say(notice string) error {
	if _, err := io.WriteString(t.Notice, ghactions.Command("notice", "", notice)); err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	return nil
}
