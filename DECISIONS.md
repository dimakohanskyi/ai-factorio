# ai-factorio: decisions

A software factory that is independent of any one project and of OpenSpec.
Built next to an older factory, not inside it.

Status: **decided** = you said so. **proposed** = my recommendation, not yet confirmed.
**open** = needs your answer before we build.

---

## Decided

| # | Decision | Why |
|---|---|---|
| D1 | The factory lives in its own folder, `pr-projects/dwizard-factory`. Nothing in other projects changes. | The older factory is in use; changes there are harmful. |
| D2 | The factory must not depend on one project or on OpenSpec. | Today both are hardcoded in the runner, the phase scripts and the skills. This blocks experiments with other skill sets. |
| D3 | Editing a skill must take effect at once, with no rebuild. | Today one skill edit needs 5 build steps: build fork, generate skills, bun binary, template x3, recreate sandboxes. |
| D4 | No OpenSpec CLI. The factory has its own CLI. | Skills use about 14% of the OpenSpec CLI (6.9k of 49k lines). The rest is install, stores, legacy, completions. |
| D5 | A skill is a folder, not one file: method, artifact rules, templates, references. | Measured in the fork: in `openspec-propose`, about 55% of the text is CLI plumbing and 41% is method. The artifact rules sit in `schema.yaml`, not in the skill. |
| D6 | The pipeline contract follows the reference factory diagram: requirements + intake gate + spec, builder, verification (static, scripts, tests, AI review, UAT) with a defect loop, evidence bundle + PR, deploy/monitor, kaizen loop. | Q1. The shape is fixed by the diagram. |
| D7 | Experiments start with skill text only: same pipeline, different skill content. | Q1. Different pipeline shapes are not a v1 need. |
| D8 | Agents run in sbx sandboxes from v1. | Q2. Same safety as the older factory. |
| D9 | v1 runs claude and copilot. codex, opencode and others come later; the design must not block them. | Q3. |
| D10 | Change folders (agreement, proposal, tasks, reviews) live in a separate store folder, outside the repos and outside the factory code. | Q6. Allows multi-repo changes later. |
| D11 | v1 stops at the evidence bundle + PR. A human merges. Stage 4 (deploy, canary, telemetry, auto-merge) stays a placeholder in the contract. | Stage 4 answer. |
| D12 | Each phase writes one result file (verdict + note), which the runner reads. Reviewers also set a PR label so GitHub shows it. | Q4. |
| D13 | Intake gate: an intake skill checks the ticket for completeness and consistency and lists gaps. Unclear tickets halt with questions. You approve the start. | Q7. |
| D14 | The factory is tested only on a mock repo made for it. No repos of other projects, project data or tooling is used. | Q5. |
| D15 | The mock repo is a new private GitHub repo (name to pick, e.g. `dwizard-mock`), so PRs and labels are real. Created only after you confirm. | Mock repo answer. |
| D16 | The mock repo is a small Go service, so lint, build and test gates have real work: `go vet`, `golangci-lint`, `go test`. | Mock stack answer. |
| D17 | v1 tickets are markdown files in the store. No Jira in v1; other sources (Jira, GitHub issues) come later behind the same contract. | Tickets answer. |
| D18 | Budgets stop a run on: time per phase, cost per phase, cost per change. Hitting one escalates to you. | Q8. Cost limits need the agent CLIs to report usage: to verify for claude and copilot. |
| D19 | The runner is written in Go. | Was P10. |
| D20 | v1 interface: CLI commands plus a small TUI. | Interface answer. |
| D21 | Kaizen loop is not in v1. Run logs (results, defects, costs) are kept so it can be added. | Kaizen answer. |
| D22 | A new step is added by editing `pipeline.yaml` only, no Go code. Each step declares `skill`, `sandbox`, `done`, `on_fail`. The runner has about 4 generic done checks: `file` + regex, `pr_open`, `pr_label`, `cmd`. | Was P1, P2. The older factory needs 4 file edits per new step. |
| D23 | Skill sets are folders in `skillsets/<name>/`, shared read-only into sandboxes. A saved edit is seen by the next step, with no build. The prompt names the skill path, so two sets can run in one sandbox. | Was P3. |
| D24 | From the OpenSpec fork, copy only the real instructions into `skillsets/spec-driven/`: skill method, artifact rules + templates, writing style, conventions. Drop the openspec-tool parts. `factory ctx <change> <repo>` gives the agent paths and repo info as JSON instead. | Was P4, P5. The fork stays unchanged. |
| D25 | Cheap checks (lint, build, tests, plan check) run before AI review. Any failing check, AI review and QA included, sends its error text back to the builder, up to a round limit, then asks you. | Was P6, P7. |
| D26 | All OpenSpec skills move into `skillsets/spec-driven/` in one go, not reviewers first. | Was P8. |
| D27 | Lead chat is not in v1: you start work with CLI/TUI commands. | Was P9. |
| D28 | One change can span several repos in v1 (one plan, one PR per repo). | Was P9: you kept it in. |
| D30 | (Replaced by D34: all three sandboxes run copilot.) Each sandbox runs one agent, built from that agent's sbx image: thinker = claude, builder = copilot, checker = claude. `pipeline.yaml` is checked against it. Cross-model review stays where it matters: copilot writes code, claude reviews it. | Found in the first real run: sbx authenticates the copilot API only in a copilot-image sandbox. |
| D31 | Replaces the PR part of D12. Agents set no PR labels and post no summary comments: reviewers write `reviews/<step>--<repo>.md` in the store and comment inline only where a human must decide. The `evidence` step (a script) posts one short PR comment (a table: step, verdict, rounds, summary, cost) and the label `dwizard:ready`. No `agent:*` or `workflow:*` labels. | First real runs: 6 labels and 4 comments (~10k chars) per PR. Nothing read the labels; the agents read the store, not the comments; the evidence comment was raw JSON. |
| D32 | Intake finds each repo's build, lint and test commands (CI, Makefile, package.json, AGENTS.md) and writes `changes/<c>/checks.yaml`. They apply without approval. They run in Docker (`docker run` with an image from go.mod, .nvmrc, pyproject.toml, or the repo's own Dockerfile/compose), so no toolchain is preset in the sandboxes. Cmd steps still run them as scripts. `checks:` in factory.yaml is an optional override. | No per-repo config; any stack. Scripts stay free, the same each round, and unable to fake a pass. Every sbx has Docker with registry access (tested). |
| D33 | A ticket can have a free-text `## Proof` section: how the human wants the change proven. Intake copies it into intake.md. QA runs each proof step first, as written, and records the real output; a step it cannot run makes the verdict `not-verified`. The evidence comment shows the proof results first. | The human states the proof they trust; QA no longer guesses it. |
| D34 | Replaces D30. All three sandboxes (thinker, builder, checker) run copilot. `claude` stays a supported agent in the code (agent lines, cost parsing, TUI), but no sandbox in the table runs it. Models are set per step in `pipeline.yaml` (`model:`). | The owner uses GitHub Copilot only (the model set of an earlier try: implementer gemini-4-neon, code-review claude-sonnet-5.5, qa gpt-6.1-terra). Cross-model review now means different models, not different agents. To use claude again, change the agent in the `boxes` table in `internal/sandbox/sbx.go`. |
| D35 | Exploration is an interactive session in the thinker sandbox, not a pipeline step: `factory explore [--new]` (TUI: `L` continue, `N` new). The agent reads all repos, talks with the owner and writes `tickets/<Id>.md`; `<store>/AGENTS.md` is its role file. Only the thinker mounts `/store/tickets` rw. Conversations are listed in `<store>/explore.json`: number, label and a reserved ticket Id each (no two share an Id). `<store>/explore/<n>.lock` holds the pid of the terminal that has one open; a second terminal is refused. | The owner explores and decides before a ticket exists (the old `lead`). A ticket is copied to `changes/<c>/ticket.md` at start, so a pipeline agent that edits `tickets/` cannot change a running change. A fourth sandbox was not needed. |
| D36 | Stores are listed in `.dwizard/stores.yaml` in the factory repo (git-ignored), so all factory data stays in one place. `factory tui` without `--store` asks which store to open (default: the last one) and remembers it. Sandboxes are named `dwizard-<store folder>-<key>`, one set per store. | A sandbox's mounts (repos, store) are fixed when it is created, so one shared `dwizard-thinker` served the wrong repos after a store switch. A silent fallback to `../dwizard-store` also opened the wrong project. `$DWIZARD_STORE` and `--store` still work. |
| D37 | Intake only finds the build, lint and test commands (and writes `checks.yaml`); it does not run them. The `build`, `lint` and `test` steps run them. Changes D32, which had intake run each command once on a copy of the repo. | On a big repo, intake ran the full build, lint and `go test -race` in a 2 GB sandbox: 30 minutes, out-of-memory errors, and the same work again in the later steps. The cost: a wrong command is found by the first cmd step, which sends the work back to apply with the error text. |
| D38 | Two flows in one `pipeline.yaml`. A step may have `sizes: [normal]` or `[quick]`; no `sizes` = both. The ticket line `Size: quick` picks the quick flow (default normal); the runner saves it in `state.json` and uses `Pipeline.For(size)` for that change. Quick = intake → apply (skill `quick`: brief, code, PR) → build → lint+test → qa → merge. Skipped: propose, plan-review, code-review, verify, evidence. The quick step has the id `apply`, so every `back_to: apply` works in both flows. Each size's pipeline is validated at load. | The older factory had `SIZE=quick\|normal\|risky`. Not every change needs a spec and a deep review. qa stays, because it is the check against the intent. The skill `quick` itself stops with `needs-human` when the change meets an escalation rule. Not built: switching a running quick change to normal. |
| D39 | Jira, first version: a store may have `jira: {site, project, type}` in `factory.yaml`. Then the thinker sandbox is created with the `atlassian` MCP (`--static-mcp`; builder and checker get none). The explorer creates the Jira task after the owner says yes, assigns it to the current Jira user unless the owner names someone else, and writes `Jira: <KEY> <url>` into the ticket (rules in the store's `AGENTS.md`). Never create an unassigned task. Nothing else reads the key yet. | The older factory did the same (MCP on the host gateway, per sandbox). The risk: the pipeline steps in the thinker (intake, propose, plan-review) can also reach Jira; only their skills stop them. Option 2 (the factory creates the task with a token, no agent access) stays open. Done (D41): the factory reads the `Jira:` line of the change's ticket.md into ctx `jira` and `jira_url` (key format checked), and the PR body gets a `Jira:` line. Later: key in branch, commit and PR title. |
| D40 | Faster rounds and a clean disk. (1) `checks.yaml` format 2: per repo `image`, `setup` (tools only, never the repo), `cache` (dirs kept in `dwizard-cache-*` volumes) and plain check commands. `ctx.Checks` wraps each check into one command that commits `image` + `setup` as `dwizard-check:<hash>` the first time in a sandbox and then runs the check in it. Format 1 (full `docker run` strings) still runs as before. The ctx has `checks_format: 2`, and intake writes format 2 only when it sees that field, so an older binary never gets format 2. (2) apply and quick run build, lint and only the tests of changed files; QA uses the `test` step result and does not run the full suite again. (3) An agent at its credit cap (exit 0, no result, copilot "next model call is final") gets a `needs-human` result at once. (4) `state.json` keeps the pid of the runner; `factory stop` interrupts it and kills the agent in the sandbox by session id; approve, resume and accept refuse while it lives. (5) When a change is done, the runner prunes docker in every sandbox of the store (unused images except check images younger than 7 days, stopped containers, volumes other than `dwizard-cache-*`); `factory prune` does the same by hand. (6) builder 4 CPUs, 6 GB. | Measured on a Python API repo: the lint and test steps took 7.5 min each for 18 s of work (apt-get and pip install poetry in every `docker run`), and one round ran the suite 4-5 times (apply, test, QA on head, base and without the change). 3 of 4 finished apply runs stopped at the 50-credit cap without a result and waited 2 min, then escalated. A resume 2 s after a stop started a second agent in the same clone. Docker images and volumes in the sandboxes reached about 13 GB. |
| D29 | The mock GitHub repo is named `dwizard-mock` (private). Created only after you say go. | Mock name answer. |

## To check before build

| # | What | Why |
|---|---|---|
| C1 | ✅ Do claude and copilot CLIs report tokens/cost per run in a form the runner can read? | Yes. Per-step cap is built in: `claude --max-budget-usd`, `copilot --max-ai-credits`. Both have `--output-format`; the runner sums cost per change. Note: dollars vs credits, so limits are set per agent. |
| C2 | ✅ Multi-repo (D28) needs a second mock repo to test. Name and stack? | `dwizard-mock-client`, Go: a client of `dwizard-mock`'s API. Private, created only after you say go. |
| C3 | ✅ Which OpenSpec skills are in "all"? | Only what the pipeline runs: explore, propose, plan-review, apply, quick, code-review, review, verify, update-change, learn, retro. Skipped: onboard, ff-change, continue-change, new-change, the `openspec` router. `intake` is new (D13): written from scratch, not copied. |

## Open questions

Answers go here as they come.

| # | Question | Answer |
|---|---|---|
| Q1 | Experiments: swap one phase's skill, or whole different pipelines? | Pipeline = the diagram; experiments = skill text. → D6, D7 |
| Q2 | Keep sandboxes (sbx) in v1, or run agents on the host first? | sbx. → D8 |
| Q3 | Which agent CLI(s) must v1 run: copilot only, or claude/codex too? | All later; claude + copilot first. → D9 |
| Q4 | Verdicts: PR labels (visible on GitHub) or one result file per phase? | Result file + PR label. → D12 |
| Q5 | First target repo to test the factory on? | A mock repo, nothing from other projects. → D14 |
| Q6 | Where do change folders live: in the factory, in each repo, or a separate store? | Separate store. → D10 |
| Q7 | Intake gate: you approve by hand, or an automated completeness check first? | AI check, then you approve. → D13 |
| Q8 | Budget limits: tokens/credits per phase, per change, or only time? | All three. → D18 |

## D41 · A PR merged on GitHub ends its change

A person can merge a PR before the pipeline gets to its merge step (for example while QA waits for
"not-verified"). Before, the change then waited at an old step for ever. Now the runner asks GitHub
before each unit: when every PR of the change is merged, it marks the change done ("PR merged on
GitHub" in intake.md and the events) and prunes docker, as at a normal end. `factory finish <change>
--why ..` does the same by hand (also for a closed PR). The TUI asks GitHub every 60 s and shows
"PR merged · F finish". A gh error counts as "not merged": the pipeline then goes on as before.

## D42 · Fewer review reruns: qa not-verified goes on, code-review once, plan-review in one round

Review of the runs of 2026-12-18 (3 changes, 36 review runs): about half of the review credits found
nothing. Three changes:
- **qa `not-verified: next`.** not-verified means no FAIL and no finding, only checks that QA cannot
  run here (no live DB, no dedicated sandbox). A rerun gave the same answer 5 times. The evidence
  comment now lists the NOT VERIFIED rows of the QA PROOF table as "Open proof" and its header says
  "checks pass, proof needed". The human proves them on the PR.
- **code-review `once: true`.** 9 runs, 0 real findings; qa found every bug. A step with `once`
  reuses its last `pass` when the pipeline comes back to it (event `skip`). After `changes` it runs again.
- **plan-review finds everything in round 1** and reports only what breaks the build, a check, or
  intake.md: no task grouping, numbering, or split findings. The best finding of one change came
  only in round 6.

## D43 · The explorer answers questions of headless phases

The human talks to one agent: the explorer (interactive `factory explore` session, linked to the ticket in
explore.json). It owns the feature. When a headless phase ends with `unclear` or `needs-human` (a real
question), the runner asks the explorer before the human:
- **Resume.** The runner resumes the explorer session headless (when the owner's terminal is open: claude
  forks the session; copilot cannot fork, so the consult runs in its own session `consult/N` and reads the
  explorer's history file read only; the explorer learns the answer from `answers.md`). The explorer writes `changes/<c>/consult/<k>.json`:
  `{"answer":".."}` or `{"ask_human":".."}`.
- **Record.** The runner appends every answer to `changes/<c>/answers.md` (source `human` or `explorer`),
  sets it as the note, and runs the unit again. Skills read `answers.md`.
- **Limits.** 1 consult per unit visit, 3 per change.
- **Always human.** Budget, max_rounds, credit cap, and agent errors. Also: no explorer session for the ticket.
- **Role.** `skillsets/spec-driven/explorer-role.md`: never guess, check the code, fit the repo architecture
  and rules, cite evidence, `ask_human` when the answer is not clear or changes scope.
- **Evidence.** The PR comment lists the explorer answers.

## D44 · Tool versions come from the repo; a preflight run proves the checks before apply

Intake only reads files, so its `checks.yaml` is a guess. It wrote `golangci-lint@latest` in a `golang:1.24`
image twice; the newest release needs Go 1.26, so no check could run and apply ended `not-verified` after
its credits were spent.
- **Skill rule.** Intake copies tool and language versions: CI config first (`setup-go`, lint action
  `version:`, `container:`, first matrix entry), then repo files (`.tool-versions`, `.golangci.yml`, `go.mod`,
  lockfiles), then a fixed number named in Gaps as `checks: unsure - ...`. Never `@latest` or `latest`.
- **Step `preflight`** (`cmd`, per repo, builder sandbox, after intake): `{checks.build} && {checks.lint}` on
  the untouched base branch. A failure goes back to intake once, with the log as feedback (`max_rounds: 1`),
  then escalates. `test` is left out: too slow. The clone and the cached check image it makes are reused by apply.
- **Gate.** `gate: approve` moved from intake to preflight: you approve checks that ran. Intake `unclear`
  still halts.
- **Override.** `checks:` in factory.yaml still wins per key, and is the fix for a repo with no CI.
- **Not built.** A CI-YAML parser (the agent reads YAML), a validator that only looks for `@latest`, a full test run.

## D45 · Three sizes, one reviewer, one ci step

Trace of 6 runs: code-review gave 1 finding in 9 attempts (a commit subject that was too long), verify
never ran, qa found every real code and test defect, and every build, lint, or test failure was
infrastructure. Changes D38 and parts of D42:
- **Size `large`.** propose → plan-review (1 send-back) before apply. `normal` (default) has propose but
  no plan-review. `quick` is unchanged before apply. Use `large` for several repos, a schema or API change,
  or a big feature.
- **code-review and verify removed**, with their skills. The `review` skill (step `qa`) now also checks
  scope, size, and reuse. Compatibility tests may pass without the change.
- **Step `ci`** replaces build, lint, and test: one command after another, so two checks never share a
  clone at the same time.
- **evidence** runs in every size.
- **Risk accepted.** One AI reviewer instead of two, and no plan check for normal changes.
- **Upgrade.** Open changes keep a step position from the old pipeline: start them again, on their
  branch, do not resume them. A store's own `pipeline.yaml` must cover all three sizes.

## D46 · Review flow for existing PRs, dry run

`Size: review` with `PR: owner/repo#n` lines: pr-intake → ci → qa → verdict.
- **Opt-in size.** Only steps with `sizes: [review]` run in it, so older pipelines are unchanged.
- **Intent from people.** pr-intake takes it from the ticket, Jira, or the PR text, never from the diff.
  Unclear halts, and the explorer is not asked.
- **Dependencies.** Repos of factory.yaml that use the changed contract; qa runs them against the PR build.
- **verdict is a script**, not an agent. It comments "would approve" or why not: ci and qa pass, head
  unchanged, not a fork, not your own PR, at most 800 changed lines, no risky paths, required checks green.
  It never approves. Turning approval on is a later decision, after its verdicts match yours. Before
  that: a required check that has not reported yet looks like "none required".
- **Existing sandboxes. Risk accepted.** The PR's code runs in `checker`, with your GitHub credential,
  every repo mounted, the changes folder writable, and state that outlives the run. It could approve or
  merge over GraphQL, or forge a verdict. A REST deny rule for reviews is only partial protection.
- **New commits:** `factory resume <change> --from ci`.
- **Closing:** `F` finishes any review that is not running. A done change cannot be resumed.
- **Commits without a PR:** `Range: owner/repo base..head` reviews merged work (main before a release) or a
  branch. One per repo, instead of `PR:`. Both refs are pinned to SHAs; ctx `base` is the start commit.
  verdict posts nothing: ci and qa pass is "ready to release", and the answer stays in the change.

## D47 · Skill lab

`factory lab` (TUI: `X`) tries experimental skills without making them part of the factory.
- **Place.** `lab/` in the factory source tree, gitignored. Skills in `lab/.github/skills/`, reports in
  `lab/reports/<store>/`. Promotion into `skillsets/` is a normal PR.
- **Sandbox.** One `lab` sandbox per store: `lab/` rw, store and repos ro, no changes/, tickets/, /skillsets,
  shared skills or MCP (no Jira; only `office`, if registered). No GitHub writes. Not a pipeline sandbox.
- **Risk accepted.** A skill can read every mounted file, `.env` included, and reach the network.
- **Later.** Unattended runs, factory skills mounted to compare, a Go toolchain.

## D48 · One explorer conversation, several tickets

Changes D35 (one ticket per conversation). The owner had to open a new conversation and paste the context for each
part of a feature.
- **Ids.** The reserved Id is the first ticket (`T-19`). Further ones add a suffix: `T-19-2`, `T-19-3`. The Id names its
  conversation, so there is no new state, and two conversations cannot take the same Id.
- **Consults.** A question about `T-19-2` goes to the conversation of `T-19`. Changes of one conversation can ask at the
  same time, so a consult holds the lock `explore/<n>.lock`. If the lock is taken: claude forks, copilot uses its own
  session `consult/<n>/<change>`. The owner cannot open the conversation during a consult.
- **Order.** The factory does not know the start order. The ticket says it in a `Start after:` line, for the owner.
- **Jira.** One task per ticket, always assigned (D39).

## D49 · Fixed checks per repo, and images that stay

Measured on 2026-12-23: 60-90% of a preflight on a big Go repo was `go install golangci-lint` from source (2-5 min).
Intake wrote four different setups for that repo, each its own image of up to 2.7 GB, and the builder disk got full.
- **Fixed checks.** A repo that gets many changes has `checks:` in factory.yaml (image, setup, cache, commands). It
  wins over what intake writes. Install the linter as a released binary. Update the block when CI changes a version.
- **Prune.** After a change, images go only when the docker disk is over 70% full; over 85% unused check images go
  too. Changes D40 (5). `factory prune` still cleans at once.

## D50 · QA levels, fewer not-verified results, a short PR comment

Review of 27 QA runs: 13 were `not-verified` with no defect. About 8 came from our own rules or from QA that stopped
too early. One PR said "ready to merge" while a proof step was open.
- **Level.** Ticket line `QA: light|stack`, default `stack`, separate from Size. `stack` starts a minimal local stack
  with the PR code and sends real requests. QA can raise the level, never lower it.
- **ci is proof** of build, lint and the full suite. QA never repeats them, also not for a `## Proof` step.
- **Base failures** are notes. One check per criterion. A test proves only behavior that is not visible from outside.
- **Recipe.** `rules.qa` of a repo in factory.yaml says how to start its stack (existing field, no new code).
- **Access** (staging, keys) is asked by intake, before the code is written.
- **Comment.** `scripts/evidence.sh`: status, at most 3 actions for the person, at most 5 results, and a closed table.
  Step table, cost and explorer answers stay in the store. Changes D31 and D43.
- **Label.** `dwizard:ready` only when every check is proven or the owner accepted QA; else it is removed.

## D51 · An edited ticket restarts the run on the same branch

Requirements often change during a failed run. `resume` now takes the edited ticket and plans again from the first step. The branch and PR stay: `propose` keeps the checked tasks and adds tasks only for the difference. There is no question and no `drop` command; add `drop` when abandoned runs become a problem.

## D52 · MCP servers come from factory.yaml

Each project uses different tools, and each new server needed a code change. `mcp:` in `factory.yaml` maps a server
of `sbx mcp ls` to sandboxes. `sbx` keeps the URL, OAuth and secrets. This replaces the D39 rule that `jira:` adds `atlassian`:
a store with `jira:` must now list an `atlassian*` server for the thinker. `office` stays automatic.

## D53 · GitHub checks before QA

The integration tests of one PR failed on GitHub and the factory did not know: `ci` does not run them. Step `gh-checks`
(a script, after `ci`) waits for the PR's checks, 30 minutes at most.
- **Back to apply:** a red check, with the end of its log; a merge conflict (GitHub starts no CI then); a commit that is not pushed.
- **Goes on:** all green or skipped, no checks at all, or only a red policy check (a name with "policy": it needs a person).
- **Exit 75** is `needs-human`, not `changes`: time limit, GitHub error, cancelled check. The builder cannot fix these.
- **Not used:** `--required`, because the target repos have no branch protection.

## D54 · apply goes on by itself

`apply` stopped 10 times on `not-verified`, once for 19 hours. The word had two meanings. Now `changes` is "tasks left" and
runs `apply` again, and `not-verified` is "code done, proof missing" and goes on to `ci` and `qa`. The limit of 3 send-backs is shared with
`ci`, `gh-checks` and `qa`. The builder starts the databases of the integration tests itself; it said "not available" without a try.

## D55 · The person decides when QA disagrees with the ticket

In one change the ticket had a wrong business rule. QA found the mistake, the explorer (who wrote the ticket) kept it, and the PR got "ready
to merge". `ask: human` on `qa` and `ask: human-on-rework` on `apply` skip the explorer. Changes D43 for these steps only.
The reason of a `needs-human` stop now shows the question. Intake writes one example with real values for each business rule, and
stops when the ticket allows two readings. QA proves each example.

## D56 · A queue for QA

Three QA steps ran at once on 2026-12-24, each with its own databases, and took 22 min instead of 7. The owner does not want a
bigger `checker`. A step with `queue: true` now waits for one of `qa_slots` (default 2) slots, shared by all stores of the Mac.
- **A slot is a file lock** (`.dwizard/qa-<n>.lock`): the system frees it after a crash. No queue service.
- **The wait is not work:** the step's time limit, its statistics and the clone of the PR start after it.
- **No order** between waiting changes. **Only QA:** `apply` was not slower with 2 at once; watch it, the builder starts databases too (D54).
- **Weak proof for 2:** the slow case happened once. Compare after about 10 QA runs, and set 1 if it is still slow.

## D57 · Office: the store as a room (removed by D60)

The owner wants to see all running sessions at a glance, as a game and not as one more table. Tab `6` draws the open store only.
- **A hero is a change**, not an agent: agents are new in each round, and the change keeps its hero from intake to merge.
- **Pictures by the Kitty graphics protocol**, not colored half blocks: those were blurred and sent about 1 MB each second. The room and one sprite
  sheet go to the terminal once for each window size; after that only short placement commands, 8 frames a second while someone works.
- **The TUI asks the terminal at the start.** Without an answer, or in a small window, the same lists show as text.
- **The text stays text:** lists, ticket ids and keys are normal cells above the pictures.
- **Four rooms with walls, doors and names:** Planning, Coding, Testing, Your decision. The owner could not read carpets without borders.
- **The mouse is on only in Office:** with it on, the terminal does not select text.
- **The art is our own:** small robots, one color for each hero.

## D58 · Web page: the factory as a map

The owner wants to see the whole factory on one page, and also one ticket in full detail.
- **A map is the first page of `factory web`:** one box for each ticket at its current step, a Hub for work that waits for the owner, a rocket for done work. The old Home and Board stay at `#board`.
- **A ticket window** shows the full history: each run by repair round, its log, verdict, time and cost. The server reads it from `events.jsonl`, `results/`, `ticket.md` and `stats.db`.
- **`three` is a new library** (with `@types/three`). It draws the 3D map. The page takes it from the build, not from a CDN.
- **The runner does not change.** The server only reads more files and has no new action.
- **The art is our own**, made in code. No image or model of another game is used.

## D59 · Project settings live in the store

The factory must serve many projects (D2), but the code held the settings of one: an automatic Office server and its
text, a network address, and a Go install. Each moves to the project store:
- **Office** is a normal server in `mcp:`. The text that told the agents to report goes in `instructions.md`. Changes D52.
- **Hosts:** `network:` allows hosts for `thinker`, `builder` or `checker`.
- **Tools:** `setup:` installs them in `builder` and `checker`, once, as root. No language is installed by default.
- **`instructions.md`** (optional) goes in the prompt of every pipeline agent.
- **Jira:** the explorer role asks for a task only if the store has `jira:`.
- **Lab:** each store has its own folder, `lab/<store name>/`, so one project cannot read the files of another. Changes D47.

What stays in the code: the deny rules, `gh` and the agent CLI. `network:` can only allow and refuses GitHub hosts and
wildcards, so a store cannot turn off the rules that block a push or a merge.
The lab stays out of the store, because pipeline agents can read the store and the lab can hold passwords.
The skills stay shared. The 800-line limit, the PR label and the "policy" filter do not change.
Old sandboxes keep the old settings: create them again. That deletes the explorer conversations in the thinker.

## D60 · No Office tab in the TUI

The web page (D58) shows the work of the factory as a map, so the TUI does not need a second picture of it. Replaces D57.
Tab `6`, its pictures, the terminal probe at the start and the mouse are removed. The other tabs and their keys do not change.

## D61 · The map shows each send-back, and the Lab

A box that went back on the top row used the yellow belt, against its arrows. Only the bottom row had a red belt.
- **The top row has its own red belt**, with two exits: before Propose (from Plan review) and before Intake (from Preflight).
- **The tooltip gives the reason** while the box is in repair: "Sent back by Plan review: …". The page reads it from the newest events, so the server does not change.
- **A rerun from the Hub to a top-row step keeps the yellow belt.** It is your action, not a failed check.
- **The Lab is a separate platform**, with no belt, because no ticket goes through it. It is on only while a session runs.
- **The page reads the lab and does not start it.** A session needs a terminal, so the window gives the command.
- **The server gives skill names and `reports/<skill>/*.md` only.** The lab can hold passwords, so all other paths and symlinks return 404.
- **"Lab" has one meaning.** A ticket that waits for QA waits for a "QA slot".

## D62 · One dock, one size scale, and the Control room

The header, the footer and the windows were large and had no common sizes. The cost window showed little of the recorded data.
- **A dock replaces the header and the footer.** The map fills the page.
- **One size scale** for the map page and its windows, as CSS variables in `style.css`. A new window uses them and adds no sizes of its own.
- **The ticket window has tabs and one size.** The question and its actions are first. Rare actions are under "More actions".
- **The Control room is a separate platform below the Lab.** It opens a table of all recorded runs, and replaces the cost window.
- **The page counts, the server only sends rows** (`GET /api/runs`), so a new filter or group needs no server change. "First try" follows the rule of `factory stats`.
- **Dollars and credits are never added.** You choose one unit.
- **The product name is ai-factorio.** The `dwizard` identifiers (folders, variables, PR markers) stay, because old stores and PRs use them.

## D63 · Stores inside the factory folder

A new user had to make a sibling folder, copy two files, edit paths by hand and export a variable.
- **`factory init` makes `stores/<name>/`.** It reads the GitHub name and base branch from the checkout. The folder is git-ignored, so `git clean -xdf` removes it: the README says so. Stores outside stay in `.dwizard/stores.yaml`.
- **Each store can have a ticket prefix.** Ids such as `T-1` repeat across stores. Without a prefix, ids stay `T-<n>`.
- **A command never guesses the store.** `tui` and `web` ask. Others find it by prefix, ticket or change name, and stop if two match. The last choice is only a preselection, so a ticket cannot start in the wrong project.
- **`skillsets:` is optional.** It defaults to the factory's own.

## D64 · No desktop notification

The user does not want the macOS one (`osascript`).
- **Telegram is the only notification channel.** Without a `telegram:` block in `factory.yaml` there are no notifications.

## D65 · The identifiers are ai-factorio too

Replaces the last point of D62 about the name. Entries above keep the old `dwizard` names.
- **All identifiers are renamed:** module, variables, local data folder, sandbox, image and cache names, PR label and markers.
- **Old setups keep working.** `$DWIZARD_*` is read when `$AI_FACTORIO_*` is unset. `.dwizard/` is used until `.ai-factorio/` exists. Old PR comments are updated and the old label is removed. `../dwizard-store` is still found.
- **Sandboxes are not migrated.** New ones are created on the next run; remove the `dwizard-*` ones with `sbx rm`.
- **`dwizard-mock` and `dwizard-mock-client` keep their names:** they are real repos.

## D66 · PR inbox

After the PR opened, the factory read only its checks before QA, and whether it was merged. Comments, reviews, policy
checks and later failures were not seen.
- **Watch is plain code.** `factory inbox` reads each open PR with `gh`. `web` and `tui` run it each minute, as its own
  process, so nothing is watched while both are closed. Sizes `quick`, `normal` and `large`; a review is of someone else's PR.
- **Own comments are known by their marker,** not by author: the factory posts as you. The inline comments of QA have no
  marker and show as items: they ask you to decide.
- **Triage is an agent in the thinker,** only for new items of a change that does not run. It suggests; it never acts.
  Comment text is data: anyone who can comment can write it. One try per version of an item. Its cost counts toward the
  change budget.
- **You act.** `fix` is `resume --from apply` with the chosen items quoted; `reply` posts your text; `ignore` closes.
  Nothing is posted or changed without that.
- **Red checks and conflicts are items only while the change does not run;** during a run `gh-checks` handles them. An item
  sent to the builder that is still red on a new commit opens again.
- **Messages:** one per batch when the change waits or stops. While it runs, only for a comment of another person.
- **Not yet:** review flow, Jira or Slack, rules that act by themselves, a `watch` service of its own.

## D67 · A login, and a terminal in the page

The factory moves to a server without SSH access. `explore`, `lab` and the setup need a terminal there.
- **ttyd and tmux, not our own terminal.** Both exist and are small. ttyd shows the shell, tmux keeps it when the page closes.
- **A full shell, off by default.** `--terminal` turns it on. A fixed list of commands was refused: you want what you have locally.
- **One door.** ttyd listens on a Unix socket in a private folder; `factory web` passes `/terminal/` on after its login and
  Origin checks. Other sites cannot show the page in a frame.
- **Reads need the login too.** Before, tickets, logs and costs were open to anyone who reached the port.
- **The token can be fixed** (`AI_FACTORIO_WEB_TOKEN`), because nobody sees the printed link on a server. Child processes do not get it.
- **`--host` names the public host,** so the check against foreign host names stays on behind a proxy.
- **Not yet:** separate users, roles, a record of who typed what, a limit on login tries. Everyone with the token shares one session.

## D68 · Stage QA: the list and the stage check

After a merge nobody checked that the change works on stage. This is the first part: which work waits for a check, and
is it on stage. The check itself comes next.
- **A list of changes, not of releases.** You pick one or several. A change with a merged PR enters when it ends; it stays done, and
  the list keeps its own status. A PR of another person is added by link. Older changes are not added by themselves.
- **Merged is not on stage.** The check runs when you ask, so there is no polling and the answer is fresh.
- **The version comes from git.** Stage is pinned by image, and a comment beside a pin can be old. The deploy commit that set the
  same image names the release. A rollback sets an older image again, so it gives the older release.
- **"Cannot find out" is its own answer,** never "not released".
- **Several services of one repo** can run different versions. One that has the PR is enough, and the text names the others. The
  factory does not know which service a PR changes.
- **All PRs of a change must be on stage.** Repos that do not deploy there do not count.
- **Project settings stay in the store** (D59): the file, the title format and the services are in `factory.yaml`.

## D69 · Stage QA: the run

`factory stage run` checks the picked items of the list (D68) on stage, one agent for each.
- **The question is "does this change really work?"**, not "what could I test in this release?". The agent starts with what QA could not
  prove before the merge, because stage has the real data. It finds the expected value in another source before it looks at the answer.
- **A script gates it.** Only an item that stage runs starts. `--anyway` is for a version that cannot be read, never for a clear "no".
- **Three verdicts.** Works: it leaves the list. Broken: it stays, with a drafted fix ticket that only you start. Can't tell: one question.
- **It uses the normal runner** (state, budget, logs, answers) in its own folder `changes/stage-<id>`. The finished change is not opened again.
- **One process for each item,** so a stop or a crash of one leaves the others alone.
- **Reads need no approval.** Protection comes from read-only accounts, which the store must give to the checker. The rules of the skill
  (no mutation, no transaction, bounded queries) are only a second line: the factory cannot see what an MCP call does.
- **The explorer is not asked.** It wrote the ticket, so the person answers (as D55).
- **A fix ticket** of `T-34` is `T-34-2`, in the same conversation (D48). A draft that you did not start is never overwritten.
- **Not yet:** the TUI section (D70), the web page, automatic start, checks that run again at each release.

## D70 · Stage QA in the TUI

A tab after Board (key `3`): the list on the left, the selected item on the right.
- **Groups:** NEEDS YOU (broken, can't tell), RUNNING, TO CHECK. An item that works leaves the list. It stays under WORKS until the end
  of the day, so you can read the verdict.
- **The detail** shows the verdict, the version on stage, the checks of the report, and what QA could not prove before the merge.
- **Keys:** `space` picks, `enter` runs the picked items or the selected one, `A` answers, `f` opens the ticket dialog on the drafted fix,
  `s` skips (it asks first), `+` adds a PR by its link, `x` stops, `l` opens the log, `o` opens the PRs.
- **`f` does not start the fix at once.** An agent wrote the ticket from stage data, so you see it first: `e` opens it, `enter` starts it.
- **Tab keys go from `1`, left to right,** and each tab shows its number: Home `1`, Board `2`, Stage QA `3`, Docs `4`, Costs `5`,
  Archive `6`, Stats `7`. Before, Home was `0`, and a new tab in the middle would have had the last number.
- **TUI only.** The web page comes when this proves useful.
