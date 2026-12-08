---
version: 1
project: concoct
updated: 2026-12-08
---

# Concoct implementation roadmap

This roadmap contains intended future work only. `capabilities.md` describes delivered behavior; Git history and external task/review evidence retain completed task specifications and delivery records. Task IDs are permanent and must not be reused.

Concoct coordinates one task through reagent implementation, independent iragent review and correction, and operator-authorized local integration. Agents own engineering judgment and verification. Concoct routes their results, retains execution context and enforces configured limits. The nominal workflow has been demonstrated on real Curu work, including a requested-changes cycle and exact-commit local integration.

## Delivery rules

- Execute and review one task at a time. Select the highest-priority suitable ready task; a planned task is not eligible until its prerequisites are satisfied and it is promoted to ready.
- Continue using manually directed reagent/iragent sessions to develop Concoct. Do not use the runner to build itself. CON-073 introduces a skill for the established operator workflow after the relevant usability changes settle.
- Every candidate includes implementation, proportionate verification, self-review and relevant documentation reconciliation. Independent review and explicit operator acceptance precede local integration. Publication remains operator-controlled.
- Reconcile documentation in the candidate for its intended post-integration state: summarize delivered behavior in `capabilities.md`, remove the completed task from this roadmap, remove its satisfied dependency references from remaining tasks, and promote newly eligible tasks when appropriate. Preserve the IDs and acceptance scope of all unfinished work.
- Before removing the active task specification, retain it with the ordinary external task evidence so review can assess the original scope. Completed specifications remain available through Git history and external evidence; do not create a second completion ledger in the roadmap or capabilities.
- `Depends on` names unfinished tasks still present in this roadmap. Remove a prerequisite reference only when delivery has satisfied it. Missing or misspelled references remain errors, never implicit evidence of completion. Retire epic/feature entries when they no longer organize unfinished work.
- `capabilities.md` describes current behavior and practical limits, organized by capability. It does not accumulate completed-task acceptance criteria, obsolete mechanisms or a chronological delivery log. Source remains the authority for implemented behavior.
- Keep trial output, investigations, diagnostics and review records outside the project. Use focused deterministic checks for these follow-ups; another billable live trial is not required solely for presentation or bookkeeping changes.

## CON-080 — Recover rejected evidence-path handoffs

- Kind: task
- Status: ready
- Priority: high
- Parent: none
- Depends on: none

**Objective:** Let an operator safely continue an otherwise valid agent handoff when its structured `evidence` field differs from the selected run's exact required path.

**Context:** Two Curu handoffs stopped at terminal `invalid_result` despite valid committed candidates and readable evidence at Concoct's required path. In CURU-033, a correction result put a Markdown link and check summary in `evidence` instead of the literal `task.md` path; the previous review verdict remained visible for the new candidate. In CURU-035, the initial selection result put a plain absolute project-root path in `evidence`, but the actual `task.md` was at the selection run's path supplied in the reagent prompt. Plain `run` could not advance and `run --recover` refused `invalid_result`. The latter case required manually associating the selection run with a task directory and rebasing saved artifact paths as well as correcting the state. Exact-path validation is right; the terminal dead end is the defect.

**Acceptance criteria:**

- Keep exact evidence-path validation for task and review results. Do not silently parse a path out of arbitrary Markdown or prose, or treat a malformed field as independent approval.
- Provide an explicit, documented continuation for an otherwise valid result rejected only because its `evidence` field differs from the selected path. Revalidate the saved structured result, the recorded task and candidate identity, the clean checkout at the exact candidate commit, and the readable selected external evidence file before advancing. Reject changed or ambiguous bindings.
- On successful continuation of a rejected initial `ready_for_review` selection, perform the ordinary task association: move the selection run under its task directory, update run metadata, and rebase all saved artifact paths before entering `reviewing`. On a rejected correction, enter `reviewing` for that candidate and clear the prior review verdict, findings, summary, and review-evidence binding as the normal accepted handoff does. Preserve completed assessment and invocation counts, authorized limits, task evidence, and audit trail. Do not require another source commit or count a new assessment for the rejected result.
- Apply the same safety principle to an otherwise valid independent review result with only an evidence-field mismatch: a completed assessment is counted once only after its exact candidate and selected review file pass validation. Do not overwrite or reuse an earlier numbered review.
- Make the error and status output identify the submitted value, required exact path, and supported continuation command. Tell agents in every role prompt to copy the exact supplied evidence path into `evidence` as a literal absolute path, with no Markdown or prose. Keep the file's final task location separate from the pre-selection path used in the initial result.

