// Package sandbox runs agent CLIs and commands inside sbx sandboxes. Contract: CONTRACTS.md section 8.
package sandbox

import "time"

// Step is one agent session inside a sandbox.
type Step struct {
	Sandbox       string // thinker | builder | checker
	Agent         string // claude | copilot
	Model         string
	Prompt        string
	WorkDir       string // inside the sandbox
	Session       string // stable id: <change>/<step>/<repo>/r<round>
	BudgetUSD     float64
	BudgetCredits float64
	Fork          bool   // claude resume only: --fork-session, so the turn runs in a copy and needs no explore lock
	History       string // session key whose transcript the agent may read: {history} in Prompt becomes its path in the sandbox
	Timeout       time.Duration
	LogPath       string // host path
}

// Outcome is what an agent session reports back.
type Outcome struct {
	ExitCode int
	CostUSD  float64 // parsed from the agent's JSON output; 0 if unknown
	Credits  float64 // of this run only
	Usage    Usage   // model, tokens and place in the log, for the statistics
}
