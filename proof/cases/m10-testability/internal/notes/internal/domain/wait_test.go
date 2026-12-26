package domain_test

import (
	"os"
	"testing"
	"time"
)

func TestATestMayReadTheClockAndTheEnvironment(t *testing.T) {
	start := time.Now()
	time.Sleep(time.Millisecond)
	select {
	case <-time.After(time.Second):
		t.Fatal("timed out")
	default:
	}
	if time.Since(start) <= 0 || os.Getenv("NOTES_PREFIX") == "\x00" {
		t.Error("the clock went back")
	}
}
