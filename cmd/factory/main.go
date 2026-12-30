// Command factory drives ai-factorio. Contract: CONTRACTS.md section 10.
package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"ai-factorio/internal/config"
	"ai-factorio/internal/run"
	"ai-factorio/internal/sandbox"
	"ai-factorio/internal/tui"
	"ai-factorio/internal/web"
)

const usage = `usage:
  factory stats [import]   cost and model statistics of all stores; import reads the old agent logs
  factory init <name> --repo <path> [--agent claude|copilot] [--prefix APP]
                           create a store in stores/<name>
  factory start <ticket-id> [--change <name>] [--repos a,b]
  factory status [<change>]
  factory approve <change> [--note ..]
  factory resume <change> [--from <step>] [--answer ..]
  factory stop <change>
  factory finish <change> --why ..  mark it done now, for example when its PR is merged
  factory accept <change> <step> --why ..
  factory inbox [<change>]         read the open PRs: comments, reviews, red checks (web and tui do it each minute)
  factory fix <change> --items id,.. [--note ..] [--from <step>]   send PR items back to the builder
  factory reply <change> --items id --text ..   answer a PR item on GitHub
  factory ignore <change> --items id,..
  factory stage                    merged work that waits for a check on stage
  factory stage check <id>..       is it on stage now?
  factory stage add <PR link>      add a PR, for example of a teammate
  factory stage run <id>.. [--anyway] [--answer ..]   check it on stage; --anyway when the version cannot be read
  factory stage skip <id>..        take it out of the list
  factory ctx <change> [<repo>]
  factory try <skill> --change <c> [--repo r]
  factory explore [--new [--label ..]] [--session <n>]
  factory lab                      try experimental skills (lab/<store>/) on this store's repos, in their own sandbox
  factory prune                    free docker space in this store's sandboxes (also runs when a change is done)
  factory tui
  factory web [--addr 127.0.0.1:7070] [--host factory.example.com] [--terminal]
                                   web page over the store; --terminal adds a shell on this machine (needs ttyd and tmux)
global flags (any position): --store <name|path>  --mode <name>  --pipeline <path>  --fake-agent`

func main() {
	if err := run1(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "factory:", err)
		os.Exit(1)
	}
}

