package proof_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

var (
	bin      string
	buildErr error
)

// WHY: Rumblestrip's commands are built once for the whole run, not per test;
// a failed build fails every test that needs them, with its output.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rumblestrip-proof-bin")
	bin, buildErr = dir, err
	if err == nil {
		buildErr = build("rumblestrip-vet", "rumblestrip")
	}
	m.Run()
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func build(cmds ...string) error {
	overlay, err := snapshotOverlay()
	if err != nil {
		return err
	}
	for _, c := range cmds {
		out, err := exec.CommandContext(context.Background(), "go", "build", "-overlay", overlay, "-o", filepath.Join(bin, c+".exe"), "../cmd/"+c).CombinedOutput()
		if err != nil {
			return fmt.Errorf("build %s: %w\n%s", c, err, out)
		}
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

func built(t *testing.T, name string) string {
	t.Helper()
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return filepath.Join(bin, name+".exe")
}
