# 14. Rumblestrip guards against a careless agent, not a hostile one

## Decision

- Rumblestrip assumes the agent means well and takes shortcuts. It wants green (C2), forgets between sessions (C3), sees part of the code (C4), and lets small concessions add up (C5). Every check exists to catch what such an agent does on its own: a long function, a hollow test, a skipped test, a `//nolint` when it is stuck, a new dependency, a new power over the world, a copy of a rule.
- Rumblestrip doesn't defend against an agent that works to deceive it. Code written to hide from a tool is out of scope: a `//line` directive, reflection to reach a function, a test that hashes its own source, a quoted module path, a file named to dodge a count.
- What GitHub enforces stays the arbiter, whatever the agent intends: the App's permissions, the ruleset, CODEOWNERS. The plugin's hooks and the local checks give early feedback. They are no wall.
- A finding gets a fix when a careless agent would plausibly cause it. One that needs intent is closed as out of scope, citing this decision.
- A rule pays for itself. One that costs more code, CI time or owner reading than the shortcuts it stops goes.

## Why

- **Static analysis can't win against intent.** Each bypass closed opens another, and each defense adds code, CI time and things for the owner to approve. That cost lands on every app, on every change.
- **Shortcuts are what goes wrong.** An agent under pressure to get green suppresses a finding, skips a test or weakens one. It rarely forges. The checks that stop shortcuts are cheap and catch real drift.
- **A hostile agent would deceive a reviewer too.** ADR 9 gives up code review. Reading the code was never a defense against code written to mislead its reader.
- **GitHub's limits hold at no cost to Rumblestrip.** The agent can't change workflows, rulesets or tags, and can't merge what waits for the owner. Those limits don't depend on reading the agent's code right.

## What it gives up

- An agent turned hostile, by a prompt injection in an issue or a library's docs, can write code that passes every check. It still can't change the CI, merge what waits for the owner, or tag a release. Its new dependencies and its new powers reach the owner when it doesn't hide them.
- Each rule's limits are written next to it in `docs/rules.md`, not closed one by one.

## Later

- A model may raise a change to the owner on what the checks can't see, never clear one (ADR 10).
