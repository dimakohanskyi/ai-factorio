---
name: update-change
description: Revise a change's existing planning artifacts (proposal, design, tasks) and keep them coherent with one another. Never edits code.
---

Revise a change's existing planning artifacts and keep them coherent. Never edit code.

You run headless. The request comes from the prompt: the note from the human, or feedback from the last round. With neither, do a coherence review.

**Steps**

1. **Read the context**

   Read the ctx JSON named in the prompt. It gives `change`, `change_dir`, `repos`, `context`, `rules`, `skillset_dir` and `result_file`.

   Read `<skillset_dir>/shared/writing-style.md` and `<skillset_dir>/shared/conventions.md`. Follow both.

2. **Find the artifacts**

   The artifacts are `proposal.md`, `design.md` and `tasks.md` in `change_dir`, in that build order. Edit only the ones that exist. `design.md` may be absent on purpose: leave it absent. If `proposal.md` or `tasks.md` is missing, do not create it: note it in the result and name propose as the step that writes it.

3. **Understand the request**
   - A specific revision ("the design now uses X") is the starting edit.
   - No request, or "make this coherent": read the artifacts and check them against each other for contradictions, gaps, and duplication.
   - If the request changes the change's *intent* rather than refining it: write nothing. Verdict `needs-human`; recommend a new change with its own ticket.

4. **Read and reconcile**
   - Read the artifacts the request touches and the change's other artifacts, from disk.
   - Draft the requested edit before you write anything. Work out exactly what it changes. Then check every other artifact against the draft in ANY direction: an edit to a later artifact may require revising an earlier one. Build order is a reading order, not a limit on which artifacts may be revised.
   - Note everything that is now inconsistent, missing, or contradictory.
   - If the change is already coherent, say so and write no revision.

5. **Apply, one artifact at a time**
   - For a substantial rewrite, read the artifact's rules and template first: `<skillset_dir>/artifacts/<name>.md`. Apply `rules.<name>` as constraints, without copying them.
   - Write each revision. Keep the rest of the file as it is.
   - No human confirms each edit mid-run. The result lists every revision, so the human checks them at the next gate. <!-- ponytail: source asked per edit; headless runs write and report instead. Add a gate after this step if unchecked edits bite. -->
   - A revision you are unsure the human wants: do not write it. Put it in `feedback` as a proposal.

6. **Point to the next step (guidance only, never act on it)**
   - Tasks already checked off: the code may no longer match the revised plan. Name the tasks to revisit, per `## <repo>` section.
   - Everything done and implemented: the next step is review.

7. **Write the result**

   Write `result_file` as `conventions.md` says:
   - `pass`: revisions written, or the change is already coherent. `summary`: the artifacts revised. `feedback`: each revision and why, the tasks to revisit, and any missing artifact.
   - `needs-human`: the request changes intent, or a revision needs a human choice. `feedback`: the question and the proposed revisions.

**Guardrails**
- Planning artifacts only. NEVER edit implementation code. If the revised plan implies code changes, name them and stop.
- Edit only the artifacts that exist. Do not create a missing one.
