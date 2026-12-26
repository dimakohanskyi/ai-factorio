package sandbox

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// An exploration conversation ("lead", D35) is a copilot session in the thinker sandbox. Each has a number,
// an optional label and a reserved ticket Id (so two conversations never pick the same Id). The list is
// <store>/explore.json; <store>/explore/<n>.lock holds the pid of the factory process that has it open.

// ExploreSession is one exploration conversation.
type ExploreSession struct {
	N       int       `json:"n"`
	Label   string    `json:"label,omitempty"`
	Ticket  string    `json:"ticket"`
	Started time.Time `json:"started"`
	Open    bool      `json:"-"` // a live factory process has it open in some terminal
}

func exploreFile(store string) string { return filepath.Join(store, "explore.json") }

func lockPath(store string, n int) string {
	return filepath.Join(store, "explore", strconv.Itoa(n)+".lock")
}

// lockHolder is the pid that has conversation n open, or 0.
func lockHolder(store string, n int) int { return pidIn(lockPath(store, n)) }

// pidIn is the live pid written in a lock file, or 0.
func pidIn(path string) int {
	b, _ := os.ReadFile(path)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		return pid
	}
	return 0
}

// Acquire marks conversation n as open by this process. It fails when another live process has it: a terminal,
// or a runner whose consult resumed it (D48).
// ponytail: check then write, not atomic; use flock if two runners ever ask in the same instant.
func Acquire(store string, n int) (release func(), err error) {
	if pid := lockHolder(store, n); pid != 0 && pid != os.Getpid() {
		return nil, fmt.Errorf("conversation %d is in use by another terminal or by a pipeline question (pid %d): retry later, pick another, or start a new one", n, pid)
	}
	if err := os.MkdirAll(filepath.Dir(lockPath(store, n)), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(lockPath(store, n), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		return nil, err
	}
	return func() { os.Remove(lockPath(store, n)) }, nil
}

// ListExplore reads the conversations of a store, oldest first. A missing file is an empty list.
func ListExplore(store string) ([]ExploreSession, error) {
	b, err := os.ReadFile(exploreFile(store))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw struct {
		Sessions []ExploreSession `json:"sessions"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", exploreFile(store), err)
	}
	for i := range raw.Sessions {
		raw.Sessions[i].Open = lockHolder(store, raw.Sessions[i].N) != 0
	}
	return raw.Sessions, nil
}

func saveExplore(store string, ss []ExploreSession) error {
	b, err := json.MarshalIndent(map[string]any{"sessions": ss}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(exploreFile(store), append(b, '\n'), 0o644)
}

// NextTicketID is the next free ticket Id <prefix>-<n>: after every file in tickets/ and every Id reserved by a
// conversation. prefix is factory.yaml prefix:, empty means T.
func NextTicketID(store, prefix string) string {
	prefix = cmp.Or(prefix, "T")
	num := regexp.MustCompile("^" + regexp.QuoteMeta(prefix) + `-(\d+)$`)
	n := 0
	see := func(id string) {
		if s := num.FindStringSubmatch(id); s != nil {
			k, _ := strconv.Atoi(s[1])
			n = max(n, k)
		}
	}
	g, _ := filepath.Glob(filepath.Join(store, "tickets", prefix+"-*.md"))
	for _, p := range g {
		see(strings.TrimSuffix(filepath.Base(p), ".md"))
	}
	ss, _ := ListExplore(store)
	for _, s := range ss {
		see(s.Ticket)
	}
	return prefix + "-" + strconv.Itoa(n+1)
}

// exploreKey is the copilot session key of conversation n.
func exploreKey(n int) string { return "explore/" + strconv.Itoa(n) }

// ConsultSessionKey is the own session of the consults of conversation n for one change. It is used when conversation n
// is in use and the agent cannot fork (copilot): the consult then reads the history of n and never writes to it.
// Per change: tickets of one conversation can run, and ask, at the same time (D48).
func ConsultSessionKey(n int, change string) string {
	return "consult/" + strconv.Itoa(n) + "/" + change
}

// exploreHistory is the file, in the sandbox, that holds the history of session sid.
func exploreHistory(agent, sid string) string {
	if agent == "claude" {
		return exploreSessionPath(agent, sid)
	}
	return exploreSessionPath(agent, sid) + "/events.jsonl"
}

// exploreFirst is the first message of a conversation. AGENTS.md of the store is the role file.
func exploreFirst(s ExploreSession) string {
	m := "Read /store/AGENTS.md and follow it. You run in a sandbox: the store is at /store (only /store/tickets is writable), the repos are at /repos/<name>, read only." +
		" Your ticket is " + s.Ticket + ": write it to /store/tickets/" + s.Ticket + ".md." +
		" If the work needs more than one ticket, name the others " + s.Ticket + "-2, " + s.Ticket + "-3 and so on. Use no other Ids."
	if s.Label != "" {
		m += " The topic of this conversation: " + s.Label + "."
	}
	return m
}

// exploreArgs is the `sbx run` command line. copilot --session-id creates the session or resumes it, and -i sends
// the first message. claude --session-id only creates, --resume resumes, and its first message is the positional prompt.
// The first message is sent only to a session that does not exist yet, or a resume would send it again.
func exploreArgs(agent, name, sid, model, first string, resume bool) []string {
	a := []string{"run", "--name", name, "-w", "/store", "--"}
	if agent == "claude" {
		if resume {
			a = append(a, "--resume", sid)
		} else {
			a = append(a, "--session-id", sid)
		}
	} else {
		a = append(a, "--session-id", sid)
	}
	if model != "" {
		a = append(a, "--model", model)
	}
	if !resume {
		if agent == "claude" {
			a = append(a, first)
		} else {
			a = append(a, "-i", first)
		}
	}
	return a
}

// exploreSessionPath is where the agent keeps session sid in the sandbox, to tell a resume from a new chat.
// claude names the project folder after the working directory /store.
func exploreSessionPath(agent, sid string) string {
	if agent == "claude" {
		return "/home/agent/.claude/projects/-store/" + sid + ".jsonl"
	}
	return "/home/agent/.copilot/session-state/" + sid
}

// ExploreOpts: New starts a conversation (with Label), else Session n resumes, else the latest resumes.
type ExploreOpts struct {
	Model   string
	Label   string
	New     bool
	Session int
}

// RunExplore runs one interactive conversation in the thinker sandbox, on this terminal, until the agent exits.
// It creates the sandbox if needed (a few minutes, once per store).
func RunExplore(ctx context.Context, o ExploreOpts) error {
	store := Host.Store
	ss, err := ListExplore(store)
	if err != nil {
		return err
	}
	var s ExploreSession
	fresh := o.New || len(ss) == 0
	if fresh {
		n := 1
		for _, x := range ss {
			n = max(n, x.N+1)
		}
		s = ExploreSession{N: n, Label: strings.TrimSpace(o.Label), Ticket: NextTicketID(store, Host.Prefix), Started: time.Now().Truncate(time.Second)}
	} else {
		s = ss[len(ss)-1]
		if o.Session > 0 {
			found := false
			for _, x := range ss {
				if x.N == o.Session {
					s, found = x, true
				}
			}
			if !found {
				return fmt.Errorf("no conversation %d", o.Session)
			}
		}
	}
	release, err := Acquire(store, s.N) // before the slow sandbox setup, so two terminals cannot both take it
	if err != nil {
		return err
	}
	defer release()
	if fresh {
		if err := saveExplore(store, append(ss, s)); err != nil {
			return err
		}
	}
	name, err := ensure(ctx, "thinker")
	if err != nil {
		return err
	}
	sid := sessionID(name, exploreKey(s.N))
	agent := BoxAgent("thinker")
	code, err := sbx(ctx, nil, "exec", name, "test", "-e", exploreSessionPath(agent, sid))
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Conversation %d, ticket %s.\n", s.N, s.Ticket)
	cmd := exec.CommandContext(ctx, "sbx", exploreArgs(agent, name, sid, o.Model, exploreFirst(s), code == 0)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// ExploreSessionKey is the Step.Session of conversation n: Run resolves it to the same session id as RunExplore.
func ExploreSessionKey(n int) string { return exploreKey(n) }

// extraTicket is the Id of a further ticket of one conversation: T-19-2 belongs to the conversation of T-19 (D48).
var extraTicket = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]*-\d+)-\d+$`)

// ExploreFor is the conversation that owns ticket.
func ExploreFor(store, ticket string) (n int, ok bool) {
	if m := extraTicket.FindStringSubmatch(ticket); m != nil {
		ticket = m[1]
	}
	ss, _ := ListExplore(store)
	for _, s := range ss {
		if s.Ticket == ticket {
			return s.N, true
		}
	}
	return 0, false
}

// LockHeld says whether another live process has conversation n open.
func LockHeld(store string, n int) bool {
	pid := lockHolder(store, n)
	return pid != 0 && pid != os.Getpid()
}
