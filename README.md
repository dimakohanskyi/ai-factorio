<h1 align="center">ai-factorio</h1>

<p align="center"><b>A software factory with AI agents. You write a ticket. You get a tested pull request.</b></p>

<p align="center"><img src="docs/screenshots/factory.gif" alt="The factory map: tickets move as boxes from step to step, one goes back for repair, and a merged ticket leaves by rocket" width="100%"></p>

Each box is a ticket. It moves through the machines: plan, code, tests, QA. If QA finds a problem, the box goes back for repair. You approve the start and you merge the result.

## What it does

- **Ticket in, pull request out.** Agents read the ticket, write a plan, write the code and open the PR.
- **Independent QA.** A second agent runs the program and proves each acceptance criterion. The agent that writes the code does not judge it.
- **Automatic repair.** Failed tests, GitHub checks or QA send the work back, 3 times at most. Then the factory asks you.
- **You decide.** Nothing starts without your approval, and the factory never merges.
- **Nothing missed on the PR.** Comments, reviews and red checks come to you: fix, reply or ignore.
- **Safe sandboxes.** Agents run in `sbx` sandboxes, not directly on your computer. Network rules block pushes from the planner and from QA.
- **Cost limits.** You set a limit for each agent run and for each ticket. You see the cost of every step.
- **Any project.** Your repos, tools, rules and models live in your own project folder, the *store*. The factory code has no project settings.
- **Claude or Copilot.** You choose the agent for each sandbox and the model for each step.

## How it works

```mermaid
flowchart LR
  T["1. Ticket"] --> I["2. Intake<br/>checks the ticket"] --> Y{"3. You<br/>approve"} --> P["4. Plan"] --> A["5. Code<br/>and PR"] --> C["6. Tests"] --> Q["7. QA"] --> M{"8. You<br/>merge"}
  C -- "problem" --> A
  Q -- "problem" --> A
  classDef you fill:#ffd54f,stroke:#000,color:#000
  classDef step fill:#ffffff,stroke:#000,color:#000
  class Y,M you
  class T,I,P,A,C,Q step
```

A small fix can skip the plan (`Size: quick`). A large change gets an extra plan review (`Size: large`). The factory can also review a PR that already exists (`Size: review`).

## The web page

The map shows all your tickets on one page. The Hub holds the work that waits for you. Drag to turn it, drag with the right button or use `W A S D` to move, and zoom with the wheel.

The machines, belts and boxes are original 3D models made in Blender. You need Blender only to change a model: edit [model.py](web/src/map/factory/model.py), then run `blender -b -P web/src/map/factory/model.py`.

![The factory map in the browser](docs/screenshots/web-map.png)

Click a box to open its ticket. The window shows what the factory needs from you, the acceptance criteria and the cost. The other tabs show every step and repair round, the files and the activity. You can also answer, approve or run a step again here.

![The window of one ticket](docs/screenshots/web-ticket.png)

## The terminal

The same factory, without a browser. Home shows what needs you:

![The terminal home page](docs/screenshots/tui-home-dark.png)

The board shows one ticket, why it stopped, and the live output of the agent:

![The terminal board](docs/screenshots/tui-board-dark.png)

## Setup

**Let an agent do it.** Clone the repo, open Claude Code or Copilot CLI in it and say:

```
Set up the factory for my project in ../my-api
```

The agent follows [the setup instructions](.claude/skills/factory-setup/SKILL.md): it checks your machine, builds, makes the store, and asks you when it needs a decision or a sign-in. In Claude Code you can also type `/factory-setup`.

**Or do it yourself.**

You need:

- A Mac with Apple silicon and macOS 14 or later. Ubuntu 24.04 or later (with KVM) should work, but is not tested. Windows is not supported.
- 16 GB of memory. The three sandboxes can use up to 11.5 GB.
- [Go](https://go.dev/dl/) 1.27 and [Node.js](https://nodejs.org) (for the web page).
- Docker's `sbx`: on a Mac `brew trust docker/tap && brew install docker/tap/sbx`; on Linux see [Docker's install page](https://docs.docker.com/sandboxes-cli/install/).
- The [GitHub CLI](https://cli.github.com), and a Copilot or Claude account.

**1. Get the code and build it**

```bash
git clone https://github.com/dimakohanskyi/ai-factorio.git
cd ai-factorio
make web build
```

**2. Sign in, once per machine**

```bash
gh auth login
sbx login
sbx policy init balanced                  # the network policy of all your sandboxes
gh auth token | sbx secret set github     # for git, gh and Copilot
sbx secret set anthropic                  # only if you use Claude
```

**3. Make a store for your project**

A *store* holds the settings, tickets and history of one project.

```bash
./bin/factory init my-app --repo ../my-api
```

`--repo` is your local checkout, with `origin` on GitHub. The command asks for the agent (Claude or Copilot) and a ticket prefix, then writes `stores/my-app/`. The settings are in `stores/my-app/factory.yaml`; [factory.example.yaml](factory.example.yaml) shows all of them.

Keep the checkout on its base branch (usually `main`): before a run, the factory pulls it and stops if it is on another branch.

> `stores/` is not in git. `git clean -xdf`, or deleting this folder, removes your tickets and history.

**4. Write a ticket** in `stores/my-app/tickets/APP-1.md`

```markdown
Id: APP-1
Title: Add GET /ping
Repos: my-api

A load balancer needs a small endpoint to see that the service answers.

## Acceptance criteria
- GET /ping returns status 200 and {"ping":"pong"}.
- A test covers the endpoint.
```

**5. Start the factory**

```bash
./bin/factory web        # the map: open the address that it prints
./bin/factory tui        # or the terminal
./bin/factory web --terminal   # the map with a shell in it, also for a server (docs/guide.md, "On a server")
```

Start the ticket there, or run `./bin/factory start APP-1`. The first run is slower, because it creates the sandboxes.

You can also let an agent write the ticket with you: `./bin/factory explore`.

**More projects:** run `init` again. `web` and `tui` ask which project to open. A command such as `start APP-1` finds the project by the prefix.

## Notifications

The factory tells you when it needs you (approve, answer, merge), when a run is stuck, when work goes back for repair, when the explorer answers a question for you, and when a change is done.

Notifications go to Telegram only. Without a `telegram:` block you get none. To set it up, create a bot with [@BotFather](https://t.me/BotFather), send it a message, and add to your store's `factory.yaml`:

```yaml
telegram: { token_env: FACTORY_TG_TOKEN, chat_id: 123456789 }
```

Set `FACTORY_TG_TOKEN` in the shell that starts the factory. Your `chat_id` is in `https://api.telegram.org/bot<token>/getUpdates`. A notification that cannot be sent is dropped without an error.

## Read more

| Document | What is in it |
|---|---|
| [Guide](docs/guide.md) | All commands, the steps, PR reviews, the web page in Docker, your own skills, limits |
| [factory.example.yaml](factory.example.yaml) | Every project setting, with comments |
| [Sandboxes](sandbox/README.md) | What each agent can reach |
| [Contracts](CONTRACTS.md) and [decisions](DECISIONS.md) | The exact formats, and why it is built this way |

## License

[MIT](LICENSE). Parts of the skills come from OpenSpec: see [THIRD_PARTY.md](THIRD_PARTY.md).

This project is not connected with Wube Software or the game Factorio.
