package domainconv

import (
	"go/ast"
	"go/types"
	"iter"
)

// WHY: conv[T ~string](s string) T converts the raw value it is given into
// a T no parameter held, and no Parse checks it. slices.Contains(ids, id)
// only passes along a value the domain made. NewSet[T comparable]() and
// Zero[T ~int]() T are given nothing to convert.
func (c checker) instance(id *ast.Ident) {
	inst, ok := c.pass.TypesInfo.Instances[id]
	fn, isFunc := c.pass.TypesInfo.Uses[id].(*types.Func)
	if !ok || !isFunc {
		return
	}
	sig := fn.Origin().Signature()
	for i := range inst.TypeArgs.Len() {
		named, ok := domainType(inst.TypeArgs.At(i))
		if ok && makes(sig, sig.TypeParams().At(i)) {
			c.report(id.Pos(), named, "by the generic "+id.Name)
		}
	}
}

func makes(sig *types.Signature, tp *types.TypeParam) bool {
	if (finder{tp: tp, seen: map[*types.TypeParam]bool{}}).tuple(sig.Params()) {
		return false
	}
	for v := range sig.Params().Variables() {
		if converts(v.Type(), tp) {
			return true
		}
	}
	return false
}

// WHY: s string, ss []string and b []byte each hand the function a raw
// value it can convert to T.
func converts(t types.Type, tp *types.TypeParam) bool {
	if types.ConvertibleTo(t, tp) {
		return true
	}
	switch t := types.Unalias(t).(type) {
	case *types.Map:
		return converts(t.Key(), tp) || converts(t.Elem(), tp)
	case interface{ Elem() types.Type }:
		return converts(t.Elem(), tp)
	}
	return false
}

// WHY: a parameter holds T however deep: []T, map[K]T, func() T, and S
// when S's constraint is ~[]T, as in first[S ~[]E, E ~string](s S) E.
type finder struct {
	tp   *types.TypeParam
	seen map[*types.TypeParam]bool
}

func (f finder) tuple(tuple *types.Tuple) bool {
	for v := range tuple.Variables() {
		if f.holds(v.Type()) {
			return true
		}
	}
	return false
}

func (f finder) holds(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.TypeParam:
		return f.typeParam(t)
	case *types.Map:
		return f.holds(t.Key()) || f.holds(t.Elem())
	case interface{ Elem() types.Type }:
		return f.holds(t.Elem())
	case *types.Signature:
		return f.tuple(t.Params()) || f.tuple(t.Results())
	case *types.Named:
		return f.any(t.TypeArgs().Types())
	case *types.Interface:
		return f.any(t.EmbeddedTypes())
	case *types.Union:
		return f.any(terms(t))
	}
	return false
}

func (f finder) typeParam(t *types.TypeParam) bool {
	if t == f.tp || f.seen[t] {
		return t == f.tp
	}
	f.seen[t] = true
	return f.holds(t.Constraint())
}

func (f finder) any(ts iter.Seq[types.Type]) bool {
	for t := range ts {
		if f.holds(t) {
			return true
		}
	}
	return false
}

func terms(u *types.Union) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		for term := range u.Terms() {
			if !yield(term.Type()) {
				return
			}
		}
	}
}
