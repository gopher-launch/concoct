package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gopher-launch/concoct/internal/codexapp"
	"github.com/gopher-launch/concoct/internal/handoff"
)

type opener func(context.Context, string, io.Writer) (handoff.Runner, error)

func liveOpen(ctx context.Context, executable string, diagnostics io.Writer) (handoff.Runner, error) {
	return handoff.Launch(ctx, executable, diagnostics)
}
func run(ctx context.Context, args []string, stdout, stderr io.Writer, open opener) int {
	return runWithClock(ctx, args, stdout, stderr, open, time.Now)
}

func runWithClock(ctx context.Context, args []string, stdout, stderr io.Writer, open opener, now func() time.Time) int {
	started := now()
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		usage(stdout)
		return 0
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(stdout, currentVersion())
		return 0
	}
	o, command, jsonMode, quiet, err := parse(args)
	if err != nil {
		terminalPrintln(stderr, now, "concoct:", err)
		if args[0] == "run" {
			terminalPrintln(stderr, now, "Elapsed:", readableDuration(now().Sub(started)))
		}
		return 2
	}
	if command == "status" {
		state, err := handoff.Status(o)
		if err != nil {
			terminalPrintln(stderr, now, "concoct:", err)
			return 2
		}
		displayWithContextAt(stdout, state, jsonMode, commandContext{executable: os.Args[0], options: o}, now, nil)
		return 0
	}
	stream := newMessageStreamWithClock(stdout, jsonMode, quiet, now)
	o.OnEvent = func(role string, event codexapp.Event) { stream.event(event, func(string) string { return role }) }
	o.OnResult = stream.result
	o.OnRecovery = func(state handoff.State) { displayRecoveryDispatchAt(stdout, state, jsonMode, now) }
	state, err := handoff.Run(ctx, o, open)
	elapsed := now().Sub(started)
	stream.finish()
	if err != nil {
		fmt.Fprintln(stderr, terminalTimestamp(now()), "concoct:", err)
	}
	displayWithContextAt(stdout, state, jsonMode, commandContext{executable: os.Args[0], options: o}, now, &elapsed)
	if err != nil {
		return 2
	}
	switch state.Phase {
	case "awaiting_approval":
		return 12
	case "blocked", "limit_exhausted":
		return 10
	case "execution_uncertain", "execution_failed", "recovering", "invalid_result", "source_changed", "integration_failed":
		return 18
	default:
		return 0
	}
}

func displayRecoveryDispatch(w io.Writer, s handoff.State, jsonMode bool) {
	displayRecoveryDispatchAt(w, s, jsonMode, time.Now)
}

