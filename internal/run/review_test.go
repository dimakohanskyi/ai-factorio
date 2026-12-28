package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReviewFlow(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	ticket := func(body string) {
		must(t, os.WriteFile(filepath.Join(g.store, "tickets", "T-1.md"), []byte("Id: T-1\nTitle: Review\nSize: review\n"+body), 0o644))
	}
	head := strings.Repeat("a", 40)
	g.r.H.GH = func(context.Context, ...string) ([]byte, error) { return []byte(`{"headRefOid":"` + head + `"}`), nil }
	ctx := context.Background()

	for body, want := range map[string]string{"": "needs a `PR:", "PR: other/x#1\n": "not a repo", "PR: o/svc#1\nPR: o/svc#2\n": "one `PR:` or `Range:` line per repo"} {
		ticket(body)
		if err := g.r.Start(ctx, "T-1", "c", nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ticket %q: %v, want %q", body, err, want)
		}
	}

	ticket("PR: https://github.com/O/svc/pull/12\n")
	g.fail = "go build" // a red ci goes on to the verdict
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	if st := g.state(t); st.Status != "done" || st.PR["svc"] != 12 || st.SHA["svc"] != head {
		t.Fatalf("got %+v", st)
	}
	if want := []string{"go build ./...", "verdict o/svc 12 " + head}; !slices.Equal(g.cmds, want) {
		t.Errorf("cmds %q, want %q", g.cmds, want)
	}
}

// A `Range:` ticket reviews commits without a PR: main before a release.
func TestReviewRange(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	ticket := func(body string) {
		must(t, os.WriteFile(filepath.Join(g.store, "tickets", "T-1.md"), []byte("Id: T-1\nSize: review\n"+body), 0o644))
	}
	commits := map[string]string{"v0.1.9": strings.Repeat("a", 40), "main": strings.Repeat("b", 40)}
	g.r.H.GH = func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(commits[strings.TrimPrefix(args[1], "repos/o/svc/commits/")] + "\n"), nil
	}
	ctx := context.Background()

	for body, want := range map[string]string{
		"Range: o/svc v9..main\n":                  `no commit "v9"`,
		"Range: o/svc main..main\n":                "nothing to review",
		"PR: o/svc#1\nRange: o/svc v0.1.9..main\n": "two targets",
	} {
		g.r.H.GH = func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] == "pr" {
				return []byte(`{"headRefOid":"` + commits["main"] + `"}`), nil
			}
			return []byte(commits[strings.TrimPrefix(args[1], "repos/o/svc/commits/")] + "\n"), nil
		}
		ticket(body)
		if err := g.r.Start(ctx, "T-1", "c", nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ticket %q: %v, want %q", body, err, want)
		}
	}

	ticket("Range: o/svc v0.1.9..main\n")
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	st := g.state(t)
	if st.Status != "done" || st.PR["svc"] != 0 || st.Base["svc"] != commits["v0.1.9"] || st.SHA["svc"] != commits["main"] {
		t.Fatalf("got %+v", st)
	}
	if want := "verdict o/svc 0 " + commits["main"]; !slices.Contains(g.cmds, want) {
		t.Errorf("cmds %q, want %q", g.cmds, want)
	}
}

// New commits are picked up only by a resume that runs the checks again.
func TestReviewResumePinsHead(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	must(t, os.WriteFile(filepath.Join(g.store, "tickets", "T-1.md"), []byte("Id: T-1\nSize: review\nPR: o/svc#12\n"), 0o644))
	head := strings.Repeat("a", 40)
	g.r.H.GH = func(context.Context, ...string) ([]byte, error) { return []byte(`{"headRefOid":"` + head + `"}`), nil }
	ctx := context.Background()
	g.fail = "verdict"
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	if st := g.state(t); st.Waiting != "escalate" {
		t.Fatalf("a refused verdict must wait, got %+v", st)
	}
	old := head
	head = strings.Repeat("b", 40)
	g.fail = "verdict"
	must(t, g.r.Resume(ctx, "c", "verdict", ""))
	if got := g.state(t).SHA["svc"]; got != old {
		t.Errorf("resume from verdict moved the head to %s", got)
	}
	must(t, g.r.Resume(ctx, "c", "ci", ""))
	if got := g.state(t).SHA["svc"]; got != head {
		t.Errorf("resume from ci kept %s", got)
	}
}

