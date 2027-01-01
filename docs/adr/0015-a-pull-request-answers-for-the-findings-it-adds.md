# 15. A pull request answers for the findings it adds

## Decision

- On a pull request, a gate that points at lines fails only on a finding the base doesn't have. These gates are the lint, Rumblestrip's analyzers, the architecture, the sweep, dead code, and the checks of workflows and scripts. A finding the base already had fails nothing there, even on a line the change modifies.
- Nil safety and the dependencies' vulnerabilities still judge the whole code. Their tools put places or numbers in what they say, which move with the code, so their findings can't be matched across a change.
- The gates that judge behaviour still judge the whole code: the tests and the spec. A change that breaks an old behaviour fails at once.
- The gates that already read the change stay as they are: the guard, mutation, the secrets, the docs and the title. So does the Rumblestrip files gate, which compares the files with what init writes.
- Each night, the default branch runs every gate on the whole code. What it finds goes into one issue for the agent, updated each night and closed once none is left. It fails no pull request.

## Why

- **A pull request answers for what it did.** Since #231, an analyzer that gained a rule failed the sandbox's update pull request on code nobody touched (#331). That pull request is the owner's to merge, and the owner can't fix code they don't read (ADR 9). Each rule Rumblestrip tightens would do the same to every app. The base, judged by the same Rumblestrip, has the same findings, so the update passes.
- **What a change causes anywhere is its own.** A finding the base doesn't have is the change's, wherever it lands: the last call of a function removed makes that function dead, and the pull request fails.
- **The agent fixes what it broke.** A red check on old code pulls the agent into files its change has nothing to do with. Its fixes leave the pull request's subject, and the owner's sheet grows.
- **The standard doesn't soften.** The nightly run judges every line by every rule. A new rule reaches all the code within a night, and the agent clears the issue as any other work. A baseline of old findings, as #121 proposed, would keep them forever, a second and softer standard.
- **A project that adopts Rumblestrip starts green.** Its old findings land in the nightly issue, not on its first pull request (#121).

## What it gives up

- These gates run twice on a pull request, on the base and on the change. On a small app the time goes into starting the job, and the second run barely shows. On a large one, it adds to CI's time.
- A finding is matched by its rule, its file and what it says, not its line, which moves with the code. A file renamed or moved makes its old findings look new, and the agent fixes them.
- Nil safety and the vulnerabilities fail a pull request on old code. A vulnerability published overnight fails every pull request until its fix merges, which Renovate proposes at once.

## How

- Each of these gates also runs on the base's tree, as the guard extracts it, with the pull request's Rumblestrip and tools. The findings it has there are left out.
- The nightly run is a scheduled workflow that init writes, as it writes Renovate's. It needs to write issues and nothing else.
- This closes #331 and #121.