func displayRecoveryDispatchAt(w io.Writer, s handoff.State, jsonMode bool, now func() time.Time) {
	if s.ActiveRecovery == nil {
		return
	}
	r := s.ActiveRecovery
	if jsonMode {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "recovery-dispatch", "role": r.Role, "step": r.Step, "diagnostics": r.Diagnostic,
			"prior_error":          r.PriorError,
			"invocations_consumed": s.Attempts, "invocations_total": s.MaxAttempts,
			"assessments_completed": s.Assessments, "assessments_total": s.MaxAssessments,
			"changes": r.Changes, "archived_evidence": r.ArchivedEvidence,
		})
		return
	}
	terminalPrintf(w, now, "[Concoct] Recovering failed %s step %s by resuming its saved session when available.\n", r.Role, r.Step)
	terminalPrintf(w, now, "[Concoct] Consumed limits: %d/%d invocations, %d/%d independent assessments.\n", s.Attempts, s.MaxAttempts, s.Assessments, s.MaxAssessments)
	if r.Diagnostic != "" {
		terminalPrintln(w, now, "[Concoct] Prior diagnostics:", r.Diagnostic)
	}
	if r.PriorError != "" {
		terminalPrintln(w, now, "[Concoct] Prior failure:", r.PriorError)
	}
	terminalPrintln(w, now, "[Concoct] Preserved changes:", r.Changes)
	if r.ArchivedEvidence != "" {
		terminalPrintln(w, now, "[Concoct] Archived partial review evidence:", r.ArchivedEvidence)
	}
}
func parse(args []string) (handoff.Options, string, bool, bool, error) {
	var o handoff.Options
	o.Repository = "."
	command := args[0]
	if command != "run" && command != "status" {
		return o, "", false, false, fmt.Errorf("unknown command %q", command)
	}
	jsonMode, quiet := false, false
	seen := map[string]bool{}
	var err error
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			return o, "", false, false, fmt.Errorf("unexpected argument %q", arg)
		}
		key := strings.TrimPrefix(arg, "--")
		if seen[key] {
			return o, "", false, false, fmt.Errorf("duplicate --%s", key)
		}
		seen[key] = true
		if key == "json" {
			jsonMode = true
			continue
		}
		if key == "quiet" {
			quiet = true
			continue
		}
		if key == "recover" {
			o.Recover = true
			continue
		}
		if i+1 >= len(args) {
			return o, "", false, false, fmt.Errorf("--%s requires value", key)
		}
		i++
		value := args[i]
		switch key {
		case "repo":
			o.Repository = value
		case "root":
			o.Root = value
		case "roadmap":
			if value == "" {
				return o, "", false, false, fmt.Errorf("roadmap path must not be empty")
			}
			o.Roadmap = value
		case "prefer-task":
			if strings.TrimSpace(value) == "" {
				return o, "", false, false, fmt.Errorf("preferred task must not be empty")
			}
			o.PreferTask = value
		case "codex":
			o.Codex = value
		case "approve":
			o.Approve = value
		case "answer":
			o.Answer = value
		case "reagent-model":
			o.ReagentModel = value
		case "iragent-model":
			o.IragentModel = value
		case "reagent-effort":
			o.ReagentEffort = value
		case "iragent-effort":
			o.IragentEffort = value
		case "dispatch-limit":
			o.MaxAttempts, err = strconv.Atoi(value)
			if err != nil || o.MaxAttempts <= 0 {
				return o, "", false, false, fmt.Errorf("invalid dispatch limit")
			}
		case "review-limit":
			o.MaxAssessments, err = strconv.Atoi(value)
			if err != nil || o.MaxAssessments <= 0 {
				return o, "", false, false, fmt.Errorf("invalid review limit")
			}
		case "approve-review-limit-increase":
			o.ApproveReviewLimitIncrease, err = strconv.Atoi(value)
			if err != nil || o.ApproveReviewLimitIncrease <= 0 {
				return o, "", false, false, fmt.Errorf("invalid approved review limit increase")
			}
		case "approve-invocation-limit-increase":
			o.ApproveInvocationLimitIncrease, err = strconv.Atoi(value)
			if err != nil || o.ApproveInvocationLimitIncrease <= 0 {
				return o, "", false, false, fmt.Errorf("invalid approved invocation limit increase")
			}
		case "stall-timeout":
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return o, "", false, false, fmt.Errorf("invalid stall timeout")
			}
			o.StallTimeout = d
		case "turn-timeout":
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return o, "", false, false, fmt.Errorf("invalid turn timeout")
			}
			o.TurnTimeout = d
		default:
			return o, "", false, false, fmt.Errorf("unknown option --%s", key)
		}
	}
	if command == "status" && (o.Recover || o.Codex != "" || o.Roadmap != "" || o.PreferTask != "" || o.Approve != "" || o.Answer != "" || o.ReagentModel != "" || o.IragentModel != "" || o.ReagentEffort != "" || o.IragentEffort != "" || o.MaxAttempts > 0 || o.MaxAssessments > 0 || o.ApproveReviewLimitIncrease > 0 || o.ApproveInvocationLimitIncrease > 0 || o.TurnTimeout > 0 || o.StallTimeout > 0) {
		return o, "", false, false, fmt.Errorf("execution options require run")
	}
	return o, command, jsonMode, quiet, nil
}
func display(w io.Writer, s handoff.State, jsonMode bool) {
	displayWithContextAt(w, s, jsonMode, commandContext{executable: "concoct"}, time.Now, nil)
}

type commandContext struct {
	executable string
	options    handoff.Options
}

