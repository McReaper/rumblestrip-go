package pretool

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// WHY: a deny rule matches the text, so `git -C . push` slipped past `git
// push`, and a split on ; read a commit message as a command. The line is
// parsed as the shell parses it, every command it runs read as the program
// gets its words. A line that doesn't parse could run anything: it fails.
func commands(line string) ([][]string, error) {
	f, err := syntax.NewParser().Parse(strings.NewReader(line), "")
	if err != nil {
		return nil, err
	}
	var out [][]string
	syntax.Walk(f, func(n syntax.Node) bool {
		if err == nil {
			var found [][]string
			found, err = node(n)
			out = append(out, found...)
		}
		return true
	})
	return out, err
}

// WHY: a shell also runs what reaches its input, and an assignment can
// hand git config entries through the environment.
func node(n syntax.Node) ([][]string, error) {
	switch n := n.(type) {
	case *syntax.CallExpr:
		return runs(words(n.Args))
	case *syntax.Stmt:
		return fed(n)
	case *syntax.Assign:
		if n.Name != nil && n.Value != nil {
			return configs([]string{n.Name.Value + "=" + literal(n.Value.Parts, false)}), nil
		}
	}
	return nil, nil
}

// WHY: bash <<EOF runs the here-document's lines, bash <<<'…' its
// here-string.
func fed(s *syntax.Stmt) ([][]string, error) {
	c, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || !runsAShell(words(c.Args)) {
		return nil, nil
	}
	var input []string
	for _, r := range s.Redirs {
		switch {
		case r.Op == syntax.WordHdoc:
			input = append(input, literal(r.Word.Parts, false))
		case r.Hdoc != nil:
			input = append(input, literal(r.Hdoc.Parts, true))
		}
	}
	return commands(strings.Join(input, "\n"))
}

func words(args []*syntax.Word) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, literal(a.Parts, false))
	}
	return out
}

// WHY: what only the run gives, a variable or a substitution, reads as
// nothing: the hook judges what the line says, and the platform holds.
func literal(parts []syntax.WordPart, quoted bool) string {
	var b strings.Builder
	for _, p := range parts {
		switch p := p.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, quoted))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			b.WriteString(literal(p.Parts, true))
		}
	}
	return b.String()
}

