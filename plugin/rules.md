This repository is built on Rumblestrip (github.com/McReaper/rumblestrip-go): its checks judge every change, and only the owner can change them.

Commands (`rumblestrip` runs the version the repository pins):
- `rumblestrip setup`: pulls the image the checks run in, for the version the repository pins; until it has, the hooks refuse every command and edit.
- `rumblestrip check`: every gate the merge check runs but mutation, the same as CI. Each push runs it, and a gate that fails refuses the push with what to fix: push, rather than run it first.
- `rumblestrip spec`: each built scenario of `features/` passes alone, and fails once a value its `Then` steps expect is altered.
- `rumblestrip mutate`: the tests must kill the mutants of the lines you changed.
- `rumblestrip review`: the sheet the owner reads: the spec's changes and what else is theirs to approve.
- Open a pull request with `gh pr create`; one on another branch than the default goes in a stack with the one below, `gh stack link <below> <yours>`, naming every pull request of that stack by its number, bottom to top. Named by number, it pushes nothing, and the check doesn't run again.
- A pull request changes at most 400 lines of production Go, tests and generated files aside, in one module: CI fails a bigger one, approved or not, since the owner reads no code. Split the work before you push it: each part on a branch of its own, on the one below, in the stack, and passing every gate alone. `rumblestrip guard --base <the branch below>` lists a part over the limit under Blocking, with its count, and says nothing of one within it.

Rules no check explains:
- The owner reads the spec, everything in `features/`: the scenarios and their steps, and nothing else. The spec comes first, in its own pull request that changes nothing outside `features/`; the feature is built on top, and changes nothing in `features/` but removing `@wip`. Load the `rumblestrip:new-feature` skill for any feature, the `rumblestrip:new-module` skill for a new module, `rumblestrip:secrets` for a secret.
- A scenario or a step you believe is wrong: never bend the code to it; fix it on the spec branch while its pull request is open, else in a new spec pull request below the build. The owner approves it again.
- Change files with Edit and Write, never through a shell script: after each edit, a hook checks its package and tells you what it broke, before the push does.
- Code only tests reach: delete it with its tests.
- Never silence a check (`//nolint`, `t.Skip`, a build tag): fix the code, or stop and ask. Turn a gate off or on only when the owner asks. Change `.rumblestrip/gates.json`, with their reason, in a pull request of its own: it waits for them, and takes effect once merged.
- A pull request's title is a conventional commit of 72 characters at most, `feat(notes): a blank title is refused`: it becomes the commit's subject on the default branch, and its description the commit's body.
- A pull request merges by itself once its checks pass and the owner approved what is theirs: never merge, never push to the default branch.