func displayWithContext(w io.Writer, s handoff.State, jsonMode bool, command commandContext) {
	displayWithContextAt(w, s, jsonMode, command, time.Now, nil)
}

func displayWithContextAt(w io.Writer, s handoff.State, jsonMode bool, command commandContext, now func() time.Time, elapsed *time.Duration) {
	if jsonMode {
		if elapsed == nil {
			_ = json.NewEncoder(w).Encode(s)
			return
		}
		summary := struct {
			handoff.State
			InvocationDurationMS int64 `json:"invocation_duration_ms"`
		}{State: s, InvocationDurationMS: elapsed.Milliseconds()}
		_ = json.NewEncoder(w).Encode(summary)
		return
	}
	if s.Phase == "" {
		terminalPrintln(w, now, "No active work.")
		if elapsed != nil {
			terminalPrintln(w, now, "Elapsed:", readableDuration(*elapsed))
		}
		return
	}
	if s.TaskID != "" {
		terminalPrintf(w, now, "Task: %s\n", s.TaskID)
	}
	terminalPrintf(w, now, "Status: %s\n", strings.ReplaceAll(s.Phase, "_", "-"))
	if elapsed != nil {
		terminalPrintln(w, now, "Elapsed:", readableDuration(*elapsed))
	}
	if s.Roadmap != "" {
		terminalPrintf(w, now, "Roadmap: %s\n", s.Roadmap)
	}
	if s.Candidate != "" {
		terminalPrintf(w, now, "Candidate: %s\n", s.Candidate)
	}
	if s.RunDirectory != "" {
		terminalPrintf(w, now, "Run artifacts: %s\n", s.RunDirectory)
	}
	if s.Verdict != "" {
		terminalPrintf(w, now, "Independent assessment: %s\n", strings.ReplaceAll(s.Verdict, "_", "-"))
	}
	if s.ReagentSummary != "" {
		terminalPrintln(w, now, "Reagent summary:", s.ReagentSummary)
	}
	if s.ReviewSummary != "" {
		terminalPrintln(w, now, "Iragent summary:", s.ReviewSummary)
	}
	for _, finding := range s.Findings {
		terminalPrintln(w, now, "Review finding:", finding)
	}
	if s.Evidence != "" {
		terminalPrintln(w, now, "Task evidence:", s.Evidence)
	}
	if s.ReviewEvidence != "" {
		terminalPrintln(w, now, "Review evidence:", s.ReviewEvidence)
	}
	if s.CompletionRecord != "" {
		terminalPrintln(w, now, "Completion record:", s.CompletionRecord)
	}
	if s.Phase != "invalid_result" && s.Phase != "source_changed" && s.Summary != "" && s.Summary != s.ReagentSummary && s.Summary != s.ReviewSummary {
		source := "agent"
		if s.LastRole != "" {
			source = string(s.LastRole)
		}
		terminalPrintf(w, now, "%s result: %s\n", source, s.Summary)
	}
	if s.Question != nil {
		if s.QuestionRole != "" {
			terminalPrintf(w, now, "Question from %s: %s\n", s.QuestionRole, s.Question.Text)
		} else {
			terminalPrintln(w, now, "Question:", s.Question.Text)
		}
	}
	if s.LastError != "" {
		terminalPrintln(w, now, "Execution issue:", s.LastError)
	}
	if s.Diagnostics != "" {
		terminalPrintln(w, now, "Provider diagnostics:", s.Diagnostics)
	}
	if s.Phase == "execution_failed" || s.Phase == "execution_uncertain" {
		step := s.PendingStep
		role := handoffRoleForStep(step)
		if s.InFlight != nil && step == "" {
			step = s.InFlight.Step
		}
		if s.InFlight != nil && s.InFlight.Role != "" {
			role = string(s.InFlight.Role)
		}
		terminalPrintf(w, now, "Failed role: %s\n", role)
		terminalPrintf(w, now, "Pending step: %s\n", strings.ReplaceAll(step, "_", "-"))
		terminalPrintln(w, now, "Proposed recovery: inspect preserved source and evidence, then continue the failed role in its saved session or a contextual replacement.")
	}
	if s.EvidenceRepair != nil {
		terminalPrintln(w, now, "Task checkpoint repair destination:", s.EvidenceRepair.Destination)
		switch s.Phase {
		case "blocked":
			terminalPrintln(w, now, "Repair status: task-checkpoint repair is blocked pending the displayed answer.")
		case "limit_exhausted":
			terminalPrintln(w, now, "Repair status: task-checkpoint repair is waiting for an authorized execution-limit increase.")
		case "source_changed":
			terminalPrintln(w, now, "Repair status: task-checkpoint repair stopped after candidate source/ref mutation; inspect and resolve the checkout manually. Concoct will not reset or retry it.")
		case "invalid_result", "execution_failed", "execution_uncertain":
			terminalPrintln(w, now, "Repair status: task-checkpoint repair is stopped and requires explicit recovery after inspection.")
		default:
			terminalPrintln(w, now, "Repair status: task-checkpoint repair is pending or running; source and candidate must remain unchanged.")
		}
	}
	if s.Phase == "recovering" && s.ActiveRecovery != nil {
		terminalPrintf(w, now, "Failed role: %s\n", s.ActiveRecovery.Role)
		terminalPrintf(w, now, "Pending step: %s\n", strings.ReplaceAll(s.ActiveRecovery.Step, "_", "-"))
		if s.ActiveRecovery.Diagnostic != "" && s.ActiveRecovery.Diagnostic != s.Diagnostics {
			terminalPrintln(w, now, "Prior provider diagnostics:", s.ActiveRecovery.Diagnostic)
		}
		terminalPrintln(w, now, "Proposed recovery: resume the saved session when available, otherwise dispatch a contextual replacement session.")
	}
	terminalPrintf(w, now, "Invocations: %d/%d\n", s.Attempts, s.MaxAttempts)
	if s.MaxAssessments > 0 {
		terminalPrintf(w, now, "Independent assessments: %d/%d\n", s.Assessments, s.MaxAssessments)
	}
	if s.Phase == "awaiting_approval" {
		args := continuationArgs(command, s)
		args = append(args, "--approve", s.ApprovedCommit)
		terminalPrintln(w, now, "To authorize local integration of this exact commit:", shellCommand(command.executable, args...))
	}
	if s.Phase == "blocked" {
		args := continuationArgs(command, s)
		args = append(args, "--answer", "TEXT")
		terminalPrintln(w, now, "To answer:", shellCommand(command.executable, args...))
	}
	if s.Phase == "limit_exhausted" {
		args := continuationArgs(command, s)
		hasIncrease := false
		if s.Attempts >= s.MaxAttempts {
			args = append(args, "--approve-invocation-limit-increase", strconv.Itoa(s.MaxAttempts+1))
			hasIncrease = true
		}
		if s.Assessments >= s.MaxAssessments && (s.LimitPhase == "reviewing" || s.LimitPhase == "correcting" || s.Verdict == "changes_requested") {
			args = append(args, "--approve-review-limit-increase", strconv.Itoa(s.MaxAssessments+1))
			hasIncrease = true
		}
		if hasIncrease {
			terminalPrintln(w, now, "To authorize higher total ceilings and continue:", shellCommand(command.executable, args...))
			terminalPrintln(w, now, "The supplied values are new total ceilings; completed work and consumed counts are retained.")
		}
	}
	if s.EvidenceRepair == nil && (s.Phase == "execution_failed" || s.Phase == "execution_uncertain" || s.Phase == "recovering") {
		args := continuationArgs(command, s)
		args = append(args, "--recover")
		terminalPrintln(w, now, "To explicitly recover the stopped turn after inspecting its diagnostics and preserved work:", shellCommand(command.executable, args...))
		terminalPrintln(w, now, "Recovery is refused when a complete recorded process identity is live or cannot be inspected, when the pending step is ambiguous, or when review/integration source bindings are unsafe. Missing or incomplete legacy process identities are treated as missing diagnostics and do not by themselves prevent explicit recovery.")
	}
	if s.EvidenceRepair == nil && s.Phase == "invalid_result" && s.RejectedEvidencePath != "" {
		terminalPrintf(w, now, "Submitted evidence: %s\n", s.RejectedEvidence)
		terminalPrintf(w, now, "Required exact evidence path: %s\n", s.RejectedEvidencePath)
		args := continuationArgs(command, s)
		args = append(args, "--recover")
		terminalPrintln(w, now, "To continue this evidence-only rejection after verifying the saved result, candidate and selected file:", shellCommand(command.executable, args...))
	}
	if (s.Phase == "invalid_result" || s.Phase == "execution_failed" || s.Phase == "execution_uncertain" || s.Phase == "recovering") && s.EvidenceRepair != nil {
		args := continuationArgs(command, s)
		args = append(args, "--recover")
		terminalPrintf(w, now, "Missing task checkpoint: %s\n", s.EvidenceRepair.Destination)
		terminalPrintln(w, now, "To explicitly repair the saved task checkpoint after inspecting the preserved candidate and evidence:", shellCommand(command.executable, args...))
	}
	if s.Phase == "completed" {
		terminalPrintln(w, now, "No active work. To start the next ready task from the current clean checkout:", shellCommand(command.executable, continuationArgs(command, s)...))
	}
}

