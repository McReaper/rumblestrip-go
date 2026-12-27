# 4. Mutation testing with go-mutesting, on a copy, on changed code

## Decision

`rumblestrip mutate` runs go-mutesting on a copy of the module, in the packages a change touches. The copy holds the files git sees, tracked or new, so build outputs aren't copied.

- A mutant counts only if it starts on a line the change adds, so old code's survivors never fail a new change.
- A mutant that only removes the return of an `if err != nil` block passing the error on, as is or wrapped in words, isn't counted, and the report says how many there were. Nor is one that removes the return of the nil check right after it, on the value the same call returned: nilaway asks for that check, and no test can make the call answer nil without an error (#128). The spec's reach leaves out the same blocks.
- The gate fails under `--min`, 0.8, which the template calibrates (`docs/rules.md`, M6). It's a score rather than zero survivors, because some mutants change nothing a test could see.

## Why

- go-mutesting removes statements, branches and expressions. The hollow test an agent writes most leaves a statement unchecked, a save or a refusal. Removing that statement is what finds it.
- go-mutesting writes each mutant over the source file while the tests run, and rapid saves its failing inputs under `testdata/`. Running it on the real tree would leave both behind, so it runs on a copy.
- In Go, every `if err != nil { return err }` is a branch that lives unless a test makes the call fail. Failing a disk or system call in a test rarely pays off. Meanwhile, the compiler refuses an unused `err`, and errcheck and ineffassign refuse a dropped one.

## Rejected

gremlins is faster and has `--diff` and thresholds, but it only swaps operators. It leaves statements and branches alone on purpose: in Go, removing one often breaks the build, and gremlins makes only mutants that compile. The rest of this ADR is how go-mutesting's removals are kept to the ones that matter.

Reopen this choice if the fork Rumblestrip pins, avito-tech's, stops, if gremlins learns to remove statements, or if mutation grows too slow for the merge check.

## Consequences

- A mutant counts on the line where it starts. Removing a block whose first line the change left alone isn't counted.
- An error's return goes untested by mutation. A refusal, such as `errors.Is(err, fs.ErrExist)` or a sentinel error, is behaviour, so it stays counted.
- Each mutant means a recompile plus the package's tests. That's why the gate runs in the merge check, not in the check before the agent's push.
- go-mutesting counts a failing test as a kill, so the tests run once on the copy first, and the gate fails if they fail there. The copy keeps each file's mode, but it has no `.git` and none of the files git ignores. A test that needs them fails the gate.
- go-mutesting also counts a test it stops as a kill. Each mutant's tests get its default 10 seconds plus twice the slowest package's first run.
- A changed package with no Go file that builds on the system the gate runs on, one only for Windows say, isn't mutated. The report names it.
