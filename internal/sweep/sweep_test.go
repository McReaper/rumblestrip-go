package sweep_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/sweep"
	"github.com/google/go-cmp/cmp"
)

const main = `package main

import (
	"fmt"

	"example.com/app/internal/notes"
)

func main() {
	fmt.Println(notes.Add("a title"))
}
`

// WHY: the contract exports for other packages, and the domain's rule is
// called from it.
const contract = `package notes

import (
	"example.com/app/internal/notes/internal/add"
	"example.com/app/internal/notes/internal/domain"
)

func Add(title string) string {
	if _, err := domain.ParseTitle(title); err != nil {
		return err.Error()
	}
	return add.Run(add.Form{Title: title}).String()
}

func Remove(id string) string { return id }
`

const domainRule = `package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

func ParseTitle(s string) (string, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return "", errors.New("the title is empty")
	}
	if n := utf8.RuneCountInString(t); n > 80 {
		return "", fmt.Errorf("the title has %d characters, the limit is %d", n, 80)
	}
	if strings.ContainsAny(t, "/\\") {
		return "", errors.New("the title names a path")
	}
	return t, nil
}
`

const slice = `package add

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"
)

const PageSize = 20

type Form struct{ Title string }

type Note string

func (n Note) String() string { return string(n) }

type saver interface{ Save(Note) }

type store struct{}

func (store) Save(Note) {}

func Run(f Form) Note {
	slog.Info("note saved")
	var s saver = store{}
	t, err := checkTitle(f.Title)
	if err != nil {
		return Note(err.Error())
	}
	n := Note(strings.Repeat(t, PageSize/20))
	s.Save(n)
	logged()
	synced()
	return n
}

func logged() { slog.Info("note saved") }

func Lines() int { return PageSize }

func checkTitle(s string) (string, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return "", errors.New("the title is empty")
	}
	if n := utf8.RuneCountInString(t); n > 80 {
		return "", fmt.Errorf("the title has %d characters, the limit is %d", n, 80)
	}
	if strings.ContainsAny(t, "/\\") {
		return "", errors.New("the title names a path")
	}
	return t, nil
}
`

func module() map[string]string {
	synced := "package add\n\nimport \"log/slog\"\n\nfunc synced() { slog.Info(\"notes synced\") }\n"
	return map[string]string{
		"go.mod":                  "module example.com/app\n\ngo 1.25\n",
		"cmd/app/main.go":         main,
		"internal/notes/notes.go": contract,
		"internal/notes/internal/domain/title.go":     domainRule,
		"internal/notes/internal/add/add.go":          slice,
		"internal/notes/internal/add/add_test.go":     "package add\n\nimport \"testing\"\n\nfunc TestLines(t *testing.T) {\n\tif Lines() != 20 {\n\t\tt.Error(\"Lines\")\n\t}\n}\n",
		"internal/notes/internal/add/sync_linux.go":   synced,
		"internal/notes/internal/add/sync_windows.go": synced,
		"pkg/slug/slug.go":                            "package slug\n\nfunc Make(s string) string { return s }\n",
	}
}

// WHY: what only the whole module shows, on every system it is built for:
// a name only tests reach in an internal package, a name a module's
// inside exports for its own package alone, a log message written twice
// in one system's build, and a domain rule copied outside the domain. A
// method an interface or the standard library calls is reached, a name an
// exported declaration mentions is the package's API, a library exports
// for programs this module never sees, and a message in a Linux file and
// in a Windows one is written once in each build.
func TestSweepFindsWhatOnlyTheWholeModuleShows(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, module())
	fs, err := sweep.Check(dir, []string{"linux", "windows"})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(fs))
	for _, f := range fs {
		rel, _ := files.Rel(dir, f.File)
		got = append(got, f.Rule+" "+rel+":"+strconv.Itoa(f.Line)+" "+f.Message)
	}
	want := []string{
		"only-tests internal/notes/internal/add/add.go:41 M5: add.Lines is reached by tests only, or by nothing: delete it, and its tests with it (the owner approves the test change)",
		"only-tests internal/notes/notes.go:15 M5: notes.Remove is reached by tests only, or by nothing: delete it, and its tests with it (the owner approves the test change)",
		"over-exported internal/notes/internal/add/add.go:11 M5: add.PageSize is exported but only its own package uses it: unexport it, so nothing outside comes to depend on it",
		"duplicate-log-message internal/notes/internal/add/add.go:26 M7: the log message \"note saved\" is written in 2 places: give each one its own message, so a log line points to one place",
		"duplicate-log-message internal/notes/internal/add/add.go:39 M7: the log message \"note saved\" is written in 2 places: give each one its own message, so a log line points to one place",
		"domain-copy internal/notes/internal/add/add.go:43 M4: lines 43-55 copy internal/notes/internal/domain/title.go:10-22, a rule of the domain: call the domain, the one home of its rules",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

// WHY: a module that doesn't load can't be swept: the check fails, rather
// than passing what it couldn't read.
func TestSweepFailsOnAModuleThatDoesntLoad(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"go.mod": "module example.com/app\n\ngo 1.25\n", "a/a.go": "package a\n\nfunc F() int { return missing }\n"})
	if fs, err := sweep.Check(dir, []string{"linux"}); err == nil {
		t.Errorf("Check = %v, nil; want an error", fs)
	}
	if fs, err := sweep.Check(dir, nil); err == nil {
		t.Errorf("Check with no system = %v, nil; want an error", fs)
	}
}

func writeTree(t *testing.T, dir string, tree map[string]string) {
	t.Helper()
	for name, content := range tree {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
