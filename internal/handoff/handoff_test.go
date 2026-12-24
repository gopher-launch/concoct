package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopher-launch/concoct/internal/codexapp"
	"github.com/gopher-launch/concoct/internal/dispatch"
	"github.com/gopher-launch/concoct/internal/stop"
)

type fakeRunner struct {
	repo                       string
	turns                      int
	prompts                    []string
	output                     []string
	stopCalls                  int
	fail                       error
	immediate                  error
	models                     []codexapp.Model
	evidenceDir                string
	skipTaskEvidence           bool
	skipCorrectionEvidence     bool
	skipReviewEvidence         bool
	repairTaskEvidence         bool
	mutateRepair               bool
	reportEvidence             bool
	evidenceOverride           string
	reviewEvidenceOverride     string
	correctionEvidenceOverride string
	syncReviewCandidate        bool
	beforeTurn                 func(string)
	taskEvidencePaths          []string
}

func (f *fakeRunner) Models(context.Context) ([]codexapp.Model, error) { return f.models, nil }
func (f *fakeRunner) StartThread(_ context.Context, cwd string, s codexapp.RoleSettings, tools []codexapp.ToolSpec) (codexapp.Thread, error) {
	if cwd != f.repo || len(tools) != 0 {
		return codexapp.Thread{}, errors.New("wrong thread inputs")
	}
	return codexapp.Thread{ID: s.Role + "-thread"}, nil
}
func (f *fakeRunner) ResumeThread(_ context.Context, id string, _ bool, _ codexapp.RoleSettings) (codexapp.Thread, error) {
	return codexapp.Thread{ID: id}, nil
}
func (f *fakeRunner) RunRoleTurn(ctx context.Context, id, prompt string, s codexapp.RoleSettings, emit func(codexapp.Event)) (codexapp.TurnOutcome, error) {
	f.prompts = append(f.prompts, prompt)
	f.turns++
	if f.evidenceDir != "" {
		f.taskEvidencePaths = append(f.taskEvidencePaths, taskEvidencePath(f.evidenceDir, selectedRoadmapInPrompt(prompt), "APP-002"))
	}
	emit(codexapp.Event{Kind: "turn/started", ThreadID: id, TurnID: s.Role + "-turn"})
	if f.beforeTurn != nil {
		f.beforeTurn(s.Role)
	}
	if f.immediate != nil {
		return codexapp.TurnOutcome{ThreadID: id, TurnID: s.Role + "-turn"}, f.immediate
	}
	if f.fail != nil {
		<-ctx.Done()
		return codexapp.TurnOutcome{ThreadID: id, TurnID: s.Role + "-turn"}, ctx.Err()
	}
	if strings.Contains(prompt, "missing external task checkpoint") {
		candidate := gitTest(f.repo, "rev-parse", "HEAD")
		if f.mutateRepair {
			if err := os.WriteFile(filepath.Join(f.repo, "repair-mutation.txt"), []byte("unexpected source mutation\n"), 0600); err != nil {
				return codexapp.TurnOutcome{}, err
			}
		}
		if f.repairTaskEvidence {
			state, err := read(f.evidenceDir)
			if err != nil {
				return codexapp.TurnOutcome{}, err
			}
			writeEvidence(taskEvidencePath(f.evidenceDir, state.Roadmap, state.TaskID))
		}
		body := result("ready_for_review", "Repair attempted", "APP-002", candidate)
		return codexapp.TurnOutcome{ThreadID: id, TurnID: s.Role + "-turn", Status: "completed", FinalText: body}, nil
	}
	result := f.output[f.turns-1]
	parsed, _ := codexapp.ParseRoleResult(result)
	if s.Role == "reagent" && parsed.Disposition == "ready_for_review" {
		if gitTest(f.repo, "branch", "--list", "task/APP-002") == "" {
			gitTest(f.repo, "switch", "-qc", "task/APP-002")
		} else {
			gitTest(f.repo, "switch", "-q", "task/APP-002")
		}
		os.WriteFile(filepath.Join(f.repo, "feature.txt"), []byte(fmt.Sprintf("done-%d\n", f.turns)), 0600)
		gitTest(f.repo, "add", "feature.txt")
		gitTest(f.repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "implement")
		head := gitTest(f.repo, "rev-parse", "HEAD")
		for i := range f.output {
			f.output[i] = strings.ReplaceAll(f.output[i], "CANDIDATE", head)
		}
		result = f.output[f.turns-1]
		if f.turns >= 3 {
			var fields map[string]any
			_ = json.Unmarshal([]byte(result), &fields)
			fields["candidate"] = head
			body, _ := json.Marshal(fields)
			result = string(body)
		}
		if f.evidenceDir != "" && f.skipCorrectionEvidence && f.turns >= 3 {
			_ = os.Remove(taskEvidencePath(f.evidenceDir, selectedRoadmapInPrompt(prompt), "APP-002"))
		}
		if f.evidenceDir != "" && !f.skipTaskEvidence && !(f.skipCorrectionEvidence && f.turns >= 3) {
			evidence := taskEvidencePath(f.evidenceDir, selectedRoadmapInPrompt(prompt), "APP-002")
			writeEvidence(evidence)
			if f.reportEvidence {
				var fields map[string]any
				_ = json.Unmarshal([]byte(result), &fields)
				fields["evidence"] = evidence
				override := f.evidenceOverride
				if f.turns >= 3 && f.correctionEvidenceOverride != "" {
					override = f.correctionEvidenceOverride
				}
				if override != "" {
					fields["evidence"] = override
				}
				body, _ := json.Marshal(fields)
				result = string(body)
			}
		}
	} else if f.evidenceDir != "" && !f.skipReviewEvidence {
		reviewNumber := 1
		if f.turns >= 4 {
			reviewNumber = 2
		}
		evidence := reviewPath(f.evidenceDir, selectedRoadmapInPrompt(prompt), "APP-002", reviewNumber)
		writeEvidence(evidence)
		if f.reportEvidence && f.reviewEvidenceOverride != "" {
			var fields map[string]any
			_ = json.Unmarshal([]byte(result), &fields)
			fields["evidence"] = f.reviewEvidenceOverride
			body, _ := json.Marshal(fields)
			result = string(body)
		}
		if f.syncReviewCandidate {
			var fields map[string]any
			_ = json.Unmarshal([]byte(result), &fields)
			fields["candidate"] = gitTest(f.repo, "rev-parse", "HEAD")
			body, _ := json.Marshal(fields)
			result = string(body)
		}
	}
	return codexapp.TurnOutcome{ThreadID: id, TurnID: s.Role + "-turn", Status: "completed", FinalText: result}, nil
}

