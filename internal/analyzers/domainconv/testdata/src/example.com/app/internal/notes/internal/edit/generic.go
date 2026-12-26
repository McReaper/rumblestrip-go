package edit

import (
	"cmp"
	"slices"

	"example.com/app/internal/notes/internal/domain"
)

func conv[T ~string](s string) T {
	return T(s)
}

func convAll[T ~string](ss []string) []T {
	out := make([]T, 0, len(ss))
	for _, s := range ss {
		out = append(out, T(s))
	}
	return out
}

func first[S ~[]E, E ~string](s S) E {
	return s[0]
}

func keep[T any](v T, err error) T {
	_ = err
	return v
}

func Generic(s string) domain.NoteID {
	return conv[domain.NoteID](s) // want `E4: NoteID is built by the generic conv outside the domain: call the domain.s ParseNoteID`
}

func GenericAll(ss []string) []domain.NoteID {
	return convAll[domain.NoteID](ss) // want `E4: NoteID is built by the generic convAll outside the domain`
}

func GenericValue() func(string) domain.NoteID {
	var f func(string) domain.NoteID = conv // want `E4: NoteID is built by the generic conv outside the domain`
	return f
}

func PassedAlong(ids []domain.NoteID, id domain.NoteID) bool {
	slices.Sort(ids)
	return slices.Contains(ids, id) && cmp.Compare(ids[0], id) == 0 && keep(domain.ParseNoteID("a")) != first(ids)
}

type set[T comparable] map[T]bool

func newSet[T comparable]() set[T] {
	return set[T]{}
}

func zeroOf[T any]() T {
	var z T
	return z
}

func Containers() (set[domain.NoteID], domain.NoteID) {
	return newSet[domain.NoteID](), zeroOf[domain.NoteID]()
}

func convCount[T ~int](n int) T {
	return T(n)
}

func Count(n int) domain.Count {
	return convCount[domain.Count](n) // want `E4: Count is built by the generic convCount outside the domain`
}

func sum[T ~int]() T {
	var total T
	return total
}

func convFrom[T ~string, S ~string](s S) T {
	return T(s)
}

func fromBytes[T ~string](b []byte) T {
	return T(b)
}

func More(s string, b []byte) (domain.Count, domain.NoteID, domain.NoteID) {
	return sum[domain.Count](), convFrom[domain.NoteID](s), fromBytes[domain.NoteID](b) // want `E4: NoteID is built by the generic convFrom outside the domain` `E4: NoteID is built by the generic fromBytes outside the domain`
}
