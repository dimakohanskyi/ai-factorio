package sandbox

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Usage is what one agent run wrote to its log.
type Usage struct {
	Offset                               int64  // where the run starts in the log
	Agent                                string // claude | copilot, "" if the log does not say
	Session                              string // copilot session id
	Model                                string
	USD                                  float64 // claude
	Credits                              float64 // copilot: the total of the session so far, not of this run
	Input, Output, CacheRead, CacheWrite int64   // copilot logs only the output tokens
	Duration                             time.Duration
	At                                   time.Time // zero for claude
}

// Runs splits an agent log into its runs: each ends with a `result` line. A cut-off last run counts if it
// has a model or a cost.
func Runs(b []byte) []Usage {
	var out []Usage
	var u Usage
	var first, last time.Time
	var pos int64
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line = b[:i+1]
		}
		b = b[len(line):]
		pos += int64(len(line))
		var l struct {
			Type         string    `json:"type"`
			Timestamp    time.Time `json:"timestamp"`
			SessionID    string    `json:"sessionId"`
			TotalCostUSD *float64  `json:"total_cost_usd"`
			DurationMS   int64     `json:"duration_ms"`
			Usage        struct {
				Input      int64 `json:"input_tokens"`
				Output     int64 `json:"output_tokens"`
				CacheRead  int64 `json:"cache_read_input_tokens"`
				CacheWrite int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
			Message struct {
				Model string `json:"model"`
			} `json:"message"`
			Data json.RawMessage `json:"data"`
		}
		// a field of another type in some line must not drop the line
		_ = json.Unmarshal(line, &l)
		var d struct {
			Model        string  `json:"model"`
			OutputTokens int64   `json:"outputTokens"`
			TotalNanoAiu float64 `json:"totalNanoAiu"`
		}
		_ = json.Unmarshal(l.Data, &d)
		if !l.Timestamp.IsZero() {
			if first.IsZero() {
				first = l.Timestamp
			}
			last = l.Timestamp
		}
		switch l.Type {
		case "assistant": // claude
			u.Agent = "claude"
			if l.Message.Model != "" && l.Message.Model != "<synthetic>" {
				u.Model = l.Message.Model
			}
		case "assistant.message": // copilot
			u.Agent = "copilot"
			if d.Model != "" {
				u.Model = d.Model
			}
			u.Output += d.OutputTokens
		case "session.usage_checkpoint":
			u.Agent, u.Credits = "copilot", d.TotalNanoAiu/1e9
		case "result":
			u.Session, u.At = l.SessionID, l.Timestamp
			// copilot's sessionDurationMs counts from the start of a resumed session: use the line times
			u.Duration = last.Sub(first)
			if l.DurationMS > 0 {
				u.Duration = time.Duration(l.DurationMS) * time.Millisecond
			}
			if l.TotalCostUSD != nil {
				u.USD, u.Input, u.Output = *l.TotalCostUSD, l.Usage.Input, l.Usage.Output
				u.CacheRead, u.CacheWrite = l.Usage.CacheRead, l.Usage.CacheWrite
			}
			out = append(out, u)
			u, first = Usage{Offset: pos}, time.Time{}
		}
	}
	if u.Model != "" || u.Credits > 0 {
		u.Duration = last.Sub(first)
		out = append(out, u)
	}
	return out
}

// OwnCredits is what one run cost: a resumed copilot session reports its total from the start.
func OwnCredits(total, before float64) float64 {
	if total >= before {
		return total - before
	}
	return total
}

// creditsBefore is the total that the session had reached before this run: in the earlier part of this log
// or in another log of the change (consult-1.log, consult-2.log).
// ponytail: an interactive explorer session has no log, so the first consult that resumes it includes its cost.
func creditsBefore(logPath string, start int64, sid string) float64 {
	var best float64
	logs, _ := filepath.Glob(filepath.Join(filepath.Dir(logPath), "*.log"))
	for _, p := range logs {
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte(sid)) {
			continue
		}
		if p == logPath && int64(len(b)) >= start {
			b = b[:start]
		}
		for _, u := range Runs(b) {
			if u.Session == sid {
				best = max(best, u.Credits)
			}
		}
	}
	return best
}
