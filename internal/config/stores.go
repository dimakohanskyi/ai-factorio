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

// Root is the source tree this binary was built from: it holds pipeline.yaml, skillsets/ and stores/.
// ponytail: works for a binary built on this machine; pass --store and set skillsets: for a moved one.
var Root = sourceRoot()

func sourceRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// StoresDir holds the stores that live inside the factory folder (git-ignored).
func StoresDir() string { return filepath.Join(Root, "stores") }

// Getenv is $AI_FACTORIO_<name>, else the $DWIZARD_<name> of the old product name (D65).
func Getenv(name string) string {
	if v := os.Getenv("AI_FACTORIO_" + name); v != "" {
		return v
	}
	return os.Getenv("DWIZARD_" + name)
}

// dir is $AI_FACTORIO_HOME, else .ai-factorio/ in Root (git-ignored).
func dir() string {
	if d := Getenv("HOME"); d != "" {
		return d
	}
	return dataDir(Root)
}

// dataDir keeps using the .dwizard/ of an older setup until .ai-factorio/ exists. Nothing is moved.
func dataDir(root string) string {
	d, old := filepath.Join(root, ".ai-factorio"), filepath.Join(root, ".dwizard")
	if _, err := os.Stat(d); os.IsNotExist(err) {
		if _, err := os.Stat(old); err == nil {
			return old
		}
	}
	return d
}

// StatsFile is the database of all agent runs of all stores.
func StatsFile() string { return filepath.Join(dir(), "stats.db") }

// SlotFile is the lock of QA slot i (from 1). All stores share it: they share the memory of the Mac.
func SlotFile(i int) string { return filepath.Join(dir(), fmt.Sprintf("qa-%d.lock", i)) }

// StoresFile lists stores kept outside the factory folder:
//
//	stores:
//	  app: /path/to/app-store
//	  site: /path/to/site-store
func StoresFile() string { return filepath.Join(dir(), "stores.yaml") }

// LoadStores is every folder of StoresDir with a factory.yaml, plus the entries of StoresFile, sorted by name.
func LoadStores() ([]Store, error) {
	var raw struct {
		Stores map[string]string `yaml:"stores"`
	}
	b, err := os.ReadFile(StoresFile())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", StoresFile(), err)
	}
	all := map[string]string{}
	for n, p := range raw.Stores {
		all[n] = expand(p)
	}
	inside, _ := filepath.Glob(filepath.Join(StoresDir(), "*", "factory.yaml"))
	for _, p := range inside {
		path := expand(filepath.Dir(p))
		name := filepath.Base(path)
		if other, ok := all[name]; ok && other != path {
			return nil, fmt.Errorf("two stores named %q: %s and %s; rename one in %s", name, path, other, StoresFile())
		}
		all[name] = path
	}
	var out []Store
	for n, p := range all {
		out = append(out, Store{n, p})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Prefix is prefix: of the factory.yaml in storeDir, "" when it has none or cannot be read.
func Prefix(storeDir string) string {
	var f struct {
		Prefix string `yaml:"prefix"`
	}
	b, _ := os.ReadFile(filepath.Join(storeDir, "factory.yaml"))
	_ = yaml.Unmarshal(b, &f)
	return f.Prefix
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
