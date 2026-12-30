# Guide

The details behind the [README](../README.md). Why it is built this way: [DECISIONS.md](../DECISIONS.md). The exact formats: [CONTRACTS.md](../CONTRACTS.md).

## The steps and why they exist

```
 quick   ticket ─► intake ─► preflight ─────────────────────────────► apply* ─► ci ─► gh ─► qa ─► evidence ─► merge
 normal  ticket ─► intake ─► preflight ─► propose ──────────────────► apply ──► ci ─► gh ─► qa ─► evidence ─► merge
 large   ticket ─► intake ─► preflight ─► propose ⇄ plan-review ───► apply ──► ci ─► gh ─► qa ─► evidence ─► merge
                  (copilot)   (script,       (copilot)                (copilot) (scripts)    (copilot) (script) (you)
                              then you approve)
 apply* = skill quick (brief, code, PR)    ci = build, lint, test    gh = checks on GitHub    ci, gh or qa fails: back to apply, max 3 rounds, then you
```

| Step | SDLC stage | Task | Why it exists | quick | normal | large |
|---|---|---|---|:-:|:-:|:-:|
| `intake` | requirements | Reads the ticket and the repo, asks questions if unclear, picks build, lint and test (`checks.yaml`). | An unclear ticket costs one cheap agent run here, not a wrong PR later. Every later command needs the checks. | ✓ | ✓ | ✓ |
| `preflight` | requirements | Runs build and lint on the untouched base branch, then waits for your `approve`. | Intake only reads files, so its checks are a guess. A broken image or command shows before credits go to code. You approve checks that ran. | ✓ | ✓ | ✓ |
| `propose` | design | Writes `proposal.md`, `design.md`, `tasks.md`. | The builder starts with a clean context and QA needs scenarios to prove. This is the written intent for both. | | ✓ | ✓ |
| `plan-review` | design review | A second agent checks the plan. It can send it back once. | A wrong plan across several repos or an API change is costly to fix in code. | | | ✓ |
| `apply` | code | Writes the code and opens the PR. In `quick` it writes a short brief first. | The only step that changes code. All failures come back here. | ✓ | ✓ | ✓ |
| `ci` | build and test | Runs build, lint and test. | Script, not an agent: free and repeatable. Broken code never reaches a paid review. | ✓ | ✓ | ✓ |
| `gh-checks` | build and test | Waits for the PR's own checks on GitHub. | They run what `ci` does not, for example integration tests. A red check or a merge conflict goes back to `apply` (D53). | ✓ | ✓ | ✓ |
| `qa` | review and acceptance | Runs the change against the ticket and scenarios, reviews the diff (scope, size, reuse). | Passing tests do not show the change does what was asked. The writer must not be the judge. | ✓ | ✓ | ✓ |
| `evidence` | release record | Posts one short PR comment: ready or not, what is proven, what is left for you (D50). | You decide from the PR alone. Script, so it cannot invent results. | ✓ | ✓ | ✓ |
| `merge` | release | Stops until you merge the PR and `resume`. | A human owns what lands on the base branch. | ✓ | ✓ | ✓ |

Why the flows differ:

- **quick** (small fix): a separate plan costs more than it protects, so `apply` writes a brief and the code in one go.
- **normal** (ordinary feature): adds `propose`. The plan is not reviewed by an agent; QA checks the result against it.
- **large** (several repos, schema or API change, big feature): adds `plan-review`, because a plan mistake is the expensive one.

Every flow keeps the same checks after the code: `ci`, `gh-checks`, `qa`, `evidence`, `merge`. Deploy and monitoring are not covered.

### Review a PR that already exists (D46)

```
 review  ticket ─► pr-intake ─► ci ─► qa ─► verdict: "would approve" / "would not approve" (dry run)
```

```markdown
Id: T-9
Title: Review my-api 117
Size: review
PR: OWNER/my-api#117
```

| Step | Task | Why it exists |
|---|---|---|
| `pr-intake` | Reads the PR and Jira, writes the intended behaviour, finds dependent repos in `factory.yaml`, picks the checks. Unclear intent halts. | A review needs an intent from a person, not one guessed from the code. |
| `ci` | Build, lint, test on the PR head. A failure goes on to the report. | Free, repeatable facts. |
| `qa` | Runs the behaviour, runs the dependent repos against it, reviews the diff. | A change can pass its own tests and still break a caller. |
| `verdict` | A script comments the result and the report on the PR. | It refuses on red checks, new commits, forks, your own PR, large or risky diffs. |

