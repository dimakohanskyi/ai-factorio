package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dwizard-factory/internal/config"
	"dwizard-factory/internal/sandbox"
)

// realPipeline runs the rig on the pipeline.yaml of the factory, past the approve gate.
func realPipeline(t *testing.T, verdicts string) *rig {
	t.Helper()
	t.Setenv("DWIZARD_FAKE_VERDICTS", verdicts)
	t.Setenv("DWIZARD_HOME", t.TempDir()) // the QA slots of the test, not those of the real runs
	g := newRig(t, "svc")
	p, err := config.LoadPipeline("../../pipeline.yaml")
	must(t, err)
	g.r.Full, g.r.P = p, p.For("")
	return g
}

func (g *rig) toEnd(t *testing.T) *State {
	t.Helper()
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	must(t, g.r.Approve(context.Background(), "c", ""))
	return g.state(t)
}

// D54: unfinished tasks run apply again with its own feedback; missing proof goes on to qa. Neither waits for the person.
func TestApplyGoesOn(t *testing.T) {
	g := realPipeline(t, "apply=changes,apply=not-verified")
	st := g.toEnd(t)
	if st.Waiting != "human" || st.Runs["apply--svc"] != 2 || st.Runs["gh-checks--svc"] != 1 || st.Runs["qa--svc"] != 1 {
		t.Fatalf("want apply twice, then the merge, got %s %s %v", st.Waiting, st.Reason, st.Runs)
	}
	if p := readFile(t, g, "logs/apply--svc-r2.log"); !strings.Contains(p, "fake feedback from apply round 1") {
		t.Errorf("apply r2 lacks its open tasks:\n%s", p)
	}
}

func TestApplyLoopEnds(t *testing.T) {
	g := realPipeline(t, "apply=changes,apply=changes,apply=changes,apply=changes")
	if st := g.toEnd(t); st.Waiting != "escalate" || st.Runs["apply--svc"] != 4 || !strings.Contains(st.Reason, "over max_rounds") {
		t.Fatalf("got %s %s %v", st.Waiting, st.Reason, st.Runs)
	}
}

// D55: the explorer is not asked by qa, nor by apply after a send-back. It still answers a first-round question of apply.
func TestWhoIsAsked(t *testing.T) {
	for name, c := range map[string]struct {
		verdicts, reason string
		consults         int
	}{
		"qa":            {"qa=needs-human", "fake feedback from qa", 0},
		"apply, rework": {"qa=changes,apply=pass,apply=needs-human", "fake feedback from apply", 0},
		"apply, first":  {"apply=needs-human", "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			g := realPipeline(t, c.verdicts)
			addExplorer(t, g)
			calls, fake := 0, g.r.H.Run
			g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
				if !strings.HasPrefix(s.Session, "explore/") {
					return fake(ctx, s)
				}
				calls++
				return sandbox.Outcome{}, os.WriteFile(filepath.Join(g.store, "changes", "c", "consult", "1.json"), []byte(`{"answer":"x"}`), 0o644)
			}
			st := g.toEnd(t)
			want := "escalate"
			if c.consults > 0 {
				want = "human" // answered: on to the merge
			}
			if calls != c.consults || st.Waiting != want || !strings.Contains(st.Reason, c.reason) {
				t.Errorf("consults %d, waiting %s: %s", calls, st.Waiting, st.Reason)
			}
		})
	}
}

// Exit 75 of a cmd step stops for the person; exit 1 goes back to apply (D53).
func TestCmdExitNoResult(t *testing.T) {
	for code, want := range map[int]string{75: "escalate", 1: "human"} {
		g := realPipeline(t, "")
		exec, done := g.r.H.Exec, false
		g.r.H.Exec = func(ctx context.Context, sb, dir, cmd, log string) (int, error) {
			if strings.Contains(cmd, "gh-checks.sh") && !done {
				done = true
				return code, os.WriteFile(log, []byte("why\n"), 0o644)
			}
			return exec(ctx, sb, dir, cmd, log)
		}
		st := g.toEnd(t)
		if applies := st.Runs["apply--svc"]; st.Waiting != want || (code == 1) != (applies == 2) {
			t.Errorf("exit %d: waiting %s, apply ran %d times", code, st.Waiting, applies)
		}
	}
}

