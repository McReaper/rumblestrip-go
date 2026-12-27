package proof_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// WHY: a case changes the live template, never a copy of one: a copy is
// kept in step by nothing, and the template moves under it. A patch names
// the lines it changes and the lines around them, which the template must
// hold once, so a template that moved under a case fails it loudly.
func applyPatch(target, patch string) (string, error) {
	hunks, err := parseHunks(patch)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSuffix(target, "\n"), "\n")
	for i, h := range hunks {
		if lines, err = applyHunk(lines, h); err != nil {
			return "", fmt.Errorf("hunk %d: %w", i+1, err)
		}
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// WHY: what comes before the first @@ says what the patch is for.
func parseHunks(patch string) ([][]string, error) {
	var hunks [][]string
	for line := range strings.Lines(patch) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "@@"):
			hunks = append(hunks, nil)
		case len(hunks) == 0:
		case line == "" || strings.ContainsAny(line[:1], " -+"):
			hunks[len(hunks)-1] = append(hunks[len(hunks)-1], line)
		default:
			return nil, fmt.Errorf("%q starts with none of ' ', '-' and '+'", line)
		}
	}
	if len(hunks) == 0 {
		return nil, errors.New("no hunk: each starts with a line that starts with @@")
	}
	for i, h := range hunks {
		var err error
		if hunks[i], err = endHunk(h); err != nil {
			return nil, fmt.Errorf("hunk %d: %w", i+1, err)
		}
	}
	return hunks, nil
}

// WHY: an empty line in a hunk is an empty line it keeps, as editors strip
// the space, unless only empty lines follow it: those part the hunks.
func endHunk(h []string) ([]string, error) {
	for len(h) > 0 && h[len(h)-1] == "" {
		h = h[:len(h)-1]
	}
	changes := false
	for i, l := range h {
		if l == "" {
			h[i] = " "
		}
		changes = changes || h[i][0] != ' '
	}
	if !changes {
		return nil, errors.New("it changes nothing: no line starts with '-' or '+'")
	}
	return h, nil
}

// WHY: a hunk that keeps and removes no line adds its lines at the end,
// where nothing the template holds can move under them.
func applyHunk(lines, hunk []string) ([]string, error) {
	var old []string
	for _, l := range hunk {
		if l[0] != '+' {
			old = append(old, l[1:])
		}
	}
	at := len(lines)
	if len(old) > 0 {
		var err error
		if at, err = findOnce(lines, old); err != nil {
			return nil, err
		}
	}
	out := slices.Clone(lines[:at])
	for _, l := range hunk {
		switch l[0] {
		case ' ':
			out = append(out, lines[at])
			at++
		case '-':
			at++
		default:
			out = append(out, l[1:])
		}
	}
	return append(out, lines[at:]...), nil
}

