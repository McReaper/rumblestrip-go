package launch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
)

// WHY: a symlink or a junction outside the repository can lead into it,
// and the image sees neither: the paths a hook is given, the edit's and
// the agent's directory, are resolved here, on the host, before the image
// reads them. One that resolves under the root is written from the root as
// the image knows it. One that can't be resolved, a symlink that leads
// nowhere say, fails, and the hook refuses the call. An input that isn't
// JSON goes as it is: the image's hook says what is wrong with it.
func (l *Launcher) hostPaths(input []byte) ([]byte, error) {
	var in struct {
		Cwd  string                     `json:"cwd"`
		Tool map[string]json.RawMessage `json:"tool_input"`
	}
	var top map[string]json.RawMessage
	if parsed := json.Unmarshal(input, &top) == nil && json.Unmarshal(input, &in) == nil; !parsed || top == nil {
		return input, nil
	}
	r := hostRoot{l.Repo.Root, resolved(l.Repo.Root)}
	moved, err := r.tool(in.Cwd, in.Tool)
	if err != nil {
		return nil, err
	}
	cwd, err := r.path("", in.Cwd)
	if err != nil {
		return nil, err
	}
	if !moved && cwd == in.Cwd {
		return input, nil
	}
	if top["tool_input"], err = json.Marshal(in.Tool); err == nil {
		top["cwd"], err = json.Marshal(cwd)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(top)
}

type hostRoot struct{ given, real string }

func (r hostRoot) tool(cwd string, tool map[string]json.RawMessage) (bool, error) {
	moved := false
	for _, key := range []string{"file_path", "notebook_path"} {
		var p string
		if json.Unmarshal(tool[key], &p) != nil || p == "" {
			continue
		}
		q, err := r.path(cwd, p)
		if err != nil {
			return false, err
		}
		if q == p {
			continue
		}
		if tool[key], err = json.Marshal(q); err != nil {
			return false, err
		}
		moved = true
	}
	return moved, nil
}

func (r hostRoot) path(cwd, p string) (string, error) {
	if p == "" {
		return "", nil
	}
	at, err := onHost(cwd, p)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	if rel, ok := files.Rel(r.real, at); ok {
		return filepath.Join(r.given, filepath.FromSlash(rel)), nil
	}
	return at, nil
}

// WHY: the root as git names it may itself sit behind a symlink.
func resolved(root string) string {
	if at, err := onHost("", root); err == nil {
		return at
	}
	return root
}

// WHY: the system follows each symlink of the part that exists, a ".."
// after it included, and creates the rest as directories, which a "..",
// read as written, climbs back out of. A name that exists but can't be
// followed fails: an edit through it would write where it leads.
// On Windows, a path from "\" or Git Bash's "/c/" isn't absolute: joined
// to cwd, it would name another place than Windows writes, so it fails.
func onHost(cwd, p string) (string, error) {
	if !filepath.IsAbs(p) {
		switch {
		case cwd == "":
			return "", errors.New("a relative path, and no directory it starts from")
		case strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/"):
			return "", errors.New("a path from the drive's root, or Git Bash's /c/: give it whole, from its drive")
		}
		p = cwd + string(filepath.Separator) + p
	}
	rest := ""
	for {
		at, err := filepath.EvalSymlinks(p)
		if err == nil {
			return filepath.Join(at, rest), nil
		}
		dir, name := splitLast(p)
		if _, lerr := os.Lstat(p); dir == p || !errors.Is(lerr, fs.ErrNotExist) {
			return "", err
		}
		p, rest = dir, filepath.Join(name, rest)
	}
}

// WHY: the path's text is kept, its ".." included, for EvalSymlinks to
// take after the symlinks before them. The root keeps its separator.
func splitLast(p string) (dir, name string) {
	vol := len(filepath.VolumeName(p))
	i := len(p) - 1
	for i > vol && !os.IsPathSeparator(p[i]) {
		i--
	}
	if i <= vol {
		return p[:min(vol+1, len(p))], p[min(vol+1, len(p)):]
	}
	return p[:i], p[i+1:]
}
