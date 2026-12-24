package main

import (
	"os"
	"path/filepath"

	"dwizard-factory/internal/config"
	"dwizard-factory/internal/tui"
)

// chooseStore returns the store path for `factory tui` when no --store is given. With no stores configured
// it returns "" and the usual $DWIZARD_STORE / default applies. $DWIZARD_STORE is offered too.
func chooseStore() (string, error) {
	reg, err := config.LoadStores()
	if err != nil {
		return "", err
	}
	var cs []tui.Choice
	for _, s := range reg {
		cs = append(cs, tui.Choice{Name: s.Name, Path: s.Path})
	}
	if env := os.Getenv("DWIZARD_STORE"); env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			found := false
			for i := range cs {
				if cs[i].Path == abs {
					cs[i].Note, found = "$DWIZARD_STORE", true
				}
			}
			if !found {
				cs = append([]tui.Choice{{Name: "$DWIZARD_STORE", Path: abs}}, cs...)
			}
		}
	}
	if len(reg) == 0 || len(cs) == 0 {
		return "", nil
	}
	def, last := 0, config.LastStore()
	for i, c := range cs {
		if c.Path == last {
			def = i
		}
	}
	path := cs[0].Path
	if len(cs) > 1 {
		if path, err = tui.PickStore(cs, def); err != nil {
			return "", err
		}
	}
	config.SaveLastStore(path)
	return path, nil
}
