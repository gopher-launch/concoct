package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopher-launch/concoct/internal/codexapp"
	"github.com/gopher-launch/concoct/internal/handoff"
)

func TestApprovalAndAnswerOptions(t *testing.T) {
	for _, tc := range []struct {
		args                     []string
		wantApproval, wantAnswer string
		wantReviewLimit          int
	}{{[]string{"run", "--approve", "abc"}, "abc", "", 0}, {[]string{"run", "--answer", "Use safe mode"}, "", "Use safe mode", 0}, {[]string{"run", "--review-limit", "2"}, "", "", 2}} {
		o, command, _, _, err := parse(tc.args)
		if err != nil || command != "run" || o.Approve != tc.wantApproval || o.Answer != tc.wantAnswer || o.MaxAssessments != tc.wantReviewLimit {
			t.Fatalf("parse %v: %+v %v", tc.args, o, err)
		}
	}
	for _, args := range [][]string{{"run", "--review-limit", "2x"}, {"status", "--approve", "abc"}, {"status", "--answer", "yes"}} {
		if _, _, _, _, err := parse(args); err == nil {
			t.Fatalf("accepted invalid args %v", args)
		}
	}
	o, _, _, _, err := parse([]string{"run", "--approve-review-limit-increase", "5", "--approve-invocation-limit-increase", "14"})
	if err != nil || o.ApproveReviewLimitIncrease != 5 || o.ApproveInvocationLimitIncrease != 14 {
		t.Fatalf("parse limit increases: %+v %v", o, err)
	}
	o, _, _, _, err = parse([]string{"run", "--roadmap", "deploy/roadmap.md"})
	if err != nil || o.Roadmap != "deploy/roadmap.md" {
		t.Fatalf("parse roadmap: %+v %v", o, err)
	}
	o, _, _, _, err = parse([]string{"run", "--prefer-task", "APP-002"})
	if err != nil || o.PreferTask != "APP-002" {
		t.Fatalf("parse preferred task: %+v %v", o, err)
	}
	if _, _, _, _, err := parse([]string{"run", "--prefer-task", ""}); err == nil {
		t.Fatal("accepted empty preferred task")
	}
	if _, _, _, _, err := parse([]string{"status", "--prefer-task", "APP-002"}); err == nil {
		t.Fatal("status accepted preferred task")
	}
	if _, _, _, _, err := parse([]string{"status", "--roadmap", "roadmap.md"}); err == nil {
		t.Fatal("status accepted run-only roadmap selection")
	}
	if _, _, _, _, err := parse([]string{"run", "--roadmap", ""}); err == nil {
		t.Fatal("accepted empty roadmap path")
	}
	o, command, _, _, err := parse([]string{"run", "--recover", "--iragent-model", "replacement"})
	if err != nil || command != "run" || !o.Recover || o.IragentModel != "replacement" {
		t.Fatalf("parse recovery: %+v %s %v", o, command, err)
	}
	if _, _, _, _, err := parse([]string{"status", "--recover"}); err == nil {
		t.Fatal("status accepted recovery")
	}
	for _, args := range [][]string{{"run", "--approve-review-limit-increase", "0"}, {"run", "--approve-invocation-limit-increase", "bad"}, {"status", "--approve-review-limit-increase", "5"}} {
		if _, _, _, _, err := parse(args); err == nil {
			t.Fatalf("accepted invalid increase args %v", args)
		}
	}
}

func TestSummaryOrderingTimestampAndInvocationDuration(t *testing.T) {
	local := time.FixedZone("NPT", 5*60*60+45*60)
	now := func() time.Time { return time.Date(2026, 11, 28, 12, 34, 56, 0, local) }
	elapsed := 2*time.Minute + 3456*time.Millisecond
	state := handoff.State{Phase: "awaiting_approval", TaskID: "APP-002", MaxAttempts: 12, MaxAssessments: 3}
	var out bytes.Buffer
	displayWithContextAt(&out, state, false, commandContext{executable: "concoct"}, now, &elapsed)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) < 3 || !strings.Contains(lines[0], "Task: APP-002") || !strings.Contains(lines[1], "Status: awaiting-approval") || !strings.Contains(lines[2], "Elapsed: 2m3.456s") {
		t.Fatalf("summary ordering or elapsed duration: %q", out.String())
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "[2026-11-28 12:34:56 NPT +05:45] ") {
			t.Fatalf("untimestamped coordination message: %q", line)
		}
	}

	out.Reset()
	displayWithContextAt(&out, state, true, commandContext{}, now, &elapsed)
	var record map[string]any
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if got := record["invocation_duration_ms"]; got != float64(123456) {
		t.Fatalf("JSON invocation duration = %#v, output=%q", got, out.String())
	}
	if strings.Contains(out.String(), "NPT") || strings.Contains(out.String(), "[2026-") {
		t.Fatalf("timestamp prefix corrupted JSON: %q", out.String())
	}
}

