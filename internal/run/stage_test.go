package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ai-factorio/internal/config"
	"ai-factorio/internal/stage"
)

// gitRepo is an origin with a clone of it. The factory reads the clone, as on a real machine.
type gitRepo struct {
	t             *testing.T
	origin, clone string
	n             int
}

func newGit(t *testing.T) *gitRepo {
	g := &gitRepo{t: t, origin: t.TempDir(), clone: filepath.Join(t.TempDir(), "clone")}
	g.git("init", "-q", "-b", "main")
	g.commit("start", "README", "x")
	if out, err := exec.Command("git", "clone", "-q", g.origin, g.clone).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v %s", err, out)
	}
	return g
}

func (g *gitRepo) git(args ...string) string {
	g.t.Helper()
	c := exec.Command("git", append([]string{"-C", g.origin, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	g.n++ // tags sort by date
	c.Env = append(os.Environ(), fmt.Sprintf("GIT_COMMITTER_DATE=2026-01-01T00:%02d:00Z", g.n))
	out, err := c.CombinedOutput()
	if err != nil {
		g.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (g *gitRepo) commit(title, file, body string) string {
	g.t.Helper()
	must(g.t, os.WriteFile(filepath.Join(g.origin, file), []byte(body), 0o644))
	g.git("add", ".")
	g.git("commit", "-q", "-m", title)
	return g.git("rev-parse", "HEAD")
}

// stageRig is a store with svc (service api) on stage. svc has v1 with PR 7 and v2 with PR 8; PR 9 has no release.
func stageRig(t *testing.T) (*rig, *gitRepo, *gitRepo) {
	t.Helper()
	g := newRig(t, "svc")
	svc, infra := newGit(t), newGit(t)
	oid := map[string]string{}
	oid["7"] = svc.commit("seven", "a", "7")
	svc.git("tag", "v1")
	oid["8"] = svc.commit("eight", "a", "8")
	svc.git("tag", "v2")
	oid["9"] = svc.commit("nine", "a", "9")
	c := g.r.F.Repos["svc"]
	c.Path, c.GitHub, c.Stage = svc.clone, "o/svc", []string{"api"}
	g.r.F.Repos["svc"] = c
	g.r.F.Repos["infra"] = config.Repo{Path: infra.clone}
	g.r.F.Stage = &config.Stage{Repo: "infra", File: "pins.hcl", Release: `^Release (.+) (\S+) to stage`}
	g.r.H.GH = func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "pr" || args[1] != "view" {
			return []byte(`[{"number":7}]`), nil
		}
		if args[2] == "404" {
			return nil, errors.New("no network")
		}
		state := "MERGED"
		if oid[args[2]] == "" {
			state = "OPEN"
		}
		if strings.Contains(strings.Join(args, " "), "--jq .state") {
			return []byte(state), nil
		}
		return []byte(fmt.Sprintf(`{"state":%q,"title":"PR %s","author":{"login":"ann"},"mergeCommit":{"oid":%q}}`, state, args[2], oid[args[2]])), nil
	}
	return g, svc, infra
}

// pin writes the pins as in the real file: the comment beside a pin is old and must not be read.
func pin(infra *gitRepo, title string, images ...string) {
	body := "images = {\n"
	for i := 0; i < len(images); i += 2 {
		body += "  " + images[i] + " = \"o/x@sha256:" + images[i+1] + "\" # v0\n"
	}
	infra.commit(title, "pins.hcl", body+"}\n")
}

func check(t *testing.T, g *rig, id string) stage.Check {
	t.Helper()
	items, err := g.r.StageCheck(context.Background(), []string{id})
	must(t, err)
	return *items[0].Check
}

func want(t *testing.T, c stage.Check, state, text string) {
	t.Helper()
	if c.State != state || !strings.Contains(c.Text, text) {
		t.Errorf("got %s %q, want %s %q", c.State, c.Text, state, text)
	}
}

func TestStageCheck(t *testing.T) {
	g, _, infra := stageRig(t)
	ctx := context.Background()
	for _, n := range []string{"7", "8", "9", "10"} {
		must(t, g.r.StageAdd(ctx, "https://github.com/o/svc/pull/"+n))
	}
	pin(infra, "Release api v1 to stage (#1)", "api", "aaa")
	want(t, check(t, g, "svc-7"), stage.OnStage, "svc#7 is on stage (api v1)")
	want(t, check(t, g, "svc-8"), stage.Other, "svc#8 is in v2, but stage runs api v1")
	want(t, check(t, g, "svc-9"), stage.Unreleased, "no release contains it yet. Latest: v2")
	want(t, check(t, g, "svc-10"), stage.NotMerged, "svc#10 is not merged")

	pin(infra, "Release api v2 to stage (+1 env vars) (#2)", "api", "bbb")
	want(t, check(t, g, "svc-8"), stage.OnStage, "api v2")
	// a rollback, by a commit that names no release: the image still leads to v1
	pin(infra, "Undo the last deploy", "api", "aaa")
	want(t, check(t, g, "svc-8"), stage.Other, "stage runs api v1")
	want(t, check(t, g, "svc-7"), stage.OnStage, "api v1")

	// what cannot be read is never "not released"
	pin(infra, "Set an image by hand", "api", "ccc")
	want(t, check(t, g, "svc-8"), stage.Unknown, "no release commit names the image")
	want(t, check(t, g, "svc-10"), stage.NotMerged, "")
	pin(infra, "Remove the service", "other", "ddd")
	want(t, check(t, g, "svc-7"), stage.Unknown, "0 pins for api")
	must(t, os.RemoveAll(infra.origin))
	want(t, check(t, g, "svc-7"), stage.Unknown, "git fetch")

	if _, err := g.r.StageCheck(ctx, []string{"svc-7", "typo"}); err == nil {
		t.Error("a name that is not in the list must stop the batch")
	}
}

func TestStageServices(t *testing.T) {
	g, _, infra := stageRig(t)
	c := g.r.F.Repos["svc"]
	c.Stage = []string{"api", "api_worker"}
	g.r.F.Repos["svc"] = c
	must(t, g.r.StageAdd(context.Background(), "o/svc#8"))
	pin(infra, "Release api api_worker v1 to stage", "api", "aaa", "api_worker", "www")
	want(t, check(t, g, "svc-8"), stage.Other, "stage runs api v1, api_worker v1")
	pin(infra, "Release api v2 to stage", "api", "bbb", "api_worker", "www")
	want(t, check(t, g, "svc-8"), stage.OnStage, "is on stage (api v2), but not in api_worker v1")
}

func TestStageList(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g, _, _ := stageRig(t)
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Finish(ctx, "c", "merged")) // no PR yet: nothing to check
	l, err := stage.Load(g.store)
	must(t, err)
	if len(l.Items) != 0 {
		t.Fatalf("a change without a PR is in the list: %+v", l.Items)
	}

	st := g.state(t)
	st.PR = map[string]int{"svc": 7}
	must(t, writeState(filepath.Join(g.store, "changes", "c"), st))
	must(t, g.r.StageAdd(ctx, "o/svc#7")) // the PR of a change adds the change
	l, err = stage.Load(g.store)
	must(t, err)
	if len(l.Items) != 1 || l.Items[0].ID != "c" || l.Items[0].Ticket != "T-1" || l.Items[0].Title != "Add version to health" {
		t.Fatalf("got %+v", l.Items)
	}
	if g.r.StageAdd(ctx, "o/svc#7") == nil {
		t.Error("added twice")
	}
	must(t, g.r.StageSkip([]string{"c"}))
	if s, _ := g.r.StageText(); !strings.Contains(s, "nothing to check") {
		t.Errorf("skipped item is still shown: %s", s)
	}
	must(t, g.r.StageAdd(ctx, "o/svc#7")) // brings it back

	for _, bad := range []string{"o/none#1", "svc", "o/svc#404"} {
		if g.r.StageAdd(ctx, bad) == nil {
			t.Errorf("added %s", bad)
		}
	}
	c := g.r.F.Repos["svc"]
	c.Stage = nil
	g.r.F.Repos["svc"] = c
	if err := g.r.StageAdd(ctx, "o/svc#8"); err == nil || !strings.Contains(err.Error(), "does not deploy") {
		t.Errorf("repo without stage: %v", err)
	}
}

// A change enters the list by itself when it ends, and stays done.
func TestStageAfterMerge(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g, _, _ := stageRig(t)
	ctx := context.Background()
	gh := g.r.H.GH
	g.r.H.GH = func(ctx context.Context, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "--jq .state") {
			return []byte("OPEN"), nil // still open while the pipeline runs
		}
		return gh(ctx, args...)
	}
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	must(t, g.r.Resume(ctx, "c", "", "merged"))
	if st := g.state(t); st.Status != "done" {
		t.Fatalf("status %s", st.Status)
	}
	l, err := stage.Load(g.store)
	must(t, err)
	if len(l.Items) != 1 || l.Items[0].ID != "c" || l.Items[0].PRs["svc"] != 7 {
		t.Fatalf("got %+v", l.Items)
	}
}