// verdict.sh against a fake gh: it would approve only when nothing is wrong, and it never approves.
func TestVerdictScript(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	fake := `#!/bin/sh
echo "$*" >> "$DIR/calls"
case "$*" in
"pr view"*) cat "$DIR/info" ;;
"api user"*) echo me ;;
*"/files"*) cat "$DIR/files" ;;
"pr checks"*) echo "$CHECKS"; [ -z "$CHECKS" ] ;;
"pr comment"*) for a; do last=$a; done; cp "$last" "$DIR/body" ;;
esac
`
	ok := map[string]string{"ci": "pass", "qa": "pass", "state": "OPEN", "head": "abc", "fork": "false", "author": "mate", "add": "10", "files": "api/notes.go", "checks": ""}
	for name, c := range map[string]struct{ key, val, want string }{
		"clean":              {},
		"no required checks": {"checks", "no required checks reported", ""},
		"ci red":             {"ci", "changes", "build, lint or test: changes"},
		"qa unverified":      {"qa", "not-verified", "QA: not-verified"},
		"merged":             {"state", "MERGED", "the PR is MERGED"},
		"new commits":        {"head", "def", "new commits"},
		"fork":               {"fork", "true", "from a fork"},
		"own PR":             {"author", "me", "self-approval"},
		"large":              {"add", "900", "large diff"},
		"workflow":           {"files", ".github/workflows/ci.yml", "risky paths"},
		"migration":          {"files", "db/migrations/1.sql", "risky paths"},
		"red checks":         {"checks", "org/pr-policy fail", "required GitHub checks"},
		"range":              {"pr", "0", ""},
	} {
		t.Run(name, func(t *testing.T) {
			v := map[string]string{}
			for k, x := range ok {
				v[k] = x
			}
			if c.key != "" {
				v[c.key] = c.val
			}
			dir := t.TempDir()
			write := func(p, body string) {
				must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
				must(t, os.WriteFile(filepath.Join(dir, p), []byte(body), 0o755))
			}
			write("gh", fake)
			write("results/ci--svc-r1.json", `{"verdict":"`+v["ci"]+`"}`)
			write("results/qa--svc-r1.json", `{"verdict":"`+v["qa"]+`"}`)
			write("info", `{"state":"`+v["state"]+`","headRefOid":"`+v["head"]+`","isCrossRepository":`+v["fork"]+
				`,"author":{"login":"`+v["author"]+`"},"additions":`+v["add"]+`,"deletions":0}`)
			write("files", v["files"]+"\n")
			pr := "12"
			if c.key == "pr" {
				pr = c.val
			}
			cmd := exec.Command("sh", "../../skillsets/spec-driven/scripts/verdict.sh", "o/svc", pr, "abc", dir, "svc")
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DIR="+dir, "CHECKS="+v["checks"])
			out, err := cmd.CombinedOutput()
			if pr == "0" {
				if _, gh := os.Stat(filepath.Join(dir, "calls")); err != nil || !strings.Contains(string(out), "ready to release") || gh == nil {
					t.Errorf("a range must pass without GitHub calls: %v, %s", err, out)
				}
				return
			}
			body, calls := readPath(t, filepath.Join(dir, "body")), readPath(t, filepath.Join(dir, "calls"))
			refused := c.want != ""
			if (err != nil) != refused || !strings.Contains(body, c.want) || strings.Contains(body, "would not approve") != refused {
				t.Errorf("err %v, out %s\nbody %s", err, out, body)
			}
			if strings.Contains(calls, "/reviews") || strings.Contains(calls, "pr review") || strings.Contains(calls, "pr merge") {
				t.Errorf("the script must not approve or merge:\n%s", calls)
			}
		})
	}
}

func readPath(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	must(t, err)
	return string(b)
}
