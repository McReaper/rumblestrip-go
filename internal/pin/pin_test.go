package pin_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/pin"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

// WHY: a caller pins Rumblestrip on its uses line, as init writes it and
// Renovate moves it; another line, or another repository's workflow,
// pins nothing.
func TestACallerPinsRumblestripOnItsUsesLine(t *testing.T) {
	caller := "jobs:\n" +
		"    uses: octo/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + commit + " # v9.9.9\n" +
		"    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-approval.yml@" + commit + "\r\n" +
		"    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + commit + "  #  v0.2.0 \n"
	for called, want := range map[string]pin.Version{"check": {Tag: "v0.2.0", Commit: commit}, "": {Commit: commit}} {
		if got, ok := pin.First([]byte(caller), called); !ok || got != want {
			t.Errorf("First(%q) = %+v, %v, want %+v", called, got, ok, want)
		}
	}
	if got, ok := pin.First([]byte(caller), "renovate"); ok {
		t.Errorf("First(renovate) = %+v, want none", got)
	}
	uses := "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + commit
	for _, l := range []string{"#" + uses + " # v0.1.0", uses + " # v0.1.0 more", uses + "0", uses + " v0.1.0", "  - run: echo '" + uses + "'"} {
		if got, ok := pin.ReadLine(l); ok {
			t.Errorf("ReadLine(%q) = %+v, want no pin", l, got)
		}
	}
	if got := pin.Image(commit); got != "ghcr.io/mcreaper/rumblestrip:sha-"+commit {
		t.Errorf("Image = %s", got)
	}
}
