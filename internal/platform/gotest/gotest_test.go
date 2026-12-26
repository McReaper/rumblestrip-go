package gotest_test

import (
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/gotest"
)

func TestSlowestIsTheLongestRunOfAPackagesTests(t *testing.T) {
	stream := `{"Action":"start","Package":"m/a"}
{"Action":"pass","Package":"m/a","Test":"TestLong","Elapsed":9}
{"Action":"pass","Package":"m/a","Elapsed":1.5}
{"Action":"pass","Package":"m/b","Elapsed":2.25}
{"Action":"skip","Package":"m/c","Elapsed":0}
`
	if got := gotest.Slowest(gotest.Events([]byte(stream))); got != 2250*time.Millisecond {
		t.Errorf("Slowest = %v, want 2.25s", got)
	}
}
