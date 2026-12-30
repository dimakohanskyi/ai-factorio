// Package config loads factory.yaml (store) and pipeline.yaml (factory). Contract: CONTRACTS.md sections 2 and 3.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ai-factorio/internal/sandbox"

	"gopkg.in/yaml.v3"
)

type Factory struct {
	Version   int                 `yaml:"version"`
	Skillsets string              `yaml:"skillsets"` // empty: the skillsets/ folder of the factory
	Prefix    string              `yaml:"prefix"`    // ticket Ids are <prefix>-<n>; empty means T
	Skillset  string              `yaml:"skillset"`
	Agents    map[string]Agent    `yaml:"agents"`
	Sandboxes map[string]Sandbox  `yaml:"sandboxes"` // optional per sandbox (thinker, builder, checker): agent, cpus, memory
	Models    map[string]string   `yaml:"models"`    // optional: step id -> model; wins over the step's model: and the agent's model:
	Mode      string              `yaml:"mode"`      // the active mode when modes: is set. --mode and $AI_FACTORIO_MODE win
	Modes     map[string]Mode     `yaml:"modes"`     // named sets of sandboxes, agents, models and budget; the active one replaces the top-level ones
	ModeName  string              `yaml:"-"`         // the active mode, "" when the store has no modes
	Budget    Budget              `yaml:"budget"`
	Repos     map[string]Repo     `yaml:"repos"`
	Jira      *Jira               `yaml:"jira"`     // optional: the explorer creates a Jira task for each ticket (D39)
	MCP       map[string][]string `yaml:"mcp"`      // optional: server name in `sbx mcp ls` -> sandboxes that get it (D52)
	Network   map[string][]string `yaml:"network"`  // optional: sandbox -> hosts it may reach, host or host:port (D59)
	Setup     map[string]string   `yaml:"setup"`    // optional: builder, checker -> root shell commands that install the project's tools (D59)
	Telegram  *Telegram           `yaml:"telegram"` // optional: notifications go to a Telegram bot
	Theme     string              `yaml:"theme"`    // TUI colors: auto (from the terminal background, the default) | dark | light
	QASlots   int                 `yaml:"qa_slots"` // how many `queue: true` steps run at once on this Mac, all stores together (D56)
	Stage     *Stage              `yaml:"stage"`    // optional: where the versions that stage runs are written (D68)
	Dir       string              `yaml:"-"`        // store dir, absolute
}

// Telegram is the bot that gets every notification. The token is in the yaml (token:) or in the env var named by
// token_env. token: wins. Do not commit a factory.yaml that holds a token.
type Telegram struct {
	Token    string `yaml:"token"`     // the bot token itself
	TokenEnv string `yaml:"token_env"` // name of the env var that holds the bot token
	ChatID   int64  `yaml:"chat_id"`
}

// Jira is the tracker of a store. Only the explorer reads it. The thinker needs an atlassian server in mcp:.
type Jira struct {
	Site    string `yaml:"site"`    // e.g. team.atlassian.net
	Project string `yaml:"project"` // key of the project, e.g. ABC
	Type    string `yaml:"type"`    // issue type, e.g. Task
}

// Mode is one named set of agent settings. A field left out keeps the top-level value; budget is merged field by field.
type Mode struct {
	Sandboxes map[string]Sandbox `yaml:"sandboxes"`
	Agents    map[string]Agent   `yaml:"agents"`
	Models    map[string]string  `yaml:"models"`
	Budget    Budget             `yaml:"budget"`
}

// Sandbox overrides the built-in sandbox table. An empty field keeps the default. Read when the sandbox is created.
type Sandbox struct {
	Agent  string `yaml:"agent"`  // claude | copilot
	CPUs   string `yaml:"cpus"`   // e.g. 4
	Memory string `yaml:"memory"` // e.g. 6g
}

type Agent struct {
	BudgetUSD     float64 `yaml:"budget_usd"`
	BudgetCredits float64 `yaml:"budget_credits"`
	Model         string  `yaml:"model"` // default --model; a step's model: wins
}

