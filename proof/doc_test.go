package proof_test

import (
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func readDoc(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../docs/rules.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

var backticked = regexp.MustCompile("`([a-z0-9][a-z0-9-]*)`")

func TestTheDocCitesEveryCaseAndOnlyCasesThatExist(t *testing.T) {
	parallel(t)
	doc := readDoc(t)
	cited := map[string]bool{}
	for _, m := range backticked.FindAllStringSubmatch(doc, -1) {
		cited[m[1]] = true
	}
	entries, err := os.ReadDir(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	var cases []string
	for _, e := range entries {
		if e.IsDir() {
			cases = append(cases, e.Name())
			if !cited[e.Name()] {
				t.Errorf("case %s proves a rule docs/rules.md never names", e.Name())
			}
		}
	}
	caseLike := regexp.MustCompile(`^(m\d+|e\d+|s\d*|t\d|guard|ci|sh|ps|spec|fmt)-[a-z0-9-]+$`)
	for name := range cited {
		if caseLike.MatchString(name) && !slices.Contains(cases, name) {
			t.Errorf("docs/rules.md cites case %s, which proof/cases doesn't hold", name)
		}
	}
}

func TestTheDocNamesEveryPinnedTool(t *testing.T) {
	parallel(t)
	doc := readDoc(t)
	data, err := os.ReadFile("../tools.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, _ := strings.Cut(strings.Fields(line)[0], "@")
		name = path.Base(name)
		if name == "v8" {
			name = "gitleaks"
		}
		if !strings.Contains(doc, name) {
			t.Errorf("tools.txt pins %s, which docs/rules.md never names", name)
		}
	}
}

// WHY: a diagram and the page's HTML frame (the logo, the badges) are not
// read as prose: only the words between them count.
var (
	mermaidBlock = regexp.MustCompile("(?s)```mermaid.*?```")
	htmlTag      = regexp.MustCompile(`<[^>]+>`)
)

// WHY: people stop reading a page that grows: each stays within its
// budget. The owner reads the first four; a maintainer reads the rules,
// one entry a criterion, and the commits keep how each rule came to be.
func TestTheHumanDocsStayShort(t *testing.T) {
	parallel(t)
	for file, budget := range map[string]int{
		"../README.md":          650,
		"../docs/guide.md":      600,
		"../docs/setup.md":      500,
		"../template/README.md": 150,
		"../docs/rules.md":      3000,
	} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		prose := htmlTag.ReplaceAllString(mermaidBlock.ReplaceAllString(string(data), ""), "")
		if words := len(strings.Fields(prose)); words > budget {
			t.Errorf("%s has %d words, its budget is %d: say less, or move the detail to the page its reader reads", file, words, budget)
		}
	}
}

func TestTheDocsProofTestsExist(t *testing.T) {
	parallel(t)
	doc := readDoc(t)
	tests := regexp.MustCompile("`(Test[A-Za-z]+)`").FindAllStringSubmatch(doc, -1)
	src := ""
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		data, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		src += string(data)
	}
	for _, m := range tests {
		if !strings.Contains(src, "func "+m[1]+"(") {
			t.Errorf("docs/rules.md cites %s, which no proof test defines", m[1])
		}
	}
}
