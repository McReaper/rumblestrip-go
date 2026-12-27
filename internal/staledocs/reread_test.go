package staledocs_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/staledocs"
	"github.com/google/go-cmp/cmp"
)

// WHY: the agent names a doc as it likes, ./README.md say; the reread is
// recorded under the name git gives it, today. A file that is no doc to
// reread is refused.
func TestMarkRereadRecordsTheDocsTheAgentNamesUnderGitsNames(t *testing.T) {
	dir := app(t, "README.md", "docs/guide.md")
	if _, err := staledocs.MarkReread(t.Context(), dir, staledocs.Rereads{Docs: []string{"README.md", "app.go"}, Base: "main"}); err == nil {
		t.Error("app.go, no doc: MarkReread = nil, want an error")
	}
	docs, err := staledocs.MarkReread(t.Context(), dir, staledocs.Rereads{Docs: []string{"./README.md", "docs/../docs/guide.md"}, Base: "main"})
	if diff := cmp.Diff([]string{"README.md", "docs/guide.md"}, docs); err != nil || diff != "" {
		t.Errorf("MarkReread = %v (-want +got):\n%s", err, diff)
	}
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(staledocs.File)))
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format(time.DateOnly)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, doc := range []string{"README.md", "docs/guide.md"} {
		if !slices.ContainsFunc(lines, func(l string) bool {
			return strings.Contains(l, `"doc":"`+doc+`"`) && strings.Contains(l, `"reread":"`+today+`"`)
		}) {
			t.Errorf("%s isn't recorded as reread today:\n%s", doc, data)
		}
	}
}
