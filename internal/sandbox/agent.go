package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// agentArgs is the headless command line of one agent turn. resume: the session already exists.
func agentArgs(s Step, sid string, resume bool) ([]string, error) {
	var a []string
	switch s.Agent {
	case "claude":
		a = []string{"claude", "-p", s.Prompt, "--output-format", "stream-json", "--verbose",
			"--dangerously-skip-permissions"}
		if resume {
			a = append(a, "--resume", sid) // claude: --session-id only creates
			if s.Fork {
				a = append(a, "--fork-session") // new session id, history copied; the parent stays untouched
			}
		} else {
			a = append(a, "--session-id", sid)
		}
		if s.BudgetUSD > 0 {
			a = append(a, "--max-budget-usd", strconv.FormatFloat(s.BudgetUSD, 'f', -1, 64))
		}
	case "copilot":
		a = []string{"copilot", "-p", s.Prompt, "--output-format", "json", "--yolo", "--session-id", sid} // creates or resumes
		if s.BudgetCredits > 0 {
			if s.BudgetCredits < 30 {
				return nil, fmt.Errorf("copilot --max-ai-credits must be at least 30, got %v", s.BudgetCredits)
			}
			a = append(a, "--max-ai-credits", strconv.FormatFloat(s.BudgetCredits, 'f', -1, 64))
		}
	default:
		return nil, fmt.Errorf("sandbox: agent %q not supported (claude, copilot)", s.Agent)
	}
	if s.Model != "" {
		a = append(a, "--model", s.Model)
	}
	return a, nil
}

// parseCost reads the agent's JSON lines output.
// claude: total_cost_usd of the `result` line. copilot: the last session.usage_checkpoint totalNanoAiu / 1e9.
// ponytail: 1 AI credit = 1e9 nano-AIU is inferred from the field name, not documented.
func parseCost(agent string, out []byte) (usd, credits float64) {
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var l struct {
			Type         string  `json:"type"`
			TotalCostUSD float64 `json:"total_cost_usd"`
			Data         struct {
				TotalNanoAiu float64 `json:"totalNanoAiu"`
			} `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch {
		case agent == "claude" && l.Type == "result":
			usd = l.TotalCostUSD
		case agent == "copilot" && l.Type == "session.usage_checkpoint":
			credits = l.Data.TotalNanoAiu / 1e9
		}
	}
	return usd, credits
}

// CapHit says whether a copilot agent stopped at its --max-ai-credits cap (its log has the "next model
// call is final" notice), with the agent's last message: what it did and what is left.
// ponytail: copilot only; a claude --max-budget-usd stop is not detected yet.
func CapHit(agent string, out []byte) (bool, string) {
	if agent != "copilot" {
		return false, ""
	}
	hit, last := false, ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var l struct {
			Type string `json:"type"`
			Data struct {
				InfoType string `json:"infoType"`
				Message  string `json:"message"`
				Content  string `json:"content"`
			} `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch {
		case l.Type == "session.info" && l.Data.InfoType == "session_limits" && strings.Contains(l.Data.Message, "final"):
			hit = true
		case l.Type == "assistant.message" && l.Data.Content != "":
			last = l.Data.Content
		}
	}
	if len(last) > 4000 {
		last = last[:4000]
	}
	return hit, last
}

// Run runs one headless agent turn in the step's sandbox and work dir. A rerun with the same
// Session resumes that session. All output goes to LogPath; cost is parsed from it.
func Run(ctx context.Context, s Step) (Outcome, error) {
	if a := BoxAgent(s.Sandbox); a != s.Agent {
		return Outcome{}, fmt.Errorf("sandbox %s runs only %s, not %s (see pipeline.yaml)", s.Sandbox, a, s.Agent)
	}
	name, err := ensure(ctx, s.Sandbox)
	if err != nil {
		return Outcome{}, err
	}
	sid := sessionID(name, s.Session)
	if s.History != "" {
		s.Prompt = strings.ReplaceAll(s.Prompt, "{history}", exploreHistory(s.Agent, sessionID(name, s.History)))
	}
	resume := false
	if s.Agent == "claude" {
		code, err := sbx(ctx, nil, "exec", name, "sh", "-c", "ls ~/.claude/projects/*/"+sid+".jsonl")
		if err != nil {
			return Outcome{}, err
		}
		resume = code == 0
	}
	args, err := agentArgs(s, sid, resume)
	if err != nil {
		return Outcome{}, err
	}
	if s.Timeout > 0 {
		// The in-sandbox timeout stops the agent itself; the host deadline only catches a hung sbx.
		args = append([]string{"timeout", "-k", "30", strconv.Itoa(int(s.Timeout.Seconds()))}, args...)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout+2*time.Minute)
		defer cancel()
	}
	log, err := openLog(s.LogPath)
	if err != nil {
		return Outcome{}, err
	}
	defer log.Close()
	start, _ := log.Seek(0, 2)
	a := []string{"exec"}
	if s.WorkDir != "" {
		a = append(a, "-w", s.WorkDir)
	}
	code, err := sbx(ctx, log, append(append(a, name), args...)...)
	if ctx.Err() != nil {
		// Killing the sbx client does not end the agent in the sandbox: end it by its session id.
		// "[x]rest" matches the id but not this sh's own command line.
		sbx(context.Background(), nil, "exec", name, "sh", "-c", "pkill -f -- '["+sid[:1]+"]"+sid[1:]+"' || true")
	}
	o := Outcome{ExitCode: code, Usage: Usage{Offset: start}}
	// read the log also after an error: a run that was cut off cost money too
	if b, rerr := os.ReadFile(s.LogPath); rerr == nil && int64(len(b)) >= start {
		o.CostUSD, o.Credits = parseCost(s.Agent, b[start:])
		if o.Credits > 0 {
			o.Credits = OwnCredits(o.Credits, creditsBefore(s.LogPath, start, sid))
		}
		if runs := Runs(b[start:]); len(runs) > 0 {
			o.Usage = runs[len(runs)-1]
			o.Usage.Offset = start
		}
	}
	return o, err
}
