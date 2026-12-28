# Sandboxes

`internal/sandbox` builds them; there is nothing to do by hand. The first step that needs one creates it.

| Name (`ai-factorio-<store folder>-` + key, D36) | Agent (image) | Used by |
|---|---|---|
| `thinker` | copilot | per-change agent steps (intake, propose, plan-review, pr-intake) |
| `builder` | copilot | apply, quick, cmd steps (preflight, ci, evidence, verdict) |
| `checker` | copilot | qa (skill review), ci of the review flow |

A fourth, `lab` (D47, `factory lab` or `X` in the TUI), tries experimental skills and is no part of the pipeline.
It mounts the factory's `lab/<store name>/` (rw, its workspace; gitignored), the store and repos read-only, and nothing else:
skills go in `lab/<store name>/.github/skills/<name>/`, reports under `lab/<store name>/reports/`. Each store has its own folder. Shared sbx skills and MCP are off,
GitHub writes are denied. It can still read every mounted file (also a repo's `.env`) and reach the network:
read a third-party skill before you run it. 2 CPUs / 4 GB, no language toolchain. After a repo is added, remove it (`R`).

Each is `sbx create <agent>` from that agent's plain sbx image: sbx logs an agent in only inside its own image (D30),
so a sandbox runs one agent and `pipeline.yaml` is checked against it. A one-time setup as root adds gh (apt) and the
copilot CLI if missing; its version checks run as `agent`, so `~/.copilot` and `~/.config` stay owned by the agent.
It installs no programming language. No template, no skills in the image: skills are the `/skillsets` mount.

Project tools: `setup:` in `factory.yaml` holds shell commands for `builder` and `checker`. They run once as root, after
the setup above, when the sandbox is created. If they fail, the sandbox is removed. Put no secrets in them.
`factory.example.yaml` has a Go example.

Mounts (same in all three):

| In the sandbox | From the host | Mode |
|---|---|---|
| `~/Library/Caches/ai-factorio/<name>` (its host path) | empty folder | rw (sbx needs a writable primary workspace) |
| `/store` | the store | ro |
| `/store/changes` | `<store>/changes` | rw |
| `/store/tickets` | `<store>/tickets` | rw, thinker only (D35) |
| `/skillsets` | `factory.yaml` `skillsets` | ro |
| `/repos/<repo>` | each repo in `factory.yaml` | ro (clone source) |

Clones: builder `/work/<repo>/<change>` (branch `<change>`), checker `/work/<repo>/pr<n>`.

Network: per-sandbox rules only (`sbx policy ls ai-factorio-<key>`); the global policy is never changed.
`network:` in `factory.yaml` allows more hosts for `thinker`, `builder` or `checker`. It cannot deny or remove a rule,
and GitHub hosts and wildcards are refused. Thinker denies GitHub writes; checker denies push, merge,
PR reviews over REST (rules apply when the sandbox is created: remove an old one), and contents/git-data writes
(GraphQL stays open for `gh pr comment` and labels).

MCP: `mcp:` in `factory.yaml` maps a server name of `sbx mcp ls` to sandboxes (`linear: [thinker]`). Register it once with
`sbx mcp add <name> --url <url>`. A missing name stops the sandbox creation. Fixed at creation: remove old sandboxes.
Say in the store's `AGENTS.md` when the agent uses it. An agent gets all tools of a server.

No server is added by itself. `office` is a normal server: list it in `mcp:`, and say in the store's
`instructions.md` when the agents call it. That file goes to every pipeline agent, so put no secrets in it.

Auth: all three sandboxes use copilot, with the `github` secret (copilot image only); gh and git use the same secret.
(claude would use the global sbx `anthropic` secret in a claude image; no sandbox uses it since D34.)

Size: thinker 1 CPU / 2 GB, builder 4 CPUs / 6 GB (every change's apply and checks share it), checker 2 CPUs / 3.5 GB.

Docker space: when a change is done the runner prunes every sandbox (unused images except `ai-factorio-check:*` from the last 7 days, stopped containers, volumes other than `ai-factorio-cache-*`). `factory prune` does it by hand.

Changes to the table, the setup, `mcp:`, `network:` or `setup:` apply to new sandboxes only: `sbx rm ai-factorio-<store>-thinker ai-factorio-<store>-builder ai-factorio-<store>-checker` (see `sbx ls`).
If you remove the thinker, the explorer conversations in it are deleted.

Smoke test (one throwaway sandbox, removed at the end):
`AI_FACTORIO_SMOKE=1 go test ./internal/sandbox -run Smoke -v -timeout 30m`
