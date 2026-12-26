---
name: factory-setup
description: Set up ai-factorio on this machine and make a store for a project, asking the user for what only they can give. Use when the user asks to set up, install, configure or initialize the factory, or to add a project to it.
---

# Set up the factory

You set up this factory for one project of the user. Check each thing before you change it, and skip what is
already done. Run commands from the root of this repository.

## Rules

- Ask only what you cannot find out. One question at a time, with your suggestion.
- Ask before you install a program, set or replace a secret, or change the `sbx` network policy: these
  change the whole machine.
- Never ask for a token, key or password, and never print one. The user types secrets in their own terminal.
- Logins are interactive. Give the user the command, wait, then check the result yourself.
- Do not start a ticket or run `explore` unless the user asks: agent runs cost money.

## 1. Tools

| Check | If missing |
|---|---|
| `uname -sm` | macOS on Apple silicon (14 or later): go on. Ubuntu 24.04 or later with KVM: say that it is not tested, and ask. Anything else: stop, it is not supported. |
| Memory: `sysctl -n hw.memsize` (macOS), `free -b` (Linux) | Under 16 GB: say that the sandboxes can use 11.5 GB, and ask whether to go on. |
| `go version` (1.27 or newer) | https://go.dev/dl/ |
| `node -v` | https://nodejs.org |
| `gh --version` | macOS: `brew install gh`. Linux: https://cli.github.com |
| `sbx version` | macOS: `brew trust docker/tap`, then `brew install docker/tap/sbx`. Linux: https://docs.docker.com/sandboxes-cli/install/ |

## 2. Build

`make web build`. Then `./bin/factory` must print the usage.

## 3. Ask about the project

1. The folder of the local checkout. Suggest one if you see it next to this folder. It needs `origin` on GitHub.
2. The agent: Claude or Copilot.
3. A store name (lowercase, digits, dashes) and a ticket prefix (capitals, such as `APP`). Suggest both from the repo name.

## 4. Sign in

| Check | If it fails |
|---|---|
| `gh auth status` | The user runs `gh auth login`. With several accounts, ask which one can push to the repo. |
| `sbx diagnose` | The user runs `sbx login`. |
| `sbx policy ls` says the policy is not initialized | Ask, then `sbx policy init balanced`. |
| `sbx secret ls` has no `github` | Ask, then `gh auth token \| sbx secret set github` (the active `gh` account). |
| Claude only: `sbx secret ls` has no `anthropic` | The user runs `sbx secret set anthropic`. |

## 5. Make the store

If `stores/` or `.dwizard/stores.yaml` already has a store for this repo, use it and do not make a second one.

```bash
./bin/factory init <name> --repo <folder> --agent <claude|copilot> --prefix <PREFIX>
```

Give all the flags, so the command asks nothing. If it stops, its message says why; for an unknown default
branch it names the `git remote set-head` command (ask first: it changes the user's checkout).

## 6. Fit the store to the project

Read the repo, then edit `stores/<name>/factory.yaml`. `factory.example.yaml` shows every setting.

- Add `context:` under the repo: two or three lines on what the project is, from its README.
- Checks need no setting: intake finds build, lint and test and runs them in Docker.
- Ask once whether they want any of these, and add only what they ask for: more repos, cost limits other than
  the defaults, Telegram messages (the user types the token, or you use `token_env`), MCP servers or Jira.
- Add `network:` only for a host the work needs and the balanced policy blocks.

## 7. Check and hand over

- Say how notifications work: on macOS a desktop notification with no setup; on Linux only Telegram (README, "Notifications").
- `./bin/factory status --store <name>` must end without an error. It reads the config; it does not test the
  sandboxes or the sign-ins inside them.
- The checkout must be on its base branch, or `start` stops. Say so if it is not.
- Offer to write the first ticket in `stores/<name>/tickets/<PREFIX>-1.md` with the user (`Id:`, `Title:`,
  `Repos:`, then the task and `## Acceptance criteria`).
- Tell the user: `./bin/factory web` or `./bin/factory tui`, and that the first run creates the sandboxes,
  about 5 minutes each.