func TestAutomaticTaskEvidenceRepairReturnsToReview(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeRunner{
		repo: repo, evidenceDir: dir, models: model(), skipTaskEvidence: true, repairTaskEvidence: true,
		output: []string{
			result("ready_for_review", "Ready", "APP-002", "CANDIDATE"),
			result("approved", "Approved", "APP-002", "CANDIDATE"),
			result("approved", "Approved after repair", "APP-002", "CANDIDATE"),
		},
	}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || s.Phase != "awaiting_approval" || s.Assessments != 1 || fake.turns != 3 || s.EvidenceRepair != nil {
		t.Fatalf("automatic task evidence repair: %+v %v turns=%d", s, err, fake.turns)
	}
	if !strings.Contains(fake.prompts[1], "evidence repair turn") || !strings.Contains(fake.prompts[1], filepath.Join("evidence", "task.md")) {
		t.Fatalf("repair prompt omitted bounded destination: %s", fake.prompts[1])
	}
	if len(fake.taskEvidencePaths) != 3 || fake.taskEvidencePaths[0] != fake.taskEvidencePaths[1] || fake.taskEvidencePaths[1] != fake.taskEvidencePaths[2] || s.Evidence != fake.taskEvidencePaths[0] {
		t.Fatalf("task evidence path changed during evidence repair: paths=%v state=%s", fake.taskEvidencePaths, s.Evidence)
	}
}

func TestLegacyEvidenceRepairRejectsUnsafeAndAmbiguousRecords(t *testing.T) {
	repo, root := testRepo(t), t.TempDir()
	base := gitTest(repo, "rev-parse", "HEAD")
	gitTest(repo, "switch", "-qc", "task/APP-002")
	if err := os.WriteFile(filepath.Join(repo, "feature.txt"), []byte("candidate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(repo, "add", "feature.txt")
	gitTest(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "candidate")
	candidate := gitTest(repo, "rev-parse", "HEAD")
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(filepath.Join(runDir, "evidence"), 0700); err != nil {
		t.Fatal(err)
	}
	state := State{Repository: repo, RunDirectory: runDir, Roadmap: filepath.Join(repo, "roadmap.md"), Parent: "main", Base: base, Branch: "task/APP-002", TaskID: "APP-002", Candidate: candidate, Phase: "invalid_result", PendingStep: "correcting"}
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	expected := taskEvidencePath(dir, state.Roadmap, state.TaskID)
	for _, tc := range []struct {
		name, destination, disposition, want string
	}{
		{"inside repository", filepath.Join(repo, "missing", "task.md"), "ready_for_review", "not the coordinator-bound path"},
		{"ambiguous result", expected, "approved", "saved reagent result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := state
			copy.RejectedStep = "correcting"
			copy.RejectedEvidencePath = tc.destination
			copy.RejectedEvidence = "/wrong/location/task.md"
			copy.RejectedPriorCandidate = base
			copy.LastResult = &codexapp.RoleResult{Disposition: tc.disposition, Summary: "saved", TaskID: "APP-002", Candidate: candidate, Evidence: copy.RejectedEvidence}
			_, err := continueEvidenceRepair(dir, copy)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("legacy repair was not rejected before dispatch: %v", err)
			}
		})
	}
}

func TestTaskEvidenceRepairStopsOnSourceMutation(t *testing.T) {
	repo, root := testRepo(t), t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeRunner{
		repo: repo, evidenceDir: dir, models: model(), skipTaskEvidence: true, mutateRepair: true,
		output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE")},
	}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || s.Phase != "source_changed" || s.EvidenceRepair == nil || fake.turns != 2 {
		t.Fatalf("repair mutation was not stopped: %+v %v turns=%d", s, err, fake.turns)
	}
	if s.Candidate == "" || s.Assessments != 0 || s.Evidence != "" {
		t.Fatalf("repair mutation advanced workflow: %+v", s)
	}
}

func selectedRoadmapInPrompt(prompt string) string {
	const prefix = "Selected roadmap: "
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	panic("prompt omitted selected roadmap")
}
func (f *fakeRunner) Stop(context.Context, string, string) stop.Result {
	f.stopCalls++
	return stop.Result{Status: "stopped_safely"}
}
func (f *fakeRunner) Close() error { return nil }
func writeEvidence(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte("# Agent evidence\n"), 0600); err != nil {
		panic(err)
	}
}
func gitTest(repo string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	if err != nil {
		panic(string(out) + err.Error())
	}
	return strings.TrimSpace(string(out))
}
func testRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitTest(repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "roadmap.md"), []byte("# roadmap\n"), 0600)
	gitTest(repo, "add", ".")
	gitTest(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "base")
	return repo
}

