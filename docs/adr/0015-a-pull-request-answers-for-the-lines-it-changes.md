# 15. A pull request answers for the lines it changes

## Decision

- On a pull request, a gate that points at lines fails only on a line the change adds or modifies, against its merge base. A finding on a line it leaves as it was fails nothing there. These gates are the lint, Rumblestrip's analyzers, the architecture, the sweep, dead code, nil safety, and the checks of workflows and scripts. Each runs once.
- The dependencies' vulnerabilities still judge the whole code. A vulnerability names a module, not a line, so it can't be pinned to what the change did.
- The gates that judge behaviour still judge the whole code: the tests and the spec. A change that breaks an old behaviour fails at once.
- The gates that already read the change stay as they are: the guard, mutation, the secrets, the docs and the title. So does the Rumblestrip files gate, which compares the files with what init writes.
- Each night, the default branch runs every gate on the whole code. It fails on any finding, GitHub tells the owner, and the owner hands it to the agent. It fails no pull request.

## Why

- **A pull request answers for what it did.** Since #231, an analyzer that gained a rule failed the sandbox's update pull request on code nobody touched (#331). That pull request is the owner's to merge, and the owner can't fix code they don't read (ADR 9). Each rule Rumblestrip tightens would do the same to every app.
- **The agent fixes what it broke.** A red check on old code pulls the agent into files its change has nothing to do with. Its fixes leave the pull request's subject, and the owner's sheet grows.
- **The standard doesn't soften.** The nightly run judges every line by every rule. A new rule reaches all the code within a night, and the agent clears it as any other work. A baseline of old findings, as #121 proposed, would keep them forever, a second and softer standard.
- **A project that adopts Rumblestrip starts green.** Its old findings fail the nightly run, not its first pull request (#121).
- **CI reads no more than today.** Each gate runs once.

## What it gives up

- A change can cause a finding on a line it doesn't touch: the last call of a function removed makes that function dead, a nil passed to old code makes it unsafe there. The pull request passes, and the nightly run finds it the next morning. A careless agent doesn't aim for that gap (ADR 14), and it closes within a night.
- A finding already on a line the change modifies fails it, though the change didn't cause it. The agent fixes it while it's there.
- A vulnerability published overnight fails every pull request until its fix merges, which Renovate proposes at once.

## How

- Each gate runs as today. Rumblestrip keeps, of its findings, those on an added or modified line, as the guard's diff gives them, and those on a whole file the change touches.
- Locally, `rumblestrip check` judges the whole code, as the nightly run does, so the agent sees what it fixes.
- The nightly run is a scheduled workflow that init writes, as it writes Renovate's. It reads the code and writes nothing. A failure opens no issue: GitHub's notice and the run's summary say what to fix.
- This closes #331 and #121.
