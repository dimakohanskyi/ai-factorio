# Artifact: tasks.md

Read proposal.md first, and design.md if it exists. Apply needs tasks.md before it starts.
Also follow every string in ctx `rules.tasks`.

## Rules

Create the task list that breaks down the implementation work.

Before writing tasks, check design.md for Open Questions. If any of them
would change what gets built, resolve them with the user first - do not
bake an unstated assumption into the task list.
(Headless: put the question in the result file as `needs-human`, see `shared/conventions.md` section 2.)

**IMPORTANT: Follow the template below for tracked tasks.** The apply step parses
checkbox format to track progress. A box holding only `x` counts as done,
upper or lower case and with any spacing, so `- [ x]` is done too. Every
other marker, including `- [~]`, `- [-]` and an empty `- []`, reads as
unfinished. A line with no checkbox is not tracked at all.

Repo sections: write one `## <repo>` section for each repo in ctx `repos`, also when there is only one.
Each repo's apply step reads only its own section, so a section must not depend on reading another one.
A `##` heading ends a repo section, so task groups use `###`.

Guidelines:
- Group related tracked tasks under ### numbered headings inside the repo section
- Each tracked task MUST be a checkbox: `- [ ] X.Y Task description`
- Tasks should be small enough to complete in one session
- Order tasks by dependency (what must be done first?)
- Track only implementation and verification work. A line with no
  checkbox is not tracked, so do not write follow-up steps as tasks.
- Each task MUST state how to verify completion (a test, command,
  observable behavior, or delivered artifact). Put the verification in
  that task's checkbox description. Use a separate verification task only
  when it checks broader integration or system behavior that spans
  multiple implementation tasks.
- Each task group MUST land the tests and documentation its own work
  calls for. Do NOT collect testing or documentation into a final group -
  when a late group first exercises work from an early one, the failures
  cascade back through every group in between and force rework. A group
  whose work calls for neither, such as scaffolding or dependency setup,
  carries neither. A final group is for integration checks only, not for
  the tests and docs an earlier group owed.

Example:
```
# Tasks

## dwizard-mock

### 1. Setup

- [ ] 1.1 Create new module structure and verify expected files are present
- [ ] 1.2 Add dependencies to go.mod and verify `go build ./...` succeeds

### 2. Core Implementation

- [ ] 2.1 Implement data export function and verify the export test passes
- [ ] 2.2 Add CSV formatting utilities and verify unit tests cover quoting and delimiters
- [ ] 2.3 Document the export API in docs/export.md and verify the documented command runs as written
```

Reference the proposal scenarios for what needs to be built, design for how to build it.

## How apply uses this file

Read proposal.md, design.md (if it exists), and your repo's section of tasks.md.
Work through the pending tasks in order. Mark each one `- [x]` as soon as it is done.
Stop on a blocker or an unclear task: write the result file with `needs-human` and the question in `feedback`.
When every task is checked and the ctx `checks` pass, commit, push, and open or update the PR (`shared/conventions.md` sections 3, 6, 7).

## Template

Replace the `<!-- ... -->` comments. Repeat the `## <repo>` section for each repo.

```markdown
# Tasks

## <repo>

### 1. <!-- Task Group Name -->

- [ ] 1.1 <!-- Task description -->
- [ ] 1.2 <!-- Task description -->

### 2. <!-- Task Group Name -->

- [ ] 2.1 <!-- Task description -->
- [ ] 2.2 <!-- Task description -->
```