**Merged work or a branch** (main before a release): use one `Range:` line in place of `PR:`.

```markdown
Size: review
Range: OWNER/my-api v0.1.9..main
```

It reviews everything between the two refs as one change and posts nothing on GitHub: the verdict ("ready to release" or why not) is in the step log, the findings in `reviews/qa--<repo>.md`.

`factory start T-9`. It never approves or merges: you do that on GitHub. After new commits, `factory resume <change> --from ci`.
The PR's code runs in the `checker` sandbox, which has your GitHub access: review only people you trust (D46).

## Use it

Statistics: every agent run adds one row (model, step, cost, tokens, verdict) to `.ai-factorio/stats.db`. `factory stats` prints the cost for each step and compares models; `factory stats import` first reads the old agent logs; the TUI shows the same on tab `7`.

Stage QA: with `stage:` in `factory.yaml`, a change goes to the Stage QA list when its PRs are merged (TUI tab `3`, or `factory stage`). Pick one or more and run them. The factory first reads which version stage runs, and starts only the ones that are there. Each gets a verdict: works, broken (with a drafted fix ticket that you start), or can't tell (one question for you). `+` adds the PR of another person.

Stores: `factory init <name> --repo <path>` makes one in `stores/<name>/` (git-ignored). A store kept in another place goes in `.ai-factorio/stores.yaml` (`stores: {name: /path/to/store}`; `$AI_FACTORIO_HOME` sets another folder for that file). Each store has its own sandboxes, named `ai-factorio-<store folder>-<key>`.

Which store a command uses:

1. `--store`: a store name or a folder.
2. `tui` and `web` ask, if there are several, with the last choice preselected. `$AI_FACTORIO_STORE` is offered too.
3. Other commands: `$AI_FACTORIO_STORE`, else the only store.
4. With several stores, `start` finds the store by the ticket prefix (`prefix:` in `factory.yaml`), else by the ticket file. `status <change>`, `approve`, `resume` and the other change commands find it by the change name. If two stores match, give `--store`. `explore`, `lab`, `prune` and `status` without a change always need it.
5. With no store at all: `../ai-factorio-store`, or `../dwizard-store` (the old name) if only that one exists.

Older setups: `$DWIZARD_*` variables and the `.dwizard/` folder are still read (D65).

```bash
go build -o bin/factory ./cmd/factory

./bin/factory start APP-1                     # ticket file: <store>/tickets/APP-1.md
./bin/factory status                          # all changes of one store; `status <change>` for one
./bin/factory approve <change>                # pass the intake gate
./bin/factory resume <change> [--answer "…"]  # after a halt, an escalation, or your merge
./bin/factory resume <change> --from apply    # rerun from a step
./bin/factory stop <change>                   # also stops the running agent step (D40)
./bin/factory prune                           # free docker space in the sandboxes; after a change it runs by itself and keeps images until the disk is over 70% full (D49)
./bin/factory accept <change> <step> --why "…"  # count a failing step as pass (your word)
./bin/factory explore [--new --label ..]      # a conversation with an agent in a sandbox; it writes tickets/<Id>.md, and <Id>-2, <Id>-3 for more tickets (D35, D48). TUI: L list, N new
./bin/factory lab                             # try experimental skills from lab/<store name>/.github/skills on the store's repos; reports in lab/<store name>/reports (D47). TUI: X
make tui                                      # opens on Home (0): ticket board, menu, today. 1 board: n ticket, L explore (N new), a approve, A answer,
                                              #   v accept, r rerun, x stop, o PR, i PR inbox, t pane, c checks.yaml, E factory.yaml, F finish (PR merged, or a review), P prune,
                                              #   R remove sandboxes, ? keys. Footer: sandboxes, free disk, today's cost. factory.yaml theme: auto|dark|light.
```

Before `start`, `resume`, `approve`, `explore` and `lab`, each repo in `factory.yaml` with `github:` is pulled (`git pull --ff-only`), so agents never plan on old code. It stops if a checkout is not on its `base` branch or the pull fails, and names every such repo. The repos are pulled at the same time. A big or slow pull can take as long as it needs, but one that shows no progress for 30 s is stopped and tried once more.