func TestStatusFindsLegacyCompletionThroughConfiguredRootSymlink(t *testing.T) {
	repo := testRepo(t)
	realRoot := t.TempDir()
	root := filepath.Join(t.TempDir(), "external-root-link")
	if err := os.Symlink(realRoot, root); err != nil {
		t.Fatal(err)
	}
	common := gitTest(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	common, err := filepath.EvalSymlinks(common)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "repos", shaPath(common))
	record := filepath.Join(completionsPath(dir), "completion-legacy.json")
	completed := State{
		Repository:       repo,
		TaskID:           "APP-002",
		Candidate:        gitTest(repo, "rev-parse", "HEAD"),
		Phase:            "completed",
		CompletionRecord: record,
		CompletedAt:      time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
	}
	data, err := json.MarshalIndent(completed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(record), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}

	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if status.Phase != "completed" || status.CompletionRecord != record {
		t.Fatalf("legacy symlink-root completion was not retained: %+v", status)
	}
}

func model() []codexapp.Model {
	m := codexapp.Model{Model: "test-model", IsDefault: true}
	m.SupportedReasoningEfforts = append(m.SupportedReasoningEfforts, struct {
		ReasoningEffort string `json:"reasoningEffort"`
	}{"medium"}, struct {
		ReasoningEffort string `json:"reasoningEffort"`
	}{"high"})
	return []codexapp.Model{m}
}
func result(disposition, summary, task, candidate string) string {
	data, _ := json.Marshal(map[string]any{"disposition": disposition, "summary": summary, "task_id": task, "candidate": candidate, "findings": nil, "evidence": nil, "question": nil})
	return string(data)
}

func resultWithEvidence(disposition, summary, task, candidate, evidence string) string {
	data, _ := json.Marshal(map[string]any{"disposition": disposition, "summary": summary, "task_id": task, "candidate": candidate, "findings": nil, "evidence": evidence, "question": nil})
	return string(data)
}
func TestSelectionToIndependentReview(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("ready_for_review", "Candidate ready", "APP-002", "CANDIDATE"), result("approved", "Looks good", "APP-002", "CANDIDATE")}}
	fake.evidenceDir, _ = storage(repo, root)
	open := func(context.Context, string, io.Writer) (Runner, error) { return fake, nil }
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, OnEvent: func(role string, e codexapp.Event) {}}, open)
	if err != nil {
		t.Fatal(err)
	}
	if s.Phase != "awaiting_approval" || s.Verdict != "approved" || s.ApprovedCommit != s.Candidate || s.Attempts != 2 || fake.turns != 2 {
		t.Fatalf("wrong handoff: %+v", s)
	}
	if !strings.Contains(fake.prompts[0], "roadmap.md") || !strings.Contains(fake.prompts[1], s.Candidate) || !strings.Contains(fake.prompts[1], s.Evidence) {
		t.Fatalf("wrong prompts: %#v", fake.prompts)
	}
	if !strings.Contains(fake.prompts[0], "original scope and acceptance criteria") || !strings.Contains(fake.prompts[1], "original task scope and acceptance criteria retained") {
		t.Fatalf("original task scope not retained for independent review: %#v", fake.prompts)
	}
	if s.Branch != "task/APP-002" || s.Candidate != gitTest(repo, "rev-parse", "HEAD") {
		t.Fatalf("wrong candidate binding: %+v", s)
	}
	if s.Roadmap != filepath.Join(repo, "roadmap.md") {
		t.Fatalf("default roadmap was not recorded: %+v", s)
	}
}

func TestPreferredTaskAcceptedAndContinuesOrdinaryWorkflow(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("ready_for_review", "Preferred candidate ready", "APP-002", "CANDIDATE"), result("approved", "Looks good", "APP-002", "CANDIDATE")}}
	fake.evidenceDir, _ = storage(repo, root)
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, PreferTask: "APP-002"}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || s.Phase != "awaiting_approval" || s.TaskID != "APP-002" || fake.turns != 2 {
		t.Fatalf("preferred task workflow: %+v %v turns=%d", s, err, fake.turns)
	}
	for _, want := range []string{`operator suggests task "APP-002"`, "advisory preference", "Inspect the current selected roadmap", "does not override dependencies, readiness, scope", "eligibility remains your judgment", "continue implementation in this same turn", "task_preference_rejected", "do not select or implement another task"} {
		if !strings.Contains(fake.prompts[0], want) {
			t.Fatalf("selection prompt lacks %q: %s", want, fake.prompts[0])
		}
	}
	if strings.Contains(fake.prompts[1], "advisory preference") {
		t.Fatalf("preference leaked into review prompt: %s", fake.prompts[1])
	}
}

func TestPreferredTaskCannotSilentlySelectDifferentTask(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("ready_for_review", "Different candidate ready", "APP-002", "CANDIDATE"), result("approved", "Must not review", "APP-002", "CANDIDATE")}}
	fake.evidenceDir, _ = storage(repo, root)
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, PreferTask: "APP-999"}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || !strings.Contains(err.Error(), "does not match preferred task") || s.Phase != "invalid_result" || s.Attempts != 1 || fake.turns != 1 {
		t.Fatalf("mismatched preferred task reached review: %+v %v turns=%d", s, err, fake.turns)
	}
	if s.TaskID != "" || s.Candidate != "" {
		t.Fatalf("mismatched result claimed task or candidate: %+v", s)
	}
}