type Budget struct {
	StepMinutes   int     `yaml:"step_minutes"`
	ChangeUSD     float64 `yaml:"change_usd"`
	ChangeCredits float64 `yaml:"change_credits"`
}

type Repo struct {
	Path    string              `yaml:"path"`
	GitHub  string              `yaml:"github"`
	Base    string              `yaml:"base"`
	Checks  map[string]string   `yaml:"checks"`
	Context string              `yaml:"context"`
	Rules   map[string][]string `yaml:"rules"`
	Stage   []string            `yaml:"stage"` // services on stage that are built from this repo; empty: it does not deploy there
}

type Step struct {
	ID       string            `yaml:"id"`
	Stage    string            `yaml:"stage"`
	Per      string            `yaml:"per"`
	Kind     string            `yaml:"kind"`
	Skill    string            `yaml:"skill"`
	Skillset string            `yaml:"skillset"`
	Agent    string            `yaml:"agent"`
	Model    string            `yaml:"model"`
	Sandbox  string            `yaml:"sandbox"`
	Gate     string            `yaml:"gate"`
	Run      string            `yaml:"run"`
	Done     Done              `yaml:"done"`
	Verdict  map[string]Action `yaml:"verdict"`
	OnFail   *Action           `yaml:"on_fail"`
	Sizes    []string          `yaml:"sizes"` // sizes that run this step; empty = every size (D38)
	Once     bool              `yaml:"once"`  // after a pass, later arrivals reuse that pass and do not run again
	Ask      string            `yaml:"ask"`   // who gets its questions: "" = explorer first, human, human-on-rework (D55)
	Queue    bool              `yaml:"queue"` // waits for one of the qa_slots of this Mac before it starts (D56)
}

type Done struct {
	Result bool `yaml:"result"`
	PROpen bool `yaml:"pr_open"`
	Cmd    bool `yaml:"cmd"`
}

// Action is next | halt | escalate, or back_to with max_rounds.
type Action struct {
	Do        string // next | halt | escalate | back_to
	BackTo    string `yaml:"back_to"`
	MaxRounds int    `yaml:"max_rounds"`
}

func (a *Action) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		a.Do = n.Value
		return nil
	}
	var m struct {
		BackTo    string `yaml:"back_to"`
		MaxRounds int    `yaml:"max_rounds"`
	}
	if err := n.Decode(&m); err != nil {
		return err
	}
	*a = Action{Do: "back_to", BackTo: m.BackTo, MaxRounds: m.MaxRounds}
	return nil
}

// Action returns what verdict v does for this step (CONTRACTS section 3).
func (s Step) Action(v string) Action {
	if a, ok := s.Verdict[v]; ok {
		return a
	}
	if v == "changes" && s.OnFail != nil {
		return *s.OnFail
	}
	// ponytail: pass is next unless listed, so steps with only on_fail (cmd steps) do not escalate on pass.
	if v == "pass" {
		return Action{Do: "next"}
	}
	return Action{Do: "escalate"}
}

// Pipeline is a list of units; a unit is one step or a parallel group.
type Pipeline struct {
	Version int
	Units   [][]Step
}

type entry struct {
	Step     `yaml:",inline"`
	Parallel []Step `yaml:"parallel"`
}

func LoadFactory(storeDir string) (*Factory, error) { return LoadFactoryMode(storeDir, "") }

// LoadFactoryMode loads factory.yaml and applies a mode: mode (from --mode), else $AI_FACTORIO_MODE, else mode: in the file.
// A store without modes: ignores $AI_FACTORIO_MODE and refuses mode.
func LoadFactoryMode(storeDir, mode string) (*Factory, error) {
	dir, err := filepath.Abs(storeDir)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "factory.yaml"))
	if err != nil {
		return nil, err
	}
	f := Factory{QASlots: 2}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("factory.yaml: version %d, want 1", f.Version)
	}
	if f.Theme != "" && f.Theme != "auto" && f.Theme != "dark" && f.Theme != "light" {
		return nil, fmt.Errorf("factory.yaml: theme %q, want auto, dark or light", f.Theme)
	}
	if f.QASlots < 1 {
		return nil, fmt.Errorf("factory.yaml: qa_slots %d, want 1 or more", f.QASlots)
	}
	if f.Prefix != "" && !PrefixName.MatchString(f.Prefix) {
		return nil, fmt.Errorf("factory.yaml: prefix %q, want capital letters and digits, such as APP", f.Prefix)
	}
	if err := f.checkMCP(); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	if err := f.checkNetwork(); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	if err := f.checkSetup(); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	if err := f.checkStage(); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	if err := f.useMode(mode); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	f.Dir = dir
	if f.Skillsets == "" {
		f.Skillsets = filepath.Join(Root, "skillsets")
	} else if !filepath.IsAbs(f.Skillsets) {
		f.Skillsets = filepath.Join(dir, f.Skillsets)
	}
	return &f, nil
}

