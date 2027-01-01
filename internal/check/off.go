package check

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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

// OffAt returns the gates the base's OffFile turns off, each with why, and
// remarks on what it skipped.
//
// WHY: a file the base holds was checked when it merged, by the
// Rumblestrip of its day. What this one can't read in it, a gate it
// doesn't know or a reason missing, is skipped with a remark, and the gate
// runs: a typo or a renamed gate would otherwise fail every pull request,
// the one that fixes the file included. A base it can't read at all turns
// no gate off.
func OffAt(ctx context.Context, dir, base string) (map[string]string, []string, error) {
	if err := git.CheckRef(base); err != nil {
		return nil, nil, err
	}
	data, err := baseOff(ctx, dir, base)
	if err != nil {
		return map[string]string{}, []string{fmt.Sprintf("the base's %s can't be read (%v), so every gate runs", OffFile, err)}, nil
	}
	var f offFile
	if err := json.Unmarshal(data, &f); len(data) > 0 && err != nil {
		return map[string]string{}, []string{fmt.Sprintf("the base's %s isn't JSON (%v), so every gate runs", OffFile, err)}, nil
	}
	off, remarks := map[string]string{}, []string(nil)
	for _, id := range slices.Sorted(maps.Keys(f.Off)) {
		if err := checkOff(id, f.Off[id]); err != nil {
			remarks = append(remarks, "the base's "+err.Error()+", so it is skipped")
			continue
		}
		off[id] = f.Off[id]
	}
	return off, remarks, nil
}

func baseOff(ctx context.Context, dir, base string) ([]byte, error) {
	listed, err := git.Run(ctx, dir, "ls-tree", "--name-only", base, "--", OffFile)
	if err != nil || strings.TrimSpace(listed) == "" {
		return nil, err
	}
	data, err := git.Run(ctx, dir, "show", base+":./"+OffFile)
	return []byte(data), err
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
	for id, why := range f.Off {
		if err := checkOff(id, why); err != nil {
			return nil, err
		}
	}
	return f.Off, nil
}

func checkOff(id, why string) error {
	known := knownGateIDs()
	if !slices.Contains(known, id) {
		return fmt.Errorf("%s turns off %q, which is no gate; the gates are %s", OffFile, id, strings.Join(known, ", "))
	}
	if strings.TrimSpace(why) == "" {
		return fmt.Errorf("%s turns off %s without saying why", OffFile, id)
	}
	return nil
}

// WHY: the file names gates as CI's jobs do, the lint of every system and
// the title and mutation's included, whichever this run has.
func knownGateIDs() []string {
	ids := gateIDs(gates(Options{Title: "title"}))
	return append(ids, "mutate")
}
