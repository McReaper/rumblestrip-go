# Rumblestrip's rules

Rumblestrip holds AI-written Go to the criteria below. Each lists what drifts, what checks it, and its proof. A proof is a test under `proof/`, or a case: a folder under `proof/cases/` with one violation and its exact findings. `go test ./...` runs every proof: a tool upgrade that drops a rule fails.

Three levels:

- **Blocking:** a failure stops CI.
- **Partial:** CI checks part of the criterion, and the rest is guided.
- **Guided:** the template or a skill shows the way, and nothing fails.

Out of target are S4 (network authentication), S9 (infrastructure) and the HTTP part of S7: Rumblestrip is for CLIs, MCP servers and libraries.

## Why an agent drifts

- **C1. Volume outruns review.** Nobody checks what no machine checks.
- **C2. The agent optimises for green.** It bypasses any rule it can change.
- **C3. No memory between sessions.** Conventions and decisions must live in the repository.
- **C4. Limited context.** The agent reinvents what it doesn't find.
- **C5. Slow drift.** Each change looks fine, but together they degrade the code.

## The layout

```
cmd/<app>/                         wiring only
internal/<m>/                      a module's contract: the only package other modules import
internal/<m>/internal/domain/      pure: no I/O, no clock, no log
internal/<m>/internal/<feature>/   a vertical slice: Run(ctx, Args) (Out, error), its tool, its command
internal/<m>/internal/infra/       I/O adapters
internal/platform/                 the shared kernel, which knows no module
pkg/<lib>/                         libraries
```

Go's nested `internal/` makes importing another module's inside a compile error. Each operation has one `Args` struct. Its `json` tags make the MCP arguments and the CLI flags (`template/internal/platform/op`).

## Where the rules live

Rumblestrip ships every rule, pinned by version. An app never carries its own:

- `internal/lint/golangci.yml`, the golangci-lint config;
- `cmd/rumblestrip-vet`, Rumblestrip's own analyzers;
- `internal/lint/gitleaks.toml`, the secret rules;
- `internal/lint/go-arch-lint.yml`, the layout;
- `rumblestrip guard`;
- `.rumblestrip/gates.json`, the gates the owner turns off (ADR 11);
- `tools.txt`, every tool's pinned version, which Rumblestrip's image carries.

`rumblestrip check` runs every gate but mutation in Rumblestrip's image, on the agent's machine and in CI, each gate as its own job. A gate turned off shows as off, never as passed. Proof: `TestCheckSkipsTheGatesTheOwnerTurnedOff`, `TestAGateTheOwnerTurnedOffGetsNoJob`, `guard-gates-off`, `TestCheckRunsEveryGateAndFailsOnAny`, `TestCIRunsEachGateOfCheckInAJobOfItsOwn`, `TestRumblestripsJobsRunInTheImageOfTheirCommit`, `TestEachGateJudgesWithTheAppsOwnGo`.

## T2: the agent can't change what judges it (blocking)

Drift (C2): the agent bends tests, thresholds and suppressions to get green.

- **GitHub is the arbiter.**
  - The agent is a GitHub App with access to contents and pull requests, never workflows or administration. `rumblestrip init` creates it; the agent's `gh` and `git` act as it on its repository alone.
  - Proof: `internal/platform/ghapp` tests, `TestTheAgentsGitCommitsAndPushesAsTheApp`.
- **An app's ruleset requires two checks, which only GitHub Actions can report:** `Pull request / Check` and `Rumblestrip / Owner approval`.
  - `rumblestrip init` applies `internal/initrepo/files/ruleset.json`. Code owners review the harness only. Once both pass, Rumblestrip merges it as the App. The owner merges a workflow change.
  - Proof: `TestTheAppsRulesetMergesAGreenChangeAndHoldsWhatIsTheOwners`, `TestTheRequiredCheckNeverSkips`, `TestTheMergeJobMergesAsTheRepositorysAppOrSaysHowToGiveItOne`, `TestAChangeToTheCIIsTheOwnersToMerge`, `TestOnlyTheReviewSheetsJobPostsTheOwnersApproval`, `TestAPullRequestOnAnotherBranchIsInAStackOrTheCheckSaysHow`.
