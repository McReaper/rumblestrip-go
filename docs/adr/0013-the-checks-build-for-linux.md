# 13. The checks build for Linux

## Decision

The checks build an app for Linux, in Rumblestrip's image. An app may hold files for another system, Windows say. They build, and no check reads them. Rumblestrip itself also builds for Windows in its CI, because its owner runs its CLI there.

## Why

- **One run per tool.** A second system ran again every gate that builds the code, and the proofs that run them, for files an app rarely holds.
- **No refusal.** The guard refused a file for another system, so that no code would escape the checks. That bars an app that needs one, a Windows path or a service.
- **A careless agent hides nothing in a Windows file** (ADR 14). The file is there because the app needs it.

## Consequences

- A file only another system builds gets no check: no lint, no analyzers, no capslock, no tests. Such a file stays small, in `internal/platform/`.
- Tests and mutation run on Linux, as before.
- Checking another system means running the gates that build the code once more, for it.
