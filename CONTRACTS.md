# ai-factorio: contracts

The shapes every part agrees on. Tasks in `tasks/` build against this file.
If a task needs to change a contract, it stops and says so; it does not change it alone.
Decisions behind it: `DECISIONS.md` (D1..D29).

## 1. Folders

```
pr-projects/
  ai-factorio/              the factory (this repo)
    DECISIONS.md  CONTRACTS.md  tasks/
    go.mod                    module ai-factorio
    cmd/factory/              CLI entry (main.go)
    internal/config/          load factory.yaml, pipeline.yaml
    internal/run/             runner: steps, done checks, loop, budgets, state
    internal/ctx/             build ctx JSON (section 6)
    internal/sandbox/         sbx + agent CLIs (section 8)
    internal/inbox/           comments, reviews, red checks and conflicts of open PRs (D66)
    internal/stage/           Stage QA list, and the version that stage runs (D68)
    internal/tui/             board
    pipeline.yaml             the steps (section 3)
    stores/<name>/            stores made by `factory init` (D63); gitignored, same layout as below
    factory.example.yaml      example config (section 2)
    skillsets/spec-driven/    the skill set (section 7)
    lab/<store name>/         skill lab of one store (D47, D59); gitignored
  ai-factorio-store/        a store outside the factory: tickets and changes (D10, D17).
    factory.yaml              this store's config (section 2)
    instructions.md           optional: project text for the pipeline agents (section 9)
    tickets/<id>.md
    changes/<change>/         (section 4)
  dwizard-mock/             mock Go service (D15, D16)
  dwizard-mock-client/      mock Go client (C2)
```

Nothing in another project or in the OpenSpec fork is written. Reading them for reference is fine.

## 2. factory.yaml (lives in the store)

```yaml
version: 1
skillsets: ../ai-factorio/skillsets      # optional: host path, mounted ro at /skillsets; default: the factory's own
prefix: APP                                  # optional: ticket Ids are APP-<n>; default T (D63)
skillset: spec-driven                        # default set for every agent step
agents:
  claude:  { budget_usd: 5 }                 # per step: claude --max-budget-usd
  copilot: { budget_credits: 50 }            # per step: copilot --max-ai-credits
budget:
  step_minutes: 60
  change_usd: 30                             # sum over all claude steps of one change
  change_credits: 300                        # sum over all copilot steps of one change
theme: auto                                  # optional, TUI colors: auto (terminal background) | dark | light
mcp:     { atlassian: [thinker] }            # optional: server in `sbx mcp ls` -> thinker, builder, checker (D52)
network: { builder: [api.example.com:443] }  # optional: thinker, builder, checker -> host or host:port it may reach
setup:   { builder: "<shell>", checker: "<shell>" }  # optional: builder, checker only; installs project tools
repos:
  dwizard-mock:
    path: ../dwizard-mock                    # relative to the store
    github: <owner>/dwizard-mock
    base: main
    checks:                                  # optional override (D32); cmd steps use {checks.<name>}
      lint:  golangci-lint run ./...
      build: go build ./...
      test:  go test ./...
    context: |                               # free text for agents
      Small Go HTTP service. Standard library only.
    rules:                                   # per artifact or step, list of strings
      proposal: []
    stage: [api]                             # optional: services on stage built from this repo (D68)
  dwizard-mock-client: { ... same keys ... }
```

`stage` (D68), optional, tells the factory which version stage runs:
```yaml
stage:
  repo: infra                                # a repo of this file
  file: stage/images.hcl                     # has one `<service> = "<image>"` line per service
  release: '^Release (.+) (v\S+) to stage'   # title of a deploy commit: group 1 the services, group 2 the tag
```
A repo without its own `stage:` list does not enter Stage QA.

`network` and `setup` (D59):
- `network` can only allow. GitHub hosts and wildcards are refused, so a store cannot undo the deny rules of section 8.
  A value is a host name with an optional port: no scheme, path or IP address.
- `setup` runs once as root, after the factory's own setup, when the sandbox is created. Put no secrets in it.
- Both, like `mcp`, apply to new sandboxes only (section 8).

