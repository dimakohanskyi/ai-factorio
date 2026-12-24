package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"dwizard-factory/internal/config"
)

// slotPoll is how often a waiting step looks for a free slot. Tests make it short.
var slotPoll = 5 * time.Second

// takeSlot waits until fewer than qa_slots steps with `queue: true` run on this Mac, all stores together (D56).
// A slot is a file lock, so the system frees it when the process ends, also after a crash. The files stay.
// ponytail: no order between waiting changes; add tickets with a number if one waits too long.
func (r *Runner) takeSlot(ctx context.Context, s config.Step, repo string) (release func(), err error) {
	if !s.Queue {
		return func() {}, nil
	}
	n := max(r.F.QASlots, 1)
	for told := false; ; {
		for i := 1; i <= n; i++ {
			f, err := lockFile(config.SlotFile(i))
			if err != nil {
				return nil, fmt.Errorf("QA slot: %w", err)
			}
			if f != nil {
				return func() { f.Close() }, nil // closing gives the lock back
			}
		}
		if !told {
			told = true
			// saved now: `factory stop` needs the pid of the waiting process
			if err := r.save(); err != nil {
				return nil, err
			}
			r.event(s.ID, repo, 0, "queue", fmt.Sprintf("waiting for a QA slot, %d in use", n))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(slotPoll):
		}
	}
}

// lockFile locks path. A nil file without an error means that someone else holds it.
func lockFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}
