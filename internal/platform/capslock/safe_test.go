package capslock_test

import (
	"go/types"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

var safeEntry = regexp.MustCompile(`(?m)^func (\S+) CAPABILITY_SAFE$`)

// WHY: safe.cm names functions as go/ssa does, and a closure's $1 is its
// place in its function, which a new Go may change. A name no function
// has any more marks nothing safe: the false power it hid reaches the
// owner again, which fails safe. Each name must be a function of the Go
// that runs the checks, on Linux or on Windows.
func TestEachSafeFunctionIsOneTheToolchainHas(t *testing.T) {
	data, err := os.ReadFile("safe.cm")
	if err != nil {
		t.Fatal(err)
	}
	var names, pkgs []string
	for _, m := range safeEntry.FindAllStringSubmatch(string(data), -1) {
		names = append(names, m[1])
		pkgs = append(pkgs, packageOf(m[1]))
	}
	has := map[string]bool{}
	for _, goos := range []string{"linux", "windows"} {
		maps.Copy(has, functionsOf(t, goos, slices.Compact(slices.Sorted(slices.Values(pkgs)))))
	}
	for _, name := range names {
		if !has[name] {
			t.Errorf("safe.cm names %s, which this Go's standard library lacks", name)
		}
	}
	if len(names) == 0 {
		t.Error("safe.cm names no function")
	}
}

// WHY: (*strings.Replacer).Replace is in strings, net/http.f$1 in net/http.
func packageOf(name string) string {
	s := strings.TrimLeft(name, "(*")
	s = s[:strings.IndexAny(s+")", ")$")]
	return s[:strings.LastIndex(s, ".")]
}

// WHY: every function of pkgs built for goos, by name, its methods and
// closures too: a safe name may be any of them.
func functionsOf(t *testing.T, goos string, pkgs []string) map[string]bool {
	t.Helper()
	has := map[string]bool{}
	cfg := &packages.Config{Context: t.Context(), Mode: packages.LoadSyntax, Env: append(os.Environ(), "GOOS="+goos)}
	loaded, err := packages.Load(cfg, pkgs...)
	if err != nil || packages.PrintErrors(loaded) > 0 {
		t.Fatalf("load %v for %s: %v", pkgs, goos, err)
	}
	prog, built := ssautil.Packages(loaded, 0)
	for _, p := range built {
		p.Build()
		for _, m := range p.Members {
			add(has, functionsIn(prog, m)...)
		}
	}
	return has
}

// WHY: a package's function, or a named type's methods, on it and on a
// pointer to it.
func functionsIn(prog *ssa.Program, m ssa.Member) []*ssa.Function {
	switch m := m.(type) {
	case *ssa.Function:
		return []*ssa.Function{m}
	case *ssa.Type:
		var out []*ssa.Function
		for sel := range prog.MethodSets.MethodSet(types.NewPointer(m.Type())).Methods() {
			out = append(out, prog.MethodValue(sel))
		}
		return out
	}
	return nil
}

func add(has map[string]bool, fs ...*ssa.Function) {
	for _, f := range fs {
		if f != nil {
			has[f.String()] = true
			add(has, f.AnonFuncs...)
		}
	}
}
