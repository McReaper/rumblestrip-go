package pretool

import (
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// WHY: a deny rule matches the command's text, so `git -C . push` slipped
// past `git push`, and a line split on ; read a commit message as a
// command. The line is parsed as the shell parses it: every simple command
// it runs, in a pipe, a list, a subshell or a substitution, behind env or
// exec, or in sh -c's script, each word as the program gets it. A line
// that doesn't parse could run anything, so it fails.
func commands(line string) ([][]string, error) {
	f, err := syntax.NewParser().Parse(strings.NewReader(line), "")
	if err != nil {
		return nil, err
	}
	var out [][]string
	syntax.Walk(f, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok && len(c.Args) > 0 && err == nil {
			var found [][]string
			found, err = runs(words(c.Args))
			out = append(out, found...)
		}
		return true
	})
	return out, err
}

func words(args []*syntax.Word) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, literal(a.Parts, false))
	}
	return out
}

// WHY: a word reads as the program gets it, quotes and escapes removed.
// What only the run gives, a variable or a substitution, reads as nothing:
// the hook judges what the line says, and the platform still holds.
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

// WHY: a program reads as its name alone, git after its own options. A
// wrapper such as env or exec runs another program after options of its
// own, some with a value: that program is the first the hook reads. A
// shell given -c runs the commands of its script, eval those of its words.
func runs(w []string) ([][]string, error) {
	name := program(w[0])
	i := slices.IndexFunc(w[1:], judged)
	switch {
	case isWrapper(name) && i >= 0:
		return runs(w[i+1:])
	case isShell(name) && slices.ContainsFunc(w[1:], runsAScript):
		return script(w[1:])
	case name == "eval":
		return commands(strings.Join(w[1:], " "))
	case name == "git":
		return [][]string{withoutGitOptions(w)}, nil
	}
	return [][]string{append([]string{name}, w[1:]...)}, nil
}

func program(word string) string {
	return strings.TrimSuffix(path.Base(strings.ReplaceAll(word, `\`, "/")), ".exe")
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

// WHY: the script is the first word after -c that isn't an option. Every
// such word is parsed: an option's value or the script's argument parses
// as a command the hook doesn't read.
func script(args []string) ([][]string, error) {
	var out [][]string
	for _, a := range args[slices.IndexFunc(args, runsAScript)+1:] {
		if strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+") {
			continue
		}
		found, err := commands(a)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// WHY: git's own options come before its command, some with a value.
func withoutGitOptions(w []string) []string {
	i := 1
	for i < len(w) && strings.HasPrefix(w[i], "-") {
		if slices.Contains([]string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env"}, w[i]) {
			i++
		}
		i++
	}
	return append([]string{"git"}, w[min(i, len(w)):]...)
}

// WHY: git reads -fu as -f -u, and a short option in valued takes the rest
// of its word as its value, as -m does in -mfix. A value in the next word
// reads as an operand or an option: a refusal at worst, never a miss. After
// --, every word is an operand.
func options(args []string, valued string) (shorts string, longs, operands []string) {
	for i, a := range args {
		switch {
		case a == "--":
			return shorts, longs, append(operands, args[i+1:]...)
		case strings.HasPrefix(a, "--"):
			longs = append(longs, a)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			shorts += flags(a[1:], valued)
		default:
			operands = append(operands, a)
		}
	}
	return shorts, longs, operands
}

func flags(cluster, valued string) string {
	if i := strings.IndexAny(cluster, valued); i >= 0 {
		return cluster[:i]
	}
	return cluster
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
