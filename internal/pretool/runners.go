package pretool

import (
	"slices"
	"strings"
)

// WHY: hub runs git, but for its own commands, and its api is gh's.
func hub(args []string) [][]string {
	if len(args) > 0 && args[0] == "api" {
		return [][]string{append([]string{"gh"}, args...)}
	}
	return git(args)
}

// WHY: find runs the words after -exec, -execdir, -ok or -okdir, up to ;
// or +, with the name of a file it finds, which only the run gives, in
// place of {}.
func execs(args []string) ([][]string, error) {
	var out [][]string
	for i, a := range args {
		if !slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, a) {
			continue
		}
		w := args[i+1:]
		if end := slices.IndexFunc(w, func(s string) bool { return s == ";" || s == "+" }); end >= 0 {
			w = w[:end]
		}
		found, err := runs(filled(w))
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

func filled(w []string) []string {
	out := make([]string, len(w))
	for i, a := range w {
		out[i] = strings.ReplaceAll(a, "{}", unknown)
	}
	return out
}

// WHY: script runs, through a shell, the command -c or --command names,
// the long option by any prefix, as getopt takes it.
func scripted(args []string) ([][]string, error) {
	for i, a := range args {
		name, value, joined := strings.Cut(a, "=")
		switch {
		case len(name) < 3 || !strings.HasPrefix("--command", name):
		case joined:
			return parse(value)
		case i+1 < len(args):
			return parse(args[i+1])
		}
	}
	if slices.ContainsFunc(args, runsAScript) {
		return script(args)
	}
	return nil, nil
}

// WHY: an alias runs its value in place of its name: one that runs a
// program the hook reads hides it from the commands that use the alias.
func aliases(args []string) [][]string {
	for _, a := range args {
		_, value, ok := strings.Cut(a, "=")
		if ok && (strings.Contains(value, unknown) || slices.ContainsFunc(strings.Fields(value), judged)) {
			return [][]string{{"alias", value}}
		}
	}
	return nil
}
