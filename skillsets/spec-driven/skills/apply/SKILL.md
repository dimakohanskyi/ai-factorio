---
name: apply
description: Implement one repo's tasks of a change, tick them as done, commit, push, and open or update the PR. On a later round, fix the feedback first.
---

Implement the tasks of a change in one repo, then open or update its PR.

You run headless in the builder sandbox. You cannot ask anyone a question. Where the method says pause, stop and write the result with verdict `needs-human` (step 9).

**Steps**

1. **Read the context**

   Read the ctx JSON named in the prompt. It gives `change`, `change_dir`, `repo`, `repos`, `work_dir`, `base`, `github`, `pr`, `round`, `context`, `rules`, `checks`, `skillset_dir` and `result_file`.

   Read `<skillset_dir>/shared/writing-style.md` and `<skillset_dir>/shared/conventions.md`. Follow both.
   If `<change_dir>/answers.md` exists, read it. It holds agreed answers and has priority over guesses.

   Read `<skillset_dir>/artifacts/tasks.md` (section "How apply uses this file").

   Treat `context` as a required input. Apply relevant project facts, conventions, and constraints while you implement. It is not evidence of task completion. If it conflicts with this skill or with a ctx value, keep the controlling value and report the conflict in the result.

2. **Read the plan**

   Read `<change_dir>/proposal.md` (with its scenarios), `<change_dir>/design.md` if it exists, and the `## <repo>` section of `<change_dir>/tasks.md` for your `repo` (it runs until the next `##` heading; task groups inside are `###`). Read only your section. Edit code only in your repo.

   If tasks.md has no section for your repo, or the proposal is missing: stop, verdict `needs-human`, name the missing file or section.

   If every task in your section is already checked and there is no feedback: go to step 7 (commit, push, PR).

3. **Check out the branch**

   Work in `work_dir`. It is a private clone, so never create a git worktree.
   - Branch name = `change`. Base branch = `base`.
   - If the branch exists, switch to it. Otherwise, on `base` with no changes: `git switch -c <change> <base>`.
   - If the checkout has other uncommitted changes: stop, verdict `needs-human`, list the changed files.
   - Never read `.env` or other `.env*` files. Use `.env.test` if it exists. A test that needs a missing secret is "Not verified", with the secret name as reason.

4. **On a later round, fix the feedback first**

   If `round` is greater than 1, the prompt holds feedback from failed checks or reviews. Fix every item in it before you continue with pending tasks. Each item is exact: fix what it names. If an item conflicts with the plan or the ticket, stop with `needs-human`: a person decides. Give each reading with one example with real values, and say what each one changes.

5. **Implement the tasks (loop until done or blocked)**

   For each pending task in your section:
   - Make the code changes required.
   - Keep changes minimal and focused.
   - Before you tick it, confirm the checkbox still matches the task description.
   - Mark it complete in `<change_dir>/tasks.md`: `- [ ]` → `- [x]`. Do it right after the task is done.
   - Continue to the next task.

   **Stop (verdict `needs-human`) if:**
   - A task is unclear.
   - Implementation reveals a design issue. Suggest the artifact update (update-change).
   - A task needs work beyond what the scenarios and tasks describe, or you are tempted to drop, narrow, defer, or accept exceptions to specified behavior to make it fit. Surface the added scope; do not absorb it silently.
   - An error or blocker stops you.

   On a stop, commit and push the finished work first, so the next round starts from it.

6. **Run the checks**

   When every task is checked, run in `work_dir`:
   - ctx `checks.build` and `checks.lint` (and `checks.format` if it exists), as written.
   - Only the tests of the files you changed or added: the test command of ctx `checks.test`, limited to those test files or packages.
   - **Integration tests of the code you changed.** If they need a database, a cache, or another service, start it in Docker and run them. Use the recipe in ctx `rules.qa` if there is one, else the versions and variables of the repo's CI config. An image that is not in `docker images` is not missing: `docker pull` it. Use your own container and network names, and remove them after. Write "not available" only after you tried, with the real error.

   Do not run the full test suite. The pipeline runs build, lint, and the full test (step `ci`) right after this step, then waits for the PR's GitHub checks, and sends failures back to you.
   Fix failures. A failure you cannot fix is a stop with `needs-human`.

7. **Commit and push**

   Commit as `shared/conventions.md` section 6 says, with `Workflow: spec-driven`. The body comes from proposal.md Why and What Changes. Never commit files of the change folder. Push: `git push -u origin HEAD`.

8. **Open or update the PR**

   Follow `shared/conventions.md` section 3. If `gh pr view <change> --repo <github>` finds no PR, run `gh pr create --repo <github> --base <base> --head <change>`:
   - Title: `<type>(<scope>): <proposal title>`.
   - Body: the PR body template of `shared/conventions.md` section 3 ("PR body"): 15 lines or fewer, ASD-STE100 at about 80% strictness. Take Why from proposal.md and What changes from your RESULT. If ctx `jira` is set, put `Jira: <jira_url>` (or `Jira: <jira>` when `jira_url` is absent) as the last line under Why. Add the key to no other part: not the commit, not the title.

   If a PR exists, push to it and update its body the same way with `gh pr edit`.

9. **Write the result**

   Write the builder report (`shared/conventions.md` section 7) to `<change_dir>/reviews/apply--<repo>.md` and print it to the log. Then write `result_file` as `conventions.md` says, with `repo` and `pr`:
   - `pass` (DONE): every task in your section is checked, the checks pass, the PR is open. `summary`: N/M tasks, PR number.
   - `changes` (PARTIAL): one or more tasks are not finished and nobody has to decide anything. Also when a test of a task is not written. `summary`: N/M tasks. `feedback`: each open task and what is left. You get it back in a new round.
   - `not-verified` (PARTIAL): every task is finished and the PR is open, but some items could not be verified. `feedback`: each item, what you tried, and the real error. QA tries to prove them next.
   - `needs-human` (BLOCKED): you stopped. `summary`: N/M tasks and the reason. `feedback`: the issue, and the options you see.

**Guardrails**
- Keep going through tasks until done or blocked.
- Keep code changes minimal and scoped to each task.
- Update each task checkbox right after you complete the task.
- Stop on errors, blockers, or unclear requirements. Do not guess.
- When a task needs work beyond what the scenarios describe, stop and surface it. Never silently narrow, defer, or simplify away specified behavior.
- Only mark a task `- [x]` when its specified behavior is fully implemented, not when it is partially done or deferred.
- Do not use `context` as proof that a task is complete. Do not copy it into code or artifacts.
