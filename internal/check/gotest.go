package check

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/gotest"
)

var (
	testMessage = regexp.MustCompile(`^\s+(\w[\w.-]*\.go):(\d+): (.*)$`)
	buildError  = regexp.MustCompile(`^([^\s:#][^\s:]*\.go):(\d+):(?:\d+:)? (.*)$`)
	modulePath  = regexp.MustCompile(`(?m)^module\s+(\S+)`)
)

// WHY: go test's own lines say which package and test failed, not why: a
// finding is each failing test's message, at the line of the check that
// failed, so the owner's summary and the annotation say what broke.
func testFindings(dir string, stream []byte) []finding.Finding {
	r := testRun{dir: dir, module: module(dir), output: map[string][]string{}, explained: map[string]bool{}}
	for _, e := range gotest.Events(stream) {
		r.read(e)
	}
	return r.findings()
}

// WHY: explained holds each build the compiler said why it failed.
type testRun struct {
	dir, module string
	output      map[string][]string
	failed      []gotest.Event
	built       []finding.Finding
	explained   map[string]bool
}

func (r *testRun) read(e gotest.Event) {
	key := e.Package + " " + e.Test
	switch e.Action {
	case "output":
		r.output[key] = append(r.output[key], strings.TrimRight(e.Output, "\n"))
	case "build-output":
		if f, ok := buildFinding(strings.TrimRight(e.Output, "\n")); ok {
			r.built = append(r.built, f)
			r.explained[e.ImportPath] = true
		}
	case "fail":
		r.failed = append(r.failed, e)
	}
}

// WHY: a compiler error whose line doesn't read is kept whole, at no line.
func buildFinding(text string) (finding.Finding, bool) {
	m := buildError.FindStringSubmatch(text)
	if m == nil {
		return finding.Finding{}, false
	}
	line, ok := number(m[2])
	if !ok {
		return finding.Finding{Rule: "build", Line: finding.NoLine, Subject: text}, true
	}
	return finding.Finding{Rule: "build", File: filepath.ToSlash(m[1]), Line: line, Subject: m[3]}, true
}

func (r *testRun) findings() []finding.Finding {
	out := slices.Clone(r.built)
	for _, e := range r.failed {
		lines := r.messages(e)
		// WHY: a package that doesn't build fails with nothing to say; the
		// compiler's errors, above, say why. Another package's build
		// failing explains none of its own failure.
		if len(lines) == 0 && !r.hasFailedChild(e) && (e.FailedBuild == "" || !r.explained[e.FailedBuild]) {
			lines = []finding.Finding{r.unexplained(e)}
		}
		out = append(out, lines...)
	}
	return out
}

func (r *testRun) messages(e gotest.Event) []finding.Finding {
	if e.Test == "" {
		return nil
	}
	var out []finding.Finding
	for _, l := range r.output[e.Package+" "+e.Test] {
		m := testMessage.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		line, ok := number(m[2])
		f := finding.Finding{Rule: e.Test, File: path.Join(r.packageDir(e.Package), m[1]), Line: line, Subject: m[3]}
		if _, err := os.Stat(filepath.Join(r.dir, filepath.FromSlash(f.File))); err != nil || !ok {
			f.File, f.Line = r.packageDir(e.Package), finding.NoLine
		}
		out = append(out, f)
	}
	return out
}

func (r *testRun) hasFailedChild(e gotest.Event) bool {
	return slices.ContainsFunc(r.failed, func(f gotest.Event) bool {
		return f.Package == e.Package && (e.Test == "" && f.Test != "" || e.Test != "" && strings.HasPrefix(f.Test, e.Test+"/"))
	})
}

// WHY: a panic, a timeout or a TestMain that exits says nothing at a line;
// its last words are the reason.
func (r *testRun) unexplained(e gotest.Event) finding.Finding {
	what := "the package's tests"
	if e.Test != "" {
		what = e.Test
	}
	last := ""
	for _, l := range r.output[e.Package+" "+e.Test] {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "---") && !strings.HasPrefix(t, "FAIL") && !strings.HasPrefix(t, "=== ") {
			last = t
		}
	}
	f := finding.Finding{File: r.packageDir(e.Package), Line: finding.NoLine, Subject: what + " failed and said nothing"}
	if last != "" {
		f.Subject = what + " failed: " + last
	}
	return f
}

func (r *testRun) packageDir(pkg string) string {
	if rest, ok := strings.CutPrefix(pkg, r.module); ok {
		if rest = strings.TrimPrefix(rest, "/"); rest != "" {
			return rest
		}
		return "."
	}
	return pkg
}

func module(dir string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	data, err := root.ReadFile("go.mod")
	if err := errors.Join(err, root.Close()); err != nil {
		return ""
	}
	if m := modulePath.FindSubmatch(data); m != nil {
		return string(m[1])
	}
	return ""
}