## 3. pipeline.yaml (lives in the factory)

One list of steps in order. A `parallel:` entry is a group that runs at once.

```yaml
version: 1
steps:
  - id: intake                 # unique; also the result file name
    stage: requirements        # diagram stage: requirements | code | verify | evidence | deploy
    per: change                # change: once per change | repo: once per target repo
    kind: agent                # agent | cmd | human
    skill: intake              # folder under skillsets/<set>/skills/
    skillset: spec-driven      # optional, overrides factory.yaml
    agent: claude              # claude | copilot
    model: ""                  # optional
    sandbox: thinker           # thinker | builder | checker
    gate: approve              # auto | approve (you run `factory approve` after it passes) | human
    done: { result: true }     # section 5
    verdict:                   # what each verdict word does
      pass: next
      unclear: halt            # halt = stop, show the questions, wait for you
  - id: lint
    stage: verify
    per: repo
    kind: cmd
    run: "{checks.lint}"       # runs in the builder sandbox, in the step's clone
    sandbox: builder
    done: { cmd: true }        # exit 0 = pass, else changes
    on_fail: { back_to: apply, max_rounds: 3 }
```

Verdict actions: `next`, `halt`, `escalate`, or `{ back_to: <id>, max_rounds: N }`.
`on_fail` is shorthand for `verdict: { changes: <that> }`.
Rounds are counted per `back_to` target. Past `max_rounds`: escalate. A step that is not in a group can name itself: it runs again with its own `feedback` (D54).
`queue: true`: the step waits for one of the `qa_slots` of this Mac (`factory.yaml`, default 2) before it starts. Event `queue` when it has to wait (D56).
`ask:` says who gets the questions (`needs-human`, `unclear`) of a step (D55): none = the explorer first, `human` = the person, `human-on-rework` = the person from the second run of the step.
`pass` → `next` unless the step lists `pass` otherwise. Any other verdict the step does not list → `escalate`.
`once: true`: when the pipeline comes back to the step (after a `back_to`) and its last result is `pass`, the runner reuses that result and does not run the step (event `skip`). After any other verdict it runs again (D42).

Cmd placeholders in `run`: `{checks.<name>}`, and `{change}`, `{repo}`, `{pr}`, `{sha}`, `{base}`, `{github}` from the ctx JSON (§6).
`Exec` runs `run` with `sh -c`, working directory = the step's clone (branch = `<change>`).

`kind: human` steps: the runner stops there (state `waiting`). `factory resume <change>` marks the step done, writes its result
file itself (`verdict: pass`, `summary` = the `--answer` text if given), and continues.

## 4. Change folder (in the store)

