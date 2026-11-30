package parallel_test

import (
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/parallel"
)

// WHY: each call takes a second of the bubble's clock, so the time Map
// takes counts the rounds it needed, and the most calls running at once
// is the limit it kept.
func TestMapRunsTheItemsAtOnceUpToItsLimitAndKeepsTheirOrder(t *testing.T) {
	for _, c := range []struct {
		limit, items, rounds, most int
	}{
		{limit: 5, items: 5, rounds: 1, most: 5},
		{limit: 2, items: 5, rounds: 3, most: 2},
		{limit: 0, items: 3, rounds: 3, most: 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			var mu sync.Mutex
			running, most := 0, 0
			items, want := make([]int, c.items), make([]int, c.items)
			for i := range items {
				items[i], want[i] = i, i*10
			}
			start := time.Now()
			got := parallel.Map(items, c.limit, func(i int) int {
				mu.Lock()
				running++
				most = max(most, running)
				mu.Unlock()
				time.Sleep(time.Second)
				mu.Lock()
				running--
				mu.Unlock()
				return i * 10
			})
			if !slices.Equal(got, want) {
				t.Errorf("limit %d: Map returned %v, want %v", c.limit, got, want)
			}
			if took := time.Since(start); took != time.Duration(c.rounds)*time.Second || most != c.most {
				t.Errorf("limit %d, %d items: took %v and ran %d at once, want %d rounds and %d at once", c.limit, c.items, took, most, c.rounds, c.most)
			}
		})
	}
}