- **Only the owner makes tags and releases:** `ruleset-tags.json` restricts tags, and releases are immutable.
  - Proof: `TestTheTagRulesetLetsOnlyTheOwnerTagARelease`.
- **What's the owner's waits for them, and the rest merges by itself.**
  - `rumblestrip guard` reports changes to:
    - the spec and its steps;
    - the harness;
    - a new dependency;
    - the `go` and `module` lines;
    - a library's API or an MCP tool;
    - a new power over the world, which capslock reads.
  - The owner's approvals since they last requested changes hold those files, powers and API breaks through rebases.
  - A change to the code's tests is free: mutation and the spec's proof judge it.
  - Proof: `guard-spec`, `guard-steps`, `guard-protected`, `guard-renovate`, `guard-gomod`, `guard-capability`, `TestTheMergeCheckKeepsAnApprovalWhileTheProtectedFilesStayAsApproved`, `TestAnApprovedPowerHoldsThroughOtherCodeAndARebaseButNotAnotherPower`, `TestAnApprovalReRunsTheReviewSheetOfTheHeadsRun`, `TestOnlyTheOwnersApprovalsSinceTheyLastRequestedChangesCount`.
- **No bypass in the diff.**
  - `rumblestrip guard` fails on:
    - the comments `//nolint`, `#nosec`, `//lint:ignore` and shellcheck's, and PSScriptAnalyzer's attribute;
    - the directives `//go:linkname` and `//go:debug`, and `import "C"`;
    - a build tag or file name for no target, another system or an architecture;
    - a `_` or `.` directory;
    - a generated-code header outside `gen/`;
    - a `TestMain` or an `init` in a test.
  - gitleaks and zizmor ignore theirs.
  - forbidigo refuses `t.Skip` and `testing.Short`.
  - The guard reads every line added, committed or not, whatever the file's name or `.gitattributes`.
  - Proof: `guard-bypass`, `guard-clean`, `guard-uncommitted`, `guard-attributes`, `guard-nested-attributes`, `guard-names`, `guard-plus-line`, `t2-skipped-tests`, `TestGuardLeavesProtectedChangesToTheOwnerAndFailsOnBypasses`, `TestGuardRefusesTheSuppressionsNoFlagTurnsOff`.
- **Nothing reaches past the type system.**
  - depguard denies `unsafe` and `plugin` everywhere.
  - gomoddirectives forbids a local `replace` and a `godebug` line.
  - bidichk, asciicheck and gocheckcompilerdirectives stop Trojan Source, look-alike names and directives disabled by a space.
  - Proof: `t2-directives`, `t2-gomod`, `s-security`.
- **Apps target Linux and Windows** (ADR 13). Lint, the analyzers, capslock, sweep, deadcode and nilaway build for both. Tests and mutation can't run Windows code on Linux.
  - Proof: `TestGuardRefusesAFileNoCheckBuilds`, `m11-robustness`, `m11-nil`, `m5-windows`.
- **The CI an app keeps stays Rumblestrip's.**
  - The rumblestrip-files gate fails when an app's workflows or plugin pin aren't what its `rumblestrip init` writes.
  - Proof: `TestCheckFailsOnAWorkflowItsRumblestripVersionWouldNotWrite`, `TestTheCIInitWritesPassesTheWorkflowGates`.
- **The plugin guards the agent's machine.**
  - The `pre-tool` hook refuses:
    - merging, pushing to the default branch, changing a ruleset;
    - a force push without a lease;
    - skipping git's hooks, aliases, other config files, push refspecs;
    - editing `.git/`, `.github/`, `.claude/` or `.rumblestrip/` but `gates.json`;
    - lines unparseable or built at run time;
    - a commit with a staged secret.
  - `post-edit` lints each edited package. `pre-tool` runs the full check before each push.
  - Before `rumblestrip setup`, the hooks refuse all else.
  - `.claude/settings.json` holds the deny rules, and `docs/managed-settings.json` where the agent can't undo them.
  - Proof: `TestThePreToolHookRefusesAGestureAndACommitWithAStagedSecret`, `TestThePreToolHookRefusesAPushToTheDefaultBranchWhateverItsName`, `TestThePostEditHookTellsTheAgentWhatItsEditBroke`, `TestThePreToolHookChecksTheWorkBeforeItIsPushed`, `TestThePreToolHookJudgesAnEditWhereItWrites`, `TestThePreToolHookReadsTheHostsPathsAsTheHostDoes`, `TestThePreToolHookLetsTheAgentEditTheGatesAndNoOtherHarnessFile`, `TestTheAgentSettingsDenyBypassesAndThePluginRunsRumblestripsHooks`, `TestTheAgentSettingsLetTheAgentEditTheGatesAndNoOtherRumblestripFile`, `TestThePluginShipsWhatItsManifestsAndHooksName`.

