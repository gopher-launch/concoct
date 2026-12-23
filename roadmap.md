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

## CON-081 — Bind handoff evidence to coordinator-owned paths

- Kind: task
- Status: ready
- Priority: high
- Parent: none
- Depends on: none

**Objective:** Let a valid completed handoff advance when its required evidence exists, without making the operator recover from an agent's incorrect repetition of a pathname.

**Context:** On the v0.1.0 release, CDP-013 produced a clean corrected candidate and a readable checkpoint at the required external location, but returned an evidence path under the source checkout. The handoff stopped until explicit recovery substituted the known correct path. Current prompts already require literal copying. CON-080 delivered that narrow recovery mechanism; this task deliberately replaces the model-authored path-echo requirement while retaining authoritative file-location and candidate checks.

**Acceptance criteria:**

- Derive the required task or numbered review evidence path from coordinator state and the current workflow step. New role-result schemas and prompts do not require an agent to repeat that path in its structured result. Agents still receive an explicit location for writing their evidence.
- Before accepting a completed handoff, verify the required external readable regular file and all applicable task, branch, base, exact-candidate, review-number and authorization bindings. A clean commit alone is insufficient. Do not search for substitute files or extract a pathname from agent prose or Markdown.
- Continue reading legacy results containing `evidence`. A missing/null value or incorrect legacy pathname string alone does not stop a newly completed handoff when the coordinator-bound file and every other binding validate. Retain the submitted value for diagnostics without using it to select the file. When the bound file is absent or unsafe, retain the result and report the actual evidence failure rather than claiming that changing a returned string would be sufficient.
- Preserve explicit continuation of already-stopped CON-080 records. Revalidate the saved result and current bindings before accepting it; do not automatically replay old stopped work merely because the executable was upgraded. A valid continuation consumes no replacement implementation turn or duplicate assessment.
- Record enough durable rejection context to distinguish a completed result with unavailable task evidence from malformed results, changed source, ambiguous identity, and incomplete execution. Preserve the completed result, role, workflow step, original and corrected candidate identities where applicable, and existing consumption for bounded follow-up recovery.
- Apply the change consistently to initial implementation, correction, independent review and authorized integration. A corrected candidate enters review with the previous verdict cleared. A review is counted once only after its bound file validates; numbered review files remain distinct. Integration retains exact-commit operator authorization.
- Reconcile README, capability descriptions, design guidance and diagnostic output with coordinator-owned paths. Preserve external-root containment checks, supported custom-root spelling and existing execution limits.

**Verification:** Use deterministic fixtures for the CDP-013 correction shape, an initial ready result, and independent-review results. Exercise absent/null legacy path values, wrong directories, corrupted identifiers and Markdown-wrapped values with the correct file present; missing, unreadable, non-regular and repository-contained bound files; changed or ambiguous task/candidate bindings; stale-review clearing; repeated continuation; and exact-once consumption. Verify new provider schema compatibility and an integration result using the revised schema. Fixtures must distinguish the path supplied in the actual prompt, the file the simulated agent writes, and the value it returns rather than obtaining all three from the coordinator's path helper. No billable live Codex run is required.

## CON-082 — Repair missing task checkpoints without repeating implementation

- Kind: task
- Status: planned
- Priority: high
- Parent: none
- Depends on: CON-081

**Objective:** Recover a completed implementation or correction whose task checkpoint is missing, while preserving the committed work and requiring ordinary independent review afterward.

**Context:** CDP-014 returned a corrupted evidence path, and the expected selection-run `task.md` was absent. Its candidate branch was clean. Existing `--recover` checks for that file before opening a provider, so neither recovery nor plain `run` can ask the agent to repair the checkpoint. The capture does not establish whether a genuine checkpoint exists at another location.

**Acceptance criteria:**

- Recognize the bounded case of a saved completed implementation or correction result with an identifiable task, workflow step, exact candidate and missing coordinator-bound task checkpoint. Support both new records and the existing v0.1.0 evidence-mismatch record shape. Reject ambiguous outcomes, changed candidate bindings and cases requiring execution recovery instead.
- Provide a repair turn for task-checkpoint evidence only. For a newly completed, otherwise valid handoff, allow at most one automatic repair attempt for that completed result within the configured execution bounds. For an already-stopped record, an explicit `run --recover` requests the repair. A failed or insufficient repair remains stopped; further repair attempts require explicit operator continuation.
- Resume the original reagent session when available, otherwise supply a contextual replacement. Identify the authoritative destination, saved completed result, original task identity, relevant source baseline and available evidence. Preserve any existing misplaced checkpoint and repair history. Reagent may restore a genuinely matching checkpoint or reconstruct it from authoritative original task scope and actual retained work/check records. Missing scope or verification facts must remain explicit and produce a blocker when necessary; a placeholder file or invented successful checks are not a repair.
- Keep the repair limited to external task evidence and its coordination record. Require the same clean candidate checkout before and after the turn, with source, branch refs and candidate identity unchanged. If an agent changes source or refs, preserve the observed work, report the violation and stop rather than resetting it or advancing.
- Hold repair preparation, in-flight execution and completion in durable states that remain accurate after interruption or provider/setup failure. Respect existing process-ownership checks where available, role settings, timeouts, execution locks and authorized ceilings. Count a repair invocation only when dispatched; preserve all previous invocation and assessment consumption.
- After successful repair and ordinary evidence/candidate validation, resume the pending initial or correction handoff. Reuse the existing candidate, clear a superseded review when appropriate and perform its required independent assessment. Repair never manufactures an approved verdict, counts as an assessment or authorizes integration. Missing independent-review evidence remains subject to independent reassessment rather than this task-checkpoint repair mechanism.
- Make run/status output explain whether evidence is missing, a repair is pending/running, or a decision is needed. Show the exact destination, applicable diagnostic and one supported next action. Help and README must describe the implemented recovery boundaries; do not repeatedly suggest a path-only continuation when it cannot repair the identified condition.

**Verification:** Reproduce the CDP-014 shape with evidence written only to a wrong location and with no checkpoint anywhere; do not pre-create the expected file. Cover initial and correction results, new automatic repair, explicit continuation of legacy stopped records, session replacement, unavailable original scope, source/ref mutation, exhausted allowances, provider/setup failure, interrupted repair, repeated explicit attempts and successful return to ordinary review. Assert candidate preservation, no duplicated implementation or assessments, and unchanged exact-commit integration approval. Use deterministic runners and temporary Git repositories; no live Curu run is required.

## CON-083 — Keep evidence paths stable throughout a task run

- Kind: task
- Status: planned
- Priority: medium
- Parent: none
- Depends on: CON-081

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