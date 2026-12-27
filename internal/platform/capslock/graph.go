package capslock

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// WHY: capslock's graph is a call a line, "caller" -> "callee", and
// "function" -> "POWER" for a function that has the power itself. It
// quotes a name by escaping its double quotes alone: a backslash a
// struct tag holds stays as it is.
var (
	graphEdge = regexp.MustCompile(`^\t"((?:\\"|[^"])*)" -> "((?:\\"|[^"])*)"$`)
	powerName = regexp.MustCompile(`^[A-Z_]+(/[A-Z_]+)*$`)
)

// WHY: capslock's graph of a module holds every call on a path from one
// of its functions to a power; walking back from a power needs each
// call's caller, by callee.
type graph struct {
	module  string
	edges   [][2]string
	callers map[string][]string
}

// WHY: a call left out could hide a power, so a graph cut short, or a
// line that reads as no call, leaves the module unread.
func readGraph(module string, dot []byte) (graph, error) {
	lines := strings.Split(strings.TrimSuffix(string(dot), "\n"), "\n")
	if len(lines) < 2 || lines[0] != "digraph {" || lines[len(lines)-1] != "}" {
		return graph{}, &Unreadable{"capslock's graph is cut short"}
	}
	g := graph{module: module, callers: map[string][]string{}}
	for _, line := range lines[1 : len(lines)-1] {
		m := graphEdge.FindStringSubmatch(line)
		if m == nil {
			return graph{}, &Unreadable{"capslock's graph holds a line that is no call: " + line}
		}
		e := [2]string{unquote(m[1]), unquote(m[2])}
		g.edges = append(g.edges, e)
		g.callers[e[1]] = append(g.callers[e[1]], e[0])
	}
	return g, nil
}

func unquote(s string) string {
	return strings.ReplaceAll(s, `\"`, `"`)
}

// WHY: a package has a power on its own when one of its functions calls
// one outside the module from which a path reaches the power and never
// comes back into the module. capslock's json gives one path a function
// and power, the shortest, which may come back while a longer one never
// does: the graph holds every path.
func (g graph) own() map[[2]string]string {
	own := map[[2]string]string{}
	for power := range g.callers {
		if powerName.MatchString(power) {
			g.reach(own, power)
		}
	}
	return own
}

// WHY: a function of the module has the power on its own through a call
// to one outside it that reaches it, or by its own code, like a
// conversion of an unsafe.Pointer, which comes through no package.
func (g graph) reach(own map[[2]string]string, power string) {
	outside := g.outside(power)
	for _, e := range g.edges {
		if g.inModule(e[0]) && (outside[e[1]] || e[1] == power) {
			keep(own, [2]string{packageOf(e[0]), power}, packageOf(e[1]))
		}
	}
}

// WHY: the functions outside the module from which a path reaches the
// power without coming back into it are those a package's own call can
// reach it through.
func (g graph) outside(power string) map[string]bool {
	seen, queue := map[string]bool{}, []string{power}
	for len(queue) > 0 {
		fresh := slices.DeleteFunc(slices.Clone(g.callers[queue[0]]), func(f string) bool { return seen[f] || g.inModule(f) })
		queue = append(queue[1:], fresh...)
		for _, f := range fresh {
			seen[f] = true
		}
	}
	return seen
}

// WHY: of the packages a power comes through, the first in order names
// it, so the same code reads the same; one the code holds itself, through
// none, names it last.
func keep(own map[[2]string]string, k [2]string, via string) {
	if had, ok := own[k]; !ok || via != "" && (had == "" || via < had) {
		own[k] = via
	}
}

func (g graph) inModule(function string) bool {
	return inModule(g.module, packageOf(function))
}

// WHY: capslock names a function as go/ssa does, like
// (*example.com/m/pkg.T).Method$1 or slices.Sorted[string]: its package
// comes before the dot that starts its name. A struct type's method has
// none.
func packageOf(function string) string {
	s := strings.TrimLeft(function, "(*")
	if i := strings.IndexAny(s, "[)$#"); i >= 0 {
		s = s[:i]
	}
	i := strings.LastIndex(s, ".")
	if i < 0 || strings.ContainsAny(s, "{ ") {
		return ""
	}
	return s[:i]
}

// WHY: a power the graph shows and no example path places has no call to
// stand at: it stands at the package's directory, line 0, as a power an
// import brings does.
func unsited(module string, graphed map[[2]string]string, seen map[[2]string]bool) []Capability {
	var caps []Capability
	for k, via := range graphed {
		if dir, ok := dirOf(module, k[0]); ok && !seen[[2]string{dir, k[1]}] {
			caps = append(caps, Capability{Dir: dir, Name: k[1], File: dir, Via: via})
		}
	}
	slices.SortFunc(caps, func(a, b Capability) int { return cmp.Or(cmp.Compare(a.Dir, b.Dir), cmp.Compare(a.Name, b.Name)) })
	return caps
}

// WHY: a package's directory from the module's root; the root package's
// is ".", as go list names it.
func dirOf(module, pkg string) (string, bool) {
	if pkg == module {
		return ".", true
	}
	return strings.CutPrefix(pkg, module+"/")
}