**Verification:** Use deterministic handoff fixtures for the CURU-035-shaped initial selection state, the CURU-033-shaped correction state, and an independent-review state. Exercise both Markdown-wrapped and wrong-directory evidence fields; explicit continuation; unchanged and changed candidate/evidence bindings; run association and path rebasing; stale prior-review clearing; no duplicate assessments or invocations; limit preservation; and repeated continuation. Check the CLI help and README against the implemented command. No new live Curu run is required.

## CON-070 — Retain completed assessment counts when continuing earlier records

- Kind: task
- Status: ready
- Priority: medium
- Parent: none
- Depends on: none

**Objective:** Correct the observed undercount when continuing a coordinator record created before the current assessment bookkeeping.

**Context:** CURU-001 reported `Independent assessments: 0/3` despite completed independent approval after crossing the CON-064 to CON-065 upgrade. A fresh CURU-014 run correctly reported `2/3`.

**Acceptance criteria:**

- Establish how the affected coordinator record represents its completed approval and why the count is omitted. Use retained structured coordinator/result metadata; record the diagnosis externally.
- Preserve a recorded completed independent assessment when loading or continuing an affected record. Count completed approved and changes-requested assessments once each; an incomplete assessment does not count as completed.
- Use the corrected count consistently in summaries, status, persisted continuation state and assessment-limit enforcement. Reopening the record must neither reset nor increment completed consumption.
- Keep current-record counting correct, including the fresh two-assessment correction cycle. Preserve the configured limit and all other consumed execution allowances.
- Keep any compatibility handling bounded to the affected coordinator record shape. Conflicting or insufficient structured metadata must not be converted into invented review history or guessed consumption; explain the limitation clearly.

**Verification:** Add a representative pre-count approval record showing `1/3`, a fresh requested-changes/approval record showing `2/3`, and repeated-load/continuation checks with no duplicate counting. Verify limit enforcement and incomplete/conflicting metadata. Use fixtures; do not restart or modify the original live trial.

## CON-073 — Provide a skill for the established Concoct operator workflow

- Kind: task
- Status: ready
- Priority: low
- Parent: none
- Depends on: none

**Objective:** Package the viable Concoct workflow as a reusable skill after its command-context, output and artifact-location changes settle.

**Acceptance criteria:**

- Document the implemented first-use and continuation workflow: prerequisites, one-task execution, automatic review/correction, explicit blocker answers, exact-commit integration approval, status and evidence inspection, and configured execution bounds.
- Teach the actual coordinator/agent responsibility split and distinguish automatic handoffs from operator decisions. Keep publication operator-controlled.
- Derive commands, paths and continuation guidance from current supported CLI behavior and documentation. Preserve explicit executable/root/repository context and use the settled external hierarchy.
- Follow the supported skill packaging and discovery conventions for the intended Codex environment. Verify the skill with ordinary deterministic instruction/example checks; a skill must not become a prerequisite for using the CLI.
- Update maintenance guidance so the skill stays aligned with implemented behavior as the workflow changes.

**Verification:** Check packaging/discovery and every command example against the implemented CLI and current documentation. Walk the instructions against the demonstrated nominal and correction workflows. Do not add speculative recovery commands or revive the retired skill's obsolete controller requirements.
