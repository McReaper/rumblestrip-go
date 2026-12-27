// Package capslock runs Google's capslock on a module and reads what each of
// its packages can do to the world outside the program: files, the network,
// other programs, system calls.
package capslock

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/parallel"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Capability is one power a package of the module has over the world: the
// package's directory from the module's root, capslock's name for the power
// (NETWORK, FILES, EXEC…), and where the package's own code makes the call
// that reaches it, a file from the module's root and its line.
type Capability struct {
	Dir  string
	Name string
	File string
	Line int
	// Via is the package the call leaves the module through: the standard
	// library's, or a library's.
	Via string
}

// Unreadable is capslock failing to analyse the module: code that doesn't
// build, or a Go newer than the one capslock was built with.
type Unreadable struct {
	Reason string
}

func (u *Unreadable) Error() string {
	return "capslock can't analyse the module: " + u.Reason
}

type report struct {
	CapabilityInfo []info `json:"capabilityInfo"`
}

type info struct {
	PackageDir     string `json:"packageDir"`
	CapabilityName string `json:"capabilityName"`
	Path           []step `json:"path"`
}

type step struct {
	Package string `json:"package"`
	Site    struct {
		Filename string `json:"filename"`
		Line     string `json:"line"`
	} `json:"site"`
}

// Program is a module to read: its directory, its path, and the systems it
// is built for.
type Program struct {
	Dir, Module string
	Systems     []string
}

// Own returns the capabilities each package of p has on its own, on any of
// its systems, one each, at the first call that reaches it.
//
// WHY: capslock follows every call. A package that only calls another
// package of the module inherits that one's powers, and a slice that stores
// a note through the infra would seem to touch files itself. A package has
// a power on its own when its code calls the standard library or a
// third-party package that reaches it. capslock reads one system at a time,
// and a power a Windows file brings is the program's too.
func Own(ctx context.Context, p Program) ([]Capability, error) {
	reads := parallel.Map(p.Systems, len(p.Systems), func(goos string) read { return analyse(ctx, p, goos) })
	var infos []info
	graphed := map[[2]string]string{}
	for _, r := range reads {
		if r.err != nil {
			return nil, r.err
		}
		infos = append(infos, r.infos...)
		for k, via := range r.own {
			keep(graphed, k, via)
		}
	}
	seen := map[[2]string]bool{}
	var caps []Capability
	for _, i := range sorted(infos) {
		c, ok := own(p.Module, i)
		if !ok || seen[[2]string{c.Dir, c.Name}] {
			continue
		}
		seen[[2]string{c.Dir, c.Name}] = true
		caps = append(caps, c)
	}
	return append(caps, unsited(p.Module, graphed, seen)...), nil
}

// WHY: a system's example paths, and the powers its graph gives each
// package on its own. A graph is read alone: a call one system makes and
// one the other makes join in no path.
type read struct {
	infos []info
	own   map[[2]string]string
	err   error
}

// WHY: safe.cm, beside this file, lists the standard library's functions
// whose reported powers are known false. capslock reads it on its
// standard input: the checks run on Linux.
//
//go:embed safe.cm
var safe string

// WHY: capslock's json gives a path a function and power, with the line
// of each call; its graph gives every call on any path, without. The
// graph is read only for the packages and powers whose path in the json
// comes back into the module, where a longer one may not.
func analyse(ctx context.Context, p Program, goos string) read {
	var r report
	out, err := output(ctx, query{p.Dir, goos, "json"})
	if err == nil && json.Unmarshal(out, &r) != nil {
		err = &Unreadable{"capslock's report isn't JSON"}
	}
	back := cameBack(p.Module, r.CapabilityInfo)
	if err != nil || len(back) == 0 {
		return read{infos: r.CapabilityInfo, err: err}
	}
	out, err = output(ctx, query{p.Dir, goos, "graph"})
	var g graph
	if err == nil {
		g, err = readGraph(p.Module, out)
	}
	if err != nil {
		return read{err: err}
	}
	own := g.own()
	maps.DeleteFunc(own, func(k [2]string, _ string) bool { return !back[k] })
	return read{infos: r.CapabilityInfo, own: own}
}