func TestPreferredTaskRejectionRetiresSelectionAndAllowsFreshRun(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	declined := &fakeRunner{repo: repo, models: model(), output: []string{result("task_preference_rejected", "APP-999 is unavailable in the selected roadmap", "", "")}}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, PreferTask: "APP-999"}, func(context.Context, string, io.Writer) (Runner, error) { return declined, nil })
	if err != nil || s.Phase != "task_preference_rejected" || s.Attempts != 1 || declined.turns != 1 || s.Summary == "" || s.Diagnostics == "" {
		t.Fatalf("preference rejection: %+v %v turns=%d", s, err, declined.turns)
	}
	if branch := gitTest(repo, "branch", "--show-current"); branch != "main" {
		t.Fatalf("rejection changed branch: %s", branch)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Phase != "task_preference_rejected" || status.Attempts != 1 || status.Diagnostics == "" {
		t.Fatalf("rejection evidence or usage was not retained: %+v %v", status, err)
	}
	fresh := &fakeRunner{repo: repo, models: model(), output: []string{result("no_suitable_work", "Nothing ready", "", "")}}
	next, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fresh, nil })
	if err != nil || next.Phase != "no_suitable_work" || next.Attempts != 1 || fresh.turns != 1 {
		t.Fatalf("fresh run after rejection: %+v %v turns=%d", next, err, fresh.turns)
	}
	if strings.Contains(fresh.prompts[0], "advisory preference") || strings.Contains(fresh.prompts[0], "APP-999") {
		t.Fatalf("invocation-only preference leaked into fresh run: %s", fresh.prompts[0])
	}
}

func TestPreferredTaskRejectedWhileWorkIsActive(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("ready_for_review", "Candidate ready", "APP-002", "CANDIDATE"), result("approved", "Looks good", "APP-002", "CANDIDATE")}}
	fake.evidenceDir, _ = storage(repo, root)
	s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || s.Phase != "awaiting_approval" {
		t.Fatalf("setup active work: %+v %v", s, err)
	}
	opened := false
	continued, err := Run(context.Background(), Options{Repository: repo, Root: root, PreferTask: "APP-003"}, func(context.Context, string, io.Writer) (Runner, error) {
		opened = true
		return nil, errors.New("must not open")
	})
	if err == nil || !strings.Contains(err.Error(), "fresh selection") || !strings.Contains(err.Error(), "existing active work") || opened || continued.Candidate != s.Candidate {
		t.Fatalf("active preference handling: %+v %v opened=%v", continued, err, opened)
	}
}

func TestPreferredTaskMalformedAndProviderFailuresRemainFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		runner    func(string) *fakeRunner
		wantPhase string
	}{
		{"malformed result", func(repo string) *fakeRunner {
			return &fakeRunner{repo: repo, models: model(), output: []string{`{"summary":"declined without disposition"}`}}
		}, "invalid_result"},
		{"provider failure", func(repo string) *fakeRunner {
			return &fakeRunner{repo: repo, models: model(), immediate: errors.New("provider unavailable")}
		}, "execution_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := testRepo(t)
			runner := tc.runner(repo)
			s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir(), PreferTask: "APP-999"}, func(context.Context, string, io.Writer) (Runner, error) { return runner, nil })
			if err == nil || s.Phase != tc.wantPhase || s.Attempts != 1 {
				t.Fatalf("failure was converted to rejection: %+v %v", s, err)
			}
		})
	}
}

func TestTaskPreferenceRejectionWithoutPreferenceIsInvalid(t *testing.T) {
	repo := testRepo(t)
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("task_preference_rejected", "No preference existed", "", "")}}
	s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir()}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || s.Phase != "invalid_result" || !strings.Contains(err.Error(), "fresh preferred-task selection") {
		t.Fatalf("unprompted rejection accepted: %+v %v", s, err)
	}
}