```
changes/<change>/
  meta.yaml            ticket: <id>   repos: [dwizard-mock, ...]   created: <date>
  checks.yaml          written by intake (D32): <repo>: { build: <cmd>, lint: <cmd>, test: <cmd> }, found in the
                       repo (CI, Makefile, package.json, AGENTS.md), run with docker. factory.yaml `checks:` wins per name.
                       Format 2 (D40, when ctx `checks_format` is 2): <repo>: { image, setup, cache, build, lint, test } with
                       plain commands; ctx.Checks wraps them into `docker run` in the cached image ai-factorio-check:<hash>.
                       A check that is in neither fails its cmd step with exit 2 and a message.
  ticket.md            copy of tickets/<id>.md at start. Its `Size: quick|large|review` line (default normal) picks the flow (D38, D45, D46); state.json `size` keeps it.
                       A review ticket has one `PR: owner/repo#n` (or PR URL) or `Range: owner/repo base..head` line per repo; they set the repos and PRs, and state.json `sha` keeps the reviewed heads, `base` the start of a range (its `pr` is 0).
                       Steps without `sizes:` run in every flow except review and stage. `stage` is not a size for tickets (D69).
  answers.md           written by the runner (D43): every agreed answer, one entry each, with source `human` or `explorer`.
                       Skills read it; it has priority over guesses.
  consult/<k>.json     written by the explorer session when the runner resumes it with a question (D43). One of:
                       {"answer": "<text>"}  or  {"ask_human": "<one question + recommended option>"}
  intake.md            written by intake; the agreed intent, with one example with real values per business rule (D55) (no agreement.md: no lead chat, D27)
  proposal.md  design.md  tasks.md      written by propose; tasks.md has one `## <repo>` section per repo,
                       always (one repo too); task groups inside it are `###` headings, never `##`
  brief.md             written by quick (instead of proposal/design/tasks)
  learn.md             written by learn (later, D21)
  explore.md           written by explore (not in the v1 pipeline; via `factory try`)
  reviews/plan-<n>.md  written by plan-review
  results/<step>[--<repo>]-r<n>.json    section 5
  ctx/<repo>.json      written by the runner before each step (section 6)
  logs/<step>[--<repo>]-r<n>.log        agent or cmd output
  state.json           runner state (owned by internal/run)
  inbox.json           what waits on the PRs (D66), written under a lock on inbox.lock:
                       {"items": [{id, repo, pr, kind: line|comment|review|check|conflict, author, bot, path, line, body, url,
                       thread, version, head, status: open|sent|replied|ignored, tried, suggest: fix|reply|ignore|you, why,
                       draft, pinged, notified}], "runs": n, "cost_usd": n, "credits": n}
  inbox/               input and reply of the last triage: items.json, <repo>.diff, triage.json
  events.jsonl         one JSON object per line: {ts, step, repo, round, event, detail}; `wait-approve` waits, `approve` is yours