Left to review: the rare change to a rule. A pull request runs its own workflows, so CODEOWNERS on `.github/` stops a weakened CI.

## T3: review stays small (blocking)

Drift (C1): the owner can't read what the agent writes.

- **The owner reads the spec and a short sheet, not the diff.**
  - `rumblestrip review` posts the review sheet. It holds a status line, the spec's scenarios added, changed or removed, and one line for each other change of the owner's, a new dependency with its license.
  - Proof: `t2-review-sheet`, `guard-gates-off`, `TestReviewWritesTheSheetForThePullRequest`, `TestReviewSaysWhereTheOwnersApprovalStands`, `TestReviewListsWhatTheOwnerMustRead`.
- **A pull request that changes the spec changes nothing else**, or code merges unread. CI checks it, running only the gates that judge the spec.
  - Proof: `guard-spec-alone`, `TestCheckRefusesAPullRequestThatChangesTheSpecAndTheCode`, `TestASpecsPullRequestRunsOnlyTheGatesThatJudgeTheSpec`.
- **A run says what failed without its log.**
  - Check's summary lists each failing gate, what it found and who fixes it. Each finding is an annotation on its line.
  - Proof: `TestCheckAnnotatesEachFindingsLineAndWritesTheOwnersSummary`, `TestCheckSaysWhichTestFailedWhereAndWhy`, `TestTheCheckJobNamesTheGatesThatFailedAndSaysWhatComesNext`.
- **Changes stay small.**
  - A pull request changes at most 400 production lines, in one module. Its title is a conventional commit of 72 characters at most.
  - The agent splits a bigger change into a stack. No approval passes it: the owner reads no code.
  - Rumblestrip, as its base's go.mod names it, counts no module, nor its cases and template. Proof: `TestRumblestripCountsItsOwnLinesInNoModule`, `TestAnAppRenamedRumblestripIsStillJudgedAsAnApp`.
  - Proof: `guard-size`, `TestAPullRequestOverTheSizeFailsApprovedOrNotAndIsSplitInAStack`, `TestTheTitleGateWantsAShortConventionalCommit`.

## T1: no drift (blocking)

Drift (C5): many small concessions add up.

Every gate wants zero findings on every change, the template included, and the analyzers fail on code they can't read. Proof: every case, `t1-vet-ill-typed`, `TestTheVetGateFailsOnAPackageThatDoesNotLoad`, `TestTheVetGateFailsWhenItLoadsNoPackage`.

## M6: tests fail when the code breaks (blocking)

Drift: hollow tests, written or changed to pass.

- **Mutation runs on changed lines.**
  - `rumblestrip mutate` runs go-mutesting on a copy of the module. A mutant counts when it starts on a line the change adds. The gate fails under 0.8.
  - The threshold is the template's score, whose living mutants no test could see.
  - Mutants that only drop an `if err != nil` return passing the error on, or the nil check after it, are listed apart (ADR 4).
  - Proof: `m6-weak-test`, `TestMutateFailsAChangeItsTestsDontPin`, `TestMutationReportsEveryLivedMutant`.
- **Each step of the spec can fail.**
  - The spec is Gherkin under `features/`, run by godog on the built program.
  - `rumblestrip spec` runs each scenario alone, then once per value its `Then` steps expect, that value altered, and that run must fail.
  - Proof: `spec-proof`, `spec-untested`, `TestSpecReportsEveryCase`.
