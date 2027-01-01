package check

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/gitleaks"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: workflows, scripts, secrets and the dependency bot's config aren't
// Go: the Go gates never read them, and an app's CI runs rumblestrip check alone.
func fileGates() []gate {
	return []gate{
		{Gate{"actionlint", "actionlint", "Workflows", "The workflows are valid."}, actionlintGate},
		{Gate{"zizmor", "zizmor", "Workflow security", "The workflows have no known security flaw."}, zizmorGate},
		{Gate{"shellcheck", "shellcheck", "Shell scripts", "The shell scripts have no known pitfall."}, shellcheckGate},
		{Gate{"psscriptanalyzer", "psscriptanalyzer", "PowerShell scripts", "The PowerShell scripts have no known pitfall."}, psscriptanalyzerGate},
		{Gate{"gitleaks", "gitleaks", "Secrets", "No secret is committed."}, gitleaksGate},
		{Gate{"rumblestrip-files", "rumblestrip files", "Rumblestrip files", "Rumblestrip's workflows are the ones this Rumblestrip version writes, and its plugin is at their pin."}, filesGate},
	}
}

func tracked(ctx context.Context, dir string) ([]string, error) {
	out, err := git.Run(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var files []string
	for f := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

func workflows(ctx context.Context, dir string) ([]string, error) {
	files, err := tracked(ctx, dir)
	return slices.DeleteFunc(files, func(f string) bool {
		ext := path.Ext(f)
		return !strings.HasPrefix(f, ".github/workflows/") || ext != ".yml" && ext != ".yaml"
	}), err
}

func actionlintGate(ctx context.Context, o Options) Result {
	files, err := workflows(ctx, o.Dir)
	if err != nil || len(files) == 0 {
		return Result{Err: err}
	}
	out, err := run.Command(ctx, o.Dir, append([]string{"actionlint", "-oneline"}, files...)...)
	return ran{out, err}.result(1, nonEmpty(out.Stdout))
}

var zizmorLine = regexp.MustCompile(`^::\w+ file=([^,]+),line=(\d+),title=([^:]+)::[^:]*:\d+: (.*)$`)

// WHY: zizmor exits 11 to 14 by the worst finding's severity. It reads
// no config and heeds no ignore comment: a zizmor.yml of the repository's,
// or a comment in a workflow, could silence an audit.
func zizmorGate(ctx context.Context, o Options) Result {
	files, err := workflows(ctx, o.Dir)
	if err != nil || len(files) == 0 {
		return Result{Err: err}
	}
	out, err := run.Command(ctx, o.Dir, append([]string{"zizmor", "--offline", "--no-config", "--no-ignores", "--format", "github"}, files...)...)
	if err != nil {
		return failed(err)
	}
	if out.Code != 0 && (out.Code < 11 || out.Code > 14) {
		return failed(fmt.Errorf("exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr))))
	}
	var fs []finding.Finding
	for l := range strings.Lines(string(out.Stdout)) {
		if f, ok := zizmorFinding(strings.TrimSpace(l)); ok {
			fs = append(fs, f)
		}
	}
	return Result{Findings: unique(fs)}
}

// WHY: zizmor's annotation names the file, the line and the audit; one
// whose line doesn't read is kept whole, at no line.
func zizmorFinding(l string) (finding.Finding, bool) {
	m := zizmorLine.FindStringSubmatch(l)
	if m == nil {
		return finding.Finding{}, false
	}
	line, ok := number(m[2])
	if !ok {
		return finding.Finding{Line: finding.NoLine, Subject: l}, true
	}
	return finding.Finding{Rule: m[3], File: m[1], Line: line, Subject: m[4]}, true
}

// WHY: a .shellcheckrc of the repository's could turn a check off, so
// shellcheck reads none.
func shellcheckGate(ctx context.Context, o Options) Result {
	files, err := tracked(ctx, o.Dir)
	if err != nil {
		return failed(err)
	}
	scripts, err := shellScripts(o.Dir, files)
	if err != nil || len(scripts) == 0 {
		return Result{Err: err}
	}
	out, err := run.Command(ctx, o.Dir, append([]string{"shellcheck", "--norc", "-f", "gcc"}, scripts...)...)
	return ran{out, err}.result(1, nonEmpty(out.Stdout))
}

// WHY: a git hook has no extension; its first line says it is a script.
func shellScripts(dir string, files []string) (scripts []string, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for _, f := range files {
		if shellExt(path.Ext(f)) || path.Ext(f) == "" && hasShellShebang(root, f) {
			scripts = append(scripts, f)
		}
	}
	return scripts, nil
}

// WHY: a shell script goes by one of the names shellcheck reads, or has
// none and a shebang naming such a shell, by any path, through env -S too.
func shellExt(ext string) bool {
	switch ext {
	case ".sh", ".bash", ".dash", ".ksh":
		return true
	}
	return false
}

var shellShebang = regexp.MustCompile(`^#!\s*(\S*/)?(env\s+(-S\s+)?)?(ba|da|k)?sh\b`)

func hasShellShebang(root *os.Root, f string) bool {
	file, err := root.Open(f)
	if err != nil {
		return false
	}
	head := make([]byte, 32)
	n, rerr := file.Read(head)
	if err := errors.Join(file.Close(), ignoreEOF(rerr)); err != nil {
		return false
	}
	first, _, _ := bytes.Cut(head[:n], []byte("\n"))
	return shellShebang.Match(first)
}

func ignoreEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// WHY: the change's commits, then what isn't committed yet, staged or not:
// the agent runs rumblestrip check before it commits.
func gitleaksGate(ctx context.Context, o Options) Result {
	var fs []finding.Finding
	for _, scope := range [][]string{{"--log-opts=" + o.Base + "..HEAD"}, {"--pre-commit"}, {"--pre-commit", "--staged"}} {
		leaks, err := gitleaks.Scan(ctx, o.Dir, scope...)
		if err != nil {
			return failed(err)
		}
		for _, l := range leaks {
			fs = append(fs, criterionOf(finding.Finding{Rule: l.Rule, File: l.File, Line: l.Line, Subject: l.Description}))
		}
	}
	return Result{Findings: unique(fs)}
}

// WHY: Rumblestrip's workflows are the files an app keeps; once a Rumblestrip version
// needs them otherwise, the app hears it from its own check. Its settings
// are the owner's too, so only the plugin's pin in them must be the
// workflows': the plugin's hooks and rules would otherwise be another
// Rumblestrip's. Its renovate.json must move that pin with the
// workflows', or the next release leaves it behind.
func filesGate(_ context.Context, o Options) Result {
	current, err := os.ReadFile(filepath.Join(o.Dir, ".github", "workflows", "rumblestrip.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		return Result{}
	}
	if err != nil {
		return failed(err)
	}
	want, err := initrepo.WorkflowsFor(current)
	if err != nil {
		return Result{Findings: []finding.Finding{ownFile(".github/workflows/rumblestrip.yml", err.Error())}}
	}
	lines, err := differing(o.Dir, want)
	if err != nil {
		return failed(err)
	}
	settings, err := pluginPinned(o.Dir, current)
	if err != nil {
		return failed(err)
	}
	renovate, err := renovateMoves(o.Dir)
	if err != nil {
		return failed(err)
	}
	return Result{Findings: unique(slices.Concat(lines, settings, renovate))}
}

// WHY: a file Rumblestrip writes is checked whole: its finding sits on its
// first line, and says why in one sentence.
func ownFile(file, why string) finding.Finding {
	return finding.Finding{Rule: "rumblestrip-files", Criterion: "T2", File: file, Line: 1, Subject: why}
}

const (
	noFile   = "this Rumblestrip version writes it and the repository has none: run rumblestrip init, which writes it"
	notAsOwn = "it differs from the one this Rumblestrip version writes: delete it and run rumblestrip init, which writes it again"
)

func differing(dir string, want []initrepo.File) ([]finding.Finding, error) {
	var out []finding.Finding
	for _, f := range want {
		have, err := files.ReadIn(dir, f.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			out = append(out, ownFile(f.Path, noFile))
		case err != nil:
			return nil, err
		case !bytes.Equal(have, f.Content):
			out = append(out, ownFile(f.Path, notAsOwn))
		}
	}
	return out, nil
}

func pluginPinned(dir string, rumblestripYML []byte) ([]finding.Finding, error) {
	settings, err := files.ReadIn(dir, initrepo.SettingsFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []finding.Finding{ownFile(initrepo.SettingsFile, noFile)}, nil
	case err != nil:
		return nil, err
	}
	v, err := initrepo.Pin(rumblestripYML)
	if err != nil {
		return nil, err
	}
	if why := initrepo.PluginWhy(settings, v); why != "" {
		return []finding.Finding{ownFile(initrepo.SettingsFile, why)}, nil
	}
	return nil, nil
}

// WHY: without renovate.json, Renovate moves nothing: init writes one.
func renovateMoves(dir string) ([]finding.Finding, error) {
	config, err := files.ReadIn(dir, initrepo.RenovateFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	if why := initrepo.RenovateWhy(config); why != "" {
		return []finding.Finding{ownFile(initrepo.RenovateFile, why)}, nil
	}
	return nil, nil
}
