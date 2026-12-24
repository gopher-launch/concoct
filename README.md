# Concoct

Concoct coordinates one bounded roadmap task through reagent implementation, independent iragent review, correction when needed, and operator-authorized local integration. The coordinator does not push or publish, and instructs its agents not to do so.

## Install v0.1.0

This first release establishes the current usable workflow as a pre-1.0 baseline. Runtime support is limited to Linux with exactly Codex CLI 0.147.0; other Codex versions are rejected, including newer versions. Build with Go 1.27.2 or newer. Interfaces and compatibility may change in subsequent 0.x releases.

Install the tagged version:

```sh
go install github.com/gopher-launch/concoct/cmd/concoct@v0.1.0
concoct version
```

Ensure Go's binary installation directory (`GOBIN`, or `$(go env GOPATH)/bin` when unset) is on `PATH`. The tagged release binary reports `0.1.0`. To install from the current development checkout instead, run `go install ./cmd/concoct` in that checkout; its version reports `0.2.0-dev` with the embedded Git revision as described below.

Both agent roles run with `danger-full-access` and approval prompts disabled. Only run Concoct in a trusted checkout with host access you intend to give the agents. Exact-commit approval gates the coordinator's integration step; instructions against premature integration, pushing and publishing are workflow policy, not a technical restriction on agent commands.

## First use

With Codex CLI 0.147.0 installed and authenticated, make it available as `codex` or through `--codex PATH`. Start in a clean Git checkout on a named parent branch. Supply `AGENTS.md`, a bounded `roadmap.md` with ready work and `capabilities.md` describing delivered behavior. Run `concoct run`. Reagent selects one task, creates its branch in this checkout, implements and commits; Concoct automatically asks a separate iragent to assess that exact candidate in the same checkout.

For a repository with multiple roadmaps, select the authoritative backlog for fresh work with `concoct run --roadmap roadmap.md` or, for example, `concoct run --roadmap deploy/roadmap.md`. Relative paths resolve from the selected repository; absolute paths are accepted. Concoct validates the roadmap before dispatch, records its resolved path with active work, supplies its contents throughout implementation and review, and rejects attempts to switch roadmaps while that work remains active. A `capabilities.md` beside the selected roadmap applies when present; otherwise the repository-root capability document applies. Stable metadata distinguishes identical task IDs selected from different roadmaps. Run summaries and `status` show the recorded roadmap.

To suggest a particular task during fresh selection, use `concoct run --prefer-task TASK-ID`. Reagent still inspects the selected roadmap and repository guidance and decides whether the suggestion satisfies readiness, dependencies, scope and other selection requirements. An accepted suggestion continues through implementation and review in the same turn without another confirmation:

```sh
/tmp/concoct run --repo /path/to/checkout --prefer-task APP-002
```

If reagent declines the suggestion, Concoct displays its concrete reason, for example `task-preference-rejected: APP-002 has an unsatisfied dependency`, returns successfully, retains that invocation's diagnostics and usage for inspection with `status`, and leaves the next plain `concoct run` free to start fresh selection. It does not silently choose another task or retry. `--prefer-task` is invocation-only and is rejected while active work must be continued or resolved.

If iragent requests changes, Concoct sends its assessment and findings to reagent, then requests another independent assessment of the corrected commit. An approval displays the task, exact reviewed commit, role summaries and external review location. When an invocation remains, inspect the candidate and evidence before explicitly authorizing local integration with the generated command, such as `/tmp/concoct run --repo /path/to/checkout --root /path/to/external-root --codex /path/to/codex --approve COMMIT`. Concoct passes that exact authorization to reagent, which checks Git state, integrates locally and reports its result. A successful integration is retained in an external completion record and active state is released. `concoct status` shows the latest completed handoff; a later generated run command can start the next ready task from the current clean named checkout, including a descendant commit added by the operator after integration. Concoct does not decide whether the engineering or review narrative is correct.

The default role model is the provider recommendation; reagent uses medium effort and iragent high effort. Fresh runs can set `--reagent-model`, `--iragent-model`, `--reagent-effort`, `--iragent-effort`, `--dispatch-limit`, `--review-limit`, `--turn-timeout` and `--stall-timeout`. Timeouts use Go durations such as `20m`. A new run defaults to twelve agent invocations and three completed independent assessments. Consumption continues across correction, replacement sessions and integration. No integration starts without exact operator approval.

