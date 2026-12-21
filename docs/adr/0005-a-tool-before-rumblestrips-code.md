# 5. A rule is an existing tool's before it is Rumblestrip's code

## Decision

Rumblestrip writes a check in Go only when no tool it already runs can hold the rule, proven on the rule's case. Whenever a tool can hold the rule, Rumblestrip's code for it goes.

## Why

- Every line Rumblestrip writes is a line someone maintains and an agent can misread. A tool the ecosystem maintains carries its own tests.
- A tool that needs another runtime in every app's CI costs more than the lines it saves.

## What was tried

| Rule | Tool | Result |
| --- | --- | --- |
| A function copied from another module | dupl at 35 tokens | Holds it |
| Keys, certificates and env files committed | a gitleaks path rule | Holds it |
| `t.Skip`, `testing.Short` | forbidigo | Holds it |
| Mutation on changed lines | gremlins | Rejected: it only swaps operators. A statement or a branch no test notices, which go-mutesting removes, is out of its reach (ADR 4) |
| Architecture rules | go-arch-lint | Rejected: on Windows it folds every package into one component |
| The guard's bypasses (`//nolint`, `//go:linkname`, cgo, hidden directories, build tags, generated headers, `TestMain`) | semgrep | Rejected: it needs Python in every app's CI, against about 50 lines in the guard |
| The review sheet, size and module rules | Danger | Rejected: it needs Node, and rules in JavaScript |
| rumblestrip-vet's analyzers | golangci-lint's linters | forbidigo holds ctxroot's rule, outside `cmd/` and tests, so ctxroot went. None holds the others. revive's `max-control-nesting` skips `range`, so it misses `m1-simplicity`, and counts each `else if` a level deeper. revive's `exported` finds a name that repeats its package on functions and types only: on variables and constants it also asks for the doc comments `comments` refuses. gosec misses SQL built through a variable. No linter knows the template's layout, a `WHY:` comment, an error logged and returned, or a test that only checks for errors |
