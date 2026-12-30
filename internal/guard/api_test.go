package guard_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
)

// WHY: the fake apidiff writes where it runs and its arguments to
// FAKE_APIDIFF_LOG, a line each run, writes the export -w names, and
// reports Make removed. chmod makes it executable, as the proofs' fake gh
// is: gosec holds Go's own file modes to 0600.
const fakeApidiff = `#!/bin/sh
echo "$PWD|$*" >> "$FAKE_APIDIFF_LOG"
if [ "$1" = "-w" ]; then
	echo export > "$2"
	exit 0
fi
printf 'Incompatible changes:\n- Make: removed\n'
`

func fakeApidiffOnPath(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, "apidiff")
	if err := os.WriteFile(path, []byte(fakeApidiff), 0o600); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.CommandContext(t.Context(), "chmod", "u+x", path).CombinedOutput(); err != nil {
		t.Fatalf("chmod: %v\n%s", err, msg)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(bin, "log")
	t.Setenv("FAKE_APIDIFF_LOG", log)
	return log
}

// WHY: the base's tree is extracted once a run, and the powers and the MCP
// tools read it after the library's API: the base's API is exported
// beside the tree, never into it, and removed once compared.
func TestTheBasesAPIIsExportedOutsideItsTree(t *testing.T) {
	log := fakeApidiffOnPath(t)
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "pkg/slug/slug.go": makeAndTrim})
	r.git("branch", "base")
	r.commit(map[string]string{"pkg/slug/slug.go": trimOnly})
	_, fs, err := guard.Run(t.Context(), guard.Change{Dir: r.dir, Base: "base"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	export := strings.Split(strings.Split(string(data), "\n")[0], "|")
	tree, args := export[0], strings.Fields(export[1])
	if len(args) != 3 || args[0] != "-w" || strings.HasPrefix(args[1], tree+string(filepath.Separator)) {
		t.Fatalf("apidiff exported the base's API with %q, from %s: want it outside that tree", args, tree)
	}
	if _, err := os.Stat(args[1]); !os.IsNotExist(err) {
		t.Errorf("the export %s is left behind: %v", args[1], err)
	}
	if len(fs) == 0 || !strings.Contains(fs[0].String(), "Make: removed") {
		t.Errorf("findings %v, want Make's removal", fs)
	}
}

const (
	makeAndTrim = "package slug\n\n// Make makes a slug.\nfunc Make(s string) string { return s }\n\n// Trim trims a slug.\nfunc Trim(s string) string { return s }\n"
	trimOnly    = "package slug\n\n// Trim trims a slug.\nfunc Trim(s string) string { return s }\n"
)
