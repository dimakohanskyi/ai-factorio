package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"dwizard-factory/internal/config"
	cj "dwizard-factory/internal/ctx"
	"dwizard-factory/internal/sandbox"
	"dwizard-factory/internal/stats"
)

const maxConsults = 3 // per change

// consult asks the explorer that owns the ticket about the real questions of a stuck unit.
// It returns the explorer's answer, or the question it passes on to the human (ask). ok is false when
// nobody was asked or the explorer gave no usable reply: the caller then waits for the human as before.
func (r *Runner) consult(ctx context.Context, unit []config.Step, outs []outcome) (answer, ask string, ok bool) {
	var qs, names []string
	for _, o := range outs {
		if o.err != nil || o.res == nil || o.res.Feedback == "" || strings.Contains(o.res.Summary, "credit cap") ||
			(o.res.Verdict != "unclear" && o.res.Verdict != "needs-human") {
			continue
		}
		n := cj.Name(o.step.ID, o.repo)
		names = append(names, n)
		qs = append(qs, fmt.Sprintf("- %s (%s): %s\n  %s", n, o.res.Verdict, o.res.Summary, strings.ReplaceAll(o.res.Feedback, "\n", "\n  ")))
	}
	if len(qs) == 0 {
		return "", "", false
	}
	slices.Sort(names)
	if key := strings.Join(names, ","); key == r.consulted {
		return "", "", false // asked about the same steps already in this visit
	} else {
		r.consulted = key
	}
	store := r.F.Dir
	n, found := sandbox.ExploreFor(store, r.st.Ticket)
	if !found {
		return "", "", false
	}
	agent := r.F.Sandboxes["thinker"].Agent
	if agent == "" {
		agent = sandbox.BoxAgent("thinker")
	}
	// The human, or the consult of another change of this conversation, may be using it. claude forks it. copilot
	// cannot fork, so the consult gets its own session and reads the history (read only): it never writes into the open one.
	// Otherwise hold the lock while the explorer answers, so nobody else resumes the same session (D48).
	fork, session, history := false, sandbox.ExploreSessionKey(n), ""
	change := r.st.Change
	if release, err := sandbox.Acquire(store, n); err == nil {
		defer release()
	} else if agent == "claude" {
		fork = true
	} else {
		session, history = sandbox.ConsultSessionKey(n, change), sandbox.ExploreSessionKey(n)
	}
	k := fmt.Sprintf("%d", r.st.Consults+1)
	replyHost := filepath.Join(r.dir, "consult", k+".json")
	if err := os.MkdirAll(filepath.Dir(replyHost), 0o755); err != nil {
		return "", "", false
	}
	_ = os.Remove(replyHost)
	project, err := r.instructions()
	if err != nil {
		return "", "", false
	}
	prompt := fmt.Sprintf("You own ticket %s. Change %s is stuck and the pipeline asks you before it asks the human.\n%s"+
		"Questions:\n%s\n\n"+
		"Read /store/changes/%s/ticket.md and /store/changes/%s/answers.md (what is already decided). "+
		"Check the code in /repos/<name> for the repos %s. Never guess: answer only what the ticket, the earlier decisions, the repo code and the project rules support. "+
		"Keep the feature in line with the repo architecture.\n"+historyNote(history)+
		"Write /store/changes/%s/consult/%s.json as {\"answer\": \"...\"} when you can decide, or {\"ask_human\": \"...\"} with one clear question when you cannot. When you can decide some questions but not all, send both keys: \"answer\" holds the decided points (with evidence), \"ask_human\" holds only the open ones.\n",
		r.st.Ticket, change, project, strings.Join(qs, "\n"), change, change, strings.Join(r.st.Repos, ", "), change, k)
	logPath := filepath.Join(r.dir, "logs", "consult-"+k+".log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return "", "", false
	}
	sctx, cancel := context.WithTimeout(ctx, r.stepTimeout())
	defer cancel()
	began := time.Now()
	out, err := r.H.Run(sctx, sandbox.Step{
		Sandbox: "thinker", Agent: agent, Prompt: prompt, WorkDir: "/store", Fork: fork,
		Session: session, History: history, BudgetUSD: r.F.Agents[agent].BudgetUSD,
		BudgetCredits: r.F.Agents[agent].BudgetCredits, Timeout: r.stepTimeout(), LogPath: logPath,
	})
	r.mu.Lock()
	r.st.CostUSD += out.CostUSD
	r.st.Credits += out.Credits
	r.mu.Unlock()
	r.record(stats.Row{Step: "consult", Round: r.st.Consults + 1, Agent: agent, Model: r.F.Agents[agent].Model, Exit: out.ExitCode, Log: logPath}, out, began)
	if err != nil {
		return "", "", false
	}
	b, err := os.ReadFile(replyHost)
	if err != nil {
		return "", "", false
	}
	var reply struct {
		Answer   string `json:"answer"`
		AskHuman string `json:"ask_human"`
	}
	if json.Unmarshal(b, &reply) != nil {
		return "", "", false
	}
	if strings.TrimSpace(reply.Answer) != "" || strings.TrimSpace(reply.AskHuman) != "" {
		return strings.TrimSpace(reply.Answer), strings.TrimSpace(reply.AskHuman), true
	}
	return "", "", false
}

// historyNote tells a consult that is not the explorer itself where the explorer's conversation is.
func historyNote(history string) string {
	if history == "" {
		return ""
	}
	return "You are the explorer's delegate. The explorer's own conversation with the owner is the file {history} (read only, never write to it). " +
		"Read it first: the owner's decisions are there. Decide only what that conversation supports.\n"
}

func (r *Runner) stepTimeout() time.Duration {
	if m := r.F.Budget.StepMinutes; m > 0 {
		return time.Duration(m) * time.Minute
	}
	return time.Hour
}
