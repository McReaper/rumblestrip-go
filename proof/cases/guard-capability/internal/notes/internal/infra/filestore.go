package infra

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/template/internal/notes/internal/domain"
	"github.com/McReaper/rumblestrip-go/template/internal/platform/atomicfile"
)

const ext = ".json"

type record struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Body    string    `json:"body"`
	Created time.Time `json:"created"`
}

type FileStore struct {
	root *os.Root
}

func OpenFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create the notes directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open the notes directory: %w", err)
	}
	return &FileStore{root: root}, nil
}

func (s *FileStore) Close() error {
	return s.root.Close()
}

func (s *FileStore) Save(_ context.Context, n domain.Note) error {
	data, err := json.Marshal(record{ID: string(n.ID), Title: string(n.Title), Body: n.Body, Created: n.Created})
	if err != nil {
		return fmt.Errorf("encode note %s: %w", n.ID, err)
	}
	err = atomicfile.Create(s.root, string(n.ID)+ext, data)
	if err == nil {
		err = s.root.Chmod(string(n.ID)+ext, 0o640)
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("note %s already exists", n.ID)
	}
	if err != nil {
		return fmt.Errorf("write note %s: %w", n.ID, err)
	}
	return nil
}

// WHY: a note's file is named by its id, which ends with the second the
// note was created in, so the names alone sort the notes, and only the
// newest are read. A list costs its limit, not the whole store, and a file
// it can't read fails only the lists that reach it, naming it: a note left
// out without a word would be worse. A temporary file a save left behind,
// .<name>.<random>.tmp, never matches the pattern, so no list reads it.
func (s *FileStore) Newest(_ context.Context, limit int) ([]domain.Note, error) {
	names, err := fs.Glob(s.root.FS(), "*"+ext)
	if err != nil {
		return nil, fmt.Errorf("list the notes: %w", err)
	}
	newestFirst(names)
	names = names[:min(limit, len(names))]
	notes := make([]domain.Note, 0, len(names))
	for _, name := range names {
		n, err := s.read(name)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, nil
}

// WHY: the time an id ends with, written as domain.IDTime writes it, sorts
// as text in the order of time, so each name is read once, not on every
// comparison. A name that doesn't end with a time is no note this store
// wrote; it sorts last, so it fails only a list that reads every note.
func newestFirst(names []string) {
	times := make(map[string]string, len(names))
	for _, name := range names {
		times[name] = timeOf(name)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(strings.Compare(times[b], times[a]), strings.Compare(a, b))
	})
}

func timeOf(name string) string {
	id := strings.TrimSuffix(name, ext)
	suffix := id[len(id)-min(len(id), len(domain.IDTime)):]
	if _, err := time.Parse(domain.IDTime, suffix); err != nil {
		return ""
	}
	return suffix
}

func (s *FileStore) read(name string) (domain.Note, error) {
	data, err := s.root.ReadFile(name)
	if err != nil {
		return domain.Note{}, fmt.Errorf("read %s: %w", name, err)
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return domain.Note{}, fmt.Errorf("decode %s: %w", name, err)
	}
	id, err := domain.ParseNoteID(r.ID)
	if err != nil {
		return domain.Note{}, fmt.Errorf("decode %s: %w", name, err)
	}
	title, err := domain.ParseTitle(r.Title)
	if err != nil {
		return domain.Note{}, fmt.Errorf("decode %s: %w", name, err)
	}
	return domain.Note{ID: id, Title: title, Body: r.Body, Created: r.Created}, nil
}
