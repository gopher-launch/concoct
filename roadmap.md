---
version: 1
project: concoct
updated: 2026-12-23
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

## CON-083 — Keep evidence paths stable throughout a task run

- Kind: task
- Status: ready
- Priority: medium
- Parent: none
- Depends on: none

**Objective:** Give agents one durable evidence location from initial selection through completion, so returning to the same task does not require reconciling obsolete paths.

**Context:** Current task association moves a selection run into its task directory after accepting the first candidate. Structured paths are rebound, but the original agent conversation and any self-references inside checkpoint prose retain the old location. Subsequent prompts supply the new path correctly. This is a demonstrated source of conflicting context, not a proven cause of CDP-014's initial path corruption.

**Acceptance criteria:**

- Allocate a canonical external run directory before initial dispatch and keep that directory and its task-checkpoint path unchanged through selection, review, correction, blocker answers, evidence repair, execution recovery, integration and completion. Associate the selected task through durable metadata/indexes rather than renaming the active run.
- Retain usable project/task organization, distinct task identities for separate roadmaps, unique repeated runs of the same task, invocation diagnostics, numbered reviews, completion receipts and latest-completion discovery. Human-readable labels and browsing structures do not determine authoritative identity or require changing active evidence paths.
- Ensure every role prompt, saved result binding, recovery record, diagnostic reference and generated continuation uses the recorded canonical location. Previously written checkpoint references remain usable because the location they name continues to exist; do not require agents to rewrite prior prose merely to track directory changes.
- Continue active and completed v0.1.0 records at their recorded locations, including both unassociated selection runs and runs already under task directories. Preserve readable historical evidence and completion discovery without bulk relocation or rewriting old agent conversations.
- Preserve repository-scoped locking, custom external roots, their supported absolute spelling, symlink containment checks and separation from the product repository. Retain taskless no-work and failed-selection diagnostics without inventing a selected task.
- Reconcile storage documentation, status output and path-sensitive fixtures. Keep the change limited to artifact location stability and association/discovery; existing review, evidence-repair, execution-limit and exact-commit approval semantics remain applicable.

**Verification:** Capture the initial prompt's task-checkpoint path and assert that the same file remains readable through a requested-changes/correction/reassessment cycle, blocked continuation, evidence repair, recovery after reload and completion. Put a self-reference in the original checkpoint and verify it stays resolvable. Cover repeated task IDs across roadmaps, repeated runs, taskless selection, diagnostic references, custom-root aliases, both legacy active layouts and old/new completion discovery. Existing handoff and recovery fixtures must work with the stable layout. No billable live Codex run is required.
