// Package web is `factory web`: a local web page over the store. Like the TUI it has no state of its
// own: it reads the change folders, and actions run the factory CLI itself, detached (CONTRACTS section 10).
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ai-factorio/internal/config"
	cj "ai-factorio/internal/ctx"
	"ai-factorio/internal/inbox"
	"ai-factorio/internal/run"
	ui "ai-factorio/web"
)

// Server serves the API and the built page.
type Server struct {
	F      *config.Factory
	P      *config.Pipeline
	CLI    []string // argv that runs this factory with the same --store/--pipeline flags
	Lab    string   // the skill lab folder of this store (D47)
	Token  string   // the login: a page gets a cookie for it, every POST must carry it in X-Factory-Token
	Assets fs.FS    // the built page (web/dist); nil or without index.html serves a hint

	Host     string       // public host name behind a proxy; empty: none
	Terminal http.Handler // serves /terminal/; nil: off
}

// Options are the flags of `factory web`.
type Options struct {
	Addr     string
	Host     string // --host
	Terminal bool   // --terminal
}

// Run serves until an interrupt or SIGTERM.
func Run(f *config.Factory, p *config.Pipeline, cli []string, lab string, o Options) error {
	if o.Host != "" && (strings.ContainsAny(o.Host, "/: ") || loopbackHost(o.Host)) {
		return fmt.Errorf("web: --host is a public name only, for example factory.example.com, not %q", o.Host)
	}
	token, given, err := takeToken()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dist, _ := fs.Sub(ui.Dist, "dist")
	s := &Server{F: f, P: p, CLI: cli, Lab: lab, Token: token, Assets: dist, Host: o.Host}
	ln, err := net.Listen("tcp", o.Addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	if o.Terminal {
		h, done, err := startTerminal(ctx, f.Dir, cli[0])
		if err != nil {
			return err
		}
		s.Terminal = h
		defer func() { stop(); <-done }()
	}
	base := "http://" + ln.Addr().String()
	if o.Host != "" {
		base = "https://" + o.Host
	}
	if given {
		fmt.Printf("factory web: store %s\nopen %s/ and log in with your AI_FACTORIO_WEB_TOKEN\n", f.Dir, base)
	} else {
		fmt.Printf("factory web: store %s\nopen %s/?token=%s\n", f.Dir, base, token)
	}
	go s.watch()
	srv := &http.Server{Handler: s.Handler()}
	go func() { <-ctx.Done(); srv.Close() }()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// watch reads the open PRs once a minute. It is the CLI itself, as every action: a runner or an agent
// it needs does not end with the server.
func (s *Server) watch() {
	logPath := filepath.Join(s.F.Dir, "logs", "inbox.log")
	for ; ; time.Sleep(time.Minute) {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			continue
		}
		out, err := os.Create(logPath)
		if err != nil {
			continue
		}
		cmd := exec.Command(s.CLI[0], append([]string{"inbox"}, s.CLI[1:]...)...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		_ = cmd.Run() // the reason of a failure is in the log
		out.Close()
	}
}

// Handler is the whole HTTP surface. Only the built page and the login are open.
func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/store", s.store)
	api.HandleFunc("GET /api/changes", s.list)
	api.HandleFunc("GET /api/changes/{name}", s.detail)
	api.HandleFunc("GET /api/changes/{name}/log/{step}", s.log)
	api.HandleFunc("GET /api/changes/{name}/docs", s.docs)
	api.HandleFunc("GET /api/changes/{name}/docs/{file...}", s.doc)
	api.HandleFunc("GET /api/tickets", s.tickets)
	api.HandleFunc("GET /api/costs", s.costs)
	api.HandleFunc("GET /api/runs", s.runs)
	api.HandleFunc("GET /api/lab", s.lab)
	api.HandleFunc("GET /api/lab/reports/{file...}", s.labReport)
	api.HandleFunc("GET /api/stream", s.stream)
	api.HandleFunc("POST /api/changes/{name}/{verb}", s.action)
	api.HandleFunc("POST /api/start", s.start)
	api.HandleFunc("GET /api/session", s.session)

	mux := http.NewServeMux()
	mux.Handle("/api/", s.auth(api))
	mux.HandleFunc("POST /api/login", s.login)
	term := s.Terminal
	if term == nil {
		term = http.NotFoundHandler()
	}
	mux.Handle(terminalPath+"/", s.auth(term))
	mux.HandleFunc("/", s.page)
	return s.guard(mux)
}

// ── Reading the store ───────────────────────────────────────────────────────

type step struct {
	ID     string   `json:"id"`
	Unit   int      `json:"unit"`
	Kind   string   `json:"kind"`
	Repos  []string `json:"repos,omitempty"` // per-repo steps
	State  string   `json:"state"`           // pass | fail | running | pending | you
	Round  int      `json:"round"`
	Note   string   `json:"note,omitempty"` // verdict and summary of the last result
	Detail string   `json:"detail,omitempty"`
}

type summary struct {
	run.State
	Gone  bool        `json:"gone,omitempty"`
	Step  string      `json:"step"`  // steps of the cursor's unit, "+"-joined
	Marks []string    `json:"marks"` // one state per step, for the mini pipeline
	PRs   []string    `json:"prs"`   // GitHub URLs of its PRs
	Last  []run.Event `json:"last"`  // its newest events, for the home activity list

	Title  string    `json:"title"` // of the ticket
	Queued bool      `json:"queued,omitempty"`
	Laps   int       `json:"laps"`
	Since  time.Time `json:"since"` // when it began to wait or run in this step
	Inbox  int       `json:"inbox"` // PR items that wait for you
}

type detail struct {
	summary
	Steps  []step       `json:"steps"`
	Events []run.Event  `json:"events"`
	Runs   []stepRun    `json:"runs"` // hides State.Runs (the last round per step) in the JSON
	Doc    ticketDoc    `json:"doc"`
	Items  []inbox.Item `json:"items"`     // the open PR items
	BoxUSD float64      `json:"inbox_usd"` // what their triage cost
	BoxCr  float64      `json:"inbox_credits"`
}

func (s *Server) dir(name string) string { return filepath.Join(s.F.Dir, "changes", name) }

// load reads one change. name must be a plain folder name (it comes from a URL).
func (s *Server) load(name string) (*detail, error) {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return nil, fs.ErrNotExist
	}
	st, err := run.LoadState(s.dir(name))
	if err != nil || st.Size == config.StageQA { // stage runs are in the TUI only
		return nil, fs.ErrNotExist
	}
	d := &detail{summary: summary{State: *st}}
	// a running change whose runner process died shows as waiting "gone", as on the TUI board
	if st.Status == "running" && st.PID != 0 && !pidAlive(st.PID) {
		d.Gone, d.Status, d.Waiting = true, "waiting", "gone"
		d.Reason = fmt.Sprintf("The runner process (pid %d) is gone.", st.PID)
	}
	d.Steps = s.steps(&d.State)
	var at []string
	for _, k := range d.Steps {
		d.Marks = append(d.Marks, k.State)
		if k.Unit == d.Cursor {
			at = append(at, k.ID)
		}
	}
	d.Step = strings.Join(at, "+")
	if d.Step == "" {
		d.Step = "end"
	}
	d.PRs = []string{}
	for _, repo := range st.Repos {
		if n, gh := st.PR[repo], s.F.Repos[repo].GitHub; n > 0 && gh != "" {
			d.PRs = append(d.PRs, fmt.Sprintf("https://github.com/%s/pull/%d", gh, n))
		}
	}
	box, _ := inbox.Load(s.dir(name))
	d.Items, d.BoxUSD, d.BoxCr = []inbox.Item{}, box.CostUSD, box.Credits
	if d.Status != "done" {
		d.Items = append(d.Items, box.Open()...)
	}
	d.Inbox = len(d.Items)
	d.Events, _ = run.ReadEvents(s.dir(name))
	d.Last = d.Events[max(len(d.Events)-5, 0):]
	d.Runs, d.Laps = history(s.dir(name), d.Events, d.Status == "running")
	d.Queued = slices.ContainsFunc(d.Runs, func(r stepRun) bool { return r.Queued })
	d.Since = since(d.Status, d.Runs, d.Events, d.Updated)
	d.Doc = readTicket(filepath.Join(s.dir(name), "ticket.md"))
	d.Title = d.Doc.Title
	return d, nil
}

