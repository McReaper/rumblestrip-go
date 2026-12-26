package run_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

func TestACommandReadsWhatItIsGivenOnItsStandardInput(t *testing.T) {
	out, err := run.Run(t.Context(), run.Cmd{Dir: ".", Argv: []string{"cat"}, Stdin: strings.NewReader("the key")})
	if err != nil || out.Code != 0 || string(out.Stdout) != "the key" {
		t.Fatalf("cat = %q, exit %d, %v; want what it was given", out.Stdout, out.Code, err)
	}
}

func TestAFailingCommandSaysItsExitCode(t *testing.T) {
	out, err := run.Command(t.Context(), ".", "sh", "-c", "exit 3")
	if err != nil || out.Code != 3 {
		t.Errorf("exit 3 = %d, %v; want 3 and no error", out.Code, err)
	}
}

// WHY: a hung tool would hang the hook or the gate that started it. It is
// stopped at its deadline, and that is an error, not an exit code.
func TestAHungToolIsStoppedAtItsDeadline(t *testing.T) {
	start := time.Now()
	out, err := run.Run(t.Context(), run.Cmd{Dir: ".", Argv: []string{"sleep", "30"}, Timeout: 100 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "sleep: stopped after 100ms") || time.Since(start) > 5*time.Second {
		t.Errorf("Run = exit %d, %v, after %s; want it stopped after 100ms", out.Code, err, time.Since(start))
	}
	start = time.Now()
	_, err = run.Attached(t.Context(), run.Cmd{Dir: ".", Argv: []string{"sleep", "30"}, Stdout: io.Discard, Stderr: io.Discard, Timeout: 100 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("Attached = %v, after %s; want it stopped after 100ms", err, time.Since(start))
	}
}

// WHY: go test, stopped, leaves its test binary running, which holds its
// output open; Run returns all the same.
func TestAToolStoppedReturnsWhileItsChildHoldsItsOutput(t *testing.T) {
	start := time.Now()
	_, err := run.Run(t.Context(), run.Cmd{Dir: ".", Argv: []string{"sh", "-c", "sleep 60; :"}, Timeout: 100 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 30*time.Second {
		t.Errorf("Run = %v, after %s; want it stopped well before its child's 60s", err, time.Since(start))
	}
}

func TestEachToolHasItsDeadline(t *testing.T) {
	for argv, want := range map[string]time.Duration{
		"docker exec -i c rumblestrip check":  3 * time.Hour,
		"go-mutesting.exe --exec-timeout=12":  2 * time.Hour,
		"/usr/local/go/bin/go test ./...":     time.Hour,
		"/usr/local/bin/capslock -goos linux": 30 * time.Minute,
		"golangci-lint run":                   30 * time.Minute,
		"nilaway ./...":                       30 * time.Minute,
		"deadcode ./cmd/...":                  30 * time.Minute,
		"govulncheck ./...":                   30 * time.Minute,
		"gitleaks git .":                      30 * time.Minute,
		"docker pull ghcr.io/o/i:sha-1":       30 * time.Minute,
		"docker inspect c":                    10 * time.Minute,
		"go list ./...":                       10 * time.Minute,
		"git status":                          10 * time.Minute,
		"gh api repos/o/r":                    10 * time.Minute,
	} {
		if got := run.Deadline(strings.Fields(argv)); got != want {
			t.Errorf("Deadline(%s) = %s, want %s", argv, got, want)
		}
	}
}

// WHY: a command run as by hand, gh run watch say, may outlast any tool's
// deadline; NoDeadline leaves it to its caller, who can still stop it.
func TestNoDeadlineLeavesTheCommandToItsCaller(t *testing.T) {
	for _, c := range []struct {
		cmd    run.Cmd
		want   time.Duration
		bounds bool
	}{
		{run.Cmd{Argv: []string{"gh", "run", "watch"}, Timeout: run.NoDeadline}, 0, false},
		{run.Cmd{Argv: []string{"gh", "run", "watch"}}, 10 * time.Minute, true},
		{run.Cmd{Argv: []string{"gh", "run", "watch"}, Timeout: time.Second}, time.Second, true},
	} {
		if got, bounds := c.cmd.Limit(); got != c.want || bounds != c.bounds {
			t.Errorf("Limit(%+v) = %s, %v; want %s, %v", c.cmd, got, bounds, c.want, c.bounds)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := run.Run(ctx, run.Cmd{Dir: ".", Argv: []string{"sleep", "30"}, Timeout: run.NoDeadline})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("Run = %v, after %s; want it stopped when its caller gave up", err, time.Since(start))
	}
}

// WHY: the change's own program reads none of the caller's variables, a
// token among them, and what it starts dies at its deadline with it: a
// child left running would still hold its output, and run on.
func TestAForeignProgramGetsItsEnvAloneAndTakesItsChildrenAlong(t *testing.T) {
	t.Setenv("RUMBLESTRIP_TEST_TOKEN", "secret")
	out, err := run.Run(t.Context(), run.Cmd{
		Dir: ".", Env: []string{"PATH=/usr/bin:/bin", "X=1"}, Foreign: true,
		Argv: []string{"sh", "-c", "echo \"$RUMBLESTRIP_TEST_TOKEN:$X\""},
	})
	if err != nil || strings.TrimSpace(string(out.Stdout)) != ":1" {
		t.Errorf("the program read %q, %v; want its env alone", out.Stdout, err)
	}
	start := time.Now()
	_, err = run.Run(t.Context(), run.Cmd{
		Dir: ".", Env: []string{"PATH=/usr/bin:/bin"}, Foreign: true,
		Argv: []string{"sh", "-c", "sleep 60 & sleep 60"}, Timeout: 100 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("stopped after %s with %v; want its deadline, with its child, at once", time.Since(start), err)
	}
}