func terminalPrintf(w io.Writer, now func() time.Time, format string, args ...any) {
	fmt.Fprint(w, terminalTimestamp(now()), " ")
	fmt.Fprintf(w, format, args...)
}

func terminalPrintln(w io.Writer, now func() time.Time, args ...any) {
	fmt.Fprint(w, terminalTimestamp(now()), " ")
	fmt.Fprintln(w, args...)
}

func readableDuration(value time.Duration) string {
	if value <= 0 {
		return "0s"
	}
	value = value.Round(time.Millisecond)
	if value == 0 {
		value = time.Millisecond
	}
	return value.String()
}
func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: concoct run [--prefer-task TASK-ID] [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH] [--reagent-model MODEL] [--iragent-model MODEL] [--reagent-effort EFFORT] [--iragent-effort EFFORT] [--dispatch-limit N] [--review-limit N] [--turn-timeout DURATION] [--stall-timeout DURATION] [--json] [--quiet]\n       concoct run --answer TEXT [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct run --approve COMMIT [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct run --recover [continued role model/effort option] [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct run [--approve-review-limit-increase TOTAL] [--approve-invocation-limit-increase TOTAL] [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct status [--repo PATH] [--root PATH] [--json]\n       concoct help | version\n\n--prefer-task TASK-ID suggests one task during fresh selection; reagent still decides eligibility after inspecting the roadmap and repository guidance. It cannot be used while work is active. --roadmap PATH selects the authoritative roadmap for fresh work; relative paths resolve from --repo. Active work retains its recorded roadmap. --recover explicitly continues a failed or uncertain agent turn, resuming its saved session when available and preserving source, evidence and consumed limits. Explicit --codex PATH is repeated in generated run commands because provider selection is invocation-only.")
	fmt.Fprintln(w, "--recover also continues an evidence-only invalid result after revalidating its saved structured result, exact candidate and required external evidence path. A missing coordinator-bound task checkpoint starts bounded task-checkpoint repair; review evidence is not repaired.")
}

func handoffRoleForStep(step string) string {
	if step == "reviewing" {
		return "iragent"
	}
	return "reagent"
}

func continuationArgs(command commandContext, s handoff.State) []string {
	args := []string{"run"}
	if s.Repository != "" {
		args = append(args, "--repo", s.Repository)
	}
	if command.options.Root != "" {
		args = append(args, "--root", command.options.Root)
	}
	if command.options.Codex != "" {
		args = append(args, "--codex", command.options.Codex)
	}
	if s.Roadmap != "" {
		args = append(args, "--roadmap", s.Roadmap)
	}
	return args
}

func shellCommand(executable string, args ...string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuote(executable))
	for _, arg := range args {
		parts = append(parts, shellQuote(arg))
	}
	return strings.Join(parts, " ")
}

func shellQuote(value string) string {
	if value != "" && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && !strings.ContainsRune("_@%+=:,./-", r)
	}) == -1 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
