package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	for want, body := range map[string]string{
		"not an earlier step": `- { id: a, per: repo, kind: cmd, run: x, sandbox: builder, on_fail: { back_to: b, max_rounds: 1 } }
  - { id: b, per: repo, kind: cmd, run: x, sandbox: builder }`,
		"duplicate id": `- parallel:
      - { id: a, per: repo, kind: cmd, run: x, sandbox: builder }
      - { id: a, per: repo, kind: cmd, run: x, sandbox: builder }`,
		"needs run":    `- { id: a, per: repo, kind: cmd, sandbox: builder }`,
		"unknown kind": `- { id: a, per: repo, kind: robot, sandbox: builder }`,
		"want human":   `- { id: a, per: repo, kind: cmd, run: x, sandbox: builder, ask: robot }`,
		"tpyo":         `- { id: a, per: repo, kind: cmd, run: x, sandbox: builder, tpyo: 1 }`,
	} {
		p := filepath.Join(t.TempDir(), "p.yaml")
		if err := os.WriteFile(p, []byte("version: 1\nsteps:\n  "+body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadPipeline(p)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestActionDefaults(t *testing.T) {
	s := Step{OnFail: &Action{Do: "back_to", BackTo: "apply", MaxRounds: 3}}
	if s.Action("pass").Do != "next" || s.Action("changes").BackTo != "apply" || s.Action("unclear").Do != "escalate" {
		t.Error("wrong defaults")
	}
}

func TestPipelineSizes(t *testing.T) {
	p, err := LoadPipeline("../../pipeline.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ids := func(z string) string {
		var out []string
		for _, u := range p.For(z).Units {
			var g []string
			for _, s := range u {
				g = append(g, s.ID)
			}
			out = append(out, strings.Join(g, "+"))
		}
		return strings.Join(out, " ")
	}
	for size, want := range map[string]string{
		"quick":  "intake preflight apply ci gh-checks qa evidence merge",
		"":       "intake preflight propose apply ci gh-checks qa evidence merge",
		"large":  "intake preflight propose plan-review apply ci gh-checks qa evidence merge",
		"review": "pr-intake ci qa verdict",
		"stage":  "stage-qa",
	} {
		if got := ids(size); got != want {
			t.Errorf("size %q: %s, want %s", size, got, want)
		}
	}
	bad := filepath.Join(t.TempDir(), "p.yaml")
	os.WriteFile(bad, []byte("version: 1\nsteps:\n  - { id: a, sizes: [huge], per: repo, kind: cmd, run: x, sandbox: builder }\n"), 0o644)
	if _, err := LoadPipeline(bad); err == nil || !strings.Contains(err.Error(), "huge") {
		t.Errorf("bad size: %v", err)
	}
}

func TestModes(t *testing.T) {
	t.Setenv("AI_FACTORIO_MODE", "")
	dir := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte("version: 1\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`budget: { step_minutes: 60, change_usd: 1 }
mode: a
modes:
  a: { agents: { claude: { model: m1 } }, models: { apply: m2 }, budget: { change_usd: 30 } }
  b: { sandboxes: { thinker: { agent: copilot } } }
`)
	f, err := LoadFactoryMode(dir, "")
	if err != nil || f.ModeName != "a" || f.Agents["claude"].Model != "m1" || f.Models["apply"] != "m2" ||
		f.Budget.ChangeUSD != 30 || f.Budget.StepMinutes != 60 {
		t.Fatalf("mode a: %+v %v", f, err)
	}
	if f, err = LoadFactoryMode(dir, "b"); err != nil || f.Sandboxes["thinker"].Agent != "copilot" || f.Budget.ChangeUSD != 1 {
		t.Fatalf("mode b: %+v %v", f, err)
	}
	t.Setenv("AI_FACTORIO_MODE", "b")
	if f, _ = LoadFactoryMode(dir, ""); f.ModeName != "b" {
		t.Errorf("$AI_FACTORIO_MODE: got %q", f.ModeName)
	}
	if _, err = LoadFactoryMode(dir, "zzz"); err == nil || !strings.Contains(err.Error(), "a, b") {
		t.Errorf("unknown mode: got %v", err)
	}
	write("agents: {}\n")
	if _, err = LoadFactoryMode(dir, "a"); err == nil {
		t.Error("mode on a store without modes: want error")
	}
	if f, err = LoadFactoryMode(dir, ""); err != nil || f.ModeName != "" {
		t.Errorf("no modes, $AI_FACTORIO_MODE set: got %+v %v", f, err)
	}
}

func TestStepAgentFromSandbox(t *testing.T) {
	p := filepath.Join(t.TempDir(), "p.yaml")
	body := "version: 1\nsteps:\n  - { id: a, per: change, kind: agent, skill: s, sandbox: thinker }\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	pl, err := LoadPipeline(p)
	if err != nil || pl.Units[0][0].Agent != "copilot" {
		t.Fatalf("got %+v %v", pl, err)
	}
}

func TestModeNameInSandboxName(t *testing.T) {
	dir := t.TempDir()
	body := "version: 1\nmodes:\n  Bad_Name: {}\n"
	if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFactoryMode(dir, "Bad_Name"); err == nil || !strings.Contains(err.Error(), "mode name") {
		t.Errorf("got %v", err)
	}
}

func TestCheckMCP(t *testing.T) {
	ok := Factory{Jira: &Jira{}, MCP: map[string][]string{"atlassian-acme": {"thinker"}}}
	if err := ok.checkMCP(); err != nil {
		t.Error(err)
	}
	for _, bad := range []Factory{
		{MCP: map[string][]string{"a,b": {"thinker"}}},
		{MCP: map[string][]string{"linear": {"lab"}}},
		{Jira: &Jira{}},
		{Jira: &Jira{}, MCP: map[string][]string{"atlassian": {"builder"}}},
	} {
		if bad.checkMCP() == nil {
			t.Errorf("mcp %v: want error", bad.MCP)
		}
	}
}

func TestCheckNetworkAndSetup(t *testing.T) {
	load := func(body string) error {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte("version: 1\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadFactory(dir)
		return err
	}
	net := func(box, host string) string { return fmt.Sprintf("network: {%s: [%q]}\n", box, host) }
	for _, h := range []string{"example.com", "api.example.com:443", "Stage.Example.COM:1", "a-b.example.io:65535",
		"proxy.golang.org", "githubusercontent.example.com", "notgithub.com"} {
		if err := load(net("builder", h)); err != nil {
			t.Errorf("%q: %v", h, err)
		}
	}
	for _, h := range []string{"", "localhost", "all", "github.com", "GitHub.com:443", "api.github.com", "uploads.GITHUB.com",
		"github.com.", "*.example.com", "**", "*", "https://example.com", "example.com/x", "example.com POST /**",
		"a.com,github.com", "a.com\n", "--all.com", "-x.example.com", "x-.example.com", "a..com", "1.2.3.4",
		"10.0.0.1:443", "127.0.0.0x1", "[::1]:443", "::1", "example.com:0", "example.com:65536", "example.com:",
		"example.com:443:1", "api.g\u0131thub.com", "\u212a.com"} {
		if err := load(net("builder", h)); err == nil {
			t.Errorf("network %q: want error", h)
		}
	}
	for body, ok := range map[string]bool{
		net("thinker", "a.com"): true, net("checker", "a.com"): true, net("lab", "a.com"): false, net("all", "a.com"): false,
		"setup: {builder: make, checker: make}\n": true, "setup: {thinker: make}\n": false, "setup: {lab: make}\n": false,
	} {
		if err := load(body); (err == nil) != ok {
			t.Errorf("%q: %v, want ok=%v", body, err, ok)
		}
	}
}

func TestQASlots(t *testing.T) {
	for body, want := range map[string]int{"": 2, "qa_slots: 1\n": 1, "qa_slots: 0\n": 0} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte("version: 1\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := LoadFactory(dir)
		if want == 0 {
			if err == nil || !strings.Contains(err.Error(), "qa_slots 0") {
				t.Errorf("%q: want an error, got %v", body, err)
			}
			continue
		}
		if err != nil || f.QASlots != want {
			t.Errorf("%q: %v, want %d", body, err, want)
		}
	}
}

func TestStageConfig(t *testing.T) {
	const repos = "repos:\n  svc: { path: svc, stage: [api] }\n  infra: { path: infra }\n"
	for body, want := range map[string]string{
		"stage: { repo: infra, file: pins.hcl, release: '^Release (.+) (\\S+) to stage' }\n": "",
		"": "repo svc has stage:",
		"stage: { repo: nope, file: pins.hcl, release: '(a) (b)' }\n": "not in repos",
		"stage: { repo: infra, release: '(a) (b)' }\n":                "file is missing",
		"stage: { repo: infra, file: p, release: 'Release (.+)' }\n":  "want two groups",
		"stage: { repo: infra, file: p, release: '(' }\n":             "release:",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte("version: 1\n"+body+repos), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadFactory(dir)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}