```

Change name: kebab-case, unique in the store.

`<store>/stage.json` is the Stage QA list (D68), written under a lock on `stage.lock`:
`{"items": [{id, change, ticket, title, author, prs: {repo: n}, status: open|skipped, added, check: {state, text, at}, fix}]}`.
`id` is the change name, or `<repo>-<n>` for a PR added by link. `check.state`: `on-stage`, `not-merged`, `unreleased`, `other` (stage runs another version), `unknown`. `fix` is the drafted ticket.
A run of an item (D69) is the folder `changes/stage-<id>/` with `size: stage` in state.json: `ticket.md` (written by the runner: `Change:`, `PR:`, `Stage:` and `Tools:` lines; the tools are the `mcp:` servers of the checker), `answers.md`, `reviews/stage-qa.md`, `fix-ticket.md` (a draft of the agent; the runner copies it to `tickets/`), results, logs and events as usual. The state has no `pr`, because the PRs are merged. TUI board, web page and `factory status` leave these folders out. What an item shows (`to-check`, `running`, `broken`, `cant-tell`, `works`) comes from its last run and is not stored.

## 5. Result file and done checks

Every step ends with one result file. Agent steps write it themselves (the skill says how).
Cmd steps: the runner writes it from the exit code and the last 200 lines of output. Exit 0 is `pass`, 75 is `needs-human` (no result: a time limit, a service that is down), any other is `changes`.

`results/<step>[--<repo>]-r<n>.json`:
```json
{
  "step": "qa",
  "repo": "dwizard-mock",
  "round": 1,
  "verdict": "pass",
  "summary": "one line for the TUI",
  "feedback": "text passed to the builder when the verdict sends work back",
  "pr": 12
}
```
Verdict words: `pass`, `changes`, `needs-human`, `not-verified`, `unclear`.
`repo` and `pr` are omitted when they do not apply.

`done:` checks (the step is done when the check is true; the runner polls):
| check | true when |
|---|---|
| `result: true` | the result file for this step and round exists and parses |
| `pr_open: true` | an open PR exists on GitHub whose head branch is `<change>` (per repo). Round 1 only: in later rounds the PR already exists, so use `result` for steps that loop (apply does) |
| `cmd: true` | the cmd step exited (verdict from exit code) |

The `gh-checks` step (D53) waits for the GitHub checks of the PR. It reads GitHub only.

Reviewer steps (qa, any checker step that judges a PR) write a result file (the runner reads it)
and their full report to `reviews/<step>--<repo>.md` (overwritten each round). They set no PR label and post no summary
comment (D31); on GitHub they post only inline comments on lines that need a human. `<step>` is always ctx `step`, never
the skill name: the `review` skill run as step `qa` writes `reviews/qa--<repo>.md`.
The `evidence` step posts the one PR comment (marker `<!-- ai-factorio -->`, edited on a rerun) from the RESULTS, YOUR CHECKS and proof tables of the QA report. It sets the label `ai-factorio:ready` only when every check is proven (D50).

Feedback loop (D25): when a verdict sends work back, the runner gives the `back_to` step the
`feedback` of every failing result in that round, in its prompt (section 9).

## 6. ctx JSON

`factory ctx <change> [<repo>]` prints it. The runner writes the same JSON to `changes/<change>/ctx/<step>[--<repo>].json`
before each step (per step, so a parallel group's steps never share one file). Paths are as the agent sees them inside the sandbox.

```json
{
  "change": "add-health-version",
  "change_dir": "/store/changes/add-health-version",
  "repo": "dwizard-mock",
  "repos": ["dwizard-mock", "dwizard-mock-client"],
  "work_dir": "/work/dwizard-mock/add-health-version",
  "repo_dirs": { "dwizard-mock": "/repos/dwizard-mock", "dwizard-mock-client": "/repos/dwizard-mock-client" },
  "base": "main",
  "github": "<owner>/dwizard-mock",
  "pr": 12,
  "sha": "<review flow only: the head commit under review; for a Range: ticket, \"base\" is its start commit>",
  "step": "apply",
  "round": 2,
  "result_file": "/store/changes/add-health-version/results/apply--dwizard-mock-r2.json",
  "skill_dir": "/skillsets/spec-driven/skills/apply",
  "skillset_dir": "/skillsets/spec-driven",
  "context": "…repo context…",
  "rules": { "proposal": [] },
  "checks": { "lint": "…", "build": "…", "test": "…" }
}
```

`repo_dirs`: every target repo of the change, read-only, at `/repos/<repo>` in every sandbox (the clone source).
Per-change steps (intake, propose, plan-review) read code there; `work_dir` is empty for them.
`jira`, `jira_url`: the key and link from the `Jira: <KEY> <url>` line of the change's ticket.md (D39, D41). Absent when the ticket has none or the key is not a valid key.
`context` and `rules`: for a per-repo step, those of its repo. For a per-change step they are joined from every repo of the change (`context` as `## <repo>` blocks; `rules` lists appended per key). Repos outside the change add nothing, but all repos in `factory.yaml` stay readable at `/repos/<repo>`.
`retro` (later, D21) runs across changes and will need the store root: not in v1.

## 7. Skill set layout

```
skillsets/spec-driven/
  README.md                    what the set is, list of skills, which step uses which
  shared/writing-style.md      STE writing rules (was pasted into 16 skills)
  shared/conventions.md        result file (section 5), PR labels, `## <repo>` in tasks.md, comment markers
  artifacts/proposal.md        rules for the artifact + its template, one file each
  artifacts/design.md
  artifacts/tasks.md
  artifacts/brief.md           for quick
  skills/<name>/SKILL.md       method only; may have references/ and examples/