A run stops and waits for you in four cases, each with a Telegram message, if `telegram:` is set in `factory.yaml` (also sent: change done, and a step sent back to an earlier one):
1. **Intake and preflight passed:** read `changes/<c>/intake.md`, then `approve`. Preflight runs build and lint once on the base branch, so the approved checks have run (D44).
2. **Intake found the ticket unclear:** its questions are in the result; fix the ticket or `resume --answer`.
3. **Escalation:** rounds or budget used up, a reviewer says `needs-human`, or an agent failed.
4. **Merge:** review the PR on GitHub, merge it yourself, then `resume`.

A ticket is markdown with `Id:`, `Title:`, `Repos:` lines, then free text with acceptance criteria. An optional `Size:` line picks the flow (D38, D45): `quick` for a small fix, no line for an ordinary feature, `large` for several repos, a schema or API change, or a big feature (adds plan-review). Steps that belong to some flows carry `sizes:` in `pipeline.yaml`; a store's own `pipeline.yaml` must cover all three sizes.
Add a `## Proof` section to say how you want it proven: QA runs those steps first, as written (D33).
No per-repo check config: intake finds build, lint, and test in the repo and runs them in Docker (D32).

## PR inbox

While `factory web` or `factory tui` runs, the factory reads your open PRs each minute: review comments, comments, reviews, red checks and merge conflicts (D66). This starts when the change has a PR and ends when it is merged or closed.

- While the change runs, new items are only listed. You get a message at once only when another person comments.
- When the change waits (for example at `merge`), a read-only agent sorts the new items: **fix**, **reply**, **ignore**, or **you** (only you can do it, such as an approval), with a draft reply. You get one Telegram message.
- You choose. The web page shows the items in the ticket window; in the TUI press `i`.

```bash
./bin/factory inbox <change>                                   # read now and list the items
./bin/factory fix <change> --items rc123,ck1a2b --note "…"     # back to the builder; CI, QA and evidence run again
./bin/factory fix <change> --items rc123 --from propose        # large change: plan again
./bin/factory reply <change> --items ic456 --text "…"          # posted under your GitHub account
./bin/factory ignore <change> --items ic789
```

Choose all items first and run one fix: each fix round runs QA again. The model of the sorting agent is `models: { triage: … }` in `factory.yaml`, else the agent's model. An error of the last read is in `<store>/logs/inbox.log`.

## Project settings

The factory code holds no project setting. All of it is in the store (D59); `factory.example.yaml` shows each one.

| In the store | What |
|---|---|
| `factory.yaml` `mcp:` | MCP servers and the sandboxes that get them. No server is automatic, `office` too. |
| `factory.yaml` `network:` | Hosts that `thinker`, `builder` or `checker` may reach. It can only allow: GitHub hosts and wildcards are refused. |
| `factory.yaml` `setup:` | Shell commands for `builder` and `checker` that install the project's tools. The factory installs only `gh` and the agent CLI, no programming language. |
| `instructions.md` (optional) | Text that the runner puts in the prompt of every pipeline agent. |

- A change in `mcp:`, `network:` or `setup:` needs new sandboxes (`R` in the TUI, or `sbx rm -f`). If you remove the thinker, the explorer conversations in it are deleted. Tickets and results stay in the store.
- `setup` runs as root, and `instructions.md` goes to every agent. Put no secrets in them.

## Explorer first (D43)

You talk to one agent: the explorer (`factory explore`). It owns the feature, writes the ticket and its
`## Decisions`, and answers the questions of the headless phases. You are asked only when it cannot answer.

Setup: `factory init` copies `skillsets/spec-driven/explorer-role.md` to `AGENTS.md` in the store. The explorer reads it first.

### Who talks to whom

The sandboxes never talk to each other. The runner on the host is the only messenger. The store is the mailbox.

```
 HOST
 +----------------------------------------------------------------+
 |  RUNNER (factory process)                                      |
 |     | sbx exec                    | sbx exec                   |
 |     v                             v                            |
 |  +-----------+   +--------------------------+   +-----------+  |
 |  | builder   |   | thinker                  |   | checker   |  |
 |  | apply     |   | intake, propose          |   | qa,       |  |
 |  | (headless)|   | EXPLORER session explore/N|  | review    |  |
 |  +-----------+   +--------------------------+   +-----------+  |
 |        \                     |                       /         |
 |         +-------- /store (changes/ is writable) -----+         |
 |   changes/<c>/ticket.md  answers.md  consult/<k>.json          |
 +----------------------------------------------------------------+
```

### One question, from start to answer