func TestSelectedRoadmapPersistsAcrossWorkflow(t *testing.T) {
	repo := testRepo(t)
	rootContents := "## APP-002 — Root task with same ID\n\n- Kind: task\n- Status: ready\n- Priority: high\n- Parent: none\n- Depends on: none\n\n**Objective:** root-marker\n"
	if err := os.WriteFile(filepath.Join(repo, "roadmap.md"), []byte(rootContents), 0600); err != nil {
		t.Fatal(err)
	}
	selectedDir := filepath.Join(repo, "deploy plans")
	if err := os.MkdirAll(selectedDir, 0700); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(selectedDir, "release roadmap.md")
	contents := "## APP-002 — Deployment task\n\n- Kind: task\n- Status: ready\n- Priority: high\n- Parent: none\n- Depends on: none\n\n**Objective:** deploy-marker\n"
	if err := os.WriteFile(selected, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	capabilities := filepath.Join(selectedDir, "capabilities.md")
	if err := os.WriteFile(capabilities, []byte("# Deployment capabilities\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(repo, "add", ".")
	gitTest(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "deployment roadmap")

	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	runner := &flowRunner{repo: repo, root: dir}
	relative := filepath.Join("deploy plans", "release roadmap.md")
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, Roadmap: relative}, func(context.Context, string, io.Writer) (Runner, error) { return runner, nil })
	if err != nil || s.Phase != "awaiting_approval" || s.Roadmap != selected || s.Capabilities != capabilities {
		t.Fatalf("selected roadmap state: %+v %v", s, err)
	}
	if len(runner.prompts) != 4 {
		t.Fatalf("workflow prompt count: %d", len(runner.prompts))
	}
	for i, prompt := range runner.prompts {
		for _, want := range []string{selected, capabilities, "deploy-marker"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("prompt %d lacks %q: %s", i, want, prompt)
			}
		}
		if strings.Contains(prompt, "root-marker") {
			t.Fatalf("prompt %d mixed the root roadmap into selected context: %s", i, prompt)
		}
	}
	reopened, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) {
		t.Fatal("approval wait opened provider")
		return nil, nil
	})
	if err != nil || reopened.Phase != "awaiting_approval" || reopened.Roadmap != selected || reopened.Candidate != s.Candidate {
		t.Fatalf("continuation without roadmap lost recorded context: %+v %v", reopened, err)
	}

	turns := runner.turns
	if _, err := Run(context.Background(), Options{Repository: repo, Root: root, Roadmap: "roadmap.md"}, func(context.Context, string, io.Writer) (Runner, error) {
		t.Fatal("roadmap mismatch opened provider")
		return nil, nil
	}); err == nil || !strings.Contains(err.Error(), "cannot switch") || runner.turns != turns {
		t.Fatalf("roadmap switch was not rejected before dispatch: %v turns=%d", err, runner.turns)
	}

	s, err = Run(context.Background(), Options{Repository: repo, Root: root, Roadmap: selected, Approve: s.Candidate}, func(context.Context, string, io.Writer) (Runner, error) { return runner, nil })
	if err != nil || s.Phase != "completed" || s.Roadmap != selected || len(runner.prompts) != 5 || !strings.Contains(runner.prompts[4], "deploy-marker") {
		t.Fatalf("integration lost roadmap context: %+v %v prompts=%d", s, err, len(runner.prompts))
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Roadmap != selected {
		t.Fatalf("status lost roadmap: %+v %v", status, err)
	}
}

func TestInvalidSelectedRoadmapDoesNotCreateActiveWork(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(*testing.T, string) string
		want string
	}{
		{"missing", func(_ *testing.T, repo string) string { return filepath.Join(repo, "missing.md") }, "resolve roadmap"},
		{"directory", func(t *testing.T, repo string) string {
			path := filepath.Join(repo, "roadmap-dir")
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			return path
		}, "not a regular file"},
		{"unreadable", func(t *testing.T, repo string) string {
			path := filepath.Join(repo, "unreadable.md")
			if err := os.WriteFile(path, []byte("# Roadmap\n"), 0000); err != nil {
				t.Fatal(err)
			}
			return path
		}, "not readable"},
		{"invalid metadata", func(t *testing.T, repo string) string {
			path := filepath.Join(repo, "invalid.md")
			if err := os.WriteFile(path, []byte("## APP-002 — Broken\n\n- Kind: task\n- Status: unknown\n- Priority: high\n- Parent: none\n- Depends on: none\n"), 0600); err != nil {
				t.Fatal(err)
			}
			return path
		}, "invalid roadmap"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			selected := tc.make(t, repo)
			opened := false
			s, err := Run(context.Background(), Options{Repository: repo, Root: root, Roadmap: selected}, func(context.Context, string, io.Writer) (Runner, error) {
				opened = true
				return nil, nil
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) || opened || s.Phase != "" {
				t.Fatalf("invalid roadmap result: %+v err=%v opened=%v", s, err, opened)
			}
			dir, storageErr := storage(repo, root)
			if storageErr != nil {
				t.Fatal(storageErr)
			}
			if _, statErr := os.Stat(statePath(dir)); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("invalid roadmap created active state: %v", statErr)
			}
		})
	}
}

func TestRunRejectsCustomRootInsideRepositoryBeforeCreatingArtifacts(t *testing.T) {
	repo := testRepo(t)
	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "repo-link")
	if err := os.Symlink(repo, alias); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, root string
	}{
		{name: "direct", root: filepath.Join(repo, ".concoct")},
		{name: "symlink alias", root: filepath.Join(alias, "external-state")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opened := false
			s, err := Run(context.Background(), Options{Repository: repo, Root: tc.root}, func(context.Context, string, io.Writer) (Runner, error) {
				opened = true
				return nil, errors.New("must not open")
			})
			if err == nil || !strings.Contains(err.Error(), "must be outside repository") || opened || s.Phase != "" {
				t.Fatalf("in-repository root accepted: %+v %v opened=%v", s, err, opened)
			}
			if _, err := os.Stat(tc.root); !os.IsNotExist(err) {
				t.Fatalf("rejected root created artifacts: %v", err)
			}
		})
	}
}

func TestInvocationLimitStopsBeforeReview(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("ready_for_review", "Candidate ready", "APP-002", "CANDIDATE")}}
	fake.evidenceDir, _ = storage(repo, root)
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, MaxAttempts: 1}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil {
		t.Fatal(err)
	}
	if fake.turns != 1 || s.Phase != "limit_exhausted" {
		t.Fatalf("limit failed: %+v", s)
	}
}

