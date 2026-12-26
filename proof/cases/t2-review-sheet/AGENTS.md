# AGENTS.md

notes keeps short notes for people and agents, served as MCP tools (`notes mcp`) and as CLI commands. It is built on the Rumblestrip, github.com/McReaper/rumblestrip-go: Rumblestrip's checks judge every change, and only the owner can change them.

## Where code goes

- `features/`: the spec, the one thing the owner reads: Gherkin scenarios of what the app does, in `notes.feature`, and the steps that run them on the built program, in `notes_test.go`. A scenario tagged `@wip` is approved, not built yet.
- `cmd/notes/`: wiring only, in at most 6 functions. It joins the config, the journal, the modules and the two surfaces. Its `smoke_test.go` builds the program and calls every tool and command with its example.
- `internal/notes/`: the notes module's contract, the only package other code imports.
- `internal/notes/internal/domain/`: the rules, pure: no I/O, no clock, no log.
- `internal/notes/internal/<operation>/`: a folder for each operation, a vertical slice, like `internal/notes/internal/add/`: its `Args`, its `Op` (name, description for agents, effect, example) and its tests. Slices don't import each other.
- `internal/notes/internal/infra/`: every I/O, behind the interfaces the slices declare: files, a database, an outside API, a login provider, a security library. A change that gives the program a new power over the world, like the network, waits for the owner.
- `internal/platform/`: what every module shares, like the op binding and the journal. It knows no module. It also holds the plumbing, like writing a file safely or calling the OS: look there before writing a helper, and add a new one there.
- `pkg/slug/`: a library other programs may import, pure like the domain: its exported API is a contract.
- Tags are lower-case: the tags module normalizes them, never the caller.

Rumblestrip's commands and the rules no check explains come with its Claude Code plugin, `rumblestrip`, which the repository's Claude Code settings, written by `rumblestrip init`, turn on.