If an agent or provider stops before Concoct accepts a valid result, a plain `concoct run` remains stopped. Inspect `concoct status`, the reported provider diagnostic, the checkout and external evidence, then explicitly request continuation of that turn:

```sh
/tmp/concoct run --repo /path/to/checkout --root /path/to/external-root --recover
```

Recovery runs under the normal execution lock. Before every continuation dispatch it reports the failed role, inferred pending step, diagnostic, consumed limits and current source/evidence context. It refuses positively identified live prior processes, but treats absent older process identities and checkpoints as missing diagnostics under the operator's explicit continuation request. Concoct resumes the saved role session first and starts a contextual replacement only when that session is unavailable. The durable state remains stopped at `recovering` through provider, profile and session setup; only the atomic continuation in-flight record restores the ordinary workflow step. Commits, tracked and untracked changes, diagnostics and evidence are preserved. Partial review prose found during preparation or a retry is archived separately and never counted as an assessment. Review recovery revalidates the exact clean candidate on every explicit retry. Integration recovery accepts only safely reconcilable, unchanged parent/task refs and gives one exclusive instruction: guarded fast-forward when the parent remains at base, or verification without ref updates when it already names the authorized commit.

Agents receive explicit external task and review evidence destinations for writing, but new structured results do not repeat those paths. Concoct derives each required file from coordinator state and verifies that exact external readable regular file together with task, branch, base, candidate, review-number and authorization bindings. Legacy results that contain an `evidence` value remain readable for diagnostics; the value never selects a file. If the bound file is absent or unsafe, the handoff stops for the actual file failure. Previously stopped legacy evidence-path mismatches remain explicitly continuable with `--recover`, after the saved result and current bindings are revalidated; a successful continuation does not repeat the agent turn or assessment.

The failed invocation remains consumed, and an assessment is consumed only after its valid result is verified. A continued turn is counted once and can itself be recovered again within the retained limits. Add only the continued role's model/effort flags to `--recover` when an override is needed; a changed profile may require a replacement session. Concoct records the original and continuation settings across setup retries without altering the other role. If an execution allowance is already exhausted, the requested override is retained with the recovery audit. Authorizing a higher limit leaves the task stopped at `recovering`; a subsequent explicit `run --recover` refreshes its bindings, presents the recovery summary and validates the retained override before dispatch. Recovery is refused if a recorded prior process remains live, the pending step is ambiguous, the exact review candidate is dirty or different, or integration refs conflict. Older records may continue without process/checkpoint diagnostics when durable workflow fields identify one step; the agent receives the preserved checkout, evidence and explicit uncertainty rather than an invented prior outcome.

If a completed reagent or correction result has an identifiable candidate but the coordinator-bound `task.md` is missing, Concoct records a bounded evidence-repair phase. A new valid result gets one automatic reagent repair turn; a stopped or legacy evidence-mismatch record requires explicit `run --recover`. The repair prompt names the exact destination and saved result and permits only restoration or reconstruction from retained task scope and actual checks. Source, branch refs and the clean exact candidate must remain unchanged. A successful repair resumes ordinary review without counting an assessment; an insufficient or interrupted repair remains stopped with a supported recovery command, while source/ref mutation remains stopped for manual checkout resolution and is never reset or retried. This mechanism does not repair missing review evidence or authorize integration.

If Concoct stops at an execution limit, its summary shows every exhausted consumed/total allowance and prints a context-preserving continuation command. The suggested values are new total ceilings, not additional units. For example, after three completed assessments, authorizing a review total of five preserves `3/5` and leaves two assessments available:

```sh
/tmp/concoct run --repo /path/to/checkout --root /path/to/external-root --approve-review-limit-increase 5
```

Use `--approve-invocation-limit-increase TOTAL` for the invocation ceiling; both increase flags may be supplied together. Each total must be strictly greater than its recorded ceiling. Concoct validates the entire request before recording either change, preserves completed work and consumed counts, and continues the retained step only if no other allowance or workflow prerequisite still blocks it. These authorization flags do not change active role settings or replace exact-commit integration approval.

```sh
go test ./...
go vet ./...
go build -o /tmp/concoct ./cmd/concoct
/tmp/concoct help
/tmp/concoct version
/tmp/concoct status
/tmp/concoct run
/tmp/concoct run --prefer-task APP-002
/tmp/concoct run --recover
/tmp/concoct run --approve REVIEWED_COMMIT
```

