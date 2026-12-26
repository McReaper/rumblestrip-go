# Setup in detail

`rumblestrip init` takes three steps, in the repository's clone, and skips each one done: rerun it after each. You run it; the agent can't undo what it sets. `rumblestrip doctor` says what's left, changing nothing.

## 1. Two GitHub Apps, installed on the repository

**The agent's App**: the one the repository names or your machine keeps, else one init creates in your browser. Yours will do: `--client-id <its Client ID>`. It may write code and pull requests, never the workflows or the repository's settings, so it can't change what judges it. The agent's `gh` acts as it, so you can approve what it opens.

**The updates App**: one for all your repositories, which Renovate runs as. Create it in GitHub's Developer settings, without a webhook, able to write contents, pull requests, workflows, issues, checks and commit statuses, and read administration and Dependabot alerts. Give init its Client ID and key: `--updates-client-id`, `--updates-key`. It keeps no copy: delete the key, or keep it off this machine.

## 2. The files the repository keeps

- `.github/workflows/rumblestrip.yml`, `rumblestrip-approval.yml` and `rumblestrip-renovate.yml`: they call Rumblestrip's checks and Renovate at their pin.
- `renovate.json`: Renovate proposes each update a week after release. Rumblestrip merges the Go modules' once green. You approve and merge each Rumblestrip release.
- `.github/CODEOWNERS`: you own the agent's instructions and the CI, so GitHub waits for your approval.
- `.claude/settings.json`: turns Rumblestrip's plugin on, refuses what reaches past it (merging, a force push, skipping hooks, editing `.github/`), and names you co-author of the agent's commits.
- `.rumblestrip/app.json`: names the agent's App by its Client ID, no secret. It's yours.

## 3. The rules GitHub enforces

Once Rumblestrip's workflow is on the default branch:

- **The default branch** takes changes only through a pull request, squash-merged. It needs two checks from GitHub Actions: `Pull request / Check`, every check passed, and `Rumblestrip / Owner approval`, your approval of what is yours.
- **Tags**: only you create or move one, and a published release can't change.
- **A push holding a known secret** is refused, where GitHub offers it: public repositories, or with Secret Protection.
- **Each App's secrets**, so Rumblestrip merges as the agent's App, and Renovate as the updates App.
- Merged branches are deleted. A branch behind its base can be updated.

## The agent's machine

The plugin runs the agent's checks in Rumblestrip's image, like CI. In Claude Code 2.1.324 or later, run `/rumblestrip:setup` once, and again when the pin moves: it pulls the image and installs `gh stack`. Until then, the hooks refuse everything. The image runs on x86-64 only, not in a git submodule.

## Harder to undo: managed settings

The agent could edit `.claude/settings.json`. To keep its refusals and the plugin on anyway, copy [`managed-settings.json`](managed-settings.json) to the machine's managed settings: `C:\Program Files\ClaudeCode\managed-settings.json` on Windows, `/Library/Application Support/ClaudeCode/` on macOS, `/etc/claude-code/` on Linux. An older copy blocks `.rumblestrip/gates.json`: copy it again. Only CI checks the plugin's version.

Settings and hooks only slow the agent; GitHub's rules hold.
