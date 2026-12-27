package capslock_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/capslock"
	"github.com/google/go-cmp/cmp"
)

const module = "example.com/app"

// WHY: the fake capslock keeps the capability map it is given in
// <system>.map of FAKE_CAPSLOCK, and each output it gives in
// <system>.runs, then prints, for the system -goos names
// and the output -output names, <system>.<output> of FAKE_CAPSLOCK: an
// empty graph when only the JSON is there, or else <system>.err on stderr,
// and exits 1. chmod makes it executable, as the proofs' fake gh is: gosec
// holds Go's own file modes to 0600.
const fakeCapslock = `#!/bin/sh
[ "$7" = -capability_map ] && cat "$8" > "$FAKE_CAPSLOCK/$2.map"
echo "$6" >> "$FAKE_CAPSLOCK/$2.runs"
if [ -f "$FAKE_CAPSLOCK/$2.$6" ]; then
	cat "$FAKE_CAPSLOCK/$2.$6"
	exit 0
fi
if [ "$6" = graph ] && [ -f "$FAKE_CAPSLOCK/$2.json" ]; then
	printf 'digraph {\n}\n'
	exit 0
fi
cat "$FAKE_CAPSLOCK/$2.err" >&2
exit 1
`

func fakeAnswers(t *testing.T, answers map[string]string) {
	t.Helper()
	bin, data := t.TempDir(), t.TempDir()
	write(t, filepath.Join(bin, "capslock"), fakeCapslock)
	if msg, err := exec.CommandContext(t.Context(), "chmod", "u+x", filepath.Join(bin, "capslock")).CombinedOutput(); err != nil {
		t.Fatalf("chmod: %v\n%s", err, msg)
	}
	for name, content := range answers {
		write(t, filepath.Join(data, name), content)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_CAPSLOCK", data)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// WHY: a package's own power is the first call that leaves it for a
// package outside the module, at that call's line; one inherited from
// another package of the module, SAFE or a package outside the module is
// none. A path with no call is the package's own code's power, at no line.
// Each package has each power once, at the first call in sorted order, on
// any system. No path comes back into the module: capslock writes no
// graph. The module's root package
// has its own too, at ".".
func TestOwnKeepsEachPackagesOwnPowersOnceAtTheirFirstCall(t *testing.T) {
	fakeAnswers(t, map[string]string{
		"linux.json": `{"capabilityInfo": [
			{"packageDir": "example.com/app/internal/store", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/store"},
				{"package": "os", "site": {"filename": "store.go", "line": "40"}}]},
			{"packageDir": "example.com/app/internal/store", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/store"},
				{"package": "os", "site": {"filename": "store.go", "line": "12"}}]},
			{"packageDir": "example.com/app/internal/store", "capabilityName": "EXEC", "path": [
				{"package": "example.com/app/internal/store"},
				{"package": "example.com/app/internal/store", "site": {"filename": "store.go", "line": "3"}},
				{"package": "os/exec", "site": {"filename": "run.go", "line": "20"}}]},
			{"packageDir": "example.com/app/internal/add", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/add"},
				{"package": "example.com/app/internal/store", "site": {"filename": "add.go", "line": "5"}},
				{"package": "os", "site": {"filename": "store.go", "line": "12"}}]},
			{"packageDir": "example.com/app/internal/add", "capabilityName": "SAFE", "path": [
				{"package": "example.com/app/internal/add"},
				{"package": "strings", "site": {"filename": "add.go", "line": "8"}}]},
			{"packageDir": "example.com/other/net", "capabilityName": "NETWORK", "path": [
				{"package": "example.com/other/net"},
				{"package": "net", "site": {"filename": "net.go", "line": "1"}}]},
			{"packageDir": "example.com/app/internal/config", "capabilityName": "ENV", "path": [
				{"package": "example.com/app/internal/config"}]},
			{"packageDir": "example.com/app/internal/web", "capabilityName": "NETWORK", "path": [
				{"package": "example.com/app/internal/web"},
				{"package": "golang.org/x/net/http2", "site": {"filename": "", "line": ""}}]},
			{"packageDir": "example.com/app", "capabilityName": "FILES", "path": [
				{"package": "example.com/app"},
				{"package": "os", "site": {"filename": "main.go", "line": "6"}}]},
			{"packageDir": "example.com/app", "capabilityName": "EXEC", "path": [
				{"package": "example.com/app"},
				{"package": "example.com/app/internal/store", "site": {"filename": "main.go", "line": "9"}},
				{"package": "os/exec", "site": {"filename": "run.go", "line": "20"}}]}]}`,
		"windows.json": `{"capabilityInfo": [
			{"packageDir": "example.com/app/internal/store", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/store"},
				{"package": "os", "site": {"filename": "store_windows.go", "line": "9"}}]},
			{"packageDir": "example.com/app/internal/store", "capabilityName": "SYSTEM_CALLS", "path": [
				{"package": "example.com/app/internal/store"},
				{"package": "golang.org/x/sys/windows", "site": {"filename": "store_windows.go", "line": "7"}}]}]}`,
	})
	got, err := capslock.Own(t.Context(), capslock.Program{Dir: t.TempDir(), Module: module, Systems: []string{"linux", "windows"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []capslock.Capability{
		{Dir: ".", Name: "FILES", File: "main.go", Line: 6, Via: "os"},
		{Dir: "internal/config", Name: "ENV", File: "internal/config"},
		{Dir: "internal/store", Name: "EXEC", File: "internal/store/run.go", Line: 20, Via: "os/exec"},
		{Dir: "internal/store", Name: "FILES", File: "internal/store/store.go", Line: 12, Via: "os"},
		{Dir: "internal/store", Name: "SYSTEM_CALLS", File: "internal/store/store_windows.go", Line: 7, Via: "golang.org/x/sys/windows"},
		{Dir: "internal/web", Name: "NETWORK", File: "internal/web", Line: 0, Via: "golang.org/x/net/http2"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Own (-want +got):\n%s", diff)
	}
	if runs, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_CAPSLOCK"), "linux.runs")); err != nil || string(runs) != "json\n" {
		t.Errorf("capslock ran for %q, %v; want its json alone", runs, err)
	}
}

// WHY: capslock lists every package's errors in no set order, under the
// module's absolute path: the owner reads the first compile error, from
// the module's root, or the one that says the module needs a newer Go,
// which explains them all, or capslock's own words when it names none,
// less its log of the map it read.
func TestOwnSaysWhyCapslockCantReadTheModule(t *testing.T) {
	dir := t.TempDir()
	at := dir + string(filepath.Separator)
	for _, c := range []struct{ stderr, want string }{
		{
			at + "internal/store/store.go:3:2: undefined: x\n\tdetails\n" + at + "internal/add/add.go:9:1: missing return\n",
			"internal/add/add.go:9:1: missing return",
		},
		{
			at + "internal/add/add.go:9:1: missing return\n" + at + "go.mod:3:1: go.mod requires newer Go version go1.99 (running go1.26)\n",
			"go.mod:3:1: go.mod requires newer Go version go1.99 (running go1.26)",
		},
		{"2026/12/27 13:04:03 Using custom capability map \"/dev/stdin\"\n  capslock: no packages to analyse  \n", "capslock: no packages to analyse"},
	} {
		fakeAnswers(t, map[string]string{"linux.err": c.stderr})
		caps, err := capslock.Own(t.Context(), capslock.Program{Dir: dir, Module: module, Systems: []string{"linux"}})
		u, ok := errors.AsType[*capslock.Unreadable](err)
		if !ok || u.Reason != c.want {
			t.Errorf("Own with capslock saying %q = %v, %v; want it unreadable because %q", c.stderr, caps, err, c.want)
		}
	}
}

// WHY: a path that leaves the package through the standard library and
// comes back into the module, through a loop body or a callback, is that
// code's power, which its own path reports: capslock links every loop body
// over strings to every iterator over strings, the package's or not.
// capslock reads safe.cm, the standard library's functions whose reported
// powers are known false.
func TestOwnLeavesAPowerThatComesBackIntoTheModuleToItsCode(t *testing.T) {
	fakeAnswers(t, map[string]string{"linux.json": `{"capabilityInfo": [
		{"packageDir": "example.com/app/internal/count", "capabilityName": "FILES", "path": [
			{"package": "example.com/app/internal/count"},
			{"package": "strings", "site": {"filename": "", "line": ""}},
			{"package": "example.com/app/internal/store"},
			{"package": "os", "site": {"filename": "store.go", "line": "12"}}]},
		{"packageDir": "example.com/app/internal/count", "capabilityName": "NETWORK", "path": [
			{"package": "example.com/app/internal/count"},
			{"package": "slices", "site": {"filename": "count.go", "line": "12"}},
			{"package": "example.com/app/internal/count"},
			{"package": "net", "site": {"filename": "count.go", "line": "20"}}]},
		{"packageDir": "example.com/app/internal/count", "capabilityName": "NETWORK", "path": [
			{"package": "example.com/app/internal/count"},
			{"package": "net", "site": {"filename": "count.go", "line": "20"}}]}]}`})
	dir := t.TempDir()
	got, err := capslock.Own(t.Context(), capslock.Program{Dir: dir, Module: module, Systems: []string{"linux"}})
	want := []capslock.Capability{{Dir: "internal/count", Name: "NETWORK", File: "internal/count/count.go", Line: 20, Via: "net"}}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Own = %v (-want +got):\n%s", err, diff)
	}
	given, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_CAPSLOCK"), "linux.map"))
	safe, serr := os.ReadFile("safe.cm")
	if err != nil || serr != nil || string(given) != string(safe) || !strings.Contains(string(safe), "func (*strings.Replacer).Replace CAPABILITY_SAFE") {
		t.Errorf("capslock read the map %q, %v; want safe.cm, %v", given, err, serr)
	}
}

// WHY: capslock's json gives one path a function and power, the shortest,
// which may come back into the module while a longer one never does: the
// graph holds every path. A power only the graph shows stands at the
// package's directory, line 0. Each system's graph is read alone: a call
// one makes and a call the other makes join in no path. A name holding a
// struct tag keeps its backslashes. Only a package and power whose path
// comes back read the graph: the list reaches the network through store
// alone, and gains nothing, and raw holds its power by its own code.
func TestOwnKeepsAPowerALongerPathBringsWithoutComingBack(t *testing.T) {
	fakeAnswers(t, map[string]string{
		"linux.json": `{"capabilityInfo": [
			{"packageDir": "example.com/app/internal/page", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/page"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "os", "site": {"filename": "backup.go", "line": "16"}}]},
			{"packageDir": "example.com/app/internal/backup", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/backup"},
				{"package": "os", "site": {"filename": "backup.go", "line": "16"}}]},
			{"packageDir": "example.com/app", "capabilityName": "NETWORK", "path": [
				{"package": "example.com/app"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "net", "site": {"filename": "backup.go", "line": "30"}}]},
			{"packageDir": "example.com/app/internal/fetch", "capabilityName": "NETWORK", "path": [
				{"package": "example.com/app/internal/fetch"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "net", "site": {"filename": "backup.go", "line": "30"}}]},
			{"packageDir": "example.com/app/internal/store", "capabilityName": "FILES", "path": [
				{"package": "example.com/app/internal/store"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "net", "site": {"filename": "backup.go", "line": "30"}}]},
			{"packageDir": "example.com/app/internal/mixed", "capabilityName": "EXEC", "path": [
				{"package": "example.com/app/internal/mixed"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "net", "site": {"filename": "backup.go", "line": "30"}}]},
			{"packageDir": "example.com/app/internal/list", "capabilityName": "NETWORK", "path": [
				{"package": "example.com/app/internal/list"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "net", "site": {"filename": "backup.go", "line": "30"}}]},
			{"packageDir": "example.com/app/internal/raw", "capabilityName": "UNSAFE_POINTER", "path": [
				{"package": "example.com/app/internal/raw"}]}]}`,
		"linux.graph": `digraph {
	"example.com/app/internal/page.Layout" -> "strings.Lines$1"
	"strings.Lines$1" -> "example.com/app/internal/backup.Read$1"
	"example.com/app/internal/backup.Read$1" -> "os.ReadFile"
	"os.ReadFile" -> "FILES"
	"example.com/app/internal/page.Layout" -> "text/template.ParseFiles"
	"text/template.ParseFiles" -> "(*text/template.Template).parseFiles[string]"
	"(*text/template.Template).parseFiles[string]" -> "os.ReadFile"
	"(*example.com/app/internal/list.T).Load" -> "(*example.com/app/internal/store.S).Get"
	"(*example.com/app/internal/store.S).Get" -> "(struct{io.Reader; io.Closer}).Close"
	"(struct{io.Reader; io.Closer}).Close" -> "FILES"
	"example.com/app.main" -> "net.Dial"
	"net.Dial" -> "NETWORK"
	"example.com/app/internal/mixed.F" -> "example.com/lib.G"
	"example.com/app/internal/fetch.Name" -> "example.com/app/internal/fetch.first[struct{Name string \"json:\\"name\\"\"}]"
	"example.com/app/internal/fetch.first[struct{Name string \"json:\\"name\\"\"}]" -> "net/http.Get"
	"net/http.Get" -> "NETWORK"
	"example.com/app/internal/raw.Text" -> "UNSAFE_POINTER"
}
`,
		"windows.json": `{"capabilityInfo": [` + strings.TrimSuffix(strings.TrimSpace(`
			{"packageDir": "example.com/app/internal/mixed", "capabilityName": "EXEC", "path": [
				{"package": "example.com/app/internal/mixed"},
				{"package": "strings", "site": {"filename": "", "line": ""}},
				{"package": "example.com/app/internal/backup", "site": {"filename": "iter.go", "line": "28"}},
				{"package": "net", "site": {"filename": "backup.go", "line": "30"}}]},`), ",") + `]}`,
		"windows.graph": "digraph {\n\t\"example.com/lib.G\" -> \"EXEC\"\n}\n",
	})
	got, err := capslock.Own(t.Context(), capslock.Program{Dir: t.TempDir(), Module: module, Systems: []string{"linux", "windows"}})
	want := []capslock.Capability{
		{Dir: "internal/backup", Name: "FILES", File: "internal/backup/backup.go", Line: 16, Via: "os"},
		{Dir: "internal/raw", Name: "UNSAFE_POINTER", File: "internal/raw"},
		{Dir: ".", Name: "NETWORK", File: ".", Via: "net"},
		{Dir: "internal/fetch", Name: "NETWORK", File: "internal/fetch", Via: "net/http"},
		{Dir: "internal/page", Name: "FILES", File: "internal/page", Via: "text/template"},
		{Dir: "internal/store", Name: "FILES", File: "internal/store"},
	}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Own = %v (-want +got):\n%s", err, diff)
	}
}

// WHY: a path that comes back into the module makes capslock write its
// graph. A call the guard can't read could hide a power: a graph cut
// short, empty, or with a line that reads as no call leaves the module
// unread.
func TestOwnLeavesAGraphItCantReadUnread(t *testing.T) {
	for _, dot := range []string{"", "digraph {\n\t\"a.F\" -> \"b.G\"\n", "digraph {\n\ta.F -> NETWORK\n}\n"} {
		fakeAnswers(t, map[string]string{"linux.json": `{"capabilityInfo": [` + cameBack + `]}`, "linux.graph": dot})
		caps, err := capslock.Own(t.Context(), capslock.Program{Dir: t.TempDir(), Module: module, Systems: []string{"linux"}})
		if _, ok := errors.AsType[*capslock.Unreadable](err); !ok {
			t.Errorf("Own with the graph %q = %v, %v; want it unreadable", dot, caps, err)
		}
	}
}

const cameBack = `{"packageDir": "example.com/app/internal/a", "capabilityName": "NETWORK", "path": [
	{"package": "example.com/app/internal/a"},
	{"package": "strings"},
	{"package": "example.com/app/internal/b"},
	{"package": "net"}]}`
