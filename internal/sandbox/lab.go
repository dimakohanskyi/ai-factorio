package sandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// The lab is where experimental skills run (D47): its own sandbox per store, dir rw, the store and repos ro.

// RunLab opens an agent in this store's lab sandbox, on this terminal, until it exits. dir is the lab folder.
func RunLab(ctx context.Context, dir, model string) error {
	if err := os.MkdirAll(filepath.Join(dir, ".github", "skills"), 0o755); err != nil {
		return err
	}
	Host.Lab = dir
	if err := os.WriteFile(LabLock(Host.Store), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		return err
	}
	defer os.Remove(LabLock(Host.Store))
	name, err := ensure(ctx, "lab")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "sbx", labArgs(BoxAgent("lab"), name, dir, model)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// labArgs is the `sbx run` command line of the lab.
func labArgs(agent, name, dir, model string) []string {
	first := fmt.Sprintf("You are in the skill lab, a sandbox to try experimental skills (in .github/skills here)."+
		" The store is at /store (its factory.yaml lists the repos), the repos are at /repos/<name>, all read only."+
		" Write every report to %s/reports/<skill>/<repo>-<date>.md. Wait for my request.", dir)
	a := []string{"run", "--name", name, "-w", dir, "--"}
	if model != "" {
		a = append(a, "--model", model)
	}
	if agent == "copilot" {
		a = append(a, "-i")
	}
	return append(a, first)
}

// LabLock is the file that holds the pid of the process that runs the lab of this store.
func LabLock(store string) string { return filepath.Join(store, "lab.lock") }

// LabBusy says whether a live process runs the lab of this store (the TUI shows it).
func LabBusy(store string) bool { return pidIn(LabLock(store)) != 0 }
