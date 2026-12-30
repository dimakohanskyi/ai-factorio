# Skill set: spec-driven

Plan first, then build, then check. A change gets an intake, a proposal with scenarios,
an optional design, and a task list per repo. A builder implements it and opens one PR per repo.
Checks and AI reviewers judge the PR against the scenarios.

Origin: the method text comes from the OpenSpec fork's `spec-driven` and `quick` schemas and skills.
The parts that drove the OpenSpec tool are removed. The ctx JSON from `factory ctx` gives paths and repo facts instead.

Edit any file here and the next step uses it. There is no build (D23).

## Skills

Each skill is a folder `skills/<name>/` with `SKILL.md` (the method) and, when needed, `references/` or `examples/`.
The pipeline step id is what `pipeline.yaml` names; it is also the `<step>` in `reviews/<step>--<repo>.md`.

| Skill | Pipeline step | Does |
|---|---|---|
| `intake` | `intake` | Checks the ticket for completeness and consistency. Writes `intake.md`. `unclear` halts the run. |
| `explore` | none (run by hand with `factory try`) | Thinks through a problem with the code before planning. |
| `propose` | `propose` | Writes proposal.md, design.md (optional), tasks.md. |
| `plan-review` | `plan-review` | Judges the plan against `intake.md`. Writes `reviews/plan-<n>.md`. |
| `apply` | `apply` | Implements its repo's tasks, commits, pushes, opens the PR. |
| `quick` | `apply` (quick flow) | Small work: writes brief.md, implements it, opens the PR. |
| `review` | `qa` | Proves the PR works: runs it and its tests against the scenarios, and reviews the diff. |
| `pr-intake` | `pr-intake` (review flow) | For a PR that exists: writes the intent and dependencies to `intake.md`, and `checks.yaml`. |
| `stage-qa` | `stage-qa` (stage flow) | Proves on stage that merged work really works. Reads only. Drafts a fix ticket when it is broken. |
| `update-change` | none (run by hand with `factory try`) | Revises the planning artifacts and keeps them coherent. Never edits code. |
| `learn` | none (later, D21) | Learning review of one finished change. |
| `retro` | none (later, D21) | Reviews finished PRs and proposes rule improvements. |

## Files

```
README.md                  this file
shared/writing-style.md    STE writing rules. Every skill reads it.
shared/conventions.md      ctx JSON, result file, verdicts, reports (no PR labels),
                           tasks.md repo sections, change folder, commits, builder report, safety.
                           Every skill reads it.
artifacts/proposal.md      rules + template. Written first.
artifacts/design.md        rules + template. Optional. Needs proposal.md.
artifacts/tasks.md         rules + template. Needs proposal.md (and design.md if it exists).
artifacts/brief.md         rules + template for quick. Replaces the three above.
skills/<name>/SKILL.md     the method of one skill
scripts/gh-checks.sh       waits for the PR's checks on GitHub (D53)
scripts/verdict.sh         review flow: comments if the factory would approve (D46)
```

Skills read `shared/` and `artifacts/` by path from ctx `skillset_dir`. They never paste them.
