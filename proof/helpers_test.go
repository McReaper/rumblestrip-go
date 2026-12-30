package proof_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: a proof reads a tool's output, a file or a fake's answer as JSON in
// one way: what it can't decode stops it, with the text.
func decodeJSON(t *testing.T, text string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), v); err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	decodeJSON(t, readFile(t, path), v)
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func compactJSON(t *testing.T, data []byte) string {
	t.Helper()
	var b bytes.Buffer
	if len(data) == 0 {
		return ""
	}
	if err := json.Compact(&b, data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// WHY: a proof reads every number a tool or a want gives, a line most
// often, in one way: what isn't one stops it.
func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("%q is not a number: %v", s, err)
	}
	return n
}

// WHY: a proof with directories of its own and no shared state runs beside
// the others, once go test has run the ones that can't: those that set the
// environment, run gates in the proofs' own process, or run many gates at
// once, each of which takes most of the machine's memory. Memory, not the
// CPUs, bounds the others too: three at most run at once, whatever go
// test's -parallel says.
func parallel(t *testing.T) {
	t.Helper()
	t.Parallel()
	proofSlots <- struct{}{}
	t.Cleanup(func() { <-proofSlots })
}

var proofSlots = make(chan struct{}, 3)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
