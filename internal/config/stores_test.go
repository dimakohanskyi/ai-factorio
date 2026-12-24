package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStores(t *testing.T) {
	t.Setenv("DWIZARD_HOME", t.TempDir())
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