Release builds report their source-defined version unchanged: the v0.1.0 tag reports `0.1.0`. When the source version ends in `-dev`, builds append the first 12 characters of Go's embedded Git revision, for example `0.2.0-dev+5745faded2b5`, and add `.dirty` for a modified checkout. Without revision metadata, such a development build reports `0.2.0-dev+unknown`. Ordinary `go build` and `go install` commands embed VCS metadata without custom linker flags when Go can identify the containing Git checkout.

`--repo PATH` selects the checkout and `--root PATH` selects an external Concoct storage root. The root must not resolve to the repository or one of its descendants, including through a symlink; Concoct rejects that configuration before creating state or dispatching an agent. Storage paths preserve the cleaned absolute spelling of the configured root for compatibility with exact paths in retained records; symlink resolution is used only for the containment check. New artifacts use this compact hierarchy (labels are normalized for browsing; the random IDs and JSON metadata carry identity):

```text
ROOT/
  repos/<repository-key>/                 # active-state index and run.lock
  projects/<project-label>--<random-id>/
    project.json
    selections/run--<random-id>/          # canonical run (or taskless selection)
    tasks/<task-label>--<random-id>/
      task.json
      receipts/completion-<identity>.json
      runs/run--<random-id> -> ../../selections/run--<random-id>/
    # A selected run remains at its original canonical location:
    selections/run--<random-id>/
      run.json
      evidence/task.md, review-01.md, ...
      invocations/<UTC-datetime-nanoseconds>[--NNN]/provider-*.log
```

The initial selection invocation starts under `selections`, which is the canonical run location for the rest of the task. After Concoct verifies a selected task, task metadata and a task-scoped browsing reference are created without moving the run or rebasing any structured paths. No-work and failed selections remain taskless so their diagnostics are retained without inventing a task ID. UTC invocation names use nanosecond precision and an atomic numeric suffix for collisions. Repository, roadmap, task and run identities are recorded in metadata rather than inferred from readable labels. Existing active records continue to use and expose their recorded legacy paths; history is not bulk-renamed.

`status` reads active state or the latest external completion record without contacting Codex. Suggested commands use POSIX-shell quoting and retain the invocation's executable, repository, explicit external root, explicit Codex provider executable and recorded roadmap, including the next-task command shown after integration. A separate `status` invocation has no provider selection and builds suggestions from its own executable, repository and root context plus recorded state. Each suggestion contains only its specific next action. Agent prose streams with role labels and blank lines between messages; structured commentary displays its human summary. Human-readable messages begin with local date, time, zone and numeric UTC offset, honoring the process timezone (including `TZ`); a streamed message receives one timestamp when it starts. Run and status summaries begin with `Task` when known and then `Status`. Every `run` summary also reports that command's monotonic wall-clock elapsed time. `--quiet` suppresses progress while keeping timestamped result summaries. `--json` remains JSON Lines without text prefixes; the final run summary includes numeric `invocation_duration_ms` in milliseconds. Completed agent results and Concoct's coordination status have distinct labels. A blocker displays a question; `concoct run --answer TEXT` sends the answer to its requesting role. Completed handoff boundaries can continue in a later `run`. Only an accepted `integrated` result releases active work; failed integration, blockers, invalid results and uncertain execution remain stopped on that task. Completion-record maintenance is retryable and never consumes an agent invocation. A malformed result, execution failure, timeout or limit exhaustion retains source and external state and reports the issue. An unrecorded in-flight turn is reported as uncertain on the next plain `run`; only explicit `--recover` can dispatch a checked continuation, resuming the saved session or falling back to a replacement. Each provider execution writes stderr in its invocation directory; `run` and `status` show the exact path, and the file can be read with `cat PATH`. Error-looking log lines alone do not mark a successful turn as failed. Task and review evidence files must be readable and outside the project before their paths are used in a handoff or displayed as an assessment. No old-run migration or automatic historical callback recovery is provided.

## Construction

Use ordinary manually directed Codex sessions for one bounded roadmap task at a time. Keep manual task and review records under `$HOME/.concoct/manual/<task-id>/` outside this repository. Independent review and explicit operator acceptance of the exact candidate precede local integration. CON-042 is frozen reference material, not an active implementation branch.
