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
		fmt.Fprintln(stderr, "concoct:", err)
		return 2
	}
	if command == "status" {
		state, err := handoff.Status(o)
		if err != nil {
			fmt.Fprintln(stderr, "concoct:", err)
			return 2
		}
		displayWithContext(stdout, state, jsonMode, commandContext{executable: os.Args[0], options: o})
		return 0
	}
	stream := newMessageStream(stdout, jsonMode, quiet)
	o.OnEvent = func(role string, event codexapp.Event) { stream.event(event, func(string) string { return role }) }
	o.OnResult = stream.result
	o.OnRecovery = func(state handoff.State) { displayRecoveryDispatch(stdout, state, jsonMode) }
	state, err := handoff.Run(ctx, o, open)
	stream.finish()
	if err != nil {
		fmt.Fprintln(stderr, "concoct:", err)
	}
	displayWithContext(stdout, state, jsonMode, commandContext{executable: os.Args[0], options: o})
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
	fmt.Fprintf(w, "[Concoct] Recovering failed %s step %s by resuming its saved session when available.\n", r.Role, r.Step)
	fmt.Fprintf(w, "[Concoct] Consumed limits: %d/%d invocations, %d/%d independent assessments.\n", s.Attempts, s.MaxAttempts, s.Assessments, s.MaxAssessments)
	if r.Diagnostic != "" {
		fmt.Fprintln(w, "[Concoct] Prior diagnostics:", r.Diagnostic)
	}
	if r.PriorError != "" {
		fmt.Fprintln(w, "[Concoct] Prior failure:", r.PriorError)
	}
	fmt.Fprintln(w, "[Concoct] Preserved changes:", r.Changes)
	if r.ArchivedEvidence != "" {
		fmt.Fprintln(w, "[Concoct] Archived partial review evidence:", r.ArchivedEvidence)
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
	displayWithContext(w, s, jsonMode, commandContext{executable: "concoct"})
}

type commandContext struct {
	executable string
	options    handoff.Options
}

