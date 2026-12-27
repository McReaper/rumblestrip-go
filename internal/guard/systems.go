package guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/build"
	"go/build/constraint"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
)

// Systems returns the systems an app targets: Linux and Windows. The guard
// refuses a file built for any other.
func Systems() []string {
	return []string{"linux", "windows"}
}

// WHY: the checks build the code for Linux and for Windows, on one
// architecture. A file's name or a //go:build line can keep it from them:
// a custom tag, another system or an architecture.
func constraints(f File) []Finding {
	out := nameConstraint(f.Path)
	for _, l := range f.Added {
		expr, err := constraint.Parse(strings.TrimSpace(l.Text))
		if err != nil {
			continue
		}
		if p := tagProblem(expr); p.Rule != "" {
			p.File, p.Line = f.Path, l.N
			out = append(out, p)
		}
	}
	return out
}

// WHY: Check reads the change's lines; which gates the change turns off or
// on, and whether a file builds for a target at all, only the tree shows.
func checkTree(ctx context.Context, dir string, d Diff) ([]Finding, error) {
	gates, err := gateChanges(ctx, dir, d)
	if err != nil {
		return nil, err
	}
	out := Check(d)
	if len(gates) > 0 {
		out = append(slices.DeleteFunc(out, isGatesLine), gates...)
	}
	skip := map[string]bool{}
	for _, f := range out {
		skip[f.File] = skip[f.File] || f.Rule == "bypass-system" || f.Rule == "bypass-buildtag"
	}
	none, err := noTarget(dir, d, skip)
	return append(out, none...), err
}

// WHY: whether a file builds takes its name and every constraint line of
// its header together, which a rename moves without adding a line. So each
// Go file the change leaves is read from the tree at dir and matched as
// go/build matches it, its Go version tags against the module's go line.
// skip names the files whose name or tags were refused already.
func noTarget(dir string, d Diff, skip map[string]bool) (out []Finding, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	release := releaseTags(root)
	for _, f := range d.Files {
		if f.Status == 'D' || path.Ext(f.Path) != ".go" || skip[f.Path] {
			continue
		}
		data, err := root.ReadFile(f.Path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f.Path, err)
		}
		if !builds(path.Base(f.Path), data, release) {
			out = append(out, Finding{
				Rule: "bypass-system", Criterion: "T2", File: f.Path, Line: constraintLine(data),
				Subject: "the file builds for neither Linux nor Windows, so no check reads it", Fix: "gate it on linux or windows",
			})
		}
	}
	return out, nil
}

// WHY: a file go/build can't match, its build line malformed, fails to
// build, which the other gates report.
func builds(name string, data []byte, release []string) bool {
	return slices.ContainsFunc(Systems(), func(goos string) bool {
		ctxt := build.Default
		ctxt.GOOS, ctxt.ReleaseTags = goos, release
		ctxt.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
		ok, err := ctxt.MatchFile(".", name)
		return ok || err != nil
	})
}

// WHY: a Go version tag holds up to the module's go line, the oldest Go
// the module builds with. A module whose go line can't be read takes the
// tags of the Go Rumblestrip was built with.
func releaseTags(root *os.Root) []string {
	data, err := root.ReadFile("go.mod")
	if err != nil {
		return build.Default.ReleaseTags
	}
	f, err := modfile.ParseLax("go.mod", data, nil)
	if err != nil || f.Go == nil {
		return build.Default.ReleaseTags
	}
	parts := strings.Split(f.Go.Version, ".")
	minor, err := strconv.Atoi(parts[min(1, len(parts)-1)])
	if err != nil {
		return build.Default.ReleaseTags
	}
	tags := make([]string, 0, minor)
	for i := 1; i <= minor; i++ {
		tags = append(tags, "go1."+strconv.Itoa(i))
	}
	return tags
}

// WHY: the finding points at the build line a reader would change, the
// first in the file's header.
func constraintLine(data []byte) int {
	for i, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case constraint.IsGoBuild(l) || constraint.IsPlusBuild(l):
			return i + 1
		case strings.HasPrefix(l, "package "):
			return 0
		}
	}
	return 0
}

// WHY: go/build reads a _GOOS, _GOARCH or _GOOS_GOARCH suffix on a file's
// name as a constraint, as it does a //go:build line.
func nameConstraint(file string) []Finding {
	tags := nameTags(file)
	if other := slices.DeleteFunc(slices.Clone(tags), isTarget); len(other) > 0 {
		return []Finding{{
			Rule: "bypass-system", Criterion: "T2", File: file, Fix: "name it for linux or windows, or drop the suffix",
			Subject: "the name's _" + strings.Join(tags, "_") + " suffix builds the file for a system or an architecture no check builds for, so it escapes them",
		}}
	}
	return nil
}

// WHY: as go/build's goodOSArchFile reads a name: what follows its first
// "_", without a "_test" suffix, ends with a system, an architecture, or
// both in that order.
func nameTags(file string) []string {
	name, _, _ := strings.Cut(path.Base(file), ".")
	i := strings.Index(name, "_")
	if i < 0 {
		return nil
	}
	l := strings.Split(name[i:], "_")
	if l[len(l)-1] == "test" {
		l = l[:len(l)-1]
	}
	n := len(l)
	switch {
	case n >= 2 && knownSystem(l[n-2]) && knownArch(l[n-1]):
		return l[n-2:]
	case n >= 1 && (knownSystem(l[n-1]) || knownArch(l[n-1])):
		return l[n-1:]
	}
	return nil
}

// WHY: a build tag no target sets hides its file from every lint and test
// run, and one for another system or an architecture hides it from the
// checks, which build for Linux and Windows on one architecture.
func tagProblem(expr constraint.Expr) Finding {
	var custom, other []string
	expr.Eval(func(tag string) bool {
		switch {
		case isTarget(tag) || isVersion(tag):
		case knownSystem(tag) || knownArch(tag) || tag == "unix":
			other = append(other, tag)
		default:
			custom = append(custom, tag)
		}
		return true
	})
	switch {
	case len(custom) > 0:
		return Finding{
			Rule: "bypass-buildtag", Criterion: "T2", Fix: "gate on linux, windows or a Go version only",
			Subject: "build tag " + strings.Join(custom, ", ") + " is set by no target, so the file escapes lint and tests",
		}
	case len(other) > 0:
		return Finding{
			Rule: "bypass-system", Criterion: "T2", Fix: "gate on linux or windows only",
			Subject: "build tag " + strings.Join(other, ", ") + " names a system or an architecture no check builds for, so the code it gates escapes them",
		}
	}
	return Finding{}
}

func isTarget(tag string) bool {
	return slices.Contains(Systems(), tag) || tag == "gc"
}

func isVersion(tag string) bool {
	return strings.HasPrefix(tag, "go1.")
}

// WHY: go/build's lists of systems and architectures, which it doesn't
// export: the names a file's suffix or a build tag can mean one by.
func knownSystem(tag string) bool {
	return slices.Contains([]string{
		"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js", "linux",
		"nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos",
	}, tag)
}

func knownArch(tag string) bool {
	return slices.Contains([]string{
		"386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64", "mips", "mipsle",
		"mips64", "mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv", "riscv64",
		"s390", "s390x", "sparc", "sparc64", "wasm",
	}, tag)
}
