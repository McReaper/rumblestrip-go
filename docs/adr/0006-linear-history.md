# 6. History stays linear: every pull request is squashed

## Decision

Every repository Rumblestrip protects keeps a linear history (`required_linear_history`) and allows squash merges only. In an app, the merge job of `rumblestrip-check.yml` squashes. Rumblestrip's own ruleset, `.github/ruleset.json`, allows nothing else, to the owner and Renovate alike. No rule caps a pull request's commits.

## Why

- A squash lands one commit per pull request, the change its check passed: reverting a change reverts one commit, and `git bisect` never stops on an intermediate commit no check ran on. A rebase merge would land each of the agent's commits, the fixes after a red check included.
- A cap on a pull request's commits would hold the same line only by having the agent rewrite a branch it already pushed after each red check; the squash holds it with no rule to maintain.
- No rumblestrip check reads the default branch's history: each compares the pull request with its base. Merge commits are left out for the history's reader alone.