// WHY: a package and power whose path leaves the package, then comes back
// into the module.
func cameBack(module string, infos []info) map[[2]string]bool {
	back := map[[2]string]bool{}
	for _, i := range infos {
		k := slices.IndexFunc(i.Path, func(s step) bool { return s.Package != i.PackageDir })
		if k > 0 && !inModule(module, i.Path[k].Package) && slices.ContainsFunc(i.Path[k:], func(s step) bool { return inModule(module, s.Package) }) {
			back[[2]string{i.PackageDir, i.CapabilityName}] = true
		}
	}
	return back
}

// WHY: one run of capslock on the module's directory, for a system, in
// an output mode.
type query struct {
	dir, goos, output string
}

func output(ctx context.Context, q query) ([]byte, error) {
	out, err := run.Run(ctx, run.Cmd{
		Dir:   q.dir,
		Argv:  []string{"capslock", "-goos", q.goos, "-packages", "./...", "-output", q.output, "-capability_map", "/dev/stdin"},
		Stdin: strings.NewReader(safe),
	})
	if err == nil && out.Code != 0 {
		err = unreadable(q.dir, out.Stderr)
	}
	return out.Stdout, err
}

func unreadable(dir string, stderr []byte) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return &Unreadable{reason(mapLog.ReplaceAllString(string(stderr), ""), abs)}
}

// WHY: capslock gives one example call path per function and power, in no
// set order; sorting them keeps the call each power is reported at stable.
func sorted(infos []info) []info {
	return slices.SortedFunc(slices.Values(infos), func(a, b info) int {
		return cmp.Or(cmp.Compare(a.PackageDir, b.PackageDir), cmp.Compare(a.CapabilityName, b.CapabilityName),
			cmp.Compare(siteOf(a.Path), siteOf(b.Path)))
	})
}

// WHY: a power with no call, the package's own code's, sorts last: one at
// a call says more.
func siteOf(p []step) string {
	if len(p) < 2 {
		return "\x7f"
	}
	return p[1].Site.Filename + ":" + p[1].Site.Line
}

// WHY: the path starts in the package; the first step that leaves it says
// whether the power is the package's own, through the standard library or
// a third-party package, or inherited from another package of the module.
func own(module string, i info) (Capability, bool) {
	pkg := i.PackageDir
	dir, ok := dirOf(module, pkg)
	if !ok || i.CapabilityName == "SAFE" || len(i.Path) == 0 {
		return Capability{}, false
	}
	// WHY: a path with no call is a power the package's own code holds,
	// like a conversion of an unsafe.Pointer: through no package, at no
	// line.
	if len(i.Path) == 1 {
		return Capability{Dir: dir, Name: i.CapabilityName, File: dir}, true
	}
	for k, s := range i.Path[1:] {
		if s.Package == pkg {
			continue
		}
		// WHY: a path that comes back into the module, through a callback
		// or a loop body, is that code's power, which its own path reports
		// at its call. capslock links every callback of a type to every
		// call of that type, the package's or not.
		if slices.ContainsFunc(i.Path[k+1:], func(s step) bool { return inModule(module, s.Package) }) {
			return Capability{}, false
		}
		return Capability{Dir: dir, Name: i.CapabilityName, File: path.Join(dir, s.Site.Filename), Line: lineOf(s), Via: s.Package}, true
	}
	return Capability{}, false
}

func inModule(module, pkg string) bool {
	return pkg == module || strings.HasPrefix(pkg, module+"/")
}

// WHY: a power a package gets by importing a library, through its init,
// has no call site: it is reported at the package's directory, line 0.
func lineOf(s step) int {
	n, err := strconv.Atoi(s.Site.Line)
	if err != nil {
		return 0
	}
	return n
}

// WHY: capslock lists every package's errors, in no set order, so the
// first in sorted order stands for them; one that says the module needs a
// newer Go explains them all.
func reason(stderr, dir string) string {
	lines := slices.DeleteFunc(strings.Split(strings.ReplaceAll(stderr, dir+string(filepath.Separator), ""), "\n"),
		func(l string) bool { return !compileError.MatchString(l) })
	if len(lines) == 0 {
		return strings.TrimSpace(stderr)
	}
	slices.Sort(lines)
	i := max(0, slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "requires newer Go version") }))
	return lines[i]
}

// WHY: a compiler error reads file:line:column: message; the lines between
// are its details, and capslock's own words.
var compileError = regexp.MustCompile(`^[^\s:]+:\d+:\d+: `)

// WHY: capslock logs the map it reads before anything else it says.
var mapLog = regexp.MustCompile(`(?m)^.*Using custom capability map .*\n?`)