```
 PHASE (headless)            RUNNER                    EXPLORER
   |                           |                          |
   | verdict needs-human /     |                          |
   | unclear + question        |                          |
   |-------------------------->|                          |
   |                           | real question? limits ok?|
   |                           | explorer for ticket?     |
   |                           |--- consult prompt ------>|
   |                           |    (question, ticket,    | reads ticket, answers.md,
   |                           |     answers.md, repos)   | repo code, project rules
   |                           |<-- consult/<k>.json -----|
   |                           |    {"answer": ".."}      |
   |                           |    or {"ask_human": ".."}|
   |                           |                          |
   |      answer:  append to answers.md, notify (quiet), run the unit again
   |      ask_human or no answer: wait, notify you with the explorer's question
```

What always goes to you, with no consult: a question of `qa`, a question of `apply` after its work was sent back (D55), budget spent, `max_rounds`, credit cap, agent errors, the merge.
Limits: 1 consult per unit visit, 3 per change. No explorer session for the ticket: you are asked.

### Your explorer terminal is open or closed

The runner checks the lock of the conversation (`explore/<n>.lock`).

```
                          lock held? (you have the conversation open)
                          |no                          |yes
                          v                            v
                 resume the explorer              which agent?
                 session headless                 |claude            |copilot
                 (same session, the               v                  v
                 explorer sees the consult)   resume with        own session consult/<n>
                                              --fork-session     (a copy cannot be made):
                                              (a copy: your      reads the explorer history
                                              chat is not        read only, never writes
                                              touched)           into your open session
```

- claude: `claude -p --resume <sid> --fork-session`. The copy has the full context of the explorer.
- copilot: no fork flag. The consult session `consult/<n>/<change>` reads
  `/home/agent/.copilot/session-state/<sid>/events.jsonl` of the explorer. Its answer is not in your chat.
  The explorer learns it from `answers.md`.

### Files

```
 changes/<c>/
   ticket.md      the ticket, with ## Decisions from the explorer
   answers.md     every answer, source human or explorer. A rerun never rewrites it.
   consult/<k>.json   the raw reply of consult k
   logs/consult-<k>.log
```

Every phase reads `answers.md`. They stay in the store, not in the PR comment (D50).
## Web page

`factory web` serves the store in a browser. It reads the same files as the TUI and starts the same
`factory <verb>` commands for actions, detached, with output in `logs/web-<verb>.log`.

- **The map.** Stations are the steps of the pipeline. The Hub holds the work that waits for you: to answer, or to merge. A done ticket leaves by rocket.
  A box that a check sends back takes the red belt of its row. While it is in repair, its tooltip says which check sent it back and why.
  A box label is the ticket id. A place shows the longest wait first and counts the rest as `+N`.
- **The Lab** has its own platform, with no belt. Its lights and machines are on only while a `factory lab` session runs.
  A click shows its skills, its reports and the command. The page is read only here: a session needs a terminal, the one of the page or your own.
- **Camera.** Drag: turn. Right drag, `W A S D` or arrows: move. Mouse wheel: zoom. `0`: full view.
- **The Control room** stands below the Lab. A click opens the factory data: all recorded runs of all projects in one table.
  Filter by period, project and unit, group by step, model, ticket or project, and click a name to see its single runs.
- **The dock** at the bottom: Needs you, In work and Merged (with search) open a list of tickets. Start ticket, Data and Terminal (with `--terminal`) are next to them.
- **A ticket window** has four tabs: Summary (the question and your actions first), Steps (each run and its log), Files, Activity.
- The map needs WebGL. Without it, the lists and windows still work. The page loads nothing from the internet.

```bash
make web && make build                        # web/dist needs Node once; go build works without it
./bin/factory web [--addr 127.0.0.1:7070]     # prints: open http://127.0.0.1:7070/?token=…
```

- It listens on `127.0.0.1` by default. From another machine, use an HTTPS proxy (see "On a server") or an SSH tunnel, not `--addr 0.0.0.0`.
- You log in once per browser: open the printed link, or type the token. The login is a cookie for 30 days. Without it the page shows
  nothing of the store. Every action (POST) also needs the token; the page adds it. A script sends the header `X-Factory-Token`.
- The token is random at each start. To keep it, set `AI_FACTORIO_WEB_TOKEN` (at least 20 characters, `openssl rand -hex 24`). A new token ends all logins.
- Live updates: the page listens on `/api/stream` (server-sent events; the server checks the store every second).
- Dev: `./bin/factory web` in one terminal, `cd web && npm run dev` in another (Vite proxies `/api`).

### Terminal in the page

