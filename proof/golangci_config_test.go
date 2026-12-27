package proof_test

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const golangciConfig = "../internal/lint/golangci.yml"

// WHY: a linter's case shows the linter fires, not that each rule of its
// config does: a typo in a pkg: or a pattern: refuses nothing, and every
// other proof still passes. So each rule needs a want that matches the
// finding it gives, for what the want names.
type configRule struct {
	linter string
	name   string
	says   string
	proves func(w want) bool
}

func TestEveryConfiguredRuleHasACase(t *testing.T) {
	parallel(t)
	rules := configuredRules(t)
	proven := make([]bool, len(rules))
	for _, w := range wantsOf(golangciTool, loadCases(t)...) {
		hits := provenBy(rules, w)
		if len(hits) > 1 {
			t.Error(ambiguous(w, rules, hits))
			continue
		}
		for _, i := range hits {
			proven[i] = true
		}
	}
	for i, r := range rules {
		if !proven[i] {
			t.Errorf("%s: %s %s: no case under proof/cases wants its finding", golangciConfig, r.linter, r.name)
		}
	}
}

func provenBy(rules []configRule, w want) []int {
	var hits []int
	for i, r := range rules {
		if w.tool == golangciTool+r.linter && r.proves(w) {
			hits = append(hits, i)
		}
	}
	return hits
}

// WHY: a want that matches the findings of two rules proves neither. If
// they say the same, no want can tell them apart: each needs its own words.
func ambiguous(w want, rules []configRule, hits []int) string {
	var names, says []string
	for i, r := range rules {
		if slices.Contains(hits, i) {
			names = append(names, r.linter+" "+r.name)
			says = append(says, r.says)
		}
	}
	slices.Sort(says)
	if says = slices.Compact(says); len(says) == 1 {
		return fmt.Sprintf("case %s: %s matches %s, which say the same %q: give each its own message in %s",
			w.caseName, w, strings.Join(names, " and "), says[0], golangciConfig)
	}
	return fmt.Sprintf("case %s: %s matches the findings of %s: write enough of the message to tell which",
		w.caseName, w, strings.Join(names, " and "))
}

// WHY: each depguard deny entry in every list, each call a forbidigo
// pattern refuses, each revive rule and each sloglint option that refuses
// something.
func configuredRules(t *testing.T) []configRule {
	t.Helper()
	lines := slices.DeleteFunc(strings.Split(readFile(t, golangciConfig), "\n"), func(l string) bool {
		trimmed := strings.TrimSpace(l)
		return trimmed == "" || strings.HasPrefix(trimmed, "#")
	})
	var rules []configRule
	depguard := yamlBlock(t, yamlBlock(t, lines, "depguard"), "rules")
	for _, list := range yamlKeys(depguard) {
		for _, e := range yamlPairs(t, yamlBlock(t, yamlBlock(t, depguard, list), "deny")) {
			rules = append(rules, depguardRule(list, e[0], e[1]))
		}
	}
	for _, p := range yamlPairs(t, yamlBlock(t, yamlBlock(t, lines, "forbidigo"), "forbid")) {
		rules = append(rules, forbidigoRules(t, p[0], p[1])...)
	}
	for _, l := range yamlBlock(t, yamlBlock(t, lines, "revive"), "rules") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(l), "- name: "); ok {
			rules = append(rules, reviveRule(name))
		}
	}
	return append(rules, sloglintRules(t, yamlBlock(t, lines, "sloglint"))...)
}

// WHY: depguard says "import '<path>' is not allowed from list '<list>':
// <desc>", and denies a path that starts with the entry, or, for an entry
// ending in $, the path itself.
var depguardSays = regexp.MustCompile(`^import '([^']+)' is not allowed from list '`)

