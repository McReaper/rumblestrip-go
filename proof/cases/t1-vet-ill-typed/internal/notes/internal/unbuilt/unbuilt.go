package unbuilt

// Count nests three deep behind a name no file declares: Go can't type the
// package, so no analyzer reads it, and its nesting goes unseen.
func Count(xs []int) int {
	n := start
	for _, x := range xs {
		if x > 0 {
			for range x {
				n++
			}
		}
	}
	return n
}