// Stage says how to find the version that stage runs: one file in one repo has a `<service> = "<image>"` line for
// each service, and the title of each deploy commit names the services and the release tag.
type Stage struct {
	Repo    string `yaml:"repo"`    // a repo of this file
	File    string `yaml:"file"`    // path in that repo
	Release string `yaml:"release"` // regular expression for the title: group 1 is the services, group 2 the tag
}

func (f *Factory) checkStage() error {
	if f.Stage == nil {
		for name, r := range f.Repos {
			if len(r.Stage) > 0 {
				return fmt.Errorf("repo %s has stage:, but the store has no stage: {repo, file, release}", name)
			}
		}
		return nil
	}
	s := f.Stage
	if _, ok := f.Repos[s.Repo]; !ok {
		return fmt.Errorf("stage: repo %q is not in repos:", s.Repo)
	}
	if s.File == "" {
		return errors.New("stage: file is missing")
	}
	re, err := regexp.Compile(s.Release)
	if err != nil {
		return fmt.Errorf("stage: release: %w", err)
	}
	if re.NumSubexp() != 2 {
		return fmt.Errorf("stage: release: %q, want two groups: the services and the tag", s.Release)
	}
	return nil
}

// RepoPath is the local checkout of a repo.
func (f *Factory) RepoPath(name string) string {
	p := f.Repos[name].Path
	if !filepath.IsAbs(p) {
		p = filepath.Join(f.Dir, p)
	}
	return p
}

