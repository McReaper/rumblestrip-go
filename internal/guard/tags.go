package guard

import (
	"context"
	"go/build/constraint"
	"slices"
	"strings"
)

// WHY: a build tag no target sets hides its file from every lint and test
// run. A system, an architecture or a Go version may gate a file: the
// checks build for Linux, and read no file of another system (ADR 13).
func constraints(f File) []Finding {
	var out []Finding
	for _, l := range f.Added {
		expr, err := constraint.Parse(strings.TrimSpace(l.Text))
		if err != nil {
			continue
		}
		if custom := customTags(expr); len(custom) > 0 {
			out = append(out, Finding{
				Rule: "bypass-buildtag", Criterion: "T2", File: f.Path, Line: l.N, Fix: "gate on a system, an architecture or a Go version only",
				Subject: "build tag " + strings.Join(custom, ", ") + " is set by no target, so the file escapes lint and tests",
			})
		}
	}
	return out
}

// WHY: Check reads the change's lines; which gates the change turns off or
// on, only the tree shows.
func checkTree(ctx context.Context, dir string, d Diff) ([]Finding, error) {
	gates, err := gateChanges(ctx, dir, d)
	if err != nil {
		return nil, err
	}
	out := Check(d)
	if len(gates) > 0 {
		out = append(slices.DeleteFunc(out, isGatesLine), gates...)
	}
	return out, nil
}

func customTags(expr constraint.Expr) []string {
	var custom []string
	expr.Eval(func(tag string) bool {
		if !knownSystem(tag) && !knownArch(tag) && tag != "unix" && tag != "gc" && !strings.HasPrefix(tag, "go1.") {
			custom = append(custom, tag)
		}
		return true
	})
	return custom
}

// WHY: go/build's lists of systems and architectures, which it doesn't
// export: the names a build tag can mean one by.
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
