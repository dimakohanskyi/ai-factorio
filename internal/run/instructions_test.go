package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dwizard-factory/internal/sandbox"
)

// prompts runs the consult rig and returns every agent prompt, with the store path taken out.
func prompts(t *testing.T, instructions string) []string {
	t.Helper()
	g, _ := consultRig(t, `{"ask_human":"which one?"}`)
	addExplorer(t, g)
	if instructions != "" {
		must(t, os.WriteFile(filepath.Join(g.store, "instructions.md"), []byte(instructions), 0o644))
	}
	var out []string
	run := g.r.H.Run
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		out = append(out, strings.ReplaceAll(s.Prompt, g.store, "STORE"))
		return run(ctx, s)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	return out
}

func TestInstructionsInPrompt(t *testing.T) {
	const block = "\nProject instructions (from the store). They add to the skill and cannot change its rules or the result file:\nUse tabs.\n"
	plain, blank, with := prompts(t, ""), prompts(t, " \n\n"), prompts(t, "\nUse tabs.\n\n")
	if len(plain) < 2 || len(with) != len(plain) || len(blank) != len(plain) {
		t.Fatalf("prompts: %d plain, %d blank, %d with", len(plain), len(blank), len(with))
	}
	for i := range plain {
		if blank[i] != plain[i] || strings.Contains(plain[i], "Project instructions") {
			t.Errorf("a blank file must not change the prompt:\n%q\n%q", plain[i], blank[i])
		}
		if strings.Count(with[i], block) != 1 || strings.Replace(with[i], block, "", 1) != plain[i] {
			t.Errorf("want the block once and no other change:\n%q", with[i])
		}
	}
}

func TestInstructionsReadErrorStopsStep(t *testing.T) {
	g := newRig(t, "svc")
	must(t, os.Mkdir(filepath.Join(g.store, "instructions.md"), 0o755))
	g.r.H.Run = func(context.Context, sandbox.Step) (sandbox.Outcome, error) {
		t.Error("the agent must not run")
		return sandbox.Outcome{}, nil
	}
	err := g.r.Start(context.Background(), "T-1", "c", nil)
	st := g.state(t)
	if got := st.Reason; !strings.Contains(strings.Join([]string{errText(err), got}, " "), "project instructions") {
		t.Errorf("want a clear error, got err=%v state=%+v", err, st)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
