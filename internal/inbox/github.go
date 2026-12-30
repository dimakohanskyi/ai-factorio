package inbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"strconv"
	"strings"
)

// GH runs the gh CLI and returns its output.
type GH func(ctx context.Context, args ...string) ([]byte, error)

// ReplyMarker starts every reply the factory posts.
const ReplyMarker = "<!-- ai-factorio:reply -->"

// The factory posts under your account, so its comments are known by their marker, never by their author.
var ownMarkers = []string{"<!-- ai-factorio", "<!-- dwizard"}

// PR is what one read of a pull request found.
type PR struct {
	Open  bool
	Items []Item
	// Keep is the ids of check and conflict items that GitHub cannot judge yet: they stay as they are.
	Keep map[string]bool
}

type user struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

type comment struct {
	ID           int64  `json:"id"`
	Body         string `json:"body"`
	User         user   `json:"user"`
	URL          string `json:"html_url"`
	Path         string `json:"path"`
	Line         int    `json:"line"`
	OriginalLine int    `json:"original_line"`
	InReplyTo    int64  `json:"in_reply_to_id"`
	State        string `json:"state"` // reviews
	Updated      string `json:"updated_at"`
	Submitted    string `json:"submitted_at"` // reviews
}

// pages decodes `gh api --paginate`: one JSON array per page.
func pages(data []byte) ([]comment, error) {
	var out []comment
	for d := json.NewDecoder(bytes.NewReader(data)); ; {
		var page []comment
		if err := d.Decode(&page); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		out = append(out, page...)
	}
}

func hashID(prefix string, parts ...string) string {
	h := fnv.New64a()
	h.Write([]byte(strings.Join(parts, "\x00")))
	return prefix + strconv.FormatUint(h.Sum64(), 36)
}

// Fetch reads one PR. Any error means the result is not complete: merge nothing.
func Fetch(ctx context.Context, gh GH, repo, ghRepo string, n int) (PR, error) {
	out := PR{Keep: map[string]bool{}}
	b, err := gh(ctx, "pr", "view", strconv.Itoa(n), "--repo", ghRepo, "--json", "state,mergeable,headRefOid,baseRefName,url,statusCheckRollup")
	if err != nil {
		return out, fmt.Errorf("gh pr view %s#%d: %w", ghRepo, n, err)
	}
	var view struct {
		State, Mergeable, HeadRefOid, BaseRefName, URL string
		StatusCheckRollup                              []struct {
			Name, WorkflowName, Status, Conclusion, DetailsURL string // check run
			Context, State, TargetURL                          string // commit status
		}
	}
	if err := json.Unmarshal(b, &view); err != nil {
		return out, fmt.Errorf("gh pr view %s#%d: %w", ghRepo, n, err)
	}
	if view.State != "OPEN" {
		return out, nil
	}
	out.Open = true

	conflict := hashID("mc", repo)
	switch view.Mergeable {
	case "CONFLICTING":
		out.Items = append(out.Items, Item{ID: conflict, Kind: Conflict, Head: view.HeadRefOid, URL: view.URL,
			Body: "The PR has a merge conflict with " + view.BaseRefName + "."})
	case "UNKNOWN": // GitHub still computes it
		out.Keep[conflict] = true
	}

	for _, c := range view.StatusCheckRollup {
		name, link, result := c.Name, c.DetailsURL, c.Conclusion
		if c.Context != "" {
			name, link, result = c.Context, c.TargetURL, c.State
		} else if c.WorkflowName != "" {
			name = c.WorkflowName + " / " + c.Name
		}
		id := hashID("ck", repo, name)
		switch result {
		case "FAILURE", "ERROR", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
			out.Items = append(out.Items, Item{ID: id, Kind: Check, Author: name, Bot: true, URL: link, Head: view.HeadRefOid,
				Body: "The check " + name + " is red."})
		case "SUCCESS", "NEUTRAL", "SKIPPED":
		default: // queued, running, cancelled: no result
			out.Keep[id] = true
		}
	}

	for _, src := range []struct{ path, kind, id string }{
		{"pulls/%d/comments", Line, "rc"},
		{"issues/%d/comments", Comment, "ic"},
		{"pulls/%d/reviews", Review, "rv"},
	} {
		path := "repos/" + ghRepo + "/" + fmt.Sprintf(src.path, n)
		b, err := gh(ctx, "api", path, "--paginate")
		if err != nil {
			return out, fmt.Errorf("gh api %s: %w", path, err)
		}
		cs, err := pages(b)
		if err != nil {
			return out, fmt.Errorf("gh api %s: %w", path, err)
		}
		for _, c := range cs {
			body := strings.TrimSpace(c.Body)
			if own(body) || (src.kind != Review && body == "") {
				continue
			}
			if src.kind == Review {
				// an approval, an empty "commented" wrapper of line comments and an unsent draft ask nothing
				if c.State == "PENDING" || c.State == "DISMISSED" || (body == "" && c.State != "CHANGES_REQUESTED") {
					continue
				}
				if body == "" {
					body = "Requested changes."
				}
			}
			it := Item{ID: src.id + strconv.FormatInt(c.ID, 10), Kind: src.kind, Author: c.User.Login,
				Bot: c.User.Type == "Bot", Body: body, URL: c.URL, Version: c.Updated}
			if src.kind == Review {
				it.Version = c.Submitted
			}
			if src.kind == Line {
				it.Path, it.Line, it.Thread = c.Path, c.Line, c.ID
				if it.Line == 0 {
					it.Line = c.OriginalLine
				}
				if c.InReplyTo != 0 {
					it.Thread = c.InReplyTo
				}
			}
			out.Items = append(out.Items, it)
		}
	}
	for i := range out.Items {
		out.Items[i].Repo, out.Items[i].PR = repo, n
	}
	return out, nil
}

