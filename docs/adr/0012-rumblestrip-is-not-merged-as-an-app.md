# 12. Rumblestrip is not merged as an app

## Decision

Rumblestrip's own repository doesn't run the app process: no review sheet, no owner approval, no merge by the App, no CODEOWNERS. A change merges through a pull request once `ci.yml` passes, and nobody may bypass that, the owner included. `ci.yml` judges the change with the change's own Rumblestrip and proves every rule in its own image.

Renovate merges the Go modules' and the tools' updates once `ci.yml` passes. The owner merges every other change: the agent's, the actions' pins, a major.

Rumblestrip still ships the app process, and the sandbox is where it runs.

## Why

- **The agent acts as the owner's account** (#126). GitHub refuses an approval on one's own pull request, so every change of the agent's needing one merged through the admin bypass. A bypass skips the checks too, and it trained everyone to reach for it.
- **The mold protected the wrong files.** An app's harness is its `.github/` and `CLAUDE.md`. Rumblestrip's real harness is what judges every app: `internal/guard`, `internal/lint`, the cases, `docs/rules.md`. Those merged by themselves once green.
- **Its proofs pin each tool's exact findings**, so a tool's update is a change to the code, never an update alone.

The friction it showed is the product's too: a major is taken for a new dependency, a power a dependency gains is the owner's to read, and an update's status doesn't say what waits for them. Those get fixed for apps, and proven on the sandbox.

## How

- `ci.yml` reads the base's `.rumblestrip/gates.json`, as an app's CI does, so a change can't turn off a gate that would fail it. A change to that file takes effect once merged.
- `ci.yml` lists, against the base, what a pull request loosens in what judges every app: a case removed, a want removed or loosened, a gate turned off, and a change to `ci.yml` itself. The owner reads the list in the run's summary. It fails nothing, because Rumblestrip's own refactors move and rewrite wants, and a failure would block them.
- No App merges a change of the agent's. The agent merges one only when the owner asks.

## Later

- Once #126 is fixed and the owner's approval asks only what is theirs, Rumblestrip may run the app process again, with a harness that names what judges every app.
