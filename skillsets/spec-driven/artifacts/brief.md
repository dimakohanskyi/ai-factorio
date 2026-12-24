# Artifact: brief.md

The only planning artifact of the quick skill. It replaces proposal.md, design.md, and tasks.md for small work.
Written into `change_dir/brief.md`. Also follow every string in ctx `rules.brief`.

## Rules

Create brief.md for a small change: a bug fix, a small enhancement, or a chore.

Write in STE (`shared/writing-style.md`) in every stage of this workflow - the brief,
progress messages, and the final report. For the quick workflow these limits are strict:
- One instruction or one statement per sentence.
- Procedural sentences: 20 words or fewer. Descriptive sentences: 25 words or fewer.
- Use the active voice. Use the imperative for instructions.
- Use one word for one meaning. Do not use synonyms for the same thing.
- Do not hedge. Write a fact, or write that it is unknown and why.
- Keep paragraphs to 6 sentences or fewer.

Sections (follow the template):
- **Title**: one imperative line. It becomes the PR title.
- **Problem**: what is broken or missing, and how to reproduce it.
- **Root cause**: what causes it, with file:line references. Read the code
  before you write this section. Do not guess.
- **Fix**: what changes, and which files.
- **Verify**: the test, command, or observable result that proves the fix.
- **Assumptions**: every decision made without the user. "None" if none.
- **Tasks**: checkboxes `- [ ] N Task; how to verify it`. Apply tracks them.
  Add a test task for a bug fix. The last task runs format, lint, and tests.

Quick changes make no spec changes.

Escalation: this artifact is for small work. A change that users can see is
allowed. Escalate only if the change does one of these:
- Changes auth, permissions, or the handling of secrets.
- Adds or changes a database migration.
- Breaks a public contract: removes or renames an API or GraphQL field,
  or changes a response shape that clients read.
- Touches more than `Quick max files:` non-test files, as set in ctx `context`
  (default 10). Test files do not count.
If one applies, write the brief, then state under Assumptions:
"Escalate: <reason>". Recommend the spec-driven workflow.

## How quick uses this file

- Ask no questions. Take every decision from the ctx or from the defaults here.
- Before the first task: if brief.md has an "Escalate:" line, or the fix now meets an
  escalation rule above, stop. Create no branch and no PR. Write the result file with
  `needs-human` and the reason, and recommend the spec-driven workflow.
- Work through the tasks in order. Mark each one `- [x]` as soon as it is done.
  If a task is unclear or blocked, do not ask: stop with `needs-human`.
- When every task is checked and the ctx `checks` pass, commit, push, and open or update the PR
  (`shared/conventions.md` sections 3, 6, 7, with `Workflow: quick`).
  Title: the commit subject line. Body: the short PR body of `shared/conventions.md` section 3; the builder report goes to `reviews/apply--<repo>.md`.

## Template

Replace the `<!-- ... -->` comments. Do not leave them in the file.

```markdown
# <!-- Title: one line, imperative, for example "Reject empty spec files" -->

## Problem

<!-- What is broken or missing. How to reproduce it. -->

## Root cause

<!-- What causes the problem. Cite file:line. Write "Unknown" if not found. -->

## Fix

<!-- What changes. List the files. -->

## Verify

<!-- The test, command, or observable result that proves the fix. -->

## Assumptions

<!-- Decisions made without the user. Write "None" if there are none. -->

## Tasks

- [ ] 1 <!-- Task; how to verify it -->
- [ ] 2 Run the project format, lint, and test commands; verify they pass
```
