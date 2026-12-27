package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghactions"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

// Merge lands pull request Number of Repo, owner/name, at Head, into
// Default, through GitHub's asynchronous merge, as its App: its title and
// description make the commit, Owner its co-author, and Release the
// Rumblestrip that merged it. Pause waits between reads of the merge, or
// returns the context's error once it is done; nil is ghapi.Sleep.
type Merge struct {
	API            ghapi.API
	Repo           string
	Number         int
	Head, Default  string
	Owner, Release string
	Pause          func(ctx context.Context, d time.Duration) error
}

// Merged is what a merge did: Log, the line for the run's log, and Status,
// the comment's new status line, none when the pull request is another
// run's to merge.
type Merged struct {
	Log, Status string
}

// Refusal is a merge that didn't happen: Title and Detail say why in the
// run's log, Status in the comment.
type Refusal struct {
	Title, Detail, Status string
}

func (r Refusal) Error() string {
	return r.Title + ": " + r.Detail
}

// Annotation is the workflow command that says why in the run's log.
func (r Refusal) Annotation() string {
	return ghactions.Command("error", r.Title, r.Detail)
}

// WHY: the 2026-03-10 API version is the asynchronous merge's.
const mergeAPI = "2026-03-10"

// WHY: GitHub merges within seconds, or queues the merge; five minutes
// without either is a merge stuck.
const (
	mergeReads = 60
	mergePause = 5 * time.Second
)