```

Skills in v1 (C3): intake (new), explore, propose, plan-review, apply, quick, review, pr-intake,
update-change, learn, retro. `scripts/verdict.sh` is the review flow's cmd step (D46).

Rules for every SKILL.md:
- Step 1 is always: read the ctx JSON named in the prompt.
- Read `shared/*.md` and the needed `artifacts/*.md` by path from `skillset_dir`.
- No `openspec` commands. No store selection, project check, lifecycle, old-CLI fallbacks.
- No project names or paths.
- The last step writes `result_file`.

## 8. Sandbox and agent interface (internal/sandbox)

```go
type Step struct {
    Sandbox  string            // thinker | builder | checker
    Agent    string            // claude | copilot
    Model    string
    Prompt   string
    WorkDir  string            // inside the sandbox
    Session  string            // stable id: <change>/<step>/<repo>/r<round>
    BudgetUSD, BudgetCredits float64
    Timeout  time.Duration
    LogPath  string            // host path
}
type Outcome struct {
    ExitCode int
    CostUSD, Credits float64   // parsed from the agent's JSON output; 0 if unknown
}
func Run(ctx context.Context, s Step) (Outcome, error)
func Exec(ctx context.Context, sandbox, workDir, command, logPath string) (exitCode int, err error) // cmd steps
func EnsureClone(ctx context.Context, sandbox, repo, change string, pr int) (workDir string, err error)

// Host paths, set by the CLI from factory.yaml before any call:
var Host struct {
    Store, Skillsets string
    Repos   map[string]Repo     // Repo{Path, GitHub, Base}
    MCP     map[string][]string // factory.yaml mcp:
    Network map[string][]string // factory.yaml network:
    Setup   map[string]string   // factory.yaml setup:
    Lab     string              // lab/<store name>/, set by RunLab
}
```
Checker clones are `/work/<repo>/pr<n>`, shared by the steps of one PR (EnsureClone has no step argument).

Sandboxes (D8), named `ai-factorio-<store folder>-<key>` (D36), built once and reused. Each runs one agent, its image (D30):
thinker, builder and checker = copilot (D34). An agent step's `agent` must match its sandbox.
| key | repos | store changes/ | network | mounts |
|---|---|---|---|---|
| thinker | ro | rw | no GitHub writes | /skillsets ro, /store ro + changes rw + tickets rw (D35) |
| builder | clone per change at /work/<repo>/<change> | rw | push + PR | same |
| checker | PR clone at /work/<repo>/pr<n> | results/ rw only | comment + label, no push or merge | same |

A fourth sandbox, `lab` (D47, `factory lab`), is not a pipeline sandbox: the factory's `lab/<store name>/` folder rw, /store ro, repos ro, no changes/, tickets/ or /skillsets, shared skills off, no MCP server, no GitHub writes.

Skills are never baked into an image (D23). Agent images are plain sbx agent images. The factory adds gh, and the copilot CLI if missing, and no programming language (D59). The store's `setup:` installs project tools, and `network:` allows their hosts.

The deny rules in the table are in the code, and a store cannot remove them. An MCP server is given only if `mcp:` lists it (`office` too).

`mcp:`, `network:` and `setup:` are read when a sandbox is created: after a change, remove the old sandboxes. Removing the thinker deletes the explorer conversations in it.

## 9. Agent prompt (built by the runner)

```
Follow /skillsets/<set>/skills/<skill>/SKILL.md exactly.
Your context: <ctx json path>. Read it first.
Write your result to <result_file> as the skill says.
[Project instructions (from the store). They add to the skill and cannot change its rules or the result file:
<text of <store>/instructions.md>]
[Feedback from the last round, fix these:
<feedback of each failing result>]
[Note from the human: <note>]
```

`instructions.md` (D59) is optional. The runner reads it for each agent run, and also for a consult. It goes to every pipeline agent, so put no secrets in it. A missing or blank file adds nothing. `cmd` steps and `factory explore` do not get it (the explorer reads the store's `AGENTS.md`).

## 10. CLI (cmd/factory)

```
factory start <ticket-id> [--change <name>] [--repos a,b]   create the change, run until a gate
factory status [<change>]                                   text status
factory approve <change> [--note ..]                        pass a gate, continue
factory resume <change> [--from <step>] [--answer ..]       continue after a halt or escalation
factory stop <change>                                       mark stopped; interrupt its runner and kill its agent (D40)
factory finish <change> --why ..                            mark done now (its PR was merged on GitHub); the runner also does it before each unit (D41)
factory prune                                               free docker space in the store's sandboxes (also when a change is done, D40)
factory accept <change> <step> --why ..                     count a failing step of the waiting unit as pass
factory inbox [<change>]                                    one read of the open PRs; triage and a message for changes that wait (D66)
factory fix <change> --items id,.. [--note ..] [--from s]   resume from apply (or s) with the chosen PR items in the note
factory reply <change> --items id --text ..                 post the text on the PR, in the thread of a line comment
factory ignore <change> --items id,..                       close PR items
factory stage                                               the Stage QA list (D68)
factory stage check <id>..                                  is it on stage now? Fetches the repos, saves the answer
factory stage add <PR link>..                               add a PR; the PR of a change adds that change
factory stage run <id>.. [--anyway] [--answer ..]           check on stage: the items that stage runs start, one process each (`stage go <id>`); --anyway also takes `unknown`
factory stage skip <id>..                                   take items out of the list
factory ctx <change> [<repo>]                               print ctx JSON
factory try <skill> --change <c> [--repo r]                 run one agent step alone (skill testing)
factory explore [--new [--label ..]] [--session <n>]        interactive exploration conversation in the thinker sandbox (D35): new, resume n, or the latest
factory lab                                                 experimental skills from lab/<store name>/ in the store's lab sandbox (D47)
factory tui
factory web [--addr 127.0.0.1:7070] [--host <name>] [--terminal]   web page (login: $AI_FACTORIO_WEB_TOKEN, else a random token); --terminal: a shell in the page (D67)
factory init <name> --repo <path> [--agent claude|copilot] [--prefix P]   new store in stores/<name> (D63)
```
An edited `tickets/<id>.md` (D51): `resume` copies it into the change, records the changed lines in `answers.md` and starts again from the first step, whatever `--from` says. `approve` refuses until then. A changed `Size:` or a new repo needs a new change.

`start`, `resume`, `approve`, `fix`, `explore` and `lab` first run `git pull --ff-only origin <base>` in every factory.yaml repo that has `github:`, and stop if a checkout is not on `<base>` or the pull fails (not with `--fake-agent`). Up to 16 repos are pulled at once. A pull that prints nothing for 30 s is stopped (no limit on its total time), each pull is tried twice, and the error names every repo that failed.
Global flag: `--store <name|path>`. Without it (D63): `tui` and `web` ask when there are several stores; other commands take `$AI_FACTORIO_STORE`, else the only store, else, of several, the one that the ticket prefix or ticket file (`start`) or the change name (change commands) points to, and stop if that is not exactly one. With no store: `../ai-factorio-store`.
`factory web` and `factory tui` run `factory inbox` once a minute (output: `logs/inbox.log`). Web: `GET /api/changes` has `inbox` (open item count), the detail has `items`, `inbox_usd`, `inbox_credits`; `POST /api/changes/{name}/fix|reply|ignore` takes `{items, note, from, text}` with ids of open items only.
`factory web` reads the lab but does not change it (D61). `GET /api/lab`: `{busy, skills, reports: [{skill, file, date}]}`, newest report first. `GET /api/lab/reports/<skill>/<name>.md`: the text of one report. Only regular `.md` files in `reports/<skill>/` are served. All other paths, hidden names and symlinks give 404, because the lab can hold passwords.
`factory web` login (D67): `POST /api/login {token}` sets an HttpOnly cookie. All other `/api/` paths and `/terminal/` give 401 without the cookie or `X-Factory-Token`; a POST needs `X-Factory-Token` (403). `GET /api/session`: `{token, terminal}`. `/terminal/` is ttyd on a private Unix socket, 404 without `--terminal`; a WebSocket needs the `Origin` of the page. With `--host`, only that name and loopback names are served.
`GET /api/runs`: `{project, runs: [{at, project, change, step, repo, round, agent, model, mode, verdict, usd, credits, seconds, input, output, cache_read, cache_write, exit}]}`, the recorded agent runs of all projects, newest first; `project` is the one of this store. No log paths are sent. No database is an empty list.
`factory tui` opens in the mode last picked with `M` for that store (`.ai-factorio/last-mode.yaml`); `--mode` and `$AI_FACTORIO_MODE` win over it.
Test flag: `--fake-agent` makes `sandbox.Run` write a canned result instead of calling sbx.