// WHY: between double quotes, a backslash escapes only $, `, ", \ and a
// newline; outside quotes, any character.
func unescape(s string, quoted bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// WHY: a program reads as its name alone. A shell given -c runs its
// script, eval its words, a wrapper such as env the program it names.
func runs(w []string) ([][]string, error) {
	if len(w) == 0 {
		return nil, nil
	}
	name := program(w[0])
	switch {
	case isWrapper(name):
		k := 1 + wrapped(w[1:])
		found, err := runs(w[k:])
		return append(configs(w[1:k]), found...), err
	case isShell(name) && slices.ContainsFunc(w[1:], runsAScript):
		return script(w[1:])
	case name == "eval":
		return commands(strings.Join(w[1:], " "))
	case name == "git":
		return git(w[1:]), nil
	}
	return [][]string{append([]string{name}, w[1:]...)}, nil
}

func program(word string) string {
	return strings.TrimSuffix(path.Base(strings.ReplaceAll(word, `\`, "/")), ".exe")
}

var duration = regexp.MustCompile(`^[0-9.]+[smhd]?$`)

// WHY: a wrapper runs the first word after its options, their values, its
// assignments and timeout's duration. A word after an option is its value
// unless the hook reads that program: a refusal at worst, never a miss.
func wrapped(args []string) int {
	for i, a := range args {
		value := i > 0 && strings.HasPrefix(args[i-1], "-") && !judged(a)
		if !value && !strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && !duration.MatchString(a) {
			return i
		}
	}
	return len(args)
}

func runsAShell(w []string) bool {
	if len(w) > 0 && isWrapper(program(w[0])) {
		return runsAShell(w[1+wrapped(w[1:]):])
	}
	return len(w) > 0 && isShell(program(w[0]))
}

func judged(word string) bool {
	n := program(word)
	return n == "git" || n == "gh" || n == "eval" || isShell(n) || isWrapper(n)
}

func isShell(name string) bool {
	return slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, name)
}

func isWrapper(name string) bool {
	return slices.Contains([]string{"env", "command", "exec", "nohup", "nice", "time", "timeout", "sudo", "xargs"}, name)
}

// WHY: a shell runs a script given -c, alone or with other options: -ec.
func runsAScript(option string) bool {
	return strings.HasPrefix(option, "-") && !strings.HasPrefix(option, "--") && strings.Contains(option, "c")
}

// WHY: the script is the first word after -c that is neither an option
// nor -o's value; the words after it are its arguments.
func script(args []string) ([][]string, error) {
	for i := slices.IndexFunc(args, runsAScript) + 1; i < len(args); i++ {
		switch a := args[i]; {
		case slices.Contains([]string{"-o", "+o", "-O", "+O"}, a):
			i++
		case !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "+"):
			return commands(a)
		}
	}
	return nil, nil
}

// WHY: git's own options come before its command, some with a value. -c
// and --config-env set a config key, so each reads as git config.
func git(args []string) [][]string {
	var out [][]string
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		if !joined && i+1 < len(args) && slices.Contains([]string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--attr-source"}, name) {
			i++
			value = args[i]
		}
		if key, _, _ := strings.Cut(value, "="); name == "-c" || name == "--config-env" {
			out = append(out, []string{"git", "config", key})
		}
	}
	return append(out, append([]string{"git"}, args[i:]...))
}

// WHY: git reads config keys from GIT_CONFIG_KEY_<n> and entries from
// GIT_CONFIG_PARAMETERS as from -c.
func configs(words []string) [][]string {
	var out [][]string
	for _, w := range words {
		if name, value, ok := strings.Cut(w, "="); ok && (strings.HasPrefix(name, "GIT_CONFIG_KEY_") || name == "GIT_CONFIG_PARAMETERS") {
			out = append(out, []string{"git", "config", value})
		}
	}
	return out
}

// WHY: a valued short option takes the rest of its word, as -m in -mfix,
// or the next word, an attached one only the rest; a long one in longs the
// next word. Only values git requires are listed: one missed reads as an
// operand or an option, a refusal at worst, never a miss.
type grammar struct {
	valued, attached string
	longs            []string
}

func commitGrammar() grammar {
	return grammar{"mFcCt", "Su", strings.Fields("--file --author --date --message --reedit-message --reuse-message " +
		"--fixup --squash --trailer --template --cleanup --pathspec-from-file")}
}

func pushGrammar() grammar {
	return grammar{"o", "", []string{"--repo", "--recurse-submodules", "--receive-pack", "--exec", "--push-option"}}
}

// WHY: git reads -fu as -f -u. After --, every word is an operand.
func options(args []string, g grammar) (shorts string, longs, operands []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return shorts, longs, append(operands, args[i+1:]...)
		case slices.Contains(g.longs, a):
			longs = append(longs, a)
			i++
		case strings.HasPrefix(a, "--"):
			longs = append(longs, a)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			set, next := g.flags(a[1:])
			shorts += set
			i += next
		default:
			operands = append(operands, a)
		}
	}
	return shorts, longs, operands
}

func (g grammar) flags(cluster string) (set string, next int) {
	j := strings.IndexAny(cluster, g.valued+g.attached)
	switch {
	case j < 0:
		return cluster, 0
	case j == len(cluster)-1 && strings.IndexByte(g.valued, cluster[j]) >= 0:
		return cluster[:j], 1
	}
	return cluster[:j], 0
}

// WHY: git takes a long option by any prefix no other shares, and refuses
// a shared one, so a prefix counts as the option.
func abbreviates(longs ...string) func(string) bool {
	return func(option string) bool {
		return slices.ContainsFunc(longs, func(l string) bool { return strings.HasPrefix(l, option) })
	}
}

// WHY: a refspec writes its destination, after the colon or the whole of
// it, a branch by its short name or under refs/heads/.
func toDefaultBranch(refspec string) bool {
	dst := strings.TrimPrefix(refspec[strings.LastIndex(refspec, ":")+1:], "+")
	dst = strings.TrimPrefix(dst, "refs/heads/")
	return dst == "main" || dst == "master"
}
