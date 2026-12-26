package check

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// OffFile is where a repository's owner turns gates off, each with why:
// {"off": {"<gate id>": "<why>"}}. It sits in .rumblestrip/, part of the
// harness, so a change to it waits for the owner's approval.
const OffFile = guard.GatesFile

type offFile struct {
	Off map[string]string `json:"off"`
}

// TurnedOff returns the gates the owner of the module at dir turned off,
// each with why; none when the module has no OffFile.
func TurnedOff(dir string) (map[string]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", OffFile, err)
	}
	data, err := root.ReadFile(filepath.FromSlash(OffFile))
	err = errors.Join(err, root.Close())
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", OffFile, err)
	}
	return parseOff(data)
}

// TurnedOffAt returns the gates turned off as the commit base of the git
// repository at dir has OffFile; none when it has none.
func TurnedOffAt(ctx context.Context, dir, base string) (map[string]string, error) {
	if err := git.CheckRef(base); err != nil {
		return nil, err
	}
	listed, err := git.Run(ctx, dir, "ls-tree", "--name-only", base, "--", OffFile)
	if err != nil || strings.TrimSpace(listed) == "" {
		return map[string]string{}, err
	}
	data, err := git.Run(ctx, dir, "show", base+":./"+OffFile)
	if err != nil {
		return nil, err
	}
	return parseOff([]byte(data))
}

// WHY: every gate runs unless its owner says otherwise (ADR 11), so a gate
// Rumblestrip adds later runs everywhere at once. A gate the file names
// must exist and say why, or a typo would leave a gate on, and an owner's
// choice would go unexplained.
func parseOff(data []byte) (map[string]string, error) {
	var f offFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("read %s: %w", OffFile, err)
	}
	known := knownGateIDs()
	for id, why := range f.Off {
		if !slices.Contains(known, id) {
			return nil, fmt.Errorf("%s turns off %q, which is no gate; the gates are %s", OffFile, id, strings.Join(known, ", "))
		}
		if strings.TrimSpace(why) == "" {
			return nil, fmt.Errorf("%s turns off %s without saying why", OffFile, id)
		}
	}
	return f.Off, nil
}

// WHY: the file names gates as CI's jobs do, the lint of every system and
// the title and mutation's included, whichever this run has.
func knownGateIDs() []string {
	ids := gateIDs(gates(Options{Title: "title"}))
	return append(ids, "mutate")
}
