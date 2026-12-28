package sandbox

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Repo is one target repo as the sandboxes see it: mounted read-only at /repos/<name>, cloned into /work.
type Repo struct {
	Path   string // host path
	GitHub string // <owner>/<name>; empty = origin stays the read-only mount (no push)
	Base   string // base branch
}

// Host holds the host paths the sandboxes mount. The runner sets it before the first call:
// CONTRACTS §8 has no argument that carries them.
var Host struct {
	Skillsets string              // mounted ro at /skillsets
	Store     string              // mounted ro at /store, with changes/ rw at /store/changes
	Repos     map[string]Repo     // mounted ro at /repos/<name>
	MCP       map[string][]string // factory.yaml mcp: server name -> sandbox keys (D52)
	Network   map[string][]string // factory.yaml network: sandbox key -> allowed hosts (D59)
	Setup     map[string]string   // factory.yaml setup: sandbox key -> shell commands, run once as root (D59)
	Prefix    string              // factory.yaml prefix: of ticket Ids
	Lab       string              // the lab folder, set by RunLab: the lab sandbox's rw workspace (D47)
}

// NamePrefix + key is the sandbox name. Tests change it so they never touch the real sandboxes.
// The factory sets it per store (PrefixFor): a sandbox's mounts are fixed when it is created, so each store needs its own.
var NamePrefix = "ai-factorio-"

// PrefixFor is the sandbox name prefix of a store folder: ai-factorio-<folder name>-, for example ai-factorio-my-project-store-.
// With a mode it is ai-factorio-<folder name>-<mode>-: each mode has its own sandboxes, since a sandbox's agent is fixed at creation.
func PrefixFor(storeDir, mode string) string {
	s := strings.ToLower(filepath.Base(storeDir))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "ai-factorio-"), "dwizard-")
	s = strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, "-"), "-")
	if s == "" {
		s = "store"
	}
	if mode != "" {
		s += "-" + mode
	}
	return "ai-factorio-" + s + "-"
}

type box struct {
	key          string // its name in boxes: thinker, builder, checker, lab
	agent        string // the sbx agent image; sbx authenticates only that agent inside the box (copilot API needs the copilot image)
	tickets      bool   // tickets/ writable at /store/tickets: the exploration session writes tickets there (D35)
	lab          bool   // Host.Lab is the workspace; no changes/, tickets/, skill sets or shared skills (D47)
	cpus, memory string
	disk         string   // /var/lib/docker size at creation; empty uses sbx's default
	network      []string // per-sandbox rules: "allow|deny HOST [METHODS PATH]"
}

// boxes is the sandbox table of CONTRACTS §8. ponytail: a Go table, no config file in v1.
// All three get changes/ rw: sbx mounts folders, it cannot make only changes/*/results writable (checker).
var boxes = map[string]box{
	"thinker": {key: "thinker", agent: "copilot", tickets: true, cpus: "1", memory: "2g", network: []string{
		"deny api.github.com POST,PUT,PATCH,DELETE /**",
		"deny github.com POST /**/git-receive-pack",
		"deny uploads.github.com",
	}},
	// builder: every change's apply and cmd checks share it, often 2 changes plus lint and test at once.
	// ponytail: sized for a 8-CPU 16 GB host (thinker 2g + checker 3.5g + builder 6g). Takes effect when the sandbox is created again.
	"builder": {key: "builder", agent: "copilot", cpus: "4", memory: "6g", disk: "15g"},
	"checker": {key: "checker", agent: "copilot", cpus: "2", memory: "3584m", disk: "20g", network: []string{
		// ponytail: GraphQL stays open (gh pr comment / edit --add-label use it), so a GraphQL merge is not blocked.
		"deny github.com POST /**/git-receive-pack",
		"deny api.github.com PUT /repos/*/*/pulls/*/merge",
		// the review flow runs other people's code here: no approval over REST (GraphQL stays open, D46)
		"deny api.github.com POST,PUT /repos/*/*/pulls/*/reviews",
		"deny api.github.com POST,PUT /repos/*/*/pulls/*/reviews/**",
		"deny api.github.com PUT,POST,PATCH,DELETE /repos/*/*/contents/**",
		"deny api.github.com POST,PATCH,DELETE /repos/*/*/git/**",
	}},
	// lab: runs experimental skills, so no GitHub writes at all. Not a pipeline sandbox.
	"lab": {key: "lab", agent: "copilot", lab: true, cpus: "1", memory: "1g", network: []string{
		"deny api.github.com POST,PUT,PATCH,DELETE /**",
		"deny github.com POST /**/git-receive-pack",
		"deny uploads.github.com",
	}},
}

