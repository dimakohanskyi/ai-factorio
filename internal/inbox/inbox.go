// Package inbox is what happens on the open PRs of a change: comments, reviews, red checks and merge conflicts.
// It reads and writes changes/<change>/inbox.json, apart from state.json, which only the runner writes.
package inbox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Item kinds.
const (
	Line     = "line"     // a review comment on a line of the diff
	Comment  = "comment"  // a comment on the PR
	Review   = "review"   // the text of a review, or a request for changes
	Check    = "check"    // a red check
	Conflict = "conflict" // the PR cannot merge into its base
)

// Item statuses.
const (
	Open    = "open"    // waits for you
	Sent    = "sent"    // sent back to the builder
	Replied = "replied" // you answered it
	Ignored = "ignored"
)

// Item is one thing on a PR that may need you.
type Item struct {
	ID      string `json:"id"` // rc<n> | ic<n> | rv<n> | ck<hash> | mc<hash>: no spaces or commas
	Repo    string `json:"repo"`
	PR      int    `json:"pr"`
	Kind    string `json:"kind"`
	Author  string `json:"author,omitempty"`
	Bot     bool   `json:"bot,omitempty"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	Body    string `json:"body"`
	URL     string `json:"url,omitempty"`
	Thread  int64  `json:"thread,omitempty"`  // the first comment of a line thread: where a reply goes
	Version string `json:"version,omitempty"` // edit time of a comment: an edit opens the item again
	Head    string `json:"head,omitempty"`    // head commit of a red check or conflict
	Status  string `json:"status"`

	// triage
	Tried   bool   `json:"tried,omitempty"`   // triage saw this version
	Suggest string `json:"suggest,omitempty"` // fix | reply | ignore | you
	Why     string `json:"why,omitempty"`
	Draft   string `json:"draft,omitempty"` // a reply you can edit

	Pinged   bool `json:"pinged,omitempty"`   // a message while the change ran
	Notified bool `json:"notified,omitempty"` // in a message of a change that waits
}

// Inbox is inbox.json.
type Inbox struct {
	Items   []Item  `json:"items"`
	Runs    int     `json:"runs,omitempty"` // triage runs
	CostUSD float64 `json:"cost_usd,omitempty"`
	Credits float64 `json:"credits,omitempty"`
}

// Open is the items that wait for you, in the order they were found.
func (b Inbox) Open() []Item {
	var out []Item
	for _, it := range b.Items {
		if it.Status == Open {
			out = append(out, it)
		}
	}
	return out
}

// Find is the item with this id, or nil.
func (b *Inbox) Find(id string) *Item {
	for i := range b.Items {
		if b.Items[i].ID == id {
			return &b.Items[i]
		}
	}
	return nil
}

// Load reads the inbox of a change folder. A missing file is an empty inbox.
func Load(dir string) (Inbox, error) {
	var b Inbox
	data, err := os.ReadFile(filepath.Join(dir, "inbox.json"))
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	return b, json.Unmarshal(data, &b)
}

// Update changes inbox.json under a lock: the watcher and your actions are different processes.
// The file is written only when fn changed something.
func Update(dir string, fn func(*Inbox)) error {
	lock, err := os.OpenFile(filepath.Join(dir, "inbox.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close() // closing frees the lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	b, err := Load(dir)
	if err != nil {
		return err
	}
	before, _ := json.Marshal(b)
	fn(&b)
	if after, _ := json.Marshal(b); string(after) == string(before) {
		return nil
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "inbox.json.tmp")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "inbox.json"))
}
