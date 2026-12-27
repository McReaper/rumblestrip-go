---
name: new-feature
description: How to add or change a feature of this app, spec first. The spec is everything in features/, the Gherkin scenarios and the steps that run them, the one thing the owner reads and approves; an operation is one MCP tool and its CLI command, from one arguments struct. Use when asked to add a feature, a tool, a command or an operation, or to change what an existing one does or accepts.
---

# A feature, spec first

The owner reads the spec and nothing else: everything in `features/`, the scenarios in `features/*.feature` and the steps that run them in `features/*_test.go`. They approve what the app does there, and what each step checks. The code and its unit tests are judged by the machines: `rumblestrip check`, `rumblestrip mutate`.

## 1. Write the spec

On a branch from the default branch, `spec/<feature>`, add or change scenarios in `features/<module>.feature`:

- one scenario per behaviour a user would notice, named as that behaviour;
- in the user's words: what they do and what they see, not flags or JSON;
- every `Then` says what it expects with a value, a quoted text or a number: `Then it is refused with "the limit is 80"`. Rumblestrip alters each value and checks the scenario then fails; a `Then` with no value is refused;
- a new scenario is tagged `@wip`: approved, not built yet. The spec's test leaves it out.

Write the steps of each new phrase in `features/*_test.go`, like the ones there: one method per step, bound by a pattern that takes any value (`"([^"]*)"`, `(\d+)`), driving the built program from the command line or over MCP. They compile now and run once their scenario is built. The owner approves them with the scenarios: a step decides what its scenario checks.

The spec branch changes nothing outside `features/`. CI refuses a pull request that changes the spec and anything else: the owner would approve code they never read.

Commit it. It goes to GitHub with the build, in one push (section 4).

## 2. Build it on top

Branch from the spec branch: `feat/<feature>`.

- Remove the `@wip` tag of each scenario you build: that is free. Change nothing else in `features/`, scenario or step: that is the spec's, on the spec branch (see "When something is wrong").
- Write the slice, its unit tests first (section 3). Each test fails on something it checks, not only on an error.
- A pull request changes at most 400 lines of production Go, tests and generated files aside, in one module. CI fails a bigger one, approved or not: the owner reads no code. Plan a bigger build in parts before you write it, each on a branch of its own on the one below (`feat/<feature>-2` on `feat/<feature>`), each within the limit. Each part passes every gate alone: its code is wired and reached, never waiting for the next part. `rumblestrip guard --base <the branch below>` lists a part over the limit under Blocking, with its count, and says nothing of one within it.

## 3. The slice

In a new slice, `internal/<module>/internal/<feature>/`, follow `internal/notes/internal/list/`:

- `Args`: its `json` tags are the MCP arguments and the CLI flags, its `jsonschema` tags the descriptions agents read. An optional argument is a pointer (`*int`, `*string`), nil when not given. The binding knows `string`, `int`, `bool`, `[]string`, those two pointers and `*op.Limit`: another type fails `TestEveryToolIsACommandWithTheSameArguments`, and teaching the binding a new one is a platform change. An operation whose `Out` holds a list takes a `Limit *op.Limit`, read with its `Within`, which applies a default and a maximum: never a copy of it.
- `Out`: what the operation returns.
- The interface it needs from the infra, declared in the slice, named for what it does (`Saver`, `Reader`).
- `New`, then `Op()`: the name (`verb_noun`, snake_case), a description written for an agent (what it does, what it refuses), the effect (`op.ReadOnly`, `op.Additive`, `op.Destructive`), and an `Example`: one realistic call, which agents read in the tool's schema. The binding refuses an operation without one, and journals every operation that isn't read-only.
- `Run`: it turns every input into a domain type through the domain's `Parse` function, never by conversion.
- Its tests, in the black-box package `<feature>_test`: fakes of the interfaces the slice declares, never a mock library.

Then wire it in the module's contract, `internal/<module>/<module>.go`: `Register` and `Commands`. Rumblestrip compares the tools the built program lists with the base's: a tool added or removed, or a change to its arguments, its result or its effect, is the owner's to approve, and the sheet says which. It shows a new description too, which the agent's model obeys, with nothing to approve. The module's own golden test of its tools fails until you rerun it with `-update`: nothing else relies on it.

## 4. Push, then open the pull requests

- `rumblestrip mutate`: the new lines' mutants must die. A mutant that lives is a behaviour no test pins: add the test, or delete the code if nothing needs it.
- `rumblestrip review`: the sheet the owner reads. On the build's pull request it lists only what the build changes in the tools, if anything.
- Push both branches at once, from the build branch: `git push -u origin spec/<feature> feat/<feature>`, and every part's branch, from the top one. The push runs `rumblestrip check` first on the branch you are on, which holds the spec too: every gate, and a gate that fails refuses it with what to fix. Running the check yourself before only doubles its time. It runs `rumblestrip spec`, which runs each built scenario alone, then once per value its `Then` steps expect, that value altered: it must pass as written and fail altered. A step that passes whatever it is told checks nothing. Every line you add to a slice or the domain must run in a scenario as written: one that none runs is behaviour the owner hasn't approved, a refusal, a limit or a default they never read. Give it a scenario, a spec change they approve, or remove it.
- Open the spec's pull request: `gh pr create --head spec/<feature> --title "spec(<module>): <the behaviour, in the user's words>" --body-file <file>`. The title is a conventional commit of 72 characters at most, or the check refuses it. The description says in one line what the feature is for. If the request leaves something open, a limit or what is refused, write the scenario you would choose and say so there: the owner decides. Write `@wip` in backticks there, as any `@name`: GitHub notifies the account a bare one names. Once they approve it, the pull request merges by itself.
- Open the build's on the spec branch: `gh pr create --base spec/<feature> --head feat/<feature> --title "feat(<module>): …" --body-file <file>`, and each part's on the branch below it.
- Stack them by their numbers, bottom to top: `gh stack link <the spec's number> <the build's number>`, then every part's. Named by number, it pushes nothing, so the check doesn't run again. The check fails a pull request on another branch that is in no stack. When the spec's pull request is in a stack already, name every pull request of it first: `gh stack link` says which. Once the spec merges, GitHub rebases the build onto the default branch, and its check runs again.

The build's pull request merges by itself once its checks pass.

## When something is wrong

- **A unit test is wrong**: fix it in the pull request where you find it, and say why in its description.
- **A scenario or a step is wrong**, or can't hold: never bend the code around it. Fix it on the spec branch while its pull request is open, or in a new spec pull request below the build once it merged, and say why in one line: the owner approves it again. Never in the build's pull request: CI refuses one that changes the spec and the code.
