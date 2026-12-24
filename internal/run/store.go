package run

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// LoadState reads changes/<change>/state.json of a change folder (read-only callers: factory web).
func LoadState(dir string) (*State, error) { return loadState(dir) }

// ReadResult reads one results/<step>[--<repo>]-r<n>.json.
func ReadResult(path string) (*Result, error) { return readResult(path) }

// Event is one line of events.jsonl (written by Runner.event).
type Event struct {
	TS     time.Time `json:"ts"`
	Step   string    `json:"step"`
	Repo   string    `json:"repo"`
	Round  int       `json:"round"`
	Event  string    `json:"event"`
	Detail string    `json:"detail"`
}

// ReadEvents reads events.jsonl of a change folder; bad lines are skipped, a missing file is no events.
func ReadEvents(dir string) ([]Event, error) {
	f, err := os.Open(filepath.Join(dir, "events.jsonl"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}
