<h1 align="center">ai-factorio</h1>

<p align="center"><b>A software factory with AI agents. You write a ticket. You get a tested pull request.</b></p>

<p align="center"><img src="docs/screenshots/factory.gif" alt="The factory map: tickets move as boxes from step to step, one goes back for repair, and a merged ticket leaves by rocket" width="100%"></p>

Each box is a ticket. It moves through the machines: plan, code, tests, QA. If QA finds a problem, the box goes back for repair. You approve the start and you merge the result.

## What it does

- **Ticket in, pull request out.** Agents read the ticket, write a plan, write the code and open the PR.
- **Independent QA.** A second agent runs the program and proves each acceptance criterion. The agent that writes the code does not judge it.
- **Automatic repair.** Failed tests, GitHub checks or QA send the work back, 3 times at most. Then the factory asks you.
- **You decide.** Nothing starts without your approval, and the factory never merges.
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

The map shows all your tickets on one page. The Hub holds the work that waits for you. Zoom with the wheel and move with the mouse or `W A S D`.

![The factory map in the browser](docs/screenshots/web-map.png)

Click a box to see the full story of a ticket: every step, every repair round, the logs, the time and the cost. You can also answer, approve or run a step again here.

![The window of one ticket](docs/screenshots/web-ticket.png)

## The terminal

The same factory, without a browser. Home shows what needs you:

![The terminal home page](docs/screenshots/tui-home-dark.png)

The board shows one ticket, why it stopped, and the live output of the agent:

![The terminal board](docs/screenshots/tui-board-dark.png)

## Setup

You need a Mac, [Go](https://go.dev/dl/) 1.27, [Node.js](https://nodejs.org) (for the web page), Docker's `sbx`, the [GitHub CLI](https://cli.github.com) and a Copilot or Claude account.

**1. Get the code and build it**

```bash
git clone https://github.com/dimakohanskyi/ai-factorio.git
cd ai-factorio
make web build
```

**2. Sign in**

```bash
gh auth login
sbx login
gh auth token | sbx secret set github     # for GitHub and Copilot
sbx secret set anthropic                  # only if you use Claude
```

**3. Make a store for your project**

```bash
mkdir -p ../my-store/tickets ../my-store/changes
cp factory.example.yaml ../my-store/factory.yaml
cp skillsets/spec-driven/explorer-role.md ../my-store/AGENTS.md
export DWIZARD_STORE=../my-store
```

Open `../my-store/factory.yaml` and change these parts. The comments in the file explain each setting.

| Setting | What to write |
|---|---|
| `skillsets` | `../ai-factorio/skillsets` |
| `repos` | Your repos: the local folder, the GitHub name and the base branch |
| `agents`, `budget` | The models and the cost limits |
| `setup`, `network` | Optional: tools and addresses that your project needs, for example Go |

**4. Write a ticket** in `../my-store/tickets/T-1.md`

```markdown
Id: T-1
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
```

Start the ticket there, or run `./bin/factory start T-1`. The first run is slower, because it creates the sandboxes.

You can also let an agent write the ticket with you: `./bin/factory explore`.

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
