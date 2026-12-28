package run

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ai-factorio/internal/config"
	"ai-factorio/internal/sandbox"
)

// queueRig is a store at its approve gate, on the real pipeline. All rigs of a test share the slots folder.
func queueRig(t *testing.T, slots int, verdicts string) *rig {
	t.Helper()
	home := os.Getenv("AI_FACTORIO_HOME")
	g := realPipeline(t, verdicts)
	if home != "" {
		t.Setenv("AI_FACTORIO_HOME", home)
	}
	g.r.F.QASlots = slots
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	return g
}

func fastPoll(t *testing.T) {
	old := slotPoll
	slotPoll = 5 * time.Millisecond
	t.Cleanup(func() { slotPoll = old })
}

// Three stores, two slots: never three QA at once, and all three end.
func TestQueueTwoSlots(t *testing.T) {
	fastPoll(t)
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	var now, peak atomic.Int32
	var wg sync.WaitGroup
	var rigs []*rig
	for range 3 {
		g := queueRig(t, 2, "")
		fake := g.r.H.Run
		g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
			if s.Sandbox == "checker" {
				n := now.Add(1)
				for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
				}
				time.Sleep(150 * time.Millisecond)
				defer now.Add(-1)
			}
			return fake(ctx, s)
		}
		rigs = append(rigs, g)
	}
	for _, g := range rigs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := g.r.Approve(context.Background(), "c", ""); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	waited := 0
	for _, g := range rigs {
		if st := g.state(t); st.Waiting != "human" || st.Runs["qa--svc"] != 1 {
			t.Errorf("want the merge after one qa, got %s %s %v", st.Waiting, st.Reason, st.Runs)
		}
		waited += strings.Count(readFile(t, g, "events.jsonl"), `"event":"queue"`)
	}
	if peak.Load() != 2 || waited != 1 {
		t.Errorf("want 2 QA at most and 1 that waited, got %d and %d", peak.Load(), waited)
	}
}

// A stop during the wait ends the run, and QA never starts. Steps before qa did not wait.
func TestQueueStop(t *testing.T) {
	fastPoll(t)
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	held, err := lockFile(config.SlotFile(1))
	must(t, err)
	defer held.Close()
	g := queueRig(t, 1, "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- g.r.Approve(ctx, "c", "") }()
	for end := time.Now().Add(10 * time.Second); !strings.Contains(readFile(t, g, "events.jsonl"), `"event":"queue"`); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("qa does not wait")
		}
	}
	if st := g.state(t); st.PID != os.Getpid() || st.Runs["ci--svc"] != 1 {
		t.Errorf("want the pid saved and ci done, got pid %d %v", st.PID, st.Runs)
	}
	st := g.state(t) // what `factory stop` writes, then its signal
	st.Status = "stopped"
	must(t, writeState(g.r.dir, st))
	cancel()
	must(t, <-done)
	if st := g.state(t); st.Status != "stopped" || st.Runs["qa--svc"] != 0 {
		t.Errorf("got %s, runs %v", st.Status, st.Runs)
	}
}

// A QA that fails gives its slot back: with one slot, the next rounds still run.
func TestQueueFreedAfterFailure(t *testing.T) {
	fastPoll(t)
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	g := queueRig(t, 1, "qa=changes,qa=pass")
	must(t, g.r.Approve(context.Background(), "c", ""))
	if st := g.state(t); st.Waiting != "human" || st.Runs["qa--svc"] != 2 {
		t.Fatalf("got %s %s %v", st.Waiting, st.Reason, st.Runs)
	}
	f, err := lockFile(config.SlotFile(1))
	if err != nil || f == nil {
		t.Fatalf("the slot is still in use: %v", err)
	}
	f.Close()
}

// The system frees the slot of a killed process.
func TestQueueFreedAfterKill(t *testing.T) {
	if os.Getenv("SLOT_HELPER") == "1" {
		if f, err := lockFile(config.SlotFile(1)); err == nil && f != nil {
			os.Stdout.WriteString("locked\n")
			time.Sleep(time.Minute)
		}
		return
	}
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	cmd := exec.Command(os.Args[0], "-test.run=^TestQueueFreedAfterKill$")
	cmd.Env = append(os.Environ(), "SLOT_HELPER=1")
	out, err := cmd.StdoutPipe()
	must(t, err)
	must(t, cmd.Start())
	if l, _ := bufio.NewReader(out).ReadString('\n'); l != "locked\n" {
		t.Fatalf("helper: %q", l)
	}
	if f, err := lockFile(config.SlotFile(1)); err != nil || f != nil {
		t.Fatalf("another process holds the slot, got %v %v", f, err)
	}
	must(t, cmd.Process.Kill())
	_ = cmd.Wait()
	if f, err := lockFile(config.SlotFile(1)); err != nil || f == nil {
		t.Fatalf("the slot of a killed process is still in use: %v", err)
	}
}
