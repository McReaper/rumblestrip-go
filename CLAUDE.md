# CLAUDE.md

Rumblestrip keeps AI-written Go on its rails. Read `docs/rules.md` before changing a rule, and `docs/adr/` before reopening a decision.

## Layout

- `cmd/rumblestrip`: the CLI.
- `cmd/rumblestrip-vet`: the analyzers' multichecker.
- `cmd/rumblestrip-sandbox`: before a tag, judges the pull request that moves the sandbox, a real app on Rumblestrip, to a candidate. Its logic is `internal/sandbox`. CI never runs it.
- `internal/<command>/`: each command's logic, in the package named after it. The exceptions are `pretool` (`hook pre-tool`), `staledocs` (`docs`), `initrepo` (`init`) and `launch` (`plugin`). `pr` and `pin` are no commands: `pr` holds the title gate's rule, and `pin` how an app pins Rumblestrip. `app` and `secrets` only call `internal/platform/`.
- `internal/analyzers/`: Rumblestrip's analyzers. `layout` says which part of an app a package is.
- `internal/lint/`: the golangci-lint, go-arch-lint and gitleaks configs apps run. An app never uses its own.
- `internal/initrepo/files/`: the files `rumblestrip init` writes into an app.
- `internal/platform/`: git, GitHub and the tools, each started in one place, and `finding`, the one type every gate finds.
- `.github/workflows/rumblestrip-*.yml`: the checks an app's CI calls. Their header comments say how they run. Their decisions are `rumblestrip ci`'s, in Go.
- `.github/workflows/ci.yml`: judges and proves a change with its own Rumblestrip, in its own image, without the gates `.rumblestrip/gates.json` turns off. Rumblestrip isn't merged as an app (ADR 12), so `rumblestrip loosened` lists in its summary what a change loosens.
- `renovate.json` and `.github/workflows/renovate.yml`: Renovate, every night, as the updates App.
- `plugin/`: the Claude Code plugin, with its skills, rules and hooks. `plugin/bin/rumblestrip` installs the `rumblestrip` the app pins and hands it each call: `rumblestrip plugin` (`internal/launch`) runs the hooks and the checks in the pin's image, and `app` and `init` on the host. The relay's header says how they agree.
- `template/`: the app template, its own module. Every proof starts from it, and it passes every gate.
- `proof/`: runs each tool through the gate an app's CI runs, on the template and on each case. It also checks `docs/rules.md` against the cases and `tools.txt`.
- `proof/cases/<case>/`: one violation, and the findings it must produce, in `want.txt` (`proof/doc.go` gives the format).
- `tools.txt` and `Dockerfile`: every tool's pinned version, and the image that carries them. A push to main publishes the image as `sha-<commit>`, which an app's gates and the plugin run.

## Rules

- Rumblestrip is for one owner who reads the spec, never the code (ADR 9). When a check misses something, add a check, never more for the owner to read.
- Rumblestrip guards against a careless agent, not a hostile one (ADR 14). A shortcut a careless agent takes gets a check. Code written to hide from a tool doesn't.
- A rule enters `docs/rules.md` only once a case proves it, with the exact finding.
- Mark a case `!isolated` if it changes a file others build on, like go.mod.
- Never run go-mutesting on `template`: it rewrites the source while tests run.
- Rumblestrip passes its own rules: `golangci-lint run --config internal/lint/golangci.yml ./...` and rumblestrip-vet. It also builds for Windows, where its owner runs it: `GOOS=windows go vet ./...`.
- `go get x@latest` can move the `go` line: check go.mod after it, and follow ADR 1.
- Everything in English. Checks are Go, not scripts in another language. Conventional commits.
- This repository's ruleset is `.github/ruleset.json`: a pull request, `ci.yml`'s job green, and no bypass. Apply it with `gh api repos/McReaper/rumblestrip-go/rulesets/26266513 --method PUT --input .github/ruleset.json`. It requires the CI job `rumblestrip`, so renaming one means renaming both.

## Writing

- Short sentences, one idea each. No chains of colons or semicolons.
- The owner reads `README.md`, `docs/guide.md` and `docs/setup.md`. Use plain words and no criterion IDs there.
- `TestTheHumanDocsStayShort` sets each page's word budget. Before adding words to a page, cut some.
- A doc states the rule and why. How it was found or measured goes in the commit.

## Commands

- Everything, as CI runs it: `docker build -t rumblestrip .`, then `docker run --rm -v "$PWD:/work" rumblestrip go test -timeout 30m ./...`.
- Outside the image, `go test -timeout 30m ./...` needs the tools in `tools.txt` on the PATH. The proof package takes longer than go test's default of 10 minutes. Set `ZIZMOR=<path>` if pip put zizmor elsewhere. The race proof runs on Linux only.
- One proof: `go test ./proof/ -run TestGuardReportsEveryCase`.
- Before a tag, try the commit on the sandbox, once it is on main and its image is published. In the sandbox's clone, on a new branch, run `go run github.com/McReaper/rumblestrip-go/cmd/rumblestrip@<commit> init`. It moves every caller to that commit. Push them in a pull request titled `ci: Rumblestrip at <commit>`. Then run `go run ./cmd/rumblestrip-sandbox <pull request number>` here. It judges that pull request's run as your `gh`, and says what is left for the owner.
