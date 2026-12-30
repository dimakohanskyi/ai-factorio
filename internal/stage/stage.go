// Package stage keeps the list of merged work that waits for a check on stage, and finds out from git which
// version stage runs (D68). It reads repos and never changes a working tree.
package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Status of an item in the list.
const (
	Open    = "open"
	Skipped = "skipped"
)

// State is the answer to "does stage run this PR?".
const (
	OnStage    = "on-stage"
	NotMerged  = "not-merged"
	Unreleased = "unreleased" // no release contains it
	Other      = "other"      // released, but stage runs another version
	Unknown    = "unknown"    // could not find out: never the same as "not released"
)

// Check is the last stage check of an item.
type Check struct {
	State string    `json:"state"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
}

// Item is one finished change, or one PR added by link.
type Item struct {
	ID     string         `json:"id"` // the change name, or <repo>-<n>
	Change string         `json:"change,omitempty"`
	Ticket string         `json:"ticket,omitempty"`
	Title  string         `json:"title"`
	Author string         `json:"author,omitempty"` // of a PR added by link
	PRs    map[string]int `json:"prs"`              // only repos with stage:
	Status string         `json:"status"`
	Added  time.Time      `json:"added"`
	Check  *Check         `json:"check,omitempty"`
	Fix    string         `json:"fix,omitempty"` // ticket drafted for a broken item
}

// List is <store>/stage.json.
type List struct {
	Items []Item `json:"items"`
}

func (l *List) Find(id string) *Item {
	for i := range l.Items {
		if l.Items[i].ID == id {
			return &l.Items[i]
		}
	}
	return nil
}

// Load reads the list of a store. A missing file is an empty list.
func Load(store string) (List, error) {
	var l List
	b, err := os.ReadFile(filepath.Join(store, "stage.json"))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return l, fmt.Errorf("stage.json: %w", err)
	}
	return l, nil
}

// Update changes stage.json under a lock: several runners can finish at the same time.
func Update(store string, fn func(*List) error) error {
	lock, err := os.OpenFile(filepath.Join(store, "stage.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close() // closing frees the lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	l, err := Load(store)
	if err != nil {
		return err
	}
	if err := fn(&l); err != nil {
		return err
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(store, "stage.json.tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(store, "stage.json"))
}

// Pins says where the versions of stage are written: `<service> = "<image>"` lines of one file in one repo.
type Pins struct {
	Dir, Base, File string
	Release         *regexp.Regexp // title of a deploy commit: group 1 is the services, group 2 the tag
}

// Reader answers for one batch. It fetches each repo once and reads each version once.
type Reader struct {
	Pins     Pins
	fetched  map[string]error
	versions map[string]version
}

type version struct {
	tag string
	err error
}

// Repo is one PR to look up: the checkout of its repo, its merge commit and the services built from it.
type Repo struct {
	Dir, SHA string
	Services []string
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0") // fail, never hang on a password prompt
	out, err := c.Output()
	if err != nil {
		msg := ""
		var x *exec.ExitError
		if errors.As(err, &x) {
			msg = ": " + strings.TrimSpace(string(x.Stderr))
		}
		return "", fmt.Errorf("git %s in %s: %w%s", args[0], filepath.Base(dir), err, msg)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *Reader) fetch(ctx context.Context, dir string) error {
	if err, ok := r.fetched[dir]; ok {
		return err
	}
	if r.fetched == nil {
		r.fetched = map[string]error{}
	}
	_, err := git(ctx, dir, "fetch", "--quiet", "--tags", "origin")
	r.fetched[dir] = err
	return err
}

// version is the release tag that stage runs for a service.
func (r *Reader) version(ctx context.Context, service string) (string, error) {
	if v, ok := r.versions[service]; ok {
		return v.tag, v.err
	}
	if r.versions == nil {
		r.versions = map[string]version{}
	}
	tag, err := r.readVersion(ctx, service)
	r.versions[service] = version{tag, err}
	return tag, err
}

func (r *Reader) readVersion(ctx context.Context, service string) (string, error) {
	p := r.Pins
	if err := r.fetch(ctx, p.Dir); err != nil {
		return "", err
	}
	head := "origin/" + p.Base
	line := regexp.MustCompile(`(?m)^[ \t]*["']?` + regexp.QuoteMeta(service) + `["']?[ \t]*[:=][ \t]*["']?([^"'\s#]+)`)
	pinned := func(commit string) (string, error) {
		text, err := git(ctx, p.Dir, "show", commit+":"+p.File)
		if err != nil {
			return "", err
		}
		var found []string
		for _, m := range line.FindAllStringSubmatch(text, -1) {
			if !slices.Contains(found, m[1]) {
				found = append(found, m[1])
			}
		}
		if len(found) != 1 {
			return "", fmt.Errorf("%s: %d pins for %s, want 1", p.File, len(found), service)
		}
		return found[0], nil
	}
	image, err := pinned(head)
	if err != nil {
		return "", err
	}
	// The image has no readable version, and a comment beside it can be old. The deploy commit that set this same
	// image names it. A rollback sets an older image again, so the title of that one is right too.
	log, err := git(ctx, p.Dir, "log", head, "--format=%H%x09%s", "-S"+image, "--", p.File)
	if err != nil {
		return "", err
	}
	for _, l := range strings.Split(log, "\n") {
		commit, title, _ := strings.Cut(l, "\t")
		m := p.Release.FindStringSubmatch(title)
		if m == nil || !slices.Contains(strings.Fields(m[1]), service) {
			continue
		}
		// -S also finds the commit that removed the image
		if at, err := pinned(commit); err == nil && at == image {
			return m[2], nil
		}
	}
	return "", fmt.Errorf("no release commit names the image that stage runs for %s", service)
}

// Look says if stage runs a merged commit. ref is the PR in the text, for example go-api#12.
func (r *Reader) Look(ctx context.Context, ref string, repo Repo) (state, text string) {
	unknown := func(err error) (string, string) {
		return Unknown, fmt.Sprintf("Can't read the stage version for %s: %v", ref, err)
	}
	if err := r.fetch(ctx, repo.Dir); err != nil {
		return unknown(err)
	}
	var on, off []string
	var failed error
	for _, s := range repo.Services {
		tag, err := r.version(ctx, s)
		if err == nil {
			var in bool
			if in, err = contains(ctx, repo.Dir, tag, repo.SHA); err == nil {
				if in {
					on = append(on, s+" "+tag)
				} else {
					off = append(off, s+" "+tag)
				}
				continue
			}
		}
		failed = errors.Join(failed, err)
	}
	if len(on) > 0 {
		text = fmt.Sprintf("%s is on stage (%s)", ref, strings.Join(on, ", "))
		if len(off) > 0 {
			text += fmt.Sprintf(", but not in %s", strings.Join(off, ", "))
		}
		if failed != nil {
			text += fmt.Sprintf(". Not known for every service: %v", failed)
		}
		return OnStage, text
	}
	if failed != nil {
		return unknown(failed)
	}
	tags, err := git(ctx, repo.Dir, "tag", "--contains", repo.SHA, "--sort=creatordate")
	if err != nil {
		return unknown(err)
	}
	if tags == "" {
		latest, err := git(ctx, repo.Dir, "tag", "--sort=-creatordate")
		if err != nil {
			return unknown(err)
		}
		latest, _, _ = strings.Cut(latest, "\n")
		if latest == "" {
			latest = "none"
		}
		return Unreleased, fmt.Sprintf("%s is merged, but no release contains it yet. Latest: %s", ref, latest)
	}
	first, _, _ := strings.Cut(tags, "\n")
	return Other, fmt.Sprintf("%s is in %s, but stage runs %s", ref, first, strings.Join(off, ", "))
}

func contains(ctx context.Context, dir, tag, sha string) (bool, error) {
	_, err := git(ctx, dir, "merge-base", "--is-ancestor", sha, "refs/tags/"+tag)
	var x *exec.ExitError
	if errors.As(err, &x) && x.ExitCode() == 1 { // 1 is "no"; any other code is a real error
		return false, nil
	}
	return err == nil, err
}
