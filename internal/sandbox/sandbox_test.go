package sandbox

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAgentArgs(t *testing.T) {
	sid := sessionID("ai-factorio-builder", "c/apply/r/r1")
	cases := []struct {
		s      Step
		resume bool
		want   string
	}{
		{Step{Agent: "claude", Prompt: "P", BudgetUSD: 5, Model: "opus"}, false,
			"claude -p P --output-format stream-json --verbose --dangerously-skip-permissions --session-id " + sid + " --max-budget-usd 5 --model opus"},
		{Step{Agent: "claude", Prompt: "P"}, true,
			"claude -p P --output-format stream-json --verbose --dangerously-skip-permissions --resume " + sid},
		{Step{Agent: "copilot", Prompt: "P", BudgetCredits: 50, Model: "gpt"}, false,
			"copilot -p P --output-format json --yolo --session-id " + sid + " --max-ai-credits 50 --model gpt"},
	}
	for _, c := range cases {
		a, err := agentArgs(c.s, sid, c.resume)
		if err != nil || strings.Join(a, " ") != c.want {
			t.Errorf("got %q, %v\nwant %q", strings.Join(a, " "), err, c.want)
		}
	}
	if _, err := agentArgs(Step{Agent: "copilot", BudgetCredits: 5}, sid, false); err == nil {
		t.Error("copilot below 30 credits: want error")
	}
	if _, err := agentArgs(Step{Agent: "codex"}, sid, false); err == nil {
		t.Error("codex: want error")
	}
	if sid != sessionID("ai-factorio-builder", "c/apply/r/r1") || sid == sessionID("ai-factorio-builder", "c/apply/r/r2") || len(sid) != 36 {
		t.Errorf("session id not stable or not distinct: %s", sid)
	}
}

func TestParseCost(t *testing.T) {
	for _, c := range []struct {
		agent, file  string
		usd, credits float64
	}{
		{"claude", "claude-stream.jsonl", 0.1364324, 0},
		{"copilot", "copilot.jsonl", 0, 3.077125},
	} {
		b, err := os.ReadFile(filepath.Join("testdata", c.file))
		if err != nil {
			t.Fatal(err)
		}
		usd, cr := parseCost(c.agent, b)
		if math.Abs(usd-c.usd) > 1e-9 || math.Abs(cr-c.credits) > 1e-9 {
			t.Errorf("%s: got %v USD %v credits, want %v %v", c.agent, usd, cr, c.usd, c.credits)
		}
	}
}

func TestExploreArgs(t *testing.T) {
	if sessionID("b", exploreKey(1)) == sessionID("b", exploreKey(2)) {
		t.Error("two conversations share a session id")
	}
	first := exploreFirst(ExploreSession{N: 1, Ticket: "T-5", Label: "address tags"})
	if !strings.Contains(first, "Your ticket is T-5") || !strings.Contains(first, "/store/tickets/T-5.md") || !strings.Contains(first, "address tags") || !strings.Contains(first, "T-5-2") {
		t.Errorf("first message: %s", first)
	}
	fresh := strings.Join(exploreArgs("copilot", "ai-factorio-thinker", "SID", "fusion", "FIRST", false), " ")
	want := "run --name ai-factorio-thinker -w /store -- --session-id SID --model fusion -i FIRST"
	if fresh != want {
		t.Errorf("new session:\n got %s\nwant %s", fresh, want)
	}
	if got := strings.Join(exploreArgs("copilot", "ai-factorio-thinker", "SID", "", "FIRST", true), " "); got != "run --name ai-factorio-thinker -w /store -- --session-id SID" {
		t.Errorf("resume must not send the first message again: %s", got)
	}
}

func TestExploreArgsClaude(t *testing.T) {
	j := func(resume bool) string {
		return strings.Join(exploreArgs("claude", "ai-factorio-thinker", "SID", "m", "FIRST", resume), " ")
	}
	if got, want := j(false), "run --name ai-factorio-thinker -w /store -- --session-id SID --model m FIRST"; got != want {
		t.Errorf("new:\n got %s\nwant %s", got, want)
	}
	if got, want := j(true), "run --name ai-factorio-thinker -w /store -- --resume SID --model m"; got != want {
		t.Errorf("resume:\n got %s\nwant %s", got, want)
	}
}