func TestInvalidRunReportsTimestampedElapsedTime(t *testing.T) {
	start := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	times := []time.Time{start, start.Add(1500 * time.Millisecond), start.Add(1500 * time.Millisecond), start.Add(1500 * time.Millisecond)}
	index := 0
	now := func() time.Time {
		value := times[index]
		index++
		return value
	}
	var stdout, stderr bytes.Buffer
	if exit := runWithClock(nil, []string{"run", "--unknown", "value"}, &stdout, &stderr, nil, now); exit != 2 {
		t.Fatalf("exit = %d", exit)
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "[2026-11-28 12:00:01 UTC +00:00] concoct: unknown option --unknown") || !strings.Contains(stderr.String(), "Elapsed: 1.5s") {
		t.Fatalf("invalid run output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestHelpDocumentsPreferredTask(t *testing.T) {
	var out bytes.Buffer
	usage(&out)
	for _, want := range []string{"--prefer-task TASK-ID", "suggests one task during fresh selection", "reagent still decides eligibility", "cannot be used while work is active"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help lacks %q: %s", want, out.String())
		}
	}
}

func TestRecoveryPresentationIncludesContextualCommand(t *testing.T) {
	var out bytes.Buffer
	s := handoff.State{
		Phase: "execution_failed", Repository: "/tmp/repo with space", Roadmap: "/tmp/repo with space/roadmap.md",
		PendingStep: "reviewing", Diagnostics: "/tmp/provider.log", Attempts: 2, MaxAttempts: 12, Assessments: 0, MaxAssessments: 3,
		InFlight: &handoff.InFlight{Role: "iragent", ThreadID: "failed-thread", Step: "reviewing"},
	}
	displayWithContext(&out, s, false, commandContext{executable: "/tmp/concoct tool", options: handoff.Options{Root: "/tmp/root;literal"}})
	for _, want := range []string{"Failed role: iragent", "Pending step: reviewing", "Provider diagnostics: /tmp/provider.log", "Invocations: 2/12", "complete recorded process identity is live or cannot be inspected", "Missing or incomplete legacy process identities are treated as missing diagnostics", "'/tmp/concoct tool' run --repo '/tmp/repo with space' --root '/tmp/root;literal' --roadmap '/tmp/repo with space/roadmap.md' --recover"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "prior owned processes remain uncertain") {
		t.Fatalf("legacy diagnostic gaps were presented as a recovery refusal: %s", out.String())
	}
	out.Reset()
	s.Phase = "recovering"
	s.InFlight = nil
	s.ActiveRecovery = &handoff.Recovery{Role: "iragent", Step: "reviewing", Diagnostic: "/tmp/prior-provider.log"}
	displayWithContext(&out, s, false, commandContext{executable: "/tmp/concoct tool", options: handoff.Options{Root: "/tmp/root;literal"}})
	for _, want := range []string{"Status: recovering", "Failed role: iragent", "Pending step: reviewing", "Prior provider diagnostics: /tmp/prior-provider.log", "--recover"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("recovering status missing %q in %s", want, out.String())
		}
	}
}

func TestEvidenceRepairPresentationCoversStoppedSubstates(t *testing.T) {
	for _, tc := range []struct {
		phase string
		want  []string
		avoid string
	}{
		{"blocked", []string{"Task checkpoint repair destination: /tmp/external/task.md", "Repair status: task-checkpoint repair is blocked", "--answer TEXT"}, "--recover"},
		{"limit_exhausted", []string{"Task checkpoint repair destination: /tmp/external/task.md", "Repair status: task-checkpoint repair is waiting", "--approve-invocation-limit-increase 4"}, "--recover"},
		{"invalid_result", []string{"Task checkpoint repair destination: /tmp/external/task.md", "Repair status: task-checkpoint repair is stopped", "--recover"}, "--answer TEXT"},
		{"source_changed", []string{"Task checkpoint repair destination: /tmp/external/task.md", "source/ref mutation", "resolve the checkout manually"}, "--recover"},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			state := handoff.State{Phase: tc.phase, Repository: "/tmp/repo", Roadmap: "/tmp/repo/roadmap.md", TaskID: "APP-002", Attempts: 3, MaxAttempts: 3, MaxAssessments: 3, EvidenceRepair: &handoff.EvidenceRepair{Destination: "/tmp/external/task.md"}}
			if tc.phase == "blocked" {
				state.Question = &codexapp.RoleQuestion{Text: "need scope"}
			}
			var out bytes.Buffer
			displayWithContext(&out, state, false, commandContext{executable: "concoct", options: handoff.Options{Root: "/tmp/root"}})
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q in %s", want, out.String())
				}
			}
			if tc.avoid != "" && strings.Contains(out.String(), tc.avoid) {
				t.Fatalf("unexpected action %q in %s", tc.avoid, out.String())
			}
		})
	}
}