func TestSelectionAssociationPreservesExplicitResultEvidence(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeRunner{repo: repo, evidenceDir: dir, reportEvidence: true, models: model(), output: []string{result("ready_for_review", "Candidate ready", "APP-002", "CANDIDATE")}}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root, MaxAttempts: 1}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || s.Phase != "limit_exhausted" || s.LastResult == nil {
		t.Fatalf("selection result: %+v %v", s, err)
	}
	if s.LastResult.Evidence != s.Evidence || !strings.HasPrefix(s.Evidence, s.RunDirectory+string(filepath.Separator)) {
		t.Fatalf("explicit result evidence was not rebound: state=%s result=%s run=%s", s.Evidence, s.LastResult.Evidence, s.RunDirectory)
	}
	if _, err := os.Stat(s.LastResult.Evidence); err != nil {
		t.Fatalf("rebound result evidence does not resolve: %v", err)
	}
	if !strings.Contains(s.LastResult.Evidence, string(filepath.Separator)+"selections"+string(filepath.Separator)) {
		t.Fatalf("result evidence did not retain canonical selection location: %s", s.LastResult.Evidence)
	}
}
func TestMalformedResultKeepsWork(t *testing.T) {
	repo := testRepo(t)
	fake := &fakeRunner{repo: repo, models: model(), output: []string{`{"summary":"missing disposition"}`}}
	s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir()}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || !strings.Contains(err.Error(), "invalid structured") || s.Phase != "invalid_result" || s.Attempts != 1 {
		t.Fatalf("malformed result: %+v %v", s, err)
	}
}
func TestTimeoutStopsTurn(t *testing.T) {
	repo := testRepo(t)
	fake := &fakeRunner{repo: repo, models: model(), fail: errors.New("wait")}
	s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir(), TurnTimeout: 20 * time.Millisecond}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || fake.stopCalls != 1 || s.Attempts != 1 || s.Phase != "execution_failed" {
		t.Fatalf("timeout: %+v %v", s, err)
	}
}

func TestExecutionFailureRetainsDiagnostic(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), immediate: fmt.Errorf("%w: provider rejected detailed schema", codexapp.ErrInvalidResponseSchema)}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || strings.Contains(err.Error(), "provider rejected detailed") || !strings.Contains(err.Error(), "invalid response schema") || s.Attempts != 1 {
		t.Fatalf("failure classification: %+v %v", s, err)
	}
	log, e := os.ReadFile(s.Diagnostics)
	if e != nil || !strings.Contains(string(log), "provider rejected detailed schema") {
		t.Fatalf("missing private diagnostic: %s %v", log, e)
	}
}

func TestProviderDiagnosticsDoNotTurnSuccessfulExecutionIntoFailure(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("no_suitable_work", "Nothing ready", "", "")}}
	var diagnostics io.Writer
	fake.beforeTurn = func(string) {
		_, _ = io.WriteString(diagnostics, "model-cache error: recovered\nrecoverable tool failure: retried\n")
	}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(_ context.Context, _ string, log io.Writer) (Runner, error) {
		diagnostics = log
		_, _ = io.WriteString(log, "app-server startup diagnostic\n")
		return fake, nil
	})
	if err != nil || s.Phase != "no_suitable_work" || s.LastError != "" || s.Diagnostics == "" {
		t.Fatalf("recoverable diagnostics changed outcome: %+v %v", s, err)
	}
	log, err := os.ReadFile(s.Diagnostics)
	if err != nil || !strings.Contains(string(log), "app-server startup diagnostic") || !strings.Contains(string(log), "model-cache error") || !strings.Contains(string(log), "recoverable tool failure") {
		t.Fatalf("provider diagnostics missing: %s %v", log, err)
	}
}
func TestStallTimeoutStopsTurn(t *testing.T) {
	repo := testRepo(t)
	fake := &fakeRunner{repo: repo, models: model(), fail: errors.New("wait")}
	s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir(), StallTimeout: 20 * time.Millisecond}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || fake.stopCalls != 1 || s.Attempts != 1 {
		t.Fatalf("stall: %+v %v", s, err)
	}
}

func TestNoSuitableWorkDoesNotLaunchReview(t *testing.T) {
	repo := testRepo(t)
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("no_suitable_work", "Nothing ready", "", "")}}
	s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir()}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || s.Phase != "no_suitable_work" || fake.turns != 1 {
		t.Fatalf("no-work routing: %+v %v", s, err)
	}
}
func TestWrongCandidateCannotReachReview(t *testing.T) {
	repo := testRepo(t)
	fake := &fakeRunner{repo: repo, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "wrong")}}
	s, err := Run(context.Background(), Options{Repository: repo, Root: t.TempDir()}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || s.Phase != "source_changed" || fake.turns != 1 {
		t.Fatalf("candidate binding: %+v %v", s, err)
	}
}

func TestMissingAgentEvidenceStopsHandoff(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		skipTask, skipReview bool
		wantTurns            int
		wantError            string
	}{
		{"task", true, false, 2, "task-checkpoint repair did not create"},
		{"review", false, true, 2, "review evidence"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			fake := &fakeRunner{repo: repo, evidenceDir: dir, skipTaskEvidence: tc.skipTask, skipReviewEvidence: tc.skipReview, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", "APP-002", "CANDIDATE")}}
			s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
			if err == nil || !strings.Contains(err.Error(), tc.wantError) || s.Phase != "invalid_result" || fake.turns != tc.wantTurns || s.Verdict != "" || (tc.skipTask && s.Evidence != "") || (tc.skipReview && s.ReviewEvidence != "") {
				t.Fatalf("evidence handoff: %+v %v turns=%d", s, err, fake.turns)
			}
		})
	}
}

