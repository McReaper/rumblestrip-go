package goarchlint_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/goarchlint"
)

// WHY: a folder go-arch-lint cannot read is an error, never a module
// without findings.
func TestCheckFailsOutsideAModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := goarchlint.Check(t.Context(), dir)
	if err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("Check = %+v, %v; want an error that names go.mod", r, err)
	}
}