- **The spec runs what a change adds.**
  - `rumblestrip spec` builds the program with coverage for the scenarios as written. A line the change adds to a slice or the domain that no scenario runs is behaviour the owner never approved, and fails.
  - What mutation lists apart is left out, and nothing else (ADR 4). The infra, the wiring and the platform stay the unit tests'.
  - Proof: `spec-unreached`.
- **The program people run starts.**
  - Tests run each built program's `--help`, and an MCP server's `mcp` command, which must list a tool.
  - Proof: `m6-broken-program`, `m6-program-wont-start`, `TestTheTemplatesTestsReportEveryCase`.
- **Every test asserts something:** `rumblestrip-vet testassert`. Its package's helpers must assert.
  - Proof: `e6-tests`.
- **No mocks.** depguard denies gomock and testify, so a test's fake implements the interface.
  - Proof: `m3-libraries`.
- **Guided:**
  - property tests with `rapid`, and native fuzzing;
  - the `new-feature` skill: the spec first, in its own pull request, then the build, unit tests first.

No coverage gate: mutation counts uncovered code.

## M1: local simplicity (blocking)

Drift: long functions, stacked conditions.

- gocognit at most 10.
- revive:
  - functions of at most 30 lines;
  - at most 3 arguments, tests included;
  - files of at most 300 lines.
- `rumblestrip-vet nesting` at most 2, counting every control statement.

Proof: `m1-simplicity`.

## M2: readability (partial)

Drift: comments that paraphrase the code, names that stutter.

- `rumblestrip-vet comments` allows `// WHY:` comments only, plus doc comments on a contract's exported API and on a command's package.
- staticcheck's ST checks, misspell and predeclared.
- `rumblestrip-vet pkgname` refuses stuttering names and `utils` packages.
- gofumpt and goimports.

Proof: `m2-readability`, `e7-names`, `fmt-formatting`. Left to review: names, by sample.

## M3: consistency (partial)

Drift: each session brings its own library.

- depguard allows one library per need: slog, the standard errors, go-cmp, the MCP go-sdk and cobra (ADR 2).
- forbidigo refuses `fmt.Print*`.
- modernize.
- tagliatelle wants snake_case JSON, except in infra and the platform, which decode other programs' formats.

Proof: `m3-consistency`, `m3-libraries`.

## M4: one home per rule (partial)

- dupl catches copies of 35 tokens or more inside a package, in production code.
- `rumblestrip sweep` refuses a domain rule copied outside the domain. Slices may share code.
- Plumbing has one home, `internal/platform/`. Elsewhere, forbidigo refuses `os.Rename`, `os.CreateTemp`, `os.Root.Rename` and `filepath.Rel`, and depguard `x/sys/windows` and `x/sys/unix`.

Proof: `m4-duplication`, `m4-copied-rule`, `m4-domain-copy`, `m4-plumbing`. Left to review: a rule rewritten another way.

## M5: minimality (partial)

- unused, unparam, wastedassign and unconvert, and interfacebloat at most 5.
- deadcode, starting from `cmd/`.
- `rumblestrip sweep` reports:
  - code only tests reach, methods included;
  - names a module's inside exports though only their own package uses them.

Proof: `m5-minimality`, `m5-deadcode`, `m5-only-tests`. Left to review: speculative abstractions.

## M7: diagnosability (partial)

- slog only, through depguard.
- sloglint wants attributes, static messages, snake_case keys and no global logger.
- errorlint keeps an error's chain.
- `rumblestrip-vet logreturn` refuses an error that is logged and returned.
- `rumblestrip sweep` refuses a log message written twice.
- forbidigo allows `panic` and `recover` in the platform only, and `os.Exit` in main only.

Proof: `m7-diagnosability`, `m7-duplicate-messages`, `m3-libraries`. Left to review: whether an event deserves a log.

## M8, S10: dependencies and supply chain (blocking)

- govulncheck, on the vulnerabilities the code calls.
- `go mod tidy -diff`, on each line tidy would change.
- The guard holds a new `require` and the `go` and `toolchain` lines for the owner. ADR 1 sets both.
- zizmor and actionlint check workflows: pinned actions, least permissions, no injection.
- `rumblestrip init` has Renovate propose each update a week after release.
- A bot's update, only its signed commits on go.mod, go.sum or pins, runs just the tests, the spec and Dependencies. Its comment comes only when something of the owner's waits.