func TestRecoveryDispatchPresentationIsReadableAndJSONSafe(t *testing.T) {
	s := handoff.State{Attempts: 2, MaxAttempts: 12, Assessments: 1, MaxAssessments: 3, ActiveRecovery: &handoff.Recovery{Role: "iragent", Step: "reviewing", Diagnostic: "/tmp/prior.log", PriorError: "capacity unavailable", Changes: "external evidence: review-03.md (new)", ArchivedEvidence: "/tmp/review-03-partial.md"}}
	var out bytes.Buffer
	displayRecoveryDispatch(&out, s, false)
	for _, want := range []string{"Recovering failed iragent step reviewing", "2/12 invocations", "1/3 independent assessments", "/tmp/prior.log", "capacity unavailable", "review-03-partial.md"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in recovery dispatch %s", want, out.String())
		}
	}
	out.Reset()
	displayRecoveryDispatch(&out, s, true)
	var record map[string]any
	if err := json.Unmarshal(out.Bytes(), &record); err != nil || record["type"] != "recovery-dispatch" || record["role"] != "iragent" {
		t.Fatalf("JSON recovery dispatch: %#v %v output=%q", record, err, out.String())
	}
}

func TestCompletedPresentationOffersNextRunAndHistory(t *testing.T) {
	var out bytes.Buffer
	displayWithContext(&out, handoff.State{Phase: "completed", Repository: "/tmp/repo with space", Roadmap: "/tmp/repo with space/roadmap.md", TaskID: "APP-002", Candidate: "abc123", CompletionRecord: "/tmp/completion.json", Attempts: 5, MaxAttempts: 12}, false, commandContext{executable: "/tmp/concoct tool", options: handoff.Options{Root: "/tmp/external root"}})
	for _, want := range []string{"Status: completed", "Task: APP-002", "Completion record: /tmp/completion.json", "No active work.", "'/tmp/concoct tool' run --repo '/tmp/repo with space' --root '/tmp/external root' --roadmap '/tmp/repo with space/roadmap.md'"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
}
func TestApprovalAndBlockerPresentation(t *testing.T) {
	var out bytes.Buffer
	s := handoff.State{Phase: "awaiting_approval", Roadmap: "/tmp/roadmaps/deploy plan.md", TaskID: "APP-002", Candidate: "abc123", ApprovedCommit: "abc123", ReagentSummary: "implemented", ReviewSummary: "approved", ReviewEvidence: "/tmp/review-01.md", Attempts: 2, MaxAttempts: 12, Assessments: 1, MaxAssessments: 3}
	display(&out, s, false)
	for _, want := range []string{"Roadmap: /tmp/roadmaps/deploy plan.md", "Task: APP-002", "Candidate: abc123", "Reagent summary: implemented", "Iragent summary: approved", "Review evidence: /tmp/review-01.md", "--roadmap '/tmp/roadmaps/deploy plan.md' --approve abc123"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	s.Phase = "blocked"
	s.Question = &codexapp.RoleQuestion{Text: "Choose mode?"}
	display(&out, s, false)
	if !strings.Contains(out.String(), "Question: Choose mode?") || !strings.Contains(out.String(), "--roadmap '/tmp/roadmaps/deploy plan.md' --answer TEXT") {
		t.Fatalf("blocker output: %s", out.String())
	}
	out.Reset()
	s.Phase = "limit_exhausted"
	s.Question = nil
	s.LastError = "approved candidate retained, but invocation limit leaves no integration turn"
	display(&out, s, false)
	if strings.Contains(out.String(), "concoct run --approve") || !strings.Contains(out.String(), "no integration turn") {
		t.Fatalf("exhausted approval output: %s", out.String())
	}
}

func TestDiagnosticsAndQuietSummaryPresentation(t *testing.T) {
	var out bytes.Buffer
	s := handoff.State{Phase: "no_suitable_work", Summary: "Nothing ready", LastRole: "reagent", Diagnostics: "/tmp/provider-123.log", MaxAttempts: 12, MaxAssessments: 3}
	display(&out, s, false)
	if !strings.Contains(out.String(), "reagent result: Nothing ready") || !strings.Contains(out.String(), "Provider diagnostics: /tmp/provider-123.log") {
		t.Fatalf("missing source or diagnostic location: %s", out.String())
	}
	out.Reset()
	stream := newMessageStream(&out, false, true)
	stream.event(codexapp.Event{Kind: "item/completed", ThreadID: "reagent", TurnID: "one", Raw: []byte(`{"item":{"id":"message","type":"agentMessage","phase":"commentary","text":"Working"}}`)}, func(string) string { return "reagent" })
	stream.finish()
	display(&out, s, false)
	if strings.Contains(out.String(), "Working") || !strings.Contains(out.String(), "reagent result: Nothing ready") {
		t.Fatalf("quiet hid result or showed progress: %s", out.String())
	}
}

func TestDisplayShowsRecordedRunArtifactLocation(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	display(&out, handoff.State{Phase: "reviewing", TaskID: "APP-002", RunDirectory: dir, MaxAttempts: 12, MaxAssessments: 3}, false)
	if !strings.Contains(out.String(), "Run artifacts: "+dir) {
		t.Fatalf("run artifact location missing from status: %s", out.String())
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("displayed run artifact location does not resolve: %v", err)
	}
}

func TestLimitExhaustedPresentationBuildsContextualAuthorizationCommand(t *testing.T) {
	var out bytes.Buffer
	s := handoff.State{
		Phase: "limit_exhausted", LimitPhase: "correcting", Repository: "/tmp/repo with space", Roadmap: "/tmp/repo with space/deploy plans/roadmap.md", Verdict: "changes_requested",
		Attempts: 12, MaxAttempts: 12, Assessments: 3, MaxAssessments: 3,
	}
	displayWithContext(&out, s, false, commandContext{executable: "/tmp/bin dir/concoct's", options: handoff.Options{Root: "/tmp/root;literal"}})
	for _, want := range []string{"--repo '/tmp/repo with space'", "--root '/tmp/root;literal'", "--roadmap '/tmp/repo with space/deploy plans/roadmap.md'", "--approve-invocation-limit-increase 13", "--approve-review-limit-increase 4", "new total ceilings"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
}

func TestShellCommandPreservesLiteralArguments(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "harmless command's")
	output := filepath.Join(dir, "arguments.txt")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ARGS_OUT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	values := []string{"run", "--repo", "/tmp/repo with space", "--root", "/tmp/root;$(false)", "--approve-review-limit-increase", "5"}
	cmd := exec.Command("sh", "-c", shellCommand(executable, values...))
	cmd.Env = append(os.Environ(), "ARGS_OUT="+output)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("execute generated command: %v: %s", err, data)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); strings.Join(got, "\x00") != strings.Join(values, "\x00") {
		t.Fatalf("arguments changed: got %#v want %#v", got, values)
	}
}

func TestSuggestedCommandExecutesWithExactContextAndAction(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "harmless command's")
	output := filepath.Join(dir, "arguments.txt")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ARGS_OUT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	state := handoff.State{
		Phase:          "awaiting_approval",
		Repository:     "/tmp/repo with space;literal",
		Roadmap:        "/tmp/repo with space;literal/deploy's/roadmap.md",
		ApprovedCommit: "commit;$(false)",
		MaxAttempts:    12,
	}
	var out bytes.Buffer
	displayWithContext(&out, state, false, commandContext{executable: executable, options: handoff.Options{Root: "/tmp/root;$(false)", Codex: "/tmp/provider with space;$(false)"}})
	line := "To authorize local integration of this exact commit: "
	start := strings.Index(out.String(), line)
	if start == -1 {
		t.Fatalf("approval command missing from %s", out.String())
	}
	generated := strings.SplitN(out.String()[start+len(line):], "\n", 2)[0]
	cmd := exec.Command("sh", "-c", generated)
	cmd.Env = append(os.Environ(), "ARGS_OUT="+output)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("execute suggested command: %v: %s\ncommand: %s", err, data, generated)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"run", "--repo", state.Repository, "--root", "/tmp/root;$(false)", "--codex", "/tmp/provider with space;$(false)", "--roadmap", state.Roadmap, "--approve", state.ApprovedCommit}
	if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("suggested arguments changed: got %#v want %#v", got, want)
	}
	for _, obsolete := range []string{"--answer", "--recover", "--approve-review-limit-increase", "--approve-invocation-limit-increase"} {
		if strings.Contains(generated, obsolete) {
			t.Fatalf("approval command retained obsolete action %s: %s", obsolete, generated)
		}
	}
}
