package guard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/version"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/capslock"
)

// WHY: the owner reads the spec, not the code, save the code that gives the
// program a new power over the world: files, the network, other programs
// (ADR 10). What a package can do comes from capslock, which follows every
// call, so no folder or list of libraries decides it. A change that only
// uses the powers the program had merges on its checks.
func capabilityChanges(ctx context.Context, dir string, d Diff) (out []Finding, err error) {
	if !touchesCode(d) {
		return nil, nil
	}
	mod, err := readGoMod(dir)
	if err != nil {
		return nil, err
	}
	if u := newerGo(mod.goVersion); u != nil {
		return []Finding{unreadable(u)}, nil
	}
	module := mod.path
	old, err := os.MkdirTemp("", "rumblestrip-capabilities-*")
	if err != nil {
		return nil, fmt.Errorf("make the base's directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(old)) }()
	if err := (trees{head: dir, base: old, module: module}).extractBase(ctx, d.Base); err != nil {
		return nil, err
	}
	before, err := capslock.Own(ctx, capslock.Program{Dir: old, Module: module, Systems: Systems()})
	if err == nil {
		var after []capslock.Capability
		after, err = capslock.Own(ctx, capslock.Program{Dir: dir, Module: module, Systems: Systems()})
		out = Gained(before, after, !codeChanged(d))
	}
	if u, ok := errors.AsType[*capslock.Unreadable](err); ok {
		return []Finding{unreadable(u)}, nil
	}
	return out, err
}

// WHY: capslock reads the code with the Go that runs the checks. A go line
// that names a newer one, as go get writes when a dependency needs it,
// leaves capslock nothing it can read, and the owner reads why plainly.
func newerGo(goLine string) *capslock.Unreadable {
	running := runtime.Version()
	if goLine == "" || !version.IsValid(running) || version.Compare("go"+goLine, running) <= 0 {
		return nil
	}
	return &capslock.Unreadable{Reason: "the go line names Go " + goLine + ", newer than Go " + strings.TrimPrefix(running, "go") + ", which runs the checks"}
}

// WHY: what no check can read, the owner approves: a change whose powers
// capslock can't tell waits for them, rather than merging unseen.
func unreadable(u *capslock.Unreadable) Finding {
	return Finding{
		"protected-capability", "", 0,
		"T2: the program's powers over the world can't be read (" + u.Reason + "): so the owner approves the change before merge",
	}
}

// Gained returns the powers each package of the app has after the change
// and lacked before, one finding a package. byDeps says the change moved
// the dependencies, not the code: each power then came through a library
// the app already called, and one that stays inside the program merges on
// the checks, since the owner couldn't judge it (ADR 10).
func Gained(before, after []capslock.Capability, byDeps bool) []Finding {
	had := map[[2]string]bool{}
	for _, c := range before {
		had[[2]string{c.Dir, c.Name}] = true
	}
	byDir := map[string][]capslock.Capability{}
	var dirs []string
	for _, c := range after {
		if had[[2]string{c.Dir, c.Name}] || (byDeps && inside(c.Name)) {
			continue
		}
		if byDir[c.Dir] == nil {
			dirs = append(dirs, c.Dir)
		}
		byDir[c.Dir] = append(byDir[c.Dir], c)
	}
	out := make([]Finding, 0, len(dirs))
	for _, dir := range dirs {
		out = append(out, gainedBy(dir, byDir[dir], byDeps))
	}
	return out
}

// WHY: one library call can bring several powers, so the owner reads one
// line a package, the weightiest power first, at a call that brings one,
// and, when the dependencies moved alone, the library it comes through.
func gainedBy(dir string, caps []capslock.Capability, byDeps bool) Finding {
	caps = slices.SortedStableFunc(slices.Values(caps), func(a, b capslock.Capability) int {
		return cmp.Compare(weight(a.Name), weight(b.Name))
	})
	at := caps[max(0, slices.IndexFunc(caps, func(c capslock.Capability) bool { return c.Line > 0 }))]
	words := make([]string, 0, len(caps))
	for _, c := range caps {
		words = append(words, power(c.Name))
	}
	if byDeps {
		return Finding{"protected-capability", at.File, at.Line, fmt.Sprintf(
			"T2: %s can now %s, through %s, which it already called: the dependencies moved, not the code, so the owner approves the library's new power over the world before merge",
			dir, listed(words), at.Via)}
	}
	return Finding{"protected-capability", at.File, at.Line, fmt.Sprintf(
		"T2: %s can now %s: a new power over the world outside the program, so the owner approves it before merge",
		dir, listed(words))}
}

// WHY: these powers stay inside the program: they reach no file, network
// or other program, and only make the code harder to follow.
func inside(name string) bool {
	kind, _, _ := strings.Cut(name, "/")
	return slices.Contains([]string{"UNSAFE_POINTER", "REFLECT", "RUNTIME", "READ_SYSTEM_STATE"}, kind)
}

func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// WHY: the owner reads the weightiest power first: what leaves the machine
// or runs other code before what reads its state.
func weight(name string) int {
	kind, _, _ := strings.Cut(name, "/")
	order := []string{
		"NETWORK", "EXEC", "ARBITRARY_EXECUTION", "FILES", "SYSTEM_CALLS", "CGO", "UNSAFE_POINTER",
		"MODIFY_SYSTEM_STATE", "READ_SYSTEM_STATE", "OPERATING_SYSTEM", "RUNTIME", "REFLECT", "UNANALYZED",
	}
	if i := slices.Index(order, kind); i >= 0 {
		return i
	}
	return len(order)
}

// WHY: a change that touches no production Go file gains a power only
// through a library the code already called.
func codeChanged(d Diff) bool {
	return slices.ContainsFunc(d.Files, func(f File) bool { return path.Ext(f.Path) == ".go" && !isTestFile(f.Path) })
}

// WHY: a power comes from the code or from a library the code calls, so a
// change to a production Go file or to the dependencies can add one.
func touchesCode(d Diff) bool {
	for _, f := range d.Files {
		switch {
		case path.Base(f.Path) == "go.mod" || path.Base(f.Path) == "go.sum":
			return true
		case path.Ext(f.Path) == ".go" && !isTestFile(f.Path):
			return true
		}
	}
	return false
}

// WHY: the owner reads the sheet, not capslock's names.
func power(name string) string {
	kind, detail, _ := strings.Cut(name, "/")
	words := map[string]string{
		"FILES":               "read and write files",
		"NETWORK":             "reach the network",
		"EXEC":                "run other programs",
		"ARBITRARY_EXECUTION": "run code it was not built with",
		"SYSTEM_CALLS":        "make system calls",
		"CGO":                 "call C code",
		"UNSAFE_POINTER":      "bypass Go's type safety",
		"REFLECT":             "call code chosen as it runs",
		"READ_SYSTEM_STATE":   "read the system's state, like its environment",
		"MODIFY_SYSTEM_STATE": "change the system's state",
		"OPERATING_SYSTEM":    "use the operating system",
		"RUNTIME":             "change how Go runs it",
		"UNANALYZED":          "do something capslock cannot follow",
	}[kind]
	if words == "" {
		words = "use " + strings.ToLower(kind)
	}
	if detail != "" {
		words += " (" + strings.ToLower(detail) + ")"
	}
	return words
}
