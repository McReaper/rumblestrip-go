package proof_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const ciWorkflow = "../.github/workflows/ci.yml"

// WHY: the registry and GitHub, as the publish steps ask them. The image
// behind sha-abc appears at the PUBLISHED_AFTER-th look, unless REGISTRY is
// broken. A name created serves COPY as its manifest, which is the image's
// own unless COPY says otherwise. MAIN_HEAD is main's head. The tags are a
// real repository's, which the real git lists and sorts. Every call lands
// in $LOG, for the proof to read. docker load logs what it read once
// gunzip's output ends, as the two run side by side.
const publishFake = `printf manifest > "$RUNNER_TEMP/sha-abc"
look() {
  n=$(($(cat "$RUNNER_TEMP/looks" 2>/dev/null || echo 0) + 1))
  echo "$n" > "$RUNNER_TEMP/looks"
  if [ "$REGISTRY" = broken ]; then
    printf 'ERROR: failed to authorize: 503 Service Unavailable\n::notice::100%% forged\n' >&2
    return 1
  fi
  [ "$n" -ge "$PUBLISHED_AFTER" ] && return 0
  echo "ERROR: $1: not found" >&2
  return 1
}
docker() {
  case "$*" in
  load*)
    echo "docker $* < $(cat)" >> "$LOG"
    return ;;
  esac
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
  *) command git "$@" ;;
  esac
}
gunzip() { echo "gunzip $*"; }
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
// commit abc and tag v0.10.0. Its looks at the registry and GitHub are left
// out, and $RUNNER_TEMP stays a name: both change from run to run.
func publishCalls(t *testing.T, step string, c publishCase) {
	t.Helper()
	tmp, server := t.TempDir(), t.TempDir()
	repo := filepath.Join(server, "o", "r")
	gitIn(t, server, "init", "-q", filepath.Join("o", "r"))
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "release")
	// WHY: neither git's own order nor a version sort alone puts v0.10.0,
	// the only one that may take latest, first.
	for _, tag := range []string{"v0.1.0", "v0.9.0", "v0.10.0", "v1.0.0-rc1", "vnext"} {
		gitIn(t, repo, "tag", tag)
	}
	out, code, log := runStep(t, stepRun(t, ciWorkflow, step).with(publishFake, fakeGitHub(t)), append([]string{
		"GITHUB_SHA=abc", "GITHUB_REF_NAME=v0.10.0", "GITHUB_SERVER_URL=" + server, "GITHUB_REPOSITORY=o/r",
		"PUBLISHED_AFTER=1", "REGISTRY=up", "COPY=manifest", "MAIN_HEAD=abc", "RUNNER_TEMP=" + tmp,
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
// main's image its version, by the same digest, and latest if it's the
// newest release: never a pre-release, nor another tag v* matches. A tag made before main's run ended waits for it. One main never
// published fails, saying so, and a registry's error fails at once, with
// its words, escaped, rather than pass for an image never published.
func TestAReleaseTagNamesTheImageMainPublished(t *testing.T) {
	parallel(t)
	for _, c := range []publishCase{
		{"the newest release", nil, 0, []string{create("v0.10.0"), create("latest")}, ""},
		{"a patch to an older release", []string{"GITHUB_REF_NAME=v0.9.0"}, 0, []string{create("v0.9.0")}, ""},
		{"a pre-release", []string{"GITHUB_REF_NAME=v1.0.0-rc1"}, 0, []string{create("v1.0.0-rc1")}, ""},
		{"a tag that's no version", []string{"GITHUB_REF_NAME=vnext"}, 0, []string{create("vnext")}, ""},
		{"published once main's run ends", []string{"PUBLISHED_AFTER=3"}, 0, []string{"sleep 30", "sleep 30", create("v0.10.0"), create("latest")}, ""},
		{"never published", []string{"PUBLISHED_AFTER=1000"}, 1, slices.Repeat([]string{"sleep 30"}, 59), "::error::Main never published " + ghcrImage + ":sha-abc"},
		{"a registry's error", []string{"REGISTRY=broken"}, 1, nil, "::error::The registry didn't say whether it has " + ghcrImage + ":sha-abc: ERROR: failed to authorize: 503 Service Unavailable%0A::notice::100%25 forged\n"},
		{"a copy as another manifest", []string{"COPY=index"}, 1, []string{create("v0.10.0")}, "::error::" + ghcrImage + ":v0.10.0 serves another manifest than " + ghcrImage + ":sha-abc"},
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
	parallel(t)
	sha := ghcrImage + ":sha-abc"
	push := []string{"docker load --quiet < gunzip -c $RUNNER_TEMP/rumblestrip.tar.gz", "docker tag rumblestrip:ci " + sha, "docker push --quiet " + sha}
	for _, c := range []publishCase{
		{"not yet published", []string{"PUBLISHED_AFTER=2"}, 0, append(push, create("main")), ""},
		{"already published", nil, 0, []string{create("main")}, ""},
		{"a registry's error", []string{"REGISTRY=broken"}, 1, nil, "::error::The registry didn't say whether it has " + sha + ": ERROR: failed to authorize: 503 Service Unavailable%0A::notice::100%25 forged\n"},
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
	parallel(t)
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