func run1(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("the command comes first\n%s", usage)
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	store := fs.String("store", "", "store name or folder (default: $AI_FACTORIO_STORE, else found in the configured stores)")
	pipeline := fs.String("pipeline", "", "pipeline.yaml (default: the one in the factory source tree)")
	mode := fs.String("mode", "", "mode from factory.yaml modes: (default $AI_FACTORIO_MODE, else mode: in the file)")
	fake := fs.Bool("fake-agent", false, "write canned results instead of running agents")
	change := fs.String("change", "", "change name")
	repos := fs.String("repos", "", "comma-separated target repos")
	repo := fs.String("repo", "", "target repo; init: the folder of your checkout")
	agent := fs.String("agent", "", "init: claude or copilot")
	prefix := fs.String("prefix", "", "init: ticket prefix")
	note := fs.String("note", "", "note for the next agent step")
	from := fs.String("from", "", "restart at this step")
	answer := fs.String("answer", "", "answer for the next agent step")
	anyway := fs.Bool("anyway", false, "stage run: also items whose stage version cannot be read")
	why := fs.String("why", "", "why you accept a failing step as pass")
	items := fs.String("items", "", "fix, reply, ignore: ids of PR items")
	text := fs.String("text", "", "reply: the text to post")
	fresh := fs.Bool("new", false, "explore: start a new conversation")
	label := fs.String("label", "", "explore: topic of a new conversation")
	addr := fs.String("addr", "127.0.0.1:7070", "web: listen address")
	host := fs.String("host", "", "web: public host name, when an HTTPS proxy is in front")
	terminal := fs.Bool("terminal", false, "web: a shell on this machine in the page")
	session := fs.Int("session", 0, "explore: resume this conversation (default: the latest)")
	pos, err := parseAnywhere(fs, args[1:])
	if err != nil {
		return err
	}
	arg := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}

	if cmd == "init" { // before the store choice: it makes a new one
		if arg(0) == "" || *repo == "" {
			return fmt.Errorf("init: give <name> and --repo <path>\n%s", usage)
		}
		return initStore(os.Stdin, os.Stdout, initOpts{Name: arg(0), Repo: *repo, Agent: *agent, Prefix: *prefix})
	}
	asked := *store // --store as typed, before the defaults
	if cmd != "stats" {
		key := arg(0)
		if cmd == "try" {
			key = *change
		}
		s, err := resolveStore(cmd, *store, key)
		if err != nil {
			return err
		}
		*store = s
	}
	if *pipeline == "" {
		*pipeline = defaultPipeline()
		if sp := filepath.Join(*store, "pipeline.yaml"); fileExists(sp) { // a store can have its own pipeline, e.g. another agent per sandbox
			*pipeline = sp
		}
	}
	if cmd == "stats" { // before the store loads: the database holds all stores
		if asked != "" {
			s, err := resolveStore(cmd, asked, "")
			if err != nil {
				return err
			}
			asked = s
		}
		return showStats(asked, arg(0))
	}
	m := *mode
	name := arg(0) // the change a command works on keeps the mode it started in: its sandboxes and sessions belong to that mode
	if cmd == "try" {
		name = *change
	}
	if name != "" && cmd != "start" && cmd != "explore" {
		if sm := run.SavedMode(*store, name); sm != "" {
			m = sm
		}
	}
	if cmd == "tui" && m == "" && config.Getenv("MODE") == "" {
		m = config.LastMode(*store)
	}
	f, err := config.LoadFactoryMode(*store, m)
	if err != nil {
		return err
	}
	for key, sb := range f.Sandboxes { // before the pipeline: its check reads the sandbox agents
		if err := sandbox.Configure(key, sb.Agent, sb.CPUs, sb.Memory); err != nil {
			return fmt.Errorf("factory.yaml: %w", err)
		}
	}
	p, err := config.LoadPipeline(*pipeline)
	if err != nil {
		return err
	}
	sandbox.NamePrefix = sandbox.PrefixFor(f.Dir, f.ModeName) // one set of sandboxes per store: their mounts are fixed at creation
	sandbox.Host.Store, sandbox.Host.Skillsets, sandbox.Host.Prefix = f.Dir, f.Skillsets, f.Prefix
	sandbox.Host.MCP, sandbox.Host.Network, sandbox.Host.Setup = f.MCP, f.Network, f.Setup
	sandbox.Host.Repos = map[string]sandbox.Repo{}
	for name, rp := range f.Repos {
		sandbox.Host.Repos[name] = sandbox.Repo{Path: f.RepoPath(name), GitHub: rp.GitHub, Base: rp.Base}
	}
	r := run.New(f, p, run.DefaultHooks(*fake, f))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch cmd { // planning and explore agents read the local checkouts, so bring them up to date first
	case "start", "resume", "approve", "fix", "explore", "lab":
		if !*fake {
			if err := syncRepos(ctx, sandbox.Host.Repos); err != nil {
				return err
			}
		}
	}

	need := func(what string) error {
		if arg(0) == "" {
			return fmt.Errorf("%s: missing <%s>\n%s", cmd, what, usage)
		}
		return nil
	}
	var ids []string
	if *items != "" {
		ids = strings.Split(*items, ",")
	}
	self := func() ([]string, error) { // this program with the same store and settings
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cli := []string{exe, "--store", f.Dir, "--pipeline", *pipeline}
		if f.ModeName != "" {
			cli = append(cli, "--mode", f.ModeName)
		}
		if *fake {
			cli = append(cli, "--fake-agent")
		}
		return cli, nil
	}
	switch cmd {
	case "inbox":
		err := r.Watch(ctx, arg(0))
		if arg(0) != "" {
			s, terr := r.InboxText(arg(0))
			fmt.Print(s)
			err = errors.Join(err, terr)
		}
		return err
	case "fix":
		if err := need("change"); err != nil {
			return err
		}
		return r.Fix(ctx, arg(0), ids, *from, *note)
	case "reply":
		if err := need("change"); err != nil {
			return err
		}
		return r.Reply(ctx, arg(0), ids, *text)
	case "ignore":
		if err := need("change"); err != nil {
			return err
		}
		return r.Ignore(arg(0), ids)
	case "stage":
		if arg(0) == "run" && arg(1) != "" {
			cli, err := self()
			if err != nil {
				return err
			}
			return stageRun(ctx, r, cli, pos[1:], *anyway, *answer)
		}
		if arg(0) == "go" && arg(1) != "" { // one item of `stage run`, which checked it
			return r.StageGo(ctx, arg(1), *answer)
		}
		return stageCmd(ctx, r, pos)
	case "start":
		if err := need("ticket-id"); err != nil {
			return err
		}
		var rs []string
		if *repos != "" {
			rs = strings.Split(*repos, ",")
		}
		return r.Start(ctx, arg(0), *change, rs)
	case "status":
		s, err := r.Status(arg(0))
		fmt.Print(s)
		return err
	case "approve":
		if err := need("change"); err != nil {
			return err
		}
		return r.Approve(ctx, arg(0), *note)
	case "resume":
		if err := need("change"); err != nil {
			return err
		}
		return r.Resume(ctx, arg(0), *from, *answer)
	case "stop":
		if err := need("change"); err != nil {
			return err
		}
		return r.Stop(arg(0))
	case "finish":
		if err := need("change"); err != nil {
			return err
		}
		return r.Finish(ctx, arg(0), *why)
	case "accept":
		if arg(1) == "" {
			return fmt.Errorf("accept: missing <change> <step>\n%s", usage)
		}
		return r.Accept(ctx, arg(0), arg(1), *why)
	case "ctx":
		if err := need("change"); err != nil {
			return err
		}
		b, err := r.Ctx(arg(0), arg(1))
		if err == nil {
			fmt.Println(string(b))
		}
		return err
	case "try":
		if err := need("skill"); err != nil {
			return err
		}
		if *change == "" {
			return fmt.Errorf("try: --change is required")
		}
		res, err := r.Try(ctx, arg(0), *change, *repo)
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))
		return nil
	case "explore":
		// interactive: an agent in the thinker sandbox talks with you and writes tickets/<Id>.md (D35)
		return sandbox.RunExplore(ctx, sandbox.ExploreOpts{Model: f.Agents[sandbox.BoxAgent("thinker")].Model, Label: *label, New: *fresh, Session: *session})
	case "lab":
		return sandbox.RunLab(ctx, labDir(f.Dir), f.Agents[sandbox.BoxAgent("lab")].Model)
	case "prune":
		return sandbox.Prune(ctx, os.Stdout)
	case "tui", "web":
		cli, err := self()
		if err != nil {
			return err
		}
		if cmd == "web" {
			return web.Run(f, p, cli, labDir(f.Dir), web.Options{Addr: *addr, Host: *host, Terminal: *terminal})
		}
		return tui.Run(f, p, cli)
	}
	return fmt.Errorf("unknown command %q\n%s", cmd, usage)
}