Proof: `m8-vulnerable-dep`, `m8-untidy`, `t2-gomod`, `guard-gomod`, `guard-toolchain-removed`, `ci-workflow`, `TestRumblestripRunsTheVersionsToolsTxtPins`, `TestABotsDependencyUpdateRunsOnlyWhatShowsItWorks`, `TestABotsBranchCarryingMoreThanTheUpdateRunsEveryGate`, `TestABotsDependencyUpdateGetsACommentOnlyWhenSomethingWaitsForTheOwner`, `TestTheAppsRenovateWaitsAWeekAndLeavesThePinsToTheOwner`. Left to review: every new module.

## M9: traced intent (partial)

- ADRs, and `// WHY:` comments.
- `rumblestrip docs` asks to reread each markdown file once 25% of the code changed since its last reread.
  - At most two docs per change, the oldest first.
  - A change with no code owes none: it gives a doc nothing new to contradict.
  - `.rumblestrip/reread.jsonl` records the rereads.

Proof: `m9-docs-due`, `m9-docs-reread`, `m9-docs-no-code`, `m9-docs-attributes`, `guard-reread-skip`, `TestTheAppCodeOwnersLeaveTheRereadsToTheAgent`. Left to review: whether a reread doc says what the code does.

## M10: testability (blocking)

- depguard (`pure`) keeps the standard library's doors out of the domain and `pkg/`: `os`, `path/filepath`, `net`, `net/http`, `syscall`, `database/sql`, `log/slog`, `reflect` and randomness. capslock holds an outside module's for approval.
- forbidigo refuses `time.Now`, `time.Sleep`, `os.Getenv`, `time.LoadLocation`, `time.Local`, `mime.TypeByExtension`, `mime.ExtensionsByType` and `x509.SystemCertPool` there.
- gochecknoglobals and gochecknoinits.
- *Guided:* the template reads its configuration once, at startup.

Proof: `m10-testability`.

## M11: robustness (blocking)

- errcheck, govet, forcetypeassert, nilerr, nilnil, nilnesserr, containedctx, fatcontext, bodyclose, noctx, sqlclosecheck, rowserrcheck, exhaustive, makezero, durationcheck, reassign and musttag.
- `rumblestrip-vet goroutine`: `go` statements in the platform only.
- forbidigo: no root context outside main.
- nilaway.
- `go test -race`, on Linux.

Proof: `m11-robustness`, `m11-nil`, `m11-race`. Left to review: races in paths no test runs.

## E1, E2, E7: boundaries and structure (blocking)

- go-arch-lint holds the layout:
  - the domain imports the standard library and `pkg/` only;
  - `pkg/` imports only `pkg/` from the app;
  - a slice imports no other slice and no infra;
  - the platform imports no module;
  - every package sits in the layout, and `cmd/` holds only programs of 6 functions at most.
- `AGENTS.md` says where code goes, and the Docs gate checks its paths exist.

Proof: `e1-boundaries`, `e1-agents-paths`, `e7-wiring`. Left to review: where a new feature goes.

## E3: additive extension (guided)

The template's reference slices, `add` and `list`, show where a feature goes. Left to review: changes to shared code.

An app's copy of the template drifts: a platform change reaches it by hand.

## E4: an explicit domain model (partial)

- `rumblestrip-vet typedid`: no domain id of a bare string or integer, except a Parse function's input.
- `rumblestrip-vet domainconv`: outside the domain, a domain type comes from its Parse function, not a conversion, literal, concatenation or generic call.
- The Docs gate checks glossaries define their domain's types.

Proof: `e4-typed-ids`, `e4-glossary`.

## E5: stable contracts (blocking)

- **MCP tools.** The guard holds for the owner a tool added or removed, its arguments, result or effect changed, and a server that answers nothing. Descriptions show as information. A server can lie.
- **Libraries.** An incompatible change, as apidiff reads it, is the owner's.

Proof: `e5-api-break`, `guard-tools`, `guard-tools-unread`, `t2-review-sheet`, `TestApidiffReportsEveryCase`.