func TestMissingCorrectionTaskEvidenceRetainsRecoveryContextAfterReload(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeRunner{
		repo:                   repo,
		evidenceDir:            dir,
		models:                 model(),
		skipCorrectionEvidence: true,
		output: []string{
			result("ready_for_review", "Initial", "APP-002", "CANDIDATE"),
			result("changes_requested", "Needs correction", "APP-002", "CANDIDATE"),
			result("ready_for_review", "Corrected", "APP-002", "CANDIDATE"),
		},
	}
	state, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err == nil || state.Phase != "invalid_result" || state.PendingStep != "repairing_evidence" || state.RejectedStep != "correcting" || state.EvidenceRepair == nil || !strings.Contains(state.LastError, "task-checkpoint repair") {
		t.Fatalf("correction evidence context was not retained: %+v %v", state, err)
	}
	reloaded, err := Status(Options{Repository: repo, Root: root})
	if err != nil || reloaded.Phase != "invalid_result" || reloaded.PendingStep != "repairing_evidence" || reloaded.RejectedStep != "correcting" || reloaded.RejectedPriorCandidate != state.RejectedPriorCandidate || reloaded.Candidate != state.Candidate {
		t.Fatalf("reloaded correction evidence context changed: %+v %v", reloaded, err)
	}
}

func TestLegacyWrongEvidenceValueDoesNotOverrideCoordinatorPath(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(dir, "evidence", "APP-002", "task.md")
	fake := &fakeRunner{
		repo: repo, evidenceDir: dir, models: model(),
		reportEvidence:   true,
		evidenceOverride: wrong,
		output:           []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", "APP-002", "CANDIDATE")},
	}
	s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || s.Phase != "awaiting_approval" || fake.turns != 2 || s.SubmittedEvidence != wrong {
		t.Fatalf("wrong legacy evidence value affected handoff: %+v %v", s, err)
	}
}

func TestRecoverEvidenceMismatchAssociatesSelectionWithoutNewInvocation(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(root, "wrong", "task.md")
	writeEvidence(wrong)
	fake := &fakeRunner{repo: repo, evidenceDir: dir, reportEvidence: true, evidenceOverride: wrong, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", "APP-002", "CANDIDATE")}}
	state, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || state.Phase != "awaiting_approval" || state.Attempts != 2 || state.Assessments != 1 || state.TaskDirectory == "" || state.SubmittedEvidence != wrong {
		t.Fatalf("legacy selection evidence value affected handoff: %+v %v", state, err)
	}
}

func TestRecoverReviewEvidenceMismatchCountsAssessmentOnce(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(root, "wrong", "review.md")
	writeEvidence(wrong)
	fake := &fakeRunner{repo: repo, evidenceDir: dir, reportEvidence: true, evidenceOverride: "", reviewEvidenceOverride: wrong, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", "APP-002", "CANDIDATE")}}
	state, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || state.Phase != "awaiting_approval" || state.Attempts != 2 || state.Assessments != 1 || state.SubmittedEvidence != wrong {
		t.Fatalf("legacy review evidence value affected handoff: %+v %v", state, err)
	}
}

func TestRecoverCorrectionEvidenceMismatchClearsPriorReviewWithoutNewConsumption(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(root, "wrong", "correction.md")
	writeEvidence(wrong)
	fake := &fakeRunner{
		repo: repo, evidenceDir: dir, reportEvidence: true, correctionEvidenceOverride: wrong, models: model(),
		syncReviewCandidate: true, output: []string{
			result("ready_for_review", "Initial", "APP-002", "CANDIDATE"),
			result("changes_requested", "Needs correction", "APP-002", "CANDIDATE"),
			result("ready_for_review", "Corrected", "APP-002", "CANDIDATE"),
			result("approved", "Approved", "APP-002", "CANDIDATE"),
		},
	}
	state, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
	if err != nil || state.Phase != "awaiting_approval" || state.Attempts != 4 || state.Assessments != 2 || state.SubmittedEvidence != wrong || !strings.HasSuffix(state.ReviewEvidence, "review-02.md") {
		t.Fatalf("legacy correction evidence value affected handoff: %+v %v", state, err)
	}
}

func TestReviewRequiresExplicitExactIdentity(t *testing.T) {
	for _, tc := range []struct{ name, task, candidate string }{
		{"missing task", "", "CANDIDATE"}, {"missing candidate", "APP-002", ""},
		{"wrong task", "OTHER-002", "CANDIDATE"}, {"wrong candidate", "APP-002", "wrong"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			fake := &fakeRunner{repo: repo, evidenceDir: dir, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", tc.task, tc.candidate)}}
			s, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) { return fake, nil })
			if err == nil || !strings.Contains(err.Error(), "review result identity") || s.Phase != "invalid_result" || s.Verdict != "" || fake.turns != 2 {
				t.Fatalf("identity binding: %+v %v", s, err)
			}
		})
	}
}

func legacyAssessmentState(t *testing.T, repo, root, verdict string) (string, State) {
	t.Helper()
	dir, err := storage(repo, root)
	if err != nil {
		t.Fatal(err)
	}
	roadmap := filepath.Join(repo, "roadmap.md")
	evidence := reviewPath(dir, roadmap, "APP-002", 1)
	writeEvidence(evidence)
	s := State{
		Repository: repo, Roadmap: roadmap, TaskID: "APP-002", Candidate: "candidate",
		Phase: "awaiting_approval", ReviewEvidence: evidence, Verdict: verdict,
		ApprovedCommit: "candidate", LastRole: dispatch.Iragent,
		LastResult: &codexapp.RoleResult{Disposition: verdict, TaskID: "APP-002", Candidate: "candidate", Evidence: evidence},
		Attempts:   2, MaxAttempts: 12, MaxAssessments: 3,
	}
	if verdict == "changes_requested" {
		s.Phase = "correcting"
		s.ApprovedCommit = ""
	}
	if err := save(dir, s); err != nil {
		t.Fatal(err)
	}
	return dir, s
}