// stageRun checks the picked items, then runs each one that is on stage in its own process: `factory stop` of one
// and a crash of one leave the others alone.
func stageRun(ctx context.Context, r *run.Runner, cli, ids []string, anyway bool, answer string) error {
	if answer != "" && len(ids) != 1 {
		return errors.New("stage run: --answer is for one item")
	}
	items, ready, err := r.StagePrepare(ctx, ids, anyway)
	if err != nil {
		return err
	}
	for _, it := range items {
		fmt.Printf("%s: %s\n", it.ID, it.Check.Text)
	}
	fmt.Printf("%d started, %d not started\n", len(ready), len(items)-len(ready))
	if len(ready) > 1 && !slices.Contains(cli, "--fake-agent") {
		// make the sandbox once, before several processes want it
		if code, err := r.H.Exec(ctx, "checker", "", "true", filepath.Join(r.F.Dir, "logs", "stage.log")); err != nil || code != 0 {
			return fmt.Errorf("checker sandbox: exit %d %v", code, err)
		}
	}
	errs := make([]error, len(ready))
	var wg sync.WaitGroup
	for i, id := range ready {
		args := append([]string{"stage", "go", id}, cli[1:]...)
		if answer != "" {
			args = append(args, "--answer", answer)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := exec.CommandContext(ctx, cli[0], args...)
			c.Cancel = func() error { return c.Process.Signal(os.Interrupt) } // it saves its state and stops its agent
			c.WaitDelay = 30 * time.Second
			out, err := c.CombinedOutput()
			fmt.Printf("\n%s\n%s", id, out)
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", id, err)
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

func stageCmd(ctx context.Context, r *run.Runner, pos []string) error {
	if len(pos) == 0 {
		s, err := r.StageText()
		fmt.Print(s)
		return err
	}
	if len(pos) < 2 {
		return fmt.Errorf("stage %s: name at least one item\n%s", pos[0], usage)
	}
	switch pos[0] {
	case "add":
		var errs []error
		for _, link := range pos[1:] {
			errs = append(errs, r.StageAdd(ctx, link))
		}
		return errors.Join(errs...)
	case "skip":
		return r.StageSkip(pos[1:])
	case "check":
		items, err := r.StageCheck(ctx, pos[1:])
		for _, it := range items {
			fmt.Printf("%s: %s\n%s\n", it.ID, it.Check.State, it.Check.Text)
		}
		return err
	}
	return fmt.Errorf("stage: unknown command %q\n%s", pos[0], usage)
}

// syncIdle is how long git may print nothing before its pull counts as hung. It is not a limit on the whole pull:
// a big repo or a slow line keeps reporting progress and keeps running.
var syncIdle = 30 * time.Second

const (
	syncParallel = 16 // pulls at the same time
	syncTries    = 2
)

// syncRepos fast-forwards each checkout that has a GitHub repo to origin/<base>. It never merges or rebases.
// The repos are pulled at the same time, and the error names every repo that failed.
func syncRepos(ctx context.Context, repos map[string]sandbox.Repo) error {
	names := slices.Sorted(maps.Keys(repos))
	errs := make([]error, len(names))
	slots := make(chan struct{}, syncParallel)
	var wg sync.WaitGroup
	for i, name := range names {
		if repos[name].GitHub == "" {
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			errs[i] = syncRepo(ctx, name, repos[name])
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

func syncRepo(ctx context.Context, name string, r sandbox.Repo) error {
	base := cmp.Or(r.Base, "main")
	git := func(args ...string) (string, error) {
		out, err := runIdle(ctx, syncIdle, "git", append([]string{"-C", r.Path}, args...)...)
		if err != nil {
			err = fmt.Errorf("sync %s: git %s: %w: %s", name, args[0], err, out)
		}
		return out, err
	}
	branch, err := git("branch", "--show-current")
	if err != nil {
		return err
	}
	if branch != base { // a pull here would move another branch
		return fmt.Errorf("sync %s: checkout %s is on %q, not %q", name, r.Path, branch, base)
	}
	for try := 1; ; try++ {
		// --progress: without a terminal git is silent while it downloads, and would look hung
		if _, err = git("pull", "--progress", "--ff-only", "origin", base); err == nil || try == syncTries || ctx.Err() != nil {
			return err
		}
	}
}

// runIdle runs a command and returns its output. It stops the command and its children when they print
// nothing for idle.
func runIdle(ctx context.Context, idle time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(idle, func() { cancel(fmt.Errorf("no output for %s", idle)) })
	defer timer.Stop()

	c := exec.CommandContext(ctx, name, args...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0") // fail, never hang on a password prompt
	out := &idleBuffer{timer: timer, idle: idle}
	c.Stdout, c.Stderr = out, out // one writer for both: exec then never writes to it from two goroutines
	// git starts helpers (git-remote-https) that hold the output open: stop the whole group
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = time.Second

	err := c.Run()
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return out.text(), err
}

// idleBuffer collects output and restarts the idle timer at each write.
type idleBuffer struct {
	b     bytes.Buffer
	timer *time.Timer
	idle  time.Duration
}

func (w *idleBuffer) Write(p []byte) (int, error) {
	w.timer.Reset(w.idle)
	return w.b.Write(p)
}

// text is the output without the progress updates that a later "\r" overwrote.
func (w *idleBuffer) text() string {
	lines := strings.Split(strings.TrimSpace(w.b.String()), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		lines[i] = l[strings.LastIndex(l, "\r")+1:]
	}
	return strings.Join(lines, "\n")
}

// parseAnywhere lets flags come before, between or after positional args.
func parseAnywhere(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// labDir is lab/<store folder name>/ next to pipeline.yaml in the factory source tree, whatever --pipeline says.
// It is outside the store, because pipeline agents can read the store.
// ponytail: two store folders with the same name share a lab; add a path hash if that occurs.
func labDir(store string) string {
	return filepath.Join(filepath.Dir(defaultPipeline()), "lab", filepath.Base(store))
}

// defaultPipeline is pipeline.yaml of the factory source tree.
func defaultPipeline() string { return filepath.Join(config.Root, "pipeline.yaml") }
