package proof_test

import (
	"slices"
	"strings"
	"testing"
)

const ciWorkflow = "../.github/workflows/ci.yml"

// WHY: the registry and GitHub, as the publish steps ask them. The image
// behind sha-abc appears at the PUBLISHED_AFTER-th look, unless REGISTRY is
// broken. A name created serves COPY as its manifest, which is the image's
// own unless COPY says otherwise. NEWEST is the newest version tag, and
// MAIN_HEAD main's head. Every call lands in $LOG, for the proof to read.
const publishFake = `printf manifest > "$RUNNER_TEMP/sha-abc"
look() {
  n=$(($(cat "$RUNNER_TEMP/looks" 2>/dev/null || echo 0) + 1))
  echo "$n" > "$RUNNER_TEMP/looks"
  if [ "$REGISTRY" = broken ]; then
    echo "ERROR: failed to authorize: 503 Service Unavailable" >&2
    return 1
  fi
  [ "$n" -ge "$PUBLISHED_AFTER" ] && return 0
  echo "ERROR: $1: not found" >&2
  return 1
}
docker() {
  echo "docker $*" >> "$LOG"
  case "$*" in
  "buildx imagetools inspect --raw "*) cat "$RUNNER_TEMP/${5##*:}" ;;
  "buildx imagetools inspect "*) look "$4" ;;
  "buildx imagetools create "*) printf %s "$COPY" > "$RUNNER_TEMP/${6##*:}" ;;
  esac
}
git() {
  echo "git $*" >> "$LOG"
  case "$*" in
  *refs/heads/main) printf '%s\trefs/heads/main\n' "$MAIN_HEAD" ;;
  *"v*") printf 'c1\trefs/tags/%s\nc2\trefs/tags/v0.1.0\n' "$NEWEST" ;;
  esac
}
gunzip() { echo "gunzip $*" >> "$LOG"; }
sleep() { echo "sleep $*" >> "$LOG"; }
`

const ghcrImage = "ghcr.io/mcreaper/rumblestrip"

type publishCase struct {
	name  string
	env   []string
	code  int
	calls []string
	says  string
}

// WHY: a step's calls, in order, are what it does to the registry, on
// commit abc and tag v1.2.3. Its looks at the registry and GitHub are left
// out, and $RUNNER_TEMP stays a name: both change from run to run.
func publishCalls(t *testing.T, step string, c publishCase) {
	t.Helper()
	tmp := t.TempDir()
	out, code, log := runStep(t, publishFake+stepRun(t, ciWorkflow, step), append([]string{
		"IMAGE=" + ghcrImage, "GITHUB_SHA=abc", "GITHUB_REF_NAME=v1.2.3", "GITHUB_SERVER_URL=https://github.com", "GITHUB_REPOSITORY=o/r",
		"PUBLISHED_AFTER=1", "REGISTRY=up", "COPY=manifest", "NEWEST=v1.2.3", "MAIN_HEAD=abc", "RUNNER_TEMP=" + tmp,
	}, c.env...)...)
	var calls []string
	for line := range strings.Lines(log) {
		if !strings.HasPrefix(line, "docker buildx imagetools inspect ") && !strings.HasPrefix(line, "git ") {
			calls = append(calls, strings.ReplaceAll(strings.TrimSpace(line), tmp, "$RUNNER_TEMP"))
		}
	}
	if got, want := strings.Join(calls, "\n"), strings.Join(c.calls, "\n"); code != c.code || got != want || !strings.Contains(out, c.says) {
		t.Errorf("%s: exit %d, want %d; calls:\n%s\nwant:\n%s\noutput, which must say %q:\n%s", c.name, code, c.code, got, want, c.says, out)
	}
}

func create(tag string) string {
	return "docker buildx imagetools create --prefer-index=false --tag " + ghcrImage + ":" + tag + " " + ghcrImage + ":sha-abc"
}

// WHY: an app's pin runs the image behind sha-<commit>, so it never
// changes once main published it. A release tag builds nothing: it gives
// main's image its version, and latest if it's the newest, by the same
// digest. A tag made before main's run ended waits for it. One main never
// published fails, saying so, and a registry's error fails at once, with
// its words, rather than pass for an image never published.
func TestAReleaseTagNamesTheImageMainPublished(t *testing.T) {
	for _, c := range []publishCase{
		{"the newest version", nil, 0, []string{create("v1.2.3"), create("latest")}, ""},
		{"a patch to an older version", []string{"NEWEST=v1.3.0"}, 0, []string{create("v1.2.3")}, ""},
		{"published once main's run ends", []string{"PUBLISHED_AFTER=3"}, 0, []string{"sleep 30", "sleep 30", create("v1.2.3"), create("latest")}, ""},
		{"never published", []string{"PUBLISHED_AFTER=1000"}, 1, slices.Repeat([]string{"sleep 30"}, 59), "::error::Main never published " + ghcrImage + ":sha-abc"},
		{"a registry's error", []string{"REGISTRY=broken"}, 1, nil, "::error::The registry didn't say whether it has " + ghcrImage + ":sha-abc: ERROR: failed to authorize: 503"},
		{"a copy as another manifest", []string{"COPY=index"}, 1, []string{create("v1.2.3")}, "::error::" + ghcrImage + ":v1.2.3 serves another manifest than " + ghcrImage + ":sha-abc"},
	} {
		publishCalls(t, "Name the image main published", c)
	}
}

// WHY: a run again on main builds another image, which could differ: the
// first stays behind sha-<commit>. Only the registry saying it has no such
// image lets the step push one, as any other error could hide the first.
// main names the image while its commit is main's head, so a run again of
// an older commit leaves it.
func TestMainPublishesACommitsImageOnce(t *testing.T) {
	sha := ghcrImage + ":sha-abc"
	push := []string{"gunzip -c $RUNNER_TEMP/rumblestrip.tar.gz", "docker load --quiet", "docker tag rumblestrip:ci " + sha, "docker push --quiet " + sha}
	for _, c := range []publishCase{
		{"not yet published", []string{"PUBLISHED_AFTER=2"}, 0, append(push, create("main")), ""},
		{"already published", nil, 0, []string{create("main")}, ""},
		{"a registry's error", []string{"REGISTRY=broken"}, 1, nil, "::error::The registry didn't say whether it has " + sha + ": ERROR: failed to authorize: 503"},
		{"main moved on", []string{"PUBLISHED_AFTER=2", "MAIN_HEAD=def"}, 0, push, ""},
		{"a copy as another manifest", []string{"COPY=index"}, 1, []string{create("main")}, "::error::" + ghcrImage + ":main serves another manifest than " + sha},
	} {
		publishCalls(t, "Publish the image proven above", c)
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
