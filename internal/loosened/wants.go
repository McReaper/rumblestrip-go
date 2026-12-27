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
// decide. A string each matches, built from its syntax, tells most
// rewrites apart: the new one matches more when it matches the old one's
// string and the old one doesn't match its.
func looser(before, after string) bool {
	b, okBefore := sample(before)
	a, okAfter := sample(after)
	return okBefore && okAfter && matches(after, b) && !matches(before, a)
}

func matches(pattern, s string) bool {
	ok, err := regexp.MatchString(pattern, s)
	return err == nil && ok
}

// WHY: around a match that isn't anchored stands any text, and . stands for
// any rune: neither is likely in a finding's message.
const (
	around  = "\x00"
	anyRune = "\x01"
)

func sample(pattern string) (string, bool) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", false
	}
	if re = re.Simplify(); re == nil {
		return "", false
	}
	s := text(re)
	first, last := re, re
	if re.Op == syntax.OpConcat && len(re.Sub) > 0 {
		first, last = re.Sub[0], re.Sub[len(re.Sub)-1]
	}
	if first.Op != syntax.OpBeginText && first.Op != syntax.OpBeginLine {
		s = around + s
	}
	if last.Op != syntax.OpEndText && last.Op != syntax.OpEndLine {
		s += around
	}
	return s, true
}

// WHY: the shortest choice each time: a repetition's fewest, an
// alternation's first, a class's first rune. Simplify left no counted
// repetition.
func text(re *syntax.Regexp) string {
	switch op := re.Op; {
	case op == syntax.OpLiteral:
		return string(re.Rune)
	case op == syntax.OpCharClass:
		return string(re.Rune[:min(1, len(re.Rune))])
	case op == syntax.OpAnyChar || op == syntax.OpAnyCharNotNL:
		return anyRune
	case op == syntax.OpCapture || op == syntax.OpPlus || op == syntax.OpAlternate:
		return text(re.Sub[0])
	case op == syntax.OpConcat:
		var b strings.Builder
		for _, sub := range re.Sub {
			b.WriteString(text(sub))
		}
		return b.String()
	default:
		return ""
	}
}