// steps is the pipeline of a change with the state of each step (the TUI's cards, simplified).
func (s *Server) steps(st *run.State) []step {
	var out []step
	for ui, u := range s.P.For(st.Size).Units {
		for _, ps := range u {
			k := step{ID: ps.ID, Unit: ui, Kind: ps.Kind, State: "pending"}
			repos := []string{""}
			if ps.Per == "repo" {
				repos, k.Repos = st.Repos, st.Repos
			}
			n := map[string]int{}
			for _, repo := range repos {
				name := cj.Name(ps.ID, repo)
				round := st.Runs[name]
				k.Round = max(k.Round, round)
				state := "pending"
				if round > 0 {
					if r, err := run.ReadResult(filepath.Join(s.dir(st.Change), "results", fmt.Sprintf("%s-r%d.json", name, round))); err == nil {
						state = map[bool]string{true: "pass", false: "fail"}[r.Verdict == "pass"]
						k.Note, k.Detail = r.Verdict+": "+r.Summary, r.Feedback
					} else if st.Status == "running" {
						state = "running"
					} else {
						state = "fail"
					}
				}
				n[state]++
			}
			switch {
			case n["running"] > 0:
				k.State = "running"
			case n["fail"] > 0:
				k.State = "fail"
			case n["pass"] == len(repos):
				k.State = "pass"
			}
			if ps.Kind == "human" && st.Status == "waiting" && st.Waiting == "human" && st.Cursor == ui {
				k.State = "you"
			}
			out = append(out, k)
		}
	}
	return out
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// store is the name of the store folder, without the path.
func (s *Server) store(w http.ResponseWriter, r *http.Request) {
	dir, err := filepath.Abs(s.F.Dir)
	if err != nil {
		dir = s.F.Dir
	}
	writeJSON(w, map[string]string{"name": filepath.Base(dir)})
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	ents, _ := os.ReadDir(filepath.Join(s.F.Dir, "changes"))
	out := []summary{}
	for _, e := range ents {
		if d, err := s.load(e.Name()); err == nil {
			out = append(out, d.summary)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	writeJSON(w, out)
}

func (s *Server) detail(w http.ResponseWriter, r *http.Request) {
	d, err := s.load(r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	price(d.Change, d.Events, d.Runs, s.statsRows())
	writeJSON(w, d)
}

// log is the tail of the agent output of one step's last round; ?repo= picks the repo of a per-repo step,
// ?round= an earlier round. A step that left the pipeline is served when the change ran it.
func (s *Server) log(w http.ResponseWriter, r *http.Request) {
	d, err := s.load(r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	id, repo := r.PathValue("step"), r.URL.Query().Get("repo")
	if repo != "" && !slices.Contains(d.Repos, repo) {
		http.NotFound(w, r)
		return
	}
	i := slices.IndexFunc(d.Steps, func(k step) bool { return k.ID == id })
	perRepo := i >= 0 && len(d.Steps[i].Repos) > 0
	if i >= 0 && !perRepo && repo != "" {
		http.NotFound(w, r)
		return
	}
	// ponytail: a multi-repo step that left the pipeline needs ?repo=; the first repo otherwise
	if repo == "" && len(d.Repos) > 0 && (perRepo || (i < 0 && d.State.Runs[id] == 0)) {
		repo = d.Repos[0]
	}
	name := cj.Name(id, repo)
	round := d.State.Runs[name]
	if i < 0 && (round == 0 || name != filepath.Base(name)) {
		http.NotFound(w, r)
		return
	}
	if q := r.URL.Query(); q.Has("round") {
		n, err := strconv.Atoi(q.Get("round"))
		if err != nil || n < 1 || n > round {
			http.Error(w, "log: no round "+q.Get("round"), http.StatusBadRequest)
			return
		}
		round = n
	}
	p := filepath.Join(s.dir(d.Change), "logs", fmt.Sprintf("%s-r%d.log", name, round))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	// ponytail: raw tail (agent JSON lines); move the TUI's agentLines to a shared package to render it readable
	_, _ = w.Write(tail(p, 64<<10))
}

func tail(path string, size int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return nil
	}
	off := max(i.Size()-size, 0)
	b := make([]byte, i.Size()-off)
	n, _ := f.ReadAt(b, off)
	b = b[:n]
	if i := bytes.IndexByte(b, '\n'); off > 0 && i >= 0 {
		b = b[i+1:] // drop the cut first line
	}
	return b
}

// docFiles lists the readable files of a change, in the TUI's docs order.
func (s *Server) docFiles(name string) []string {
	dir := s.dir(name)
	var out []string
	for _, f := range []string{"ticket.md", "intake.md", "checks.yaml", "proposal.md", "design.md", "tasks.md", "brief.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			out = append(out, f)
		}
	}
	for _, g := range []string{"*.md", "reviews/*.md"} {
		ms, _ := filepath.Glob(filepath.Join(dir, g))
		sort.Strings(ms)
		for _, p := range ms {
			if rel, _ := filepath.Rel(dir, p); !slices.Contains(out, rel) {
				out = append(out, rel)
			}
		}
	}
	return out
}

func (s *Server) docs(w http.ResponseWriter, r *http.Request) {
	d, err := s.load(r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, append([]string{}, s.docFiles(d.Change)...))
}

// doc serves one file of the list; anything not in the list (../, absolute paths) is 404.
func (s *Server) doc(w http.ResponseWriter, r *http.Request) {
	d, err := s.load(r.PathValue("name"))
	file := r.PathValue("file")
	if err != nil || !slices.Contains(s.docFiles(d.Change), file) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	http.ServeFile(w, r, filepath.Join(s.dir(d.Change), file))
}

// tickets are tickets/*.md that have no change yet: what start can take.
func (s *Server) tickets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.newTickets())
}

func (s *Server) newTickets() []string {
	started := map[string]bool{}
	ents, _ := os.ReadDir(filepath.Join(s.F.Dir, "changes"))
	for _, e := range ents {
		if st, err := run.LoadState(s.dir(e.Name())); err == nil {
			started[st.Ticket] = true
		}
	}
	g, _ := filepath.Glob(filepath.Join(s.F.Dir, "tickets", "*.md"))
	out := []string{}
	for _, p := range g {
		if id := strings.TrimSuffix(filepath.Base(p), ".md"); !started[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// stream sends `changed` with a change name when its state.json or events.jsonl changes; the page refetches.
// ponytail: one 1 s poll per open page, like the TUI; a shared watcher if many pages stay open.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprint(w, ": hello\n\n")
	fl.Flush()
	seen := s.stamps()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
		now := s.stamps()
		for name, v := range now {
			if seen[name] != v {
				fmt.Fprintf(w, "event: changed\ndata: %s\n\n", name)
			}
		}
		for name := range seen {
			if _, ok := now[name]; !ok {
				fmt.Fprintf(w, "event: changed\ndata: %s\n\n", name)
			}
		}
		fmt.Fprint(w, ": tick\n\n") // also finds a closed connection
		fl.Flush()
		seen = now
	}
}

// stamps is "<mtime>/<size>" of state.json and events.jsonl per change.
func (s *Server) stamps() map[string]string {
	out := map[string]string{}
	ents, _ := os.ReadDir(filepath.Join(s.F.Dir, "changes"))
	for _, e := range ents {
		var v string
		for _, f := range []string{"state.json", "events.jsonl", "inbox.json"} {
			if fi, err := os.Stat(filepath.Join(s.dir(e.Name()), f)); err == nil {
				v += fmt.Sprintf("%d/%d ", fi.ModTime().UnixNano(), fi.Size())
			}
		}
		if v != "" {
			out[e.Name()] = v
		}
	}
	return out
}

// ── Actions ─────────────────────────────────────────────────────────────────

type body struct {
	Note   string   `json:"note"`
	Answer string   `json:"answer"`
	From   string   `json:"from"`
	Step   string   `json:"step"`
	Why    string   `json:"why"`
	Ticket string   `json:"ticket"`
	Repos  []string `json:"repos"`
	Items  []string `json:"items"` // PR items of fix, reply, ignore
	Text   string   `json:"text"`  // the reply to post
}

func readBody(r *http.Request) (body, error) {
	var b body
	if r.ContentLength == 0 {
		return b, nil
	}
	err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&b)
	return b, err
}

// action is POST /api/changes/{name}/{verb}: the TUI's actions, as CLI args.
func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	d, err := s.load(r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := readBody(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	hasStep := func(id string) bool { return slices.ContainsFunc(d.Steps, func(k step) bool { return k.ID == id }) }
	verb, args := r.PathValue("verb"), []string{d.Change}
	switch verb {
	case "approve":
		args = append(args, "--note", b.Note)
	case "resume":
		args = append(args, "--answer", b.Answer)
	case "rerun":
		if !hasStep(b.From) {
			http.Error(w, "rerun: unknown step "+b.From, http.StatusBadRequest)
			return
		}
		verb, args = "resume", append(args, "--from", b.From, "--answer", b.Answer)
	case "accept":
		if !hasStep(b.Step) || b.Why == "" {
			http.Error(w, "accept: needs a step of the change and why", http.StatusBadRequest)
			return
		}
		args = append(args, b.Step, "--why", b.Why)
	case "stop":
	case "fix", "reply", "ignore":
		open := func(id string) bool {
			return slices.ContainsFunc(d.Items, func(it inbox.Item) bool { return it.ID == id })
		}
		if len(b.Items) == 0 || slices.ContainsFunc(b.Items, func(id string) bool { return !open(id) }) {
			http.Error(w, verb+": needs open PR items of the change", http.StatusBadRequest)
			return
		}
		args = append(args, "--items", strings.Join(b.Items, ","))
		switch verb {
		case "fix":
			if b.From != "" && !hasStep(b.From) {
				http.Error(w, "fix: unknown step "+b.From, http.StatusBadRequest)
				return
			}
			args = append(args, "--from", b.From, "--note", b.Note)
		case "reply":
			if len(b.Items) != 1 || strings.TrimSpace(b.Text) == "" {
				http.Error(w, "reply: one item and a text", http.StatusBadRequest)
				return
			}
			args = append(args, "--text", b.Text)
		}
	default:
		http.Error(w, "unknown action "+verb, http.StatusBadRequest)
		return
	}
	s.spawn(w, verb, args...)
}

// start is POST /api/start {ticket, repos}.
func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	b, err := readBody(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !slices.Contains(s.newTickets(), b.Ticket) {
		http.Error(w, "start: no new ticket "+b.Ticket, http.StatusBadRequest)
		return
	}
	args := []string{b.Ticket}
	for _, repo := range b.Repos {
		if _, ok := s.F.Repos[repo]; !ok {
			http.Error(w, "start: unknown repo "+repo, http.StatusBadRequest)
			return
		}
	}
	if len(b.Repos) > 0 {
		args = append(args, "--repos", strings.Join(b.Repos, ","))
	}
	s.spawn(w, "start", args...)
}

// spawn starts `factory <verb> <args>` detached, output to the store's logs/web-<verb>.log, like the
// TUI's run. The runner keeps going after the server stops; the page sees its progress in the files.
func (s *Server) spawn(w http.ResponseWriter, verb string, args ...string) {
	logPath := filepath.Join(s.F.Dir, "logs", "web-"+verb+".log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out, err := os.Create(logPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	argv := append(append([]string{s.CLI[0], verb}, s.CLI[1:]...), args...) // the command comes first
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // own session: stopping the server does not kill the runner
	if err := cmd.Start(); err != nil {
		out.Close()
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	go func() { _ = cmd.Wait(); out.Close() }() // reap it
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"started": verb + " " + args[0], "log": logPath})
}

// page serves the built SPA; unknown paths get index.html.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Assets == nil {
		http.Error(w, "web page not built: run make web, then make build", http.StatusNotFound)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		p = "index.html"
	}
	if fi, err := fs.Stat(s.Assets, p); err != nil || fi.IsDir() {
		p = "index.html"
	}
	if _, err := fs.Stat(s.Assets, "index.html"); err != nil {
		http.Error(w, "web page not built: run make web, then make build", http.StatusNotFound)
		return
	}
	http.ServeFileFS(w, r, s.Assets, p)
}
