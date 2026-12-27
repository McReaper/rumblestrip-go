package check

import (
	"context"
	"path"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/goarchlint"
)

// WHY: go-arch-lint says which component a file is in and what it imports.
// The owner reads which rule that breaks, and why the rule holds.
func archGate(ctx context.Context, o Options) Result {
	r, err := goarchlint.Check(ctx, o.Dir)
	if err != nil {
		return failed(err)
	}
	fs, err := wiringFindings(o.Dir)
	if err != nil {
		return failed(err)
	}
	for _, i := range r.Imports {
		f := importRule(i)
		f.File, f.Line = i.File, i.Line
		fs = append(fs, f)
	}
	seen := map[string]bool{}
	for _, file := range r.Outside {
		dir := path.Dir(file)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		fs = append(fs, finding.Finding{
			Rule: "layout", Criterion: "E7", File: file, Line: 1, Subject: "package " + path.Join(r.Module, dir) + " is outside the layout",
			Fix: "a module's packages live in internal/<m>/internal/<name>, shared code in internal/platform/<name>, libraries in pkg/<name>",
		})
	}
	return Result{Findings: unique(fs)}
}

func importRule(i goarchlint.Import) finding.Finding {
	switch {
	case i.Component == "domain":
		return finding.Finding{
			Rule: "domain-import", Criterion: "E1", Subject: "the domain imports " + i.Path,
			Fix: "it may import the standard library and the module's pkg/ only, so its rules run without any framework or I/O",
		}
	case i.Component == "library":
		return finding.Finding{
			Rule: "library-import", Criterion: "E1", Subject: "a library imports " + i.Path,
			Fix: "pkg/ may import the standard library, outside modules and pkg/ only, so the domain that uses it reaches nothing else of the app",
		}
	case i.Component == "platform":
		return finding.Finding{
			Rule: "platform-import", Criterion: "E1", Subject: "the platform imports module " + i.Path,
			Fix: "shared code knows no module, or it couples every module to that one",
		}
	case i.Component == "slice" && strings.Contains(i.Path+"/", "/internal/infra/"):
		return finding.Finding{
			Rule: "slice-infra", Criterion: "E2", Subject: "a slice imports " + i.Path,
			Fix: "declare the interface the slice needs and let the contract pass the infra in, so the slice tests without I/O",
		}
	case i.Component == "slice":
		return finding.Finding{
			Rule: "slice-import", Criterion: "E2", Subject: "a slice imports another slice, " + i.Path,
			Fix: "slices change independently; move what both need into the domain, or call the other through the contract",
		}
	}
	return finding.Finding{Rule: "import", Criterion: "E1", Subject: "the " + i.Component + " imports " + i.Path + ", which the layout forbids"}
}
