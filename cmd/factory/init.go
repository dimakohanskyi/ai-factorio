package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"dwizard-factory/internal/config"
	"dwizard-factory/internal/sandbox"
)

type initOpts struct{ Name, Repo, Agent, Prefix string }

var (
	storeName  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	githubURL  = regexp.MustCompile(`^(?:git@github\.com:|(?:https|ssh)://(?:[^@/]+@)?github\.com/)([\w.-]+/[\w.-]+?)(?:\.git)?/?$`)
	notAllowed = regexp.MustCompile(`[^A-Z0-9]+`)
)

// initStore makes stores/<name> for one repo. It asks for the agent and the prefix when no flag gives them.
func initStore(in io.Reader, out io.Writer, o initOpts) error {
	if !storeName.MatchString(o.Name) {
		return fmt.Errorf("init: store name %q: use lowercase letters, digits and single dashes", o.Name)
	}
	stores, err := config.LoadStores()
	if err != nil {
		return err
	}
	dir := filepath.Join(config.StoresDir(), o.Name)
	if exists(dir) {
		return fmt.Errorf("init: %s already exists", dir)
	}
	for _, s := range stores { // the folder name is part of the sandbox names
		if s.Name == o.Name || sandbox.PrefixFor(s.Path, "") == sandbox.PrefixFor(dir, "") {
			return fmt.Errorf("init: %q clashes with the store %s (%s): choose another name", o.Name, s.Name, s.Path)
		}
	}
	path, github, base, err := readRepo(o.Repo)
	if err != nil {
		return err
	}

	lines := bufio.NewReader(in)
	ask := func(question string) string {
		fmt.Fprint(out, question)
		l, _ := lines.ReadString('\n')
		return strings.TrimSpace(l)
	}
	agent := o.Agent
	if agent == "" {
		agent = ask("Which agent, claude or copilot? ")
	}
	limit := map[string]string{"claude": "budget_usd: 5", "copilot": "budget_credits: 50"}[agent]
	if limit == "" {
		return fmt.Errorf("init: agent %q, want claude or copilot (--agent)", agent)
	}
	used := func(p string) bool {
		return slices.ContainsFunc(stores, func(s config.Store) bool { return config.Prefix(s.Path) == p })
	}
	prefix := o.Prefix
	if prefix == "" {
		s := suggestPrefix(o.Name)
		prefix = cmp.Or(ask(fmt.Sprintf("Ticket prefix, for tickets such as %s-1 [%s]: ", s, s)), s)
	}
	prefix = strings.ToUpper(prefix)
	if !config.PrefixName.MatchString(prefix) {
		return fmt.Errorf("init: prefix %q, want capital letters and digits, such as APP", prefix)
	}
	if used(prefix) {
		return fmt.Errorf("init: another store has the prefix %s: give --prefix", prefix)
	}

	role, err := os.ReadFile(filepath.Join(config.Root, "skillsets", "spec-driven", "explorer-role.md"))
	if err != nil {
		return err
	}
	repo := github[strings.Index(github, "/")+1:]
	yaml := fmt.Sprintf(`# Made by factory init. All settings: factory.example.yaml.
version: 1
skillset: spec-driven
prefix: %s
agents:
  %s: { %s }
sandboxes:
  thinker: { agent: %s }
  builder: { agent: %s }
  checker: { agent: %s }
budget:
  step_minutes: 60
  change_usd: 30
  change_credits: 300
repos:
  %q:
    path: %q
    github: %q
    base: %q
`, prefix, agent, limit, agent, agent, agent, repo, path, github, base)

	for _, d := range []string{"tickets", "changes"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), role, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(yaml), 0o644); err != nil {
		return err
	}

	secret := ""
	if agent == "claude" {
		secret = "\n     sbx secret set anthropic"
	}
	fmt.Fprintf(out, `
Store %s is ready: %s
Repo %s (%s, base %s)

Next:
  1. Sign in, once per machine:
     gh auth login
     sbx login
     sbx policy init balanced
     gh auth token | sbx secret set github%s
  2. Write a ticket in %s:
     Id: %s-1
     Title: ...
     Repos: %s
  3. ./bin/factory web
`, o.Name, dir, repo, github, base, secret, filepath.Join(dir, "tickets", prefix+"-1.md"), prefix, repo)
	return nil
}

// readRepo takes the folder, the GitHub name and the base branch from a checkout.
func readRepo(folder string) (path, github, base string, err error) {
	git := func(args ...string) (string, error) {
		b, err := exec.Command("git", append([]string{"-C", folder}, args...)...).Output()
		return strings.TrimSpace(string(b)), err
	}
	if path, err = git("rev-parse", "--show-toplevel"); err != nil {
		return "", "", "", fmt.Errorf("init: %s is not a git checkout", folder)
	}
	url, err := git("remote", "get-url", "origin")
	m := githubURL.FindStringSubmatch(url)
	if err != nil || m == nil {
		return "", "", "", fmt.Errorf("init: %s has no GitHub remote named origin", path)
	}
	head, err := git("symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", "", "", fmt.Errorf("init: the default branch of origin is not known; run: git -C %s remote set-head origin -a", path)
	}
	return path, m[1], strings.TrimPrefix(head, "origin/"), nil
}

// suggestPrefix is the last word of the store name: my-app gives APP.
func suggestPrefix(name string) string {
	words := strings.Split(name, "-")
	p := notAllowed.ReplaceAllString(strings.ToUpper(words[len(words)-1]), "")
	p = strings.TrimLeft(p, "0123456789")
	if p == "" {
		return "T"
	}
	return p[:min(len(p), 6)]
}
