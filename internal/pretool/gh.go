package pretool

import (
	"regexp"
	"slices"
	"strings"
)

const merging Refusal = "T2: a pull request merges by itself once its checks pass and the owner approved what is theirs: never merge it"

// WHY: gh takes its flags anywhere, -R's value with them, so its command
// is the words that are neither.
func ghCommand(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-R" || a == "--repo":
			i++
		case !strings.HasPrefix(a, "-"):
			out = append(out, a)
		}
	}
	return out
}

// WHY: gh repo sync --force resets a branch on GitHub to another's, and an
// alias names a command the hook never reads.
func gh(args []string) Refusal {
	c := ghCommand(args)
	switch {
	case slices.ContainsFunc(c[:min(2, len(c))], hasUnknown):
		return built
	case len(c) > 0 && c[0] == "api":
		return api(args)
	case len(c) < 2:
		return ""
	case c[1] == "merge" && (c[0] == "pr" || c[0] == "stack"):
		return merging
	case c[0] == "repo" && c[1] == "sync" && slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--force") }):
		return "T2: a forced sync rewrites what others built on: sync without --force"
	case c[0] == "alias" && (c[1] == "set" || c[1] == "import"):
		return "T2: a gh alias hides what gh runs: run the gh command itself"
	}
	return ""
}

var (
	apiMerge = regexp.MustCompile(`pulls/[^/]+/merge\b|(^|/)merges\b|(?i:mergepullrequest|automerge)`)
	apiRef   = regexp.MustCompile(`git/refs\b|(?i:updaterefs?\b)`)
)

// WHY: the API merges a pull request or a branch, and moves a branch, as
// gh pr merge and git push do; any word may be the endpoint.
func api(args []string) Refusal {
	switch {
	case slices.ContainsFunc(args, hasUnknown):
		return built
	case slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "rulesets") }):
		return "T2: the rulesets are the owner's: never change them"
	case slices.ContainsFunc(args, apiMerge.MatchString):
		return merging
	case slices.ContainsFunc(args, apiRef.MatchString):
		return "T2: a branch moves by a push, which the hook judges: push with git"
	}
	return ""
}
