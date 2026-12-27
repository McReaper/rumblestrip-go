package capslock_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/capslock"
	"github.com/google/go-cmp/cmp"
)

const module = "example.com/app"

// WHY: the fake capslock prints, for the system -goos names, the JSON in
// <system>.json of FAKE_CAPSLOCK, or else <system>.err on stderr and exits
// 1. chmod makes it executable, as the proofs' fake gh is: gosec holds
// Go's own file modes to 0600.
const fakeCapslock = `#!/bin/sh
if [ -f "$FAKE_CAPSLOCK/$2.json" ]; then
	cat "$FAKE_CAPSLOCK/$2.json"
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
// another package of the module, SAFE, a package outside the module or a
// path with no call is none. Each package has each power once, at the
// first call in sorted order, on any system. The module's root package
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
		{Dir: "internal/store", Name: "EXEC", File: "internal/store/run.go", Line: 20, Via: "os/exec"},
		{Dir: "internal/store", Name: "FILES", File: "internal/store/store.go", Line: 12, Via: "os"},
		{Dir: "internal/store", Name: "SYSTEM_CALLS", File: "internal/store/store_windows.go", Line: 7, Via: "golang.org/x/sys/windows"},
		{Dir: "internal/web", Name: "NETWORK", File: "internal/web", Line: 0, Via: "golang.org/x/net/http2"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Own (-want +got):\n%s", diff)
	}
}

// WHY: capslock lists every package's errors in no set order, under the
// module's absolute path: the owner reads the first compile error, from
// the module's root, or the one that says the module needs a newer Go,
// which explains them all, or capslock's own words when it names none.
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
		{"\n  capslock: no packages to analyse  \n", "capslock: no packages to analyse"},
	} {
		fakeAnswers(t, map[string]string{"linux.err": c.stderr})
		caps, err := capslock.Own(t.Context(), capslock.Program{Dir: dir, Module: module, Systems: []string{"linux"}})
		u, ok := errors.AsType[*capslock.Unreadable](err)
		if !ok || u.Reason != c.want {
			t.Errorf("Own with capslock saying %q = %v, %v; want it unreadable because %q", c.stderr, caps, err, c.want)
		}
	}
}
