// Package parallel runs independent pieces of work at once.
package parallel

import "sync"

// Map calls f on each item, at most limit of them at once, and returns
// f's results in the items' order once every call has returned. A limit
// below 1 runs one at a time.
func Map[T, R any](items []T, limit int, f func(T) R) []R {
	out := make([]R, len(items))
	slots := make(chan struct{}, max(limit, 1))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = f(item)
		})
	}
	wg.Wait()
	return out
}
