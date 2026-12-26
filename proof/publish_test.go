package proof_test

import (
	"slices"
	"strings"
	"testing"
)

const ciWorkflow = "../.github/workflows/ci.yml"

// WHY: the registry's answers, as the publish steps ask them. The image
// behind sha-<commit> appears at the PUBLISHED_AFTER-th look, and every
// call lands in $LOG, for the proof to read.
const publishFake = `docker() {
  echo "docker $*" >> "$LOG"
  case "$*" in
  "buildx imagetools inspect "*)
    n=$(($(cat "$RUNNER_TEMP/looks" 2>/dev/null || echo 0) + 1))
    echo "$n" > "$RUNNER_TEMP/looks"
    [ "$n" -ge "$PUBLISHED_AFTER" ] ;;
  esac
}
gunzip() { echo "gunzip $*" >> "$LOG"; }
sleep() { echo "sleep $*" >> "$LOG"; }
`

const ghcrImage = "ghcr.io/mcreaper/rumblestrip"

// WHY: a step's calls, in order, are what it does to the registry, on
// commit abc and tag v1.2.3. Its looks at the registry are left out, and
// $RUNNER_TEMP stays a name: both change from run to run.
func publishCalls(t *testing.T, step, publishedAfter string) (int, string, string) {
	t.Helper()
	tmp := t.TempDir()
	out, code, log := runStep(t, publishFake+stepRun(t, ciWorkflow, step), "IMAGE="+ghcrImage, "GITHUB_SHA=abc", "GITHUB_REF_NAME=v1.2.3",
		"GITHUB_REF_TYPE=branch", "PUBLISHED_AFTER="+publishedAfter, "RUNNER_TEMP="+tmp)
	var calls []string
	for line := range strings.Lines(log) {
		if !strings.HasPrefix(line, "docker buildx imagetools inspect ") {
			calls = append(calls, strings.ReplaceAll(strings.TrimSpace(line), tmp, "$RUNNER_TEMP"))
		}
	}
	return code, out, strings.Join(calls, "\n")
}

// WHY: an app's pin runs the image behind sha-<commit>, so it never
// changes once main published it. A release tag builds nothing: it gives
// main's image its version and latest, by the same digest. A tag made
// before main's run ended waits for it, and one main never published
// fails, saying so.
func TestAReleaseTagNamesTheImageMainPublished(t *testing.T) {
	create := "docker buildx imagetools create --prefer-index=false --tag " + ghcrImage + ":v1.2.3 --tag " + ghcrImage + ":latest " + ghcrImage + ":sha-abc"
	for _, c := range []struct {
		name, publishedAfter string
		code                 int
		calls                []string
	}{
		{"published", "1", 0, []string{create}},
		{"published once main's run ends", "3", 0, []string{"sleep 30", "sleep 30", create}},
		{"never published", "1000", 1, slices.Repeat([]string{"sleep 30"}, 59)},
	} {
		code, out, calls := publishCalls(t, "Name the image main published", c.publishedAfter)
		if want := strings.Join(c.calls, "\n"); code != c.code || calls != want {
			t.Errorf("%s: exit %d, want %d; calls:\n%s\nwant:\n%s\n%s", c.name, code, c.code, calls, want, out)
		}
		if c.code != 0 && !strings.Contains(out, "::error::Main never published "+ghcrImage+":sha-abc") {
			t.Errorf("%s: the failure doesn't say main never published the image:\n%s", c.name, out)
		}
	}
}

// WHY: a run again on main builds another image, which could differ: the
// first stays behind sha-<commit>, and main names it.
func TestMainPublishesACommitsImageOnce(t *testing.T) {
	sha := ghcrImage + ":sha-abc"
	main := "docker buildx imagetools create --prefer-index=false --tag " + ghcrImage + ":main " + sha
	for publishedAfter, want := range map[string][]string{
		"1000": {"gunzip -c $RUNNER_TEMP/rumblestrip.tar.gz", "docker load --quiet", "docker tag rumblestrip:ci " + sha, "docker push --quiet " + sha, main},
		"1":    {main},
	} {
		code, out, calls := publishCalls(t, "Publish the image proven above", publishedAfter)
		if code != 0 || calls != strings.Join(want, "\n") {
			t.Errorf("published at look %s: exit %d; calls:\n%s\nwant:\n%s\n%s", publishedAfter, code, calls, strings.Join(want, "\n"), out)
		}
	}
}

// WHY: main proved a tag's commit, so a tag runs no build and no proof,
// whose image could differ from main's. Only the jobs that publish write
// packages, and only main or the owner's tag runs them.
func TestOnlyMainBuildsAndOnlyThePublishingJobsWritePackages(t *testing.T) {
	js := jobs(t, ciWorkflow)
	for id, want := range map[string]string{
		"rumblestrip": "    if: github.ref_type != 'tag'\n",
		"publish":     "    if: github.ref == 'refs/heads/main'\n",
		"release":     "    if: github.ref_type == 'tag'\n",
	} {
		if !strings.Contains(js[id], want) {
			t.Errorf("ci.yml's %s job lacks %q", id, want)
		}
	}
	for _, never := range []string{"needs:", "actions/checkout", "build-push-action", "go test", "docker push"} {
		if strings.Contains(js["release"], never) {
			t.Errorf("the release job has %q:\n%s", never, js["release"])
		}
	}
	for id, body := range js {
		if writes := strings.Contains(body, "packages: write"); writes != (id == "publish" || id == "release") {
			t.Errorf("ci.yml's %s job writes packages: %v", id, writes)
		}
	}
}