func displayWithContext(w io.Writer, s handoff.State, jsonMode bool, command commandContext) {
	if jsonMode {
		_ = json.NewEncoder(w).Encode(s)
		return
	}
	if s.Phase == "" {
		fmt.Fprintln(w, "No active work.")
		return
	}
	fmt.Fprintf(w, "Concoct: %s\n", strings.ReplaceAll(s.Phase, "_", "-"))
	if s.Roadmap != "" {
		fmt.Fprintf(w, "Roadmap: %s\n", s.Roadmap)
	}
	if s.TaskID != "" {
		fmt.Fprintf(w, "Task: %s\n", s.TaskID)
	}
	if s.Candidate != "" {
		fmt.Fprintf(w, "Candidate: %s\n", s.Candidate)
	}
	if s.RunDirectory != "" {
		fmt.Fprintf(w, "Run artifacts: %s\n", s.RunDirectory)
	}
	if s.Verdict != "" {
		fmt.Fprintf(w, "Independent assessment: %s\n", strings.ReplaceAll(s.Verdict, "_", "-"))
	}
	if s.ReagentSummary != "" {
		fmt.Fprintln(w, "Reagent summary:", s.ReagentSummary)
	}
	if s.ReviewSummary != "" {
		fmt.Fprintln(w, "Iragent summary:", s.ReviewSummary)
	}
	for _, finding := range s.Findings {
		fmt.Fprintln(w, "Review finding:", finding)
	}
	if s.Evidence != "" {
		fmt.Fprintln(w, "Task evidence:", s.Evidence)
	}
	if s.ReviewEvidence != "" {
		fmt.Fprintln(w, "Review evidence:", s.ReviewEvidence)
	}
	if s.CompletionRecord != "" {
		fmt.Fprintln(w, "Completion record:", s.CompletionRecord)
	}
	if s.Phase != "invalid_result" && s.Phase != "source_changed" && s.Summary != "" && s.Summary != s.ReagentSummary && s.Summary != s.ReviewSummary {
		source := "agent"
		if s.LastRole != "" {
			source = string(s.LastRole)
		}
		fmt.Fprintf(w, "%s result: %s\n", source, s.Summary)
	}
	if s.Question != nil {
		if s.QuestionRole != "" {
			fmt.Fprintf(w, "Question from %s: %s\n", s.QuestionRole, s.Question.Text)
		} else {
			fmt.Fprintln(w, "Question:", s.Question.Text)
		}
	}
	if s.LastError != "" {
		fmt.Fprintln(w, "Execution issue:", s.LastError)
	}
	if s.Diagnostics != "" {
		fmt.Fprintln(w, "Provider diagnostics:", s.Diagnostics)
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
		fmt.Fprintf(w, "Failed role: %s\n", role)
		fmt.Fprintf(w, "Pending step: %s\n", strings.ReplaceAll(step, "_", "-"))
		fmt.Fprintln(w, "Proposed recovery: inspect preserved source and evidence, then continue the failed role in its saved session or a contextual replacement.")
	}
	if s.Phase == "recovering" && s.ActiveRecovery != nil {
		fmt.Fprintf(w, "Failed role: %s\n", s.ActiveRecovery.Role)
		fmt.Fprintf(w, "Pending step: %s\n", strings.ReplaceAll(s.ActiveRecovery.Step, "_", "-"))
		if s.ActiveRecovery.Diagnostic != "" && s.ActiveRecovery.Diagnostic != s.Diagnostics {
			fmt.Fprintln(w, "Prior provider diagnostics:", s.ActiveRecovery.Diagnostic)
		}
		fmt.Fprintln(w, "Proposed recovery: resume the saved session when available, otherwise dispatch a contextual replacement session.")
	}
	fmt.Fprintf(w, "Invocations: %d/%d\n", s.Attempts, s.MaxAttempts)
	if s.MaxAssessments > 0 {
		fmt.Fprintf(w, "Independent assessments: %d/%d\n", s.Assessments, s.MaxAssessments)
	}
	if s.Phase == "awaiting_approval" {
		args := continuationArgs(command, s)
		args = append(args, "--approve", s.ApprovedCommit)
		fmt.Fprintln(w, "To authorize local integration of this exact commit:", shellCommand(command.executable, args...))
	}
	if s.Phase == "blocked" {
		args := continuationArgs(command, s)
		args = append(args, "--answer", "TEXT")
		fmt.Fprintln(w, "To answer:", shellCommand(command.executable, args...))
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
			fmt.Fprintln(w, "To authorize higher total ceilings and continue:", shellCommand(command.executable, args...))
			fmt.Fprintln(w, "The supplied values are new total ceilings; completed work and consumed counts are retained.")
		}
	}
	if s.Phase == "execution_failed" || s.Phase == "execution_uncertain" || s.Phase == "recovering" {
		args := continuationArgs(command, s)
		args = append(args, "--recover")
		fmt.Fprintln(w, "To explicitly recover the stopped turn after inspecting its diagnostics and preserved work:", shellCommand(command.executable, args...))
		fmt.Fprintln(w, "Recovery is refused when a complete recorded process identity is live or cannot be inspected, when the pending step is ambiguous, or when review/integration source bindings are unsafe. Missing or incomplete legacy process identities are treated as missing diagnostics and do not by themselves prevent explicit recovery.")
	}
	if s.Phase == "completed" {
		fmt.Fprintln(w, "No active work. To start the next ready task from the current clean checkout:", shellCommand(command.executable, continuationArgs(command, s)...))
	}
}
func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: concoct run [--prefer-task TASK-ID] [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH] [--reagent-model MODEL] [--iragent-model MODEL] [--reagent-effort EFFORT] [--iragent-effort EFFORT] [--dispatch-limit N] [--review-limit N] [--turn-timeout DURATION] [--stall-timeout DURATION] [--json] [--quiet]\n       concoct run --answer TEXT [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct run --approve COMMIT [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct run --recover [continued role model/effort option] [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct run [--approve-review-limit-increase TOTAL] [--approve-invocation-limit-increase TOTAL] [--repo PATH] [--root PATH] [--roadmap PATH] [--codex PATH]\n       concoct status [--repo PATH] [--root PATH] [--json]\n       concoct help | version\n\n--prefer-task TASK-ID suggests one task during fresh selection; reagent still decides eligibility after inspecting the roadmap and repository guidance. It cannot be used while work is active. --roadmap PATH selects the authoritative roadmap for fresh work; relative paths resolve from --repo. Active work retains its recorded roadmap. --recover explicitly continues a failed or uncertain agent turn, resuming its saved session when available and preserving source, evidence and consumed limits. Explicit --codex PATH is repeated in generated run commands because provider selection is invocation-only.")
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
