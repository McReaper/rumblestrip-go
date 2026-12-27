package proof_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

var (
	bin       string
	buildErr  error
	buildOnce sync.Once
)

// WHY: rumblestrip is built once for the whole run, by the first proof
// that runs it, not per test; a failed build fails every test that needs
// it, with its output. A run that needs none, as on CI's runner, where Go
// may be missing, builds nothing.
func TestMain(m *testing.M) {
	bin, buildErr = os.MkdirTemp("", "rumblestrip-proof-bin")
	m.Run()
	if err := os.RemoveAll(bin); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func build() error {
	overlay, err := snapshotOverlay()
	if err != nil {
		return err
	}
	out, err := exec.CommandContext(context.Background(), "go", "build", "-overlay", overlay, "-o", filepath.Join(bin, "rumblestrip.exe"), "../cmd/rumblestrip").CombinedOutput()
	if err != nil {
		return fmt.Errorf("build rumblestrip: %w\n%s", err, out)
	}
	return nil
}

// WHY: rumblestrip's dependencies gate reads the live vulnerability
// database unless built otherwise. The proofs replace the one file that
// names it, so that every check they run reads their snapshot.
func snapshotOverlay() (string, error) {
	seam, err := filepath.Abs(filepath.Join("..", "cmd", "rumblestrip", "vulndb.go"))
	if err == nil {
		_, err = os.Stat(seam)
	}
	if err != nil {
		return "", fmt.Errorf("the snapshot can't reach rumblestrip: %w", err)
	}
	db, err := fileURL(filepath.Join("testdata", "vulndb"))
	if err != nil {
		return "", err
	}
	src := filepath.Join(bin, "vulndb.go")
	if err := os.WriteFile(src, []byte("package main\n\nconst vulnDB = "+strconv.Quote(db)+"\n"), 0o600); err != nil {
		return "", err
	}
	data, err := json.Marshal(map[string]map[string]string{"Replace": {seam: src}})
	if err != nil {
		return "", err
	}
	overlay := filepath.Join(bin, "overlay.json")
	return overlay, os.WriteFile(overlay, data, 0o600)
}

func built(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		if buildErr == nil {
			buildErr = build()
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return filepath.Join(bin, "rumblestrip.exe")
}
