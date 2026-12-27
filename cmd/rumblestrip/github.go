package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
)

// WHY: GitHub shows ten error annotations a step and drops the rest, and
// a summary table of hundreds of rows is read by no one: the log keeps
// every finding.
const (
	maxAnnotations = 10
	maxRows        = 50
	maxMessage     = 300
)

// WHY: on GitHub a finding is read in two places besides the log: on its
// line, in the pull request's files, and in the run's one summary, where
// the owner reads what each check is for, then what a failing one wants
// and whose the finding is to fix. Check writes that summary from what each
// gate's job leaves in summaryDir: a row, the gate's title and what it
// checks, and its section when it failed.
func reportGitHub(out io.Writer, summaryDir string, results []check.Result) error {
	lines := annotations(results)
	if _, err := io.WriteString(out, strings.Join(lines[:min(len(lines), maxAnnotations)], "")); err != nil {
		return fmt.Errorf("annotate the findings: %w", err)
	}
	if summaryDir == "" {
		return nil
	}
	return writeSummary(summaryDir, results)
}

func writeSummary(dir string, results []check.Result) (err error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("write the summary: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("write the summary: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for _, r := range results {
		if err := writeGateSummary(root, r); err != nil {
			return err
		}
	}
	return nil
}

func writeGateSummary(root *os.Root, r check.Result) error {
	if err := root.WriteFile(r.ID+".row", []byte(r.Title+"\t"+r.Purpose+"\n"), 0o600); err != nil {
		return fmt.Errorf("write the summary: %w", err)
	}
	s := gateSection(r)
	if s == "" {
		return nil
	}
	if err := root.WriteFile(r.ID+".md", []byte(s), 0o600); err != nil {
		return fmt.Errorf("write the summary: %w", err)
	}
	return nil
}

func annotations(results []check.Result) []string {
	var out []string
	for _, r := range results {
		out = append(out, gateAnnotations(r)...)
	}
	return out
}

func gateAnnotations(r check.Result) []string {
	var out []string
	for _, f := range r.Findings {
		if a, ok := annotation(r.Title, f); ok {
			out = append(out, a)
		}
	}
	return out
}

// WHY: GitHub pins an annotation with no file to the workflow's file, where
// it reads as the workflow's fault; a finding with no line is the
// summary's and the log's.
func annotation(title string, f finding.Finding) (string, bool) {
	if f.File == "" || f.Line == finding.NoLine {
		return "", false
	}
	return "::error file=" + escapeProperty(f.File) + ",line=" + strconv.Itoa(f.Line) + ",title=" + escapeProperty(title) + "::" + escapeData(shorten(forPeople(f))) + "\n", true
}

var subtest = regexp.MustCompile(`\bTest\w+(?:/[^\s:]+)+`)

// WHY: the agent looks a rule and its criterion up by their codes; a
// person reads the sentence. A test's name, or a rule a tool names in
// words (PSAvoidUsingWriteHost), starts with a capital and says what
// broke: it stays. Go writes a subtest's name with underscores for spaces:
// a person reads the words.
func forPeople(f finding.Finding) string {
	s := f.Subject
	if f.Fix != "" {
		s += ": " + f.Fix
	}
	if r, _ := utf8.DecodeRuneInString(f.Rule); unicode.IsUpper(r) {
		s = f.Rule + ": " + s
	}
	return subtest.ReplaceAllStringFunc(s, func(name string) string {
		parts := strings.Split(name, "/")
		for i := 1; i < len(parts); i++ {
			parts[i] = strings.ReplaceAll(parts[i], "_", " ")
		}
		return strings.Join(parts, " › ")
	})
}

// WHY: a test's message can quote a whole program's output; the summary and
// the annotation say enough to know what broke, and the log keeps it all.
// The cut is in the middle: a message says what happened first and what
// was wanted last.
func shorten(s string) string {
	s = oneLine(s)
	runes := []rune(s)
	if len(runes) <= maxMessage {
		return s
	}
	half := maxMessage / 2
	head, tail := string(runes[:half]), string(runes[len(runes)-half:])
	if i := strings.LastIndex(head, " "); i > 0 {
		head = head[:i]
	}
	if i := strings.Index(tail, " "); i >= 0 {
		tail = tail[i+1:]
	}
	return head + " … " + tail
}

func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func escapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

func gateSection(r check.Result) string {
	var b strings.Builder
	switch {
	case r.Err != nil:
		fmt.Fprintf(&b, "### ❌ %s\n\nIt could not run: `%s`. That is Rumblestrip's or the runner's fault, not the change's: re-run the job.\n\n", r.Title, oneLine(r.Err.Error()))
	case len(r.Findings) > 0:
		fmt.Fprintf(&b, "### ❌ %s\n\nIt wants: %s It found %s, for the agent to fix:\n\n", r.Title, lowerFirst(r.Purpose), count(len(r.Findings), "problem"))
		writeRows(&b, r.Findings)
	case len(r.Notes) > 0:
		fmt.Fprintf(&b, "### ✅ %s\n\n%s\n\n", r.Title, r.Purpose)
	}
	if len(r.Notes) > 0 {
		fmt.Fprintf(&b, "%s yours to approve: Rumblestrip's comment on the pull request lists them.\n\n", count(len(r.Notes), "change is", "changes are"))
	}
	return b.String()
}

func writeRows(b *strings.Builder, findings []finding.Finding) {
	b.WriteString("| Where | What |\n| --- | --- |\n")
	for i, f := range findings {
		if i == maxRows {
			fmt.Fprintf(b, "\nAnd %d more, in the job's log.\n", len(findings)-maxRows)
			break
		}
		fmt.Fprintf(b, "| %s | %s |\n", place(f), cell(forPeople(f)))
	}
	b.WriteString("\n")
}

// WHY: a finding names a file and a line, or, when what failed lies outside
// the module (a test library's helper), the package it failed in.
func place(f finding.Finding) string {
	switch {
	case f.File == "":
		return ""
	case f.Line == finding.NoLine:
		return "`" + f.File + "`"
	}
	return "`" + f.File + ":" + strconv.Itoa(f.Line) + "`"
}

func cell(s string) string {
	return strings.ReplaceAll(shorten(s), "|", `\|`)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func lowerFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[size:]
}

func count(n int, one string, many ...string) string {
	plural := one + "s"
	if len(many) > 0 {
		plural = many[0]
	}
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, plural)
}
