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
