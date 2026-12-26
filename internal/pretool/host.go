package pretool

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Host maps the paths Claude Code gives a hook, the host's, to the image's,
// where the plugin's launcher mounts the repository's root.
type Host struct {
	Root  string // the repository's root on the host
	Image string // where the image mounts it
}

var (
	gitBashDrive = regexp.MustCompile(`^/([a-zA-Z])(/|$)`)
	driveLetter  = regexp.MustCompile(`^[a-zA-Z]:$`)
	shortName    = regexp.MustCompile(`~[0-9]`)
)

// Path returns where p, from cwd when relative, both the host's, lies in
// the image. A path outside the repository stays the host's, cleaned.
//
// WHY: the image resolves the path, where the host's names don't exist,
// so the host's spellings are undone first: backslashes, "." and "..",
// the root in any case, and on Windows the trailing dots and spaces it
// drops. What the image can't follow fails: on Windows a short name, a
// stream or a device path, a relative path with no directory to start
// from, and a ".." right after a symlink, which the system takes from the
// symlink's target.
func (h Host) Path(cwd, p string) (string, error) {
	if p == "" {
		return "", nil
	}
	v := h.view()
	q := v.slashes(p)
	if !v.absolute(q) && cwd == "" {
		return "", errors.New("a relative path, and no directory it starts from")
	}
	if !v.absolute(q) {
		q = v.join(v.slashes(cwd), q)
	}
	if v.windows && strings.HasPrefix(q, "//") {
		return "", errors.New("a UNC or device path")
	}
	q, err := v.clean(q)
	if err != nil {
		return "", err
	}
	at, names, inside := v.image(q)
	if err := v.windowsNames(names); err != nil {
		return "", err
	}
	if !inside {
		return q, nil
	}
	return at, nil
}

type hostView struct {
	Host
	root    string
	windows bool
}

func (h Host) view() hostView {
	root := strings.TrimRight(strings.ReplaceAll(h.Root, `\`, "/"), "/")
	return hostView{Host: h, root: root, windows: len(root) >= 2 && root[1] == ':'}
}

// WHY: Windows spells a path with backslashes, or Git Bash's /c/.
func (v hostView) slashes(p string) string {
	q := strings.ReplaceAll(p, `\`, "/")
	if g := gitBashDrive.FindStringSubmatch(q); v.windows && g != nil {
		q = g[1] + ":/" + q[len(g[0]):]
	}
	return q
}

func (v hostView) absolute(q string) bool {
	if !v.windows {
		return strings.HasPrefix(q, "/")
	}
	return strings.HasPrefix(q, "//") || len(q) >= 3 && driveLetter.MatchString(q[:2]) && q[2] == '/'
}

// WHY: on Windows, a path from "/" starts at the root of cwd's drive.
func (v hostView) join(cwd, q string) string {
	if v.windows && strings.HasPrefix(q, "/") && len(cwd) >= 2 {
		return cwd[:2] + q
	}
	return cwd + "/" + q
}

func (v hostView) clean(q string) (string, error) {
	head := "/"
	if v.windows && len(q) >= 2 && driveLetter.MatchString(q[:2]) {
		head, q = q[:2]+"/", q[2:]
	}
	var names []string
	for name := range strings.SplitSeq(q, "/") {
		var err error
		if names, err = v.step(head, names, name); err != nil {
			return "", err
		}
	}
	return head + strings.Join(names, "/"), nil
}

// WHY: Windows drops a name's trailing dots and spaces, and reads a name
// of dots and spaces alone, but "." and "..", in ways the image can't
// tell. Linux and macOS keep them: "d." is a name of its own there.
func (v hostView) step(head string, names []string, name string) ([]string, error) {
	trimmed := name
	if v.windows {
		trimmed = strings.TrimRight(name, ". ")
	}
	switch {
	case name == "" || name == ".":
		return names, nil
	case name == "..":
		err := v.notAfterSymlink(head + strings.Join(names, "/"))
		if len(names) > 0 {
			names = names[:len(names)-1]
		}
		return names, err
	case trimmed == "":
		return nil, errors.New("a name of dots and spaces: " + name)
	}
	return append(names, trimmed), nil
}

func (v hostView) notAfterSymlink(q string) error {
	at, _, inside := v.image(q)
	if !inside {
		return nil
	}
	dir, err := resolve(filepath.Dir(at))
	if err != nil {
		return err
	}
	p, err := lookup(dir, filepath.Base(at))
	if err != nil || p == "" {
		return err
	}
	info, err := os.Lstat(p)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return errors.New(`a ".." right after a symlink`)
	}
	return err
}

// WHY: a host that folds case, Windows' or macOS', names the root in any
// case; one that doesn't has no other repository by that name to edit.
// The names past the root, or past the drive when the path is outside it,
// are the ones Windows could read as another.
func (v hostView) image(q string) (at string, names []string, inside bool) {
	root, all := strings.Split(v.root, "/"), strings.Split(q, "/")
	if len(all) < len(root) || !sameNames(all[:len(root)], root) {
		return "", all[min(1, len(all)):], false
	}
	if names = all[len(root):]; len(names) > 0 {
		return v.Image + "/" + strings.Join(names, "/"), names, true
	}
	return v.Image, nil, true
}

func sameNames(a, b []string) bool {
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) && fold(a[i]) != fold(b[i]) {
			return false
		}
	}
	return true
}

// WHY: Windows reads a name with ~ and a digit as a short name, and one
// with a colon as a stream: either may be anything in the repository.
func (v hostView) windowsNames(names []string) error {
	if !v.windows {
		return nil
	}
	for _, name := range names {
		if strings.Contains(name, ":") || shortName.MatchString(name) {
			return errors.New("a Windows short name or stream: " + name)
		}
	}
	return nil
}
