package proof_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var (
	bin      string
	buildErr error
)

// WHY: rumblestrip is built once for the whole run, not per test; a failed
// build fails every test that needs it, with its output.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rumblestrip-proof-bin")
	bin, buildErr = dir, err
	if err == nil {
		buildErr = build()
	}
	m.Run()
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func build() error {
	out, err := exec.CommandContext(context.Background(), "go", "build", "-o", filepath.Join(bin, "rumblestrip.exe"), "../cmd/rumblestrip").CombinedOutput()
	if err != nil {
		return fmt.Errorf("build rumblestrip: %w\n%s", err, out)
	}
	return nil
}

func built(t *testing.T) string {
	t.Helper()
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return filepath.Join(bin, "rumblestrip.exe")
}
