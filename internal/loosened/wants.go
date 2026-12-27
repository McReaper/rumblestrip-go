package loosened

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
)

// WHY: a want is "<tool> <file>:<line> <regexp>", as proof/doc.go says. The
// file's name may hold a space, and the line is a number or a Go string.
var wantFields = regexp.MustCompile(`^(\S+) (.*?):(\d+|"(?:[^"\\]|\\.)*") (.+)$`)

type want struct{ tool, file, line, re string }

func (w want) String() string {
	if w.file == "" {
		return w.tool
	}
	return w.tool + " " + w.file + ":" + w.line + " " + w.re
}

// WHY: a want pins a finding's message at a place. A change keeps both,
// moves the message to another line, or rewrites it in its place.
func (w want) itself() want { return w }

func (w want) message() want {
	w.line = ""
	return w
}

func (w want) place() want {
	w.re = ""
	return w
}

// WHY: "!expect-none <tool>" wants that tool to find nothing, so it is
// kept whole. A comment or another directive wants nothing. The list is
// never nil, nor any copy of it, so nilaway sees an index into it is safe.
func wantsIn(text string) []want {
	out := []want{}
	for l := range strings.Lines(text) {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "!expect-none ") {
			out = append(out, want{tool: l})
			continue
		}
		m := wantFields.FindStringSubmatch(l)
		if m != nil && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "!") {
			out = append(out, want{m[1], m[2], m[3], m[4]})
		}
	}
	return out
}

// WHY: a want that moves to another line, as the template changes, still
// wants its finding, and one whose message changes in its place wants less
// only when it matches more.
func compare(name string, before, after []want) []string {
	before, after = unmatched(before, after, want.itself)
	before, after = unmatched(before, after, want.message)
	var out []string
	for _, w := range before {
		i := slices.IndexFunc(after, func(n want) bool { return n.place() == w.place() })
		if i < 0 {
			out = append(out, "The case "+guard.CodeSpan(name)+" no longer wants "+guard.CodeSpan(w.String())+".")
			continue
		}
		if looser(w.re, after[i].re) {
			out = append(out, "The case "+guard.CodeSpan(name)+" wants less at "+guard.CodeSpan(w.tool+" "+w.file+":"+w.line)+": "+
				guard.CodeSpan(after[i].re)+" matches more than "+guard.CodeSpan(w.re)+".")
		}
		after = slices.Delete(after, i, i+1)
	}
	return out
}

// WHY: two wants alike pair with two alike, one each.
func unmatched(before, after []want, key func(want) want) (gone, added []want) {
	added = append([]want{}, after...)
	for _, w := range before {
		i := slices.IndexFunc(added, func(n want) bool { return key(n) == key(w) })
		if i < 0 {
			gone = append(gone, w)
			continue
		}
		added = slices.Delete(added, i, i+1)
	}
	return gone, added
}

// WHY: whether a regexp matches every string another matches is costly to
// decide. Strings built from each one's syntax tell most rewrites apart:
// the new one matches more when it matches all the old one's, and the old
// one misses one of its own.
func looser(before, after string) bool {
	b, a := samples(before), samples(after)
	return len(b) > 0 && len(a) > 0 && matchesAll(after, b) && !matchesAll(before, a)
}

func matchesAll(pattern string, ss []string) bool {
	re, err := regexp.Compile(pattern)
	return err == nil && !slices.ContainsFunc(ss, func(s string) bool { return !re.MatchString(s) })
}

func samples(pattern string) []string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil
	}
	if re = re.Simplify(); re == nil {
		return nil
	}
	before, after := around(re)
	out := texts(re)
	for i := range out {
		out[i] = before + out[i] + after
	}
	return out
}

// WHY: a line break, which no . matches, stands for the text around a
// match where it isn't anchored.
func around(re *syntax.Regexp) (before, after string) {
	first, last := re, re
	if re.Op == syntax.OpConcat && len(re.Sub) > 0 {
		first, last = re.Sub[0], re.Sub[len(re.Sub)-1]
	}
	if first.Op != syntax.OpBeginText && first.Op != syntax.OpBeginLine {
		before = "\n"
	}
	if last.Op != syntax.OpEndText && last.Op != syntax.OpEndLine {
		after = "\n"
	}
	return before, after
}

// WHY: each choice once: every branch of an alternation, a class's first
// and last rune, a repetition none and once, and \x01 for any rune.
// Simplify left no counted repetition.
func texts(re *syntax.Regexp) []string {
	switch op := re.Op; {
	case op == syntax.OpLiteral:
		return []string{string(re.Rune)}
	case op == syntax.OpCharClass && len(re.Rune) > 0:
		return []string{string(re.Rune[0]), string(re.Rune[len(re.Rune)-1])}
	case op == syntax.OpAnyChar || op == syntax.OpAnyCharNotNL:
		return []string{"\x01"}
	case op == syntax.OpCapture || op == syntax.OpPlus:
		return texts(re.Sub[0])
	case op == syntax.OpStar || op == syntax.OpQuest:
		return append([]string{""}, texts(re.Sub[0])...)
	case op == syntax.OpAlternate || op == syntax.OpConcat:
		return combine(re)
	default:
		return []string{""}
	}
}

// WHY: an alternation takes every branch's choices. A concatenation
// varies one part at a time, the others at their first choice, so the
// strings grow with the pattern, not its product.
func combine(re *syntax.Regexp) []string {
	choices, first := make([][]string, len(re.Sub)), make([]string, len(re.Sub))
	for i, sub := range re.Sub {
		choices[i] = texts(sub)
		first[i] = choices[i][0]
	}
	if re.Op == syntax.OpAlternate {
		return slices.Concat(choices...)
	}
	out := []string{strings.Join(first, "")}
	for i, cs := range choices {
		for _, c := range cs[1:] {
			out = append(out, strings.Join(slices.Concat(first[:i], []string{c}, first[i+1:]), ""))
		}
	}
	return out
}