// gh-checks.sh against a fake gh and git (D53).
func TestGHChecksScript(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	const fake = `#!/bin/sh
echo "${0##*/} $*" >> "$DIR/calls"
case "${0##*/} $*" in
"git rev-parse"*) echo "$MINE" ;;
"git merge-base"*) [ -n "$AHEAD" ] ;;
"gh pr view"*) echo '{"mergeable":"'"$MERGE"'","headRefOid":"aaa","baseRefName":"main"}' ;;
"gh pr checks"*)
	[ -z "$DOWN" ] || { echo "HTTP 502" >&2; exit 1; }
	n=$(cat "$DIR/n" 2>/dev/null || echo 0); echo $((n + 1)) > "$DIR/n"
	f="$DIR/first"; [ "$n" = 0 ] && [ -s "$f" ] || f="$DIR/checks"
	[ -s "$f" ] || { echo "no checks reported on the 'x' branch" >&2; exit 1; }
	cat "$f" ;;
"gh run view"*) printf 'job\tstep\t2026-12-23T14:57:26.67Z --- FAIL: TestCold\n'; i=0; while [ $i -lt 90 ]; do i=$((i+1)); echo "cleanup $i"; done ;;
esac
`
	check := func(name, workflow, bucket string) string {
		return `{"name":"` + name + `","workflow":"` + workflow + `","bucket":"` + bucket + `","link":"https://github.com/o/r/actions/runs/1/job/42"}`
	}
	green, bot := check("Go checks", "CI", "pass"), check("Bot", "", "skipping")
	for name, c := range map[string]struct {
		first, checks, env string
		code               int
		want               string
	}{
		"green":          {"", "[" + green + "," + bot + "]", "", 0, "GitHub checks: ok"},
		"waits":          {"[" + check("Integration", "Integration", "pending") + "]", "[" + green + "]", "", 0, "GitHub checks: ok"},
		"red":            {"", "[" + green + "," + check("Integration", "Integration", "fail") + "]", "", 1, "--- FAIL: TestCold"},
		"policy red":     {"", "[" + green + "," + check("Policy", "PR Policy", "fail") + "]", "", 0, "a policy check is red"},
		"policy pending": {"", "[" + green + "," + check("Policy", "PR Policy", "pending") + "]", "", 0, "GitHub checks: ok"},
		"no checks":      {"", "", "", 0, "no GitHub checks for the code"},
		"only skipped":   {"", "[" + bot + "]", "", 0, "no GitHub checks for the code"},
		"conflict":       {"", "[" + bot + "]", "MERGE=CONFLICTING", 1, "git merge origin/main"},
		"not pushed":     {"", "[" + green + "]", "MINE=bbb", 1, "Push the branch"},
		"PR is ahead":    {"", "[" + green + "]", "MINE=bbb AHEAD=1", 0, "GitHub checks: ok"},
		"time limit":     {"", "[" + check("Integration", "Integration", "pending") + "]", "GH_CHECKS_LIMIT=1", 75, "did not finish"},
		"cancelled":      {"", "[" + check("Integration", "Integration", "cancel") + "]", "", 75, "cancelled"},
		"GitHub down":    {"", "[]", "DOWN=1", 75, "HTTP 502"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for f, body := range map[string]string{"gh": fake, "git": fake, "first": c.first, "checks": c.checks} {
				must(t, os.WriteFile(filepath.Join(dir, f), []byte(body), 0o755))
			}
			cmd := exec.Command("sh", "../../skillsets/spec-driven/scripts/gh-checks.sh", "o/r", "7")
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DIR="+dir, "MINE=aaa", "MERGE=MERGEABLE", "AHEAD=", "DOWN=",
				"GH_CHECKS_POLL=0.05", "GH_CHECKS_APPEAR=1", "GH_CHECKS_LIMIT=20")
			cmd.Env = append(cmd.Env, strings.Fields(c.env)...)
			out, _ := cmd.CombinedOutput()
			if got := cmd.ProcessState.ExitCode(); got != c.code || !strings.Contains(string(out), c.want) {
				t.Errorf("exit %d, want %d with %q:\n%s", got, c.code, c.want, out)
			}
			calls := readPath(t, filepath.Join(dir, "calls"))
			for _, bad := range []string{"push", "comment", "edit", "gh pr merge", "gh api"} {
				if strings.Contains(calls, bad) {
					t.Errorf("the script must only read, called %s:\n%s", bad, calls)
				}
			}
		})
	}
}
