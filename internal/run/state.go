package run

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

var errNoState = errors.New("no state.json: not a started change")

// State is changes/<change>/state.json.
type State struct {
	Change    string              `json:"change"`
	Ticket    string              `json:"ticket"`
	Repos     []string            `json:"repos"`
	Status    string              `json:"status"`            // running | waiting | stopped | done
	Waiting   string              `json:"waiting,omitempty"` // approve | human | halt | escalate
	Reason    string              `json:"reason,omitempty"`
	Mode      string              `json:"mode,omitempty"`       // factory.yaml mode the change started in; its sandboxes and agents stay for the whole change
	Size      string              `json:"size,omitempty"`       // flow: normal (empty) | quick (D38)
	Cursor    int                 `json:"cursor"`               // unit index in the pipeline
	Rounds    map[string]int      `json:"rounds"`               // back_to target -> times sent back
	Runs      map[string]int      `json:"runs"`                 // <step>[--<repo>] -> last round run
	Feedback  map[string][]string `json:"feedback,omitempty"`   // <step>[--<repo>] -> feedback for its next run
	Note      string              `json:"note,omitempty"`       // human note for the next unit's agent steps
	Only      []string            `json:"only,omitempty"`       // per-repo steps run only for these repos ...
	OnlyUntil int                 `json:"only_until,omitempty"` // ... up to and including this unit
	Consults  int                 `json:"consults,omitempty"`   // explorer answers used for stuck steps
	PR        map[string]int      `json:"pr"`
	SHA       map[string]string   `json:"sha,omitempty"`  // review flow: the head commit each repo is reviewed at
	Base      map[string]string   `json:"base,omitempty"` // review of a `Range:`: the commit it starts from
	PID       int                 `json:"pid,omitempty"`  // factory process running the change; 0 when it waits or is done
	CostUSD   float64             `json:"cost_usd"`
	Credits   float64             `json:"credits"`
	Updated   time.Time           `json:"updated"`
}

func newState(change, ticket string, repos []string) *State {
	return &State{Change: change, Ticket: ticket, Repos: repos, Status: "running",
		Rounds: map[string]int{}, Runs: map[string]int{}, Feedback: map[string][]string{}, PR: map[string]int{}}
}

func loadState(dir string) (*State, error) {
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNoState
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	for _, m := range []*map[string]int{&s.Rounds, &s.Runs, &s.PR} {
		if *m == nil {
			*m = map[string]int{}
		}
	}
	if s.Feedback == nil {
		s.Feedback = map[string][]string{}
	}
	return &s, nil
}

func writeState(dir string, s *State) error {
	s.Updated = time.Now().UTC()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "state.json.tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

// Result is results/<step>[--<repo>]-r<n>.json (CONTRACTS section 5).
type Result struct {
	Step     string `json:"step"`
	Repo     string `json:"repo,omitempty"`
	Round    int    `json:"round"`
	Verdict  string `json:"verdict"`
	Summary  string `json:"summary"`
	Feedback string `json:"feedback,omitempty"`
	PR       int    `json:"pr,omitempty"`
}

func readResult(path string) (*Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Result
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Verdict == "" {
		return nil, errors.New("result has no verdict")
	}
	return &r, nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// SavedMode is the mode a change started in, or "" for a change without one (or no such change).
func SavedMode(storeDir, change string) string {
	st, err := loadState(filepath.Join(storeDir, "changes", change))
	if err != nil {
		return ""
	}
	return st.Mode
}