func findOnce(lines, old []string) (int, error) {
	var found []int
	for i := 0; i+len(old) <= len(lines); i++ {
		if linesMatch(lines[i:i+len(old)], old) {
			found = append(found, i+1)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("the lines it keeps and removes are at lines %v of the file, want them once:\n%s", found, strings.Join(old, "\n"))
	}
	return found[0] - 1, nil
}

func linesMatch(got, want []string) bool {
	for i := range want {
		if !lineMatches(got[i], want[i]) {
			return false
		}
	}
	return true
}

// WHY: "..." in a line a hunk keeps or removes stands for any text: a
// date or a version the template moves. It needs no escape: any text
// holds "..." itself too.
func lineMatches(got, want string) bool {
	if !strings.Contains(want, "...") {
		return got == want
	}
	parts := strings.Split(want, "...")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$").MatchString(got)
}

// WHY: Renovate moves the template's versions and toolchain, so a go.mod
// patch's lines take them before they are looked for, and the lines it
// adds hold them too: see alignGoMod.
func (c trialCase) patched(t *testing.T, rel string, base []byte) []byte {
	t.Helper()
	patch := readFile(t, filepath.Join(c.dir, filepath.FromSlash(rel)+".patch"))
	if rel == "go.mod" {
		align := goModAligner(t)
		var b strings.Builder
		for line := range strings.Lines(patch) {
			if line != "" && strings.ContainsAny(line[:1], " -+") {
				line = line[:1] + align(line[1:])
			}
			b.WriteString(line)
		}
		patch = b.String()
	}
	out, err := applyPatch(string(base), patch)
	if err != nil {
		t.Fatalf("case %s: %s.patch: %v", c.name, rel, err)
	}
	return []byte(out)
}

// WHY: a want names the line of a file the case changes by a text the line
// holds, not by its number, which moves with the template. A line the case
// removes is the template's.
func (c trialCase) resolve(t *testing.T, w want) want {
	t.Helper()
	for _, text := range []string{c.fileText(t, w.file), templateText(t, w.file)} {
		at := linesHolding(text, w.marker)
		if len(at) > 1 {
			t.Fatalf("case %s: %q is on lines %v of %s, want one", c.name, w.marker, at, w.file)
		}
		if len(at) == 1 {
			w.line = at[0]
			return w
		}
	}
	t.Fatalf("case %s: no line of %s holds %q", c.name, w.file, w.marker)
	return w
}

func linesHolding(text, marker string) []int {
	var at []int
	for i, line := range strings.Split(text, "\n") {
		if strings.Contains(line, marker) {
			at = append(at, i+1)
		}
	}
	return at
}

// WHY: the file as the case alone leaves it: its own, the template's with
// the case's patch, or the template's.
func (c trialCase) fileText(t *testing.T, rel string) string {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(c.dir, filepath.FromSlash(rel))); err == nil {
		return string(data)
	}
	base := templateText(t, rel)
	if _, err := os.Stat(filepath.Join(c.dir, filepath.FromSlash(rel)+".patch")); err == nil {
		return string(c.patched(t, rel, []byte(base)))
	}
	return base
}

func templateText(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cleanDir, filepath.FromSlash(rel)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func TestAPatchChangesTheLinesItFindsOnce(t *testing.T) {
	parallel(t)
	target := "a\nb\n{\"reread\":\"2026-11-15\"}\nb\n"
	for _, c := range []struct{ patch, want string }{
		{"@@\n a\n-b\n+B\n", "a\nB\n{\"reread\":\"2026-11-15\"}\nb\n"},
		{"@@\n-{\"reread\":\"...\"}\n+{\"reread\":\"2027-01-01\"}\n", "a\nb\n{\"reread\":\"2027-01-01\"}\nb\n"},
		{"note\n@@ -4 +4,2 @@\n+c\n+\n\n\n", "a\nb\n{\"reread\":\"2026-11-15\"}\nb\nc\n\n"},
	} {
		if got, err := applyPatch(target, c.patch); err != nil || got != c.want {
			t.Errorf("patch %q: %q, %v; want %q", c.patch, got, err, c.want)
		}
	}
	for _, patch := range []string{"@@\n-b\n+B\n", "@@\n-c\n", "@@\n*a\n", "a\n", "@@\n a\n\n"} {
		if got, err := applyPatch(target, patch); err == nil {
			t.Errorf("patch %q: %q, want an error", patch, got)
		}
	}
}

// WHY: a copy of a template file is kept in step by nothing, so a case
// patches it instead. A case's go.sum is no copy: it holds only the lines
// of what the case pins, added to the template's.
func TestNoCaseCopiesATemplateFile(t *testing.T) {
	parallel(t)
	for _, c := range loadCases(t) {
		for _, rel := range caseFiles(t, c) {
			if _, err := os.Stat(filepath.Join(cleanDir, filepath.FromSlash(rel))); err == nil && rel != "go.sum" {
				t.Errorf("case %s replaces template/%s whole: write %s.patch, so the case follows the template", c.name, rel, rel)
			}
		}
	}
}

func caseFiles(t *testing.T, c trialCase) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(c.dir, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatalf("case %s: %v", c.name, err)
	}
	return files
}