type pull struct {
	State  string `json:"state"`
	Merged bool   `json:"merged"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Head   struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
}

// Land merges the pull request, unless it merged already or moved on since
// the run's commit, whose own run merges it then. Only GitHub's answer
// decides: a merge it refuses, gives nothing to follow of, or leaves
// pending is a Refusal, and an error from GitHub stops here, so neither
// ever stands for a merge.
func (m Merge) Land(ctx context.Context) (Merged, error) {
	var pr pull
	if err := m.get(ctx, fmt.Sprintf("repos/%s/pulls/%d", m.Repo, m.Number), &pr); err != nil {
		return Merged{}, err
	}
	switch {
	case pr.State == "closed" && pr.Merged:
		return Merged{Log: "already merged"}, nil
	case pr.State != "open" || pr.Merged || pr.Head.SHA != m.Head:
		return Merged{Log: fmt.Sprintf("pull request #%d moved on (%s %t %s): its own run merges it", m.Number, pr.State, pr.Merged, pr.Head.SHA)}, nil
	case m.Release == "":
		return Merged{}, Refusal{"Rumblestrip named no release", "the review sheet's job named no release of Rumblestrip for the merge commit: its image's rumblestrip records no commit", "❌ Rumblestrip named no release for the merge commit: its image records no commit."}
	}
	message, err := m.message(ctx, pr.Body)
	if err != nil {
		return Merged{}, err
	}
	next, err := m.next(ctx, pr.Head.Ref)
	if err != nil {
		return Merged{}, err
	}
	uuid, err := m.start(ctx, pr.Title, message)
	if err != nil {
		return m.unstarted(ctx, err, next)
	}
	return m.follow(ctx, uuid, next)
}

// WHY: path is read in the asynchronous merge's API version.
func (m Merge) get(ctx context.Context, path string, v any) error {
	return m.read(ctx, ghapi.Request{Method: http.MethodGet, Path: path, Version: mergeAPI}, v)
}

func (m Merge) read(ctx context.Context, r ghapi.Request, v any) error {
	out, err := m.API.Call(ctx, r)
	if err != nil {
		return fmt.Errorf("ci: %w", err)
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("ci: read %s: %w", r.Path, err)
	}
	return nil
}

// WHY: the commit says why the change is made, not how the agent got
// there: the pull request's description, less Rumblestrip's line, then the
// owner as co-author, by the address GitHub gives their account, and the
// Rumblestrip that merged it.
func (m Merge) message(ctx context.Context, body string) (string, error) {
	var owner struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := m.get(ctx, "users/"+url.PathEscape(m.Owner), &owner); err != nil {
		return "", err
	}
	var kept []string
	for line := range strings.Lines(strings.ReplaceAll(body, "\r", "")) {
		if !strings.Contains(line, "Built with [Rumblestrip](") {
			kept = append(kept, line)
		}
	}
	trailer := fmt.Sprintf("\n\nCo-authored-by: %s <%d+%s@users.noreply.github.com>\nBuilt-with: Rumblestrip %s <%s>", m.Owner, owner.ID, owner.Login, m.Release, review.Repository)
	return strings.TrimLeft(strings.TrimRight(strings.Join(kept, ""), "\n")+trailer, "\n"), nil
}

// WHY: the pull requests on this one's branch are the next in its stack,
// which GitHub moves onto the default branch once this one merged.
func (m Merge) next(ctx context.Context, branch string) (string, error) {
	var prs []struct {
		Number int `json:"number"`
	}
	if err := m.get(ctx, fmt.Sprintf("repos/%s/pulls?state=open&base=%s", m.Repo, url.QueryEscape(branch)), &prs); err != nil {
		return "", err
	}
	var numbers []string
	for _, pr := range prs {
		numbers = append(numbers, fmt.Sprintf("#%d", pr.Number))
	}
	return strings.Join(numbers, ", "), nil
}

// WHY: the merge is sent once: GitHub may have merged it though it answered
// a 5xx, and unstarted reads whether it did.
func (m Merge) start(ctx context.Context, title, message string) (string, error) {
	body, err := json.Marshal(map[string]string{"merge_method": "squash", "sha": m.Head, "commit_title": fmt.Sprintf("%s (#%d)", title, m.Number), "commit_message": message})
	if err != nil {
		return "", fmt.Errorf("ci: %w", err)
	}
	out, err := m.API.Call(ctx, ghapi.Request{Method: http.MethodPut, Path: fmt.Sprintf("repos/%s/pulls/%d/merge-async", m.Repo, m.Number), Version: mergeAPI, Body: body, Repeat: ghapi.Once})
	if err != nil {
		return "", err
	}
	var started struct {
		Details struct {
			UUID string `json:"uuid"`
		} `json:"details"`
	}
	if err := json.Unmarshal(out, &started); err != nil || started.Details.UUID == "" {
		return "", noMerge{out}
	}
	return started.Details.UUID, nil
}

// WHY: an answer to the merge that names no merge to follow.
type noMerge struct{ answer []byte }

func (n noMerge) Error() string {
	return fmt.Sprintf("GitHub's answer names no merge: %s", n.answer)
}

// WHY: a merge that didn't start may have merged all the same: the pull
// request, read again, says so. Otherwise GitHub's 4xx refused it; a 5xx,
// or no answer, says nothing of it, and Merge runs again.
func (m Merge) unstarted(ctx context.Context, err error, next string) (Merged, error) {
	var pr pull
	if rerr := m.get(ctx, fmt.Sprintf("repos/%s/pulls/%d", m.Repo, m.Number), &pr); rerr != nil {
		return Merged{}, errors.Join(err, rerr)
	}
	if pr.Merged {
		return m.settled(ctx, asyncMerge{Status: "merged"}, next)
	}
	if _, ok := errors.AsType[noMerge](err); ok {
		return Merged{}, Refusal{"GitHub gave no merge to follow", fmt.Sprintf("the merge of #%d: %v", m.Number, err), "❌ GitHub gave no merge to follow: " + m.then(ctx)}
	}
	if e, ok := errors.AsType[*ghapi.HTTPError](err); ok && e.Status >= 400 && e.Status < 500 {
		why := refused(err)
		return Merged{}, Refusal{"GitHub refused the merge", why, "❌ GitHub refused the merge: " + why}
	}
	return Merged{}, fmt.Errorf("ci: GitHub gave no answer to the merge of #%d, which hasn't merged: re-run the Merge job: %w", m.Number, err)
}

// WHY: a repository whose default branch takes a merge queue may hold the
// pull request in it; any other, or one whose rules can't be read, runs
// Merge again.
func (m Merge) then(ctx context.Context) string {
	var rules []rule
	err := m.read(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/rules/branches/%s", m.Repo, url.PathEscape(m.Default))}, &rules)
	if err == nil && slices.ContainsFunc(rules, func(r rule) bool { return r.Type == "merge_queue" }) {
		return "the repository's merge queue holds it."
	}
	return "re-run the Merge job."
}

// WHY: a rule of the branch, as GitHub lists those in force.
type rule struct {
	Type string `json:"type"`
}

// WHY: GitHub says why it refused in its answer's message, which gh prints
// after its own line; the first line stands for it otherwise.
func refused(err error) string {
	e, ok := errors.AsType[*ghapi.HTTPError](err)
	if !ok {
		return err.Error()
	}
	var answer struct {
		Message string `json:"message"`
	}
	if i := strings.Index(e.Message, "{"); i >= 0 && json.Unmarshal([]byte(e.Message[i:]), &answer) == nil && answer.Message != "" {
		return answer.Message
	}
	first, _, _ := strings.Cut(e.Message, "\n")
	return first
}

// WHY: the merge commit is the default API version's alone.
func (m Merge) follow(ctx context.Context, uuid, next string) (Merged, error) {
	pause := m.Pause
	if pause == nil {
		pause = ghapi.Sleep
	}
	for range mergeReads {
		var got asyncMerge
		if err := m.get(ctx, fmt.Sprintf("repos/%s/pulls/%d/merge-async/%s", m.Repo, m.Number, url.PathEscape(uuid)), &got); err != nil {
			return Merged{}, err
		}
		if done, err := m.settled(ctx, got, next); done.Log != "" || err != nil {
			return done, err
		}
		if err := pause(ctx, mergePause); err != nil {
			return Merged{}, err
		}
	}
	return Merged{}, Refusal{"The merge is still pending", fmt.Sprintf("the merge of #%d is still pending after five minutes", m.Number), "❌ The merge is still pending after five minutes: re-run the Merge job."}
}

// WHY: an asynchronous merge as GitHub gives it: its status, and why
// when it failed.
type asyncMerge struct {
	Status  string `json:"status"`
	Details struct {
		Message string `json:"message"`
	} `json:"details"`
}

func (m Merge) settled(ctx context.Context, got asyncMerge, next string) (Merged, error) {
	status, message := got.Status, got.Details.Message
	switch status {
	case "merged":
		var pr struct {
			SHA string `json:"merge_commit_sha"`
		}
		if err := m.read(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/pulls/%d", m.Repo, m.Number)}, &pr); err != nil {
			return Merged{}, err
		}
		line := fmt.Sprintf("✅ Merged into `%s` as %s.", m.Default, pr.SHA)
		if next != "" {
			line += " Next in the stack: " + next + "."
		}
		return Merged{Log: strings.TrimSpace(status + " " + message), Status: line}, nil
	case "enqueued":
		return Merged{Log: strings.TrimSpace(status + " " + message), Status: "⏳ In the merge queue."}, nil
	case "failed":
		return Merged{}, Refusal{"GitHub refused the merge", message, "❌ GitHub refused the merge: " + message}
	}
	return Merged{}, nil
}
