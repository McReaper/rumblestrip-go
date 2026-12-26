# The guide

You decide what the app does. The agent decides how, and Rumblestrip checks it. This page is all you need on a pull request.

## Reading a pull request

**Rumblestrip's comment**, at the top, starts with one line:

| It says | It means | You |
| --- | --- | --- |
| ⏳ The checks are running | Rumblestrip is checking the change | wait |
| ✅ Every check passes. **Waiting for you** | Something below is yours to approve | read it, approve |
| ✅ Every check passes. Rumblestrip merges it now | Nothing is yours | nothing |
| ✅ Every check passes. It merges once the pull request below it in the stack has | A build waiting for its spec | nothing |
| ❌ 2 checks fail: Tests, Spec | The agent's code is wrong | nothing: the agent fixes it |
| ✅ Merged into `main` as 051208a | Done | nothing |
| ❌ GitHub refused the merge: … | A rule GitHub enforces said no | read the reason |

Under **For you**, the comment lists what you approve: the spec's scenarios first, then anything else that is yours.

**The label** `human-review` marks the pull requests waiting for you: filter by it.

**The checks**, at the bottom of the conversation: one per check (Tests, Spec, Lint…); **Check**, which passes once they all do; and **Rumblestrip / Owner approval**, which waits for you. The run's summary lists every check with what it checks, then what each failing one found.

## Approving

Read the scenarios the comment lists, in the **Files** tab. If they say what you want, approve the pull request (Review changes → Approve); Rumblestrip checks again and merges it. If not, tell the agent what to change: the changed scenarios need your approval again.

Your approval holds what you read. A file of yours changed afterwards needs it again; the rest doesn't.

Besides the spec, these are yours:

- a step, the code that checks a phrase of a scenario: the comment names the phrase. A spec's pull request holds nothing else, so no code merges on your approval;
- a new dependency, with its license, or a change to Go's version;
- a change that gives the app a new power over the outside world, like reaching the network: the comment says which part gains it;
- the agent's instructions and the CI: `AGENTS.md`, `CLAUDE.md`, `.github/`, `.claude/`, `.rumblestrip/`, `renovate.json`, any `.gitattributes`, the ADRs;
- a doc the agent would stop rereading. The Docs check makes it reread each doc once a quarter of the code has changed;
- an incompatible change to a library's API (`pkg/`);
- a change of more than 400 lines of code.

Everything else, the tests included, the checks judge.

To turn a check off, ask the agent. The change to `.rumblestrip/gates.json` waits for your approval, and the summary shows the check as off.

## When something is stuck

- **A check stays red** after the agent's push: open Check's summary. It says which check, what it wants, and what it found: that's what to tell the agent.
- **"A job of Rumblestrip did not finish"**: GitHub's runner failed, not the change. Re-run the failed jobs.
- **"No App to merge as"**: the repository gives Rumblestrip no App to merge with. Run `rumblestrip init` again in its clone.
- **"The merge is still pending"**: re-run the Merge job.
- **"Not in a stack"**: the agent didn't stack the pull request on the one below it. Tell it.