func own(body string) bool {
	for _, m := range ownMarkers {
		if strings.HasPrefix(body, m) {
			return true
		}
	}
	return false
}

// Merge takes one read of the PR of repo into the inbox. New items are open. An edited comment opens again.
// What is gone from GitHub (a deleted comment, a green check) goes. ci is false while the change runs: red
// checks and conflicts are then the runner's own work (gh-checks), so their items are left alone.
func (b *Inbox) Merge(repo string, pr PR, ci bool) {
	isCI := func(kind string) bool { return kind == Check || kind == Conflict }
	found := map[string]Item{}
	for _, it := range pr.Items {
		if ci || !isCI(it.Kind) {
			found[it.ID] = it
		}
	}
	var out []Item
	for _, old := range b.Items {
		it, ok := found[old.ID]
		delete(found, old.ID)
		switch {
		case old.Repo != repo:
		case !ok:
			if !(isCI(old.Kind) && (!ci || pr.Keep[old.ID])) {
				continue
			}
		case it.Version != old.Version:
			old = it
			old.Status = Open
		// sent to the builder and still red on a new commit: it did not help
		case isCI(it.Kind) && old.Status == Sent && it.Head != old.Head:
			old = it
			old.Status = Open
		case isCI(it.Kind) && old.Status != Sent:
			old.Head, old.URL, old.Body = it.Head, it.URL, it.Body
		}
		out = append(out, old)
	}
	for _, it := range pr.Items { // the order of GitHub, not of a map
		if n, ok := found[it.ID]; ok {
			n.Status = Open
			out = append(out, n)
			delete(found, it.ID)
		}
	}
	b.Items = out
}

// Post answers an item: in the thread of a line comment, else as a comment on the PR.
func Post(ctx context.Context, gh GH, ghRepo string, it Item, text string) error {
	if it.Kind == Check || it.Kind == Conflict {
		return fmt.Errorf("a %s has nobody to reply to", it.Kind)
	}
	body := ReplyMarker + "\n" + text
	var err error
	if it.Kind == Line {
		_, err = gh(ctx, "api", fmt.Sprintf("repos/%s/pulls/%d/comments/%d/replies", ghRepo, it.PR, it.Thread), "-f", "body="+body)
	} else {
		_, err = gh(ctx, "pr", "comment", strconv.Itoa(it.PR), "--repo", ghRepo, "--body", body)
	}
	return err
}

// Title is one line that says where an item comes from, for lists and messages.
func (it Item) Title() string {
	who := "@" + it.Author
	switch it.Kind {
	case Check:
		return "red check · " + it.Author
	case Conflict:
		return "merge conflict"
	case Line:
		return fmt.Sprintf("%s · %s:%d", who, it.Path, it.Line)
	case Review:
		return who + " · review"
	}
	return who + " · comment"
}