func TestCreateArgsTickets(t *testing.T) {
	Host.Store, Host.Skillsets, Host.Repos = "/s", "/k", nil
	defer func() { Host.Store, Host.Skillsets = "", "" }()
	for key, want := range map[string]bool{"thinker": true, "builder": false, "checker": false} {
		if got := slices.Contains(createArgs("x", boxes[key]), "/s/tickets:/store/tickets"); got != want {
			t.Errorf("%s: tickets rw = %v, want %v", key, got, want)
		}
	}
}

func TestCreateArgsMCP(t *testing.T) {
	Host.Store, Host.Skillsets, Host.Repos = "/s", "/k", nil
	Host.MCP = map[string][]string{"linear": {"thinker"}, "datadog": {"thinker", "checker"}, "office": {"thinker"}}
	defer func() { Host.Store, Host.Skillsets, Host.MCP = "", "", nil }()
	// office is a normal server: only the sandboxes that factory.yaml names get it
	for key, want := range map[string]string{"thinker": "datadog,linear,office", "builder": "none", "checker": "datadog", "lab": "none"} {
		a := createArgs("x", boxes[key])
		if i := slices.Index(a, "--static-mcp"); a[i+1] != want {
			t.Errorf("%s: mcp %s, want %s", key, a[i+1], want)
		}
	}
	if !hasServer("NAME  TRANSPORT\noffice  remote http\n", "office") || hasServer("NAME\nbackoffice x\n", "office") {
		t.Error("hasServer")
	}
}

func TestCreateArgs(t *testing.T) {
	Host.Store, Host.Skillsets = "/s", "/k"
	Host.Repos = map[string]Repo{"m": {Path: "/r/m"}}
	defer func() { Host.Store, Host.Skillsets, Host.Repos = "", "", nil }()
	a := createArgs("ai-factorio-builder", boxes["builder"])
	if a[1] != "copilot" {
		t.Errorf("builder image = %s, want copilot", a[1])
	}
	for _, w := range []string{"/s/changes:/store/changes", "/s:/store:ro", "/k:/skillsets:ro", "/r/m:/repos/m:ro"} {
		if !slices.Contains(a, w) {
			t.Errorf("mount %s missing in %v", w, a)
		}
	}

	Host.Lab = "/f/lab"
	defer func() { Host.Lab = "" }()
	a = createArgs("ai-factorio-lab", boxes["lab"])
	for _, w := range []string{"off", "none", "/f/lab", "/s:/store:ro", "/r/m:/repos/m:ro"} {
		if !slices.Contains(a, w) {
			t.Errorf("lab: %s missing in %v", w, a)
		}
	}
	for _, w := range []string{"/s/changes:/store/changes", "/k:/skillsets:ro"} {
		if slices.Contains(a, w) {
			t.Errorf("lab: must not mount %s: %v", w, a)
		}
	}
}

func TestCreateDiskSize(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = create ] && [ \"$DOCKER_SANDBOXES_DOCKER_SIZE\" = \"$EXPECTED_DISK\" ]\n"
	if err := os.WriteFile(filepath.Join(dir, "sbx"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("DOCKER_SANDBOXES_DOCKER_SIZE", "inherited")
	for key, want := range map[string]string{"builder": "15g", "checker": "20g", "thinker": "inherited"} {
		t.Setenv("EXPECTED_DISK", want)
		if err := sbxCreate(context.Background(), key, boxes[key]); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}

// fakeSbx puts a `sbx` on PATH that logs each call, one argument per <>, and returns the log reader.
func fakeSbx(t *testing.T, extra string) func() string {
	dir := t.TempDir()
	log := filepath.Join(dir, "sbx.log")
	script := "#!/bin/sh\nprintf '<%s>' \"$@\" >> \"$SBX_LOG\"; echo >> \"$SBX_LOG\"\n" + extra + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sbx"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SBX_LOG", log)
	return func() string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		os.Remove(log)
		return string(b)
	}
}

func TestSetupProjectSettings(t *testing.T) {
	read := fakeSbx(t, "")
	const cmds = "echo \"a b\" 'c'\necho $HOME"
	defer func() { Host.Network, Host.Setup = nil, nil }()
	for _, with := range []bool{true, false} {
		Host.Network, Host.Setup = nil, nil
		if with {
			Host.Network = map[string][]string{"builder": {"api.example.com:443"}}
			Host.Setup = map[string]string{"builder": cmds}
		}
		for _, key := range []string{"builder", "checker", "thinker", "lab"} {
			if err := setup(context.Background(), key, key, boxes[key]); err != nil {
				t.Fatal(err)
			}
			got := read()
			rule := "<policy><allow><network><--sandbox><" + key + "><api.example.com:443>\n"
			run := "<exec><-u><root><" + key + "><bash><-euo><pipefail><-c><" + cmds + ">\n"
			want := with && key == "builder"
			if strings.Contains(got, rule) != want || strings.Contains(got, run) != want {
				t.Errorf("settings %v, %s: rule and setup present want %v:\n%s", with, key, want, got)
			}
			if !want && (strings.Contains(got, "<allow>") || strings.Contains(got, "<pipefail>")) {
				t.Errorf("settings %v, %s: unexpected allow rule or setup:\n%s", with, key, got)
			}
			// the rules are active before the project's setup, which runs after the factory's
			if want && !(strings.Index(got, rule) < strings.Index(got, "export AGENT=") && strings.Index(got, "export AGENT=") < strings.Index(got, run)) {
				t.Errorf("wrong order:\n%s", got)
			}
		}
	}
}

func TestSetupFailureRemovesSandbox(t *testing.T) {
	read := fakeSbx(t, `case "$*" in *pipefail\ -c*) echo boom; exit 1;; esac`)
	t.Setenv("HOME", t.TempDir()) // scratchDir
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	Host.Store, Host.Skillsets = t.TempDir(), t.TempDir()
	Host.Setup = map[string]string{"builder": "false"}
	defer func() { Host.Store, Host.Skillsets, Host.Setup = "", "", nil }()
	_, err := ensure(context.Background(), "builder")
	if name := NamePrefix + "builder"; err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "factory.yaml setup") {
		t.Errorf("error must name the sandbox and factory.yaml setup: %v", err)
	} else if got := read(); !strings.Contains(got, "<rm><-f><"+name+">") {
		t.Errorf("half-built sandbox not removed:\n%s", got)
	}
}

