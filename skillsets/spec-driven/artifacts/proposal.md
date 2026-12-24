# Artifact: proposal.md

Written first. Nothing comes before it except `intake.md` (the agreed intent, see `shared/conventions.md` section 5).
Also follow every string in ctx `rules.proposal`.

## Rules

Create the proposal document that establishes WHY this change is needed.

Sections:
- **Why**: 1-2 sentences on the problem or opportunity. What problem does this solve? Why now?
- **What Changes**: Bullet list of changes. Be specific about new behavior, modifications, or removals. Mark breaking changes with **BREAKING**.
- **Scenarios**: The acceptance scenarios for this change. One scenario per observable behavior. Each scenario is `### Scenario: <name>` followed by `- **WHEN**` and `- **THEN**` bullets (add `- **AND**` bullets when needed). Each scenario is a test case: the review and the verification check the work against it.
- **Impact**: Affected code, APIs, dependencies, or systems.

Write scenarios for behavior users or other systems can observe. Do not
name internal classes, functions, or libraries in a scenario. If the
change has no observable behavior (pure refactor, tooling, docs), write
one scenario that states what stays the same or what the maintainer can
now do. Do not invent a scenario just to fill the section.

Keep it concise (1-2 pages). Focus on the "why" not the "how" -
implementation details belong in design.md.

This is the foundation - design and tasks build on this.

## Template

Replace the `<!-- ... -->` comments. Do not leave them in the file.

```markdown
# Proposal

## Why

<!-- Explain the motivation for this change. What problem does this solve? Why now? -->

## What Changes

<!-- Describe what will change. Be specific about new behavior, modifications, or removals. Mark breaking changes with **BREAKING**. -->

## Scenarios

<!-- One scenario per observable behavior. Each scenario is a test case. Use WHEN and THEN
     bullets. Add AND bullets when needed. Do not name internal classes or functions. -->

### Scenario: <name>

- **WHEN** <trigger>
- **THEN** <observable outcome>

## Impact

<!-- Affected code, APIs, dependencies, systems -->
```
