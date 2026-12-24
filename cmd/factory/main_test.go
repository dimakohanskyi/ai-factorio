package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"dwizard-factory/internal/sandbox"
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

func TestLabDirPerStore(t *testing.T) {
	root := filepath.Dir(defaultPipeline())
	if got := labDir("/x/app-store"); got != filepath.Join(root, "lab", "app-store") {
		t.Errorf("labDir = %s", got)
	}
}