// The factory code holds no project setting and installs no language (D59).
func TestNoProjectSettingsInCode(t *testing.T) {
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			b, err := os.ReadFile(p)
			for _, w := range []string{"agent_start", "golangci-lint/HEAD", "go.dev/dl"} {
				if strings.Contains(string(b), w) {
					t.Errorf("%s contains %q", p, w)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The prune after a change keeps images while the disk has room; prune by hand (limit 0) does not.
func TestPruneScript(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	for name, body := range map[string]string{
		"docker": `echo "$*" >> "$LOG"; [ "$1 $2" != "volume ls" ] || printf 'ai-factorio-cache-x\nanon\n'`,
		"df":     `printf 'H\n/dev/vde 1 1 1 %s%% /var/lib/docker\n' "$PCT"`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("LOG", log)
	for _, c := range []struct {
		pct, limit string
		images     int
	}{{"65", "70", 0}, {"70", "70", 0}, {"75", "70", 2}, {"65", "0", 2}, {"90", "70", 3}} {
		os.Remove(log)
		t.Setenv("PCT", c.pct)
		if out, err := exec.Command("sh", "-c", pruneScript, "sh", c.limit).CombinedOutput(); err != nil {
			t.Fatalf("%+v: %v %s", c, err, out)
		}
		b, _ := os.ReadFile(log)
		if n := strings.Count(string(b), "image prune"); n != c.images {
			t.Errorf("disk %s%%, limit %s: %d image prunes, want %d", c.pct, c.limit, n, c.images)
		}
		if !strings.Contains(string(b), "volume rm anon") || strings.Contains(string(b), "rm ai-factorio-cache") {
			t.Errorf("want only the anonymous volume removed: %s", b)
		}
	}
}

// TestSmoke creates one throwaway sandbox, runs the CLIs and a clone in it, then removes it.
// Run by hand: AI_FACTORIO_SMOKE=1 go test ./internal/sandbox -run Smoke -v -timeout 30m
func TestSmoke(t *testing.T) {
	if os.Getenv("AI_FACTORIO_SMOKE") == "" {
		t.Skip("set AI_FACTORIO_SMOKE=1")
	}
	NamePrefix = fmt.Sprintf("ai-factorio-smoke-%06x-", rand.Intn(1<<24))
	defer func() {
		for _, k := range []string{"builder", "thinker", "checker"} {
			out, _ := exec.Command("sbx", "rm", "-f", NamePrefix+k).CombinedOutput()
			t.Logf("sbx rm %s: %s", NamePrefix+k, out)
		}
	}()
	tmp := t.TempDir()
	Host.Store, Host.Skillsets = filepath.Join(tmp, "store"), filepath.Join(tmp, "skillsets")
	repo := filepath.Join(tmp, "repo")
	for _, d := range []string{Host.Skillsets, repo} {
		os.MkdirAll(d, 0o755)
	}
	sh := func(c string) {
		if out, err := exec.Command("sh", "-c", c).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", c, err, out)
		}
	}
	sh("cd " + repo + " && git init -q -b main && echo hi > a && git add a && git -c user.email=x@y -c user.name=x commit -qm init")
	Host.Repos = map[string]Repo{"mock": {Path: repo, Base: "main"}}
	ctx := context.Background()
	log := filepath.Join(tmp, "exec.log")
	code, err := Exec(ctx, "builder", "", "gh --version && copilot --version && gh auth status; ls /store /skillsets /repos/mock", log)
	b, _ := os.ReadFile(log)
	t.Logf("Exec exit %d err %v\n%s", code, err, b)
	if err != nil || code != 0 {
		t.Fatal("exec failed")
	}
	// D34: thinker and checker run copilot too. Each gets its own sandbox: copilot must start and gh must be logged in.
	for _, k := range []string{"thinker", "checker"} {
		// D35: only the thinker can write /store/tickets.
		probe := "touch /store/tickets/rw-" + k
		if k == "checker" {
			probe = "! touch /store/tickets/rw-" + k
		}
		code, err := Exec(ctx, k, "", "copilot --version && gh auth status; ls /repos/mock; "+probe, log)
		b, _ := os.ReadFile(log)
		t.Logf("%s exit %d err %v\n%s", k, code, err, b)
		if err != nil || code != 0 {
			t.Fatalf("%s: copilot, gh or the tickets mount failed", k)
		}
		if _, serr := os.Stat(filepath.Join(Host.Store, "tickets", "rw-"+k)); (k == "thinker") != (serr == nil) {
			t.Fatalf("%s: /store/tickets rw wrong (stat err %v)", k, serr)
		}
	}
	dir, err := EnsureClone(ctx, "builder", "mock", "smoke-change", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureClone(ctx, "builder", "mock", "smoke-change", 0, ""); err != nil {
		t.Fatal("second EnsureClone:", err)
	}
	code, err = Exec(ctx, "builder", dir, "git branch --show-current && touch /store/changes/rw-ok && cat a", log)
	b, _ = os.ReadFile(log)
	t.Logf("clone %s exit %d err %v\n%s", dir, code, err, b)
	if _, serr := os.Stat(filepath.Join(Host.Store, "changes", "rw-ok")); code != 0 || serr != nil {
		t.Fatal("clone or changes/ rw failed")
	}
}

func TestPrefixForMode(t *testing.T) {
	if got := PrefixFor("/x/ai-factorio-store", "claude"); got != "ai-factorio-store-claude-" {
		t.Errorf("got %s", got)
	}
}

func TestPrefixFor(t *testing.T) {
	for in, want := range map[string]string{
		"/x/my-app-store":      "ai-factorio-my-app-store-",
		"/x/ai-factorio-store": "ai-factorio-store-",
		"/x/dwizard-store":     "ai-factorio-store-",
		"/x/My Store!":         "ai-factorio-my-store-",
		"/":                    "ai-factorio-store-",
	} {
		if got := PrefixFor(in, ""); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestExploreSessions(t *testing.T) {
	store := t.TempDir()
	os.MkdirAll(filepath.Join(store, "tickets"), 0o755)
	os.WriteFile(filepath.Join(store, "tickets", "T-2.md"), nil, 0o644)
	ss := []ExploreSession{{N: 1, Ticket: "T-3"}, {N: 2, Label: "tags", Ticket: "T-5"}}
	if err := saveExplore(store, ss); err != nil {
		t.Fatal(err)
	}
	// reserved Ids count: T-5 is taken by conversation 2, so the next is T-6, not T-3
	if got := NextTicketID(store, ""); got != "T-6" {
		t.Errorf("next ticket id: %s, want T-6", got)
	}
	got, err := ListExplore(store)
	if err != nil || len(got) != 2 || got[1].Label != "tags" || got[0].Open || got[1].Open {
		t.Fatalf("list: %+v %v", got, err)
	}
	release, err := Acquire(store, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := ListExplore(store); !got[0].Open || got[1].Open {
		t.Errorf("only conversation 1 is open: %+v", got)
	}
	release()
	if got, _ := ListExplore(store); got[0].Open {
		t.Error("release must clear the lock")
	}
	// another live process holds conversation 2: refuse. A dead pid is a stale lock: take over.
	os.MkdirAll(filepath.Join(store, "explore"), 0o755)
	os.WriteFile(lockPath(store, 2), []byte(fmt.Sprint(os.Getppid())+"\n"), 0o644)
	if _, err := Acquire(store, 2); err == nil {
		t.Error("a conversation open in another live process must be refused")
	}
	os.WriteFile(lockPath(store, 2), []byte("999999\n"), 0o644)
	if _, err := Acquire(store, 2); err != nil {
		t.Errorf("a stale lock must not block: %v", err)
	}
}

func TestConfigure(t *testing.T) {
	old := boxes["builder"]
	defer func() { boxes["builder"] = old }()
	if err := Configure("builder", "claude", "8", ""); err != nil {
		t.Fatal(err)
	}
	if b := boxes["builder"]; b.agent != "claude" || b.cpus != "8" || b.memory != old.memory {
		t.Errorf("got %+v", b)
	}
	if Configure("nope", "", "", "") == nil || Configure("builder", "gpt", "", "") == nil {
		t.Error("unknown sandbox or agent: want error")
	}
}

func TestSetupScriptInstallsOnlyAgentCLI(t *testing.T) {
	if !strings.Contains(setupScript, `[ "$AGENT" = copilot ]`) || strings.Contains(setupScript, "claude --version") {
		t.Error("copilot download must depend on AGENT, and the version check must use $AGENT")
	}
}

func TestForkAndExploreLookup(t *testing.T) {
	join := func(s Step, resume bool) string {
		a, _ := agentArgs(s, "SID", resume)
		return strings.Join(a, " ")
	}
	if !strings.Contains(join(Step{Agent: "claude", Fork: true}, true), "--resume SID --fork-session") {
		t.Error("claude resume+fork: want --fork-session after --resume")
	}
	if strings.Contains(join(Step{Agent: "claude"}, true), "--fork-session") || strings.Contains(join(Step{Agent: "claude", Fork: true}, false), "--fork-session") {
		t.Error("--fork-session only with Fork and resume")
	}
	if strings.Contains(join(Step{Agent: "copilot", Fork: true}, true), "fork") {
		t.Error("copilot ignores Fork")
	}
	store := t.TempDir()
	if err := saveExplore(store, []ExploreSession{{N: 1, Ticket: "T-1"}, {N: 2, Ticket: "T-2"}}); err != nil {
		t.Fatal(err)
	}
	if n, ok := ExploreFor(store, "T-2"); !ok || n != 2 {
		t.Errorf("ExploreFor T-2 = %d, %v", n, ok)
	}
	for _, id := range []string{"T-9", "T-9-2", "T-2-x", "T-22"} {
		if _, ok := ExploreFor(store, id); ok {
			t.Errorf("ExploreFor %s: want not found", id)
		}
	}
	// a further ticket belongs to the conversation of its base Id, and takes no number from the others
	if n, ok := ExploreFor(store, "T-2-3"); !ok || n != 2 {
		t.Errorf("ExploreFor T-2-3 = %d, %v", n, ok)
	}
	os.MkdirAll(filepath.Join(store, "tickets"), 0o755)
	os.WriteFile(filepath.Join(store, "tickets", "T-2-3.md"), nil, 0o644)
	if got := NextTicketID(store, ""); got != "T-3" {
		t.Errorf("next ticket id: %s, want T-3", got)
	}
	if LockHeld(store, 1) {
		t.Error("no lock: want false")
	}
	os.MkdirAll(filepath.Dir(lockPath(store, 1)), 0o755)
	os.WriteFile(lockPath(store, 1), []byte(fmt.Sprint(os.Getpid())), 0o644)
	if LockHeld(store, 1) {
		t.Error("own lock: want false")
	}
	os.WriteFile(lockPath(store, 1), []byte(fmt.Sprint(os.Getppid())), 0o644)
	if !LockHeld(store, 1) {
		t.Error("parent pid lock: want true")
	}
}

func TestHistoryPath(t *testing.T) {
	if got := exploreHistory("copilot", "sid"); got != "/home/agent/.copilot/session-state/sid/events.jsonl" {
		t.Fatalf("copilot history: %s", got)
	}
	if got := exploreHistory("claude", "sid"); got != "/home/agent/.claude/projects/-store/sid.jsonl" {
		t.Fatalf("claude history: %s", got)
	}
	if ConsultSessionKey(3, "a") != "consult/3/a" {
		t.Fatal("consult key")
	}
}
