package guard

import (
	"go/build/constraint"
	"path"
	"slices"
	"strings"
)

// Systems returns the systems an app targets: Linux and Windows. The guard
// refuses a file built for any other.
func Systems() []string {
	return []string{"linux", "windows"}
}

// WHY: the checks build the code for Linux and for Windows, on one
// architecture. A file's name or its //go:build line can keep it from them:
// a custom tag, another system, an architecture, or neither of the two.
func constraints(f File) []Finding {
	out, name := nameConstraint(f.Path)
	for _, l := range f.Added {
		expr, err := constraint.Parse(strings.TrimSpace(l.Text))
		if err != nil {
			continue
		}
		switch p := tagProblem(expr); {
		case p.Rule != "":
			out = append(out, Finding{p.Rule, f.Path, l.N, p.Message})
		case !buildsForATarget(name, expr):
			out = append(out, Finding{
				"bypass-system", f.Path, l.N,
				"T2: the file builds for neither Linux nor Windows, so no check reads it: gate it on linux or windows",
			})
		}
	}
	return out
}

// WHY: a file's name and its //go:build line both constrain it: it builds
// where both hold.
func buildsForATarget(name, expr constraint.Expr) bool {
	if name != nil {
		expr = &constraint.AndExpr{X: name, Y: expr}
	}
	return slices.ContainsFunc(Systems(), func(goos string) bool { return can(expr, goos, true) })
}

// WHY: go/build reads a _GOOS, _GOARCH or _GOOS_GOARCH suffix on a file's
// name as a constraint, as it does a //go:build line.
func nameConstraint(file string) ([]Finding, constraint.Expr) {
	tags := nameTags(file)
	if len(tags) == 0 {
		return nil, nil
	}
	if other := slices.DeleteFunc(slices.Clone(tags), isTarget); len(other) > 0 {
		return []Finding{{"bypass-system", file, 0, "T2: the name's _" + strings.Join(tags, "_") +
			" suffix builds the file for a system or an architecture no check builds for, so it escapes them: name it for linux or windows, or drop the suffix"}}, nil
	}
	return nil, &constraint.TagExpr{Tag: tags[0]}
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
		return Finding{Rule: "bypass-buildtag", Message: "T2: build tag " + strings.Join(custom, ", ") +
			" is set by no target, so the file escapes lint and tests: gate on linux, windows or a Go version only"}
	case len(other) > 0:
		return Finding{Rule: "bypass-system", Message: "T2: build tag " + strings.Join(other, ", ") +
			" names a system or an architecture no check builds for, so the code it gates escapes them: gate on linux or windows only"}
	}
	return Finding{}
}

// WHY: a Go version tag holds on one toolchain and not on another, so a
// file builds for a system when some Go version builds it there. can
// reports whether expr can evaluate to want on goos.
func can(expr constraint.Expr, goos string, want bool) bool {
	switch e := expr.(type) {
	case *constraint.NotExpr:
		return can(e.X, goos, !want)
	case *constraint.AndExpr:
		return join(can(e.X, goos, want), can(e.Y, goos, want), want)
	case *constraint.OrExpr:
		return join(can(e.X, goos, want), can(e.Y, goos, want), !want)
	case *constraint.TagExpr:
		return isVersion(e.Tag) || (e.Tag == goos || e.Tag == "gc") == want
	}
	return false
}

func join(x, y, both bool) bool {
	if both {
		return x && y
	}
	return x || y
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
