package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Store is one configured project: a store folder with a name.
type Store struct{ Name, Path string }

// dir is .dwizard/ at the root of the source tree this binary was built from (git-ignored), or $DWIZARD_HOME.
// ponytail: same limit as the default pipeline.yaml; set DWIZARD_HOME for a moved binary.
func dir() string {
	if d := os.Getenv("DWIZARD_HOME"); d != "" {
		return d
	}
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", ".dwizard")
}

// StatsFile is the database of all agent runs of all stores.
func StatsFile() string { return filepath.Join(dir(), "stats.db") }

// SlotFile is the lock of QA slot i (from 1). All stores share it: they share the memory of the Mac.
func SlotFile(i int) string { return filepath.Join(dir(), fmt.Sprintf("qa-%d.lock", i)) }

// StoresFile lists the stores the TUI offers at start:
//
//	stores:
//	  app: /path/to/app-store
//	  site: /path/to/site-store
func StoresFile() string { return filepath.Join(dir(), "stores.yaml") }

// LoadStores reads StoresFile, sorted by name. A missing file is an empty list.
func LoadStores() ([]Store, error) {
	b, err := os.ReadFile(StoresFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw struct {
		Stores map[string]string `yaml:"stores"`
	}
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	var out []Store
	for n, p := range raw.Stores {
		out = append(out, Store{n, expand(p)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func expand(p string) string {
	if h, err := os.UserHomeDir(); err == nil && (p == "~" || strings.HasPrefix(p, "~/")) {
		p = filepath.Join(h, p[1:])
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// LastStore is the store chosen last time, "" if none.
func LastStore() string {
	b, _ := os.ReadFile(filepath.Join(dir(), "last-store"))
	return strings.TrimSpace(string(b))
}

func lastModes() map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile(filepath.Join(dir(), "last-mode.yaml"))
	if yaml.Unmarshal(b, &m) != nil || m == nil {
		return map[string]string{}
	}
	return m
}

// LastMode is the mode last picked in the TUI for this store, "" if none or the store no longer has it.
func LastMode(storeDir string) string {
	name := lastModes()[expand(storeDir)]
	if f, err := LoadFactoryMode(storeDir, name); name == "" || err != nil || f.ModeName != name {
		return ""
	}
	return name
}

// SaveLastMode remembers the choice. A failure only loses the default of the next start.
func SaveLastMode(storeDir, mode string) {
	m := lastModes()
	m[expand(storeDir)] = mode
	if b, err := yaml.Marshal(m); err == nil && os.MkdirAll(dir(), 0o755) == nil {
		os.WriteFile(filepath.Join(dir(), "last-mode.yaml"), b, 0o644)
	}
}

// SaveLastStore remembers the choice. A failure only loses the default of the next start.
func SaveLastStore(path string) {
	if os.MkdirAll(dir(), 0o755) == nil {
		os.WriteFile(filepath.Join(dir(), "last-store"), []byte(path+"\n"), 0o644)
	}
}