func depguardRule(list, pkg, desc string) configRule {
	return configRule{"depguard", list + " " + pkg, desc, func(w want) bool {
		path := named(w, depguardSays)
		exact, isExact := strings.CutSuffix(pkg, "$")
		denied := path != "" && (path == exact || !isExact && strings.HasPrefix(path, pkg))
		return denied && w.re.MatchString(fmt.Sprintf("import '%s' is not allowed from list '%s': %s", path, list, desc))
	}}
}

// WHY: forbidigo says "use of `<code>` forbidden because "<msg>"". The code
// is as written, t.Skipf, while the pattern reads its type,
// testing.T.Skipf: the message tells the patterns apart, and the code's
// last name the calls of one pattern. Each call needs a want, or a typo in
// one alternative of a pattern refuses nothing and passes.
var forbidigoSays = regexp.MustCompile("^use of `([^`]+)` forbidden because ")

func forbidigoRules(t *testing.T, pattern, msg string) []configRule {
	t.Helper()
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		t.Fatalf("%s: forbidigo pattern %s: %v", golangciConfig, pattern, err)
		return nil
	}
	var rules []configRule
	for _, call := range lastNames(matches(re)) {
		rules = append(rules, configRule{"forbidigo", fmt.Sprintf("%s (%s)", pattern, call), msg, func(w want) bool {
			code := named(w, forbidigoSays)
			return code != "" && lastName(code) == call &&
				w.re.MatchString(fmt.Sprintf("use of `%s` forbidden because %q", code, msg))
		}})
	}
	return rules
}

// WHY: the strings a pattern matches, each alternative spelled out. A part
// that repeats, as in Fatal.*, and an anchor add nothing to a call's name.
func matches(re *syntax.Regexp) []string {
	switch {
	case re.Op == syntax.OpLiteral:
		return []string{string(re.Rune)}
	case re.Op == syntax.OpCharClass:
		return classMatches(re.Rune)
	case re.Op == syntax.OpCapture:
		return matches(re.Sub[0])
	case re.Op == syntax.OpQuest:
		return append([]string{""}, matches(re.Sub[0])...)
	case re.Op == syntax.OpAlternate:
		var out []string
		for _, sub := range re.Sub {
			out = append(out, matches(sub)...)
		}
		return out
	case re.Op == syntax.OpConcat:
		out := []string{""}
		for _, sub := range re.Sub {
			out = joined(out, matches(sub))
		}
		return out
	}
	return []string{""}
}

// WHY: a class holds its runes as ranges, lo then hi.
func classMatches(ranges []rune) []string {
	var out []string
	for i := 0; i+1 < len(ranges); i += 2 {
		for r := ranges[i]; r <= ranges[i+1]; r++ {
			out = append(out, string(r))
		}
	}
	return out
}

func joined(heads, tails []string) []string {
	var out []string
	for _, h := range heads {
		for _, tail := range tails {
			out = append(out, h+tail)
		}
	}
	return out
}

func lastNames(calls []string) []string {
	var names []string
	for _, c := range calls {
		if !slices.Contains(names, lastName(c)) {
			names = append(names, lastName(c))
		}
	}
	return names
}

func lastName(code string) string {
	return code[strings.LastIndex(code, ".")+1:]
}

// WHY: a want's literal start is the finding as the want spells it,
// unescaped: it names the import or the call.
func named(w want, says *regexp.Regexp) string {
	lit, _ := w.re.LiteralPrefix()
	if m := says.FindStringSubmatch(lit); m != nil {
		return m[1]
	}
	return ""
}

func reviveRule(name string) configRule {
	return configRule{"revive", name, name, func(w want) bool {
		lit, _ := w.re.LiteralPrefix()
		return strings.HasPrefix(lit, name+": ")
	}}
}

