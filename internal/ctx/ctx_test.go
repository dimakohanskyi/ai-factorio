package ctx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ai-factorio/internal/config"
)

func TestBuildContext(t *testing.T) {
	f := &config.Factory{Dir: t.TempDir(), Repos: map[string]config.Repo{
		"a": {Context: "about a", Rules: map[string][]string{"proposal": {"ra"}}},
		"b": {Context: "about b", Rules: map[string][]string{"proposal": {"rb"}}},
	}}
	// per-repo step: only that repo
	c := Build(f, "c", []string{"a", "b"}, config.Step{ID: "apply"}, "a", 1, 0, "")
	if c.Context != "about a" {
		t.Fatalf("per-repo: got %q", c.Context)
	}
	// per-change step: every repo of the change, repos outside the change left out
	c = Build(f, "c", []string{"a", "b"}, config.Step{ID: "intake"}, "", 1, 0, "")
	if !strings.Contains(c.Context, "## a\nabout a") || !strings.Contains(c.Context, "## b\nabout b") {
		t.Fatalf("per-change: got %q", c.Context)
	}
	if got := c.Rules["proposal"]; len(got) != 2 {
		t.Fatalf("per-change rules: got %v", got)
	}
	c = Build(f, "c", []string{"a"}, config.Step{ID: "intake"}, "", 1, 0, "")
	if strings.Contains(c.Context, "about b") {
		t.Fatalf("repo b is not in the change: got %q", c.Context)
	}
}

// The wrapped check runs setup and commits the image only when the image is missing, and the
// check text survives quoting. A fake docker on PATH records its calls.
func TestInImage(t *testing.T) {
	dir := t.TempDir()
	fake := `#!/bin/sh
echo "$*" >> "$LOG"
case "$1 $2" in
"image inspect") [ -f "$DIR/img" ] ;;
"commit -c") touch "$DIR/img" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("LOG", log)
	t.Setenv("DIR", dir)

	got := InImage(map[string]string{"image": "python:3.12-slim", "setup": "pip install poetry",
		"cache": "/root/.cache", "test": `poetry run pytest -k 'a and b'`}, ".github")
	if len(got) != 1 {
		t.Fatalf("want only the test check, got %v", got)
	}
	tag := CheckTag("python:3.12-slim", "pip install poetry")
	runs := func() string {
		os.Remove(log)
		if out, err := exec.Command("sh", "-c", got["test"]).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, _ := os.ReadFile(log)
		return string(b)
	}
	first := runs()
	for _, want := range []string{"run --name ai-factorio-setup-", "python:3.12-slim sh -c pip install poetry", "commit -c LABEL ai-factorio.check=1",
		"-v ai-factorio-cache-.github-root_.cache:/root/.cache " + tag + " sh -c poetry run pytest -k 'a and b'"} {
		if !strings.Contains(first, want) {
			t.Errorf("first run: missing %q in\n%s", want, first)
		}
	}
	if second := runs(); strings.Contains(second, "commit") || !strings.Contains(second, tag+" sh -c poetry") {
		t.Errorf("second run must skip setup:\n%s", second)
	}
	// no setup: the image itself, no prep
	if c := InImage(map[string]string{"image": "golang:1.26", "test": "go test ./..."}, "x")["test"]; c != `docker run --rm -v "$PWD":/w -w /w golang:1.26 sh -c 'go test ./...'` {
		t.Errorf("no setup: got %s", c)
	}
}

// The Jira line of a ticket: a good key and https url are kept; anything else is left out.
func TestJiraLink(t *testing.T) {
	for _, c := range []struct{ in, key, url string }{
		{"Title: x\nJira: ABC-12 https://team.atlassian.net/browse/ABC-12\n", "ABC-12", "https://team.atlassian.net/browse/ABC-12"},
		{"Jira: ABC-7\n", "ABC-7", ""},
		{"Jira: ABC-7 javascript:alert(1)\n", "ABC-7", ""},
		{"Jira: abc-7\n", "", ""},
		{"Jira: ABC-7; rm -rf\n", "", ""},
		{"no key here\n", "", ""},
	} {
		if k, u := JiraLink(c.in); k != c.key || u != c.url {
			t.Errorf("JiraLink(%q) = %q, %q; want %q, %q", c.in, k, u, c.key, c.url)
		}
	}
}
