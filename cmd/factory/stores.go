package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"ai-factorio/internal/config"
	"ai-factorio/internal/tui"
)

// The store used when none is configured. oldStore is its name before the rename (D65).
const (
	defaultStore = "../ai-factorio-store"
	oldStore     = "../dwizard-store"
)

// ticketPrefix takes APP from APP-3 and from APP-3-2.
var ticketPrefix = regexp.MustCompile(`^([A-Z][A-Z0-9]*)-\d+(-\d+)?$`)

// resolveStore is the store folder of one command. asked is --store (a folder or a store name). key is the
// ticket id of start, or the change name of a command on a change.
func resolveStore(cmd, asked, key string) (string, error) {
	env := config.Getenv("STORE")
	if asked != "" && isStore(asked) {
		return asked, nil
	}
	stores, err := config.LoadStores()
	if err != nil {
		return "", err
	}
	if asked != "" {
		for _, s := range stores {
			if s.Name == asked {
				return s.Path, nil
			}
		}
		if !strings.ContainsRune(asked, filepath.Separator) && len(stores) > 0 {
			if _, err := os.Stat(asked); err != nil {
				return "", fmt.Errorf("no store %q; stores: %s", asked, names(stores))
			}
		}
		return asked, nil // a folder without factory.yaml: loading it says what is missing
	}
	if (cmd == "tui" || cmd == "web") && len(stores) > 0 {
		return chooseStore(stores, env)
	}
	switch {
	case env != "":
		return env, nil
	case len(stores) == 0:
		if !isStore(defaultStore) && isStore(oldStore) {
			return oldStore, nil
		}
		return defaultStore, nil
	case len(stores) == 1:
		return stores[0].Path, nil
	}
	return findStore(cmd, key, stores)
}

// findStore picks among several stores by the ticket id or change name. It never guesses.
func findStore(cmd, key string, stores []config.Store) (string, error) {
	var found []config.Store
	switch {
	case key == "" || slices.Contains([]string{"explore", "lab", "prune", "stage"}, cmd):
		return "", fmt.Errorf("%s: give --store, one of: %s", cmd, names(stores))
	case cmd == "start":
		if m := ticketPrefix.FindStringSubmatch(key); m != nil {
			found = where(stores, func(s config.Store) bool { return config.Prefix(s.Path) == m[1] })
		}
		if len(found) == 0 {
			found = where(stores, func(s config.Store) bool { return exists(filepath.Join(s.Path, "tickets", key+".md")) })
		}
	default:
		found = where(stores, func(s config.Store) bool { return exists(filepath.Join(s.Path, "changes", key, "state.json")) })
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("%s: no store has %q (stores: %s); check the name or give --store", cmd, key, names(stores))
	case 1:
		fmt.Fprintf(os.Stderr, "store: %s (%s)\n", found[0].Name, found[0].Path)
		return found[0].Path, nil
	}
	return "", fmt.Errorf("%s: %q is in more than one store (%s): give --store", cmd, key, names(found))
}

// chooseStore asks which project tui and web open, with the last choice preselected. env ($AI_FACTORIO_STORE) is
// offered too. One choice is taken without a question.
func chooseStore(stores []config.Store, env string) (string, error) {
	var cs []tui.Choice
	for _, s := range stores {
		cs = append(cs, tui.Choice{Name: s.Name, Path: s.Path})
	}
	if env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			i := slices.IndexFunc(cs, func(c tui.Choice) bool { return c.Path == abs })
			if i >= 0 {
				cs[i].Note = "$AI_FACTORIO_STORE"
			} else {
				cs = append([]tui.Choice{{Name: "$AI_FACTORIO_STORE", Path: abs}}, cs...)
			}
		}
	}
	def, last := 0, config.LastStore()
	for i, c := range cs {
		if c.Path == last {
			def = i
		}
	}
	path := cs[0].Path
	if len(cs) > 1 {
		var err error
		if path, err = tui.PickStore(cs, def); err != nil {
			return "", fmt.Errorf("%w (or give --store)", err)
		}
	}
	config.SaveLastStore(path)
	return path, nil
}

func where(stores []config.Store, ok func(config.Store) bool) (out []config.Store) {
	for _, s := range stores {
		if ok(s) {
			out = append(out, s)
		}
	}
	return out
}

func names(stores []config.Store) string {
	var n []string
	for _, s := range stores {
		n = append(n, s.Name)
	}
	return strings.Join(n, ", ")
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func isStore(path string) bool { return exists(filepath.Join(path, "factory.yaml")) }