func TestLegacyApprovedAssessmentIsCountedOnceAcrossStatusLoads(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, _ := legacyAssessmentState(t, repo, root, "approved")
	state, err := Status(Options{Repository: repo, Root: root})
	if err != nil || state.Assessments != 1 || state.MaxAssessments != 3 || state.Phase != "awaiting_approval" {
		t.Fatalf("legacy approval reconciliation: %+v %v", state, err)
	}
	stored, err := read(dir)
	if err != nil || stored.Assessments != 1 {
		t.Fatalf("reconciled state was not persisted: %+v %v", stored, err)
	}
	state, err = Status(Options{Repository: repo, Root: root})
	if err != nil || state.Assessments != 1 {
		t.Fatalf("repeated status duplicated assessment: %+v %v", state, err)
	}
}

func TestLegacyReviewedApprovalIsCountedBeforeContinuation(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, state := legacyAssessmentState(t, repo, root, "approved")
	state.Phase = "reviewed"
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	state, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) {
		t.Fatal("legacy reviewed approval dispatched an agent")
		return nil, nil
	})
	if err != nil || state.Assessments != 1 || state.Phase != "awaiting_approval" {
		t.Fatalf("legacy reviewed approval continuation: %+v %v", state, err)
	}
}

func TestLegacyCorrectionAssessmentCountsBeforeLimitEnforcement(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, state := legacyAssessmentState(t, repo, root, "changes_requested")
	state.MaxAssessments = 1
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	state, err := Run(context.Background(), Options{Repository: repo, Root: root}, func(context.Context, string, io.Writer) (Runner, error) {
		t.Fatal("limit enforcement dispatched an agent")
		return nil, nil
	})
	if err != nil || state.Assessments != 1 || state.Phase != "limit_exhausted" || state.LimitPhase != "correcting" {
		t.Fatalf("legacy correction limit handling: %+v %v", state, err)
	}
}

func TestLegacyLimitExhaustedWithoutPendingPhaseCountsApprovedAssessment(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, state := legacyAssessmentState(t, repo, root, "approved")
	state.Phase, state.LimitPhase, state.Attempts = "limit_exhausted", "", state.MaxAttempts
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Assessments != 1 || status.LimitPhase != "" {
		t.Fatalf("legacy exhausted approval reconciliation: %+v %v", status, err)
	}
}

func TestLegacyLimitExhaustedWithoutPendingPhaseCountsCorrectionAssessment(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, state := legacyAssessmentState(t, repo, root, "changes_requested")
	state.Phase, state.LimitPhase, state.MaxAssessments = "limit_exhausted", "", 1
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Assessments != 1 || status.LimitPhase != "" {
		t.Fatalf("legacy exhausted correction reconciliation: %+v %v", status, err)
	}
}

func TestLegacyAssessmentConflictingMetadataIsNotCounted(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, state := legacyAssessmentState(t, repo, root, "approved")
	state.LastResult.Candidate = "different"
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Assessments != 0 || !strings.Contains(status.LastError, "conflicting structured metadata") {
		t.Fatalf("conflicting legacy metadata was guessed: %+v %v", status, err)
	}
}

func TestLegacyAssessmentIncompleteMetadataIsNotCounted(t *testing.T) {
	repo := testRepo(t)
	root := t.TempDir()
	dir, state := legacyAssessmentState(t, repo, root, "approved")
	state.LastResult = nil
	if err := save(dir, state); err != nil {
		t.Fatal(err)
	}
	status, err := Status(Options{Repository: repo, Root: root})
	if err != nil || status.Assessments != 0 || !strings.Contains(status.LastError, "insufficient structured metadata") {
		t.Fatalf("incomplete legacy metadata was guessed: %+v %v", status, err)
	}
}

func TestInterruptedDispatchDoesNotReplay(t *testing.T) {
	for _, crashRole := range []string{"reagent", "iragent"} {
		t.Run(crashRole, func(t *testing.T) {
			repo := testRepo(t)
			root := t.TempDir()
			dir, err := storage(repo, root)
			if err != nil {
				t.Fatal(err)
			}
			fake := &fakeRunner{repo: repo, evidenceDir: dir, models: model(), output: []string{result("ready_for_review", "Ready", "APP-002", "CANDIDATE"), result("approved", "Approved", "APP-002", "CANDIDATE")}}
			fake.beforeTurn = func(role string) {
				if role == crashRole {
					stored, err := read(dir)
					if err != nil {
						t.Fatal(err)
					}
					if stored.InFlight == nil || stored.InFlight.Role != dispatch.Role(role) || stored.Attempts != fake.turns {
						t.Fatalf("dispatch not persisted before provider turn: %+v", stored)
					}
					panic("simulated process loss")
				}
			}
			opens := 0
			open := func(context.Context, string, io.Writer) (Runner, error) { opens++; return fake, nil }
			func() {
				defer func() {
					if value := recover(); value == nil {
						t.Fatal("expected simulated process loss")
					}
				}()
				_, _ = Run(context.Background(), Options{Repository: repo, Root: root}, open)
			}()
			before := fake.turns
			s, err := Run(context.Background(), Options{Repository: repo, Root: root}, open)
			if err != nil || s.Phase != "execution_uncertain" || s.InFlight == nil || s.Attempts != before || fake.turns != before || opens != 1 {
				t.Fatalf("uncertain turn replayed: %+v %v turns=%d opens=%d", s, err, fake.turns, opens)
			}
		})
	}
}
