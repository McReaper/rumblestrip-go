# 13. Apps target Linux and Windows

## Decision

An app built on Rumblestrip runs on Linux and Windows, on any architecture. `guard.Systems()` names the two. The guard refuses a file that builds for any other system, for one architecture only, or for neither of the two. A build tag, a file name's suffix and a Go version tag all count.

## Why

- **A check reads only the files its build holds.** Lint, the analyzers, capslock, sweep, deadcode and nilaway build the code for one system and one architecture a run. A `_darwin.go` file or a `//go:build arm64` line escapes all of them.
- **Two systems cover CLIs and MCP servers.** Their users run Linux and Windows, and the agent's machine and CI run Linux, in Rumblestrip's image. macOS would need a runner of its own for each gate.
- **No architecture.** The image is amd64 only. Code for one architecture would be read on amd64 alone, and an app has no reason to hold any.

## Consequences

- Each gate that builds the code runs once per system and merges what each run finds. It costs about one more run of the tool.
- Tests and mutation can't run Windows code on Linux. A Windows file gets every static check, not its tests.
- Adding a system means adding it to `guard.Systems()`, with a runner for the tests it brings.
