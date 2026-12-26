package check

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/goarchlint"
)

// WHY: go-arch-lint says which component a file is in and what it imports.
// The owner reads which rule that breaks, and why the rule holds.
func archGate(ctx context.Context, o Options) Result {
	r, err := goarchlint.Check(ctx, o.Dir)
	if err != nil {
		return failed(err)
	}
	lines, err := wiringFindings(o.Dir)
	if err != nil {
		return failed(err)
	}
	for _, i := range r.Imports {
		lines = append(lines, fmt.Sprintf("%s:%d: %s", i.File, i.Line, importRule(i)))
	}
	seen := map[string]bool{}
	for _, file := range r.Outside {
		dir := path.Dir(file)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		lines = append(lines, fmt.Sprintf("%s:1: layout: E7: package %s is outside the layout: a module's packages live in "+
			"internal/<m>/internal/<name>, shared code in internal/platform/<name>, libraries in pkg/<name>", file, path.Join(r.Module, dir)))
	}
	return found(lines)
}

func importRule(i goarchlint.Import) string {
	switch {
	case i.Component == "domain":
		return fmt.Sprintf("domain-import: E1: the domain imports %s: it may import the standard library and the module's pkg/ only, "+
			"so its rules run without any framework or I/O", i.Path)
	case i.Component == "library":
		return fmt.Sprintf("library-import: E1: a library imports %s: pkg/ may import the standard library, outside modules "+
			"and pkg/ only, so the domain that uses it reaches nothing else of the app", i.Path)
	case i.Component == "platform":
		return fmt.Sprintf("platform-import: E1: the platform imports module %s: shared code knows no module, "+
			"or it couples every module to that one", i.Path)
	case i.Component == "slice" && strings.Contains(i.Path+"/", "/internal/infra/"):
		return fmt.Sprintf("slice-infra: E2: a slice imports %s: declare the interface the slice needs and let the contract "+
			"pass the infra in, so the slice tests without I/O", i.Path)
	case i.Component == "slice":
		return fmt.Sprintf("slice-import: E2: a slice imports another slice, %s: slices change independently; "+
			"move what both need into the domain, or call the other through the contract", i.Path)
	}
	return fmt.Sprintf("import: E1: the %s imports %s, which the layout forbids", i.Component, i.Path)
}
