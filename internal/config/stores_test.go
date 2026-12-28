package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStores(t *testing.T) {
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	old := Root
	Root = t.TempDir()
	t.Cleanup(func() { Root = old })
	if s, err := LoadStores(); err != nil || len(s) != 0 {
		t.Fatalf("no file: %v %v", s, err)
	}
	os.MkdirAll(filepath.Dir(StoresFile()), 0o755)
	os.WriteFile(StoresFile(), []byte("stores:\n  zeta: /z/store\n  alpha: /a/store\n"), 0o644)
	s, err := LoadStores()
	if err != nil || len(s) != 2 || s[0] != (Store{"alpha", "/a/store"}) || s[1].Name != "zeta" {
		t.Fatalf("sorted by name: %v %v", s, err)
	}
	if LastStore() != "" {
		t.Error("no last store yet")
	}
	SaveLastStore("/a/store")
	if LastStore() != "/a/store" {
		t.Errorf("last store: %q", LastStore())
	}
}

func TestStoresInFactory(t *testing.T) {
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	old := Root
	Root = t.TempDir()
	t.Cleanup(func() { Root = old })
	for _, n := range []string{"app", "empty"} {
		os.MkdirAll(filepath.Join(StoresDir(), n), 0o755)
	}
	app := filepath.Join(StoresDir(), "app")
	os.WriteFile(filepath.Join(app, "factory.yaml"), []byte("prefix: APP\n"), 0o644)
	write := func(yaml string) { os.WriteFile(StoresFile(), []byte(yaml), 0o644) }
	if s, err := LoadStores(); err != nil || len(s) != 1 || s[0] != (Store{"app", app}) || Prefix(app) != "APP" {
		t.Fatalf("folder only: %v %v", s, err)
	}
	write("stores:\n  app: " + app + "\n  zeta: /z\n")
	if s, err := LoadStores(); err != nil || len(s) != 2 {
		t.Fatalf("both, same folder once: %v %v", s, err)
	}
	write("stores:\n  app: /elsewhere\n")
	if _, err := LoadStores(); err == nil {
		t.Fatal("same name, two folders: no error")
	}
}

func TestOldNames(t *testing.T) {
	t.Setenv("AI_FACTORIO_MODE", "")
	t.Setenv("DWIZARD_MODE", "old")
	if got := Getenv("MODE"); got != "old" {
		t.Errorf("old variable: got %q", got)
	}
	t.Setenv("AI_FACTORIO_MODE", "new")
	if got := Getenv("MODE"); got != "new" {
		t.Errorf("both variables: got %q", got)
	}

	root := t.TempDir()
	check := func(want string) {
		t.Helper()
		if got := dataDir(root); got != filepath.Join(root, want) {
			t.Errorf("data folder: got %s, want %s", got, want)
		}
	}
	check(".ai-factorio")
	os.Mkdir(filepath.Join(root, ".dwizard"), 0o755)
	check(".dwizard")
	os.Mkdir(filepath.Join(root, ".ai-factorio"), 0o755)
	check(".ai-factorio")
}
