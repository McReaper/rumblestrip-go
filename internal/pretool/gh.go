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

var (
	apiMerge = regexp.MustCompile(`pulls/[^/]+/merge\b|(^|/)merges\b|\b(mergePullRequest|enablePullRequestAutoMerge|mergeBranch|enqueuePullRequest)\b`)
	apiRef   = regexp.MustCompile(`git/refs\b|(^|/)contents/|\b(createRef|updateRefs?|deleteRef|createCommitOnBranch)\b`)
	apiRules = regexp.MustCompile(`rulesets|\b(create|update|delete)RepositoryRuleset\b`)
)

// WHY: gh api merges a pull request or a branch, or moves a branch, as gh
// pr merge and git push do, by its endpoint and method, or a GraphQL
// mutation; its other fields are text. A read can't write, whatever it
// reads, but the rulesets.
func api(args []string) Refusal {
	c := apiCallOf(args)
	target := c.endpoint + " " + c.query
	switch {
	case hasUnknown(c.method) || c.writes() && hasUnknown(c.endpoint):
		return built
	case apiRules.MatchString(target):
		return "T2: the rulesets are the owner's: never change them"
	case !c.writes():
		return ""
	case apiMerge.MatchString(target):
		return merging
	case apiRef.MatchString(target):
		return "T2: a branch moves by a push, which the hook judges: push with git"
	case strings.HasSuffix(c.endpoint, "graphql") && (c.input || hasUnknown(c.query) || strings.HasPrefix(c.query, "@")):
		return "T2: a GraphQL query from a file or built at run time can't be told: write it out in -f query="
	}
	return ""
}

type apiCall struct {
	endpoint, method, query string
	fields, input           bool
}

// WHY: with a field or --input, and no method, gh api posts.
func (c apiCall) writes() bool {
	if c.method == "" {
		return c.fields || c.input
	}
	return !strings.EqualFold(c.method, "GET")
}

// WHY: gh api's first word that is neither a flag nor a flag's value is
// its endpoint; a flag takes its value joined, -XPUT or --method=PUT, or
// as the next word.
func apiCallOf(args []string) apiCall {
	var c apiCall
	for i := 0; i < len(args); i++ {
		name, value, joined := apiFlag(args[i])
		if !joined && slices.Contains(strings.Fields("-X --method -f --raw-field -F --field -H --header --input -q --jq -t --template --cache -p --preview --hostname"), name) && i+1 < len(args) {
			i++
			value = args[i]
		}
		c.set(name, value)
	}
	return c
}

func apiFlag(word string) (name, value string, joined bool) {
	switch {
	case strings.HasPrefix(word, "--"):
		return strings.Cut(word, "=")
	case strings.HasPrefix(word, "-") && len(word) > 2:
		return word[:2], word[2:], true
	}
	return word, "", false
}

func (c *apiCall) set(name, value string) {
	switch name {
	case "-X", "--method":
		c.method = value
	case "-f", "--raw-field", "-F", "--field":
		c.fields = true
		if q, ok := strings.CutPrefix(value, "query="); ok {
			c.query = q
		}
	case "--input":
		c.input = true
	default:
		if !strings.HasPrefix(name, "-") && c.endpoint == "" {
			c.endpoint = name
		}
	}
}
