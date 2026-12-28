package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ai-factorio/internal/config"
	"ai-factorio/internal/sandbox"
)

// factoryRoot points the factory at an empty source tree, so no real store is seen.
func factoryRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	old := config.Root
	config.Root = root
	t.Cleanup(func() { config.Root = old })
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	t.Setenv("AI_FACTORIO_STORE", "")
	write(t, filepath.Join(root, "skillsets", "spec-driven", "explorer-role.md"), "# Explorer role\n")
	return root
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkout(t *testing.T, url string) string {
	t.Helper()
	dir := t.TempDir()
	for _, a := range [][]string{{"init", "-q"}, {"remote", "add", "origin", url},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	return dir
}

func TestInitStore(t *testing.T) {
	factoryRoot(t)
	repo := checkout(t, "git@github.com:me/my-api.git")
	if err := initStore(strings.NewReader("claude\n\n"), io.Discard, initOpts{Name: "my-app", Repo: repo}); err != nil {
		t.Fatal(err)
	}
	f, err := config.LoadFactory(filepath.Join(config.StoresDir(), "my-app"))
	if err != nil {
		t.Fatal(err)
	}
	r := f.Repos["my-api"]
	if f.Prefix != "APP" || r.GitHub != "me/my-api" || r.Base != "develop" || f.Sandboxes["checker"].Agent != "claude" {
		t.Errorf("store: prefix %q repo %+v sandboxes %+v", f.Prefix, r, f.Sandboxes)
	}
	if f.Skillsets != filepath.Join(config.Root, "skillsets") {
		t.Errorf("skillsets: %s", f.Skillsets)
	}
	for _, c := range []struct {
		name string
		o    initOpts
	}{
		{"exists", initOpts{Name: "my-app", Repo: repo, Agent: "claude", Prefix: "X"}},
		{"bad name", initOpts{Name: "My App", Repo: repo, Agent: "claude", Prefix: "X"}},
		{"prefix taken", initOpts{Name: "two", Repo: repo, Agent: "claude", Prefix: "APP"}},
		{"bad agent", initOpts{Name: "two", Repo: repo, Agent: "gpt", Prefix: "X"}},
		{"not GitHub", initOpts{Name: "two", Repo: checkout(t, "git@example.com:a/b.git"), Agent: "claude", Prefix: "X"}},
		{"not git", initOpts{Name: "two", Repo: t.TempDir(), Agent: "claude", Prefix: "X"}},
	} {
		if err := initStore(strings.NewReader(""), io.Discard, c.o); err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}
	if exists(filepath.Join(config.StoresDir(), "two")) {
		t.Error("a refused init left a folder")
	}
}

func TestResolveStore(t *testing.T) {
	factoryRoot(t)
	if s, err := resolveStore("start", "", "T-1"); err != nil || s != defaultStore {
		t.Fatalf("no stores: %q %v", s, err)
	}
	app := filepath.Join(config.StoresDir(), "app")
	write(t, filepath.Join(app, "factory.yaml"), "prefix: APP\n")
	if s, err := resolveStore("start", "", "T-1"); err != nil || s != app {
		t.Fatalf("one store: %q %v", s, err)
	}
	outside := t.TempDir() // listed in stores.yaml, no prefix
	write(t, filepath.Join(outside, "factory.yaml"), "version: 1\n")
	write(t, config.StoresFile(), "stores:\n  old: "+outside+"\n")
	write(t, filepath.Join(outside, "tickets", "T-1.md"), "")
	write(t, filepath.Join(app, "tickets", "T-2.md"), "")
	write(t, filepath.Join(outside, "tickets", "T-2.md"), "")
	write(t, filepath.Join(outside, "changes", "add-ping", "state.json"), "{}")

	for _, c := range []struct{ cmd, asked, key, want string }{
		{"start", "", "APP-7", app},   // prefix
		{"start", "", "APP-7-2", app}, // a further ticket of one conversation
		{"start", "", "T-1", outside}, // search
		{"approve", "", "add-ping", outside},
		{"start", "old", "APP-7", outside}, // --store by name wins
		{"start", app, "T-1", app},         // --store by folder
	} {
		if s, err := resolveStore(c.cmd, c.asked, c.key); err != nil || s != c.want {
			t.Errorf("%v: got %q %v", c, s, err)
		}
	}
	for _, c := range []struct{ cmd, asked, key string }{
		{"start", "", "T-2"}, // in both
		{"start", "", "T-9"}, // in none
		{"status", "", ""},
		{"explore", "", ""},
		{"start", "nope", "T-1"},
	} {
		if s, err := resolveStore(c.cmd, c.asked, c.key); err == nil {
			t.Errorf("%v: no error, got %q", c, s)
		}
	}
	t.Setenv("AI_FACTORIO_STORE", app)
	if s, err := resolveStore("start", "", "T-1"); err != nil || s != app {
		t.Errorf("$AI_FACTORIO_STORE: %q %v", s, err)
	}
}

func TestTicketPrefix(t *testing.T) {
	store := t.TempDir()
	write(t, filepath.Join(store, "tickets", "APP-3.md"), "")
	write(t, filepath.Join(store, "tickets", "T-8.md"), "")
	if id := sandbox.NextTicketID(store, "APP"); id != "APP-4" {
		t.Errorf("next id: %s", id)
	}
	write(t, filepath.Join(store, "explore.json"), `{"sessions":[{"n":1,"ticket":"APP-5"}]}`)
	if n, ok := sandbox.ExploreFor(store, "APP-5-2"); !ok || n != 1 {
		t.Errorf("extra ticket: %d %v", n, ok)
	}
}