// WHY: sloglint's findings for each option this config sets, as v0.12
// words them. An option set without its findings here fails until they're
// added. context names the call it refuses: the cases call Info.
var sloglintSays = map[string][]string{
	"no-mixed-args: true":    {"key-value pairs and attributes should not be mixed"},
	"attr-only: true":        {"key-value pairs should not be used"},
	"no-global: all":         {"default logger should not be used", "global logger should not be used"},
	"context: all":           {"InfoContext should be used instead"},
	"static-msg: true":       {"message should be a string literal or a constant"},
	"key-naming-case: snake": {"keys should be written in snake_case"},
}

func sloglintRules(t *testing.T, lines []string) []configRule {
	t.Helper()
	var rules []configRule
	for _, l := range lines {
		option := strings.TrimSpace(l)
		for _, msg := range sloglintFindings(t, option) {
			rules = append(rules, configRule{"sloglint", fmt.Sprintf("%s (%q)", option, msg), msg, func(w want) bool {
				return w.re.MatchString(msg)
			}})
		}
	}
	return rules
}

func sloglintFindings(t *testing.T, option string) []string {
	t.Helper()
	if keys, ok := strings.CutPrefix(option, "forbidden-keys: ["); ok {
		var msgs []string
		for key := range strings.SplitSeq(strings.TrimSuffix(keys, "]"), ",") {
			msgs = append(msgs, fmt.Sprintf("the %q key is forbidden and should not be used", strings.TrimSpace(key)))
		}
		return msgs
	}
	msgs, ok := sloglintSays[option]
	if !ok {
		t.Errorf("%s: sloglint's %s: no proof knows the findings it gives; add them to sloglintSays", golangciConfig, option)
	}
	return msgs
}

// WHY: golangci.yml is plain YAML that Rumblestrip writes: a key's block is
// the lines indented under it, once comments and blank lines are left out.
func yamlBlock(t *testing.T, lines []string, key string) []string {
	t.Helper()
	start := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == key+":" })
	if start < 0 {
		t.Fatalf("%s: no %s: block", golangciConfig, key)
	}
	end := start + 1
	for end < len(lines) && yamlIndent(lines[end]) > yamlIndent(lines[start]) {
		end++
	}
	if end == start+1 {
		t.Fatalf("%s: the %s: block is empty", golangciConfig, key)
	}
	return lines[start+1 : end]
}

func yamlIndent(l string) int {
	return len(l) - len(strings.TrimLeft(l, " "))
}

// WHY: a block's own keys sit at its first line's indentation; deeper
// lines are theirs.
func yamlKeys(lines []string) []string {
	var keys []string
	for _, l := range lines {
		if yamlIndent(l) == yamlIndent(lines[0]) {
			keys = append(keys, strings.TrimSuffix(strings.TrimSpace(l), ":"))
		}
	}
	return keys
}

// WHY: a deny entry and a forbidigo pattern are each a list item of two
// fields: what is refused, and why.
func yamlPairs(t *testing.T, lines []string) [][2]string {
	t.Helper()
	if len(lines)%2 != 0 {
		t.Fatalf("%s: %q holds an item that isn't two fields", golangciConfig, lines)
	}
	var pairs [][2]string
	for i := 0; i < len(lines); i += 2 {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "- ") || strings.HasPrefix(strings.TrimSpace(lines[i+1]), "- ") {
			t.Fatalf("%s: %q and %q are not one item of two fields", golangciConfig, lines[i], lines[i+1])
		}
		pairs = append(pairs, [2]string{yamlValue(t, lines[i]), yamlValue(t, lines[i+1])})
	}
	return pairs
}

func yamlValue(t *testing.T, line string) string {
	t.Helper()
	_, v, ok := strings.Cut(line, ": ")
	if !ok {
		t.Fatalf("%s: %q is not a key and a value", golangciConfig, line)
	}
	if v = strings.TrimSpace(v); !strings.HasPrefix(v, `"`) {
		return v
	}
	unquoted, err := strconv.Unquote(v)
	if err != nil {
		t.Fatalf("%s: %q: %v", golangciConfig, line, err)
	}
	return unquoted
}
