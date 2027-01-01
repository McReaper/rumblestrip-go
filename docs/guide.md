# The guide

You decide what the app does. The agent decides how, and Rumblestrip checks it. This page is all you need on a pull request.

## Reading a pull request

**Rumblestrip's comment**, at the top, starts with one line:

| It says | It means | You |
| --- | --- | --- |
| ⏳ The checks are running | Rumblestrip is checking the change | wait |
| ✅ Every check passes. **Waiting for you** | Something below is yours to approve | read it, approve |
| ✅ Every check passes. Rumblestrip merges it now | Nothing is yours | nothing |
| ✅ Every check passes. It merges once the pull request below it in the stack has | A build waiting for its spec, or the next part of a big change | nothing |
| ❌ 2 checks fail: Tests, Spec | The agent's code is wrong | nothing: the agent fixes it |
| ✅ Merged into `main` as 051208a | Done | nothing |
| ❌ GitHub refused the merge: … | A rule GitHub enforces said no | read the reason |

Under **For you**, the comment lists what you approve, the spec's scenarios first.

**The label** `human-review` marks the pull requests waiting for you.

**The checks**, at the bottom: one per check (Tests, Spec, Lint…); **Check**, which passes once they all do; and **Rumblestrip / Owner approval**, which waits for you. The run's summary says what each check checks, then what each failing one found.

## Approving

Read the scenarios the comment lists, in the **Files** tab. If they say what you want, approve the pull request (Review changes → Approve); Rumblestrip checks again and merges it. If not, tell the agent what to change: the changed scenarios need your approval again. Rumblestrip may not merge a change to the CI, so you do.

Your approval holds what you read. A file of yours changed afterwards needs it again; the rest doesn't.

Besides the spec, these are yours:

- a step, the code that checks a phrase of a scenario. A spec's pull request holds nothing else: no code merges on your approval;
- a new dependency, with its license, or a change to Go's version;
- a change that gives the app a new power over the outside world, like reaching the network: the comment says which part gains it;
- the agent's instructions and the CI: `AGENTS.md`, `CLAUDE.md`, `.github/`, `.claude/`, `.rumblestrip/`, `renovate.json`, any `.gitattributes` or `go.work`, a tool's settings file, the ADRs;
- a doc the agent would stop rereading. The Docs check has each doc reread once a quarter of the code has changed;
- an MCP tool added, removed, or changed in what it takes, returns or does;
- an incompatible change to a library's API (`pkg/`).

Everything else, the tests included, the checks judge.

To turn a check off or on, ask the agent. It changes `.rumblestrip/gates.json` in a pull request that waits for you. The comment says which check and why.

## When something is stuck

- **A check stays red** after a push: open Check's summary. It says what failed and why: tell the agent.
- **Rumblestrip nightly fails**: each night, the checks read the whole code, not just what changed. Tell the agent.
- **"A job of Rumblestrip did not finish"**: GitHub's runner failed, not the change. Re-run the failed jobs.
- **"No App to merge as"**: the repository gives Rumblestrip none. Run `rumblestrip init` again in its clone.
- **"The merge is still pending"**: re-run the Merge job.