`./bin/factory web --terminal` adds a **Terminal** button to the dock: a shell on the machine of the factory, for `factory explore`,
`factory lab`, `gh`, `git` and the rest (D67). It needs `ttyd` and `tmux` (macOS: `brew install ttyd tmux`).

- The shell opens in the factory folder, with `factory` on `PATH` and `AI_FACTORIO_STORE` set to the store of the page.
- Close the window, the tab or the laptop: the session keeps running, and the button opens it again, also from another device.
  A restart of `factory web` does not end it. A reboot does; `factory explore` can then continue its last conversation.
- The mouse wheel scrolls back, `q` returns. To copy, hold Shift (Option on a Mac) and select.
- From your own terminal: `tmux -L ai-factorio attach`.
- **Everyone with the token has a full shell** with your logins and keys, all in the same session. Without the flag there is no shell.

### On a server

For a machine that you cannot reach with SSH. The factory runs on the machine itself, not in the Docker image, with an HTTPS proxy in front.
First check that `sbx version` and one sandbox work there: sandboxes are small virtual machines, so the server must allow virtualization.

`/etc/systemd/system/factory.service`:

```ini
[Service]
User=factory
WorkingDirectory=/home/factory/ai-factorio
# AI_FACTORIO_WEB_TOKEN=...   (chmod 600)
EnvironmentFile=/etc/factory.env
ExecStart=/home/factory/ai-factorio/bin/factory web --terminal --host factory.example.com --store my-app
Restart=always
# a restart of the page must not kill tmux and running agents
KillMode=process

[Install]
WantedBy=multi-user.target
```

The user needs a login shell. Set `Environment=PATH=...` if `sbx`, `gh`, `ttyd` or `tmux` are not in the default `PATH` of systemd.

`Caddyfile` (gets the certificate by itself, and passes the host name and WebSocket on):

```
factory.example.com {
	reverse_proxy 127.0.0.1:7070
}
```

- `--host` allows this one name; requests for other names are refused. Another proxy must keep the `Host` header, set `X-Forwarded-Proto` and pass WebSocket on.
- If the proxy can also ask for your company login or limit the addresses, use that: the token is the only lock of the factory itself.

### Web page in Docker

The image holds the binary, `pipeline.yaml` and `skillsets/`. You mount the store.

```bash
make docker                                   # docker build -t ai-factorio-web .
docker run --rm -p 127.0.0.1:7070:7070 \
  -v "$PWD/../ai-factorio-store:/work/ai-factorio-store:ro" ai-factorio-web
docker logs <container>                       # the line with ?token=…; open it with 127.0.0.1:7070
```

- The image is a viewer. Actions start `factory <verb>`, which needs `sbx`, `gh` and the agent CLIs on the host,
  so they do not work in the container. Run them from the host (`./bin/factory` or `make tui`).
- The store is mounted read-only (`:ro`). The image runs as a non-root user.
- Publish the port on `127.0.0.1` only: in the container the server listens on all interfaces, so the
  loopback Host check is off, and only the login protects the page. `--terminal` does not work in the image.

## How a step works

```yaml
- id: qa                       # pipeline.yaml
  per: repo                    # once per change, or once per target repo
  kind: agent                  # agent | cmd | human
  skill: review
  agent: claude
  sandbox: checker
  done: { result: true }       # result | pr_open | cmd
  verdict: { pass: next, changes: { back_to: apply, max_rounds: 3 }, needs-human: escalate }
```

1. The runner writes `changes/<c>/ctx/<step>--<repo>.json` and starts the agent with a short prompt:
   follow `/skillsets/<set>/skills/<skill>/SKILL.md`, read the ctx, plus the feedback of last round's failures.
2. The agent writes `changes/<c>/results/<step>--<repo>-r<n>.json`: `verdict`, `summary`, `feedback`.
   Reviewers also set the PR label `<step>:<verdict>` and one summary comment.
3. The verdict picks the next move. `changes` sends the work back with the `feedback` text. A verdict the step
   does not list escalates.

Cmd steps (`preflight`, `ci`, `evidence`) run `run:` with `sh -c` in the builder clone; exit 0 is `pass`.
Placeholders: `{checks.<name>}`, `{change}`, `{repo}`, `{pr}`, `{base}`, `{github}`.

## Work on skills

Skill sets are mounted read-only and live into every sandbox at `/skillsets`. Save a file, and the next step sees it.

```bash
./bin/factory try intake --change <c>                 # run one skill as one step, state untouched
./bin/factory try qa --change <c> --repo dwizard-mock
./bin/factory ctx <c> dwizard-mock                    # the JSON the agent gets
```