## E6: refactorability (partial)

testpackage wants black-box `_test` packages, and there are no mocks. Proof: `e6-tests`.

## Security

- **S1: no secret.**
  - gitleaks runs with Rumblestrip's config on the change's commits and working tree, and before each commit the agent makes.
  - Env files, keys and certificates are refused, whatever they contain.
  - Proof: `s1-secrets`, `s1-sensitive-files`, `TestTheSecretsCheckReadsPastGitattributes`. Left: low-entropy secrets.
- **S2: untrusted input.**
  - gosec rules G107, G110, G304 and G305, plus G204 outside infra and the platform.
  - `rumblestrip-vet sqlconst`: every `database/sql` query is a constant.
  - Proof: `s-security`. Left: a program name taken from input, and SQL built through a helper.
- **S3: a tool says what it does.**
  - An operation declares `ReadOnly`, `Additive` or `Destructive`, with no default, and that becomes its MCP annotations.
  - Guided by the template.
- **S5: crypto and transport.**
  - gosec rules G401, G402, G404 and G501, and forbidigo refuses `InsecureSkipVerify`.
  - Proof: `s-security`.
- **S6: sensitive data.**
  - The `secrets` skill's `Secret` type prints as `[redacted]` through fmt, slog, errors and JSON.
  - Proof: `TestTheSecretsSkillsCodePassesEveryGate`.
- **S7: safe defaults.**
  - gosec rule G108 (pprof).
  - Proof: `s-security`.
- **S8: abuse resistance.**
  - `rumblestrip-vet boundedlist`: a list anywhere in an operation's `Out` needs an `op.Limit`.
  - Proof: `s8-unbounded-list`.
- **S11: audit trail.**
  - The template journals every run of an operation that isn't read-only.
  - Guided.

## Every file has a gate

| Files | Checked by |
| --- | --- |
| Go code | golangci-lint, rumblestrip-vet, go-arch-lint, nilaway, deadcode, govulncheck, mutation |
| Tests | testassert, testpackage, thelper, usetesting, mutation |
| The spec | godog, `rumblestrip spec`, the guard |
| Generated code | linted like the rest; its header allowed only in `gen/`, `*_gen.go` and `*.pb.go` |
| `go.mod`, `go.sum` | gomoddirectives, `go mod tidy -diff`, govulncheck, the guard |
| Workflows | actionlint, zizmor |
| Shell scripts, git hooks | shellcheck (`sh-script`) |
| PowerShell | PSScriptAnalyzer at warning severity (`ps-script`, `TestCheckFailsOnAPowerShellScript`) |
| Any file | gitleaks (`TestCheckFailsOnAWorkflowAScriptAndASecret`) |
| Markdown | the Docs gate (M9, E1, E4) |
| Rumblestrip's or a tool's config, `go.work` | never read, but `.gitleaksignore`; CODEOWNERS on the harness (`TestTheGoGatesReadNoGoWork`) |
| Dockerfiles, IaC | out of target (S9) |

## What stays uncovered

- **Semantic duplication:** dupl only sees tokens.
- **Equivalent mutants:** that's why the gate is a score.
- **Code bent to fit a wrong scenario:** the `new-feature` skill fixes the scenario instead.
- **A unit test weakened with its code:** mutation only sees the lines the change adds.
- **A power the program had, used anew:** only the tests judge it.
- **What the hook can't read:** a script file, earlier git config, a bare `git push`. CI and the ruleset judge it.

## Principles

- A rule that matters fails CI. Docs only say why.
- Every message tells the agent the rule, why it exists, and the fix.
- Thresholds are absolute, on every change.
- Any defect that gets past the gates adds a rule.
- An existing tool comes before Rumblestrip's own code (ADR 5).

## Prior art

- [Harness engineering for coding agent users](https://martinfowler.com/articles/harness-engineering.html), by Birgitta Böckeler.
- [Harness engineering: leveraging Codex in an agent-first world](https://openai.com/en/index/harness-engineering/), by OpenAI.
- [Modular Monolith with DDD](https://github.com/kgrzybek/modular-monolith-with-ddd): the module layout's .NET reference.
