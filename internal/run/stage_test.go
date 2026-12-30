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
	"ai-factorio/internal/sandbox"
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

// runRig is stageRig with the real pipeline, v1 on stage, and PRs 7 and 8 in the list. verdicts scripts the agent;
// a "changes" verdict also leaves a fix draft, as the skill does.
func runRig(t *testing.T, verdicts string) *rig {
	t.Helper()
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", verdicts)
	g, _, infra := stageRig(t)
	p, err := config.LoadPipeline("../../pipeline.yaml")
	must(t, err)
	g.r.Full = p
	pin(infra, "Release api v1 to stage", "api", "aaa")
	g.r.F.MCP = map[string][]string{"stage-db": {"checker"}, "stage-api": {"lab", "checker"}, "docs": {"thinker"}}
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		if s.Sandbox != "checker" || !strings.Contains(s.Prompt, "/skills/stage-qa/SKILL.md") {
			t.Errorf("sandbox %s, prompt %q", s.Sandbox, s.Prompt)
		}
		g.prompts = append(g.prompts, s.Prompt)
		out, err := sandbox.FakeRun(ctx, s)
		if strings.Contains(verdicts, "changes") {
			dir := filepath.Dir(filepath.Dir(s.LogPath))
			must(t, os.WriteFile(filepath.Join(dir, "fix-ticket.md"), []byte("Id: T-1\nTitle: Fix it\nRepos: svc\n\nWrong.\n"), 0o644))
		}
		return out, err
	}
	must(t, g.r.StageAdd(context.Background(), "o/svc#7"))
	must(t, g.r.StageAdd(context.Background(), "o/svc#8"))
	return g
}

func (g *rig) stageRun(t *testing.T, id, answer string) StageView {
	t.Helper()
	ctx := context.Background()
	_, ready, err := g.r.StagePrepare(ctx, []string{id}, false)
	must(t, err)
	if len(ready) != 1 {
		t.Fatalf("%s did not start", id)
	}
	must(t, g.r.StageGo(ctx, id, answer))
	return g.view(t, id)
}

func (g *rig) view(t *testing.T, id string) StageView {
	t.Helper()
	items, err := StageItems(g.store)
	must(t, err)
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("%s is not in the list", id)
	return StageView{}
}

func TestStageRunWorks(t *testing.T) {
	g := runRig(t, "")
	var note Note
	g.r.H.Notify = func(n Note) { note = n }
	if v := g.view(t, "svc-7"); v.Phase != StageToCheck {
		t.Fatalf("before: %+v", v)
	}
	// a batch: the one that is not on stage stays, with its reason
	items, ready, err := g.r.StagePrepare(context.Background(), []string{"svc-7", "svc-8"}, true)
	must(t, err)
	if len(items) != 2 || len(ready) != 1 || ready[0] != "svc-7" {
		t.Fatalf("ready %v", ready)
	}
	must(t, g.r.StageGo(context.Background(), "svc-7", ""))
	if v := g.view(t, "svc-7"); v.Phase != StageWorks || v.State.Cursor != 1 {
		t.Fatalf("after: %+v", v)
	}
	if !strings.Contains(note.Text, "on stage: works") {
		t.Errorf("message %q", note.Text)
	}
	b, err := os.ReadFile(filepath.Join(g.store, "changes", "stage-svc-7", "ticket.md"))
	must(t, err)
	for _, want := range []string{"Size: stage\n", "PR: o/svc#7\n", "Stage: svc#7 is on stage (api v1)\n", "Tools: stage-api, stage-db\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("ticket has no %q:\n%s", want, b)
		}
	}
	if s, _ := g.r.StageText(); strings.Contains(s, "svc-7") || !strings.Contains(s, "stage runs api v1") {
		t.Errorf("list:\n%s", s)
	}
	if v := g.view(t, "svc-8"); v.Phase != StageToCheck || v.State != nil {
		t.Errorf("svc-8: %+v", v)
	}
}

func TestStageRunBroken(t *testing.T) {
	g := runRig(t, "stage-qa=changes,stage-qa=changes,stage-qa=changes")
	v := g.stageRun(t, "svc-7", "")
	if v.Phase != StageBroken || v.Detail == "" || v.Fix != "T-2" {
		t.Fatalf("got %+v", v)
	}
	path := filepath.Join(g.store, "tickets", "T-2.md")
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "Id: T-2\nTitle: Fix it\nRepos: svc\n\nWrong.\n" {
		t.Errorf("ticket %q", b)
	}
	// you edited the draft: another broken check must not touch it or make a second one
	must(t, os.WriteFile(path, []byte("mine"), 0o644))
	v = g.stageRun(t, "svc-7", "")
	if b, _ := os.ReadFile(path); string(b) != "mine" || v.Fix != "T-2" || v.State.Runs["stage-qa"] != 2 {
		t.Errorf("draft %q, item %+v", b, v)
	}
	// the fix was started, and stage is still broken: that is a new ticket
	dir := filepath.Join(g.store, "changes", "fix")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, writeState(dir, newState("fix", "T-2", []string{"svc"})))
	if v = g.stageRun(t, "svc-7", ""); v.Fix != "T-3" {
		t.Errorf("fix %s, want T-3", v.Fix)
	}
}

func TestStageRunCantTell(t *testing.T) {
	g := runRig(t, "stage-qa=needs-human")
	v := g.stageRun(t, "svc-7", "")
	if v.Phase != StageCantTell || v.Detail == "" {
		t.Fatalf("got %+v", v)
	}
	if len(g.prompts) != 1 {
		t.Fatalf("%d agent runs: the explorer must not be asked", len(g.prompts))
	}
	v = g.stageRun(t, "svc-7", "use block 100")
	if v.Phase != StageWorks || !strings.Contains(g.prompts[1], "use block 100") {
		t.Fatalf("after the answer: %+v", v)
	}
	b, err := os.ReadFile(filepath.Join(g.store, "changes", "stage-svc-7", "answers.md"))
	must(t, err)
	if !strings.Contains(string(b), "use block 100") {
		t.Errorf("answers.md: %s", b)
	}
}

// The ticket of a factory change gives the fix its Id, so its explorer conversation can answer for it.
func TestStageFixOfChange(t *testing.T) {
	g := runRig(t, "stage-qa=changes")
	dir := filepath.Join(g.store, "changes", "c")
	must(t, os.MkdirAll(dir, 0o755))
	st := newState("c", "T-1", []string{"svc"})
	st.PR["svc"], st.Status = 7, "done"
	must(t, writeState(dir, st))
	must(t, g.r.StageSkip([]string{"svc-7"}))
	must(t, g.r.StageAdd(context.Background(), "o/svc#7"))
	if v := g.stageRun(t, "c", ""); v.Fix != "T-1-2" {
		t.Errorf("fix %q, want T-1-2", v.Fix)
	}
	if s := g.state(t); s.Status != "done" || s.Runs["stage-qa"] != 0 {
		t.Errorf("the finished change was touched: %+v", s)
	}
	b, _ := os.ReadFile(filepath.Join(g.store, "changes", "stage-c", "ticket.md"))
	if !strings.Contains(string(b), "Change: /store/changes/c\n") {
		t.Errorf("ticket: %s", b)
	}
}