Every SKILL.md starts by reading the ctx JSON and ends by writing `result_file`. Shared rules live once in
`shared/conventions.md`; artifact rules and templates in `artifacts/`. To try another method, copy
`skillsets/spec-driven` to `skillsets/<name>` and set `skillset: <name>` on a step or in `factory.yaml`.

## Sandboxes and agents

| Sandbox | Agent (its image) | Steps | Can |
|---|---|---|---|
| `thinker` | copilot | intake, propose, plan-review | read repos, write `changes/`, no GitHub writes |
| `builder` | copilot | apply, preflight, ci, evidence | own clone per change, push, open PRs |
| `checker` | copilot | qa | PR clone, comment and label, no push or merge |

One agent per sandbox (D30): sbx logs an agent in only inside its own image. `pipeline.yaml` is checked against it.
Built on first use (about 5 minutes each), then reused. They hold no programming language until the store's `setup:` installs one. Agents run without permission prompts
(`--dangerously-skip-permissions`, `--yolo`): the sandbox is the boundary.

## Budgets

Per step: `claude --max-budget-usd`, `copilot --max-ai-credits` (minimum 30), and a timeout. Per change: the runner
sums cost in `state.json` and escalates past `budget.change_usd` / `budget.change_credits`. Set in `factory.yaml`.

## Change folder

`ai-factorio-store/changes/<change>/` holds everything about one change: `ticket.md`, `intake.md`, `proposal.md`,
`design.md`, `tasks.md` (one `## <repo>` section per repo), `reviews/`, `results/`, `ctx/`, `logs/`,
`state.json`, `events.jsonl`. Nothing about a change lives anywhere else.

## Folders

```
pr-projects/
  ai-factorio/         this repo: runner, CLI, TUI, pipeline, skill sets
  ai-factorio-store/   tickets/ and changes/ (one folder per change), factory.yaml
  dwizard-mock/        mock Go service, private GitHub repo, the factory's test target
  dwizard-mock-client/ mock Go client of it, for changes across two repos
```

| Path | What |
|---|---|
| `pipeline.yaml` | The steps, in order. Add or change a step here, never in Go. |
| `factory.example.yaml` | Store config with comments: repos, checks, budgets, agents. The real one is `ai-factorio-store/factory.yaml`. |
| `skillsets/spec-driven/` | The skill set: `skills/<name>/SKILL.md`, `artifacts/` (rules + templates), `shared/` (writing style, conventions). |
| `cmd/factory/` | The CLI. |
| `internal/config` | Loads and checks `factory.yaml` and `pipeline.yaml`. |
| `internal/run` | The runner: steps, done checks, the fix loop, gates, budgets, state. |
| `internal/ctx` | The ctx JSON each agent reads first. |
| `internal/sandbox` | sbx sandboxes, agent command lines, cost parsing. See [sandbox/README.md](../sandbox/README.md). |
| `internal/tui` | `factory tui`. |

## Tests

```bash
go build ./... && go vet ./... && go test ./...           # fake agents, no sbx
AI_FACTORIO_SMOKE=1 go test ./internal/sandbox -run Smoke -v -timeout 30m   # one throwaway sandbox
go test ./internal/tui -update                            # rewrite the TUI golden files
```

## Known limits

- One GitHub token reaches all three sandboxes; the thinker and checker are limited by network rules only.
- The checker can still merge through GraphQL (needed for comments and labels).
- The checker can write all of `changes/`, not only `results/` (sbx mounts folders, not globs).
- At most `qa_slots` QA steps (default 2) run at once on the Mac, all stores together. The others wait, in no fixed order (D56). `factory try` does not wait.
- Per-repo steps run repo after repo, not in parallel. `factory stop` kills a running agent step; a cmd step (preflight, ci) runs to its end.
- Plan-review runs on the same agent as propose (copilot), with its own `model:` in `pipeline.yaml`.
- The PR inbox is read only while `web` or `tui` runs. A resolved review thread stays listed until you ignore it. Review changes (`Size: review`) have no inbox.
- Not in v1: deploy and monitoring, auto-merge.

## More pictures

The terminal in the light theme (`theme: light`), and the older web board (switched off for now):

![Terminal, light theme](screenshots/tui-home-light.png)

![Web home](screenshots/web-home-dark.png)

![Web board, dark](screenshots/web-board-dark.png)

![Web board, light](screenshots/web-board-light.png)
