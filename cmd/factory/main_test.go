package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-factorio/internal/sandbox"
)

func TestSyncRepos(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main", "remote")
	git("-C", "remote", "commit", "-q", "--allow-empty", "-m", "1")
	git("clone", "-q", "remote", "local")
	if err := os.WriteFile(filepath.Join(dir, "remote", "new"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	git("-C", "remote", "add", "new")
	git("-C", "remote", "commit", "-q", "-m", "2")

	repos := map[string]sandbox.Repo{"r": {Path: filepath.Join(dir, "local"), GitHub: "o/r", Base: "main"}}
	if err := syncRepos(context.Background(), repos); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "local", "new")); err != nil {
		t.Fatal("checkout was not updated")
	}

	git("-C", "local", "switch", "-q", "-c", "other")
	if err := syncRepos(context.Background(), repos); err == nil {
		t.Fatal("want an error when the checkout is not on base")
	}
}

func TestSyncReposNamesEveryFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	err := syncRepos(context.Background(), map[string]sandbox.Repo{
		"a": {Path: missing, GitHub: "o/a"},
		"b": {Path: missing, GitHub: "o/b"},
	})
	if err == nil || !strings.Contains(err.Error(), "sync a:") || !strings.Contains(err.Error(), "sync b:") {
		t.Fatalf("want both repos in the error, got %v", err)
	}
}

// The limit is on silence, not on the total time.
func TestRunIdle(t *testing.T) {
	idle := 500 * time.Millisecond
	out, err := runIdle(context.Background(), idle, "sh", "-c", "for i in 1 2 3 4 5 6 7 8; do printf 'at %s\\r' $i; sleep 0.1; done; echo")
	if err != nil || out != "at 8" {
		t.Fatalf("a command that reports progress must finish: %q, %v", out, err)
	}
	start := time.Now()
	// the child of sh holds the output open: it must be stopped too
	_, err = runIdle(context.Background(), idle, "sh", "-c", "sleep 20; echo late")
	if err == nil || !strings.Contains(err.Error(), "no output") || time.Since(start) > 5*time.Second {
		t.Fatalf("a silent command must be stopped, got %v after %s", err, time.Since(start))
	}
}

func TestLabDirPerStore(t *testing.T) {
	root := filepath.Dir(defaultPipeline())
	if got := labDir("/x/app-store"); got != filepath.Join(root, "lab", "app-store") {
		t.Errorf("labDir = %s", got)
	}
}
