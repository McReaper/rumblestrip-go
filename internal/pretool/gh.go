package pretool

import (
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
// alias names a command the hook never reads. A group's command is named
// by two words, the others' by one.
func gh(args []string) Refusal {
	c := ghCommand(args)
	named := c[:min(2, len(c))]
	if len(c) > 0 && slices.Contains([]string{"api", "browse", "status", "completion"}, c[0]) {
		named = c[:1]
	}
	switch {
	case slices.ContainsFunc(named, hasUnknown):
		return built
	case len(c) > 0 && c[0] == "api":
		return api(args[slices.Index(args, "api")+1:])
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

// WHY: the rulesets are the owner's, whatever gh api does with them.
func api(args []string) Refusal {
	if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "rulesets") }) {
		return "T2: the rulesets are the owner's: never change them"
	}
	return ""
}
