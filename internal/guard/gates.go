package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// GatesFile is where a repository's owner turns gates off, each with why:
// {"off": {"<gate id>": "<why>"}} (ADR 11). It is part of the harness, so
// a change to it waits for the owner's approval.
const GatesFile = ".rumblestrip/gates.json"

const gatesWhy = "the owner chooses which checks judge the app, so they approve it before merge, and it takes effect once merged"

// WHY: the owner approves which gates judge the app, and reads the sheet,
// not the file: it says which gate goes off or back on, and the reason the
// file gives. A change that moves no gate, or a file that isn't JSON, names
// none, and keeps the harness's line.
func gateChanges(ctx context.Context, dir string, d Diff) ([]Finding, error) {
	i := slices.IndexFunc(d.Files, func(f File) bool { return f.Path == GatesFile || f.OldPath == GatesFile })
	if i < 0 {
		return nil, nil
	}
	before, err := GatesAt(ctx, dir, d.Base)
	var after map[string]string
	if err == nil {
		after, err = GatesIn(dir)
	}
	if errors.Is(err, errNotJSON) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return movedGates(d.Files[i], before, after), nil
}

func isGatesLine(f Finding) bool {
	return f.Rule == "protected-harness" && f.File == GatesFile
}

// WHY: a gate the file turns off it names with why; one it no longer
// names turns back on.
func movedGates(f File, before, after map[string]string) []Finding {
	all := map[string]string{}
	maps.Copy(all, before)
	maps.Copy(all, after)
	var out []Finding
	for _, id := range slices.Sorted(maps.Keys(all)) {
		was, wasOff := before[id]
		why, off := after[id]
		var subject string
		switch {
		case off && !wasOff:
			subject = "the " + CodeSpan(id) + " check turns off, because " + CodeSpan(why)
		case wasOff && !off:
			subject = "the " + CodeSpan(id) + " check turns back on"
		case why != was:
			subject = "the " + CodeSpan(id) + " check stays off, now because " + CodeSpan(why)
		default:
			continue
		}
		out = append(out, Finding{Rule: "protected-gates", Criterion: "T2", File: GatesFile, Line: gateLine(f, id, off), Subject: subject, Fix: gatesWhy})
	}
	return out
}

// WHY: the owner reads the change's words on the sheet, which is Markdown:
// in a code span, a mention, a link or an HTML comment stays text. Its
// fence is longer than any run of backticks inside, and a line break,
// or any control character, becomes a space; the words stop at 300 runes.
func CodeSpan(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	run, longest := 0, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}

func gateLine(f File, id string, off bool) int {
	if !off || f.Path != GatesFile {
		return 0
	}
	for _, l := range f.Added {
		if strings.Contains(l.Text, `"`+id+`"`) {
			return l.N
		}
	}
	return 0
}

// WHY: the merge base's file is what the change starts from: a gate main
// turned off since stays off, merged or not.
func GatesAt(ctx context.Context, dir, base string) (map[string]string, error) {
	listed, err := git.Run(ctx, dir, "ls-tree", "--name-only", base, "--", GatesFile)
	if err != nil || strings.TrimSpace(listed) == "" {
		return nil, err
	}
	data, err := git.Run(ctx, dir, "show", base+":./"+GatesFile)
	if err != nil {
		return nil, err
	}
	return parseGates([]byte(data))
}

func GatesIn(dir string) (map[string]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	data, err := root.ReadFile(filepath.FromSlash(GatesFile))
	err = errors.Join(err, root.Close())
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", GatesFile, err)
	}
	return parseGates(data)
}

// WHY: a file that isn't JSON fails every gate, through check, and tells
// the sheet nothing: no gate can be named as moved.
var errNotJSON = errors.New(GatesFile + " isn't JSON")

func parseGates(data []byte) (map[string]string, error) {
	var f struct {
		Off map[string]string `json:"off"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%w: %w", errNotJSON, err)
	}
	return f.Off, nil
}
