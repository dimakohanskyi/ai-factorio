package main

import (
	"fmt"

	"dwizard-factory/internal/config"
	"dwizard-factory/internal/stats"
)

// showStats prints the statistics. `import` first adds the runs of the logs of every configured store and of store.
func showStats(store, sub string) error {
	db := config.StatsFile()
	switch sub {
	case "":
	case "import":
		reg, err := config.LoadStores()
		if err != nil {
			return err
		}
		if store != "" {
			reg = append(reg, config.Store{Name: store, Path: store})
		}
		if len(reg) == 0 {
			return fmt.Errorf("no stores configured: add them to %s or pass --store", config.StoresFile())
		}
		for _, s := range reg {
			n, err := stats.Import(db, s.Path)
			if err != nil {
				return fmt.Errorf("import %s: %w", s.Name, err)
			}
			fmt.Printf("%s: %d new runs\n", s.Name, n)
		}
	default:
		return fmt.Errorf("stats: unknown argument %q (only: import)", sub)
	}
	rows, err := stats.Load(db)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		fmt.Println("no runs yet: `factory stats import` reads the old agent logs")
		return nil
	}
	for _, t := range stats.Report(rows) {
		fmt.Printf("\n%s\n  %s\n", t.Title, t.Head)
		for _, r := range t.Rows {
			fmt.Println("  " + r)
		}
	}
	return nil
}
