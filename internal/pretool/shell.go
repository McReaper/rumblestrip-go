package pretool

import (
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// WHY: a deny rule matches the text, so `git -C . push` slipped past `git
// push`, and a split on ; read a commit message as a command. The line is
// parsed as the shell parses it, each command read as its program gets
// its words, after git's own options.
func commands(line string) ([][]string, error) {
	f, err := syntax.NewParser().Parse(strings.NewReader(line), "")
	if err != nil {
		return nil, err
	}
	var out [][]string
	syntax.Walk(f, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok && len(c.Args) > 0 {
			out = append(out, withoutGitOptions(words(c.Args)))
		}
		return true
	})
	return out, nil
}

func words(args []*syntax.Word) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, literal(a.Parts))
	}
	return out
}

// WHY: a word reads as the shell passes it, its quotes gone. What only the
// run gives, a variable or a substitution, reads as $.
func literal(parts []syntax.WordPart) string {
	var b strings.Builder
	for _, p := range parts {
		switch p := p.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			b.WriteString(literal(p.Parts))
		default:
			b.WriteString("$")
		}
	}
	return b.String()
}

// WHY: git's own options come before its command, -C and -c with a value.
func withoutGitOptions(w []string) []string {
	name := strings.TrimSuffix(path.Base(strings.ReplaceAll(w[0], `\`, "/")), ".exe")
	if name != "git" {
		return slices.Concat([]string{name}, w[1:])
	}
	i := 1
	for i < len(w) && strings.HasPrefix(w[i], "-") {
		if w[i] == "-C" || w[i] == "-c" {
			i++
		}
		i++
	}
	return slices.Concat([]string{"git"}, w[min(i, len(w)):])
}