// setupScript runs once as root in a new sandbox. The image is the plain sbx agent image (copilot, D33);
// this adds the copilot CLI if the agent is copilot and it is missing, and gh. It installs no language: a project does
// that in factory.yaml setup: (D59). Skills are never installed (D23): they are the /skillsets mount.
const setupScript = `set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
arch=$(dpkg --print-architecture)
command -v gh >/dev/null || { apt-get update -qq && apt-get install -y -qq gh; }
[ "$AGENT" = copilot ] && { command -v copilot >/dev/null || { curl -fsSL --retry 5 --retry-all-errors -o /tmp/copilot.tgz "https://github.com/github/copilot-cli/releases/latest/download/copilot-linux-${arch/amd64/x64}.tar.gz" && tar -C /usr/local/bin -xzf /tmp/copilot.tgz && rm /tmp/copilot.tgz; }; }
mkdir -p /work && chown agent:agent /work
su agent -c "git config --global --add safe.directory '*'"
# Version checks run as agent: run as root they create root-owned ~/.copilot and ~/.config, which the agent can't read.
su agent -c "gh --version | head -1; $AGENT --version"
`

var (
	createMu sync.Mutex // ponytail: in-process lock; two factory processes could race on the first create
	cloneMu  sync.Map   // work dir -> *sync.Mutex
)

func sbx(ctx context.Context, out io.Writer, args ...string) (int, error) {
	cmd := exec.CommandContext(ctx, "sbx", args...)
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return 0, err
}

func sbxOut(ctx context.Context, args ...string) (string, error) {
	var b strings.Builder
	code, err := sbx(ctx, &b, args...)
	if err == nil && code != 0 {
		err = fmt.Errorf("sbx %s: exit %d: %s", strings.Join(args, " "), code, strings.TrimSpace(b.String()))
	}
	return b.String(), err
}

