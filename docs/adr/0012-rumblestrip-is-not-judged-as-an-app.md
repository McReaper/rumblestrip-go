# 12. Rumblestrip is not judged as an app

## Decision

Rumblestrip's own repository doesn't run the app process: no review sheet, no owner approval, no merge by the App, no CODEOWNERS, no guard, no docs to reread, no gates file. A change merges through a pull request once `ci.yml` passes, and nobody may bypass that, the owner included. `ci.yml` runs Rumblestrip's lint, analyzers and dead code on its own code, with the change's own rules, checks its workflows and its history, and proves every rule in its own image.

Renovate merges the Go modules' and the tools' updates once `ci.yml` passes. The owner merges every other change: the agent's, the actions' pins, a major.

Rumblestrip still ships the app process, and the sandbox is where it runs.

## Why

- **The agent acts as the owner's account** (#126). GitHub refuses an approval on one's own pull request, so every change of the agent's needing one merged through the admin bypass. A bypass skips the checks too, and it trained everyone to reach for it.
- **The mold protected the wrong files.** An app's harness is its `.github/` and `CLAUDE.md`. Rumblestrip's real harness is what judges every app: `internal/guard`, `internal/lint`, the cases, `docs/rules.md`. Those merged by themselves once green.
- **Its proofs pin each tool's exact findings**, so a tool's update is a change to the code, never an update alone.
- **Every app runs its workflows.** The reusable workflows in `.github/workflows/rumblestrip-*.yml` run in each app's CI, so actionlint and zizmor judge them in Rumblestrip's. gitleaks reads its history.
- **The app's checks don't fit a tool's repository.** Rumblestrip is laid out by command, its cases break the rules on purpose, and nobody approves its changes. Judging it as an app took a gates file to turn six checks off, rereads of its docs on unrelated changes, and a size rule of its own. Its tools catch real bugs in its code; the rest of the app's process caught none.

The friction it showed is the product's too: a major is taken for a new dependency, a power a dependency gains is the owner's to read, and an update's status doesn't say what waits for them. Those get fixed for apps, and proven on the sandbox.

## How

- `ci.yml` runs `rumblestrip check --only golangci-lint,rumblestrip-vet,deadcode`, then actionlint, zizmor and gitleaks with `.gitleaks.toml`, then the proofs.
- No App merges a change of the agent's. The agent merges one only when the owner asks.

## Later

- Once #126 is fixed and the owner's approval asks only what is theirs, Rumblestrip may run the app process again, with a harness that names what judges every app.
