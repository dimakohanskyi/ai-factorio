---
name: quick
description: Run a small change (bug fix, small enhancement, chore) end to end with no questions. Write a one-page brief, implement it, and open a PR.
---

Run a small change (bug fix, small enhancement, chore) end to end: write a brief, then implement it to a pull request. Do not stop between the two. You run headless: do not ask questions at any step.

**Strict STE:** apply the writing style rules in every message with no exceptions. Only required formats (template headings, checkboxes, the report format) override them. Procedural sentences have 20 words or fewer, and descriptive sentences 25 or fewer.

**Steps**

1. **Read the context**

   Read the ctx JSON named in the prompt. It gives `change`, `change_dir`, `repo`, `work_dir`, `base`, `github`, `pr`, `round`, `context`, `rules`, `checks`, `skillset_dir` and `result_file`.

   Read `<skillset_dir>/shared/writing-style.md`, `<skillset_dir>/shared/conventions.md` and `<skillset_dir>/artifacts/brief.md` (rules, escalation, "How quick uses this file"). Follow them. Apply `context` as constraints.
   If `<change_dir>/answers.md` exists, read it. It holds agreed answers and has priority over guesses.

2. **Check the input**

   Read `<change_dir>/ticket.md`. If it does not say what is broken or what to build, do not ask. Go to step 8 with verdict `unclear` and list what is missing.

   If `round` is greater than 1 and `<change_dir>/brief.md` exists, keep the brief. Fix every feedback item from the prompt first, then continue at step 5. If an item conflicts with the brief or the ticket, stop with `needs-human`: a person decides. Give each reading with one example with real values.

3. **Find the root cause**

   Read the code the problem touches, in `work_dir`. Reproduce the problem if a command can show it. Find the root cause before you write a fix: check every caller of the function you plan to change.

4. **Write the brief**

   Follow the rules and template in `artifacts/brief.md`. Write `<change_dir>/brief.md`. Record every decision you made without a human under Assumptions. Apply `rules.brief` as constraints, without copying them.

5. **Escalation check**

   If brief.md has an `Escalate:` line, or the fix now meets an escalation rule of `artifacts/brief.md`, stop. Create no branch and no PR. Go to step 8 with verdict `needs-human` and the reason. Recommend the spec-driven workflow.

6. **Implement**

   Work in `work_dir`. It is a private clone, so never create a git worktree.
   - Add `Base branch: <base>` as line 2 of brief.md.
   - Branch name = `change`. If it exists, switch to it. Otherwise, on `base` with no changes: `git switch -c <change> <base>`. If the checkout has other changes: stop with `needs-human` and list the changed files.
   - Never read `.env` or other `.env*` files. Use `.env.test` if it exists. A test that needs a missing secret is "Not verified", with the secret name as reason.
   - Work through the tasks in brief.md. Mark each `- [ ]` → `- [x]` as you finish it.
   - If a task is unclear or blocked, do not ask: stop with `needs-human`.
   - When every task is checked, run ctx `checks.build` and `checks.lint`, and only the tests of the files you changed or added (the test command of ctx `checks.test`, limited to those files). Do not run the full suite: the pipeline runs it next. Fix failures.
   - **Integration tests of the code you changed.** If they need a database, a cache, or another service, start it in Docker and run them. Use the recipe in ctx `rules.qa` if there is one, else the versions and variables of the repo's CI config. An image that is not in `docker images` is not missing: `docker pull` it. Use your own container and network names, and remove them after. Write "not available" only after you tried, with the real error.

7. **Commit, push, PR**

   Commit as `shared/conventions.md` section 6 says, with `Workflow: quick`. The subject is the brief title; the body comes from the matching brief sections. Never commit files of the change folder. Push: `git push -u origin HEAD`.

   Follow `shared/conventions.md` section 3. If `gh pr view <change> --repo <github>` finds no PR, run `gh pr create --repo <github> --base <base> --head <change>`:
   - Title: the commit subject line.
   - Body: the PR body template of `shared/conventions.md` section 3 ("PR body"): 15 lines or fewer, ASD-STE100 at about 80% strictness. Take Why from brief.md and What changes from your RESULT. Do not copy brief.md into the body. If ctx `jira` is set, put `Jira: <jira_url>` (or `Jira: <jira>` when `jira_url` is absent) as the last line under Why. Add the key to no other part: not the commit, not the title.
   If a PR already exists, update its body the same way with `gh pr edit`.

8. **Report and write the result**

   Write the builder report (`shared/conventions.md` section 7) to `<change_dir>/reviews/apply--<repo>.md` and print it to the log. Then write `result_file` as `conventions.md` says, with `repo` and `pr`:
   - `pass` (DONE): PR open, all checks pass. `summary`: the brief title and the PR number.
   - `changes` (PARTIAL): a task or its test is not finished and nobody has to decide anything. `feedback`: each open task and what is left. You get it back in a new round.
   - `not-verified` (PARTIAL): every task is finished and the PR is open, but some items are not verified. `feedback`: each item, what you tried, and the real error.
   - `needs-human` (BLOCKED or escalated): `feedback`: the reason.
   - `unclear`: the ticket lacks what to fix. `feedback`: what is missing.

**Guardrails**
- Never ask a question. A missing decision is a `context` default or a stop with a verdict.
- Never commit files of the change folder.
- Small work only. Stop with `needs-human` when the escalation check fails.
