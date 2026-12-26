package infra_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/template/internal/notes/internal/domain"
	"github.com/McReaper/rumblestrip-go/template/internal/notes/internal/infra"
	"github.com/google/go-cmp/cmp"
)

func open(t *testing.T) *infra.FileStore {
	t.Helper()
	s, err := infra.OpenFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func note(title string, minute int) domain.Note {
	return domain.New(domain.Title(title), "body of "+title, time.Date(2026, 10, 30, 22, minute, 0, 0, time.UTC))
}

func TestFileStoreReturnsTheNewestFirstUpToTheLimit(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for i, title := range []string{"old", "newest", "middle"} {
		if err := s.Save(ctx, note(title, []int{1, 3, 2}[i])); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Newest(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Note{note("newest", 3), note("middle", 2)}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Newest (-want +got):\n%s", diff)
	}
}

func TestFileStoreRefusesARecordWithABadID(t *testing.T) {
	dir := t.TempDir()
	s, err := infra.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	bad := `{"id":"../escape","title":"Fine","body":"","created":"2026-10-30T22:00:00Z"}`
	if err := os.WriteFile(filepath.Join(dir, "x.json"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Newest(context.Background(), 10); !errors.Is(err, domain.ErrBadID) {
		t.Fatalf("Newest err = %v, want ErrBadID", err)
	}
}

// WHY: the newest notes are found by their names, so a list reads only as
// many files as it returns; a file it can't read fails the list that
// reaches it, and names it. A save's leftover temporary file is never read.
func TestFileStoreReadsNoFurtherThanTheLimit(t *testing.T) {
	dir := t.TempDir()
	s, err := infra.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	for i, title := range []string{"old", "newest", "middle"} {
		if err := s.Save(ctx, note(title, []int{1, 3, 2}[i])); err != nil {
			t.Fatal(err)
		}
	}
	old := string(note("old", 1).ID) + ".json"
	for _, name := range []string{old, "stray.json", "." + old + ".LEFTOVER.tmp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Newest(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]domain.Note{note("newest", 3), note("middle", 2)}, got); diff != "" {
		t.Errorf("Newest (-want +got):\n%s", diff)
	}
	if _, err := s.Newest(ctx, 3); err == nil || !strings.Contains(err.Error(), old) {
		t.Errorf("Newest(3): err = %v, want it to name %s", err, old)
	}
}

func TestFileStoreNeverOverwritesANote(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if err := s.Save(ctx, note("same", 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, note("same", 1)); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("the second save of the same id: err = %v, want it to say the note already exists", err)
	}
	got, err := s.Newest(ctx, 10)
	if err != nil || len(got) != 1 || got[0].Body != "body of same" {
		t.Fatalf("Newest = %+v, %v", got, err)
	}
}