// PrefixName is a valid prefix: of factory.yaml.
var PrefixName = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,9}$`)

var mcpName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// checkMCP rejects a name that would break --static-mcp and a sandbox that does not exist.
func (f *Factory) checkMCP() error {
	jira := false
	for name, boxes := range f.MCP {
		if !mcpName.MatchString(name) {
			return fmt.Errorf("mcp: bad server name %q", name)
		}
		for _, b := range boxes {
			if b != "thinker" && b != "builder" && b != "checker" {
				return fmt.Errorf("mcp %s: sandbox %q, want thinker, builder or checker", name, b)
			}
			jira = jira || b == "thinker" && strings.HasPrefix(name, "atlassian")
		}
	}
	if f.Jira != nil && !jira {
		return errors.New("jira: needs `mcp: {atlassian: [thinker]}` (the name must start with atlassian)")
	}
	return nil
}

// netHost is a host name with a dot and an optional port. It has no scheme, path, space, comma or wildcard. The last
// label starts with a letter, so an IP address does not match. No (?i): it also matches some non-ASCII letters.
var netHost = regexp.MustCompile(`^((?:[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?\.)+[a-zA-Z](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)(?::([0-9]{1,5}))?$`)

// checkNetwork lets a store only add hosts. A GitHub host could reopen a built-in deny rule (D59).
func (f *Factory) checkNetwork() error {
	for box, hosts := range f.Network {
		if !sandboxes[box] {
			return fmt.Errorf("network: sandbox %q, want thinker, builder or checker", box)
		}
		for _, h := range hosts {
			m := netHost.FindStringSubmatch(h)
			if m == nil {
				return fmt.Errorf("network %s: %q, want host or host:port", box, h)
			}
			if p, _ := strconv.Atoi(m[2]); m[2] != "" && (p < 1 || p > 65535) {
				return fmt.Errorf("network %s: %q, want a port from 1 to 65535", box, h)
			}
			if name := strings.ToLower(m[1]); name == "github.com" || strings.HasSuffix(name, ".github.com") {
				return fmt.Errorf("network %s: %q, GitHub hosts are not allowed", box, h)
			}
		}
	}
	return nil
}

// checkSetup accepts only the sandboxes that build and test the project.
func (f *Factory) checkSetup() error {
	for box := range f.Setup {
		if box != "builder" && box != "checker" {
			return fmt.Errorf("setup: sandbox %q, want builder or checker", box)
		}
	}
	return nil
}

var modeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (f *Factory) useMode(name string) error {
	if len(f.Modes) == 0 {
		if name != "" {
			return fmt.Errorf("mode %q: this store has no modes:", name)
		}
		return nil
	}
	if name == "" {
		name = Getenv("MODE")
	}
	if name == "" {
		name = f.Mode
	}
	for n := range f.Modes {
		if !modeName.MatchString(n) { // it is part of the sandbox names
			return fmt.Errorf("mode name %q: use lowercase letters, digits and single dashes", n)
		}
	}
	m, ok := f.Modes[name]
	if !ok {
		names := make([]string, 0, len(f.Modes))
		for n := range f.Modes {
			names = append(names, n)
		}
		slices.Sort(names)
		return fmt.Errorf("mode %q: not in modes: (%s); set mode: or pass --mode", name, strings.Join(names, ", "))
	}
	f.ModeName = name
	if m.Sandboxes != nil {
		f.Sandboxes = m.Sandboxes
	}
	if m.Agents != nil {
		f.Agents = m.Agents
	}
	if m.Models != nil {
		f.Models = m.Models
	}
	b := &f.Budget
	if m.Budget.StepMinutes != 0 {
		b.StepMinutes = m.Budget.StepMinutes
	}
	if m.Budget.ChangeUSD != 0 {
		b.ChangeUSD = m.Budget.ChangeUSD
	}
	if m.Budget.ChangeCredits != 0 {
		b.ChangeCredits = m.Budget.ChangeCredits
	}
	return nil
}

func LoadPipeline(path string) (*Pipeline, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Version int     `yaml:"version"`
		Steps   []entry `yaml:"steps"`
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p := &Pipeline{Version: raw.Version}
	for _, e := range raw.Steps {
		if len(e.Parallel) > 0 {
			p.Units = append(p.Units, e.Parallel)
		} else {
			p.Units = append(p.Units, []Step{e.Step})
		}
	}
	for ui := range p.Units { // an agent step without agent: runs the agent of its sandbox
		for si := range p.Units[ui] {
			if s := &p.Units[ui][si]; s.Kind == "agent" && s.Agent == "" {
				s.Agent = sandbox.BoxAgent(s.Sandbox)
			}
		}
	}
	for _, u := range p.Units {
		for _, s := range u {
			for _, z := range s.Sizes {
				if !validSize(z) {
					return nil, fmt.Errorf("%s: step %s: size %q, want one of %s", path, s.ID, z, strings.Join(Sizes, ", "))
				}
			}
		}
	}
	for _, z := range Sizes {
		if err := p.For(z).validate(); err != nil {
			return nil, fmt.Errorf("%s (size %s): %w", path, z, err)
		}
	}
	return p, nil
}

// Sizes are the flows of a pipeline. The first is the default (D38).
var Sizes = []string{"normal", "quick", "large", Review, StageQA}

// Review is the flow for an existing PR (D46). It is opt-in: it runs only the steps that name it.
const Review = "review"

// StageQA is the flow that checks merged work on stage (D69). Opt-in too. Only `factory stage run` starts it.
const StageQA = "stage"

func validSize(z string) bool {
	for _, x := range Sizes {
		if x == z {
			return true
		}
	}
	return false
}

// For is the pipeline of one size: only the steps that run in it. "" is normal.
// A step without sizes runs in every flow except review and stage.
func (p *Pipeline) For(size string) *Pipeline {
	if size == "" {
		size = Sizes[0]
	}
	out := &Pipeline{Version: p.Version}
	for _, u := range p.Units {
		var keep []Step
		for _, s := range u {
			if (len(s.Sizes) == 0 && size != Review && size != StageQA) || slices.Contains(s.Sizes, size) {
				keep = append(keep, s)
			}
		}
		if len(keep) > 0 {
			out.Units = append(out.Units, keep)
		}
	}
	return out
}

var (
	kinds     = map[string]bool{"agent": true, "cmd": true, "human": true}
	sandboxes = map[string]bool{"thinker": true, "builder": true, "checker": true}
	agents    = map[string]bool{"claude": true, "copilot": true}
	gates     = map[string]bool{"": true, "auto": true, "approve": true, "human": true}
	pers      = map[string]bool{"change": true, "repo": true}
	dos       = map[string]bool{"next": true, "halt": true, "escalate": true}
	asks      = map[string]bool{"": true, "human": true, "human-on-rework": true}
)

func (p *Pipeline) validate() error {
	if p.Version != 1 {
		return fmt.Errorf("version %d, want 1", p.Version)
	}
	seen := map[string]int{} // id -> unit index, set after the unit so back_to cannot target its own group
	ids := map[string]bool{}
	for ui, u := range p.Units {
		for _, s := range u {
			if s.ID == "" {
				return fmt.Errorf("unit %d: step without id", ui)
			}
			if ids[s.ID] {
				return fmt.Errorf("step %s: duplicate id", s.ID)
			}
			ids[s.ID] = true
			if !kinds[s.Kind] {
				return fmt.Errorf("step %s: unknown kind %q", s.ID, s.Kind)
			}
			if !pers[s.Per] {
				return fmt.Errorf("step %s: per must be change or repo, got %q", s.ID, s.Per)
			}
			if !gates[s.Gate] {
				return fmt.Errorf("step %s: unknown gate %q", s.ID, s.Gate)
			}
			if !asks[s.Ask] {
				return fmt.Errorf("step %s: ask %q, want human or human-on-rework", s.ID, s.Ask)
			}
			if s.Kind != "human" && !sandboxes[s.Sandbox] {
				return fmt.Errorf("step %s: unknown sandbox %q", s.ID, s.Sandbox)
			}
			if s.Kind == "agent" && (!agents[s.Agent] || s.Skill == "") {
				return fmt.Errorf("step %s: agent step needs skill and agent claude|copilot", s.ID)
			}
			if s.Kind == "agent" && sandbox.BoxAgent(s.Sandbox) != s.Agent {
				return fmt.Errorf("step %s: sandbox %s runs only %s, not %s", s.ID, s.Sandbox, sandbox.BoxAgent(s.Sandbox), s.Agent)
			}
			if s.Kind == "cmd" && s.Run == "" {
				return fmt.Errorf("step %s: cmd step needs run", s.ID)
			}
			acts := []Action{}
			for _, a := range s.Verdict {
				acts = append(acts, a)
			}
			if s.OnFail != nil {
				acts = append(acts, *s.OnFail)
			}
			for _, a := range acts {
				if a.Do == "back_to" {
					ti, ok := seen[a.BackTo]
					self := a.BackTo == s.ID && len(u) == 1 // unfinished work: the step runs again (D54)
					if !self && (!ok || ti >= ui) {
						return fmt.Errorf("step %s: back_to %q is not an earlier step", s.ID, a.BackTo)
					}
					if a.MaxRounds < 1 {
						return fmt.Errorf("step %s: back_to needs max_rounds >= 1", s.ID)
					}
				} else if !dos[a.Do] {
					return fmt.Errorf("step %s: unknown action %q", s.ID, a.Do)
				}
			}
		}
		for _, s := range u {
			seen[s.ID] = ui
		}
	}
	return nil
}

// Find returns the unit index of step id, or -1.
func (p *Pipeline) Find(id string) int {
	for i, u := range p.Units {
		for _, s := range u {
			if s.ID == id {
				return i
			}
		}
	}
	return -1
}

// Step returns the step with id.
func (p *Pipeline) Step(id string) (Step, bool) {
	if i := p.Find(id); i >= 0 {
		for _, s := range p.Units[i] {
			if s.ID == id {
				return s, true
			}
		}
	}
	return Step{}, false
}
