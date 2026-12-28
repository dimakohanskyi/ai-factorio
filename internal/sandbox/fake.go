package sandbox

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FakeRun stands in for Run with --fake-agent: no sbx, no agent. It writes the prompt to LogPath and a
// canned result next to it (logs/<x>.log -> results/<x>.json, CONTRACTS section 4).
// AI_FACTORIO_FAKE_VERDICTS="code-review=changes,code-review=pass" scripts verdicts: the k-th entry for a step
// is its verdict in round k; anything unscripted is pass.
func FakeRun(_ context.Context, s Step) (Outcome, error) {
	// Session: <change>/<step>/<repo>/r<round>
	parts := strings.Split(s.Session, "/")
	if len(parts) != 4 {
		return Outcome{ExitCode: 1}, fmt.Errorf("fake: bad session %q", s.Session)
	}
	step, repo := parts[1], parts[2]
	round, _ := strconv.Atoi(strings.TrimPrefix(parts[3], "r"))

	verdict, k := "pass", 0
	for _, e := range strings.Split(cmp.Or(os.Getenv("AI_FACTORIO_FAKE_VERDICTS"), os.Getenv("DWIZARD_FAKE_VERDICTS")), ",") {
		if name, v, ok := strings.Cut(strings.TrimSpace(e), "="); ok && name == step {
			if k++; k == round {
				verdict = v
			}
		}
	}

	res := map[string]any{"step": step, "round": round, "verdict": verdict, "summary": "fake " + verdict}
	if repo != "" {
		res["repo"] = repo
	}
	if verdict != "pass" {
		res["feedback"] = fmt.Sprintf("fake feedback from %s round %d", step, round)
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	resPath := strings.TrimSuffix(strings.Replace(s.LogPath, "/logs/", "/results/", 1), ".log") + ".json"
	for p, data := range map[string][]byte{s.LogPath: []byte(s.Prompt), resPath: b} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return Outcome{ExitCode: 1}, err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return Outcome{ExitCode: 1}, err
		}
	}
	return Outcome{}, nil
}