func sbxCreate(ctx context.Context, name string, b box) error {
	cmd := exec.CommandContext(ctx, "sbx", createArgs(name, b)...)
	if b.disk != "" {
		cmd.Env = append(os.Environ(), "DOCKER_SANDBOXES_DOCKER_SIZE="+b.disk)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("sbx create: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// scratchDir is the sandbox's primary workspace: sbx mounts it at its host path and it must be writable,
// so it is an empty folder; the real mounts are the extra ones at fixed paths.
func scratchDir(name string) string {
	d, _ := os.UserCacheDir()
	return filepath.Join(d, "ai-factorio", name)
}

// Configure overrides the agent, cpus and memory of a sandbox (from factory.yaml). Empty fields keep the default.
// Call it before the first sandbox is used. A sandbox that already exists keeps its old values until removed.
func Configure(key, agent, cpus, memory string) error {
	b, ok := boxes[key]
	if !ok {
		return fmt.Errorf("sandbox: unknown sandbox %q (thinker, builder, checker)", key)
	}
	if agent != "" {
		if agent != "claude" && agent != "copilot" {
			return fmt.Errorf("sandbox %s: agent %q, want claude or copilot", key, agent)
		}
		b.agent = agent
	}
	if cpus != "" {
		b.cpus = cpus
	}
	if memory != "" {
		b.memory = memory
	}
	boxes[key] = b
	return nil
}

// BoxAgent is the one agent a sandbox can run (its image), or "" for an unknown sandbox.
func BoxAgent(sandbox string) string { return boxes[sandbox].agent }

// boxMCP is the servers that factory.yaml mcp: gives to this sandbox, sorted.
func boxMCP(key string) (servers []string) {
	for name, keys := range Host.MCP {
		if slices.Contains(keys, key) {
			servers = append(servers, name)
		}
	}
	slices.Sort(servers)
	return servers
}

// createArgs is the `sbx create` command line for a sandbox. changes/ rw sits nested in the ro store.
func createArgs(name string, b box) []string {
	servers := boxMCP(b.key) // the set is fixed at creation
	mcp := "none"
	if len(servers) > 0 {
		mcp = strings.Join(servers, ",")
	}
	a := []string{"create", b.agent, "--name", name, "--no-progress", "--cpus", b.cpus, "--memory", b.memory,
		"--static-mcp", mcp}
	if b.lab {
		a = append(a, "--skills", "off", Host.Lab, Host.Store+":/store:ro")
	} else {
		a = append(a, scratchDir(name), Host.Store+":/store:ro", filepath.Join(Host.Store, "changes")+":/store/changes")
		if b.tickets {
			a = append(a, filepath.Join(Host.Store, "tickets")+":/store/tickets")
		}
		a = append(a, Host.Skillsets+":/skillsets:ro")
	}
	for name, r := range Host.Repos {
		a = append(a, r.Path+":/repos/"+name+":ro")
	}
	return a
}

// ensure creates the sandbox for key on first use and returns its name. Later calls only return the name.
func ensure(ctx context.Context, key string) (string, error) {
	b, ok := boxes[key]
	if !ok {
		return "", fmt.Errorf("sandbox: unknown sandbox %q", key)
	}
	name := NamePrefix + key
	createMu.Lock()
	defer createMu.Unlock()
	ls, err := sbxOut(ctx, "ls", "-q")
	if err != nil {
		return "", err
	}
	for _, l := range strings.Fields(ls) {
		if l == name {
			// macOS can purge ~/Library/Caches; sbx then refuses the sandbox. The folder is empty by design.
			return name, os.MkdirAll(scratchDir(name), 0o755)
		}
	}
	if Host.Store == "" || Host.Skillsets == "" {
		return "", errors.New("sandbox: Host.Store and Host.Skillsets must be set before the first sandbox is created")
	}
	for _, d := range []string{filepath.Join(Host.Store, "changes"), filepath.Join(Host.Store, "tickets"), scratchDir(name)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	mcps, err := sbxOut(ctx, "mcp", "ls")
	if err != nil {
		return "", err
	}
	for _, s := range boxMCP(key) {
		if !hasServer(mcps, s) {
			return "", fmt.Errorf("sandbox %s: MCP server %q of factory.yaml is not in `sbx mcp ls`; add it: sbx mcp add %s --url <url>", name, s, s)
		}
	}
	if err := sbxCreate(ctx, name, b); err != nil {
		return "", err
	}
	if err := setup(ctx, name, key, b); err != nil {
		sbx(context.Background(), nil, "rm", "-f", name) // a half-built sandbox would be reused as if ready
		return "", fmt.Errorf("sandbox %s setup: %w", name, err)
	}
	return name, nil
}

// hasServer says whether the `sbx mcp ls` table has a server of this name.
func hasServer(ls, name string) bool {
	for _, l := range strings.Split(ls, "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == name {
			return true
		}
	}
	return false
}

func setup(ctx context.Context, name, key string, b box) error {
	for _, rule := range b.network {
		f := strings.Fields(rule)
		a := []string{"policy", f[0], "network", "--sandbox", name, f[1]}
		if len(f) == 4 {
			a = append(a, "--method", f[2], "--path", f[3])
		}
		if _, err := sbxOut(ctx, a...); err != nil {
			return err
		}
	}
	for _, host := range Host.Network[key] { // allow only: the deny rules above stay
		if _, err := sbxOut(ctx, "policy", "allow", "network", "--sandbox", name, host); err != nil {
			return err
		}
	}
	script := "export AGENT=" + b.agent + "\n" + setupScript // the sbx image of the agent has its CLI; only copilot is downloaded
	if _, err := sbxOut(ctx, "exec", "-u", "root", name, "bash", "-c", script); err != nil {
		return err
	}
	if cmds := Host.Setup[key]; cmds != "" {
		// the text is one argument of bash, never part of another shell string
		if _, err := sbxOut(ctx, "exec", "-u", "root", name, "bash", "-euo", "pipefail", "-c", cmds); err != nil {
			return fmt.Errorf("factory.yaml setup.%s: %w", key, err)
		}
	}
	return nil
}

// pruneScript frees a sandbox's docker: stopped containers and volumes other than the ai-factorio-cache-* check
// caches, always. Images no container uses go only when the docker disk is over $1 percent, because the next
// change needs most of them again (D49): check images stay for a week after their commit, but over 85 percent
// they go too. Images in use by a running check stay; an image a later step needs again is pulled or built again.
const pruneScript = `used() { df -P /var/lib/docker | awk 'NR==2 { print $5+0 }'; }
docker container prune -f >/dev/null
docker volume ls -q | grep -v '^ai-factorio-cache-' | xargs -r docker volume rm >/dev/null 2>&1 || true
if [ "$(used)" -gt "$1" ]; then
  docker image prune -af --filter 'label!=ai-factorio.check' | tail -1
  docker image prune -af --filter 'label=ai-factorio.check' --filter 'until=168h' | tail -1
  [ "$(used)" -le 85 ] || docker image prune -af | tail -1
fi
echo "docker disk: $(used)% used"
docker system df
`

// Prune cleans the docker of every sandbox of this store, by hand (factory prune). PruneIfFull is the one after
// each change: it keeps the images while the disk has room.
func Prune(ctx context.Context, out io.Writer) error       { return prune(ctx, out, 0) }
func PruneIfFull(ctx context.Context, out io.Writer) error { return prune(ctx, out, 70) }

// prune runs pruneScript in every sandbox of this store that exists. It never creates one.
// out gets the docker output, one header line per sandbox.
func prune(ctx context.Context, out io.Writer, over int) error {
	ls, err := sbxOut(ctx, "ls", "-q")
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, l := range strings.Fields(ls) {
		have[l] = true
	}
	var errs []error
	for _, key := range []string{"builder", "checker", "thinker", "lab"} {
		name := NamePrefix + key
		if !have[name] {
			continue
		}
		fmt.Fprintf(out, "== %s\n", name)
		if code, err := sbx(ctx, out, "exec", name, "sh", "-c", pruneScript, "sh", strconv.Itoa(over)); err != nil || code != 0 {
			errs = append(errs, fmt.Errorf("prune %s: exit %d %v", name, code, err))
		}
	}
	return errors.Join(errs...)
}

// Exec runs command with `sh -c` in the sandbox, in workDir. Output goes to logPath.
func Exec(ctx context.Context, sandbox, workDir, command, logPath string) (int, error) {
	name, err := ensure(ctx, sandbox)
	if err != nil {
		return 0, err
	}
	log, err := openLog(logPath)
	if err != nil {
		return 0, err
	}
	defer log.Close()
	a := []string{"exec"}
	if workDir != "" {
		a = append(a, "-w", workDir)
	}
	code, err := sbx(ctx, log, append(a, name, "sh", "-c", command)...)
	if err == nil && code == 125 {
		err = fmt.Errorf("sbx could not run the command in %s (exit 125), see %s", name, logPath)
	}
	return code, err
}

func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// cloneScript makes or refreshes a clone inside the sandbox. Args: src dir url base branch pr.
// Builder (pr empty): first time, branch <change> from origin/<change> if pushed, else origin/<base>;
// later calls only fetch, so work in progress is kept. Checker: pr is the ref to check, "pull/<n>/head"
// or a commit SHA; detached there, and the tree is reset only when the head moved, so a parallel step
// in the same clone keeps its build output.
const cloneScript = `set -eu
src=$1 dir=$2 url=$3 base=$4 branch=$5 pr=$6
if [ ! -d "$dir/.git" ]; then
  mkdir -p "$(dirname "$dir")"
  git clone -q --no-hardlinks "$src" "$dir"
  [ -z "$url" ] || git -C "$dir" remote set-url origin "$url"
  fresh=1
fi
cd "$dir"
git fetch -q --prune origin || echo "warning: git fetch origin failed" >&2
if [ -n "$pr" ]; then
  git fetch -q origin "$pr"
  [ "$(git rev-parse HEAD)" = "$(git rev-parse FETCH_HEAD)" ] || { git checkout -q -f --detach FETCH_HEAD; git clean -fdq; }
elif [ -n "${fresh:-}" ]; then
  if git rev-parse -q --verify "origin/$branch" >/dev/null; then git checkout -q -B "$branch" "origin/$branch"
  else git checkout -q -B "$branch" "origin/$base"; fi
fi
`

// EnsureClone makes the step's clone and returns its path in the sandbox. Safe to call again.
// builder: /work/<repo>/<change> on branch <change>. checker: /work/<repo>/pr<n> at the PR head.
// ponytail: the contract's /work/<repo>/pr<n>-<step> needs the step, which the signature lacks; code-review
// and review share one clone (serialised here, reset only when the PR head moves).
func EnsureClone(ctx context.Context, sandbox, repo, change string, pr int, sha string) (string, error) {
	r, ok := Host.Repos[repo]
	if !ok {
		return "", fmt.Errorf("sandbox: repo %q not in Host.Repos", repo)
	}
	dir, prs := "/work/"+repo+"/"+change, ""
	if sandbox == "checker" {
		switch {
		case pr != 0:
			dir, prs = fmt.Sprintf("/work/%s/pr%d", repo, pr), fmt.Sprintf("pull/%d/head", pr)
		case len(sha) == 40: // a review of a commit range
			dir, prs = "/work/"+repo+"/"+sha[:12], sha
		default:
			return "", fmt.Errorf("sandbox: checker clone of %s needs a PR number", repo)
		}
	}
	name, err := ensure(ctx, sandbox)
	if err != nil {
		return "", err
	}
	m, _ := cloneMu.LoadOrStore(name+dir, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	defer m.(*sync.Mutex).Unlock()
	url := ""
	if r.GitHub != "" {
		url = "https://github.com/" + r.GitHub + ".git"
	}
	base := r.Base
	if base == "" {
		base = "main"
	}
	if _, err := sbxOut(ctx, "exec", name, "bash", "-c", cloneScript, "_",
		"/repos/"+repo, dir, url, base, change, prs); err != nil {
		return "", err
	}
	return dir, nil
}

// sessionID is a stable UUID for a session key (md5 formatted as a v4 UUID).
func sessionID(sandbox, key string) string {
	h := fmt.Sprintf("%x", md5.Sum([]byte(sandbox+"/"+key)))
	return h[0:8] + "-" + h[8:12] + "-4" + h[13:16] + "-8" + h[17:20] + "-" + h[20:32]
}
