// Package comment keeps Rumblestrip's one comment on a pull request: the
// review sheet, whose first lines say where the pull request stands.
package comment

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

// Comment is Rumblestrip's comment on pull request Number of Repo,
// owner/name, reached through API.
type Comment struct {
	API    ghapi.API
	Repo   string
	Number int
}

type issueComment struct {
	ID      int64  `json:"id"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
}

// WHY: a pull request lists its comments a hundred at a time.
const perPage = 100

// Post writes body as the comment, over the one there is, or as a new one,
// and returns its address.
func (c Comment) Post(ctx context.Context, body string) (string, error) {
	have, found, err := c.find(ctx)
	if err != nil {
		return "", err
	}
	req := ghapi.Request{Method: "POST", Path: fmt.Sprintf("repos/%s/issues/%d/comments", c.Repo, c.Number)}
	if found {
		req = ghapi.Request{Method: "PATCH", Path: fmt.Sprintf("repos/%s/issues/comments/%d", c.Repo, have.ID)}
	}
	if req.Body, err = json.Marshal(map[string]string{"body": body}); err != nil {
		return "", fmt.Errorf("comment: %w", err)
	}
	out, err := c.API.Call(ctx, req)
	if err != nil {
		return "", fmt.Errorf("comment: %w", err)
	}
	var written issueComment
	if err := json.Unmarshal(out, &written); err != nil {
		return "", fmt.Errorf("comment: read GitHub's answer: %w", err)
	}
	return written.HTMLURL, nil
}

// Restatus writes status as the comment's status lines, if there is a
// comment, and keeps the rest.
func (c Comment) Restatus(ctx context.Context, status string) error {
	have, found, err := c.find(ctx)
	if err != nil || !found {
		return err
	}
	body, err := json.Marshal(map[string]string{"body": WithStatus(have.Body, status)})
	if err != nil {
		return fmt.Errorf("comment: %w", err)
	}
	if _, err := c.API.Call(ctx, ghapi.Request{Method: "PATCH", Path: fmt.Sprintf("repos/%s/issues/comments/%d", c.Repo, have.ID), Body: body}); err != nil {
		return fmt.Errorf("comment: %w", err)
	}
	return nil
}

// WithStatus returns body with status between its status markers in place of
// what stood there.
func WithStatus(body, status string) string {
	var b strings.Builder
	skip := false
	for line := range strings.Lines(body) {
		if strings.TrimSuffix(line, "\n") == review.StatusEnd {
			skip = false
		}
		if !skip {
			b.WriteString(line)
		}
		if strings.TrimSuffix(line, "\n") == review.StatusStart {
			b.WriteString(status + "\n")
			skip = true
		}
	}
	return b.String()
}

// WHY: an error from GitHub stops here, so its message never stands for a
// comment, and the pages are read until one falls short.
func (c Comment) find(ctx context.Context) (issueComment, bool, error) {
	for n := 1; ; n++ {
		cs, err := c.page(ctx, n)
		if err != nil {
			return issueComment{}, false, err
		}
		if i := slices.IndexFunc(cs, func(ic issueComment) bool { return strings.HasPrefix(ic.Body, review.Marker) }); i >= 0 {
			return cs[i], true, nil
		}
		if len(cs) < perPage {
			return issueComment{}, false, nil
		}
	}
}

func (c Comment) page(ctx context.Context, n int) ([]issueComment, error) {
	out, err := c.API.Call(ctx, ghapi.Request{Method: "GET", Path: fmt.Sprintf(
		"repos/%s/issues/%d/comments?per_page=%d&page=%d", c.Repo, c.Number, perPage, n)})
	if err != nil {
		return nil, fmt.Errorf("comment: list the comments: %w", err)
	}
	var cs []issueComment
	if err := json.Unmarshal(out, &cs); err != nil {
		return nil, fmt.Errorf("comment: read the comments: %w", err)
	}
	return cs, nil
}
